//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

func draw(dst, src *ebiten.Image, x, y, sx, sy float64) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(sx, sy)
	op.GeoM.Translate(x, y)
	op.Filter = ebiten.FilterNearest
	dst.DrawImage(src, op)
}

func (c *client) Draw(screen *ebiten.Image) {
	now := time.Now()
	if c.diag.enabled.Load() {
		defer c.diag.frame(now)
	}
	// The screen is not cleared between frames: the world covers its rectangle opaquely and
	// fillAround paints the rest, so the full-screen clear and fill are not needed.
	covered := image.Rectangle{}
	b := c.layout.bounds
	if c.ui == nil || c.ui.Bounds().Size() != b.Size() {
		if c.ui != nil {
			c.ui.Deallocate()
		}
		c.ui = ebiten.NewImage(b.Dx(), b.Dy())
	}
	ui := c.ui
	ui.Clear()
	r := c.layout.scene
	if p := c.view.shown; p != nil && len(p.Party) > 0 {
		if p.Battle != nil {
			c.frame = resize(c.frame, r.Size())
			c.frame.Fill(ink)
			c.drawBattle(p)
			draw(ui, c.frame, float64(r.Min.X), float64(r.Min.Y), 1, 1)
		} else {
			// The overworld is painted in artwork pixels and scaled once to the canvas, so the
			// LPC artwork keeps its detail and every pixel of it is the same size.
			r = c.layout.view
			c.worldFit = c.fit
			if m, ok := c.maps[p.Pos.Map]; ok && !m.Outdoors() {
				c.worldFit.world = c.fit.mapScale(r, m.W*scenery.Tile, m.H*scenery.Tile)
			}
			c.world = resize(c.world, c.worldFit.artSize(r))
			c.world.Fill(ink)
			tags := c.drawOverworld(c.world, p, now)
			c.present(screen, c.world, r, c.worldFit.world)
			covered = c.fit.toDevice(r)
			for _, t := range tags {
				px, py := r.Min.X+t.x-smallFont.width(t.name)/2, r.Min.Y+t.y-smallFont.line()
				smallFont.draw(ui, px+1, py+1, t.name, ink)
				smallFont.draw(ui, px, py, t.name, paper)
				if t.battling {
					x := r.Min.X + t.x
					badge := box(x-5, py-smallFont.line()-2, 10, smallFont.line()+2)
					rect(ui, badge, ink)
					smallFont.center(ui, badge, "!", gold)
				}
			}
		}
		if !c.ready(p) {
			bodyFont.center(ui, r, "Charting the coast…", paper)
		}
		if s, ok := c.view.current(); ok {
			k := c.view.progress(c.now)
			switch s.kind {
			case encounter:
				if k < .33 {
					rect(ui, r, color.NRGBA{255, 223, 175, uint8(110 * (1 - 3*k))})
				} else {
					w := int(float64(r.Dx()) * (k - .33) / 1.34)
					rect(ui, box(r.Min.X, r.Min.Y, w, r.Dy()), ink)
					rect(ui, box(r.Max.X-w, r.Min.Y, w, r.Dy()), ink)
				}
			case fadeOut:
				rect(ui, r, color.NRGBA{16, 29, 38, uint8(255 * min(1, k*1.6))})
			case fadeIn:
				rect(ui, r, color.NRGBA{16, 29, 38, uint8(255 * (1 - min(1, k*2)))})
			case recovery:
				rect(ui, r, ink)
				titleFont.center(ui, r, "Back to safety", gold)
			}
		}
	}
	c.interfaceAt(ui)
	if c.panel == "" {
		c.diag.draw(ui, r)
	}
	c.drawTooltip(ui)
	fillAround(screen, covered, deep)
	c.present(screen, ui, c.layout.bounds, c.fit.scale)
}

