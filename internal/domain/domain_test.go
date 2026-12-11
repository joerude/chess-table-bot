package domain

import (
	"testing"
	"time"
)

func TestComputeRatingsAndCrownTieBreak(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	games := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite, CompletedAt: t0},
		{ID: 2, WhiteID: 2, BlackID: 1, Result: ResultDraw, CompletedAt: t0.Add(time.Minute)},
	}
	rs := ComputeRatings(games, map[int64]bool{1: true, 2: true})
	if rs.CrownID != 1 {
		t.Fatalf("expected crown 1, got %d", rs.CrownID)
	}
	if rs.ByPlayer[1].Rating <= StartRating || rs.ByPlayer[2].Rating >= StartRating {
		t.Fatalf("unexpected ratings: p1=%d p2=%d", rs.ByPlayer[1].Rating, rs.ByPlayer[2].Rating)
	}
	if rs.ByPlayer[1].Wins != 1 || rs.ByPlayer[1].Draws != 1 || rs.ByPlayer[1].Streak != 0 {
		t.Fatalf("unexpected stats for p1: %+v", rs.ByPlayer[1])
	}
	// Player 2 beats player 1 back to tie or overtake; check incumbent crown retention on exact tie.
	tied := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite, CompletedAt: t0},
		{ID: 2, WhiteID: 3, BlackID: 4, Result: ResultWhite, CompletedAt: t0.Add(time.Minute)},
	}
	rsTie := ComputeRatings(tied, map[int64]bool{1: true, 2: true, 3: true, 4: true})
	if rsTie.ByPlayer[1].Rating != rsTie.ByPlayer[3].Rating {
		t.Fatalf("expected equal ratings for 1 and 3")
	}
	if rsTie.CrownID != 1 {
		t.Fatalf("expected incumbent crown 1 to hold on tie, got %d", rsTie.CrownID)
	}
}

func TestComputeBeltAndDrawDefense(t *testing.T) {
	games := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite}, // 1 becomes champ (0 defs)
		{ID: 2, WhiteID: 1, BlackID: 3, Result: ResultDraw},  // draw defends! (1 def)
		{ID: 3, WhiteID: 3, BlackID: 1, Result: ResultBlack}, // 1 wins (2 defs)
		{ID: 4, WhiteID: 1, BlackID: 2, Result: ResultWhite}, // 1 wins (3 defs)
		{ID: 5, WhiteID: 2, BlackID: 1, Result: ResultWhite}, // 2 takes belt!
	}
	b := ComputeBelt(games, map[int64]bool{1: true, 2: true, 3: true})
	if b.HolderID != 2 || b.Defenses != 0 || b.TitleChanges != 1 {
		t.Fatalf("unexpected belt: %+v", b)
	}
	if b.MaxDefenses[1] != 3 {
		t.Fatalf("expected max defenses 3 for player 1, got %d", b.MaxDefenses[1])
	}
	// If holder becomes inactive, belt goes vacant.
	bVac := ComputeBelt(games, map[int64]bool{1: true, 3: true})
	if bVac.HolderID != 0 {
		t.Fatalf("expected vacant belt when holder inactive, got %d", bVac.HolderID)
	}
}

func TestH2HAndColorAlternation(t *testing.T) {
	games := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite},
		{ID: 2, WhiteID: 2, BlackID: 1, Result: ResultBlack},
		{ID: 3, WhiteID: 1, BlackID: 2, Result: ResultDraw},
	}
	h := ComputeH2H(games, 1, 2)
	if h.WinsA != 2 || h.Draws != 1 || h.WinsB != 0 || h.StreakLen != 0 {
		t.Fatalf("unexpected h2h: %+v", h)
	}
	w, b := AssignColors(games, 1, 2, 0)
	if w != 2 || b != 1 {
		t.Fatalf("expected flipped colors (2 white, 1 black), got %d vs %d", w, b)
	}
}

func TestPickRandomOpponentAvoidsLast(t *testing.T) {
	active := []int64{1, 2, 3}
	got, ok := PickRandomOpponent(1, active, 2, func(n int) int { return 0 })
	if !ok || got != 3 {
		t.Fatalf("expected 3 (avoiding last opp 2), got %d ok=%v", got, ok)
	}
	// Only 1 other active player: must pick them even if lastOppID matches.
	got2, ok2 := PickRandomOpponent(1, []int64{1, 2}, 2, func(n int) int { return 0 })
	if !ok2 || got2 != 2 {
		t.Fatalf("expected 2, got %d ok=%v", got2, ok2)
	}
}

