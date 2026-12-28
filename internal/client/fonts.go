//go:build js && wasm

package client

import (
	"image"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
)

// typeface draws a pixel font at its native size; fontMetrics measures it.
type typeface struct {
	fontMetrics
	face text.Face
}

var (
	titleFont = loadFont(titleSpec)
	bodyFont  = loadFont(bodySpec)
	smallFont = loadFont(smallSpec)
)

func loadFont(s fontSpec) *typeface {
	return &typeface{fontMetrics: s.metrics(), face: text.NewGoXFace(s.face())}
}

// draw places the top of the line box at y; the baseline is y+ascent.
func (t *typeface) draw(dst *ebiten.Image, x, y int, s string, tint color.Color) {
	t.drawScaled(dst, x, y, 1, s, tint)
}

// drawScaled draws s with each of the font's pixels n destination pixels across.
func (t *typeface) drawScaled(dst *ebiten.Image, x, y, n int, s string, tint color.Color) {
	if dst == nil || s == "" {
		return
	}
	op := &text.DrawOptions{}
	op.GeoM.Scale(float64(n), float64(n))
	op.GeoM.Translate(float64(x), float64(y)+float64(n)*t.shift)
	op.ColorScale.ScaleWithColor(tint)
	text.Draw(dst, s, t.face, op)
}

// center optically centers capital letters inside r.
func (t *typeface) center(dst *ebiten.Image, r image.Rectangle, s string, tint color.Color) {
	t.draw(dst, r.Min.X+(r.Dx()-t.width(s))/2, t.capTop(r), s, tint)
}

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
