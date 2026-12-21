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
	"github.com/hajimehoshi/ebiten/v2/text"
	"golang.org/x/image/font/basicfont"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

var night = color.RGBA{R: 23, G: 41, B: 50, A: 255}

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
	dst.DrawImage(src, op)
}

func (c *client) Draw(screen *ebiten.Image) {
	screen.Fill(night)
	if c.p == nil || len(c.p.Party) == 0 {
		return
	}
	if c.frame == nil {
		c.frame = ebiten.NewImage(sceneW, sceneH)
	}
	c.frame.Fill(night)
	if c.p.Battle != nil {
		c.drawBattle()
	} else {
		c.drawOverworld()
	}
	r := c.element("viewport").Call("getBoundingClientRect")
	x, y, w, h := r.Get("left").Float(), r.Get("top").Float(), r.Get("width").Float(), r.Get("height").Float()
	if w > 0 && h > 0 {
		draw(screen, c.frame, math.Round(x), math.Round(y), w/sceneW, h/sceneH)
	}
}

type walker struct {
	x, y, look, dir, frame int
	name                   string
}

func (c *client) drawOverworld() {
	pos := c.p.Pos
	m, ok := c.maps[pos.Map]
	atlas, people := c.images["tiles.png"], c.images["people.png"]
	if !ok || atlas == nil || people == nil {
		return
	}
	now := time.Now()
	x, y := float64(pos.X), float64(pos.Y)
	if a, ok := c.actors[c.p.ID]; ok {
		x, y = a.point(now)
	}
	camX := max(0, min(m.W*16-sceneW, int(x*16+8)-sceneW/2))
	camY := max(0, min(m.H*16-sceneH, int(y*16+8)-sceneH/2))
	for row := camY / 16; row < m.H && row*16 < camY+sceneH; row++ {
		for col := camX / 16; col < m.W && col*16 < camX+sceneW; col++ {
			t := m.Tile(col, row)
			src := atlas.SubImage(image.Rect(t*16, m.Theme*16, t*16+16, m.Theme*16+16)).(*ebiten.Image)
			draw(c.frame, src, float64(col*16-camX), float64(row*16-camY), 1, 1)
		}
	}
	sprites := make([]walker, 0, len(m.NPCs)+len(c.actors)+1)
	for _, npc := range m.NPCs {
		sprites = append(sprites, walker{npc.X*16 - camX, npc.Y*16 - camY, npc.Look, 0, 0, ""})
	}
	for id, a := range c.actors {
		x, y := a.point(now)
		frame := 0
		if now.Sub(a.start) < 170*time.Millisecond && (a.fromX != float64(a.Pos.X) || a.fromY != float64(a.Pos.Y)) {
			frame = 1 + (a.Pos.X+a.Pos.Y)%2
		}
		name := a.Name
		if id == c.p.ID {
			name = ""
		}
		sprites = append(sprites, walker{int(math.Round(x*16)) - camX, int(math.Round(y*16)) - camY, 0, a.Dir, frame, name})
	}
	if _, ok := c.actors[c.p.ID]; !ok {
		sprites = append(sprites, walker{pos.X*16 - camX, pos.Y*16 - camY, 0, c.p.Dir, 0, ""})
	}
	sort.SliceStable(sprites, func(i, j int) bool { return sprites[i].y < sprites[j].y })
	for _, a := range sprites {
		if a.x < -24 || a.x > sceneW+12 || a.y < -16 || a.y > sceneH+20 {
			continue
		}
		i := (3*a.dir + a.frame) * 16
		src := people.SubImage(image.Rect(i, a.look*20, i+16, a.look*20+20)).(*ebiten.Image)
		draw(c.frame, src, float64(a.x), float64(a.y-5), 1, 1)
		if a.name != "" {
			px := a.x + 8 - 7*len(a.name)/2
			text.Draw(c.frame, a.name, basicfont.Face7x13, px+1, a.y-7, night)
			text.Draw(c.frame, a.name, basicfont.Face7x13, px, a.y-8, color.RGBA{R: 255, G: 236, B: 208, A: 255})
		}
	}
}

func (c *client) drawBattle() {
	p, b := c.p, c.p.Battle
	theme := 0
	if p.Pos.Map == 3 || p.Pos.Map == 8 {
		theme = 2
	}
	if p.Pos.Map == 5 || p.Pos.Map == 9 {
		theme = 3
	}
	if p.Pos.Map == 7 {
		theme = 1
	}
	name := fmt.Sprintf("scene-%d.png", theme)
	if scene := c.images[name]; scene != nil {
		draw(c.frame, scene, 0, 0, 1, float64(sceneH)/140)
	} else {
		c.load(name)
	}
	for i, m := range [2]game.Monster{p.Party[b.Active], b.Foes[b.Enemy]} {
		name := fmt.Sprintf("beast-%d.png", m.Species)
		sprite := c.images[name]
		if sprite == nil {
			c.load(name)
			continue
		}
		if i == 0 {
			draw(c.frame, sprite, -2, 62, 1.9, 1.55)
		} else {
			draw(c.frame, sprite, 132, 34, 1.4, 1.4)
		}
	}
	if time.Now().Before(c.effectUntil) {
		if img := c.images["details.png"]; img != nil {
			draw(c.frame, img.SubImage(image.Rect(48, 0, 64, 16)).(*ebiten.Image), 148, 68, 1.7, 1.7)
		} else {
			c.load("details.png")
		}
	}
}
