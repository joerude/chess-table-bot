package domain

import (
	"math"
	"sort"
	"time"
)

const (
	StartRating        = 1000
	ProvisionalGames   = 10
	KFactorProvisional = 48.0
	KFactorStandard    = 32.0
)

// Result values for completed games.
const (
	ResultWhite = "white"
	ResultBlack = "black"
	ResultDraw  = "draw"
)

// GameRecord is a minimal completed game record used for pure domain computations.
type GameRecord struct {
	ID          int64
	WhiteID     int64
	BlackID     int64
	Result      string // "white", "black", "draw"
	Termination string // "mate", "resign", "outoftime", "stalemate", "draw", "manual", etc.
	TimeControl string
	Opening     string
	MovesCount  int
	CompletedAt time.Time
}

// WinnerID returns the winning player's ID or 0 on draw.
func (g GameRecord) WinnerID() int64 {
	switch g.Result {
	case ResultWhite:
		return g.WhiteID
	case ResultBlack:
		return g.BlackID
	default:
		return 0
	}
}

// LoserID returns the losing player's ID or 0 on draw.
func (g GameRecord) LoserID() int64 {
	switch g.Result {
	case ResultWhite:
		return g.BlackID
	case ResultBlack:
		return g.WhiteID
	default:
		return 0
	}
}

// RatingPoint captures a player's ELO right after a game.
type RatingPoint struct {
	GameID int64
	At     time.Time
	Rating int
}

// PlayerRating holds computed ELO state and W/D/L counters for a player.
type PlayerRating struct {
	PlayerID   int64
	Rating     int
	Games      int
	Wins       int
	Draws      int
	Losses     int
	Streak     int // current consecutive wins
	BestStreak int // career best consecutive wins
	History    []RatingPoint
}

// RatingState is the full deterministic output of replaying all completed games.
type RatingState struct {
	ByPlayer map[int64]*PlayerRating
	Ladder   []*PlayerRating // active players with >=1 game, sorted desc by Rating
	CrownID  int64           // active #1 leader (incumbent keeps on tie)
}

// RatingStakes shows the ELO delta for each possible outcome before a game starts.
type RatingStakes struct {
	WhiteWin  int
	WhiteDraw int
	WhiteLoss int
	BlackWin  int
	BlackDraw int
	BlackLoss int
}

// ExpectedScore returns the standard ELO expected score in [0, 1].
func ExpectedScore(ratingA, ratingB int) float64 {
	return 1.0 / (1.0 + math.Pow(10.0, float64(ratingB-ratingA)/400.0))
}

func kFactor(gamesPlayed int) float64 {
	if gamesPlayed < ProvisionalGames {
		return KFactorProvisional
	}
	return KFactorStandard
}

// MatchStakes computes signed ELO changes for White and Black for win/draw/loss.
func MatchStakes(whiteRating, blackRating, whiteGames, blackGames int) RatingStakes {
	ew := ExpectedScore(whiteRating, blackRating)
	eb := 1.0 - ew
	kw := kFactor(whiteGames)
	kb := kFactor(blackGames)
	return RatingStakes{
		WhiteWin:  int(math.Round(kw * (1.0 - ew))),
		WhiteDraw: int(math.Round(kw * (0.5 - ew))),
		WhiteLoss: int(math.Round(kw * (0.0 - ew))),
		BlackWin:  int(math.Round(kb * (1.0 - eb))),
		BlackDraw: int(math.Round(kb * (0.5 - eb))),
		BlackLoss: int(math.Round(kb * (0.0 - eb))),
	}
}

