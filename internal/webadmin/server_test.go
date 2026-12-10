package webadmin

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/joerude/chess-table-bot/internal/lichess"
	"github.com/joerude/chess-table-bot/internal/storage"
)

func TestWebAdminAuthAndCRUD(t *testing.T) {
	st, err := storage.Open(filepath.Join(t.TempDir(), "admin.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer st.Close()

	const chatID int64 = -100555
	_, _ = st.EnsureChat(chatID, "Bank Chess Team")

	srv, err := New(st, lichess.NewClient(""), Config{
		Username: "admin",
		Password: "secret",
		Commit:   "abc123",
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	h := srv.Handler()

	// Health endpoint requires no auth.
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("health status %d", rec.Code)
	}

	// Dashboard requires Basic Auth.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth, got %d", rec.Code)
	}

	// Authenticated dashboard renders.
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.SetBasicAuth("admin", "secret")
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Chess Table Admin") {
		t.Fatalf("dashboard failed: %d", rec.Code)
	}

	// Create 2 players via admin form.
	for _, pair := range [][2]string{{"Артур", "ArturBank"}, {"Дима", "DimaBank"}} {
		form := url.Values{"chat_id": {"-100555"}, "display_name": {pair[0]}, "lichess_nick": {pair[1]}}
		r := httptest.NewRequest(http.MethodPost, "/players/create", strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.SetBasicAuth("admin", "secret")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusSeeOther {
			t.Fatalf("player create %s: got %d", pair[0], w.Code)
		}
	}

	players, _ := st.ListPlayers(chatID, true)
	if len(players) != 2 {
		t.Fatalf("expected 2 players, got %d", len(players))
	}

	// Create manual OTB game via admin form.
	form := url.Values{
		"chat_id": {"-100555"}, "white_id": {"1"}, "black_id": {"2"},
		"result": {"white"}, "time_control": {"OTB"}, "opening": {"London System"},
	}
	r := httptest.NewRequest(http.MethodPost, "/games/create", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth("admin", "secret")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther {
		t.Fatalf("game create: got %d", w.Code)
	}

	games, _ := st.CompletedDomainGames(chatID)
	if len(games) != 1 || games[0].Opening != "London System" {
		t.Fatalf("unexpected games: %+v", games)
	}
}
