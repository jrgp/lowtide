package game

import (
	"maps"
	"slices"
	"time"
)

// Stop is a point on a patrol, where the trainer stands for Wait before walking on.
type Stop struct {
	X, Y int
	Wait time.Duration
}

// Patrol is an outdoor trainer's loop. The first stop is where the NPC stands in World; the
// trainer walks in a straight line to each stop in turn, then back to the first. Pace is the
// time each step takes.
type Patrol struct {
	Stops []Stop
	Pace  time.Duration
}

// Patrols are keyed by map and NPC index. TestPatrolsKeepClearOfPaths checks that every
// route stays near home and off paths, doorways, exits and landings, and never cuts a map
// in two.
var Patrols = map[int]map[int]Patrol{
	1:  {0: {[]Stop{{17, 9, 4 * time.Second}, {17, 7, 2 * time.Second}, {14, 7, 3500 * time.Millisecond}, {14, 9, 2 * time.Second}}, 400 * time.Millisecond}},
	3:  {0: {[]Stop{{17, 9, 3 * time.Second}, {19, 9, 1500 * time.Millisecond}, {19, 6, 4 * time.Second}, {15, 6, 2500 * time.Millisecond}, {15, 8, 2 * time.Second}, {17, 8, 0}}, 450 * time.Millisecond}},
	5:  {0: {[]Stop{{12, 10, 5 * time.Second}, {12, 7, 2 * time.Second}, {8, 7, 3 * time.Second}, {12, 7, 0}}, 350 * time.Millisecond}},
	10: {1: {[]Stop{{11, 16, 3500 * time.Millisecond}, {13, 16, 2 * time.Second}, {13, 13, 3 * time.Second}, {11, 13, 2500 * time.Millisecond}}, 300 * time.Millisecond}},
	11: {1: {[]Stop{{8, 15, 4500 * time.Millisecond}, {11, 15, 3 * time.Second}, {11, 17, 2 * time.Second}, {6, 17, 2500 * time.Millisecond}, {6, 15, 1500 * time.Millisecond}}, 420 * time.Millisecond}},
	12: {1: {[]Stop{{20, 17, 3 * time.Second}, {24, 17, 4 * time.Second}, {24, 14, 2 * time.Second}, {20, 14, 3 * time.Second}}, 380 * time.Millisecond}},
	13: {1: {[]Stop{{28, 9, 4 * time.Second}, {28, 6, 2500 * time.Millisecond}, {30, 6, 2 * time.Second}, {30, 8, 3 * time.Second}, {28, 8, 1500 * time.Millisecond}}, 330 * time.Millisecond}},
}

// NPCStep is where a walking NPC now stands and faces.
type NPCStep struct{ Map, NPC, X, Y, Dir int }

type walker struct {
	m, n   int
	patrol Patrol
	stop   int       // The stop being walked to or waited at.
	next   time.Time // When the walker may next step.
	dir    int
	turned bool // Hold turned the walker since the last Advance.
}

// Crowd is where the patrolling trainers are. The server owns one and is its only user;
// a nil Crowd is the World as authored, with every NPC at home.
type Crowd struct {
	npcs    map[int][]NPC
	walkers []walker
	steps   []NPCStep
}

// NewCrowd puts every patrolling trainer at home, waiting out its first stop from now.
func NewCrowd(now time.Time) *Crowd {
	c := &Crowd{npcs: make(map[int][]NPC)}
	for _, m := range slices.Sorted(maps.Keys(Patrols)) {
		c.npcs[m] = slices.Clone(World[m].NPCs)
		for _, n := range slices.Sorted(maps.Keys(Patrols[m])) {
			p := Patrols[m][n]
			c.walkers = append(c.walkers, walker{m: m, n: n, patrol: p, next: now.Add(p.Stops[0].Wait)})
		}
	}
	return c
}

// Map is map id with its NPCs where they stand now.
func (c *Crowd) Map(id int) Map {
	m := World[id]
	if c != nil {
		if npcs, ok := c.npcs[id]; ok {
			m.NPCs = npcs
		}
	}
	return m
}

// Advance moves each walker whose step is due one tile along its patrol and returns the
// steps taken or turns made since the last call; the slice is reused. A walker stays put
// while wait reports that something it can't see in the map, such as a rider, is in the way
// or engaging it, and tries again a second later.
func (c *Crowd) Advance(now time.Time, wait func(m, n int, from, to Pos) bool) []NPCStep {
	c.steps = c.steps[:0]
	for i := range c.walkers {
		w := &c.walkers[i]
		npc := &c.npcs[w.m][w.n]
		if now.Before(w.next) {
			if w.turned {
				w.turned = false
				c.steps = append(c.steps, NPCStep{w.m, w.n, npc.X, npc.Y, w.dir})
			}
			continue
		}
		w.turned = false
		stop := w.patrol.Stops[w.stop]
		if npc.X == stop.X && npc.Y == stop.Y {
			w.stop = (w.stop + 1) % len(w.patrol.Stops)
			stop = w.patrol.Stops[w.stop]
		}
		dir := toward(npc.X, npc.Y, stop.X, stop.Y)
		from, to := Pos{w.m, npc.X, npc.Y}, Pos{w.m, npc.X + DX[dir], npc.Y + DY[dir]}
		if !c.Map(w.m).Passable(to.X, to.Y) || wait(w.m, w.n, from, to) {
			w.next = now.Add(time.Second)
			continue
		}
		npc.X, npc.Y, w.dir, w.next = to.X, to.Y, dir, now.Add(w.patrol.Pace)
		if to.X == stop.X && to.Y == stop.Y {
			w.next = w.next.Add(stop.Wait)
		}
		c.steps = append(c.steps, NPCStep{w.m, w.n, to.X, to.Y, dir})
	}
	return c.steps
}

// toward is the direction of one step from x, y toward tx, ty, which share a row or column.
func toward(x, y, tx, ty int) int {
	switch {
	case ty > y:
		return South
	case tx < x:
		return West
	case tx > x:
		return East
	}
	return North
}

// Hold stops NPC n of map m, if it patrols, until at least until, turned to face dir.
func (c *Crowd) Hold(m, n int, until time.Time, dir int) {
	if c == nil {
		return
	}
	for i := range c.walkers {
		if w := &c.walkers[i]; w.m == m && w.n == n {
			if w.next.Before(until) {
				w.next = until
			}
			if w.dir != dir {
				w.dir, w.turned = dir, true
			}
		}
	}
}

// Walkers appends where every walker on map m stands and faces to buf.
func (c *Crowd) Walkers(m int, buf []NPCStep) []NPCStep {
	if c == nil {
		return buf
	}
	for _, w := range c.walkers {
		if w.m == m {
			npc := c.npcs[m][w.n]
			buf = append(buf, NPCStep{m, w.n, npc.X, npc.Y, w.dir})
		}
	}
	return buf
}
