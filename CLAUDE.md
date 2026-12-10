# chess-table-bot: CLAUDE.md

Minimalist Telegram bot for a corporate chess league (bank team, 5–15 players):
1-tap challenges, Lichess open challenges (no OAuth), deterministic ELO replay,
Lineal Belt, H2H stats, pure-Go PNG cards, embedded Web Admin, and pull-based cron autodeploy.

## Stack
- **Go 1.25**, pure-Go SQLite (`modernc.org/sqlite`, WAL, `SetMaxOpenConns(1)`, zero CGO).
- **Patched `third_party/telebot.v3`** (from `sudoku-table-bot`) for Bot API 10 ephemeral messages and button styles.
- **Pure-Go PNG rendering** (`internal/card/` via `golang.org/x/image` + `gofont`, 2x supersampled, zero disk writes).
- **Embedded Web Admin** (`internal/webadmin/` via `net/http` + `embed` HTML templates, Basic Auth, enabled when `ADMIN_PASSWORD` is non-empty).

## Key invariants
- `internal/domain` is a pure leaf package (no SQL/HTTP/Telegram dependencies).
- ELO, Crown 👑, Belt 🥋, H2H, streaks, and badges are computed deterministically by replaying `storage.CompletedDomainGames(chatID)`. Any edit/delete/restore in Telegram or Web Admin is immediately consistent.
- Lichess API requires no per-player OAuth: `POST /api/challenge/open` locks the board to `users=WhiteNick,BlackNick`; `GET /game/export/{id}?opening=true` polls completion.
- `deploy/autodeploy.sh` checks `build <sha>` and `bot started` in container logs; keep both log lines in `cmd/bot/main.go` and `internal/bot/bot.go`.

## Commands
- `just check` — `gofmt`, `go build`, `go vet`, `go test ./...` inside `golang:1.25-alpine`
- `just launch` — initial Docker build & start
- `just apply` — `git pull --ff-only` + rebuild + `--force-recreate`
- `just install-autodeploy` — installs 5-minute cron job for `deploy/autodeploy.sh`
