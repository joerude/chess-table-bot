package storage

import (
	"database/sql"
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"
)

//go:embed schema.sql
var schemaSQL string

var (
	ErrNotFound     = errors.New("storage: not found")
	ErrNickTaken    = errors.New("storage: lichess nick already registered")
	ErrDuplicate    = errors.New("storage: duplicate game")
	ErrInvalidState = errors.New("storage: invalid state transition")
)

// Store wraps a single-writer SQLite database connection.
type Store struct {
	db   *sql.DB
	path string
}

// Chat holds per-chat settings.
type Chat struct {
	ChatID       int64
	Title        string
	TZ           string
	DefaultTC    string
	RatedDefault bool
	CardsEnabled bool
	WeeklyDigest bool
	ThreadID     int // 0 = whole group; >0 = bound to a single Telegram Forum topic
}

// Open initializes SQLite (WAL, single open connection) and applies schema.sql.
func Open(path string) (*Store, error) {
	if path != ":memory:" && !strings.HasPrefix(path, "file:") {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("mkdir db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	// SQLite WAL with a single writer connection eliminates SQLITE_BUSY races.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	for _, pragma := range []string{
		"PRAGMA journal_mode=WAL;",
		"PRAGMA foreign_keys=ON;",
		"PRAGMA busy_timeout=5000;",
	} {
		if _, err := db.Exec(pragma); err != nil {
			db.Close()
			return nil, fmt.Errorf("pragma %q: %w", pragma, err)
		}
	}
	if _, err := db.Exec(schemaSQL); err != nil {
		db.Close()
		return nil, fmt.Errorf("apply schema: %w", err)
	}
	// Idempotent migrations for databases created before newer columns existed.
	if _, err := db.Exec(`ALTER TABLE chats ADD COLUMN thread_id INTEGER NOT NULL DEFAULT 0`); err != nil && !strings.Contains(err.Error(), "duplicate column") {
		db.Close()
		return nil, fmt.Errorf("migrate chats.thread_id: %w", err)
	}
	return &Store{db: db, path: path}, nil
}

// Close closes the underlying database.
func (s *Store) Close() error {
	return s.db.Close()
}

// Path returns the configured database path.
func (s *Store) Path() string {
	return s.path
}

// BackupTo writes a consistent WAL-safe SQLite snapshot using VACUUM INTO.
func (s *Store) BackupTo(dst string) error {
	_ = os.Remove(dst)
	quoted := strings.ReplaceAll(dst, "'", "''")
	_, err := s.db.Exec(fmt.Sprintf("VACUUM INTO '%s'", quoted))
	return err
}

// EnsureChat registers or updates a chat's title and returns its settings.
func (s *Store) EnsureChat(chatID int64, title string) (*Chat, error) {
	_, err := s.db.Exec(`
		INSERT INTO chats(chat_id, title) VALUES(?, ?)
		ON CONFLICT(chat_id) DO UPDATE SET title = CASE WHEN excluded.title != '' THEN excluded.title ELSE chats.title END
	`, chatID, strings.TrimSpace(title))
	if err != nil {
		return nil, err
	}
	return s.GetChat(chatID)
}

// GetChat loads a chat's settings.
func (s *Store) GetChat(chatID int64) (*Chat, error) {
	var c Chat
	var rated, cards, weekly int
	err := s.db.QueryRow(`
		SELECT chat_id, title, tz, default_tc, rated_default, cards_enabled, weekly_digest, thread_id
		FROM chats WHERE chat_id = ?
	`, chatID).Scan(&c.ChatID, &c.Title, &c.TZ, &c.DefaultTC, &rated, &cards, &weekly, &c.ThreadID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	c.RatedDefault = rated != 0
	c.CardsEnabled = cards != 0
	c.WeeklyDigest = weekly != 0
	return &c, nil
}

// ListChats returns all registered chats.
func (s *Store) ListChats() ([]Chat, error) {
	rows, err := s.db.Query(`
		SELECT chat_id, title, tz, default_tc, rated_default, cards_enabled, weekly_digest, thread_id
		FROM chats ORDER BY chat_id
	`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Chat
	for rows.Next() {
		var c Chat
		var rated, cards, weekly int
		if err := rows.Scan(&c.ChatID, &c.Title, &c.TZ, &c.DefaultTC, &rated, &cards, &weekly, &c.ThreadID); err != nil {
			return nil, err
		}
		c.RatedDefault = rated != 0
		c.CardsEnabled = cards != 0
		c.WeeklyDigest = weekly != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// UpdateChat updates mutable chat settings.
func (s *Store) UpdateChat(c Chat) error {
	_, err := s.db.Exec(`
		UPDATE chats
		SET tz = ?, default_tc = ?, rated_default = ?, cards_enabled = ?, weekly_digest = ?, thread_id = ?
		WHERE chat_id = ?
	`, c.TZ, c.DefaultTC, boolInt(c.RatedDefault), boolInt(c.CardsEnabled), boolInt(c.WeeklyDigest), c.ThreadID, c.ChatID)
	return err
}

// GetState reads a key from bot_state (empty string if missing).
func (s *Store) GetState(key string) (string, error) {
	var v string
	err := s.db.QueryRow(`SELECT value FROM bot_state WHERE key = ?`, key).Scan(&v)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return v, err
}

// SetState upserts a key in bot_state.
func (s *Store) SetState(key, value string) error {
	_, err := s.db.Exec(`
		INSERT INTO bot_state(key, value) VALUES(?, ?)
		ON CONFLICT(key) DO UPDATE SET value = excluded.value
	`, key, value)
	return err
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func parseDBTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02 15:04:05",
		"2006-01-02T15:04:05",
	} {
		if t, err := time.Parse(layout, s); err == nil {
			return t.UTC()
		}
	}
	return time.Time{}
}

func formatDBTime(t time.Time) string {
	if t.IsZero() {
		t = time.Now().UTC()
	}
	return t.UTC().Format(time.RFC3339)
}

func isUniqueErr(err error) bool {
	if err == nil {
		return false
	}
	return strings.Contains(err.Error(), "UNIQUE constraint failed")
}
