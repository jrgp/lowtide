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
	"lowtide/internal/protocol"
)

func (c *client) mergeAvatar(a protocol.Avatar, now time.Time) {
	old, ok := c.actors[a.ID]
	if ok && game.Nearby(a.Pos, old.Pos, 1) {
		old = old.retarget(a.Pos, a.Dir, now, game.StepInterval)
		old.Avatar = a
		c.actors[a.ID] = old
		return
	}
	c.actors[a.ID] = actor{Avatar: a}
}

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
	screen.Fill(deep)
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
			// The overworld is drawn at screen resolution so LPC artwork keeps its full detail.
			c.world = resize(c.world, r.Size().Mul(uiScale))
			c.world.Fill(ink)
			tags := c.drawOverworld(c.world, p, now)
			draw(screen, c.world, float64(r.Min.X*uiScale), float64(r.Min.Y*uiScale), 1, 1)
			for _, t := range tags {
				px, py := r.Min.X+t.x-smallFont.width(t.name)/2, r.Min.Y+t.y-smallFont.line()
				smallFont.draw(ui, px+1, py+1, t.name, ink)
				smallFont.draw(ui, px, py, t.name, paper)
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
		c.diag.draw(ui, c.layout.scene)
	}
	draw(screen, ui, 0, 0, uiScale, uiScale)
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
				} else if k < .67 || b.Value > 0 {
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
		card := box(5, 5, 108, 40)
		if i == 0 {
			card = box(w-113, h-50, 108, 45)
		}
		hpColor := leaf
		if m.HP*3 < m.MaxHP() {
			hpColor = ember
		}
		statusCard(dst, card, m, cardHP, hpColor, i == 0)
	}
}

func abs(n int) int {
	return max(n, -n)
}

// statusCard shows a monster's name, level, HP and, for the player's side, XP.
func statusCard(dst *ebiten.Image, card image.Rectangle, m game.Monster, hp int, hpColor color.RGBA, mine bool) {
	panel(dst, card)
	left, right, top := card.Min.X+6, card.Max.X-6, card.Min.Y
	baseline := top + 16
	titleFont.draw(dst, left, baseline-titleFont.ascent, game.Dex[m.Species].Name, paper)
	level := fmt.Sprintf("Lv%d", m.Level)
	smallFont.draw(dst, right-smallFont.width(level), baseline-smallFont.ascent, level, gold)
	smallFont.draw(dst, left, top+26-smallFont.ascent, "HP", gold)
	gauge(dst, box(left+15, top+20, right-left-15, 6), hp, m.MaxHP(), hpColor)
	numbers := fmt.Sprintf("%d/%d", hp, m.MaxHP())
	smallFont.draw(dst, right-smallFont.width(numbers), top+36-smallFont.ascent, numbers, mist)
	if mine {
		gauge(dst, box(left, top+39, right-left, 3), m.XP, m.NextXP(), gold)
	}
}
