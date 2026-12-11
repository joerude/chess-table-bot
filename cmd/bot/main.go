package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/joerude/chess-table-bot/internal/bot"
	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
	"github.com/joerude/chess-table-bot/internal/webadmin"
)

// commit is stamped at build time via -ldflags "-X main.commit=..." and checked by deploy/autodeploy.sh.
var commit = "dev"

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.Printf("build %s", commit)

	token := strings.TrimSpace(os.Getenv("BOT_TOKEN"))
	if token == "" {
		log.Fatal("BOT_TOKEN is required")
	}

	dbPath := strings.TrimSpace(os.Getenv("DB_PATH"))
	if dbPath == "" {
		dbPath = "./data/chess.db"
	}

	var ownerID int64
	if raw := strings.TrimSpace(os.Getenv("OWNER_TG_ID")); raw != "" {
		id, err := strconv.ParseInt(raw, 10, 64)
		if err != nil {
			log.Fatalf("invalid OWNER_TG_ID %q: %v", raw, err)
		}
		ownerID = id
	}

	st, err := storage.Open(dbPath)
	if err != nil {
		log.Fatalf("open db %s: %v", dbPath, err)
	}
	defer st.Close()

	lichessOffline := strings.EqualFold(strings.TrimSpace(os.Getenv("LICHESS_OFFLINE")), "true") ||
		strings.TrimSpace(os.Getenv("LICHESS_OFFLINE")) == "1"
	lc := lichess.NewClient(
		os.Getenv("LICHESS_TOKEN"),
		lichess.WithProxy(os.Getenv("LICHESS_PROXY")),
		lichess.WithOffline(lichessOffline),
	)
	if lichessOffline {
		log.Printf("lichess api: offline mode enabled (manual 1-tap scoring)")
	}

	adminPass := strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	var adminSrv *webadmin.Server
	if adminPass != "" {
		adminAddr := strings.TrimSpace(os.Getenv("ADMIN_ADDR"))
		if adminAddr == "" {
			adminAddr = ":8080"
		}
		adminSrv, err = webadmin.New(st, lc, webadmin.Config{
			Addr:     adminAddr,
			Username: strings.TrimSpace(os.Getenv("ADMIN_USER")),
			Password: adminPass,
			Commit:   commit,
		})
		if err != nil {
			log.Fatalf("init webadmin: %v", err)
		}
		go func() {
			log.Printf("web admin listening on %s", adminAddr)
			if err := adminSrv.Start(); err != nil {
				log.Printf("web admin stopped: %v", err)
			}
		}()
	}

	b, err := bot.New(st, lc, bot.Config{
		Token:          token,
		OwnerTgID:      ownerID,
		AdminEnabled:   adminSrv != nil,
		AdminPublicURL: strings.TrimSpace(os.Getenv("ADMIN_PUBLIC_URL")),
		Commit:         commit,
	})
	if err != nil {
		log.Fatalf("init bot: %v", err)
	}

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		sig := <-sigCh
		log.Printf("signal %s received, shutting down", sig)
		if adminSrv != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = adminSrv.Shutdown(ctx)
			cancel()
		}
		b.Stop()
	}()

	b.Start()
}
