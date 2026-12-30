package game

import (
	"slices"
	"testing"
	"time"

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

func TestGymRematchesAreTypedDeterministicAndUncapped(t *testing.T) {
	ids := map[int]bool{}
	for _, trainers := range Trainers {
		for _, t := range trainers {
			ids[t.ID] = true
		}
	}
	for m, base := range GymRematches {
		name := World[m].Name
		require.NotZero(t, base.ID, name)
		assert.False(t, ids[base.ID], "%s has its own progress ID", name)
		ids[base.ID] = true
		assert.True(t, KnownTrainer(base.ID), name)
		element := GymElement(base.Badge)
		assert.Equal(t, BadgeNames[base.Badge-1], Elements[element], name)

		previous := Trainer{}
		for wins := 0; wins <= 40; wins++ {
			r := base.Rematch(7, wins)
			assert.Equal(t, r, base.Rematch(7, wins), "%s after %d wins is the same every time", name, wins)
			require.Len(t, r.Team, len(base.Team), name)
			for i, species := range r.Team {
				assert.Equal(t, element, Dex[species].Type, "%s slot %d after %d wins", name, i, wins)
				assert.Equal(t, 1, countOf(r.Team, species), "%s doesn't repeat species", name)
				assert.NotEmpty(t, RematchMoves(species, r.level(i)))
			}
			if wins == 0 {
				assert.Equal(t, base.Level, r.Level, "%s's first rematch keeps its levels", name)
			} else {
				assert.GreaterOrEqual(t, r.Level-previous.Level, 3, "%s win %d", name, wins)
				assert.LessOrEqual(t, r.Level-previous.Level, 5, "%s win %d", name, wins)
			}
			assert.Equal(t, base.ID, r.ID)
			assert.Equal(t, base.Badge, r.Badge)
			assert.Equal(t, base.Prize, r.Prize)
			previous = r
		}
		assert.Greater(t, previous.Level, MaxLevel+100, "%s keeps climbing past the campaign", name)
		assert.NotEqual(t, base.Rematch(7, 3), base.Rematch(8, 3), "%s: two riders get their own rematches", name)

		far := base.Rematch(7, 1_000_000)
		assert.GreaterOrEqual(t, far.Level, base.Level+3_000_000, "%s has no level cap", name)
		assert.LessOrEqual(t, far.Level, base.Level+5_000_000, name)
	}
}

func TestGymRematchesAreStable(t *testing.T) {
	// Saved progress is only the win count, so these teams must never change between releases.
	water := GymRematches[7]
	assert.Equal(t, []int{38, 5, 14, 1, 25, 68}, water.Rematch(42, 0).Team)
	r := water.Rematch(42, 5)
	assert.Equal(t, []int{1, 20, 6, 64, 27, 68}, r.Team)
	assert.Equal(t, 67, r.Level)
}

func TestHighLevelGymRematchBattlesStayValid(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.ID = 3
	p.Party = []Monster{createMonster(1, 9, MaxLevel)}
	p.Badges = [7]bool{true, true, true, true, true, true, true}
	p.Pos = Pos{Map: 7, X: 8, Y: 5}
	p.TrainerWins = map[int]int{GymRematches[7].ID: 100_000}
	accept(t, &p, now)
	require.Len(t, p.Battle.Foes, 6)
	far := GymRematches[7].Rematch(p.ID, 100_000)
	assert.Greater(t, far.Level, 300_000)
	assert.Equal(t, far.Level+5, p.Battle.Foes[5].Level)
	for _, foe := range p.Battle.Foes {
		assert.Positive(t, foe.HP)
		assert.Equal(t, foe.MaxHP(), foe.HP)
		assert.NotEmpty(t, foe.Moves())
	}
	// Either side may miss, so fight on until the battle ends.
	var result Result
	for turn := 0; p.Battle != nil; turn++ {
		require.Less(t, turn, 100, "the battle ends")
		var err error
		result, err = p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
	}
	assert.Equal(t, OutcomeDefeat, result.Outcome, "an overwhelming foe wins without breaking the battle")
	assert.Nil(t, p.Battle)
	assert.Equal(t, 100_000, p.TrainerWins[GymRematches[7].ID], "a loss doesn't count")
	assert.Equal(t, 1, p.GymRecords[0].Losses)
}
