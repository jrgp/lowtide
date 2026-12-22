package server

import (
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestAppearancePersistsAndReplicates(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	a, b := w.dial(w.login(ana)), w.dial(w.login(ben))
	defer a.CloseNow()
	defer b.CloseNow()
	legacy := next(t, a, protocol.State).Player
	require.Zero(t, legacy.Appearance)
	send(t, a, game.ActAppearance, 999, 0)
	require.Contains(t, next(t, a, protocol.Error).Error, "unavailable")
	send(t, a, game.ActAppearance, 36, 0)
	expected := *legacy
	expected.Appearance = 36
	require.Equal(t, &expected, next(t, a, protocol.State).Player)
	send(t, a, game.ActStarter, 0, 0)
	expected = *next(t, a, protocol.State).Player
	for {
		m := next(t, b, protocol.World)
		if len(m.Nearby) > 0 && m.Nearby[0].ID == legacy.ID {
			require.Equal(t, 36, m.Nearby[0].Appearance)
			break
		}
	}
	send(t, a, game.ActAppearance, 24, 0)
	expected.Appearance = 24
	require.Equal(t, &expected, next(t, a, protocol.State).Player)
	for {
		m := next(t, b, protocol.World)
		if len(m.Nearby) > 0 && m.Nearby[0].ID == legacy.ID {
			require.Equal(t, 24, m.Nearby[0].Appearance)
			break
		}
	}
	w.stop()
	w = startWorld(t, path, discord)
	again := w.dial(w.login(ana))
	defer again.CloseNow()
	require.Equal(t, &expected, next(t, again, protocol.State).Player)
}
