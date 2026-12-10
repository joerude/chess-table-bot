package card

import (
	"fmt"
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

	c.roundRect(40, 36, 68, 64, 5, inkMain)
	c.roundRect(42, 38, 66, 62, 4, whiteCardBg)
	c.rect(42, 38, 54, 50, accentPrimary)
	c.rect(54, 50, 66, 62, inkMain)

	c.text(fs.bold(24), 82, 58, inkMain, "Итоги недели")
	if p := clean(w.PeriodLabel); p != "" {
		c.textRight(fs.regular(19), weekW-40, 58, inkMuted, p)
	}

	// Three compact stat cards across the middle.
	const kTop, kBot = 96.0, 308.0
	const gap = 20.0
	cardW := (float64(weekW) - 80 - 2*gap) / 3

	// KPI 1: Games played.
	x0 := 40.0
	c.card(x0, kTop, x0+cardW, kBot, 14)
	c.text(fs.bold(15), x0+24, kTop+36, inkMuted, "Партий за неделю")
	c.text(fs.bold(54), x0+24, kTop+122, inkHeading, fmt.Sprintf("%d", w.TotalGames))
	c.text(fs.regular(15), x0+24, kBot-26, inkMuted, fmt.Sprintf("Побед: %d  ·  Ничьих: %d", w.Decisive, w.Draws))

	// KPI 2: ELO MVP.
	x1 := x0 + cardW + gap
	c.card(x1, kTop, x1+cardW, kBot, 14)
	c.text(fs.bold(15), x1+24, kTop+36, inkMuted, "Прорыв недели")
	if name := clean(w.MvpName); name != "" && w.MvpDelta > 0 {
		c.text(fs.bold(28), x1+24, kTop+104, inkMain, clip(name, 14))
		c.text(fs.bold(34), x1+24, kTop+154, accentGreen, fmt.Sprintf("+%d ELO", w.MvpDelta))
	} else {
		c.text(fs.bold(24), x1+24, kTop+112, inkMuted, "Пока ровно")
	}

	// KPI 3: Hottest rivalry.
	x2 := x1 + cardW + gap
	c.card(x2, kTop, x2+cardW, kBot, 14)
	c.text(fs.bold(15), x2+24, kTop+36, inkMuted, "Главная пара")
	if pair := clean(w.TopPairNames); pair != "" && w.TopPairGames > 0 {
		c.text(fs.bold(23), x2+24, kTop+104, inkMain, clip(pair, 18))
		c.text(fs.bold(30), x2+24, kTop+152, accentGold, fmt.Sprintf("%d партий", w.TopPairGames))
	} else {
		c.text(fs.bold(23), x2+24, kTop+112, inkMuted, "Ждём дуэли")
	}

	// Bottom title strip: Crown + Belt.
	const bTop, bBot = 336.0, 496.0
	halfW := (float64(weekW) - 80 - gap) / 2

	c.cardTinted(40, bTop, 40+halfW, bBot, 14, pillGoldBg, accentGold)
	c.text(fs.bold(15), 66, bTop+36, pillGoldInk, "Корона рейтинга ELO")
	if ch := clean(w.CrownHolder); ch != "" {
		c.text(fs.bold(30), 66, bTop+94, inkMain, clip(ch, 18))
		c.text(fs.bold(19), 66, bBot-26, pillGoldInk, fmt.Sprintf("ELO %d", w.CrownRating))
	} else {
		c.text(fs.bold(24), 66, bTop+94, pillGoldInk, "Вакантна")
	}

	bx := 40 + halfW + gap
	c.cardTinted(bx, bTop, bx+halfW, bBot, 14, darkCardBg, darkCardEdge)
	c.text(fs.bold(15), bx+26, bTop+36, accentGold, "Пояс чемпиона")
	if bh := clean(w.BeltHolder); bh != "" {
		c.text(fs.bold(30), bx+26, bTop+94, inkOnDark, clip(bh, 18))
		c.text(fs.regular(18), bx+26, bBot-26, inkMutedDark, fmt.Sprintf("Защит подряд: %d", w.BeltDefenses))
	} else {
		c.text(fs.bold(24), bx+26, bTop+94, inkMutedDark, "Вакантен")
	}

	return c.png()
}
