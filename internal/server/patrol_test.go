package server

import (
	"slices"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// daleSteps reads c's world updates until n of them move or turn Dale, map 1's NPC 0.
func daleSteps(t *testing.T, c *websocket.Conn, n int) []protocol.AvatarStep {
	t.Helper()
	var steps []protocol.AvatarStep
	for len(steps) < n {
		for _, s := range next(t, c, protocol.World).NPCs {
			if s.ID == 0 {
				steps = append(steps, s)
			}
		}
	}
	return steps
}

// stays reports whether Dale is still at x, y after d, long enough for a few of his steps.
func stays(w *world, d time.Duration, x, y int) bool {
	time.Sleep(d)
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	dale := w.s.crowd.Map(1).NPCs[0]
	return dale.X == x && dale.Y == y
}

func TestPatrollingTrainersAreSharedAndYieldToRiders(t *testing.T) {
	w := newWorld(t)
	a, b := newChallenger(t, w, ana), newChallenger(t, w, ben)
	landing, ok := game.MapLanding(1)
	require.True(t, ok)
	a.place(landing, [7]bool{})
	b.place(landing, [7]bool{})
	for _, r := range []*challenger{a, b} {
		m := next(t, r.c, protocol.World)
		for !m.Reset || m.Pos.Map != 1 {
			m = next(t, r.c, protocol.World)
		}
		assert.Equal(t, []protocol.AvatarStep{{ID: 0, X: 17, Y: 9}}, m.NPCs, "arriving riders learn where Dale stands")
	}

	// Set Dale walking now: both riders see the same steps along his patrol.
	w.s.mu.Lock()
	w.s.crowd = game.NewCrowd(time.Now().Add(-time.Hour))
	w.s.mu.Unlock()
	want := []protocol.AvatarStep{{ID: 0, X: 17, Y: 8, Dir: game.North}, {ID: 0, X: 17, Y: 7, Dir: game.North}, {ID: 0, X: 16, Y: 7, Dir: game.West}}
	assert.Equal(t, want, daleSteps(t, a.c, 3))
	assert.Equal(t, want, daleSteps(t, b.c, 3))

	// A rider in his way stops him until they move on.
	b.place(game.Pos{Map: 1, X: 15, Y: 7}, [7]bool{})
	assert.True(t, stays(w, 1500*time.Millisecond, 16, 7), "Dale waits for the rider in his way")
	b.place(landing, [7]bool{})
	resumed := []protocol.AvatarStep{{ID: 0, X: 15, Y: 7, Dir: game.West}}
	assert.Equal(t, resumed, daleSteps(t, a.c, 1))
	assert.Equal(t, resumed, daleSteps(t, b.c, 1))

	// Riders walk onto his empty home but never through him.
	w.s.mu.Lock()
	w.s.crowd.Hold(1, 0, time.Now().Add(time.Hour), game.West)
	w.s.mu.Unlock()
	a.place(game.Pos{Map: 1, X: 17, Y: 10}, [7]bool{})
	send(t, a.c, game.ActMove, game.North, 0)
	for m := next(t, a.c, protocol.World); *m.Pos != (game.Pos{Map: 1, X: 17, Y: 9}); m = next(t, a.c, protocol.World) {
	}
	a.place(game.Pos{Map: 1, X: 15, Y: 8}, [7]bool{})
	w.s.mu.Lock()
	rejected := w.s.peers[a.id].move.Rejected
	w.s.mu.Unlock()
	send(t, a.c, game.ActMove, game.North, 0)
	m := next(t, a.c, protocol.World)
	for m.Move == nil {
		m = next(t, a.c, protocol.World)
	}
	assert.Equal(t, rejected+1, m.Move.Rejected, "Dale blocks the way")
	assert.Equal(t, game.Pos{Map: 1, X: 15, Y: 8}, *m.Pos)

	// Talking to him where he stands stops him (game.Crowd.Hold) and turns him to the rider,
	// for both riders.
	talk := a.talk()
	require.NotNil(t, talk.Offer)
	assert.Equal(t, "Dale", talk.Speaker)
	turned := []protocol.AvatarStep{{ID: 0, X: 15, Y: 7, Dir: game.South}}
	assert.Equal(t, turned, daleSteps(t, a.c, 1))
	assert.Equal(t, turned, daleSteps(t, b.c, 1))

	// A battle with him holds him for as long as it lasts.
	w.s.mu.Lock()
	turn := w.s.peers[a.id].p.Turn
	w.s.mu.Unlock()
	send(t, a.c, game.ActBattle, talk.Offer.Arg(), turn)
	require.NotNil(t, next(t, a.c, protocol.State).Player.Battle)
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.peers[a.id].p.Dir = game.South
	from, to := game.Pos{Map: 1, X: 15, Y: 7}, game.Pos{Map: 1, X: 14, Y: 7}
	assert.True(t, w.s.npcWait(1, 0, from, to), "Dale waits while battling")
	w.s.peers[a.id].p.Battle = nil
	assert.False(t, w.s.npcWait(1, 0, from, to))
}

func TestTalkingStopsWanderingTownsfolk(t *testing.T) {
	w := newWorld(t)
	a, b := newChallenger(t, w, ana), newChallenger(t, w, ben)
	gus := game.World[0].NPCs[0]
	require.Equal(t, "guide", gus.Role)
	a.place(game.Pos{Map: 0, X: gus.X + 1, Y: gus.Y}, [7]bool{})
	b.place(below(0, gus), [7]bool{})
	w.s.mu.Lock()
	w.s.peers[a.id].p.Dir = game.West
	start := time.Now()
	w.s.crowd = game.NewCrowd(start)
	w.s.mu.Unlock()

	// Old Gus answers where he stands and turns to the rider, for everyone on the map.
	talk := a.talk()
	assert.Equal(t, "Old Gus", talk.Speaker)
	turned := protocol.AvatarStep{ID: 0, X: gus.X, Y: gus.Y, Dir: game.East}
	for _, r := range []*challenger{a, b} {
		for m := next(t, r.c, protocol.World); !slices.Contains(m.NPCs, turned); m = next(t, r.c, protocol.World) {
		}
	}

	// He'd have set off after his first wait, but stays to chat until the talk hold ends.
	never := func(int, int, game.Pos, game.Pos) bool { return false }
	gusSteps := func(at time.Time) int {
		n := 0
		for _, s := range w.s.crowd.Advance(at, never) {
			if s.Map == 0 && s.NPC == 0 {
				n++
			}
		}
		return n
	}
	w.s.mu.Lock()
	defer w.s.mu.Unlock()
	w.s.peers[a.id].p.Pos.X += 3 // Step away so only the hold keeps him.
	require.Less(t, game.Patrols[0][0].Stops[0].Wait, talkHold-time.Second)
	assert.Zero(t, gusSteps(start.Add(talkHold-time.Second)), "Gus stays put while held")
	assert.Equal(t, 1, gusSteps(start.Add(talkHold+time.Second)), "then strolls on")
}