func TestAnalyzeGameDramaUpsetStopKranMiniature(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	// Build a big ELO gap + 3-game streak for player 1.
	before := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite, CompletedAt: t0},
		{ID: 2, WhiteID: 2, BlackID: 1, Result: ResultBlack, CompletedAt: t0.Add(time.Minute)},
		{ID: 3, WhiteID: 1, BlackID: 2, Result: ResultWhite, CompletedAt: t0.Add(2 * time.Minute)},
	}
	// Player 2 pulls off a 16-move checkmate upset against player 1!
	upsetGame := GameRecord{
		ID:          4,
		WhiteID:     2,
		BlackID:     1,
		Result:      ResultWhite,
		Termination: "mate",
		MovesCount:  16,
		CompletedAt: t0.Add(3 * time.Minute),
	}
	all := append(append([]GameRecord(nil), before...), upsetGame)
	active := map[int64]bool{1: true, 2: true}
	drama := AnalyzeGameDrama(before, all, active, upsetGame)

	if !drama.Upset {
		t.Fatalf("expected upset (before diff: p1=%d p2=%d)", drama.BlackBefore, drama.WhiteBefore)
	}
	if drama.BrokenStreak != 3 {
		t.Fatalf("expected broken streak 3, got %d", drama.BrokenStreak)
	}
	if !drama.Miniature {
		t.Fatalf("expected miniature for 16-move mate")
	}
	if !drama.BeltChanged || drama.BeltHolderID != 2 {
		t.Fatalf("expected belt change to player 2, got %+v", drama)
	}
	if drama.Reaction != "👑" {
		t.Fatalf("expected crown reaction on belt change, got %q", drama.Reaction)
	}
	if len(drama.NewBadgesW) < 3 {
		t.Fatalf("expected first_win + giant_slayer + miniature badges for winner, got %+v", drama.NewBadgesW)
	}
}

func TestPerSpeedRatingPools(t *testing.T) {
	games := []GameRecord{
		{ID: 1, WhiteID: 1, BlackID: 2, Result: ResultWhite, TimeControl: "1+0"},  // Bullet
		{ID: 2, WhiteID: 1, BlackID: 2, Result: ResultBlack, TimeControl: "5+0"},  // Blitz
		{ID: 3, WhiteID: 1, BlackID: 2, Result: ResultWhite, TimeControl: "10+0"}, // Rapid
	}
	active := map[int64]bool{1: true, 2: true}
	bullet := ComputeRatingsBySpeed(games, active, SpeedBullet)
	blitz := ComputeRatingsBySpeed(games, active, SpeedBlitz)
	rapid := ComputeRatingsBySpeed(games, active, SpeedRapid)

	if bullet.CrownID != 1 || blitz.CrownID != 2 || rapid.CrownID != 1 {
		t.Fatalf("expected separate leaders (bullet=1 blitz=2 rapid=1), got %d/%d/%d", bullet.CrownID, blitz.CrownID, rapid.CrownID)
	}
	if bullet.ByPlayer[1].Games != 1 || blitz.ByPlayer[1].Games != 1 || rapid.ByPlayer[1].Games != 1 {
		t.Fatalf("expected 1 game per pool")
	}
	if SpeedOfTimeControl("2+1") != SpeedBullet || SpeedOfTimeControl("3+2") != SpeedBlitz || SpeedOfTimeControl("15+10") != SpeedRapid || SpeedOfTimeControl("OTB") != SpeedOTB {
		t.Fatalf("unexpected speed classification")
	}
}

func TestParseTimeControl(t *testing.T) {
	cases := map[string]string{
		"3+2":       "3+2",
		"5+0":       "5+0",
		"10":        "10+0",
		"rapid":     "10+0",
		"blitz":     "5+0",
		"7+3":       "7+3",
		"unlimited": "unlimited",
		"otb":       "OTB",
	}
	for in, want := range cases {
		tc, ok := ParseTimeControl(in)
		if !ok || tc.Code != want {
			t.Errorf("ParseTimeControl(%q) = (%+v, %v), want %q", in, tc, ok, want)
		}
	}
}
