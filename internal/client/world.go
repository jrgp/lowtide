//go:build js && wasm

package client

import (
	"cmp"
	"image"
	"image/color"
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
	// overhang is computed for the ?collision overlay when it is first drawn.
	overhang []int
}

// npcSprite is a standing NPC and the offset of its breathing.
type npcSprite struct {
	scenery.Sprite
	phase time.Duration
	at    game.Pos
	look  int
	name  string
}

func (c *client) sceneFor(id int) *scene {
	if s, ok := c.scenes[id]; ok {
		return s
	}
	m := game.World[id]
	s := &scene{Scene: scenery.Build(id, m)}
	s.sheets = s.Sheets()
	for i, n := range m.NPCs {
		sp := scenery.Person(n.Look, n.X, n.Y, 0, 0)
		s.npcs = append(s.npcs, npcSprite{sp, breathPhase(uint64(id)<<8 | uint64(i)), game.Pos{Map: id, X: n.X, Y: n.Y}, n.Look, n.Name})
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

// tag is a rider's name above their head: x and y in the view's UI pixels, and artX and
// artY in its artwork pixels, where the nameplate is drawn.
type tag struct {
	id         int64
	x, y       int
	artX, artY int
	name       string
	battling   bool
}

// cameraLift is how many artwork pixels at the bottom of the view the dialogue box covers,
// easing in and out so the camera glides to keep the rider above it.
func (c *client) cameraLift(now time.Time) int {
	target := 0.0
	if v := c.layout.view; c.said().text != "" && v.Overlaps(c.layout.dialogue) {
		target = float64(c.worldFit.uiToArt(v.Max.Y - c.layout.dialogue.Min.Y))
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
	if s.ground == nil {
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
	// A rider walking into a door is drawn stepping into the doorway while the map fades.
	if a, ok := c.fx.walkIn(local.Pos, now); ok {
		local = a
		if fxDebug {
			c.seen.WalkIn++
		}
	}
	if fxDebug {
		c.seen.Frames++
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
	for _, sp := range s.Foam {
		frame := 0
		if scenery.Ripple(sp) {
			if frame = rippleFrame(now, sp.X, sp.Y); frame < 0 {
				continue
			}
			if fxDebug && visible.Overlaps(image.Rect(sp.X, sp.Y, sp.X+t, sp.Y+t)) {
				c.seen.Ripple++
			}
		} else {
			frame = foamFrame(now, sp.X, sp.Y)
			if fxDebug && visible.Overlaps(image.Rect(sp.X, sp.Y, sp.X+t, sp.Y+t)) {
				c.seen.Foam++
			}
		}
		c.sprite(dst, sp, camX, camY, frame)
	}
	frame := func(sp scenery.Sprite, i int) scenery.Sprite {
		sp.Src = sp.Src.Add(image.Pt(i*sp.Src.Dx(), 0))
		return sp
	}
	objects := c.objects[:0]
	for _, sp := range s.Objects {
		if !visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			continue
		}
		switch {
		case scenery.Rustles(sp):
			gx, gy := scenery.GrassTile(sp)
			i := c.fx.grass(gx, gy, now)
			if fxDebug && i != scenery.GrassRest {
				c.seen.Rustle++
			}
			sp = frame(sp, i)
		case scenery.Sways(sp):
			i := swayFrame(now, sp.X, sp.Y)
			if fxDebug && i != 0 {
				c.seen.Sway++
			}
			sp = frame(sp, i)
		}
		objects = append(objects, sp)
	}
	// An NPC someone is talking to turns to face them, and back once they step away.
	// Patrolling trainers walk where the server sends them.
	speaker := c.said().speaker
	beckoners := c.beckoners[:0]
	for i, n := range s.npcs {
		sp, step := n.Sprite, standingFrame(now, n.phase)
		walker, walking := c.walk.actors[i]
		if walking && c.walk.m == pos.Map {
			x, y := walker.point(now)
			n.at, step = walker.Pos, walker.frame(now, n.phase)
			sp = scenery.PersonAt(n.look, int(math.Round(x*t)), int(math.Round(y*t)), walker.Dir, 0)
		}
		if speaker != "" && n.name == speaker {
			if dir := facing(n.at, local.Pos, 0); dir != 0 {
				sp = scenery.Person(n.look, n.at.X, n.at.Y, dir, 0)
				if fxDebug {
					c.seen.Facing[n.name] = dir
				}
			}
		}
		if visible.Overlaps(sp.Src.Sub(sp.Src.Min).Add(image.Pt(sp.X, sp.Y))) {
			objects = append(objects, frame(sp, step))
			// An NPC's emote points at its head, like a rider's, but not while it talks to the rider.
			if _, ok := c.bubbles.emote(npcBubble(i), pos.Map, now); ok && n.name != speaker {
				ax, ay := sp.X-camX+sp.Src.Dx()/2, sp.Y-camY+10
				beckoners = append(beckoners, tag{npcBubble(i), c.worldFit.artToUI(ax), c.worldFit.artToUI(ay), ax, ay, "", false})
			}
		}
	}
	c.beckoners = beckoners
	// Doors swinging open are drawn over their building and under anyone in the doorway.
	for _, d := range s.Doors {
		if i := c.fx.door(d.X, d.Y, now); i != scenery.DoorShut && visible.Overlaps(d.Sprite.Src.Sub(d.Sprite.Src.Min).Add(image.Pt(d.Sprite.X, d.Sprite.Y))) {
			objects = append(objects, frame(d.Sprite, i))
			if fxDebug && i == scenery.DoorAjar {
				c.seen.DoorAjar++
			} else if fxDebug {
				c.seen.DoorOpen++
			}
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
		ax, ay := sp.X-camX+sp.Src.Dx()/2, sp.Y-camY+10
		at := tag{id, c.worldFit.artToUI(ax), c.worldFit.artToUI(ay), ax, ay, name, a.Battling}
		if name != "" {
			tags = append(tags, at)
		} else if id == p.ID {
			c.self = at
		}
	}
	for id, a := range c.actors {
		if a.Pos.Map == pos.Map {
			add(id, a.Appearance, a.Name, a.actor)
		}
	}
	// Riders who left through a door are drawn walking into it; the ghost ends early if they
	// come straight back.
	for _, g := range c.fx.ghosts {
		if _, back := c.actors[g.id]; g.id != 0 && !back && g.rider.Pos.Map == pos.Map {
			add(g.id, g.rider.Appearance, g.rider.Name, g.rider.actor)
			if fxDebug {
				c.seen.Ghost++
			}
		}
	}
	c.self = tag{}
	add(p.ID, p.Appearance, "", local)
	slices.SortFunc(tags, func(a, b tag) int {
		if a.y != b.y {
			return a.y - b.y
		}
		return cmp.Compare(a.id, b.id)
	})
	// Scenery, doors, NPCs and riders are drawn in one pass ordered by the row their base
	// stands on, so canopies and roofs hide whoever walks behind them.
	scenery.SortObjects(objects)
	for _, sp := range objects {
		c.sprite(dst, sp, camX, camY, 0)
	}
	m := game.World[pos.Map]
	if snowy(m) {
		c.fx.snow.update(now, w, h)
		c.drawSnow(dst, m, camX, camY, w, h)
		if fxDebug {
			c.seen.Flakes = max(c.seen.Flakes, c.fx.snow.n)
		}
	}
	if collisionOverlay {
		drawCollision(dst, s, m, pos.Map, camX, camY)
	}
	c.objects, c.tags = objects, tags
	return tags
}

// drawSnow scatters the snowfall's flakes over a w x h view whose corner is camX, camY. Each
// flake has a faint one pixel shadow so it reads against snow and pale stone. Flakes only
// fall on the map, not on the backdrop around a map smaller than the view.
func (c *client) drawSnow(dst *ebiten.Image, m game.Map, camX, camY, w, h int) {
	if c.flake == nil {
		c.flake = ebiten.NewImage(1, 1)
		c.flake.Fill(color.White)
	}
	op := &c.flakeOp
	for i := range c.fx.snow.n {
		x, y := c.fx.snow.at(i, camX, camY, w, h)
		if wx, wy := x+camX, y+camY; wx < 0 || wy < 0 || wx >= m.W*scenery.Tile || wy >= m.H*scenery.Tile {
			continue
		}
		size := float64(c.fx.snow.flakes[i].size)
		for _, shadow := range []bool{true, false} {
			op.GeoM.Reset()
			op.GeoM.Scale(size, size)
			op.GeoM.Translate(float64(x), float64(y))
			op.ColorScale.Reset()
			if shadow {
				op.GeoM.Translate(1, 1)
				op.ColorScale.Scale(.2, .25, .36, 1)
				op.ColorScale.ScaleAlpha(.35)
			} else {
				op.ColorScale.Scale(.965, .98, 1, 1)
				op.ColorScale.ScaleAlpha(float32(.7 + .1*size))
			}
			dst.DrawImage(c.flake, op)
		}
	}
}

// arrived walks the local rider, shown on a new map after coming from map from, out of the
// door they came through, if they did, under the fade in.
func (c *client) arrived(from int, p *game.Player) {
	c.fx.show(p.Pos.Map, game.World[p.Pos.Map])
	if c.move.local.Pos != p.Pos || c.move.n != 0 {
		return
	}
	if a, ok := c.fx.arrive(c.move.local, from, c.now.Add(arriveDelay), c.now); ok {
		c.move.local = a
	}
}
