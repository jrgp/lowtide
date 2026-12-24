//go:build js && wasm

package client

import (
	"cmp"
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
	npcs   []npcSprite
}

// npcSprite is a standing NPC and the offset of its breathing.
type npcSprite struct {
	scenery.Sprite
	phase time.Duration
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
	for i, n := range m.NPCs {
		sp := scenery.Person(n.Look, n.X, n.Y, 0, 0)
		s.npcs = append(s.npcs, npcSprite{sp, breathPhase(uint64(id)<<8 | uint64(i))})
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
	name := game.RiderLook(p.ID, p.Appearance).Sheet
	if c.images[name] == nil {
		c.load(name)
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
	if c.images[name] == nil {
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
	if tile := c.spriteTile(sp, frame); tile != nil {
		draw(dst, tile, float64(x), float64(y), 1, 1)
	}
}

func (c *client) spriteTile(sp scenery.Sprite, frame int) *ebiten.Image {
	src := spriteSource{sp.Sheet, sp.Src.Add(image.Pt(frame*sp.Src.Dx(), 0))}
	tile := c.sprites[src]
	if tile == nil {
		img := c.images[sp.Sheet]
		if img == nil {
			c.load(sp.Sheet)
			return nil
		}
		tile = img.SubImage(src.rect).(*ebiten.Image)
		if c.sprites == nil {
			c.sprites = make(map[spriteSource]*ebiten.Image)
		}
		c.sprites[src] = tile
	}
	return tile
}

// tag is a rider's name, drawn at interface resolution above their head.
type tag struct {
	id       int64
	x, y     int
	name     string
	battling bool
}

// cameraLift is how many artwork pixels at the bottom of the view the dialogue box covers,
// easing in and out so the camera glides to keep the rider above it.
func (c *client) cameraLift(now time.Time) int {
	target := 0.0
	if v := c.layout.view; c.said().text != "" && v.Overlaps(c.layout.dialogue) {
		target = float64(c.fit.uiToArt(v.Max.Y - c.layout.dialogue.Min.Y))
	}
	k := 1.0
	if !c.liftAt.IsZero() {
		k = min(1, float64(now.Sub(c.liftAt))/float64(150*time.Millisecond))
	}
	c.lift += (target - c.lift) * k
	c.liftAt = now
	return int(math.Round(c.lift))
}

// drawOverworld renders the map around the player into dst, in artwork pixels, and returns
// the name tags to draw over it. Only what overlaps the view is drawn.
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
	transition, animating := c.view.current()
	if local.Pos.Map != pos.Map || animating && transition.kind == fadeOut && local.Pos != pos {
		local = actor{}
		local.Pos, local.Dir = pos, p.Dir
	}
	x, y = local.point(now)
	camX, camY := camera(s.W, w, 0, x), camera(s.H, h, c.cameraLift(now), y)
	visible := image.Rect(camX, camY, camX+w, camY+h)
	ground := visible.Intersect(s.ground.Bounds())
	if !ground.Empty() {
		draw(dst, s.ground.SubImage(ground).(*ebiten.Image), float64(ground.Min.X-camX), float64(ground.Min.Y-camY), 1, 1)
	}
	wave := int(now.UnixMilli() / 260 % 4)
	for _, sp := range s.Water {
		c.sprite(dst, sp, camX, camY, wave)
	}
	objects := c.objects[:0]
	for _, sp := range s.Objects {
		if visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			objects = append(objects, sp)
		}
	}
	for _, n := range s.npcs {
		sp := n.Sprite
		if visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			sp.Src = sp.Src.Add(image.Pt(standingFrame(now, n.phase)*sp.Src.Dx(), 0))
			objects = append(objects, sp)
		}
	}
	tags := c.tags[:0]
	add := func(id int64, appearance int, name string, a actor) {
		x, y := a.point(now)
		frame := a.frame(now, breathPhase(uint64(id)))
		sp := scenery.PersonFrame(game.RiderLook(id, appearance).Sheet, int(math.Round(x*t)), int(math.Round(y*t)), a.Dir, frame)
		if !visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			return
		}
		objects = append(objects, sp)
		if name != "" {
			tags = append(tags, tag{id, c.fit.artToUI(sp.X - camX + sp.Src.Dx()/2), c.fit.artToUI(sp.Y - camY + 10), name, a.Battling})
		}
	}
	for id, a := range c.actors {
		if a.Pos.Map == pos.Map {
			add(id, a.Appearance, a.Name, a.actor)
		}
	}
	add(p.ID, p.Appearance, "", local)
	slices.SortFunc(tags, func(a, b tag) int {
		if a.y != b.y {
			return a.y - b.y
		}
		return cmp.Compare(a.id, b.id)
	})
	slices.SortStableFunc(objects, func(a, b scenery.Sprite) int { return a.Depth - b.Depth })
	for _, sp := range objects {
		c.sprite(dst, sp, camX, camY, 0)
	}
	if m, ok := c.maps[pos.Map]; ok && collisionOverlay {
		drawCollision(dst, m, camX, camY)
	}
	c.objects, c.tags = objects, tags
	return tags
}
