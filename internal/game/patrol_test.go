package game

import (
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// patrolProblems is what's wrong with patrol p of NPC n on map id: anything that would put
// the walker on a path, near where riders arrive, beside someone else or another patrol, or
// let it cut the map in two. claimed holds the tiles of the map's other patrols.
func patrolProblems(id, n int, p Patrol, claimed map[Pos]int) []string {
	var out []string
	m := World[id]
	npc := m.NPCs[n]
	bad := func(format string, args ...any) { out = append(out, fmt.Sprintf(npc.Name+": "+format, args...)) }
	if len(p.Stops) < 2 {
		return []string{npc.Name + ": fewer than two stops"}
	}
	if npc.X != p.Stops[0].X || npc.Y != p.Stops[0].Y {
		bad("the patrol doesn't start at home")
	}
	if p.Pace < 250*time.Millisecond || p.Pace > 700*time.Millisecond {
		bad("pace %v isn't a stroll", p.Pace)
	}
	if !slices.ContainsFunc(p.Stops, func(s Stop) bool { return s.Wait >= 2*time.Second }) {
		bad("never stops to stand around")
	}
	for _, s := range p.Stops {
		if s.Wait > 6*time.Second {
			bad("waits %v", s.Wait)
		}
	}
	tiles, ok := routeTiles(p)
	if !ok {
		return append(out, npc.Name+": a leg isn't one straight line")
	}
	arrivals := map[Pos]bool{}
	for _, w := range World {
		for _, e := range w.Exits {
			arrivals[e.To] = true
		}
	}
	// Where the NPC is gone from home, the map is as if no one stood there.
	empty := m
	empty.NPCs = slices.Delete(slices.Clone(m.NPCs), n, n+1)
	whole := reach(empty, id)
	if !whole[npc.Y*m.W+npc.X] {
		bad("home isn't reachable")
	}
	for _, at := range tiles {
		where := fmt.Sprintf("(%d, %d) ", at.X, at.Y)
		if max(abs(at.X-npc.X), abs(at.Y-npc.Y)) > 4 {
			bad(where + "is far from home")
		}
		if !empty.Passable(at.X, at.Y) {
			bad(where + "isn't open ground")
		}
		switch m.Tile(at.X, at.Y) {
		case Road, RoadLower, Path, Walk, Door, Brush:
			bad(where + "is a path, doorway or tall grass")
		case Plaza, Deck:
			// Townsfolk who live on a plaza or dock may stroll there, where riders can
			// step around them.
			if home := m.Tile(npc.X, npc.Y); home != Plaza && home != Deck {
				bad(where + "is a plaza or dock")
			} else if !sidestep(empty, at) {
				bad(where + "blocks a walkway")
			}
		}
		for dx := -1; dx <= 1; dx++ {
			for dy := -1; dy <= 1; dy++ {
				x, y := at.X+dx, at.Y+dy
				if other, ok := claimed[Pos{X: x, Y: y}]; ok && other != n {
					bad(where+"is on or beside %s's patrol", m.NPCs[other].Name)
				}
				if arrivals[Pos{id, x, y}] {
					bad(where + "is beside where riders arrive")
				}
				if x == m.Landing.X && y == m.Landing.Y {
					bad(where + "is beside the fast travel landing")
				}
				if slices.ContainsFunc(m.Exits, func(e Exit) bool { return e.X == x && e.Y == y }) {
					bad(where + "is beside an exit")
				}
				if t := m.Tile(x, y); t == Door || t == SignTile {
					bad(where + "is beside a door or sign")
				}
				if slices.ContainsFunc(empty.NPCs, func(o NPC) bool { return o.X == x && o.Y == y }) {
					bad(where + "is beside someone else")
				}
			}
		}
		// Standing anywhere on the patrol, the NPC never cuts anywhere off.
		there := empty
		there.NPCs = append(slices.Clone(empty.NPCs), NPC{X: at.X, Y: at.Y})
		got := reach(there, id)
		for i, ok := range whole {
			if ok && !got[i] && i != at.Y*m.W+at.X {
				bad(where+"cuts off (%d, %d)", i%m.W, i/m.W)
				break
			}
		}
	}
	return out
}

// sidestep reports whether a rider can get between any two open tiles beside at without
// crossing it, by way of the eight tiles around it.
func sidestep(m Map, at Pos) bool {
	ring := [8][2]int{{-1, -1}, {0, -1}, {1, -1}, {1, 0}, {1, 1}, {0, 1}, {-1, 1}, {-1, 0}}
	open := func(i int) bool { return m.Passable(at.X+ring[i%8][0], at.Y+ring[i%8][1]) }
	// Walking round the ring, open sides joined by open tiles form runs; one run means the
	// sides all connect. Corners only join the sides beside them.
	runs, start := 0, -1
	for i := range 8 {
		if !open(i) {
			start = i
		}
	}
	if start < 0 {
		return true
	}
	in, sides := false, false
	for k := 1; k <= 8; k++ {
		i := (start + k) % 8
		if open(i) {
			if !in {
				in, sides = true, false
			}
			sides = sides || i%2 == 1
			continue
		}
		if in && sides {
			runs++
		}
		in = false
	}
	return runs <= 1
}

// routeTiles is every tile of patrol p in walking order from home, or false if a leg bends.
func routeTiles(p Patrol) ([]Pos, bool) {
	tiles := []Pos{{X: p.Stops[0].X, Y: p.Stops[0].Y}}
	for i := range p.Stops {
		to := p.Stops[(i+1)%len(p.Stops)]
		at := tiles[len(tiles)-1]
		if (at.X == to.X) == (at.Y == to.Y) {
			return nil, false
		}
		for at.X != to.X || at.Y != to.Y {
			d := toward(at.X, at.Y, to.X, to.Y)
			at = Pos{X: at.X + DX[d], Y: at.Y + DY[d]}
			tiles = append(tiles, at)
		}
	}
	return tiles[:len(tiles)-1], true
}

func TestPatrolsKeepClearOfPaths(t *testing.T) {
	for id, m := range World {
		for n, npc := range m.NPCs {
			_, ok := Patrols[id][n]
			assert.Equal(t, m.Outdoors(), ok, "%s: exactly the outdoor NPCs patrol", npc.Name)
		}
	}
	paces, waits := map[time.Duration]bool{}, map[time.Duration]bool{}
	for id, patrols := range Patrols {
		claimed := map[Pos]int{}
		for n, p := range patrols {
			tiles, ok := routeTiles(p)
			require.True(t, ok, World[id].NPCs[n].Name)
			for _, at := range tiles {
				claimed[at] = n
			}
		}
		for n, p := range patrols {
			assert.Empty(t, patrolProblems(id, n, p, claimed))
			paces[p.Pace] = true
			for _, s := range p.Stops {
				waits[s.Wait] = true
			}
		}
	}
	assert.GreaterOrEqual(t, len(paces), 10, "NPCs walk at different speeds")
	assert.GreaterOrEqual(t, len(waits), 10, "and stand around for different times")
}

func TestCrowdWalksPatrolsInTurn(t *testing.T) {
	start := time.Unix(1_000, 0)
	c := NewCrowd(start)
	p := Patrols[1][0]
	tiles, ok := routeTiles(p)
	require.True(t, ok)
	never := func(int, int, Pos, Pos) bool { return false }
	var at []Pos
	var times []time.Time
	for now := start; now.Before(start.Add(time.Minute)); now = now.Add(50 * time.Millisecond) {
		for _, s := range c.Advance(now, never) {
			if s.Map == 1 && s.NPC == 0 {
				at, times = append(at, Pos{X: s.X, Y: s.Y}), append(times, now)
				assert.Equal(t, [2]int{s.X, s.Y}, [2]int{c.Map(1).NPCs[0].X, c.Map(1).NPCs[0].Y})
			}
		}
	}
	require.Greater(t, len(at), 2*len(tiles), "Dale walks his loop more than twice a minute")
	for i, pos := range at {
		assert.Equal(t, tiles[(i+1)%len(tiles)], pos, "step %d", i)
	}
	assert.Equal(t, start.Add(p.Stops[0].Wait), times[0], "Dale waits at home first")
	assert.Equal(t, times[0].Add(p.Pace), times[1], "then steps at his pace")
	assert.Equal(t, times[1].Add(p.Pace+p.Stops[1].Wait), times[2], "and stands at the next stop")
	assert.Equal(t, 17, World[1].NPCs[0].X, "the authored world never moves")

	// Everyone sees the same walk: a second crowd over the same ticks takes the same steps.
	a, b := NewCrowd(start), NewCrowd(start)
	for now := start; now.Before(start.Add(20 * time.Second)); now = now.Add(50 * time.Millisecond) {
		require.Equal(t, a.Advance(now, never), b.Advance(now, never))
	}
}

func TestCrowdWaitsForRidersAndTalk(t *testing.T) {
	start := time.Unix(1_000, 0)
	c := NewCrowd(start)
	dale := World[1].NPCs[0]
	first := Pos{1, dale.X, dale.Y - 1}
	blocked := true
	wait := func(m, n int, from, to Pos) bool { return blocked && to == first }
	advance := func(now time.Time) []NPCStep {
		return slices.DeleteFunc(slices.Clone(c.Advance(now, wait)), func(s NPCStep) bool { return s.Map != 1 })
	}
	now := start.Add(Patrols[1][0].Stops[0].Wait)
	assert.Empty(t, advance(now), "a rider in the way holds Dale")
	assert.Empty(t, advance(now.Add(500*time.Millisecond)))
	blocked = false
	steps := advance(now.Add(time.Second))
	assert.Equal(t, []NPCStep{{1, 0, first.X, first.Y, North}}, steps, "he walks on once the way is clear")

	// A rider who talks to him stops him and turns him around until the hold ends.
	now = now.Add(time.Second)
	c.Hold(1, 0, now.Add(5*time.Second), South)
	assert.Equal(t, []NPCStep{{1, 0, first.X, first.Y, South}}, advance(now.Add(time.Second)))
	assert.Empty(t, advance(now.Add(4*time.Second)))
	assert.Len(t, advance(now.Add(5*time.Second)), 1)

	// Riders can't walk into him where he stands, and talk to him there, not at home.
	c = NewCrowd(start)
	c.npcs[1][0].X, c.npcs[1][0].Y = 14, 7
	p := Player{Pos: Pos{1, 14, 8}, Dir: North, Party: []Monster{createMonster(1, 0, 30)}, NextID: 2}
	r, err := p.ActWithXP(ActTalk, 0, 0, start, 1, c)
	require.NoError(t, err)
	require.NotNil(t, r.Offer)
	_, err = p.ActWithXP(ActMove, North, 0, start, 1, c)
	require.NoError(t, err)
	assert.Equal(t, Pos{1, 14, 8}, p.Pos, "Dale blocks the way")
	home := Player{Pos: Pos{1, dale.X, dale.Y + 1}, Dir: North, Party: p.Party, NextID: 2}
	_, err = home.ActWithXP(ActBattle, r.Offer.Arg(), home.Turn, start, 1, c)
	assert.EqualError(t, err, "Move next to that trainer to battle.", "his old spot is empty")
	_, err = home.ActWithXP(ActMove, North, 0, start, 1, c)
	require.NoError(t, err)
	assert.Equal(t, Pos{1, dale.X, dale.Y}, home.Pos)
	_, err = p.ActWithXP(ActBattle, r.Offer.Arg(), p.Turn, start, 1, c)
	require.NoError(t, err)
	assert.NotNil(t, p.Battle)
}

func BenchmarkCrowdAdvance(b *testing.B) {
	now := time.Unix(0, 0)
	c := NewCrowd(now)
	b.ReportAllocs()
	for b.Loop() {
		now = now.Add(50 * time.Millisecond)
		c.Advance(now, func(int, int, Pos, Pos) bool { return false })
	}
}
