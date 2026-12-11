package storage

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestStoreLifecycle(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "chess.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	const chatID int64 = -10012345
	c, err := st.EnsureChat(chatID, "Bank Chess")
	if err != nil || c.DefaultTC != "5+0" || c.RatedDefault {
		t.Fatalf("EnsureChat: %+v, %v", c, err)
	}

	// Register players & verify case-insensitive unique Lichess nick.
	p1, err := st.UpsertPlayerByTg(chatID, 101, "artur", "Артур", "ArturChess")
	if err != nil {
		t.Fatalf("upsert p1: %v", err)
	}
	if _, err := st.UpsertPlayerByTg(chatID, 102, "dima", "Дима", "arturchess"); !errors.Is(err, ErrNickTaken) {
		t.Fatalf("expected ErrNickTaken, got %v", err)
	}
	// Pre-add via admin, then claim via Telegram!
	pre, err := st.CreateAdminPlayer(chatID, "Дима", "DimaBank")
	if err != nil {
		t.Fatalf("admin add: %v", err)
	}
	p2, err := st.UpsertPlayerByTg(chatID, 102, "dima", "Дима", "DimaBank")
	if err != nil || p2.ID != pre.ID || p2.TgID != 102 {
		t.Fatalf("expected claiming pre-added player %d, got %+v err=%v", pre.ID, p2, err)
	}

	// Open challenge -> accept -> complete.
	g, err := st.CreateGame(Game{
		ChatID:      chatID,
		WhiteID:     p1.ID,
		Status:      StatusOpen,
		TimeControl: "5+0",
		CreatedBy:   p1.ID,
	})
	if err != nil {
		t.Fatalf("create open game: %v", err)
	}
	if err := st.AcceptChallenge(g.ID, p1.ID, p2.ID, "AbCd1234", "https://lichess.org/AbCd1234"); err != nil {
		t.Fatalf("AcceptChallenge: %v", err)
	}
	// Double accept must fail cleanly.
	if err := st.AcceptChallenge(g.ID, p1.ID, p2.ID, "ZyXw9876", "https://lichess.org/ZyXw9876"); !errors.Is(err, ErrInvalidState) {
		t.Fatalf("expected ErrInvalidState on double accept, got %v", err)
	}
	watched, err := st.ActiveWatchedGames()
	if err != nil || len(watched) != 1 {
		t.Fatalf("ActiveWatchedGames: %d, %v", len(watched), err)
	}
	if err := st.CompleteGame(g.ID, "white", "mate", "Sicilian Defense", 24, time.Now().UTC()); err != nil {
		t.Fatalf("CompleteGame: %v", err)
	}

	// Duplicate lichess_id import rejected.
	if _, err := st.CreateGame(Game{
		ChatID: chatID, WhiteID: p1.ID, BlackID: p2.ID, Status: StatusCompleted,
		Result: "white", LichessID: "AbCd1234", Source: "import",
	}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected ErrDuplicate, got %v", err)
	}

	// Soft-delete & restore.
	if err := st.SetGameDeleted(g.ID, true); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	recs, _ := st.CompletedDomainGames(chatID)
	if len(recs) != 0 {
		t.Fatalf("expected 0 completed games after soft-delete, got %d", len(recs))
	}
	if err := st.SetGameDeleted(g.ID, false); err != nil {
		t.Fatalf("restore: %v", err)
	}
	recs, _ = st.CompletedDomainGames(chatID)
	if len(recs) != 1 || recs[0].Opening != "Sicilian Defense" {
		t.Fatalf("unexpected recs after restore: %+v", recs)
	}

	// Pre-add via admin with @username, then auto-claim via ResolveOrClaimByTg!
	pre3, err := st.CreateAdminPlayer(chatID, "Zhoomart", "sebajun777", "@zhoomart_tg")
	if err != nil {
		t.Fatalf("admin add with username: %v", err)
	}
	claimed, err := st.ResolveOrClaimByTg(chatID, 303, "zhoomart_tg")
	if err != nil || claimed.ID != pre3.ID || claimed.TgID != 303 || claimed.LichessNick != "sebajun777" {
		t.Fatalf("expected auto-claim by @username, got %+v err=%v", claimed, err)
	}

	// ThreadID binding persists across updates.
	c.ThreadID = 42
	if err := st.UpdateChat(*c); err != nil {
		t.Fatalf("UpdateChat thread_id: %v", err)
	}
	reloaded, err := st.GetChat(chatID)
	if err != nil || reloaded.ThreadID != 42 {
		t.Fatalf("expected ThreadID 42, got %+v err=%v", reloaded, err)
	}

	// Backup works.
	bak := filepath.Join(t.TempDir(), "backup.db")
	if err := st.BackupTo(bak); err != nil {
		t.Fatalf("BackupTo: %v", err)
	}
}
