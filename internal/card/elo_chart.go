package card

import (
	"fmt"
	"math"
)

// EloSeries is one player's rating trajectory over recent games.
type EloSeries struct {
	Name   string
	Points []int // chronological ratings (starting from StartRating)
	Rating int   // latest rating
}

// EloChart is the input for RenderEloChart.
type EloChart struct {
	Title    string
	Subtitle string
	Series   []EloSeries // ordered by current rating desc (max ~8 drawn cleanly)
}

const (
	eloW = 1080
	eloH = 620
)

// RenderEloChart renders a crisp multi-player ELO trajectory PNG.
func RenderEloChart(ec EloChart) ([]byte, error) {
	fs, err := newFaces()
	if err != nil {
		return nil, err
	}
	c := newCanvas(eloW, eloH)
	c.rect(0, 0, eloW, 8, accentPrimary)

	title := clean(ec.Title)
	if title == "" {
		title = "Динамика рейтинга ELO"
	}
	c.text(fs.bold(26), 44, 56, inkMain, title)
	if sub := clean(ec.Subtitle); sub != "" {
		c.text(fs.regular(17), 44, 84, inkMuted, sub)
	}

	// Main plot card + right legend panel.
	const (
		plotCardX0 = 40.0
		plotCardY0 = 108.0
		plotCardX1 = 768.0
		plotCardY1 = 580.0
		legX0      = 788.0
		legX1      = 1040.0
	)
	c.card(plotCardX0, plotCardY0, plotCardX1, plotCardY1, 16)
	c.card(legX0, plotCardY0, legX1, plotCardY1, 16)

	series := ec.Series
	if len(series) > 8 {
		series = series[:8]
	}

	minR, maxR, maxLen := 950, 1050, 2
	for _, s := range series {
		if len(s.Points) > maxLen {
			maxLen = len(s.Points)
		}
		for _, v := range s.Points {
			if v < minR {
				minR = v
			}
			if v > maxR {
				maxR = v
			}
		}
	}
	step := niceStep(maxR-minR+40, 5)
	if step < 20 {
		step = 20
	}
	yMin := (minR/step)*step - step
	yMax := ((maxR/step)+1)*step + step
	if yMax-yMin < 80 {
		yMin, yMax = 940, 1060
		step = 20
	}

	const (
		px0 = plotCardX0 + 68
		px1 = plotCardX1 - 28
		py0 = plotCardY0 + 34
		py1 = plotCardY1 - 44
	)
	yOf := func(v int) float64 {
		t := float64(v-yMin) / float64(yMax-yMin)
		return py1 - t*(py1-py0)
	}

	// Horizontal grid + labels.
	for v := yMin; v <= yMax; v += step {
		y := yOf(v)
		if v == 1000 {
			c.dashed(px0, px1, y, 2, rgb(0x94a3b8))
		} else {
			c.hline(px0, px1, y, 1, dividerColor)
		}
		c.textRight(fs.regular(15), px0-10, y+5, inkMuted, fmt.Sprintf("%d", v))
	}
	c.text(fs.regular(14), px0, plotCardY1-14, inkMuted, "Старт (1000)")
	c.textRight(fs.regular(14), px1, plotCardY1-14, inkMuted, "Сейчас")

	// Draw polylines: #1 leader carries a stronger stroke so hierarchy reads at a glance.
	for idx := len(series) - 1; idx >= 0; idx-- {
		s := series[idx]
		col := slot(idx)
		pts := s.Points
		if len(pts) == 0 {
			continue
		}
		strokeW := 2.4
		if idx == 0 {
			strokeW = 3.8
		}
		if len(pts) == 1 {
			y := yOf(pts[0])
			c.disc(px1, y, 5, col)
			continue
		}
		for i := 0; i < len(pts)-1; i++ {
			xA := px0 + (px1-px0)*float64(i)/float64(len(pts)-1)
			xB := px0 + (px1-px0)*float64(i+1)/float64(len(pts)-1)
			c.line(xA, yOf(pts[i]), xB, yOf(pts[i+1]), strokeW, col)
		}
		lastY := yOf(pts[len(pts)-1])
		c.disc(px1, lastY, 6, whiteCol)
		c.disc(px1, lastY, 4.5, col)
	}

	// Right legend.
	c.text(fs.bold(16), legX0+20, plotCardY0+36, inkMain, "Игроки")
	rowY := plotCardY0 + 74
	for idx, s := range series {
		if rowY > plotCardY1-24 {
			break
		}
		col := slot(idx)
		c.disc(legX0+28, rowY-6, 6, col)
		name := clip(clean(s.Name), 13)
		if name == "" {
			name = "Игрок"
		}
		c.text(fs.bold(17), legX0+44, rowY, inkMain, name)
		c.textRight(fs.bold(17), legX1-18, rowY, col, fmt.Sprintf("%d", s.Rating))
		rowY += math.Min(54, (plotCardY1-plotCardY0-88)/math.Max(1, float64(len(series))))
	}

	return c.png()
}
