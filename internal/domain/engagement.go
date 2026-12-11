package domain

import "sort"

const (
	UpsetMinGap        = 80 // ELO gap for underdog upset
	MiniatureMaxMoves  = 20 // checkmate in <= 20 full moves
	StreakHighlightMin = 3  // win streak worth celebrating
	IronChampDefenses  = 3
	PeacemakerDraws    = 5
	VeteranGames       = 25
)

var leagueMilestones = map[int]bool{
	10:  true,
	25:  true,
	50:  true,
	100: true,
	250: true,
	500: true,
}

// Badge represents a career achievement earned by a player.
type Badge struct {
	ID    string
	Emoji string
	Name  string
}

var allBadges = []Badge{
	{ID: "first_win", Emoji: "⚔️", Name: "Первая победа"},
	{ID: "hat_trick", Emoji: "🔥", Name: "Хет-трик (3 победы подряд)"},
	{ID: "dominator", Emoji: "🌋", Name: "Доминатор (5 побед подряд)"},
	{ID: "giant_slayer", Emoji: "⚡", Name: "Гигантоборец (+80 ELO апсет)"},
	{ID: "miniature", Emoji: "🗡", Name: "Мастер миниатюр (мат ≤ 20 ходов)"},
	{ID: "iron_champ", Emoji: "🥋", Name: "Железный чемпион (3 защиты пояса)"},
	{ID: "peacemaker", Emoji: "🤝", Name: "Миротворец (5 ничьих)"},
	{ID: "veteran", Emoji: "🏛", Name: "Ветеран (25 партий)"},
}

// PickRandomOpponent selects a random active teammate excluding selfID.
// When at least 2 other active teammates exist, lastOppID is avoided to keep matchups fresh.
func PickRandomOpponent(selfID int64, activeIDs []int64, lastOppID int64, randInt func(n int) int) (int64, bool) {
	candidates := make([]int64, 0, len(activeIDs))
	for _, id := range activeIDs {
		if id != 0 && id != selfID {
			candidates = append(candidates, id)
		}
	}
	if len(candidates) == 0 {
		return 0, false
	}
	if len(candidates) == 1 {
		return candidates[0], true
	}
	filtered := make([]int64, 0, len(candidates))
	for _, id := range candidates {
		if id != lastOppID {
			filtered = append(filtered, id)
		}
	}
	if len(filtered) > 0 {
		candidates = filtered
	}
	sort.Slice(candidates, func(i, j int) bool { return candidates[i] < candidates[j] })
	idx := 0
	if randInt != nil {
		idx = randInt(len(candidates))
		if idx < 0 || idx >= len(candidates) {
			idx = 0
		}
	}
	return candidates[idx], true
}

// GameDrama holds all post-game narrative highlights derived purely from history.
type GameDrama struct {
	Speed        SpeedCategory // rating pool of this match (Bullet/Blitz/Rapid/Classical/OTB)
	WhiteBefore  int
	BlackBefore  int
	WhiteAfter   int
	BlackAfter   int
	WhiteDelta   int
	BlackDelta   int
	CrownChanged bool
	NewCrownID   int64
	OldCrownID   int64
	BeltChanged  bool
	BeltDefended bool
	BeltHolderID int64
	BeltDefenses int
	EnteredTop3  []int64
	Upset        bool
	UpsetGap     int
	WinStreak    int // winner's new win streak (if >= StreakHighlightMin)
	BrokenStreak int // loser's broken win streak (if >= StreakHighlightMin)
	Miniature    bool
	FlagWin      bool
	Milestone    int // non-zero if total chat games hits a league milestone
	NewBadgesW   []Badge
	NewBadgesB   []Badge
	Reaction     string // emoji reaction for the result post: "👑", "⚡", "🔥", or ""
}

// AnalyzeGameDrama compares league state before and after game (the last element of allGames).
// ELO deltas and upset checks use the match's own speed rating pool (Bullet/Blitz/Rapid/etc.),
// while overall Crown, Lineal Belt, streaks, and milestones span the league.
func AnalyzeGameDrama(beforeGames, allGames []GameRecord, active map[int64]bool, game GameRecord) GameDrama {
	speed := SpeedOfTimeControl(game.TimeControl)
	prevSpeedR := ComputeRatingsBySpeed(beforeGames, active, speed)
	curSpeedR := ComputeRatingsBySpeed(allGames, active, speed)

	prevR := ComputeRatings(beforeGames, active)
	curR := ComputeRatings(allGames, active)
	prevB := ComputeBelt(beforeGames, active)
	curB := ComputeBelt(allGames, active)

	wb, _ := prevSpeedR.RatingOf(game.WhiteID)
	bb, _ := prevSpeedR.RatingOf(game.BlackID)
	wa, _ := curSpeedR.RatingOf(game.WhiteID)
	ba, _ := curSpeedR.RatingOf(game.BlackID)

	d := GameDrama{
		Speed:        speed,
		WhiteBefore:  wb,
		BlackBefore:  bb,
		WhiteAfter:   wa,
		BlackAfter:   ba,
		WhiteDelta:   wa - wb,
		BlackDelta:   ba - bb,
		OldCrownID:   prevR.CrownID,
		NewCrownID:   curR.CrownID,
		BeltHolderID: curB.HolderID,
		BeltDefenses: curB.Defenses,
		EnteredTop3:  PodiumChanges(prevSpeedR, curSpeedR),
	}

	if curR.CrownID != 0 && curR.CrownID != prevR.CrownID && len(allGames) >= 3 {
		d.CrownChanged = true
	}

	if prevB.IsBeltMatch(game.WhiteID, game.BlackID) && curB.HolderID != 0 {
		if prevB.HolderID != curB.HolderID {
			d.BeltChanged = true
		} else if curB.Defenses > prevB.Defenses {
			d.BeltDefended = true
		}
	}

	winnerID := game.WinnerID()
	loserID := game.LoserID()
	if winnerID != 0 {
		winnerBefore, _ := prevSpeedR.RatingOf(winnerID)
		loserBefore, _ := prevSpeedR.RatingOf(loserID)
		if gap := loserBefore - winnerBefore; gap >= UpsetMinGap {
			d.Upset = true
			d.UpsetGap = gap
		}
		if pr, ok := curR.ByPlayer[winnerID]; ok && pr.Streak >= StreakHighlightMin {
			d.WinStreak = pr.Streak
		}
		if pr, ok := prevR.ByPlayer[loserID]; ok && pr.Streak >= StreakHighlightMin {
			d.BrokenStreak = pr.Streak
		}
		if game.Termination == "mate" && game.MovesCount > 0 && game.MovesCount <= MiniatureMaxMoves {
			d.Miniature = true
		}
		if game.Termination == "outoftime" {
			d.FlagWin = true
		}
	}

	if leagueMilestones[len(allGames)] {
		d.Milestone = len(allGames)
	}

	d.NewBadgesW = DiffBadges(ComputeBadges(beforeGames, game.WhiteID, active), ComputeBadges(allGames, game.WhiteID, active))
	d.NewBadgesB = DiffBadges(ComputeBadges(beforeGames, game.BlackID, active), ComputeBadges(allGames, game.BlackID, active))

	switch {
	case d.CrownChanged || d.BeltChanged:
		d.Reaction = "👑"
	case d.Upset || d.BrokenStreak >= StreakHighlightMin:
		d.Reaction = "⚡"
	case d.WinStreak >= StreakHighlightMin || d.Miniature:
		d.Reaction = "🔥"
	}

	return d
}

