package storage

import (
	"database/sql"
	"errors"
	"strings"
	"time"
)

// Game statuses.
const (
	StatusOpen       = "open"       // open challenge waiting for any teammate
	StatusChallenged = "challenged" // targeted challenge waiting for opponent accept
	StatusPending    = "pending"    // Lichess challenge created, waiting for game start
	StatusPlaying    = "playing"    // game in progress on Lichess
	StatusCompleted  = "completed"  // finished with valid chess result
	StatusAborted    = "aborted"    // aborted / unstarted / expired
	StatusCancelled  = "cancelled"  // declined or recalled
)

// Game represents a match record in SQLite.
type Game struct {
	ID          int64
	ChatID      int64
	WhiteID     int64
	BlackID     int64
	Status      string
	Result      string // "white", "black", "draw", ""
	Termination string
	TimeControl string
	Rated       bool
	Source      string // "bot", "import", "manual", "admin"
	LichessID   string
	LichessURL  string
	Opening     string
	MovesCount  int
	PostMsgID   int
	PostIsPhoto bool
	CreatedBy   int64
	CreatedAt   time.Time
	CompletedAt time.Time
	Deleted     bool
}

const gameCols = `id, chat_id, white_id, black_id, status, result, termination, time_control, rated, source, lichess_id, lichess_url, opening, moves_count, post_msg_id, post_is_photo, created_by, created_at, completed_at, deleted`

func scanGame(scanner interface{ Scan(...any) error }) (*Game, error) {
	var g Game
	var rated, isPhoto, deleted int
	var createdStr string
	var completedStr sql.NullString
	err := scanner.Scan(
		&g.ID, &g.ChatID, &g.WhiteID, &g.BlackID, &g.Status, &g.Result, &g.Termination,
		&g.TimeControl, &rated, &g.Source, &g.LichessID, &g.LichessURL, &g.Opening,
		&g.MovesCount, &g.PostMsgID, &isPhoto, &g.CreatedBy, &createdStr, &completedStr, &deleted,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	g.Rated = rated != 0
	g.PostIsPhoto = isPhoto != 0
	g.Deleted = deleted != 0
	g.CreatedAt = parseDBTime(createdStr)
	if completedStr.Valid {
		g.CompletedAt = parseDBTime(completedStr.String)
	}
	return &g, nil
}

// CreateGame inserts a new game or challenge and returns it with populated ID.
func (s *Store) CreateGame(g Game) (*Game, error) {
	if g.CreatedAt.IsZero() {
		g.CreatedAt = time.Now().UTC()
	}
	if g.Source == "" {
		g.Source = "bot"
	}
	var completed any
	if !g.CompletedAt.IsZero() {
		completed = formatDBTime(g.CompletedAt)
	}
	res, err := s.db.Exec(`
		INSERT INTO games(
			chat_id, white_id, black_id, status, result, termination, time_control, rated, source,
			lichess_id, lichess_url, opening, moves_count, post_msg_id, post_is_photo, created_by, created_at, completed_at, deleted
		) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 0)
	`,
		g.ChatID, g.WhiteID, g.BlackID, g.Status, g.Result, g.Termination, g.TimeControl,
		boolInt(g.Rated), g.Source, strings.TrimSpace(g.LichessID), strings.TrimSpace(g.LichessURL),
		strings.TrimSpace(g.Opening), g.MovesCount, g.PostMsgID, boolInt(g.PostIsPhoto),
		g.CreatedBy, formatDBTime(g.CreatedAt), completed,
	)
	if isUniqueErr(err) {
		return nil, ErrDuplicate
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.GameByID(id)
}

// GameByID loads a game by primary key.
func (s *Store) GameByID(id int64) (*Game, error) {
	return scanGame(s.db.QueryRow(`SELECT `+gameCols+` FROM games WHERE id = ?`, id))
}

// GameByLichessID checks whether a non-deleted game with lichessID already exists in chatID.
func (s *Store) GameByLichessID(chatID int64, lichessID string) (*Game, error) {
	return scanGame(s.db.QueryRow(`
		SELECT `+gameCols+` FROM games
		WHERE chat_id = ? AND lichess_id = ? AND deleted = 0
		LIMIT 1
	`, chatID, strings.TrimSpace(lichessID)))
}

// SetGamePost saves the Telegram message ID and type for a game card.
func (s *Store) SetGamePost(gameID int64, msgID int, isPhoto bool) error {
	_, err := s.db.Exec(`UPDATE games SET post_msg_id = ?, post_is_photo = ? WHERE id = ?`, msgID, boolInt(isPhoto), gameID)
	return err
}

// AcceptChallenge atomically transitions an open or targeted challenge to pending with assigned colors & Lichess URL.
func (s *Store) AcceptChallenge(gameID, whiteID, blackID int64, lichessID, lichessURL string) error {
	res, err := s.db.Exec(`
		UPDATE games
		SET white_id = ?, black_id = ?, status = ?, lichess_id = ?, lichess_url = ?
		WHERE id = ? AND status IN (?, ?) AND deleted = 0
	`, whiteID, blackID, StatusPending, strings.TrimSpace(lichessID), strings.TrimSpace(lichessURL),
		gameID, StatusOpen, StatusChallenged)
	if isUniqueErr(err) {
		return ErrDuplicate
	}
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrInvalidState
	}
	return nil
}

// MarkGamePlaying transitions a pending game to playing.
func (s *Store) MarkGamePlaying(gameID int64) error {
	_, err := s.db.Exec(`UPDATE games SET status = ? WHERE id = ? AND status = ? AND deleted = 0`, StatusPlaying, gameID, StatusPending)
	return err
}

// CompleteGame finalizes a game with its outcome and metadata.
func (s *Store) CompleteGame(gameID int64, result, termination, opening string, movesCount int, completedAt time.Time) error {
	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}
	res, err := s.db.Exec(`
		UPDATE games
		SET status = ?, result = ?, termination = ?, opening = ?, moves_count = ?, completed_at = ?
		WHERE id = ? AND deleted = 0 AND status IN (?, ?, ?)
	`, StatusCompleted, result, termination, strings.TrimSpace(opening), movesCount, formatDBTime(completedAt),
		gameID, StatusPending, StatusPlaying, StatusChallenged)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return ErrInvalidState
	}
	return nil
}