// ComputeRatings replays all completed games in chronological order and computes
// ratings, streaks, rating history, active ladder, and the crown holder.
// If active is nil, all players who have played are treated as active.
func ComputeRatings(games []GameRecord, active map[int64]bool) RatingState {
	byPlayer := make(map[int64]*PlayerRating)
	ensure := func(id int64) *PlayerRating {
		pr, ok := byPlayer[id]
		if !ok {
			pr = &PlayerRating{PlayerID: id, Rating: StartRating}
			byPlayer[id] = pr
		}
		return pr
	}
	isActive := func(id int64) bool {
		if active == nil {
			return true
		}
		return active[id]
	}

	var crownID int64
	updateCrown := func() {
		bestRating := math.MinInt
		if crownID != 0 && isActive(crownID) {
			if pr, ok := byPlayer[crownID]; ok && pr.Games > 0 {
				bestRating = pr.Rating
			} else {
				crownID = 0
			}
		} else {
			crownID = 0
		}
		// Tie-break: incumbent keeps crown unless strictly beaten; otherwise lowest ID.
		ids := make([]int64, 0, len(byPlayer))
		for id, pr := range byPlayer {
			if pr.Games > 0 && isActive(id) {
				ids = append(ids, id)
			}
		}
		sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
		for _, id := range ids {
			pr := byPlayer[id]
			if crownID == 0 || pr.Rating > bestRating {
				crownID = id
				bestRating = pr.Rating
			}
		}
	}

	for _, g := range games {
		if g.WhiteID == 0 || g.BlackID == 0 || g.WhiteID == g.BlackID {
			continue
		}
		if g.Result != ResultWhite && g.Result != ResultBlack && g.Result != ResultDraw {
			continue
		}
		w := ensure(g.WhiteID)
		b := ensure(g.BlackID)

		var sw, sb float64
		switch g.Result {
		case ResultWhite:
			sw, sb = 1.0, 0.0
			w.Wins++
			b.Losses++
			w.Streak++
			if w.Streak > w.BestStreak {
				w.BestStreak = w.Streak
			}
			b.Streak = 0
		case ResultBlack:
			sw, sb = 0.0, 1.0
			b.Wins++
			w.Losses++
			b.Streak++
			if b.Streak > b.BestStreak {
				b.BestStreak = b.Streak
			}
			w.Streak = 0
		case ResultDraw:
			sw, sb = 0.5, 0.5
			w.Draws++
			b.Draws++
			w.Streak = 0
			b.Streak = 0
		}

		ew := ExpectedScore(w.Rating, b.Rating)
		eb := 1.0 - ew
		dw := int(math.Round(kFactor(w.Games) * (sw - ew)))
		db := int(math.Round(kFactor(b.Games) * (sb - eb)))

		w.Rating += dw
		b.Rating += db
		w.Games++
		b.Games++
		w.History = append(w.History, RatingPoint{GameID: g.ID, At: g.CompletedAt, Rating: w.Rating})
		b.History = append(b.History, RatingPoint{GameID: g.ID, At: g.CompletedAt, Rating: b.Rating})

		updateCrown()
	}

	ladder := make([]*PlayerRating, 0, len(byPlayer))
	for id, pr := range byPlayer {
		if pr.Games > 0 && isActive(id) {
			ladder = append(ladder, pr)
		}
	}
	sort.Slice(ladder, func(i, j int) bool {
		if ladder[i].Rating != ladder[j].Rating {
			return ladder[i].Rating > ladder[j].Rating
		}
		// Crown holder always sits #1 on tie.
		if ladder[i].PlayerID == crownID {
			return true
		}
		if ladder[j].PlayerID == crownID {
			return false
		}
		if ladder[i].Wins != ladder[j].Wins {
			return ladder[i].Wins > ladder[j].Wins
		}
		return ladder[i].PlayerID < ladder[j].PlayerID
	})

	return RatingState{
		ByPlayer: byPlayer,
		Ladder:   ladder,
		CrownID:  crownID,
	}
}

// RatingOf returns a player's rating (StartRating if unplayed) and games count.
func (rs RatingState) RatingOf(playerID int64) (rating, games int) {
	if pr, ok := rs.ByPlayer[playerID]; ok {
		return pr.Rating, pr.Games
	}
	return StartRating, 0
}

// RankOf returns 1-based ladder position, or 0 if not on the ladder.
func (rs RatingState) RankOf(playerID int64) int {
	for i, pr := range rs.Ladder {
		if pr.PlayerID == playerID {
			return i + 1
		}
	}
	return 0
}

// FilterGamesBySpeed returns games belonging to speed (or all games if speed is SpeedAll or empty).
func FilterGamesBySpeed(games []GameRecord, speed SpeedCategory) []GameRecord {
	if speed == "" || speed == SpeedAll {
		return games
	}
	out := make([]GameRecord, 0, len(games))
	for _, g := range games {
		if SpeedOfTimeControl(g.TimeControl) == speed {
			out = append(out, g)
		}
	}
	return out
}

// ComputeRatingsBySpeed replays only games in the requested speed pool (Bullet/Blitz/Rapid/Classical/OTB/All).
func ComputeRatingsBySpeed(games []GameRecord, active map[int64]bool, speed SpeedCategory) RatingState {
	return ComputeRatings(FilterGamesBySpeed(games, speed), active)
}

// ActiveSpeedCategories returns speed pools that have at least one completed game, in display order.
func ActiveSpeedCategories(games []GameRecord) []SpeedCategory {
	present := make(map[SpeedCategory]bool)
	for _, g := range games {
		present[SpeedOfTimeControl(g.TimeControl)] = true
	}
	var out []SpeedCategory
	for _, s := range AllSpeedCategories {
		if present[s] {
			out = append(out, s)
		}
	}
	return out
}

// PodiumChanges detects who newly entered the top-3 on the ladder (requires at least 4 players on ladder to be meaningful).
func PodiumChanges(prev, cur RatingState) (enteredTop3 []int64) {
	if len(cur.Ladder) < 4 {
		return nil
	}
	prevTop := map[int64]bool{}
	for i := 0; i < len(prev.Ladder) && i < 3; i++ {
		prevTop[prev.Ladder[i].PlayerID] = true
	}
	for i := 0; i < len(cur.Ladder) && i < 3; i++ {
		id := cur.Ladder[i].PlayerID
		if !prevTop[id] {
			enteredTop3 = append(enteredTop3, id)
		}
	}
	return enteredTop3
}
