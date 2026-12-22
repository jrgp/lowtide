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
	sheets []string
}

var riderSheets = [6]string{
	scenery.PersonSheet(0), scenery.PersonSheet(1), scenery.PersonSheet(2),
	scenery.PersonSheet(3), scenery.PersonSheet(4), scenery.PersonSheet(5),
}

func (c *client) sceneFor(id int) *scene {
	if s, ok := c.scenes[id]; ok {
		return s
	}
	m, ok := c.maps[id]
	if !ok {
		return nil
	}
	s := &scene{Scene: scenery.Build(id, m)}
	s.sheets = s.Sheets()
	for _, n := range m.NPCs {
		sp := scenery.Person(n.Look, n.X, n.Y, 0, 0)
		s.Objects = append(s.Objects, sp)
		if !slices.Contains(s.sheets, sp.Sheet) {
			s.sheets = append(s.sheets, sp.Sheet)
		}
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
	if s.ground != nil {
		return true
	}
	ready := true
	for _, name := range s.sheets {
		if c.images[name] == nil {
			c.load(name)
			ready = false
		}
	}
	if name := riderSheets[uint64(p.ID)%6]; c.images[name] == nil {
		c.load(name)
		ready = false
	}
	if ready {
		s.ground = ebiten.NewImage(s.W, s.H)
		c.diag.textures++
		for _, sp := range s.Ground {
			c.sprite(s.ground, sp, 0, 0, 0)
		}
	}
	return ready
}

type spriteSource struct {
	sheet string
	rect  image.Rectangle
}

// sprite draws sp offset by the camera, skipping it if it is off screen or still loading.
func (c *client) sprite(dst *ebiten.Image, sp scenery.Sprite, camX, camY, frame int) {
	x, y := sp.X-camX, sp.Y-camY
	b := dst.Bounds()
	if x >= b.Max.X || y >= b.Max.Y || x+sp.Src.Dx() <= 0 || y+sp.Src.Dy() <= 0 {
		return
	}
	src := spriteSource{sp.Sheet, sp.Src.Add(image.Pt(frame*sp.Src.Dx(), 0))}
	tile := c.sprites[src]
	if tile == nil {
		img := c.images[sp.Sheet]
		if img == nil {
			c.load(sp.Sheet)
			return
		}
		tile = img.SubImage(src.rect).(*ebiten.Image)
		if c.sprites == nil {
			c.sprites = make(map[spriteSource]*ebiten.Image)
		}
		c.sprites[src] = tile
	}
	draw(dst, tile, float64(x), float64(y), 1, 1)
}

// tag is a rider's name, drawn at interface resolution above their head.
type tag struct {
	x, y int
	name string
}

// drawOverworld renders the map around the player into dst, which has twice the
// interface's resolution, and returns the name tags to draw over it.
func (c *client) drawOverworld(dst *ebiten.Image, p *game.Player, now time.Time) []tag {
	pos := p.Pos
	s := c.sceneFor(pos.Map)
	if s == nil || s.ground == nil {
		return nil
	}
	for id, other := range c.scenes {
		if id != pos.Map && (c.p == nil || id != c.p.Pos.Map) && other.ground != nil {
			other.ground.Deallocate()
			delete(c.scenes, id)
		}
	}
	const t = scenery.Tile
	w, h := dst.Bounds().Dx(), dst.Bounds().Dy()
	x, y := float64(pos.X), float64(pos.Y)
	local := c.move.local
	if local.Pos.Map != pos.Map {
		local = actor{}
		local.Pos, local.Dir = pos, p.Dir
	}
	x, y = local.point(now)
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
	objects := c.objects[:0]
	visible := image.Rect(camX, camY, camX+w, camY+h)
	for _, sp := range s.Objects {
		if visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			objects = append(objects, sp)
		}
	}
	tags := c.tags[:0]
	add := func(id int64, name string, a actor) {
		x, y := a.point(now)
		frame := 0
		if d := now.Sub(a.start); a.duration != 0 && d < a.duration+time.Second/60 {
			// Each step plays half of the eight-frame LPC walk cycle, alternating feet.
			frame = 1 + 4*((a.Pos.X+a.Pos.Y)%2) + min(3, int(max(0, d)*4/a.duration))
		}
		sp := scenery.PersonFrame(riderSheets[uint64(id)%6], int(math.Round(x*t)), int(math.Round(y*t)), a.Dir, frame)
		if !visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			return
		}
		objects = append(objects, sp)
		if name != "" {
			tags = append(tags, tag{(sp.X - camX + sp.Src.Dx()/2) / uiScale, (sp.Y - camY + 10) / uiScale, name})
		}
	}
	for id, a := range c.actors {
		if a.Pos.Map == pos.Map {
			add(id, a.Name, a)
		}
	}
	add(p.ID, "", local)
	slices.SortStableFunc(objects, func(a, b scenery.Sprite) int { return a.Depth - b.Depth })
	for _, sp := range objects {
		c.sprite(dst, sp, camX, camY, 0)
	}
	c.objects, c.tags = objects, tags
	return tags
}
