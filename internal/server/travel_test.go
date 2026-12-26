package server

import (
	"log/slog"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

func TestFastTravelAcrossMapsAndToMovingRider(t *testing.T) {
	w := newWorld(t)
	aCookie := w.login(ana)
	a, b := w.dial(aCookie), w.dial(w.login(ben))
	defer a.CloseNow()
	defer b.CloseNow()
	aID, bID := next(t, a, protocol.State).Player.ID, next(t, b, protocol.State).Player.ID
	send(t, a, game.ActStarter, 0, 0)
	next(t, a, protocol.State)
	// Legacy species 51 is now Flying. Its HP and moves are not part of eligibility.
	w.s.mu.Lock()
	c := w.s.peers[aID]
	flyer := game.Monster{ID: c.p.NextID, Species: 51, Level: 5, XP: 7}
	c.p.NextID++
	c.p.Storage = []game.Monster{flyer}
	w.s.mu.Unlock()
	send(t, a, game.ActTravelMap, 11, 0)
	assert.Equal(t, game.FlyingPartyRequired, next(t, a, protocol.Error).Error)
	w.s.mu.Lock()
	c.p.Party = append(c.p.Party, flyer)
	c.p.Storage = nil
	w.s.mu.Unlock()
	send(t, a, game.ActTravelPlayer, int(bID), 0)
	assert.Contains(t, next(t, a, protocol.Error).Error, "no safe landing")
	send(t, b, game.ActStarter, 1, 0)
	next(t, b, protocol.State)
	send(t, a, game.ActTravelMap, 23, 0)
	assert.Contains(t, next(t, a, protocol.Error).Error, "outdoor")
	send(t, a, game.ActTravelMap, 11, 0)
	m := next(t, a, protocol.State)
	require.True(t, m.Result.Travel)
	landing, ok := game.MapLanding(11)
	require.True(t, ok)
	assert.Equal(t, landing, m.Player.Pos)
	assert.EqualValues(t, 1|1<<11, m.Player.Visits)
	assert.Zero(t, m.Player.Party[1].HP)
	assert.Equal(t, 7, m.Player.Party[1].XP)
	for !slices.Contains(next(t, b, protocol.World).Left, aID) {
	}

	send(t, a, game.ActOnline, 0, 0)
	roster := next(t, a, protocol.OnlineList).Riders
	require.True(t, slices.ContainsFunc(roster, func(p protocol.Presence) bool {
		return p.ID == bID && p.Map == 0
	}))
	// Cross the road several steps after Ana has seen Ben's roster position.
	for j := 1; j <= 4; j++ {
		send(t, b, game.ActMove, game.East, 0)
		for {
			got := next(t, b, protocol.World)
			if got.Pos.X == game.Start.X+j {
				break
			}
		}
	}
	target := game.Pos{Map: 0, X: game.Start.X + 4, Y: game.Start.Y}
	send(t, a, game.ActTravelPlayer, int(bID), 0)
	m = next(t, a, protocol.State)
	require.True(t, m.Result.Travel)
	want, ok := game.RiderLanding(target, func(game.Pos) bool { return false })
	require.True(t, ok)
	assert.Equal(t, want, m.Player.Pos, "resolve current, not listed position")
	assert.EqualValues(t, 1|1<<11, m.Player.Visits, "previous visits are retained")
	for {
		view := next(t, b, protocol.World)
		if slices.ContainsFunc(view.Nearby, func(other protocol.Avatar) bool { return other.ID == aID && other.Pos == want }) {
			assert.Equal(t, target, *view.Pos, "travel doesn't change the target")
			break
		}
	}
	w.s.mu.Lock()
	c.in <- request{protocol.Intent{Op: game.ActTravelMap, Arg: 0}, time.Now()}
	c.in <- request{protocol.Intent{Op: game.ActMove, Arg: game.East, Seq: 1}, time.Now()}
	w.s.processQueue(c, 0, time.Now)
	assert.Equal(t, game.Start, c.p.Pos, "queued movement cannot leak across a transition")
	assert.Equal(t, 1, c.move.Rejected)
	w.s.mu.Unlock()
	m = next(t, a, protocol.State)
	assert.True(t, m.Result.Travel, "a visited destination can be chosen on the same map")
	assert.Equal(t, game.Start, m.Player.Pos)
	require.NoError(t, b.CloseNow())
	require.Eventually(t, func() bool {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		return w.s.peers[bID] == nil
	}, time.Second, 5*time.Millisecond)
	send(t, a, game.ActTravelPlayer, int(bID), 0)
	assert.Contains(t, next(t, a, protocol.Error).Error, "no longer online")

	reconnected := w.dial(aCookie)
	defer reconnected.CloseNow()
	saved := next(t, reconnected, protocol.State).Player
	assert.Equal(t, game.Start, saved.Pos)
	assert.EqualValues(t, 1|1<<11, saved.Visits)
}

func TestFastTravelRejectsBusyRidersAndRollsBackFailure(t *testing.T) {
	db, err := storage.Open(filepath.Join(t.TempDir(), "travel.db"))
	require.NoError(t, err)
	require.NoError(t, db.Close())
	s := &Server{db: db, log: slog.Default()}
	p := game.Player{Pos: game.Start, Dir: game.East, Party: []game.Monster{{Species: 51}}, Visits: 1}
	c := &peer{p: p, saved: p, dirty: true, out: make(chan []byte, 1)}
	try := func(text string) {
		t.Helper()
		assert.False(t, s.travel(c, protocol.Intent{Op: game.ActTravelMap, Arg: 21}))
		var m protocol.Message
		require.NotEmpty(t, c.out)
		require.NoError(t, msgpack.Unmarshal(<-c.out, &m))
		assert.Equal(t, protocol.Error, m.Kind)
		assert.Contains(t, m.Error, text)
		assert.Equal(t, p.Pos, c.p.Pos)
		assert.Equal(t, p.Visits, c.p.Visits)
		assert.Equal(t, p.Dir, c.p.Dir)
		assert.True(t, c.dirty)
	}
	c.p.Battle = &game.Battle{}
	try("Finish your battle")
	c.p.Battle, c.game = nil, &match{}
	try("Finish your battle")
	c.game, c.invite = nil, &invitation{}
	try("Finish your battle")
	c.invite = nil
	try("Could not save your travel")
}
