# Chess Table Bot — task runner (just)
set dotenv-load := false

default:
    @just --list

# --- Server bootstrap & autodeploy ---

# First-time setup: copy .env.example if missing, build & launch container
launch:
    @if [ ! -f .env ]; then cp .env.example .env && echo "Created .env — fill BOT_TOKEN first, then re-run: just launch"; exit 1; fi
    COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev) docker compose up -d --build --force-recreate
    docker compose logs --tail 20 bot

# Pull main, rebuild and recreate container immediately
apply:
    git pull --ff-only origin main
    COMMIT=$(git rev-parse --short HEAD) docker compose up -d --build --force-recreate
    docker compose logs --tail 20 bot

# Clean rebuild (--no-cache) and recreate
rebuild:
    COMMIT=$(git rev-parse --short HEAD 2>/dev/null || echo dev) docker compose build --no-cache bot
    docker compose up -d --force-recreate bot

# Install 5-minute cron job for deploy/autodeploy.sh (idempotent)
install-autodeploy interval="*/5 * * * *":
    #!/usr/bin/env bash
    set -euo pipefail
    chmod +x deploy/autodeploy.sh
    ROOT="$(pwd)"
    LINE="{{interval}} ${ROOT}/deploy/autodeploy.sh >> ${ROOT}/deploy/autodeploy.log 2>&1"
    (crontab -l 2>/dev/null | grep -v "${ROOT}/deploy/autodeploy.sh" || true; echo "$LINE") | crontab -
    echo "Installed cron: $LINE"

# Remove autodeploy cron job
uninstall-autodeploy:
    #!/usr/bin/env bash
    set -euo pipefail
    ROOT="$(pwd)"
    (crontab -l 2>/dev/null | grep -v "${ROOT}/deploy/autodeploy.sh" || true) | crontab -
    echo "Removed autodeploy cron for ${ROOT}"

# Trigger autodeploy script manually right now
autodeploy-now:
    ./deploy/autodeploy.sh

# Follow autodeploy logs
autodeploy-log:
    tail -n 50 -f deploy/autodeploy.log

# --- Operations ---

logs:
    docker compose logs -f bot

ps:
    docker compose ps

restart:
    docker compose restart bot

down:
    docker compose down

# --- Development & CI (runs in Docker Go 1.25 container) ---

check:
    docker run --rm -v "$PWD":/src -w /src golang:1.25-alpine sh -c 'test -z "$(gofmt -l cmd internal)" && go build ./... && go vet ./... && go test ./...'

test:
    docker run --rm -v "$PWD":/src -w /src golang:1.25-alpine go test -v ./...

fmt:
    docker run --rm -v "$PWD":/src -w /src golang:1.25-alpine gofmt -w cmd internal