// UpdateGameAdmin lets web admin edit outcome, time control, or opening of a game.
func (s *Store) UpdateGameAdmin(gameID int64, whiteID, blackID int64, result, termination, timeControl, opening string) error {
	_, err := s.db.Exec(`
		UPDATE games
		SET white_id = ?, black_id = ?, status = ?, result = ?, termination = ?, time_control = ?, opening = ?,
		    completed_at = COALESCE(completed_at, datetime('now'))
		WHERE id = ?
	`, whiteID, blackID, StatusCompleted, result, termination, timeControl, strings.TrimSpace(opening), gameID)
	return err
}

// CancelOrAbortGame marks a pending/open/challenged game as cancelled or aborted.
func (s *Store) CancelOrAbortGame(gameID int64, status string) error {
	_, err := s.db.Exec(`
		UPDATE games SET status = ? WHERE id = ? AND status IN (?, ?, ?, ?)
	`, status, gameID, StatusOpen, StatusChallenged, StatusPending, StatusPlaying)
	return err
}

// SetGameDeleted soft-deletes or restores a game.
func (s *Store) SetGameDeleted(gameID int64, deleted bool) error {
	_, err := s.db.Exec(`UPDATE games SET deleted = ? WHERE id = ?`, boolInt(deleted), gameID)
	if isUniqueErr(err) {
		return ErrDuplicate
	}
	return err
}

// ActiveWatchedGames returns all non-deleted games in pending or playing status with a lichess_id.
func (s *Store) ActiveWatchedGames() ([]Game, error) {
	rows, err := s.db.Query(`
		SELECT `+gameCols+` FROM games
		WHERE deleted = 0 AND lichess_id != '' AND status IN (?, ?)
		ORDER BY id
	`, StatusPending, StatusPlaying)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Game
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

// ListGames returns games in a chat, newest first.
func (s *Store) ListGames(chatID int64, includeDeleted bool, limit int) ([]Game, error) {
	q := `SELECT ` + gameCols + ` FROM games WHERE chat_id = ?`
	if !includeDeleted {
		q += ` AND deleted = 0 AND status = 'completed'`
	}
	q += ` ORDER BY COALESCE(completed_at, created_at) DESC, id DESC`
	if limit > 0 {
		q += ` LIMIT ?`
	}
	var rows *sql.Rows
	var err error
	if limit > 0 {
		rows, err = s.db.Query(q, chatID, limit)
	} else {
		rows, err = s.db.Query(q, chatID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Game
	for rows.Next() {
		g, err := scanGame(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *g)
	}
	return out, rows.Err()
}

// LastOpponentID returns the opponent ID from playerID's most recent completed game (0 if none).
func (s *Store) LastOpponentID(chatID, playerID int64) (int64, error) {
	var w, b int64
	err := s.db.QueryRow(`
		SELECT white_id, black_id FROM games
		WHERE chat_id = ? AND deleted = 0 AND status = 'completed'
		  AND (white_id = ? OR black_id = ?)
		ORDER BY COALESCE(completed_at, created_at) DESC, id DESC
		LIMIT 1
	`, chatID, playerID, playerID).Scan(&w, &b)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	if w == playerID {
		return b, nil
	}
	return w, nil
}
