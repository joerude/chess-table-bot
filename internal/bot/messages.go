package bot

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf8"

	"github.com/joerude/chess-table-bot/internal/domain"
	"github.com/joerude/chess-table-bot/internal/storage"
)

func esc(s string) string {
	return html.EscapeString(s)
}

func mention(p storage.Player) string {
	name := esc(p.DisplayName)
	if p.TgID != 0 {
		return fmt.Sprintf(`<a href="tg://user?id=%d">%s</a>`, p.TgID, name)
	}
	if p.Username != "" {
		return "@" + esc(p.Username)
	}
	return "<b>" + name + "</b>"
}

func plural(n int, one, few, many string) string {
	if n < 0 {
		n = -n
	}
	mod100 := n % 100
	if mod100 >= 11 && mod100 <= 14 {
		return many
	}
	switch n % 10 {
	case 1:
		return one
	case 2, 3, 4:
		return few
	default:
		return many
	}
}

func signedDelta(d int) string {
	if d > 0 {
		return fmt.Sprintf("+%d", d)
	}
	return fmt.Sprintf("%d", d)
}

func padRight(s string, width int) string {
	r := utf8.RuneCountInString(s)
	if r >= width {
		return s
	}
	return s + strings.Repeat(" ", width-r)
}

func padLeft(s string, width int) string {
	r := utf8.RuneCountInString(s)
	if r >= width {
		return s
	}
	return strings.Repeat(" ", width-r) + s
}

func trimRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max-1]) + "…"
}

// alignRows pads columns with spaces so each row fits neatly inside <code>.
// rightAlign[col] = true right-aligns numeric columns.
func alignRows(rows [][]string, rightAlign []bool) []string {
	if len(rows) == 0 {
		return nil
	}
	cols := len(rows[0])
	widths := make([]int, cols)
	for _, r := range rows {
		for j := 0; j < cols && j < len(r); j++ {
			if w := utf8.RuneCountInString(r[j]); w > widths[j] {
				widths[j] = w
			}
		}
	}
	out := make([]string, len(rows))
	for i, r := range rows {
		parts := make([]string, cols)
		for j := 0; j < cols && j < len(r); j++ {
			if j < len(rightAlign) && rightAlign[j] {
				parts[j] = padLeft(r[j], widths[j])
			} else {
				parts[j] = padRight(r[j], widths[j])
			}
		}
		out[i] = strings.Join(parts, "  ")
	}
	return out
}

func terminationLabel(term string, moves int, result string) string {
	movesNote := ""
	if moves > 0 {
		movesNote = fmt.Sprintf(" · %d %s", moves, plural(moves, "ход", "хода", "ходов"))
	}
	switch term {
	case "mate":
		return "Мат" + movesNote
	case "resign":
		return "Сдача" + movesNote
	case "outoftime":
		if result == domain.ResultDraw {
			return "Ничья (время + недостаточно материала)" + movesNote
		}
		return "На флажке (по времени)" + movesNote
	case "stalemate":
		return "Пат" + movesNote
	case "draw":
		return "Ничья" + movesNote
	case "timeout":
		return "Таймаут" + movesNote
	case "manual":
		return "Живая партия"
	default:
		if result == domain.ResultDraw {
			return "Ничья" + movesNote
		}
		return "Партия завершена" + movesNote
	}
}

func tcDisplay(code string) string {
	if tc, ok := domain.ParseTimeControl(code); ok {
		return tc.Label()
	}
	if code == "" {
		return domain.DefaultTimeControl.Label()
	}
	return code
}

func formatH2HScore(h domain.H2HRecord) string {
	if h.Draws > 0 {
		return fmt.Sprintf("%d:%d:%d", h.WinsA, h.Draws, h.WinsB)
	}
	return fmt.Sprintf("%d:%d", h.WinsA, h.WinsB)
}

