package domain

import "sort"

// H2HRecord summarizes all-time head-to-head results from A's perspective.
type H2HRecord struct {
	OpponentID    int64
	WinsA         int
	Draws         int
	WinsB         int
	StreakOwnerID int64 // player who won the last N consecutive decisive meetings
	StreakLen     int
	LastWhiteID   int64 // who played White in their most recent game
}

// Total returns total games played between the pair.
func (h H2HRecord) Total() int {
	return h.WinsA + h.Draws + h.WinsB
}

// ComputeH2H returns head-to-head stats for pair (aID, bID), from aID's perspective.
func ComputeH2H(games []GameRecord, aID, bID int64) H2HRecord {
	h := H2HRecord{OpponentID: bID}
	for _, g := range games {
		match := (g.WhiteID == aID && g.BlackID == bID) || (g.WhiteID == bID && g.BlackID == aID)
		if !match {
			continue
		}
		h.LastWhiteID = g.WhiteID
		switch g.WinnerID() {
		case aID:
			h.WinsA++
			if h.StreakOwnerID == aID {
				h.StreakLen++
			} else {
				h.StreakOwnerID = aID
				h.StreakLen = 1
			}
		case bID:
			h.WinsB++
			if h.StreakOwnerID == bID {
				h.StreakLen++
			} else {
				h.StreakOwnerID = bID
				h.StreakLen = 1
			}
		default:
			h.Draws++
			h.StreakOwnerID = 0
			h.StreakLen = 0
		}
	}
	return h
}

// ComputeH2HAll returns H2H records for playerID against every opponent played, sorted by total games desc.
func ComputeH2HAll(games []GameRecord, playerID int64) []H2HRecord {
	opps := make(map[int64]bool)
	for _, g := range games {
		if g.WhiteID == playerID && g.BlackID != 0 {
			opps[g.BlackID] = true
		} else if g.BlackID == playerID && g.WhiteID != 0 {
			opps[g.WhiteID] = true
		}
	}
	out := make([]H2HRecord, 0, len(opps))
	for oppID := range opps {
		out = append(out, ComputeH2H(games, playerID, oppID))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Total() != out[j].Total() {
			return out[i].Total() > out[j].Total()
		}
		if out[i].WinsA != out[j].WinsA {
			return out[i].WinsA > out[j].WinsA
		}
		return out[i].OpponentID < out[j].OpponentID
	})
	return out
}

// AssignColors alternates colors based on the pair's most recent meeting.
// If they haven't played yet, coinFlip (0 or 1) chooses who gets White.
func AssignColors(games []GameRecord, aID, bID int64, coinFlip int) (whiteID, blackID int64) {
	h := ComputeH2H(games, aID, bID)
	switch h.LastWhiteID {
	case aID:
		return bID, aID
	case bID:
		return aID, bID
	default:
		if coinFlip%2 == 0 {
			return aID, bID
		}
		return bID, aID
	}
}
