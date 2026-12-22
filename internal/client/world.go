//go:build js && wasm

package client

import (
	"image"
	"math"
	"slices"
	"time"

	"github.com/hajimehoshi/ebiten/v2"
	"lowtide/internal/game"
	"lowtide/internal/scenery"
)

// scene is a map's artwork with its ground painted once into a single texture.
type scene struct {
	scenery.Scene
	ground *ebiten.Image
	people []string
}

// riderLook gives every rider a stable appearance from their ID.
func riderLook(id int64) int { return int(uint64(id) % 6) }

func (c *client) sceneFor(id int) *scene {
	if s, ok := c.scenes[id]; ok {
		return s
	}
	m, ok := c.maps[id]
	if !ok {
		return nil
	}
	s := &scene{Scene: scenery.Build(id, m)}
	for _, n := range m.NPCs {
		s.people = append(s.people, scenery.PersonSheet(n.Look))
	}
	c.scenes[id] = s
	return s
}

// sceneReady loads a map's artwork and reports whether it can be drawn without gaps.
func (c *client) sceneReady(p *game.Player) bool {
	s := c.sceneFor(p.Pos.Map)
	if s == nil {
		return false
	}
	ready := true
	for _, name := range append(s.Sheets(), append(s.people, scenery.PersonSheet(riderLook(p.ID)))...) {
		if c.images[name] == nil {
			c.load(name)
			ready = false
		}
	}
	if ready && s.ground == nil {
		s.ground = ebiten.NewImage(s.W, s.H)
		for _, sp := range s.Ground {
			c.sprite(s.ground, sp, 0, 0, 0)
		}
	}
	return ready
}

// sprite draws sp offset by the camera, skipping it if it is off screen or still loading.
func (c *client) sprite(dst *ebiten.Image, sp scenery.Sprite, camX, camY, frame int) {
	x, y := sp.X-camX, sp.Y-camY
	b := dst.Bounds()
	if x >= b.Max.X || y >= b.Max.Y || x+sp.Src.Dx() <= 0 || y+sp.Src.Dy() <= 0 {
		return
	}
	img := c.images[sp.Sheet]
	if img == nil {
		c.load(sp.Sheet)
		return
	}
	src := sp.Src.Add(image.Pt(frame*sp.Src.Dx(), 0))
	draw(dst, img.SubImage(src).(*ebiten.Image), float64(x), float64(y), 1, 1)
}

// tag is a rider's name, drawn at interface resolution above their head.
type tag struct {
	x, y int
	name string
}

// drawOverworld renders the map around the player into dst, which has twice the
// interface's resolution, and returns the name tags to draw over it.
func (c *client) drawOverworld(dst *ebiten.Image, p *game.Player) []tag {
	pos := p.Pos
	m, ok := c.maps[pos.Map]
	s := c.sceneFor(pos.Map)
	if !ok || s == nil || s.ground == nil {
		return nil
	}
	for id, other := range c.scenes {
		if id != pos.Map && (c.p == nil || id != c.p.Pos.Map) && other.ground != nil {
			other.ground.Deallocate()
			delete(c.scenes, id)
		}
	}
	now := c.now
	const t = scenery.Tile
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	x, y := float64(pos.X), float64(pos.Y)
	if a, ok := c.actors[p.ID]; ok && a.Pos.Map == pos.Map {
		x, y = a.point(now)
	}
	camera := func(size, view int, at float64) int {
		if size < view {
			return (size - view) / 2
		}
		return max(0, min(size-view, int(math.Round(at*t+t/2))-view/2))
	}
	camX, camY := camera(s.W, w, x), camera(s.H, h, y)
	draw(dst, s.ground, float64(-camX), float64(-camY), 1, 1)
	wave := int(now.UnixMilli() / 260 % 4)
	for _, sp := range s.Water {
		c.sprite(dst, sp, camX, camY, wave)
	}
	objects := slices.Clone(s.Objects)
	for _, npc := range m.NPCs {
		objects = append(objects, scenery.Person(npc.Look, npc.X, npc.Y, 0, 0))
	}
	var tags []tag
	add := func(id int64, name string, x, y float64, dir, frame int) {
		sp := scenery.PersonAt(riderLook(id), int(math.Round(x*t)), int(math.Round(y*t)), dir, frame)
		objects = append(objects, sp)
		if name != "" {
			tags = append(tags, tag{(sp.X - camX + sp.Src.Dx()/2) / uiScale, (sp.Y - camY + 10) / uiScale, name})
		}
	}
	for id, a := range c.actors {
		if a.Pos.Map != pos.Map {
			continue
		}
		x, y := a.point(now)
		frame := 0
		if d := now.Sub(a.start); d < 170*time.Millisecond && (a.fromX != float64(a.Pos.X) || a.fromY != float64(a.Pos.Y)) {
			// Each step plays half of the eight-frame LPC walk cycle, alternating feet.
			frame = 1 + 4*((a.Pos.X+a.Pos.Y)%2) + min(3, int(d.Seconds()/.14*4))
		}
		name := a.Name
		if id == p.ID {
			name = ""
		}
		add(id, name, x, y, a.Dir, frame)
	}
	if a, ok := c.actors[p.ID]; !ok || a.Pos.Map != pos.Map {
		add(p.ID, "", float64(pos.X), float64(pos.Y), p.Dir, 0)
	}
	slices.SortStableFunc(objects, func(a, b scenery.Sprite) int { return a.Depth - b.Depth })
	for _, sp := range objects {
		c.sprite(dst, sp, camX, camY, 0)
	}
	return tags
}
