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
// If lichessNick is non-empty, it sets/updates their Lichess nickname.
// If displayName is non-empty and forceName is true, it overwrites display_name.
// It also auto-claims an admin pre-added row matching lichessNick or @username when tg_id was NULL.
func (s *Store) UpsertPlayerByTg(chatID, tgID int64, username, displayName, lichessNick string) (*Player, error) {
	return s.upsertPlayerByTg(chatID, tgID, username, displayName, lichessNick, false)
}

// UpsertPlayerByTgWithName is like UpsertPlayerByTg, overwriting display_name when non-empty.
func (s *Store) UpsertPlayerByTgWithName(chatID, tgID int64, username, displayName, lichessNick string) (*Player, error) {
	return s.upsertPlayerByTg(chatID, tgID, username, displayName, lichessNick, displayName != "")
}

func (s *Store) upsertPlayerByTg(chatID, tgID int64, username, displayName, lichessNick string, forceName bool) (*Player, error) {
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
		if forceName || (displayName != "" && existing.DisplayName == "") {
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

	// If admin pre-added a player with this Lichess nick or @username and no tg_id yet, claim that row.
	if lichessNick != "" {
		if pre, err := s.PlayerByLichessNick(chatID, lichessNick); err == nil && pre.TgID == 0 {
			newName := pre.DisplayName
			if forceName || newName == "" {
				newName = displayName
			}
			_, err = s.db.Exec(`
				UPDATE players SET tg_id = ?, username = CASE WHEN ? != '' THEN ? ELSE username END, display_name = ?, lichess_nick = ?, active = 1
				WHERE id = ?
			`, tgID, username, username, newName, lichessNick, pre.ID)
			if err != nil {
				return nil, err
			}
			return s.PlayerByID(pre.ID)
		}
	}
	if username != "" {
		if pre, err := s.claimPreAddedByUsername(chatID, tgID, username, displayName, lichessNick, forceName); err == nil && pre != nil {
			return pre, nil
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

func (s *Store) claimPreAddedByUsername(chatID, tgID int64, username, displayName, lichessNick string, forceName bool) (*Player, error) {
	pre, err := scanPlayer(s.db.QueryRow(`
		SELECT `+playerCols+` FROM players
		WHERE chat_id = ? AND (tg_id IS NULL OR tg_id = 0) AND lower(username) = lower(?)
		LIMIT 1
	`, chatID, strings.TrimPrefix(strings.TrimSpace(username), "@")))
	if err != nil {
		return nil, err
	}
	newNick := pre.LichessNick
	if lichessNick != "" {
		newNick = lichessNick
	}
	newName := pre.DisplayName
	if forceName || newName == "" {
		newName = displayName
	}
	_, err = s.db.Exec(`
		UPDATE players SET tg_id = ?, display_name = ?, lichess_nick = ?, active = 1 WHERE id = ?
	`, tgID, newName, newNick, pre.ID)
	if isUniqueErr(err) {
		return nil, ErrNickTaken
	}
	if err != nil {
		return nil, err
	}
	return s.PlayerByID(pre.ID)
}

// ResolveOrClaimByTg finds a player by tg_id, or auto-binds an admin pre-added row matching @username.
func (s *Store) ResolveOrClaimByTg(chatID, tgID int64, username string) (*Player, error) {
	p, err := s.PlayerByTg(chatID, tgID)
	if err == nil {
		if username != "" && !strings.EqualFold(p.Username, strings.TrimPrefix(username, "@")) {
			_, _ = s.db.Exec(`UPDATE players SET username = ? WHERE id = ?`, strings.TrimPrefix(username, "@"), p.ID)
			p.Username = strings.TrimPrefix(username, "@")
		}
		return p, nil
	}
	if !errors.Is(err, ErrNotFound) || strings.TrimSpace(username) == "" {
		return nil, err
	}
	return s.claimPreAddedByUsername(chatID, tgID, username, "", "", false)
}

// CreateAdminPlayer adds a player from the web admin (tgID optional, username optional).
func (s *Store) CreateAdminPlayer(chatID int64, displayName, lichessNick string, tgUsername ...string) (*Player, error) {
	displayName = strings.TrimSpace(displayName)
	lichessNick = strings.TrimSpace(lichessNick)
	var uname string
	if len(tgUsername) > 0 {
		uname = strings.TrimPrefix(strings.TrimSpace(tgUsername[0]), "@")
	}
	if displayName == "" {
		displayName = lichessNick
	}
	res, err := s.db.Exec(`
		INSERT INTO players(chat_id, username, display_name, lichess_nick, active)
		VALUES(?, ?, ?, ?, 1)
	`, chatID, uname, displayName, lichessNick)
	if isUniqueErr(err) {
		return nil, ErrNickTaken
	}
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return s.PlayerByID(id)
}

// UpdatePlayer updates display name, Lichess nick, Telegram @username, phrase, and active status.
func (s *Store) UpdatePlayer(id int64, displayName, lichessNick, phrase string, active bool, tgUsername ...string) error {
	if len(tgUsername) > 0 {
		uname := strings.TrimPrefix(strings.TrimSpace(tgUsername[0]), "@")
		_, err := s.db.Exec(`
			UPDATE players SET display_name = ?, lichess_nick = ?, username = ?, phrase = ?, active = ?
			WHERE id = ?
		`, strings.TrimSpace(displayName), strings.TrimSpace(lichessNick), uname, strings.TrimSpace(phrase), boolInt(active), id)
		if isUniqueErr(err) {
			return ErrNickTaken
		}
		return err
	}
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
