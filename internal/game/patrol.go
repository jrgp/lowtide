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

// Patrol is an outdoor NPC's loop. The first stop is where the NPC stands in World; the
// NPC walks in a straight line to each stop in turn, then back to the first. Pace is the
// time each step takes.
type Patrol struct {
	Stops []Stop
	Pace  time.Duration
}

// Patrols are keyed by map and NPC index; every outdoor trainer, guide and townsperson has
// one, while clinic and shop staff stay behind their counters. TestPatrolsKeepClearOfPaths
// checks that every route stays near home, off paths, doorways, exits and landings and
// clear of other patrols, never blocks a walkway and never cuts a map in two.
var Patrols = map[int]map[int]Patrol{
	0: {
		0: {[]Stop{{19, 10, 4500 * time.Millisecond}, {16, 10, 1 * time.Second}, {16, 7, 3 * time.Second}, {19, 7, 1500 * time.Millisecond}}, 520 * time.Millisecond},
		1: {[]Stop{{23, 20, 6 * time.Second}, {22, 20, 2500 * time.Millisecond}, {22, 16, 3500 * time.Millisecond}, {23, 16, 500 * time.Millisecond}}, 600 * time.Millisecond},
		2: {[]Stop{{12, 3, 3 * time.Second}, {8, 3, 0}, {8, 5, 2500 * time.Millisecond}, {12, 5, 1 * time.Second}}, 480 * time.Millisecond},
		3: {[]Stop{{16, 19, 2 * time.Second}, {12, 19, 1500 * time.Millisecond}, {12, 17, 5 * time.Second}, {16, 17, 0}}, 640 * time.Millisecond},
		4: {[]Stop{{7, 15, 4 * time.Second}, {4, 15, 2500 * time.Millisecond}}, 560 * time.Millisecond},
	},
	1: {
		0: {[]Stop{{17, 9, 4 * time.Second}, {17, 7, 2 * time.Second}, {14, 7, 3500 * time.Millisecond}, {14, 9, 2 * time.Second}}, 400 * time.Millisecond},
	},
	2: {
		0: {[]Stop{{22, 10, 5 * time.Second}, {18, 10, 2 * time.Second}, {18, 11, 1 * time.Second}, {22, 11, 2500 * time.Millisecond}}, 550 * time.Millisecond},
		1: {[]Stop{{28, 10, 3500 * time.Millisecond}, {30, 10, 500 * time.Millisecond}, {30, 9, 4 * time.Second}, {28, 9, 1500 * time.Millisecond}}, 460 * time.Millisecond},
		2: {[]Stop{{8, 16, 2500 * time.Millisecond}, {6, 16, 3 * time.Second}, {6, 13, 2 * time.Second}, {8, 13, 2 * time.Second}}, 580 * time.Millisecond},
	},
	3: {
		0: {[]Stop{{17, 9, 3 * time.Second}, {19, 9, 1500 * time.Millisecond}, {19, 6, 4 * time.Second}, {15, 6, 2500 * time.Millisecond}, {15, 8, 2 * time.Second}, {17, 8, 0}}, 450 * time.Millisecond},
	},
	4: {
		0: {[]Stop{{28, 10, 5500 * time.Millisecond}, {24, 10, 2 * time.Second}}, 500 * time.Millisecond},
		1: {[]Stop{{11, 14, 4 * time.Second}, {8, 14, 1 * time.Second}, {8, 17, 0}, {11, 17, 2 * time.Second}}, 620 * time.Millisecond},
		2: {[]Stop{{21, 15, 3 * time.Second}, {17, 15, 5 * time.Second}, {17, 17, 2 * time.Second}, {21, 17, 2 * time.Second}}, 540 * time.Millisecond},
	},
	5: {
		0: {[]Stop{{12, 10, 5 * time.Second}, {12, 7, 2 * time.Second}, {8, 7, 3 * time.Second}, {12, 7, 0}}, 350 * time.Millisecond},
	},
	6: {
		0: {[]Stop{{26, 13, 6 * time.Second}, {22, 13, 2 * time.Second}}, 660 * time.Millisecond},
		1: {[]Stop{{18, 6, 4500 * time.Millisecond}, {21, 6, 0}, {21, 7, 3500 * time.Millisecond}, {18, 7, 1 * time.Second}}, 490 * time.Millisecond},
		2: {[]Stop{{25, 16, 2500 * time.Millisecond}, {27, 16, 1500 * time.Millisecond}, {27, 15, 1 * time.Second}, {25, 15, 4 * time.Second}}, 570 * time.Millisecond},
	},
	10: {
		0: {[]Stop{{7, 6, 5 * time.Second}, {5, 6, 3 * time.Second}, {5, 2, 2 * time.Second}, {7, 2, 2 * time.Second}}, 610 * time.Millisecond},
		1: {[]Stop{{11, 16, 3500 * time.Millisecond}, {13, 16, 2 * time.Second}, {13, 13, 3 * time.Second}, {11, 13, 2500 * time.Millisecond}}, 300 * time.Millisecond},
		2: {[]Stop{{4, 21, 2 * time.Second}, {8, 21, 3500 * time.Millisecond}}, 530 * time.Millisecond},
		3: {[]Stop{{23, 17, 4500 * time.Millisecond}, {25, 17, 1 * time.Second}, {25, 13, 3 * time.Second}, {23, 13, 1500 * time.Millisecond}}, 680 * time.Millisecond},
	},
	11: {
		0: {[]Stop{{19, 8, 6 * time.Second}, {15, 8, 2500 * time.Millisecond}, {15, 6, 3500 * time.Millisecond}, {19, 6, 500 * time.Millisecond}}, 470 * time.Millisecond},
		1: {[]Stop{{8, 15, 4500 * time.Millisecond}, {11, 15, 3 * time.Second}, {11, 17, 2 * time.Second}, {6, 17, 2500 * time.Millisecond}, {6, 15, 1500 * time.Millisecond}}, 420 * time.Millisecond},
		2: {[]Stop{{26, 18, 3 * time.Second}, {22, 18, 2500 * time.Millisecond}}, 590 * time.Millisecond},
		3: {[]Stop{{17, 10, 2 * time.Second}, {13, 10, 5 * time.Second}}, 510 * time.Millisecond},
	},
	12: {
		0: {[]Stop{{17, 9, 5 * time.Second}, {17, 8, 1 * time.Second}}, 650 * time.Millisecond},
		1: {[]Stop{{20, 17, 3 * time.Second}, {24, 17, 4 * time.Second}, {24, 14, 2 * time.Second}, {20, 14, 3 * time.Second}}, 380 * time.Millisecond},
		2: {[]Stop{{14, 8, 3500 * time.Millisecond}, {15, 8, 500 * time.Millisecond}, {15, 10, 4 * time.Second}, {14, 10, 1500 * time.Millisecond}}, 560 * time.Millisecond},
		3: {[]Stop{{27, 15, 2500 * time.Millisecond}, {26, 15, 3 * time.Second}, {26, 18, 2 * time.Second}, {27, 18, 2 * time.Second}}, 440 * time.Millisecond},
	},
	13: {
		0: {[]Stop{{28, 12, 5500 * time.Millisecond}, {24, 12, 1500 * time.Millisecond}, {24, 13, 2 * time.Second}, {28, 13, 3 * time.Second}}, 630 * time.Millisecond},
		1: {[]Stop{{28, 9, 4 * time.Second}, {28, 6, 2500 * time.Millisecond}, {30, 6, 2 * time.Second}, {30, 8, 3 * time.Second}, {28, 8, 1500 * time.Millisecond}}, 330 * time.Millisecond},
		2: {[]Stop{{13, 4, 4 * time.Second}, {14, 4, 1 * time.Second}, {14, 8, 0}, {13, 8, 2 * time.Second}}, 505 * time.Millisecond},
		3: {[]Stop{{25, 15, 3 * time.Second}, {28, 15, 5 * time.Second}}, 575 * time.Millisecond},
	},
	21: {
		0: {[]Stop{{16, 10, 6 * time.Second}, {12, 10, 2 * time.Second}, {12, 12, 2 * time.Second}, {16, 12, 2 * time.Second}}, 615 * time.Millisecond},
	},
}

