package game

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTrainerRematchesAreDerivedFromPlayerTrainerAndWins(t *testing.T) {
	for id, trainers := range Trainers {
		for n, base := range trainers {
			if base.Badge > 0 {
				assert.Equal(t, base, base.Rematch(7, 3), "gym leaders keep their own rematches")
				continue
			}
			name := World[id].NPCs[n].Name
			assert.Equal(t, base, base.Rematch(7, 0), "%s's first battle is unchanged", name)
			previous := base
			for wins := 1; wins <= 20; wins++ {
				r := base.Rematch(7, wins)
				assert.Equal(t, r, base.Rematch(7, wins), "%s after %d wins is the same every time", name, wins)
				if previous.Level < MaxLevel {
					assert.GreaterOrEqual(t, r.Level-previous.Level, min(3, MaxLevel-previous.Level), "%s win %d", name, wins)
					assert.LessOrEqual(t, r.Level-previous.Level, 5, "%s win %d", name, wins)
				} else {
					assert.Equal(t, MaxLevel, r.Level, "%s stops at the level cap", name)
				}
				assert.LessOrEqual(t, r.level(len(r.Team)-1), MaxLevel)
				require.Len(t, r.Team, len(base.Team), "%s keeps the size of the team", name)
				for i, species := range r.Team {
					assert.Equal(t, 1, countOf(r.Team, species), "%s doesn't repeat species", name)
					assert.NotEmpty(t, RematchMoves(species, r.level(i)))
				}
				assert.ElementsMatch(t, types(base.Team), types(r.Team), "%s keeps its elements", name)
				assert.Equal(t, base.ID, r.ID)
				assert.Equal(t, base.Prize, r.Prize)
				previous = r
			}
		}
	}
}

func TestTrainerRematchesVaryByPlayerAndVictory(t *testing.T) {
	june := Trainers[5][0] // Mixed elements: Normal and Water.
	rosters := map[string]bool{}
	for player := int64(1); player <= 20; player++ {
		for wins := 1; wins <= 3; wins++ {
			r := june.Rematch(player, wins)
			rosters[string(rune(r.Team[0]))+string(rune(r.Team[1]))] = true
		}
	}
	assert.Greater(t, len(rosters), 10, "rosters are shuffled across riders and victories")
	assert.NotEqual(t, june.Rematch(1, 1).Level, june.Rematch(1, 2).Level)

	// One rider's levels step by 3–5 per victory; another's steps are drawn separately.
	a, b := june.Rematch(1, 4), june.Rematch(2, 4)
	assert.True(t, a.Level >= june.Level+12 && a.Level <= june.Level+20, a.Level)
	assert.True(t, a.Level != b.Level || !slices.Equal(a.Team, b.Team), "two riders get their own rematches")
}

func TestTrainerRematchesAreStable(t *testing.T) {
	// Saved progress is only the win count, so these teams must never change between releases.
	assert.Equal(t, Trainer{ID: 1, Team: []int{21, 16}, Level: 8, Prize: 65, Greeting: Trainers[1][0].Greeting}, Trainers[1][0].Rematch(42, 1))
	assert.Equal(t, Trainer{ID: 7, Team: []int{52, 81}, Level: 50, Prize: 450, Greeting: Trainers[13][1].Greeting}, Trainers[13][1].Rematch(42, 5))
}

func countOf(list []int, v int) int {
	n := 0
	for _, x := range list {
		if x == v {
			n++
		}
	}
	return n
}

func types(team []int) []Element {
	var out []Element
	for _, species := range team {
		out = append(out, Dex[species].Type)
	}
	return out
}