func stakesLines(games []domain.GameRecord, active map[int64]bool, names map[int64]string, aID, bID int64, speed domain.SpeedCategory) []string {
	rsOverall := domain.ComputeRatings(games, active)
	rs := domain.ComputeRatingsBySpeed(games, active, speed)
	belt := domain.ComputeBelt(games, active)
	h2h := domain.ComputeH2H(games, aID, bID)

	ra, ga := rs.RatingOf(aID)
	rb, gb := rs.RatingOf(bID)
	st := domain.MatchStakes(ra, rb, ga, gb)

	var lines []string
	// Primary intrigue line.
	switch {
	case belt.IsBeltMatch(aID, bID):
		if belt.HolderID == 0 {
			lines = append(lines, "🥋 <b>На кону вакантный Пояс чемпиона</b>")
		} else {
			def := ""
			if belt.Defenses > 0 {
				def = fmt.Sprintf(" (защит: %d)", belt.Defenses)
			}
			lines = append(lines, fmt.Sprintf("🥋 <b>Бой за Пояс</b> · чемпион: <b>%s</b>%s", esc(names[belt.HolderID]), def))
		}
	case rsOverall.CrownID != 0 && (rsOverall.CrownID == aID || rsOverall.CrownID == bID):
		// Check if challenger can take the overall crown in this game.
		rAAll, gAAll := rsOverall.RatingOf(aID)
		rBAll, gBAll := rsOverall.RatingOf(bID)
		stAll := domain.MatchStakes(rAAll, rBAll, gAAll, gBAll)
		leaderR, challR, challGain, leaderLoss := rAAll, rBAll, stAll.BlackWin, stAll.WhiteLoss
		if rsOverall.CrownID == bID {
			leaderR, challR, challGain, leaderLoss = rBAll, rAAll, stAll.WhiteWin, stAll.BlackLoss
		}
		if challR+challGain > leaderR+leaderLoss {
			lines = append(lines, "👑 <b>На кону корона ELO</b>")
		}
	default:
		if pr := rsOverall.ByPlayer[aID]; pr != nil && pr.Streak >= domain.StreakHighlightMin {
			lines = append(lines, fmt.Sprintf("🔥 Охота на серию: <b>%s</b> (%d подряд)", esc(names[aID]), pr.Streak))
		} else if pr := rsOverall.ByPlayer[bID]; pr != nil && pr.Streak >= domain.StreakHighlightMin {
			lines = append(lines, fmt.Sprintf("🔥 Охота на серию: <b>%s</b> (%d подряд)", esc(names[bID]), pr.Streak))
		}
	}

	h2hPart := "Первая встреча"
	if h2h.Total() > 0 {
		h2hPart = fmt.Sprintf("H2H %s", formatH2HScore(h2h))
		if h2h.StreakLen >= 3 && h2h.StreakOwnerID != 0 {
			h2hPart += fmt.Sprintf(" (серия %d за %s)", h2h.StreakLen, esc(names[h2h.StreakOwnerID]))
		}
	}
	poolName := "ELO"
	if speed != "" && speed != domain.SpeedAll {
		poolName = speed.Label() + " ELO"
	}
	lines = append(lines, fmt.Sprintf("⚖️ %s · %s %s: %s / %s", h2hPart, poolName, esc(names[aID]), signedDelta(st.WhiteWin), signedDelta(st.WhiteLoss)))
	return lines
}

