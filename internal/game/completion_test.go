package game

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCompletion(t *testing.T) {
	districts := 0
	for id, m := range World {
		if m.Region != nil {
			require.Less(t, id, 64, "%s fits the visits bitset", m.Name)
			districts++
		}
	}
	require.Equal(t, districts, len(WorldAtlas().Districts), "areas are the atlas's districts")

	zero := Player{}.Completion()
	assert.Equal(t, Completion{Caught: Tally{0, len(Dex)}, Gyms: Tally{0, len(BadgeNames)}, Areas: Tally{0, districts},
		Victories: Tally{0, VictoryGoal}}, zero)
	assert.Equal(t, 92, len(Dex), "every species counts")
	assert.Equal(t, 7, len(BadgeNames), "every gym counts")

	// Caught counts distinct species ever caught, not monsters owned.
	var p Player
	p.Party = []Monster{{Species: 3}, {Species: 3}}
	p.recordCapture(3)
	p.recordCapture(70)
	p.Badges[0], p.Badges[4] = true, true
	p.Visits = 1<<0 | 1<<2
	p.DuelWins = 3
	got := p.Completion()
	assert.Equal(t, Tally{2, 92}, got.Caught)
	assert.Equal(t, Tally{2, 7}, got.Gyms)
	assert.Equal(t, Tally{2, districts}, got.Areas)
	assert.Equal(t, Tally{3, 5}, got.Victories)
	p.Visits = 0
	// (2/92 + 2/7 + 0 + 3/5) / 4 = 22.7%, rounded down.
	assert.Equal(t, 22, p.Completion().Percent)

	// A known mix: all species, no gyms, no areas, no wins is exactly a quarter.
	var quarter Player
	for s := range Dex {
		quarter.recordCapture(s)
	}
	assert.Equal(t, 25, quarter.Completion().Percent)
	// Nearly everything is still short of 100.
	quarter.Badges = [7]bool{true, true, true, true, true, true, true}
	quarter.DuelWins = 5
	for id, m := range World {
		if m.Region != nil {
			quarter.Visits |= 1 << id
		}
	}
	assert.Equal(t, 100, quarter.Completion().Percent, "everything complete")
	quarter.Badges[6] = false
	assert.Equal(t, 96, quarter.Completion().Percent, "(1+6/7+1+1)/4 rounds down")

	// Wins beyond the goal count as the goal.
	p.DuelWins = 5
	atGoal := p.Completion()
	p.DuelWins = 12
	assert.Equal(t, Tally{5, 5}, p.Completion().Victories)
	assert.Equal(t, atGoal, p.Completion(), "wins past the goal change nothing")
}
