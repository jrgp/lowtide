package client

import (
	"math"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

// Overworld effects are cosmetic and client-only: doors swinging as riders pass through them,
// tall grass rustling around footsteps and remote riders walking into a doorway after the
// server has already moved them on. They are driven by the movement the client already sees
// (local prediction, remote interpolation steps and the map fade), live in small fixed arrays
// and never send anything to the server.
const (
	doorFrame = 60 * time.Millisecond // each frame of a door swinging open or shut
	// doorLead is how long a door the local rider walks into has been opening before the fade
	// out may begin, so the door is seen to open.
	doorLead = 90 * time.Millisecond
	// entryLife bounds how long a door entry waits for the server to move the rider inside.
	entryLife = 700 * time.Millisecond
	// arriveDelay holds a rider arriving through a door on the door tile under the fade in.
	arriveDelay = 40 * time.Millisecond
	// doorHold keeps a door open after a rider has cleared it.
	doorHold = 40 * time.Millisecond

	maxSwings  = 4
	maxRustles = 12
	maxGhosts  = 4

	rustleIn  = 280 * time.Millisecond // grass around a footstep entering it
	rustleOut = 180 * time.Millisecond // grass shaking behind a footstep leaving it
)

// doorSwing is a door on the shown map opening at open and shutting at shut.
type doorSwing struct {
	x, y       int
	open, shut time.Time
}

// frame is the door's frame at now and whether the swing is still under way.
func (d doorSwing) frame(now time.Time) (int, bool) {
	switch {
	case d.open.IsZero():
		return scenery.DoorShut, false
	case now.Before(d.open):
		return scenery.DoorShut, true
	case now.Before(d.open.Add(doorFrame)):
		return scenery.DoorAjar, true
	case now.Before(d.shut):
		return scenery.DoorOpen, true
	case now.Before(d.shut.Add(doorFrame)):
		return scenery.DoorAjar, true
	}
	return scenery.DoorShut, false
}

// rustle is tall grass at x, y stirred by a footstep at start, entering or leaving it.
type rustle struct {
	x, y  int
	start time.Time
	leave bool
}

// frame is the grass's frame at now; scenery.GrassRest once the rustle is over.
func (r rustle) frame(now time.Time) int {
	d := now.Sub(r.start)
	if r.start.IsZero() || d < 0 {
		return scenery.GrassRest
	}
	if r.leave {
		switch {
		case d < rustleOut/2:
			return scenery.GrassRight
		case d < rustleOut:
			return scenery.GrassLeft
		}
		return scenery.GrassRest
	}
	switch {
	case d < 120*time.Millisecond:
		return scenery.GrassParted
	case d < 200*time.Millisecond:
		return scenery.GrassRight
	case d < rustleIn:
		return scenery.GrassLeft
	}
	return scenery.GrassRest
}

// ghost is a remote rider who left the map through a door, still drawn walking into it
// until until.
type ghost struct {
	id    int64
	rider remoteActor
	until time.Time
}

// entry is the local rider stepping from from into the door at door at at; the rider is drawn
// walking in while the server moves them inside and the map fades.
type entry struct {
	mapID      int
	from, door game.Pos
	dir        int
	at         time.Time
}

type effects struct {
	mapID   int
	world   game.Map
	shown   bool
	swings  [maxSwings]doorSwing
	rustles [maxRustles]rustle
	next    int
	ghosts  [maxGhosts]ghost
	entry   entry
	snow    snowfall
}

// show switches effects to map id, dropping those left on the previous map.
func (f *effects) show(id int, m game.Map) {
	if f.shown && f.mapID == id {
		return
	}
	f.mapID, f.world, f.shown = id, m, true
	f.swings = [maxSwings]doorSwing{}
	f.rustles = [maxRustles]rustle{}
	f.ghosts = [maxGhosts]ghost{}
	f.snow.reset()
	if f.entry.mapID != id {
		f.entry = entry{}
	}
}

// swing opens the door at x, y at open and shuts it at shut, merging with a swing already
// under way there. With every slot busy, the swing that shuts soonest gives way.
func (f *effects) swing(x, y int, open, shut time.Time, now time.Time) {
	free := -1
	for i := range f.swings {
		d := &f.swings[i]
		_, live := d.frame(now)
		if live && d.x == x && d.y == y {
			d.open = minTime(d.open, open)
			d.shut = maxTime(d.shut, shut)
			return
		}
		if !live && free < 0 {
			free = i
		}
	}
	if free < 0 {
		free = 0
		for i := range f.swings {
			if f.swings[i].shut.Before(f.swings[free].shut) {
				free = i
			}
		}
	}
	f.swings[free] = doorSwing{x, y, open, shut}
}

// door is the frame of the door at x, y on the shown map at now.
func (f *effects) door(x, y int, now time.Time) int {
	for _, d := range f.swings {
		if d.x == x && d.y == y {
			if frame, live := d.frame(now); live {
				return frame
			}
		}
	}
	return scenery.DoorShut
}

// stepped stirs tall grass around a footstep from from to to that starts at at: the grass
// parts where it lands and shakes where it left.
func (f *effects) stepped(from, to game.Pos, at time.Time) {
	if !f.shown || from.Map != f.mapID || to.Map != f.mapID || from == to {
		return
	}
	if f.world.Tile(to.X, to.Y) == game.Brush {
		f.rustle(to.X, to.Y, at, false)
	}
	if f.world.Tile(from.X, from.Y) == game.Brush {
		f.rustle(from.X, from.Y, at, true)
	}
}

// rustle records a rustle, replacing the oldest once maxRustles are under way.
func (f *effects) rustle(x, y int, at time.Time, leave bool) {
	f.rustles[f.next] = rustle{x, y, at, leave}
	f.next = (f.next + 1) % maxRustles
}

// grass is the frame of the tall grass at x, y at now: the latest rustle there decides it.
func (f *effects) grass(x, y int, now time.Time) int {
	frame, latest := scenery.GrassRest, time.Time{}
	for _, r := range f.rustles {
		if r.x == x && r.y == y && r.start.After(latest) && !now.Before(r.start) {
			frame, latest = r.frame(now), r.start
		}
	}
	return frame
}

// doorAhead is the door tile a rider at p walks into facing dir on m, if any.
func doorAhead(m game.Map, p game.Pos, dir int) (game.Pos, bool) {
	if dir < 0 || dir >= len(game.DX) {
		return game.Pos{}, false
	}
	x, y := p.X+game.DX[dir], p.Y+game.DY[dir]
	if m.Tile(x, y) != game.Door {
		return game.Pos{}, false
	}
	for _, e := range m.Exits {
		if e.X == x && e.Y == y {
			return game.Pos{Map: p.Map, X: x, Y: y}, true
		}
	}
	return game.Pos{}, false
}

// doorBehind is the door a rider standing at p has just come out of, the door beside p; with
// from >= 0 only a door leading back to map from counts. The direction is the way out.
func doorBehind(m game.Map, p game.Pos, from int) (game.Pos, int, bool) {
	for dir := range game.DX {
		door, ok := doorAhead(m, p, dir)
		if !ok {
			continue
		}
		if from >= 0 {
			to, _ := m.Step(p, dir)
			if to.Map != from {
				continue
			}
		}
		return door, opposite(dir), true
	}
	return game.Pos{}, 0, false
}

// opposite turns a direction around: down and up, left and right.
func opposite(dir int) int { return [4]int{3, 2, 1, 0}[dir] }

// enter opens the door a local rider at from walks into facing dir at now, and draws them
// stepping in until the map fades. It reports whether from leads through a door.
func (f *effects) enter(from game.Pos, dir int, now time.Time) bool {
	if !f.shown || from.Map != f.mapID {
		return false
	}
	door, ok := doorAhead(f.world, from, dir)
	if !ok {
		return false
	}
	f.entry = entry{mapID: from.Map, from: from, door: door, dir: dir, at: now}
	f.swing(door.X, door.Y, now, now.Add(entryLife), now)
	return true
}

// walkIn is the local rider at p stepping into the door they are entering, while the server
// moves them inside.
func (f *effects) walkIn(p game.Pos, now time.Time) (actor, bool) {
	e := f.entry
	if e.at.IsZero() || e.from != p || now.Sub(e.at) >= entryLife {
		return actor{}, false
	}
	a := actor{Avatar: protocol.Avatar{Pos: e.door, Dir: e.dir}, start: e.at, duration: game.StepInterval}
	a.fromX, a.fromY = float64(e.from.X), float64(e.from.Y)
	return a, true
}

// holdFade reports whether the fade out of the local rider's door entry should wait for the
// door to open.
func (f *effects) holdFade(now time.Time) bool {
	e := f.entry
	return !e.at.IsZero() && now.Sub(e.at) < doorLead && now.Sub(e.at) >= 0
}

// arrive walks a rider who has come through a door from map from out of it onto p at at,
// opening the door behind them and shutting it once they are clear. ok is false unless p is
// a door's step that leads back to from.
func (f *effects) arrive(a actor, from int, at, now time.Time) (actor, bool) {
	p := a.Pos
	if !f.shown || p.Map != f.mapID {
		return a, false
	}
	door, _, ok := doorBehind(f.world, p, from)
	if !ok {
		return a, false
	}
	// The rider keeps the facing the server gave them; only their position eases out.
	a.fromX, a.fromY, a.start, a.duration = float64(door.X), float64(door.Y), at, game.StepInterval
	f.swing(door.X, door.Y, at.Add(-2*doorFrame), at.Add(game.StepInterval+doorHold), now)
	return a, true
}

// depart keeps drawing remote rider id, who has left the map from beside a door, finishing
// any queued steps and then walking into the door, which opens for them and shuts behind.
func (f *effects) depart(id int64, r remoteActor, now time.Time) bool {
	if !f.shown || r.target.Map != f.mapID || r.n == len(r.steps) {
		return false
	}
	door, out, ok := doorBehind(f.world, r.target, -1)
	if !ok {
		return false
	}
	at := now
	if r.n > 0 {
		at = r.steps[r.n-1].at.Add(game.StepInterval)
	} else if end := r.start.Add(r.duration); end.After(at) {
		at = end
	}
	r.steps[r.n] = remoteStep{door, opposite(out), at}
	r.n++
	r.target = door
	slot := 0
	for i := range f.ghosts {
		if f.ghosts[i].until.Before(f.ghosts[slot].until) {
			slot = i
		}
	}
	f.ghosts[slot] = ghost{id, r, at.Add(game.StepInterval)}
	f.swing(door.X, door.Y, at.Add(-doorFrame), at.Add(game.StepInterval+doorHold), now)
	return true
}

// advance moves ghosts along and retires those through their door.
func (f *effects) advance(now time.Time) {
	for i := range f.ghosts {
		g := &f.ghosts[i]
		if g.id == 0 {
			continue
		}
		if !now.Before(g.until) {
			*g = ghost{}
			continue
		}
		g.rider.advance(now, f)
	}
}

// facing is the direction an NPC at npc with default facing dir turns while a rider at p
// talks to it: toward the rider when they stand beside it, otherwise dir.
func facing(npc, p game.Pos, dir int) int {
	if npc.Map != p.Map {
		return dir
	}
	for d := range game.DX {
		if npc.X+game.DX[d] == p.X && npc.Y+game.DY[d] == p.Y {
			return d
		}
	}
	return dir
}

// swayFrame is whether a swaying plant at world pixel x, y leans at now: briefly, once every
// swayCycle, each plant on its own phase.
const (
	swayCycle = 3200 * time.Millisecond
	swayLean  = 450 * time.Millisecond
)

func swayFrame(now time.Time, x, y int) int {
	phase := time.Duration(mix(x, y) % uint64(swayCycle))
	if (time.Duration(now.UnixNano())+phase)%swayCycle < swayLean {
		return 1
	}
	return 0
}

// Foam laps in four frames, each piece a little behind its neighbour up the coast; ripples
// widen in four frames and then rest for the remainder of their cycle.
const (
	foamStep    = 420 * time.Millisecond
	rippleStep  = 240 * time.Millisecond
	rippleSlots = 13
)

func foamFrame(now time.Time, x, y int) int {
	return int((now.UnixMilli()/foamStep.Milliseconds() + int64((x+y)/(2*scenery.Tile))) % scenery.ShoreFrames)
}

// rippleFrame is the frame of a ripple at x, y at now, or -1 while it rests.
func rippleFrame(now time.Time, x, y int) int {
	slot := (now.UnixMilli()/rippleStep.Milliseconds() + int64(mix(x, y)%rippleSlots)) % rippleSlots
	if slot < scenery.ShoreFrames {
		return int(slot)
	}
	return -1
}

func mix(x, y int) uint64 {
	return (uint64(uint32(x))*2654435761 ^ uint64(uint32(y))*40503) * 2246822519 >> 7
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// Snow falls outdoors on snowy maps: a bounded set of two and three pixel flakes, anchored to
// the world so they drift past as the camera moves and wrap around the view.
const (
	minFlakes   = 20
	maxFlakes   = 40
	flakeArea   = 12000 // view pixels per flake
	snowMaxStep = 100 * time.Millisecond
)

type flake struct {
	x, y, speed, drift, phase float64
	size                      int
}

type snowfall struct {
	flakes [maxFlakes]flake
	n      int
	last   time.Time
}

func (s *snowfall) reset() { *s = snowfall{} }

// update sizes the snowfall to a w x h view and lets it fall from the last update to now.
func (s *snowfall) update(now time.Time, w, h int) {
	n := min(maxFlakes, max(minFlakes, w*h/flakeArea))
	if s.n != n {
		for i := s.n; i < n; i++ {
			k := uint64(i + 1)
			r := func(salt uint64) float64 { return float64(mix(int(k*7919+salt), int(salt*31+k))%10000) / 10000 }
			s.flakes[i] = flake{x: r(1) * float64(w), y: r(2) * float64(h), speed: 9 + 12*r(3), drift: 2 + 4*r(4),
				phase: r(5) * 2 * math.Pi, size: 2 + int(mix(int(k), 3)%3)/2}
		}
		s.n = n
	}
	dt := 0.0
	if !s.last.IsZero() {
		dt = min(snowMaxStep, max(0, now.Sub(s.last))).Seconds()
	}
	s.last = now
	t := float64(now.UnixMilli()%600000) / 1000
	for i := range s.flakes[:s.n] {
		f := &s.flakes[i]
		f.y += f.speed * dt
		f.x += f.drift * math.Sin(t*0.9+f.phase) * dt
		// Keep the field's coordinates small; placement wraps them into the view anyway.
		f.x, f.y = math.Mod(f.x, 1<<16), math.Mod(f.y, 1<<16)
	}
}

// at places flake i in a w x h view whose top left is world pixel camX, camY.
func (s *snowfall) at(i, camX, camY, w, h int) (int, int) {
	f := s.flakes[i]
	return wrap(int(math.Floor(f.x))-camX, w), wrap(int(math.Floor(f.y))-camY, h)
}

func wrap(v, n int) int {
	if n <= 0 {
		return 0
	}
	v %= n
	if v < 0 {
		v += n
	}
	return v
}

// snowy reports whether map m has falling snow: the alpine outdoors, never indoors.
func snowy(m game.Map) bool { return m.Outdoors() && m.Theme == alpineTheme }

const alpineTheme = 8
