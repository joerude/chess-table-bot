package domain

// BeltState tracks the Lineal Championship Belt ("кто обыграл чемпиона — забрал пояс").
// Draws count as a successful defense for the reigning champion.
type BeltState struct {
	HolderID     int64
	Defenses     int
	TitleChanges int
	MaxDefenses  map[int64]int // highest single-reign defense streak per player
}

// ComputeBelt deterministically replays game history to compute the current Lineal Belt.
// If active is non-nil and the holder becomes inactive, the belt becomes vacant.
func ComputeBelt(games []GameRecord, active map[int64]bool) BeltState {
	st := BeltState{MaxDefenses: make(map[int64]int)}
	isActive := func(id int64) bool {
		if active == nil {
			return true
		}
		return active[id]
	}

	recordMax := func(id int64, defs int) {
		if id != 0 && defs > st.MaxDefenses[id] {
			st.MaxDefenses[id] = defs
		}
	}

	for _, g := range games {
		if g.WhiteID == 0 || g.BlackID == 0 || g.WhiteID == g.BlackID {
			continue
		}
		if g.Result != ResultWhite && g.Result != ResultBlack && g.Result != ResultDraw {
			continue
		}
		// Vacant belt: first decisive game crowns a champion.
		if st.HolderID == 0 {
			if w := g.WinnerID(); w != 0 {
				st.HolderID = w
				st.Defenses = 0
			}
			continue
		}
		// Only games involving the current holder affect the belt.
		if g.WhiteID != st.HolderID && g.BlackID != st.HolderID {
			continue
		}
		switch g.WinnerID() {
		case 0, st.HolderID:
			// Win or draw defends the belt.
			st.Defenses++
			recordMax(st.HolderID, st.Defenses)
		default:
			// Challenger takes the belt.
			st.HolderID = g.WinnerID()
			st.Defenses = 0
			st.TitleChanges++
		}
	}

	if st.HolderID != 0 && !isActive(st.HolderID) {
		st.HolderID = 0
		st.Defenses = 0
	}
	return st
}

// IsBeltMatch returns true if a match between aID and bID has the Lineal Belt on the line.
func (b BeltState) IsBeltMatch(aID, bID int64) bool {
	if aID == 0 || bID == 0 || aID == bID {
		return false
	}
	return b.HolderID == 0 || b.HolderID == aID || b.HolderID == bID
}
