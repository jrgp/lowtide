package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestChartRidersShowReplicatedRidersOnTheMap(t *testing.T) {
	now := time.Unix(100, 0)
	rider := func(id int64, name string, p game.Pos) remoteActor {
		return remoteActor{actor: actor{Avatar: protocol.Avatar{ID: id, Name: name, Pos: p}}, target: p}
	}
	walking := rider(7, "Ben", game.Pos{Map: 23, X: 9, Y: 10})
	walking.actor = walking.retarget(game.Pos{Map: 23, X: 9, Y: 11}, 0, now.Add(-game.StepInterval/2), game.StepInterval)
	actors := map[int64]remoteActor{
		7: walking,
		3: rider(3, "Cy", game.Pos{Map: 23, X: 2, Y: 4}),
		1: rider(1, "Me", game.Pos{Map: 23, X: 8, Y: 10}),
		5: rider(5, "Elsewhere", game.Pos{Map: 11, X: 8, Y: 10}),
	}

	riders := chartRiders(actors, 1, 23, now)
	require.Len(t, riders, 2, "only other riders on the charted map")
	assert.Equal(t, chartRider{3, "Cy", 2, 4, [2]int{2, 4}}, riders[0])
	assert.Equal(t, int64(7), riders[1].ID)
	assert.InDelta(t, 10.5, riders[1].Y, 1e-9, "a walking rider is marked mid-step")
	assert.Equal(t, [2]int{9, 11}, riders[1].Tile)

	title, detail := riders[1].details()
	assert.Equal(t, "Ben", title)
	assert.Equal(t, "Another rider, at 9, 11.", detail)

	delete(actors, 7)
	walking.Pos.Map = 11
	actors[8] = walking
	assert.Equal(t, []chartRider{riders[0]}, chartRiders(actors, 1, 23, now), "riders who leave or change maps drop off")
	assert.Empty(t, chartRiders(nil, 1, 23, now))
}