// Beckons are NPCs who keep showing one of Emotes to the riders on their map, by map and
// NPC index: the value is the emote's index. Each shows it every BeckonEvery of server
// time (Crowd.Beckoning); the server leaves out riders who can't be beckoned just then.
var Beckons = map[int]map[int]int{0: {4: 2}} // Coach Remy: "Let’s duel!"

// BeckonEvery is how often a beckoning NPC shows its emote.
const BeckonEvery = 4 * time.Second

// Beckon is NPC NPC of map Map showing Emotes[Emote].
type Beckon struct{ Map, NPC, Emote int }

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
	beckons []Beckon
	next    []time.Time // When each of beckons is next due.
	due     []Beckon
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
	for _, m := range slices.Sorted(maps.Keys(Beckons)) {
		for _, n := range slices.Sorted(maps.Keys(Beckons[m])) {
			c.beckons, c.next = append(c.beckons, Beckon{m, n, Beckons[m][n]}), append(c.next, now)
		}
	}
	return c
}

// Beckoning returns the beckons due at now, the first at the time the Crowd was made, and
// schedules each one's next BeckonEvery after now, so a late call never sends two at once.
// The slice is reused.
func (c *Crowd) Beckoning(now time.Time) []Beckon {
	c.due = c.due[:0]
	for i, b := range c.beckons {
		if !now.Before(c.next[i]) {
			c.due, c.next[i] = append(c.due, b), now.Add(BeckonEvery)
		}
	}
	return c.due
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
