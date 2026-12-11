CREATE TABLE IF NOT EXISTS chats (
    chat_id       INTEGER PRIMARY KEY,
    title         TEXT NOT NULL DEFAULT '',
    tz            TEXT NOT NULL DEFAULT 'Asia/Bishkek',
    default_tc    TEXT NOT NULL DEFAULT '5+0',
    rated_default INTEGER NOT NULL DEFAULT 0,
    cards_enabled INTEGER NOT NULL DEFAULT 1,
    weekly_digest INTEGER NOT NULL DEFAULT 1,
    thread_id     INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE IF NOT EXISTS players (
    id           INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id      INTEGER NOT NULL,
    tg_id        INTEGER,
    username     TEXT NOT NULL DEFAULT '',
    display_name TEXT NOT NULL,
    lichess_nick TEXT NOT NULL DEFAULT '',
    phrase       TEXT NOT NULL DEFAULT '',
    active       INTEGER NOT NULL DEFAULT 1,
    created_at   TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_players_chat_tg
    ON players(chat_id, tg_id) WHERE tg_id IS NOT NULL AND tg_id != 0;

CREATE UNIQUE INDEX IF NOT EXISTS idx_players_chat_lichess
    ON players(chat_id, lower(lichess_nick)) WHERE lichess_nick != '';

CREATE TABLE IF NOT EXISTS games (
    id            INTEGER PRIMARY KEY AUTOINCREMENT,
    chat_id       INTEGER NOT NULL,
    white_id      INTEGER NOT NULL,
    black_id      INTEGER NOT NULL DEFAULT 0,
    status        TEXT NOT NULL,
    result        TEXT NOT NULL DEFAULT '',
    termination   TEXT NOT NULL DEFAULT '',
    time_control  TEXT NOT NULL DEFAULT '5+0',
    rated         INTEGER NOT NULL DEFAULT 0,
    source        TEXT NOT NULL DEFAULT 'bot',
    lichess_id    TEXT NOT NULL DEFAULT '',
    lichess_url   TEXT NOT NULL DEFAULT '',
    opening       TEXT NOT NULL DEFAULT '',
    moves_count   INTEGER NOT NULL DEFAULT 0,
    post_msg_id   INTEGER NOT NULL DEFAULT 0,
    post_is_photo INTEGER NOT NULL DEFAULT 0,
    created_by    INTEGER NOT NULL DEFAULT 0,
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    completed_at  TEXT,
    deleted       INTEGER NOT NULL DEFAULT 0
);

CREATE INDEX IF NOT EXISTS idx_games_chat_status ON games(chat_id, status, deleted);
CREATE INDEX IF NOT EXISTS idx_games_chat_completed ON games(chat_id, completed_at, id);
CREATE UNIQUE INDEX IF NOT EXISTS idx_games_chat_lichess
    ON games(chat_id, lichess_id) WHERE lichess_id != '' AND deleted = 0;

CREATE TABLE IF NOT EXISTS bot_state (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
