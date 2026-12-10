package card

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"strings"
	"sync"
	"unicode/utf8"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
)

const ss = 2

var (
	surface       = rgb(0xf8fafc) // slate-50
	cardBg        = rgb(0xffffff)
	cardBorder    = rgb(0xe2e8f0) // slate-200
	darkCardBg    = rgb(0x111827) // gray-900 (Black chess corner)
	darkCardEdge  = rgb(0x334155) // slate-700
	whiteCardBg   = rgb(0xffffff) // crisp white (White chess corner)
	whiteCardEdge = rgb(0xcbd5e1) // slate-300
	dividerColor  = rgb(0xe2e8f0)
	inkMain       = rgb(0x0f172a) // slate-900
	inkHeading    = rgb(0x1e3a8a) // blue-900
	inkMuted      = rgb(0x475569) // slate-600
	inkOnDark     = rgb(0xf8fafc)
	inkMutedDark  = rgb(0x94a3b8)
	accentPrimary = rgb(0x1e40af) // blue-800
	accentGold    = rgb(0xd97706) // amber-600
	accentGreen   = rgb(0x059669) // emerald-600
	accentRed     = rgb(0xdc2626) // red-600
	pillBg        = rgb(0xeff6ff)
	pillBorder    = rgb(0xbfdbfe)
	pillGoldBg    = rgb(0xfef3c7)
	pillGoldInk   = rgb(0x92400e)
	whiteCol      = rgb(0xffffff)
	slots         = []color.RGBA{
		rgb(0x2563eb), rgb(0xea580c), rgb(0x059669), rgb(0xd97706),
		rgb(0xdb2777), rgb(0x7c3aed), rgb(0x0891b2), rgb(0xdc2626),
	}
)

func slot(i int) color.RGBA { return slots[i%len(slots)] }

func rgb(v uint32) color.RGBA {
	return color.RGBA{R: uint8(v >> 16), G: uint8(v >> 8), B: uint8(v), A: 0xff}
}

var (
	fontsOnce           sync.Once
	fontRegular, fontBd *opentype.Font
	fontsErr            error
)

func loadFonts() error {
	fontsOnce.Do(func() {
		if fontRegular, fontsErr = opentype.Parse(goregular.TTF); fontsErr != nil {
			return
		}
		fontBd, fontsErr = opentype.Parse(gobold.TTF)
	})
	return fontsErr
}

type faces struct{ m map[[2]int]font.Face }

func newFaces() (*faces, error) {
	if err := loadFonts(); err != nil {
		return nil, err
	}
	return &faces{m: map[[2]int]font.Face{}}, nil
}