// fillAround fills dst with clr except for the rectangle covered.
func fillAround(dst *ebiten.Image, covered image.Rectangle, clr color.Color) {
	b := dst.Bounds()
	covered = covered.Intersect(b)
	if covered.Empty() {
		dst.Fill(clr)
		return
	}
	for _, r := range []image.Rectangle{
		image.Rect(b.Min.X, b.Min.Y, b.Max.X, covered.Min.Y),
		image.Rect(b.Min.X, covered.Max.Y, b.Max.X, b.Max.Y),
		image.Rect(b.Min.X, covered.Min.Y, covered.Min.X, covered.Max.Y),
		image.Rect(covered.Max.X, covered.Min.Y, b.Max.X, covered.Max.Y),
	} {
		if !r.Empty() {
			dst.SubImage(r).(*ebiten.Image).Fill(clr)
		}
	}
}

// present draws img, which covers the UI rectangle r at scale device pixels per image pixel,
// onto the canvas. Pixels are sampled, not blended, except that a half scale averages each
// two by two block of image pixels into exactly one device pixel.
func (c *client) present(screen, img *ebiten.Image, r image.Rectangle, scale float64) {
	at := c.fit.toDevice(r)
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterPixelated}
	switch {
	case scale == .5:
		op.Filter = ebiten.FilterLinear
	case scale == math.Trunc(scale):
		// At a whole scale every device pixel lies inside one image pixel, so nearest
		// sampling gives the same pixels as the far costlier pixelated filter.
		op.Filter = ebiten.FilterNearest
	}
	op.GeoM.Scale(scale, scale)
	op.GeoM.Translate(float64(at.Min.X), float64(at.Min.Y))
	screen.SubImage(at).(*ebiten.Image).DrawImage(img, op)
}

// resize reuses img when it already has the given size.
func resize(img *ebiten.Image, size image.Point) *ebiten.Image {
	if img != nil && img.Bounds().Size() == size {
		return img
	}
	if img != nil {
		img.Deallocate()
	}
	return ebiten.NewImage(size.X, size.Y)
}

func spriteKey(species int) string { return fmt.Sprintf("beast-%d.png", species) }

func (c *client) beast(dst *ebiten.Image, species int, x, y, scale, flash float64, flip bool) {
	c.beastAlpha(dst, species, x, y, scale, flash, flip, 1)
}

// beastAlpha draws like beast, faded to alpha.
func (c *client) beastAlpha(dst *ebiten.Image, species int, x, y, scale, flash float64, flip bool, alpha float32) {
	name := spriteKey(species)
	sprite := c.images[name]
	if sprite == nil {
		c.load(name)
		return
	}
	op := &ebiten.DrawImageOptions{Filter: ebiten.FilterNearest}
	if flip {
		op.GeoM.Scale(-scale, scale)
		x += float64(sprite.Bounds().Dx()) * scale
	} else {
		op.GeoM.Scale(scale, scale)
	}
	op.GeoM.Translate(math.Round(x), math.Round(y))
	op.ColorScale.Scale(1, float32(1-.55*flash), float32(1-.65*flash), 1)
	op.ColorScale.ScaleAlpha(alpha)
	dst.DrawImage(sprite, op)
}

func (c *client) itemIcon(dst *ebiten.Image, i, x, y, scale int) {
	if dst == nil {
		return
	}
	if img := c.images["details.png"]; img != nil {
		draw(dst, img.SubImage(image.Rect(16*i, 0, 16*(i+1), 16)).(*ebiten.Image), float64(x), float64(y), float64(scale), float64(scale))
	} else {
		c.load("details.png")
	}
}

