//go:build js && wasm

package client

import (
	"embed"
	"image"
	"image/color"
	"math"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
)

//go:embed fonts/*.ttf
var fontFiles embed.FS

// typeface is a pixel font used at its native size, with integer metrics.
type typeface struct {
	face                      text.Face
	ascent, descent, cap, gap int
	shift                     float64
}

var (
	logoFont  = loadFont("Silkscreen-Regular.ttf", 16)
	titleFont = loadFont("Galmuri11-Bold.ttf", 12)
	bodyFont  = loadFont("Galmuri11.ttf", 12)
	smallFont = loadFont("Galmuri9.ttf", 10)
)

func loadFont(name string, size float64) *typeface {
	raw, err := fontFiles.ReadFile("fonts/" + name)
	if err != nil {
		panic(err)
	}
	parsed, err := opentype.Parse(raw)
	if err != nil {
		panic(err)
	}
	// Full hinting rounds advances and kerning to whole pixels, so glyphs never land between pixels.
	x, err := opentype.NewFace(parsed, &opentype.FaceOptions{Size: size, DPI: 72, Hinting: font.HintingFull})
	if err != nil {
		panic(err)
	}
	face := text.NewGoXFace(x)
	m := face.Metrics()
	ascent := math.Round(m.HAscent)
	return &typeface{
		face:    face,
		ascent:  int(ascent),
		descent: int(math.Round(m.HDescent)),
		cap:     int(math.Round(m.CapHeight)),
		gap:     int(math.Round(m.HLineGap)),
		// Keep the baseline on a whole pixel when a font's ascent is fractional.
		shift: ascent - m.HAscent,
	}
}

// line is the distance between baselines in compact game text boxes.
func (t *typeface) line() int { return t.ascent + t.descent }

func (t *typeface) width(s string) int { return int(math.Ceil(text.Advance(s, t.face))) }

// draw places the top of the line box at y; the baseline is y+ascent.
func (t *typeface) draw(dst *ebiten.Image, x, y int, s string, tint color.Color) {
	if dst == nil || s == "" {
		return
	}
	op := &text.DrawOptions{}
	op.GeoM.Translate(float64(x), float64(y)+t.shift)
	op.ColorScale.ScaleWithColor(tint)
	text.Draw(dst, s, t.face, op)
}

// center optically centers capital letters inside r.
func (t *typeface) center(dst *ebiten.Image, r image.Rectangle, s string, tint color.Color) {
	t.draw(dst, r.Min.X+(r.Dx()-t.width(s))/2, r.Min.Y+(r.Dy()-t.cap+1)/2-(t.ascent-t.cap), s, tint)
}

func (t *typeface) fit(s string, width int) string { return fitText(s, width, t.width) }

func (t *typeface) wrap(s string, width int) []string { return wrapText(s, width, t.width) }

// paragraph wraps s into r, revealing at most letters runes for typewriter text.
func (t *typeface) paragraph(dst *ebiten.Image, r image.Rectangle, s string, tint color.Color, letters int) {
	if dst == nil {
		return
	}
	for i, line := range t.wrap(s, r.Dx()) {
		y := r.Min.Y + i*t.line()
		if y+t.line() > r.Max.Y || letters <= 0 {
			break
		}
		runes := []rune(line)
		t.draw(dst, r.Min.X, y, string(runes[:min(letters, len(runes))]), tint)
		letters -= len(runes) + 1
	}
}

// lines reports how many paragraph lines fit in a box of the given height.
func (t *typeface) lines(height int) int { return max(1, height/t.line()) }