func (f *faces) get(size int, bold bool) font.Face {
	k := [2]int{size, 0}
	src := fontRegular
	if bold {
		k[1], src = 1, fontBd
	}
	if fc, ok := f.m[k]; ok {
		return fc
	}
	fc, err := opentype.NewFace(src, &opentype.FaceOptions{Size: float64(size * ss), DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	f.m[k] = fc
	return fc
}

func (f *faces) regular(size int) font.Face { return f.get(size, false) }
func (f *faces) bold(size int) font.Face    { return f.get(size, true) }

type canvas struct {
	img  *image.RGBA
	w, h int
}

func newCanvas(w, h int) *canvas {
	c := &canvas{img: image.NewRGBA(image.Rect(0, 0, w*ss, h*ss)), w: w, h: h}
	c.rect(0, 0, float64(w), float64(h), surface)
	return c
}

func (c *canvas) set(x, y int, col color.RGBA) {
	if image.Pt(x, y).In(c.img.Rect) {
		c.img.SetRGBA(x, y, col)
	}
}

func blend(dst, src color.RGBA, alpha float64) color.RGBA {
	inv := 1 - alpha
	return color.RGBA{
		R: uint8(math.Round(float64(dst.R)*inv + float64(src.R)*alpha)),
		G: uint8(math.Round(float64(dst.G)*inv + float64(src.G)*alpha)),
		B: uint8(math.Round(float64(dst.B)*inv + float64(src.B)*alpha)),
		A: 0xff,
	}
}

func (c *canvas) rect(x0, y0, x1, y1 float64, col color.RGBA) {
	r := image.Rect(int(x0*ss), int(y0*ss), int(math.Ceil(x1*ss)), int(math.Ceil(y1*ss)))
	xdraw.Draw(c.img, r, image.NewUniform(col), image.Point{}, xdraw.Src)
}

func (c *canvas) roundRect(x0, y0, x1, y1, r float64, col color.RGBA) {
	if x1 <= x0 || y1 <= y0 {
		return
	}
	r = math.Min(r, math.Min(x1-x0, y1-y0)/2)
	c.rect(x0+r, y0, x1-r, y1, col)
	c.rect(x0, y0+r, x1, y1-r, col)
	for _, p := range [][2]float64{{x0 + r, y0 + r}, {x1 - r, y0 + r}, {x0 + r, y1 - r}, {x1 - r, y1 - r}} {
		c.disc(p[0], p[1], r, col)
	}
}

func (c *canvas) card(x0, y0, x1, y1, r float64) {
	c.cardTinted(x0, y0, x1, y1, r, cardBg, cardBorder)
}

func (c *canvas) cardTinted(x0, y0, x1, y1, r float64, fill, border color.RGBA) {
	shadow := blend(surface, inkMain, 0.05)
	c.roundRect(x0, y0+3, x1, y1+3, r, shadow)
	c.roundRect(x0, y0, x1, y1, r, border)
	c.roundRect(x0+1.5, y0+1.5, x1-1.5, y1-1.5, math.Max(0, r-1.5), fill)
}

func (c *canvas) disc(x, y, r float64, col color.RGBA) {
	cx, cy, rr := x*ss, y*ss, r*ss
	for py := int(cy - rr); py <= int(cy+rr)+1; py++ {
		for px := int(cx - rr); px <= int(cx+rr)+1; px++ {
			dx, dy := float64(px)+0.5-cx, float64(py)+0.5-cy
			if dx*dx+dy*dy <= rr*rr {
				c.set(px, py, col)
			}
		}
	}
}

func (c *canvas) line(x0, y0, x1, y1, w float64, col color.RGBA) {
	steps := int(math.Hypot(x1-x0, y1-y0)*ss) + 1
	for i := 0; i <= steps; i++ {
		t := float64(i) / float64(steps)
		c.disc(x0+(x1-x0)*t, y0+(y1-y0)*t, w/2, col)
	}
}

func (c *canvas) hline(x0, x1, y, w float64, col color.RGBA) {
	c.rect(x0, y-w/2, x1, y+w/2, col)
}

func (c *canvas) dashed(x0, x1, y, w float64, col color.RGBA) {
	const dash, gap = 10, 8
	for x := x0; x < x1; x += dash + gap {
		c.hline(x, math.Min(x+dash, x1), y, w, col)
	}
}

func (c *canvas) pill(f font.Face, x, y, padX, padY float64, fill, border, ink color.RGBA, label string) float64 {
	tw := measure(f, label)
	w := tw + padX*2
	asc := float64(f.Metrics().Ascent.Ceil()) / ss
	desc := float64(f.Metrics().Descent.Ceil()) / ss
	top := y - asc - padY
	bot := y + desc + padY
	r := (bot - top) / 2
	c.roundRect(x, top, x+w, bot, r, border)
	c.roundRect(x+1, top+1, x+w-1, bot-1, math.Max(0, r-1), fill)
	c.text(f, x+padX, y, ink, label)
	return w
}

func (c *canvas) pillRight(f font.Face, right, y, padX, padY float64, fill, border, ink color.RGBA, label string) float64 {
	w := measure(f, label) + padX*2
	return c.pill(f, right-w, y, padX, padY, fill, border, ink, label)
}

func (c *canvas) text(f font.Face, x, y float64, col color.RGBA, s string) {
	d := font.Drawer{Dst: c.img, Src: image.NewUniform(col), Face: f, Dot: fixed.P(int(x*ss), int(y*ss))}
	d.DrawString(s)
}

func (c *canvas) textRight(f font.Face, x, y float64, col color.RGBA, s string) {
	c.text(f, x-measure(f, s), y, col, s)
}

func (c *canvas) textCenter(f font.Face, x, y float64, col color.RGBA, s string) {
	c.text(f, x-measure(f, s)/2, y, col, s)
}

func measure(f font.Face, s string) float64 {
	return float64(font.MeasureString(f, s).Ceil()) / ss
}

func (c *canvas) png() ([]byte, error) {
	out := image.NewRGBA(image.Rect(0, 0, c.w, c.h))
	xdraw.CatmullRom.Scale(out, out.Bounds(), c.img, c.img.Bounds(), xdraw.Src, nil)
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// clean removes runes unsupported by gofont (e.g. emoji) and trims whitespace.
func clean(s string) string {
	_ = loadFonts()
	if fontRegular == nil {
		return strings.TrimSpace(s)
	}
	var buf sfnt.Buffer
	out := strings.Map(func(r rune) rune {
		if i, err := fontRegular.GlyphIndex(&buf, r); err != nil || i == 0 {
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(out), " ")
}

func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n-1]) + "…"
}

func niceStep(span, n int) int {
	if span <= 0 {
		return 10
	}
	for mag := 1; ; mag *= 10 {
		for _, m := range []int{1, 2, 5} {
			if s := m * mag; span/s <= n {
				return s
			}
		}
	}
}
