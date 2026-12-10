package card

import (
	"fmt"
	"strings"
)

// WeeklyPoster holds summary numbers for the weekly digest PNG card.
type WeeklyPoster struct {
	PeriodLabel  string // e.g. "1 — 7 ДЕКАБРЯ"
	TotalGames   int
	Decisive     int
	Draws        int
	MvpName      string
	MvpDelta     int
	TopPairNames string // e.g. "Артур vs Дима"
	TopPairGames int
	CrownHolder  string
	CrownRating  int
	BeltHolder   string
	BeltDefenses int
}

const (
	weekW = 1080
	weekH = 540
)

// RenderWeeklyPoster draws a clean corporate-league weekly digest card.
func RenderWeeklyPoster(w WeeklyPoster) ([]byte, error) {
	fs, err := newFaces()
	if err != nil {
		return nil, err
	}
	c := newCanvas(weekW, weekH)
	c.rect(0, 0, weekW, 8, accentPrimary)

	c.pill(fs.bold(19), 40, 62, 16, 6, pillBg, pillBorder, inkHeading, "ИТОГИ НЕДЕЛИ")
	if p := strings.ToUpper(clean(w.PeriodLabel)); p != "" {
		c.textRight(fs.bold(20), weekW-40, 64, inkMuted, p)
	}

	// Three KPI cards across the middle.
	const kTop, kBot = 104.0, 316.0
	const gap = 22.0
	cardW := (float64(weekW) - 80 - 2*gap) / 3

	// KPI 1: Games played.
	x0 := 40.0
	c.card(x0, kTop, x0+cardW, kBot, 16)
	c.text(fs.bold(16), x0+24, kTop+38, inkMuted, "ПАРТИЙ ЗА НЕДЕЛЮ")
	c.text(fs.bold(56), x0+24, kTop+124, inkHeading, fmt.Sprintf("%d", w.TotalGames))
	c.text(fs.regular(16), x0+24, kBot-28, inkMuted, fmt.Sprintf("Побед: %d  ·  Ничьих: %d", w.Decisive, w.Draws))

	// KPI 2: ELO MVP.
	x1 := x0 + cardW + gap
	c.card(x1, kTop, x1+cardW, kBot, 16)
	c.text(fs.bold(16), x1+24, kTop+38, inkMuted, "ПРОРЫВ НЕДЕЛИ")
	if name := clean(w.MvpName); name != "" && w.MvpDelta > 0 {
		c.text(fs.bold(30), x1+24, kTop+106, inkMain, clip(name, 14))
		c.text(fs.bold(36), x1+24, kTop+158, accentGreen, fmt.Sprintf("+%d ELO", w.MvpDelta))
	} else {
		c.text(fs.bold(26), x1+24, kTop+116, inkMuted, "Пока ровно")
	}

	// KPI 3: Hottest rivalry.
	x2 := x1 + cardW + gap
	c.card(x2, kTop, x2+cardW, kBot, 16)
	c.text(fs.bold(16), x2+24, kTop+38, inkMuted, "ГЛАВНАЯ ПАРА")
	if pair := clean(w.TopPairNames); pair != "" && w.TopPairGames > 0 {
		c.text(fs.bold(24), x2+24, kTop+106, inkMain, clip(pair, 18))
		c.text(fs.bold(32), x2+24, kTop+156, slots[1], fmt.Sprintf("%d партий", w.TopPairGames))
	} else {
		c.text(fs.bold(24), x2+24, kTop+116, inkMuted, "Ждём дуэли")
	}

	// Bottom trophy strip: Crown + Belt.
	const bTop, bBot = 342.0, 498.0
	halfW := (float64(weekW) - 80 - gap) / 2

	c.cardTinted(40, bTop, 40+halfW, bBot, 16, pillGoldBg, accentGold)
	c.text(fs.bold(16), 66, bTop+38, pillGoldInk, "КОРОНА РЕЙТИНГА ELO")
	if ch := clean(w.CrownHolder); ch != "" {
		c.text(fs.bold(32), 66, bTop+94, inkMain, clip(ch, 18))
		c.text(fs.bold(20), 66, bBot-26, pillGoldInk, fmt.Sprintf("ELO %d", w.CrownRating))
	} else {
		c.text(fs.bold(26), 66, bTop+94, pillGoldInk, "Вакантна")
	}

	bx := 40 + halfW + gap
	c.cardTinted(bx, bTop, bx+halfW, bBot, 16, darkCardBg, darkCardEdge)
	c.text(fs.bold(16), bx+26, bTop+38, accentGold, "ПОЯС ЧЕМПИОНА")
	if bh := clean(w.BeltHolder); bh != "" {
		c.text(fs.bold(32), bx+26, bTop+94, inkOnDark, clip(bh, 18))
		c.text(fs.regular(19), bx+26, bBot-26, inkMutedDark, fmt.Sprintf("Защит подряд: %d", w.BeltDefenses))
	} else {
		c.text(fs.bold(26), bx+26, bTop+94, inkMutedDark, "Вакантен")
	}

	return c.png()
}
