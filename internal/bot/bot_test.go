package bot

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/storage"
)

func TestPluralAndAlignRows(t *testing.T) {
	if got := plural(1, "партия", "партии", "партий"); got != "партия" {
		t.Fatalf("got %q", got)
	}
	if got := plural(3, "партия", "партии", "партий"); got != "партии" {
		t.Fatalf("got %q", got)
	}
	if got := plural(11, "партия", "партии", "партий"); got != "партий" {
		t.Fatalf("got %q", got)
	}
	lines := alignRows([][]string{{"Артур", "1040"}, {"Дима", "980"}}, []bool{false, true})
	if len(lines) != 2 || lines[0] != "Артур  1040" || lines[1] != "Дима    980" {
		t.Fatalf("unexpected alignment: %#v", lines)
	}
}

func TestNormalizePhrase(t *testing.T) {
	if p, err := normalizePhrase(`  «Шах   и  мат»  `); err != "" || p != "Шах и мат" {
		t.Fatalf("got %q err=%q", p, err)
	}
	if _, err := normalizePhrase(""); err == "" {
		t.Fatalf("expected error on empty phrase")
	}
	if _, err := normalizePhrase(strings.Repeat("а", 61)); err == "" {
		t.Fatalf("expected error on >60 runes")
	}
}

func TestPlayHubAndResultRendering(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	const chatID int64 = -1001
	_, _ = st.EnsureChat(chatID, "Bank")
	p1, _ := st.UpsertPlayerByTg(chatID, 1, "artur", "Артур", "ArturChess")
	p2, _ := st.UpsertPlayerByTg(chatID, 2, "dima", "Дима", "DimaBank")
	_ = st.SetPlayerPhrase(p1.ID, "Без шансов")
	p1, _ = st.PlayerByID(p1.ID)

	b := &Bot{st: st}
	text, mk := b.buildPlayHub(chatID, p1.ID, "5+0", false)
	if !strings.Contains(text, "5+0") || len(mk.InlineKeyboard) < 3 {
		t.Fatalf("unexpected play hub: text=%q rows=%d", text, len(mk.InlineKeyboard))
	}

	g := &storage.Game{
		ID:          1,
		ChatID:      chatID,
		WhiteID:     p1.ID,
		BlackID:     p2.ID,
		Status:      storage.StatusCompleted,
		Result:      domain.ResultWhite,
		Termination: "mate",
		TimeControl: "5+0",
		Opening:     "Sicilian Defense",
		MovesCount:  18,
		CompletedAt: time.Now().UTC(),
	}
	rec := domain.GameRecord{
		ID: 1, WhiteID: p1.ID, BlackID: p2.ID, Result: domain.ResultWhite,
		Termination: "mate", MovesCount: 18, CompletedAt: g.CompletedAt,
	}
	drama := domain.AnalyzeGameDrama(nil, []domain.GameRecord{rec}, map[int64]bool{p1.ID: true, p2.ID: true}, rec)
	post := formatResultPost(g, *p1, *p2, drama, map[int64]string{p1.ID: p1.DisplayName, p2.ID: p2.DisplayName})
	for _, want := range []string{"Партия #1", "Sicilian Defense", "Миниатюра", "Без шансов"} {
		if !strings.Contains(post, want) {
			t.Errorf("expected %q in result post:\n%s", want, post)
		}
	}
}
