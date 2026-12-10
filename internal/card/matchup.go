package card

import (
	"fmt"
	"strings"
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

	// Header pills.
	tcLabel := strings.ToUpper(clean(m.TimeControl))
	if tcLabel == "" {
		tcLabel = "ШАХМАТЫ"
	}
	c.pill(fs.bold(20), 40, 62, 16, 6, pillBg, pillBorder, inkHeading, tcLabel)

	if m.TitleFight {
		badge := strings.ToUpper(clean(m.TitleNote))
		if badge == "" {
			badge = "ТИТУЛЬНЫЙ БОЙ"
		}
		c.pillRight(fs.bold(20), matchW-40, 62, 16, 6, pillGoldBg, accentGold, pillGoldInk, badge)
	} else if m.LichessCode != "" {
		c.textRight(fs.regular(20), matchW-40, 64, inkMuted, "lichess.org/"+clean(m.LichessCode))
	}

	// Left = WHITE (ivory card), Right = BLACK (obsidian card).
	const cardTop, cardBot = 100.0, 366.0
	drawChessCorner(c, fs, 40, cardTop, 504, cardBot, true, m.White)
	drawChessCorner(c, fs, 576, cardTop, matchW-40, cardBot, false, m.Black)

	// Center VS medallion.
	cx, cy := float64(matchW)/2, (cardTop+cardBot)/2
	c.disc(cx, cy, 46, surface)
	c.disc(cx, cy, 38, barCol)
	vsInk := whiteCol
	if m.TitleFight {
		vsInk = inkMain
	}
	c.textCenter(fs.bold(28), cx, cy+10, vsInk, "VS")

	// Bottom H2H card.
	const hTop, hBot = 392.0, 524.0
	c.card(40, hTop, matchW-40, hBot, 16)
	c.text(fs.bold(18), 68, hTop+38, inkHeading, "ЛИЧНЫЕ ВСТРЕЧИ")
	if note := clean(m.StreakNote); note != "" {
		c.textCenter(fs.regular(18), cx, hTop+38, inkMuted, clip(note, 34))
	}

	total := m.WinsW + m.Draws + m.WinsB
	scoreStr := "ПЕРВАЯ ВСТРЕЧА"
	if total > 0 {
		if m.Draws > 0 {
			scoreStr = fmt.Sprintf("%d : %d : %d", m.WinsW, m.Draws, m.WinsB)
		} else {
			scoreStr = fmt.Sprintf("%d : %d", m.WinsW, m.WinsB)
		}
	}
	c.textRight(fs.bold(22), matchW-68, hTop+39, inkMain, scoreStr)

	// Proportional H2H split bar (White wins | Draws | Black wins).
	const barX0, barX1, barY0, barY1 = 68.0, matchW - 68.0, hTop + 62, hTop + 88
	barW := barX1 - barX0
	c.roundRect(barX0, barY0, barX1, barY1, 13, dividerColor)
	if total > 0 {
		wFrac := float64(m.WinsW) / float64(total)
		dFrac := float64(m.Draws) / float64(total)
		bFrac := float64(m.WinsB) / float64(total)
		x := barX0
		if m.WinsW > 0 {
			w := barW * wFrac
			c.roundRect(x, barY0, x+w, barY1, 13, slots[0])
			x += w
		}
		if m.Draws > 0 {
			w := barW * dFrac
			c.rect(x, barY0, x+w, barY1, rgb(0x94a3b8))
			x += w
		}
		if m.WinsB > 0 {
			w := barW * bFrac
			c.roundRect(barX1-w, barY0, barX1, barY1, 13, darkCardBg)
		}
	}

	// Sub-caption under bar.
	if total > 0 {
		sub := fmt.Sprintf("Белые: %d  ·  Ничьи: %d  ·  Чёрные: %d", m.WinsW, m.Draws, m.WinsB)
		c.text(fs.regular(15), 68, hBot-14, inkMuted, sub)
	} else {
		c.text(fs.regular(15), 68, hBot-14, inkMuted, "История пары начинается с этой партии")
	}

	return c.png()
}

func drawChessCorner(c *canvas, fs *faces, x0, y0, x1, y1 float64, isWhite bool, s Side) {
	fill, border := darkCardBg, darkCardEdge
	mainInk, subInk := inkOnDark, inkMutedDark
	sideTag := "ЧЁРНЫЕ"
	tagFill, tagBorder, tagInk := rgb(0x1f2937), rgb(0x475569), inkOnDark
	if isWhite {
		fill, border = whiteCardBg, whiteCardEdge
		mainInk, subInk = inkMain, inkMuted
		sideTag = "БЕЛЫЕ"
		tagFill, tagBorder, tagInk = rgb(0xf1f5f9), rgb(0xcbd5e1), inkMain
	}
	c.cardTinted(x0, y0, x1, y1, 18, fill, border)

	// Top row inside corner: side pill + optional title badge.
	px := x0 + 24
	c.pill(fs.bold(15), px, y0+40, 12, 5, tagFill, tagBorder, tagInk, sideTag)
	var titleBadge string
	switch {
	case s.HasCrown && s.HasBelt:
		titleBadge = "КОРОНА + ПОЯС"
	case s.HasBelt:
		titleBadge = "ПОЯС"
	case s.HasCrown:
		titleBadge = "КОРОНА"
	}
	if titleBadge != "" {
		c.pillRight(fs.bold(14), x1-24, y0+40, 10, 4, pillGoldBg, accentGold, pillGoldInk, titleBadge)
	}

	// Player name.
	name := clean(s.Name)
	if name == "" {
		name = "Игрок"
	}
	c.text(fs.bold(34), px, y0+114, mainInk, clip(name, 16))

	if nick := clean(s.LichessNick); nick != "" {
		c.text(fs.regular(17), px, y0+142, subInk, "@"+clip(nick, 22))
	}

	// ELO rating & stakes.
	c.text(fs.bold(30), px, y1-66, mainInk, fmt.Sprintf("ELO %d", s.Rating))
	if s.WinDelta != 0 || s.LossDelta != 0 {
		winCol := accentGreen
		lossCol := accentRed
		if !isWhite {
			winCol = rgb(0x34d399)
			lossCol = rgb(0xf87171)
		}
		winTxt := fmt.Sprintf("+%d за победу", s.WinDelta)
		c.text(fs.bold(17), px, y1-28, winCol, winTxt)
		lossTxt := fmt.Sprintf("%d за поражение", s.LossDelta)
		c.text(fs.regular(17), px+measure(fs.bold(17), winTxt)+16, y1-28, lossCol, lossTxt)
	}
}
