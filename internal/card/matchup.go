package card

import (
	"fmt"
)

// Side describes one player on a chess fight-night matchup poster.
type Side struct {
	Name        string
	LichessNick string
	Rating      int
	WinDelta    int // positive gain on win
	LossDelta   int // negative loss on defeat
	HasCrown    bool
	HasBelt     bool
}

// MatchCard is the input for RenderMatchCard.
type MatchCard struct {
	TimeControl string // e.g. "5+0 · БЛИЦ"
	TitleFight  bool   // belt or crown on the line
	TitleNote   string // e.g. "БОЙ ЗА ПОЯС · 2 ЗАЩИТЫ"
	White       Side
	Black       Side
	WinsW       int
	Draws       int
	WinsB       int
	StreakNote  string // optional H2H streak text
	LichessCode string // optional 8-char Lichess ID
}

const (
	matchW = 1080
	matchH = 560
)

// RenderMatchCard draws a crisp fight-night White-vs-Black chess matchup PNG.
func RenderMatchCard(m MatchCard) ([]byte, error) {
	fs, err := newFaces()
	if err != nil {
		return nil, err
	}
	c := newCanvas(matchW, matchH)

	barCol := accentPrimary
	if m.TitleFight {
		barCol = accentGold
	}
	c.rect(0, 0, matchW, 8, barCol)

	// Header: subtle 2x2 chess emblem + sentence-case time control & title tag.
	c.roundRect(40, 36, 68, 64, 5, inkMain)
	c.roundRect(42, 38, 66, 62, 4, whiteCardBg)
	c.rect(42, 38, 54, 50, accentPrimary)
	c.rect(54, 50, 66, 62, inkMain)

	tcLabel := clean(m.TimeControl)
	if tcLabel == "" {
		tcLabel = "Шахматы"
	}
	c.text(fs.bold(21), 82, 57, inkMain, tcLabel)

	if m.TitleFight {
		badge := clean(m.TitleNote)
		if badge == "" {
			badge = "Титульный бой"
		}
		c.pillRight(fs.bold(17), matchW-40, 56, 14, 5, pillGoldBg, accentGold, pillGoldInk, badge)
	} else if m.LichessCode != "" {
		c.textRight(fs.regular(18), matchW-40, 57, inkMuted, "lichess.org/"+clean(m.LichessCode))
	}

	// Left = WHITE (ivory card), Right = BLACK (walnut card).
	const cardTop, cardBot = 92.0, 364.0
	drawChessCorner(c, fs, 40, cardTop, 504, cardBot, true, m.White)
	drawChessCorner(c, fs, 576, cardTop, matchW-40, cardBot, false, m.Black)

	// Center VS medallion.
	cx, cy := float64(matchW)/2, (cardTop+cardBot)/2
	c.disc(cx, cy, 44, surface)
	c.disc(cx, cy, 36, barCol)
	c.textCenter(fs.bold(24), cx, cy+9, whiteCol, "vs")

	// Bottom H2H card.
	const hTop, hBot = 390.0, 524.0
	c.card(40, hTop, matchW-40, hBot, 14)
	c.text(fs.bold(17), 68, hTop+38, inkMain, "Личные встречи")
	if note := clean(m.StreakNote); note != "" {
		c.textCenter(fs.regular(16), cx, hTop+38, inkMuted, clip(note, 34))
	}

	total := m.WinsW + m.Draws + m.WinsB
	scoreStr := "Первая встреча"
	if total > 0 {
		if m.Draws > 0 {
			scoreStr = fmt.Sprintf("%d : %d : %d", m.WinsW, m.Draws, m.WinsB)
		} else {
			scoreStr = fmt.Sprintf("%d : %d", m.WinsW, m.WinsB)
		}
	}
	c.textRight(fs.bold(21), matchW-68, hTop+39, inkMain, scoreStr)

	// Proportional H2H split bar (White wins = tournament green | Draws = warm stone | Black wins = walnut).
	const barX0, barX1, barY0, barY1 = 68.0, matchW - 68.0, hTop + 62, hTop + 82
	barW := barX1 - barX0
	c.roundRect(barX0, barY0, barX1, barY1, 10, dividerColor)
	if total > 0 {
		wFrac := float64(m.WinsW) / float64(total)
		dFrac := float64(m.Draws) / float64(total)
		bFrac := float64(m.WinsB) / float64(total)
		x := barX0
		if m.WinsW > 0 {
			w := barW * wFrac
			c.roundRect(x, barY0, x+w, barY1, 10, accentPrimary)
			x += w
		}
		if m.Draws > 0 {
			w := barW * dFrac
			c.rect(x, barY0, x+w, barY1, rgb(0xb8afa2))
			x += w
		}
		if m.WinsB > 0 {
			w := barW * bFrac
			c.roundRect(barX1-w, barY0, barX1, barY1, 10, darkCardBg)
		}
	}

	if total > 0 {
		sub := fmt.Sprintf("Белые: %d  ·  Ничьи: %d  ·  Чёрные: %d", m.WinsW, m.Draws, m.WinsB)
		c.text(fs.regular(15), 68, hBot-16, inkMuted, sub)
	} else {
		c.text(fs.regular(15), 68, hBot-16, inkMuted, "История пары начинается с этой партии")
	}

	return c.png()
}

func drawChessCorner(c *canvas, fs *faces, x0, y0, x1, y1 float64, isWhite bool, s Side) {
	fill, border := darkCardBg, darkCardEdge
	mainInk, subInk := inkOnDark, inkMutedDark
	sideTag := "Чёрные"
	tagFill, tagBorder, tagInk := rgb(0x2e2821), rgb(0x4a4136), inkOnDark
	if isWhite {
		fill, border = whiteCardBg, whiteCardEdge
		mainInk, subInk = inkMain, inkMuted
		sideTag = "Белые"
		tagFill, tagBorder, tagInk = pillBg, pillBorder, inkMain
	}
	c.cardTinted(x0, y0, x1, y1, 14, fill, border)

	px := x0 + 24
	c.pill(fs.bold(14), px, y0+38, 12, 4, tagFill, tagBorder, tagInk, sideTag)
	var titleBadge string
	switch {
	case s.HasCrown && s.HasBelt:
		titleBadge = "Корона и Пояс"
	case s.HasBelt:
		titleBadge = "Пояс"
	case s.HasCrown:
		titleBadge = "Корона"
	}
	if titleBadge != "" {
		c.pillRight(fs.bold(14), x1-24, y0+38, 10, 4, pillGoldBg, accentGold, pillGoldInk, titleBadge)
	}

	name := clean(s.Name)
	if name == "" {
		name = "Игрок"
	}
	c.text(fs.bold(32), px, y0+112, mainInk, clip(name, 16))

	if nick := clean(s.LichessNick); nick != "" {
		c.text(fs.regular(16), px, y0+140, subInk, "@"+clip(nick, 22))
	}

	c.text(fs.bold(28), px, y1-64, mainInk, fmt.Sprintf("ELO %d", s.Rating))
	if s.WinDelta != 0 || s.LossDelta != 0 {
		winCol := accentGreen
		lossCol := accentRed
		if !isWhite {
			winCol = rgb(0x52c48c)
			lossCol = rgb(0xe57373)
		}
		winTxt := fmt.Sprintf("+%d победа", s.WinDelta)
		c.text(fs.bold(16), px, y1-26, winCol, winTxt)
		lossTxt := fmt.Sprintf("%d поражение", s.LossDelta)
		c.text(fs.regular(16), px+measure(fs.bold(16), winTxt)+16, y1-26, lossCol, lossTxt)
	}
}
