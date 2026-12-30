package client

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

const (
	down, up = 0, 3
	self     = int64(1)
)

func rider(id int64, at, to game.Pos) remoteActor {
	return remoteActor{actor: actor{Avatar: protocol.Avatar{ID: id, Pos: at}}, target: to}
}

func TestTalkReachesNPCs(t *testing.T) {
	found := false
	for id, m := range game.World {
		for _, n := range m.NPCs {
			if n.Role != "shop" {
				continue
			}
			found = true
			front := m.ServiceFront(id, n)
			assert.True(t, canTalk(front, up, m, nil, self), "%s's clerk across the counter", m.Name)
			// The server answers whoever stands next to an NPC, whichever way they face.
			beside := game.Pos{Map: id, X: n.X - 1, Y: n.Y}
			assert.True(t, canTalk(beside, down, m, nil, self), "%s's clerk beside them", m.Name)
			away := game.Pos{Map: id, X: front.X, Y: front.Y + 1}
			assert.False(t, canTalk(away, up, m, nil, self), "%s: a step back from the counter", m.Name)
		}
	}
	require.True(t, found, "the world has a shop")
}

func TestTalkReachesSigns(t *testing.T) {
	for id, m := range game.World {
		m.NPCs = nil
		for y := range m.H {
			for x := range m.W {
				if m.Tile(x, y) != game.SignTile {
					continue
				}
				below := game.Pos{Map: id, X: x, Y: y + 1}
				assert.True(t, canTalk(below, up, m, nil, self), "%s: facing the sign at %d,%d", m.Name, x, y)
				assert.False(t, canTalk(below, down, m, nil, self), "%s: turned away from the sign at %d,%d", m.Name, x, y)
				return
			}
		}
	}
	t.Fatal("the world has no sign")
}

func TestTalkFollowsPatrols(t *testing.T) {
	m := game.World[0]
	require.NotEmpty(t, m.NPCs)
	home := m.NPCs[0]
	front := m.ServiceFront(0, home)
	m.NPCs = []game.NPC{home}
	require.True(t, canTalk(front, up, m, nil, self), "%s at home", home.Name)

	// The client's map has its NPCs where they walk to, not where they live.
	walked := home
	walked.X += 4
	m.NPCs = []game.NPC{walked}
	assert.False(t, canTalk(front, up, m, nil, self), "%s has walked away from home", home.Name)
	assert.True(t, canTalk(game.Pos{Map: 0, X: walked.X, Y: walked.Y + 1}, up, m, nil, self), "%s where they stand", home.Name)
}

func TestTalkReachesRiders(t *testing.T) {
	m := game.World[0]
	m.NPCs = nil
	at := game.Pos{Map: 0, X: 10, Y: 10}
	require.NotEqual(t, game.SignTile, m.Tile(at.X, at.Y-1))
	require.False(t, canTalk(at, up, m, nil, self), "open ground")

	next, far := game.Pos{Map: 0, X: 11, Y: 11}, game.Pos{Map: 0, X: 12, Y: 10}
	elsewhere := game.Pos{Map: 1, X: 10, Y: 10}
	for name, c := range map[string]struct {
		riders map[int64]remoteActor
		want   bool
	}{
		"a rider diagonally next to you":          {map[int64]remoteActor{2: rider(2, next, next)}, true},
		"a rider on your tile":                    {map[int64]remoteActor{2: rider(2, at, at)}, true},
		"a rider walking up beside you":           {map[int64]remoteActor{2: rider(2, far, next)}, true},
		"a rider two tiles away":                  {map[int64]remoteActor{2: rider(2, far, far)}, false},
		"a rider at the same spot on another map": {map[int64]remoteActor{2: rider(2, elsewhere, elsewhere)}, false},
		"yourself": {map[int64]remoteActor{self: rider(self, at, at)}, false},
	} {
		assert.Equal(t, c.want, canTalk(at, up, m, c.riders, self), name)
	}
}
