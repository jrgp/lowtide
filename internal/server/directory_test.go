package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestDirectoryReconnectAndActivity(t *testing.T) {
	w := newWorld(t)
	a := w.dial(w.login(ana))
	defer a.CloseNow()
	viewer := next(t, a, protocol.State).Player.ID
	cookie := w.login(ben)
	b := w.dial(cookie)
	rider := next(t, b, protocol.State).Player.ID
	defer b.CloseNow()
	seen := func(id int64) int64 {
		t.Helper()
		ms, err := w.db.LastSeen(id)
		require.NoError(t, err)
		return ms
	}
	connected := seen(rider)
	require.Positive(t, connected)
	send(t, b, game.ActStarter, 0, 0)
	next(t, b, protocol.State)
	assert.Equal(t, connected, seen(rider), "gameplay does not write activity")

	replacement := w.dial(cookie)
	defer replacement.CloseNow()
	next(t, b, protocol.Replaced)
	require.Equal(t, rider, next(t, replacement, protocol.State).Player.ID)
	reconnected := seen(rider)
	assert.Greater(t, reconnected, connected)
	send(t, a, game.ActDirectory, 0, page(0, 1, 0))
	first := next(t, a, protocol.PlayerDirectory).Directory
	require.Len(t, first.Riders, 1)
	assert.True(t, first.More)
	assert.Equal(t, rider, first.Riders[0].ID)
	assert.True(t, first.Riders[0].Online, "the replaced socket cannot mark the new socket offline")
	assert.Equal(t, reconnected, first.Riders[0].LastSeen)
	send(t, a, game.ActResync, 0, 0)
	next(t, a, protocol.State)

	require.NoError(t, replacement.CloseNow())
	require.Eventually(t, func() bool {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		return w.s.peers[rider] == nil
	}, time.Second, 5*time.Millisecond)
	assert.Greater(t, seen(rider), reconnected)
	w.s.mu.Lock()
	w.s.peers[viewer].nextDirectory = time.Time{}
	w.s.mu.Unlock()
	send(t, a, game.ActDirectory, 0, page(1, 1, 0))
	last := next(t, a, protocol.PlayerDirectory).Directory
	require.Len(t, last.Riders, 1)
	assert.Equal(t, viewer, last.Riders[0].ID)
	assert.False(t, last.More)
	send(t, a, game.ActDirectoryProfile, int(rider), 0)
	offline := next(t, a, protocol.TrainerProfile).Profile
	require.NotNil(t, offline)
	assert.False(t, offline.Online)
	assert.Equal(t, seen(rider), offline.LastSeen)
	assert.Equal(t, 1, offline.Caught)
}

// The top bar's name and Settings' My profile ask for the rider's own directory profile.
func TestOwnProfile(t *testing.T) {
	w := newWorld(t)
	a := w.dial(w.login(ana))
	defer a.CloseNow()
	me := next(t, a, protocol.State).Player
	send(t, a, game.ActStarter, 0, 0)
	next(t, a, protocol.State)
	send(t, a, game.ActDirectoryProfile, int(me.ID), 0)
	own := next(t, a, protocol.TrainerProfile).Profile
	require.NotNil(t, own)
	assert.Equal(t, me.ID, own.ID)
	assert.Equal(t, me.Name, own.Name)
	assert.True(t, own.Online)
	assert.Equal(t, 1, own.Caught)
	assert.Nil(t, own.Rivalry, "nobody has a record against themselves")
}
