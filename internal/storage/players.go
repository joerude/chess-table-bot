package storage

import (
	"database/sql"
	"errors"
	"strings"
)

// Player represents a league participant in a chat.
type Player struct {
	ID          int64
	ChatID      int64
	TgID        int64 // 0 when pre-added via web admin before Telegram interaction
	Username    string
	DisplayName string
	LichessNick string
	Phrase      string
	Active      bool
}

func scanPlayer(scanner interface{ Scan(...any) error }) (*Player, error) {
	var p Player
	var tgID sql.NullInt64
	var active int
	err := scanner.Scan(&p.ID, &p.ChatID, &tgID, &p.Username, &p.DisplayName, &p.LichessNick, &p.Phrase, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	if tgID.Valid {
		p.TgID = tgID.Int64
	}
	p.Active = active != 0
	return &p, nil
}

const playerCols = `id, chat_id, tg_id, username, display_name, lichess_nick, phrase, active`

// UpsertPlayerByTg registers or updates a player from a Telegram user event.
// If lichessNick is non-empty, it also sets/updates their Lichess nickname (and links to an admin pre-added row with matching nick if tg_id was NULL).
func (s *Store) UpsertPlayerByTg(chatID, tgID int64, username, displayName, lichessNick string) (*Player, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	displayName = strings.TrimSpace(displayName)
	lichessNick = strings.TrimSpace(lichessNick)
	if displayName == "" {
		if username != "" {
			displayName = username
		} else {
			displayName = lichessNick
		}
	}

	// Check if already registered by tg_id.
	existing, err := s.PlayerByTg(chatID, tgID)
	if err != nil && !errors.Is(err, ErrNotFound) {
		return nil, err
	}
	if existing != nil {
		newNick := existing.LichessNick
		if lichessNick != "" {
			newNick = lichessNick
		}
		newName := existing.DisplayName
		if displayName != "" && existing.DisplayName == "" {
			newName = displayName
		}
		_, err = s.db.Exec(`
			UPDATE players SET username = ?, display_name = ?, lichess_nick = ?, active = 1
			WHERE id = ?
		`, username, newName, newNick, existing.ID)
		if isUniqueErr(err) {
			return nil, ErrNickTaken
		}
		if err != nil {
			return nil, err
		}
		return s.PlayerByID(existing.ID)
	}

	// If admin pre-added a player with this Lichess nick and no tg_id yet, claim that row!
	if lichessNick != "" {
		pre, err := s.PlayerByLichessNick(chatID, lichessNick)
		if err == nil && pre.TgID == 0 {
			_, err = s.db.Exec(`
				UPDATE players SET tg_id = ?, username = ?, display_name = CASE WHEN display_name = '' THEN ? ELSE display_name END, lichess_nick = ?, active = 1
				WHERE id = ?
			`, tgID, username, displayName, lichessNick, pre.ID)
			if err != nil {
				return nil, err
			}
			return s.PlayerByID(pre.ID)
		}
	}

	var tgParam any
	if tgID != 0 {
		tgParam = tgID
	}
	res, err := s.db.Exec(`
		INSERT INTO players(chat_id, tg_id, username, display_name, lichess_nick, active)
		VALUES(?, ?, ?, ?, ?, 1)
	`, chatID, tgParam, username, displayName, lichessNick)
	if isUniqueErr(err) {
		return nil, ErrNickTaken
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.PlayerByID(id)
}

// CreateAdminPlayer adds a player from the web admin (tgID optional).
func (s *Store) CreateAdminPlayer(chatID int64, displayName, lichessNick string) (*Player, error) {
	displayName = strings.TrimSpace(displayName)
	lichessNick = strings.TrimSpace(lichessNick)
	if displayName == "" {
		displayName = lichessNick
	}
	res, err := s.db.Exec(`
		INSERT INTO players(chat_id, display_name, lichess_nick, active)
		VALUES(?, ?, ?, 1)
	`, chatID, displayName, lichessNick)
	if isUniqueErr(err) {
		return nil, ErrNickTaken
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.PlayerByID(id)
}

// UpdatePlayer updates display name, Lichess nick, phrase, and active status.
func (s *Store) UpdatePlayer(id int64, displayName, lichessNick, phrase string, active bool) error {
	_, err := s.db.Exec(`
		UPDATE players SET display_name = ?, lichess_nick = ?, phrase = ?, active = ?
		WHERE id = ?
	`, strings.TrimSpace(displayName), strings.TrimSpace(lichessNick), strings.TrimSpace(phrase), boolInt(active), id)
	if isUniqueErr(err) {
		return ErrNickTaken
	}
	return err
}

// SetPlayerPhrase updates a player's victory motto.
func (s *Store) SetPlayerPhrase(playerID int64, phrase string) error {
	_, err := s.db.Exec(`UPDATE players SET phrase = ? WHERE id = ?`, strings.TrimSpace(phrase), playerID)
	return err
}

// SetPlayerActive toggles a player's active flag (soft-remove keeps history).
func (s *Store) SetPlayerActive(playerID int64, active bool) error {
	_, err := s.db.Exec(`UPDATE players SET active = ? WHERE id = ?`, boolInt(active), playerID)
	return err
}

// PlayerByID fetches a player by primary key.
func (s *Store) PlayerByID(id int64) (*Player, error) {
	return scanPlayer(s.db.QueryRow(`SELECT `+playerCols+` FROM players WHERE id = ?`, id))
}

// PlayerByTg fetches a player by chat + Telegram user ID.
func (s *Store) PlayerByTg(chatID, tgID int64) (*Player, error) {
	return scanPlayer(s.db.QueryRow(`SELECT `+playerCols+` FROM players WHERE chat_id = ? AND tg_id = ?`, chatID, tgID))
}

// PlayerByLichessNick fetches a player by case-insensitive Lichess username.
func (s *Store) PlayerByLichessNick(chatID int64, nick string) (*Player, error) {
	return scanPlayer(s.db.QueryRow(`SELECT `+playerCols+` FROM players WHERE chat_id = ? AND lower(lichess_nick) = lower(?)`, chatID, strings.TrimSpace(nick)))
}

// PlayerByUsernameOrName matches a player by @username, Lichess nick, or display name (case-insensitive).
func (s *Store) PlayerByUsernameOrName(chatID int64, query string) (*Player, error) {
	q := strings.TrimPrefix(strings.TrimSpace(query), "@")
	if q == "" {
		return nil, ErrNotFound
	}
	return scanPlayer(s.db.QueryRow(`
		SELECT `+playerCols+` FROM players
		WHERE chat_id = ? AND active = 1
		  AND (lower(username) = lower(?) OR lower(lichess_nick) = lower(?) OR lower(display_name) = lower(?))
		LIMIT 1
	`, chatID, q, q, q))
}

// ListPlayers returns players in a chat (activeOnly=true filters out soft-removed players).
func (s *Store) ListPlayers(chatID int64, activeOnly bool) ([]Player, error) {
	q := `SELECT ` + playerCols + ` FROM players WHERE chat_id = ?`
	if activeOnly {
		q += ` AND active = 1`
	}
	q += ` ORDER BY active DESC, lower(display_name), id`
	rows, err := s.db.Query(q, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Player
	for rows.Next() {
		p, err := scanPlayer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}

// PlayerMap returns id -> Player for all players in a chat (including inactive for historical display).
func (s *Store) PlayerMap(chatID int64) (map[int64]Player, map[int64]bool, error) {
	players, err := s.ListPlayers(chatID, false)
	if err != nil {
		return nil, nil, err
	}
	pm := make(map[int64]Player, len(players))
	active := make(map[int64]bool, len(players))
	for _, p := range players {
		pm[p.ID] = p
		if p.Active {
			active[p.ID] = true
		}
	}
	return pm, active, nil
}
