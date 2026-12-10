package storage

import (
	"database/sql"
	"time"

	"github.com/joerude/chess-table-bot/internal/domain"
)

// CompletedDomainGames returns all non-deleted completed games for a chat in chronological order.
// This is the single source of truth for ELO, Belt, H2H, badges, and weekly digests.
func (s *Store) CompletedDomainGames(chatID int64) ([]domain.GameRecord, error) {
	rows, err := s.db.Query(`
		SELECT id, white_id, black_id, result, termination, time_control, opening, moves_count, COALESCE(completed_at, created_at)
		FROM games
		WHERE chat_id = ? AND deleted = 0 AND status = 'completed' AND result IN ('white', 'black', 'draw')
		ORDER BY COALESCE(completed_at, created_at) ASC, id ASC
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var out []domain.GameRecord
	for rows.Next() {
		var r domain.GameRecord
		var ts string
		if err := rows.Scan(&r.ID, &r.WhiteID, &r.BlackID, &r.Result, &r.Termination, &r.TimeControl, &r.Opening, &r.MovesCount, &ts); err != nil {
			return nil, err
		}
		r.CompletedAt = parseDBTime(ts)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CompletedGamesSince returns completed games since cutoff (UTC) in chronological order.
func (s *Store) CompletedGamesSince(chatID int64, since time.Time) ([]domain.GameRecord, error) {
	all, err := s.CompletedDomainGames(chatID)
	if err != nil {
		return nil, err
	}
	var out []domain.GameRecord
	for _, g := range all {
		if !g.CompletedAt.Before(since) {
			out = append(out, g)
		}
	}
	return out, nil
}

// ExpireStaleChallenges marks open/challenged games older than cutoff as aborted.
func (s *Store) ExpireStaleChallenges(cutoff time.Time) ([]Game, error) {
	rows, err := s.db.Query(`
		SELECT `+gameCols+` FROM games
		WHERE deleted = 0 AND status IN (?, ?) AND created_at < ?
	`, StatusOpen, StatusChallenged, formatDBTime(cutoff))
	if err != nil {
		return nil, err
	}
	var stale []Game
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		stale = append(stale, *g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for _, g := range stale {
		_, _ = s.db.Exec(`UPDATE games SET status = ? WHERE id = ?`, StatusAborted, g.ID)
	}
	return stale, nil
}

// GameCount returns the total number of non-deleted completed games in a chat.
func (s *Store) GameCount(chatID int64) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM games WHERE chat_id = ? AND deleted = 0 AND status = 'completed'`, chatID).Scan(&n)
	if err == sql.ErrNoRows {
		return 0, nil
	}
	return n, err
}
