//go:build js && wasm

package client

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"sort"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

type actor struct {
	protocol.Avatar
	fromX, fromY float64
	start        time.Time
}

func (a actor) point(now time.Time) (float64, float64) {
	k := min(1, max(0, now.Sub(a.start).Seconds()/.14))
	return a.fromX + (float64(a.Pos.X)-a.fromX)*k, a.fromY + (float64(a.Pos.Y)-a.fromY)*k
}

func (c *client) mergeAvatar(a protocol.Avatar, now time.Time) {
	old, ok := c.actors[a.ID]
	if ok && old.Pos == a.Pos {
		old.Avatar = a
		c.actors[a.ID] = old
		return
	}
	x, y := float64(a.Pos.X), float64(a.Pos.Y)
	if ok && game.Nearby(a.Pos, old.Pos, 1) {
		x, y = old.point(now)
	}
	c.actors[a.ID] = actor{a, x, y, now}
}

func draw(dst, src *ebiten.Image, x, y, sx, sy float64) {
	op := &ebiten.DrawImageOptions{}
	op.GeoM.Scale(sx, sy)
	op.GeoM.Translate(x, y)
	op.Filter = ebiten.FilterNearest
	dst.DrawImage(src, op)
}

func (c *client) Draw(screen *ebiten.Image) {
	screen.Fill(deep)
	r := c.layout.scene
	if p := c.view.shown; p != nil && len(p.Party) > 0 {
		if c.frame == nil || c.frame.Bounds().Size() != r.Size() {
			if c.frame != nil {
				c.frame.Deallocate()
			}
			c.frame = ebiten.NewImage(r.Dx(), r.Dy())
		}
		c.frame.Fill(ink)
		if p.Battle != nil {
			c.drawBattle(p)
		} else {
			c.drawOverworld(p)
		}
		draw(screen, c.frame, float64(r.Min.X), float64(r.Min.Y), 1, 1)
		if !c.ready(p) {
			center(screen, r, "Charting the coast...", paper)
		}
		if s, ok := c.view.current(); ok {
			k := c.view.progress(c.now)
			switch s.kind {
			case encounter:
				if k < .33 {
					rect(screen, r, color.NRGBA{255, 223, 175, uint8(110 * (1 - 3*k))})
				} else {
					w := int(float64(r.Dx()) * (k - .33) / 1.34)
					rect(screen, box(r.Min.X, r.Min.Y, w, r.Dy()), ink)
					rect(screen, box(r.Max.X-w, r.Min.Y, w, r.Dy()), ink)
				}
			case fadeOut:
				rect(screen, r, color.NRGBA{16, 29, 38, uint8(255 * min(1, k*1.6))})
			case fadeIn:
				rect(screen, r, color.NRGBA{16, 29, 38, uint8(255 * (1 - min(1, k*2)))})
			case recovery:
				rect(screen, r, ink)
				center(screen, r, "BACK TO SAFETY", gold)
			}
		}
	}
	c.interfaceAt(screen)
}

type walker struct {
	x, y, look, dir, frame int
	name                   string
}

func (c *client) drawOverworld(p *game.Player) {
	pos := p.Pos
	m, ok := c.maps[pos.Map]
	atlas, people := c.images["tiles.png"], c.images["people.png"]
	if !ok || atlas == nil || people == nil {
		return
	}
	now := c.now
	w, h := c.frame.Bounds().Dx(), c.frame.Bounds().Dy()
	x, y := float64(pos.X), float64(pos.Y)
	if a, ok := c.actors[p.ID]; ok && a.Pos.Map == pos.Map {
		x, y = a.point(now)
	}
	camera := func(size, view int, at float64) int {
		if size < view {
			return (size - view) / 2
		}
		return max(0, min(size-view, int(math.Round(at*16+8))-view/2))
	}
	camX, camY := camera(m.W*16, w, x), camera(m.H*16, h, y)
	anim := int(now.UnixMilli() / 190 % 12)
	for row := max(0, camY/16); row < m.H && row*16 < camY+h; row++ {
		for col := max(0, camX/16); col < m.W && col*16 < camX+w; col++ {
			t := m.Tile(col, row)
			src := atlas.SubImage(image.Rect(t*16, m.Theme*16, t*16+16, m.Theme*16+16)).(*ebiten.Image)
			x, y := col*16-camX, row*16-camY
			draw(c.frame, src, float64(x), float64(y), 1, 1)
			if t == game.Surf {
				phase := (anim + col*3 + row) % 12
				rect(c.frame, box(x+phase, y+6+(col+row)%3, 3, 1), color.NRGBA{193, 237, 214, 138})
			} else if t == game.Flower && (anim+row+col*3)%12 < 2 {
				rect(c.frame, box(x+5, y+5, 1, 1), color.NRGBA{255, 233, 170, 190})
			}
		}
	}
	sprites := make([]walker, 0, len(m.NPCs)+len(c.actors)+1)
	for _, npc := range m.NPCs {
		sprites = append(sprites, walker{npc.X*16 - camX, npc.Y*16 - camY, npc.Look, 0, 0, ""})
	}
	for id, a := range c.actors {
		if a.Pos.Map != pos.Map {
			continue
		}
		x, y := a.point(now)
		frame := 0
		if now.Sub(a.start) < 170*time.Millisecond && (a.fromX != float64(a.Pos.X) || a.fromY != float64(a.Pos.Y)) {
			frame = 1 + (a.Pos.X+a.Pos.Y)%2
		}
		name := a.Name
		if id == p.ID {
			name = ""
		}
		sprites = append(sprites, walker{int(math.Round(x*16)) - camX, int(math.Round(y*16)) - camY, 0, a.Dir, frame, name})
	}
	if a, ok := c.actors[p.ID]; !ok || a.Pos.Map != pos.Map {
		sprites = append(sprites, walker{pos.X*16 - camX, pos.Y*16 - camY, 0, p.Dir, 0, ""})
	}
	sort.SliceStable(sprites, func(i, j int) bool { return sprites[i].y < sprites[j].y })
	for _, a := range sprites {
		if a.x < -24 || a.x > w+12 || a.y < -16 || a.y > h+20 {
			continue
		}
		i := (3*a.dir + a.frame) * 16
		src := people.SubImage(image.Rect(i, a.look*20, i+16, a.look*20+20)).(*ebiten.Image)
		draw(c.frame, src, float64(a.x), float64(a.y-5), 1, 1)
		if a.name != "" {
			px := a.x + 8 - 7*len(a.name)/2
			words(c.frame, px+1, a.y-18, a.name, ink)
			words(c.frame, px, a.y-19, a.name, paper)
		}
	}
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
		card := box(5, 5, 106, 34)
		if i == 0 {
			card = box(w-111, h-49, 106, 44)
		}
		panel(dst, card)
		words(dst, card.Min.X+5, card.Min.Y+2, fmt.Sprintf("%s L%d", game.Dex[m.Species].Name, m.Level), paper)
		hpColor := leaf
		if m.HP*3 < m.MaxHP() {
			hpColor = ember
		}
		gauge(dst, box(card.Min.X+4, card.Min.Y+16, card.Dx()-8, 6), cardHP, m.MaxHP(), hpColor)
		words(dst, card.Min.X+5, card.Min.Y+21, fmt.Sprintf("HP %d/%d", cardHP, m.MaxHP()), mist)
		if i == 0 {
			gauge(dst, box(card.Min.X+4, card.Min.Y+35, card.Dx()-8, 5), m.XP, m.NextXP(), gold)
		}
	}
}

func abs(n int) int {
	return max(n, -n)
}