// ComputeBadges returns all badges earned by playerID across games.
func ComputeBadges(games []GameRecord, playerID int64, active map[int64]bool) []Badge {
	if playerID == 0 {
		return nil
	}
	rs := ComputeRatings(games, active)
	belt := ComputeBelt(games, active)
	pr := rs.ByPlayer[playerID]
	if pr == nil || pr.Games == 0 {
		return nil
	}

	hasGiantSlayer := false
	hasMiniature := false
	// Replay step-by-step only if needed for upset/miniature checks.
	ratings := make(map[int64]int)
	counts := make(map[int64]int)
	getR := func(id int64) int {
		if r, ok := ratings[id]; ok {
			return r
		}
		return StartRating
	}
	for _, g := range games {
		if g.WhiteID == 0 || g.BlackID == 0 || g.WhiteID == g.BlackID {
			continue
		}
		if g.Result != ResultWhite && g.Result != ResultBlack && g.Result != ResultDraw {
			continue
		}
		rw, rb := getR(g.WhiteID), getR(g.BlackID)
		if g.WinnerID() == playerID {
			oppR := rb
			myR := rw
			if g.BlackID == playerID {
				oppR, myR = rw, rb
			}
			if oppR-myR >= UpsetMinGap {
				hasGiantSlayer = true
			}
			if g.Termination == "mate" && g.MovesCount > 0 && g.MovesCount <= MiniatureMaxMoves {
				hasMiniature = true
			}
		}
		var sw, sb float64
		switch g.Result {
		case ResultWhite:
			sw, sb = 1, 0
		case ResultBlack:
			sw, sb = 0, 1
		default:
			sw, sb = 0.5, 0.5
		}
		ew := ExpectedScore(rw, rb)
		ratings[g.WhiteID] = rw + int(roundHalf(kFactor(counts[g.WhiteID])*(sw-ew)))
		ratings[g.BlackID] = rb + int(roundHalf(kFactor(counts[g.BlackID])*(sb-(1-ew))))
		counts[g.WhiteID]++
		counts[g.BlackID]++
	}

	earned := map[string]bool{
		"first_win":    pr.Wins >= 1,
		"hat_trick":    pr.BestStreak >= 3,
		"dominator":    pr.BestStreak >= 5,
		"giant_slayer": hasGiantSlayer,
		"miniature":    hasMiniature,
		"iron_champ":   belt.MaxDefenses[playerID] >= IronChampDefenses,
		"peacemaker":   pr.Draws >= PeacemakerDraws,
		"veteran":      pr.Games >= VeteranGames,
	}

	out := make([]Badge, 0, len(allBadges))
	for _, b := range allBadges {
		if earned[b.ID] {
			out = append(out, b)
		}
	}
	return out
}

func roundHalf(v float64) float64 {
	if v < 0 {
		return float64(int(v - 0.5))
	}
	return float64(int(v + 0.5))
}

// DiffBadges returns badges present in after that were not in before.
func DiffBadges(before, after []Badge) []Badge {
	have := make(map[string]bool, len(before))
	for _, b := range before {
		have[b.ID] = true
	}
	var out []Badge
	for _, b := range after {
		if !have[b.ID] {
			out = append(out, b)
		}
	}
	return out
}

// FavoriteOpening returns the most frequently played opening name for a player (min 2 games).
func FavoriteOpening(games []GameRecord, playerID int64) string {
	counts := make(map[string]int)
	for _, g := range games {
		if (g.WhiteID != playerID && g.BlackID != playerID) || g.Opening == "" {
			continue
		}
		counts[g.Opening]++
	}
	bestName := ""
	bestCount := 1
	for name, cnt := range counts {
		if cnt > bestCount || (cnt == bestCount && bestName != "" && name < bestName) {
			bestName = name
			bestCount = cnt
		}
	}
	return bestName
}