func formatResultPost(g *storage.Game, white, black storage.Player, drama domain.GameDrama, names map[int64]string) string {
	var sb strings.Builder

	score := "½:½"
	wMark, bMark := "", ""
	switch g.Result {
	case domain.ResultWhite:
		score = "1:0"
		wMark = " 🏆"
	case domain.ResultBlack:
		score = "0:1"
		bMark = " 🏆"
	}

	poolLabel := ""
	if drama.Speed != "" && drama.Speed != domain.SpeedAll {
		poolLabel = drama.Speed.Label() + " "
	}
	fmt.Fprintf(&sb, "♟ <b>Партия #%d</b> · %s\n\n", g.ID, esc(tcDisplay(g.TimeControl)))
	fmt.Fprintf(&sb, "⬜ <b>%s</b>%s  (%s<code>%d</code>, %s)\n",
		esc(white.DisplayName), wMark, poolLabel, drama.WhiteAfter, signedDelta(drama.WhiteDelta))
	fmt.Fprintf(&sb, "⬛ <b>%s</b>%s  (%s<code>%d</code>, %s)\n",
		esc(black.DisplayName), bMark, poolLabel, drama.BlackAfter, signedDelta(drama.BlackDelta))
	fmt.Fprintf(&sb, "\n<b>Счёт %s</b> · %s", score, esc(terminationLabel(g.Termination, g.MovesCount, g.Result)))
	if g.Opening != "" {
		fmt.Fprintf(&sb, "\n📖 %s", esc(g.Opening))
	}

	// Drama & engagement highlights.
	var notes []string
	if drama.CrownChanged && drama.NewCrownID != 0 {
		notes = append(notes, fmt.Sprintf("👑 <b>Корона ELO переходит к %s</b>", esc(names[drama.NewCrownID])))
	}
	if drama.BeltChanged && drama.BeltHolderID != 0 {
		notes = append(notes, fmt.Sprintf("🥋 <b>Новый обладатель Пояса: %s</b>", esc(names[drama.BeltHolderID])))
	} else if drama.BeltDefended && drama.BeltHolderID != 0 {
		notes = append(notes, fmt.Sprintf("🥋 Пояс защищён: <b>%s</b> (защит: %d)", esc(names[drama.BeltHolderID]), drama.BeltDefenses))
	}
	if drama.Upset {
		winnerName := white.DisplayName
		if g.Result == domain.ResultBlack {
			winnerName = black.DisplayName
		}
		notes = append(notes, fmt.Sprintf("⚡ Сенсация: <b>%s</b> (разница %d ELO)", esc(winnerName), drama.UpsetGap))
	}
	if drama.Miniature {
		notes = append(notes, fmt.Sprintf("🗡 Миниатюра за %d %s", g.MovesCount, plural(g.MovesCount, "ход", "хода", "ходов")))
	}
	if drama.BrokenStreak >= domain.StreakHighlightMin {
		loserName := black.DisplayName
		if g.Result == domain.ResultBlack {
			loserName = white.DisplayName
		}
		notes = append(notes, fmt.Sprintf("🛑 Стоп-кран: прервана серия <b>%s</b> (%d подряд)", esc(loserName), drama.BrokenStreak))
	}
	if drama.WinStreak >= domain.StreakHighlightMin {
		winnerName := white.DisplayName
		if g.Result == domain.ResultBlack {
			winnerName = black.DisplayName
		}
		notes = append(notes, fmt.Sprintf("🔥 Серия побед: <b>%s</b> (%d подряд)", esc(winnerName), drama.WinStreak))
	}
	for _, id := range drama.EnteredTop3 {
		if id != drama.NewCrownID {
			notes = append(notes, fmt.Sprintf("📈 <b>%s</b> врывается в Топ-3", esc(names[id])))
		}
	}
	if drama.Milestone > 0 {
		notes = append(notes, fmt.Sprintf("🎉 Юбилей лиги: %d-я партия чата", drama.Milestone))
	}

	// Push new badges.
	for _, nb := range drama.NewBadgesW {
		notes = append(notes, fmt.Sprintf("%s Новый бейдж у <b>%s</b>: %s", nb.Emoji, esc(white.DisplayName), esc(nb.Name)))
	}
	for _, nb := range drama.NewBadgesB {
		notes = append(notes, fmt.Sprintf("%s Новый бейдж у <b>%s</b>: %s", nb.Emoji, esc(black.DisplayName), esc(nb.Name)))
	}

	if len(notes) > 0 {
		sb.WriteString("\n\n" + strings.Join(notes, "\n"))
	}

	// Winner victory motto (/phrase).
	var winnerPhrase string
	if g.Result == domain.ResultWhite {
		winnerPhrase = white.Phrase
	} else if g.Result == domain.ResultBlack {
		winnerPhrase = black.Phrase
	}
	if winnerPhrase != "" {
		fmt.Fprintf(&sb, "\n\n💬 <b>«%s»</b>", esc(winnerPhrase))
	}

	return sb.String()
}

func normalizePhrase(raw string) (string, string) {
	s := strings.Join(strings.Fields(raw), " ")
	for _, q := range [][2]string{{"«", "»"}, {`"`, `"`}, {"“", "”"}, {"'", "'"}} {
		if len(s) >= len(q[0])+len(q[1]) && strings.HasPrefix(s, q[0]) && strings.HasSuffix(s, q[1]) {
			s = strings.TrimSpace(s[len(q[0]) : len(s)-len(q[1])])
			break
		}
	}
	if s == "" {
		return "", "Напиши фразу после /phrase, например: <code>/phrase Шах и мат</code>. Чтобы убрать: <code>/phrase -</code>"
	}
	if utf8.RuneCountInString(s) > 60 {
		return "", "Слишком длинно: максимум 60 символов."
	}
	return s, ""
}