func (c *client) drawBattle(p *game.Player) {
	dst := c.frame
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	if scene := c.images[battleScene(p)]; scene != nil {
		scale := max(float64(w)/240, float64(h)/140)
		draw(dst, scene, (float64(w)-240*scale)/2, (float64(h)-140*scale)/2, scale, scale)
	}
	s, active := c.view.current()
	k := c.view.progress(c.now)
	monsters := c.view.posed(c.now)
	for i, m := range monsters {
		x, y, size := float64(w)*.07, float64(h)*.56, 1.65
		if i == 1 {
			x, y, size = float64(w)*.58, float64(h)*.26, 1.25
		}
		size *= min(1, float64(h)/180)
		y = min(y, float64(h)-54*size)
		flash, cardHP := 0.0, m.HP
		visible := m.HP > 0
		dir := 1.0 - 2*float64(i)
		if active && s.enter {
			x -= dir * 100 * math.Pow(1-min(1, k*1.6), 2)
		}
		if active && s.kind == battleBeat {
			b := s.beat
			switch {
			case b.Kind == game.BeatStrike && b.Side != i && k < .46:
				x += dir * 14 * math.Sin(math.Pi*k/.46)
				y -= 5 * math.Sin(math.Pi*k/.46)
			case b.Kind == game.BeatStrike && b.Side == i:
				visible = c.view.monsters[i].HP > 0
				if k > .32 && k < .72 && c.view.monsters[i].HP > b.Monster.HP {
					x += 3 * math.Sin(k*72)
					flash = .75 + .25*math.Sin(k*72)
					c.itemIcon(dst, 3, int(x+24), int(y+17), 1)
					if b.Element > 0 && b.Element <= len(game.Elements) {
						tint := elemental(game.Element(b.Element - 1))
						for j := range 3 {
							offset := int(k*18) + j*7
							rect(dst, box(int(x)+15+offset, int(y)+13+j*5, 5-j, 2), tint)
						}
					}
				}
			case b.Kind == game.BeatFaint && b.Side == i:
				visible = k < .65
				y += 28 * k
				size *= 1 - k*.85
			case b.Kind == game.BeatSend && b.Side == i:
				x -= dir * 95 * (1 - k)
			case b.Kind == game.BeatCapture && i == 1:
				if k <= .24 {
					t := k / .24
					c.itemIcon(dst, abs(b.Value)-1, int(38+(x-21)*t), int(float64(h)*.72+(y-float64(h)*.72)*t-40*math.Sin(t*math.Pi)), 1)
				} else if k < snareSettles || b.Value > 0 {
					visible = false
					jiggle := 2 * math.Sin(k*58)
					c.itemIcon(dst, abs(b.Value)-1, int(x+23+jiggle), int(y+43), 1)
				} else {
					flash = (1 - k) * 2
				}
			}
		}
		if visible {
			c.beast(dst, m.Species, x, y, size, flash, i == 1)
		}
		c.statusCard(dst, battleCards(image.Pt(w, h))[i], m, cardHP, i == 0, i == 1 && c.view.caught(m.Species, c.now))
	}
}

func abs(n int) int {
	return max(n, -n)
}

// statusCard shows a monster's type emblem, name, level, HP and, for the player's side, XP.
// A check on the emblem marks an opponent whose species the rider has caught before.
func (c *client) statusCard(dst *ebiten.Image, card image.Rectangle, m game.Monster, hp int, mine, caught bool) {
	panel(dst, card)
	left, right, top := card.Min.X+6, card.Max.X-6, card.Min.Y
	baseline := top + 16
	s := game.Dex[m.Species]
	level := levelText(m.Level)
	emblem, nameX, name, levelX := cardHeader(card, s.Name, level, uiFonts)
	c.emblem(dst, s.Type, emblem.Min.X, emblem.Min.Y)
	if caught && dst != nil {
		if c.caughtBadge == nil {
			c.caughtBadge = ebiten.NewImageFromImage(caughtImage())
		}
		at := caughtBadge(emblem)
		draw(dst, c.caughtBadge, float64(at.Min.X), float64(at.Min.Y), 1, 1)
	}
	titleFont.draw(dst, nameX, baseline-titleFont.ascent, name, paper)
	smallFont.draw(dst, levelX, baseline-smallFont.ascent, level, gold)
	hpBar(dst, box(left, top+20, right-left, hpBarHeight), hp, m.MaxHP())
	numbers := hpNumbers(hp, m.MaxHP())
	smallFont.draw(dst, right-smallFont.width(numbers), top+36-smallFont.ascent, numbers, mist)
	if mine {
		gauge(dst, box(left, top+39, right-left, 3), m.XP, m.NextXP(), gold)
	}
}
