package game

import (
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// route is every tile of patrol p in the order a trainer walks them, starting at home.
func route(t *testing.T, p Patrol) []Pos {
	t.Helper()
	tiles := []Pos{{X: p.Stops[0].X, Y: p.Stops[0].Y}}
	for i := range p.Stops {
		to := p.Stops[(i+1)%len(p.Stops)]
		at := tiles[len(tiles)-1]
		require.True(t, (at.X == to.X) != (at.Y == to.Y), "stop %d to %d is one straight line", i, i+1)
		for at.X != to.X || at.Y != to.Y {
			d := toward(at.X, at.Y, to.X, to.Y)
			at = Pos{X: at.X + DX[d], Y: at.Y + DY[d]}
			tiles = append(tiles, at)
		}
	}
	return tiles[:len(tiles)-1]
}

func TestPatrolsKeepClearOfPaths(t *testing.T) {
	patrolled := 0
	for m, trainers := range Trainers {
		for n := range trainers {
			_, ok := Patrols[m][n]
			assert.Equal(t, World[m].Outdoors(), ok, "%s: exactly the outdoor trainers patrol", World[m].NPCs[n].Name)
		}
	}
	arrivals := map[Pos]bool{}
	for _, m := range World {
		for _, e := range m.Exits {
			arrivals[e.To] = true
		}
	}
	paces, waits := map[time.Duration]bool{}, map[time.Duration]bool{}
	for id, patrols := range Patrols {
		claimed := map[Pos]int{}
		for n, p := range patrols {
			patrolled++
			m := World[id]
			npc := m.NPCs[n]
			require.Equal(t, "trainer", npc.Role)
			require.GreaterOrEqual(t, len(p.Stops), 2, npc.Name)
			assert.Equal(t, [2]int{npc.X, npc.Y}, [2]int{p.Stops[0].X, p.Stops[0].Y}, "%s: the patrol starts at home", npc.Name)
			assert.True(t, p.Pace >= 250*time.Millisecond && p.Pace <= 500*time.Millisecond, "%s walks at a stroll", npc.Name)
			paces[p.Pace] = true
			for _, s := range p.Stops {
				assert.LessOrEqual(t, s.Wait, 6*time.Second, npc.Name)
				waits[s.Wait] = true
			}
			assert.True(t, slices.ContainsFunc(p.Stops, func(s Stop) bool { return s.Wait >= 2*time.Second }), "%s stops to stand around", npc.Name)

			// Where the trainer is gone from home, the map is as if no one stood there.
			empty := m
			empty.NPCs = slices.Delete(slices.Clone(m.NPCs), n, n+1)
			whole := reach(empty, id)
			require.True(t, whole[npc.Y*m.W+npc.X], "%s: home is reachable", npc.Name)
			for _, at := range route(t, p) {
				where := "%s: (%d, %d) "
				if other, ok := claimed[at]; ok {
					assert.Equal(t, n, other, where+"is on one patrol", npc.Name, at.X, at.Y)
				}
				claimed[at] = n
				assert.LessOrEqual(t, max(abs(at.X-npc.X), abs(at.Y-npc.Y)), 4, where+"is near home", npc.Name, at.X, at.Y)
				assert.True(t, empty.Passable(at.X, at.Y), where+"is open ground", npc.Name, at.X, at.Y)
				switch m.Tile(at.X, at.Y) {
				case Road, RoadLower, Path, Walk, Plaza, Deck, Door, Brush:
					t.Errorf(where+"is a path, doorway or tall grass", npc.Name, at.X, at.Y)
				}
				for dx := -1; dx <= 1; dx++ {
					for dy := -1; dy <= 1; dy++ {
						x, y := at.X+dx, at.Y+dy
						assert.False(t, arrivals[Pos{id, x, y}], where+"is beside where riders arrive", npc.Name, at.X, at.Y)
						assert.False(t, x == m.Landing.X && y == m.Landing.Y, where+"is beside the fast travel landing", npc.Name, at.X, at.Y)
						assert.False(t, slices.ContainsFunc(m.Exits, func(e Exit) bool { return e.X == x && e.Y == y }), where+"is beside an exit", npc.Name, at.X, at.Y)
						assert.NotContains(t, []int{Door, SignTile}, m.Tile(x, y), where+"is beside a door or sign", npc.Name, at.X, at.Y)
						assert.False(t, slices.ContainsFunc(empty.NPCs, func(o NPC) bool { return o.X == x && o.Y == y }), where+"is beside someone else", npc.Name, at.X, at.Y)
					}
				}
				// Standing anywhere on the patrol, the trainer never cuts anywhere off.
				there := empty
				there.NPCs = append(slices.Clone(empty.NPCs), NPC{X: at.X, Y: at.Y})
				got := reach(there, id)
				for i, ok := range whole {
					if ok && i != at.Y*m.W+at.X {
						assert.True(t, got[i], where+"cuts off (%d, %d)", npc.Name, at.X, at.Y, i%m.W, i/m.W)
					}
				}
			}
		}
	}
	assert.Equal(t, 7, patrolled)
	assert.GreaterOrEqual(t, len(paces), 5, "trainers walk at different speeds")
	assert.GreaterOrEqual(t, len(waits), 5, "and stand around for different times")
}

func TestCrowdWalksPatrolsInTurn(t *testing.T) {
	start := time.Unix(1_000, 0)
	c := NewCrowd(start)
	p := Patrols[1][0]
	tiles := route(t, p)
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
