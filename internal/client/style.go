//go:build js && wasm

package client

import (
	"image"
	"image/color"

	"github.com/hajimehoshi/ebiten/v2"
)

// rounded fills r with its corners cut by one pixel, or two on larger shapes, which reads as a
// slightly rounded corner at pixel scale.
func rounded(dst *ebiten.Image, r image.Rectangle, tint color.Color) {
	if dst == nil || r.Empty() {
		return
	}
	k := 1
	if r.Dx() >= 12 && r.Dy() >= 12 {
		k = 2
	}
	if r.Dx() <= 2*k || r.Dy() <= 2*k {
		rect(dst, r, tint)
		return
	}
	for i := range k {
		rect(dst, image.Rect(r.Min.X+k-i, r.Min.Y+i, r.Max.X-k+i, r.Min.Y+i+1), tint)
		rect(dst, image.Rect(r.Min.X+k-i, r.Max.Y-i-1, r.Max.X-k+i, r.Max.Y-i), tint)
	}
	rect(dst, image.Rect(r.Min.X, r.Min.Y+k, r.Max.X, r.Max.Y-k), tint)
}

// panel is the background of a box, menu or card: a restrained lighter edge around the
// deep teal surface.
func panel(dst *ebiten.Image, r image.Rectangle) {
	rounded(dst, r, rim)
	rounded(dst, r.Inset(1), plate)
}

// menuPanel is the background of a full-screen menu: the panel over a plain backdrop, so the
// world doesn't peek around its edges.
func menuPanel(dst *ebiten.Image, l layout) {
	rect(dst, image.Rect(0, headerHeight, l.bounds.Max.X, l.bounds.Max.Y), deep)
	panel(dst, l.menu)
}

// noticePanel is the background of a notification or an important confirmation: a panel with a
// gold edge, so it stands apart from the boxes around it.
func noticePanel(dst *ebiten.Image, r image.Rectangle) {
	rounded(dst, r, gold)
	rounded(dst, r.Inset(1), plate)
}

// goldTab is a panel's title on a gold tab, drawn over the panel's top edge (see panelTab).
func goldTab(dst *ebiten.Image, r image.Rectangle, label string) {
	rounded(dst, r, ink)
	rounded(dst, r.Inset(1), gold)
	rect(dst, image.Rect(r.Min.X+3, r.Min.Y+1, r.Max.X-3, r.Min.Y+2), goldHi)
	titleFont.center(dst, r, label, ink)
}

// inset is a recessed well inside a panel, such as a list or the D-pad's center.
func inset(dst *ebiten.Image, r image.Rectangle) {
	rounded(dst, r, ink)
	rounded(dst, image.Rect(r.Min.X+1, r.Min.Y+1, r.Max.X-1, r.Max.Y), deep)
}

// outline draws a one-pixel frame around r.
func outline(dst *ebiten.Image, r image.Rectangle, tint color.Color) {
	rect(dst, box(r.Min.X, r.Min.Y, r.Dx(), 1), tint)
	rect(dst, box(r.Min.X, r.Max.Y-1, r.Dx(), 1), tint)
	rect(dst, box(r.Min.X, r.Min.Y, 1, r.Dy()), tint)
	rect(dst, box(r.Max.X-1, r.Min.Y, 1, r.Dy()), tint)
}

// separator is a thin vertical divider, as between the top bar's sections.
func separator(dst *ebiten.Image, x, top, bottom int) {
	rect(dst, image.Rect(x, top, x+1, bottom), rim)
}

// nameplate draws a rider's name centered above (x, y) in a compact dark translucent box,
// with each of the font's pixels n destination pixels across, and a gold ! above it while
// they battle.
func nameplate(dst *ebiten.Image, t *typeface, x, y, n int, name string, battling bool) {
	w := n * t.width(name)
	top := y - n*t.line()
	plate := box(x-w/2-2*n, top+n*(t.ascent-t.cap-1), nameplateWidth(t.width(name), n), n*(t.cap+t.descent+2))
	rounded(dst, plate, shade)
	t.drawScaled(dst, x-w/2, top, n, name, paper)
	if battling {
		badge := box(x-4*n, plate.Min.Y-n*(t.cap+3), 9*n, n*(t.cap+2))
		rounded(dst, badge, gold)
		t.drawScaled(dst, x-n*t.width("!")/2, badge.Min.Y-n*(t.ascent-t.cap-1), n, "!", ink)
	}
}

// bevel draws a button frame in r: a dark outline, or gold when focused, around a face with a
// lit top edge and a two-pixel shaded lip. Pressed, the face sinks onto the lip. It returns
// the rectangle to center the face's content in, a pixel lower when pressed.
func bevel(dst *ebiten.Image, r image.Rectangle, t tone, pressed, focused bool) image.Rectangle {
	edge := ink
	if focused {
		edge = gold
	} else if t == disabledTone {
		edge = tile
	}
	rounded(dst, r, edge)
	in := r.Inset(1)
	if t == disabledTone {
		rounded(dst, in, t.face)
		return r
	}
	rounded(dst, in, t.lo)
	face := image.Rect(in.Min.X, in.Min.Y, in.Max.X, in.Max.Y-2)
	if pressed {
		face = face.Add(image.Pt(0, 1))
	}
	rounded(dst, face, t.face)
	if !pressed {
		rect(dst, image.Rect(face.Min.X+2, face.Min.Y, face.Max.X-2, face.Min.Y+1), t.hi)
	}
	if pressed {
		return r.Add(image.Pt(0, 1))
	}
	return r
}

// iconKey names an icon rendered in one color.
type iconKey struct {
	name string
	fg   color.RGBA
}

// icon draws the named icon with its top left at (x, y), '#' in fg. Each icon is rendered
// once per color and then drawn as an image.
func (c *client) icon(dst *ebiten.Image, name string, x, y int, fg color.RGBA) {
	c.iconScaled(dst, name, x, y, max(1, iconScale[name]), fg)
}

// iconScaled is icon with each of the icon's pixels n UI pixels across.
func (c *client) iconScaled(dst *ebiten.Image, name string, x, y, n int, fg color.RGBA) {
	if dst == nil {
		return
	}
	k := iconKey{name, fg}
	img := c.iconCache[k]
	if img == nil {
		img = ebiten.NewImageFromImage(iconImage(iconRows(name), fg))
		if c.iconCache == nil {
			c.iconCache = map[iconKey]*ebiten.Image{}
		}
		c.iconCache[k] = img
	}
	draw(dst, img, float64(x), float64(y), float64(n), float64(n))
}
