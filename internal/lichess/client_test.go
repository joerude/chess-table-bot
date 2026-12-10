package lichess

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestParseGameID(t *testing.T) {
	cases := map[string]string{
		"https://lichess.org/AbCd1234":              "AbCd1234",
		"https://lichess.org/AbCd1234/black":        "AbCd1234",
		"https://lichess.org/AbCd1234EfGh":          "AbCd1234",
		"http://lichess.org/game/export/AbCd1234?a": "AbCd1234",
		"AbCd1234":     "AbCd1234",
		"AbCd1234EfGh": "AbCd1234",
		"not-a-game":   "",
	}
	for in, want := range cases {
		if got := ParseGameID(in); got != want {
			t.Errorf("ParseGameID(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestClientEndpoints(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/user/Magnus":
			w.Write([]byte(`{"id":"magnus","username":"Magnus","perfs":{"blitz":{"rating":2850},"rapid":{"rating":2800}}}`))
		case "/api/user/nobody":
			w.WriteHeader(http.StatusNotFound)
		case "/api/challenge/open":
			if err := r.ParseForm(); err != nil {
				t.Errorf("parse form: %v", err)
			}
			if r.FormValue("users") != "Alice,Bob" || r.FormValue("clock.limit") != "300" || r.FormValue("rated") != "false" {
				t.Errorf("unexpected form: %v", r.Form)
			}
			w.Write([]byte(`{"challenge":{"id":"XyZ12345","url":"https://lichess.org/XyZ12345"},"urlWhite":"https://lichess.org/XyZ12345?color=white","urlBlack":"https://lichess.org/XyZ12345?color=black"}`))
		case "/game/export/XyZ12345":
			w.Write([]byte(`{
				"id":"XyZ12345","rated":false,"speed":"blitz","status":"mate","winner":"white",
				"createdAt":1700000000000,"lastMoveAt":1700000300000,
				"moves":"e4 e5 Qh5 Nc6 Bc4 Nf6 Qxf7",
				"opening":{"name":"King's Pawn Game"},
				"clock":{"initial":300,"increment":0},
				"players":{"white":{"user":{"name":"Alice"}},"black":{"user":{"name":"Bob"}}}
			}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cl := &Client{BaseURL: srv.URL, HTTP: srv.Client()}
	ctx := context.Background()

	u, err := cl.ValidateUser(ctx, "Magnus")
	if err != nil || u.Username != "Magnus" || u.BlitzRating != 2850 {
		t.Fatalf("ValidateUser: %+v, %v", u, err)
	}
	if _, err := cl.ValidateUser(ctx, "nobody"); err != ErrUserNotFound {
		t.Fatalf("expected ErrUserNotFound, got %v", err)
	}

	ch, err := cl.CreateOpenChallenge(ctx, ChallengeRequest{
		LimitSecs: 300, IncSecs: 0, Rated: false, WhiteNick: "Alice", BlackNick: "Bob",
	})
	if err != nil || ch.ID != "XyZ12345" || ch.URL != "https://lichess.org/XyZ12345" {
		t.Fatalf("CreateOpenChallenge: %+v, %v", ch, err)
	}

	g, err := cl.GetGame(ctx, "https://lichess.org/XyZ12345/black")
	if err != nil {
		t.Fatalf("GetGame: %v", err)
	}
	if !g.IsFinished() || g.DomainResult() != "white" || g.MovesCount != 4 || g.Opening != "King's Pawn Game" || g.TimeControlCode() != "5+0" {
		t.Fatalf("unexpected game export: %+v", g)
	}
}
