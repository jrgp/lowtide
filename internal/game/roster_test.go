package game

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExpandedRoster(t *testing.T) {
	require.Len(t, Dex, 92)
	require.GreaterOrEqual(t, len(Moves), 80)
	require.Equal(t, "Smog", Dex[0].Name)
	require.Equal(t, "Tumble", Dex[49].Name)
	require.Equal(t, "Bump", Moves[0].Name)
	require.Equal(t, "Pounce", Moves[49].Name)
	seenNames, obtainable := map[string]bool{}, map[int]bool{}
	var types [8]int
	for route, table := range wild {
		require.Contains(t, World[route].Tiles, Brush)
		for _, entry := range table {
			require.GreaterOrEqual(t, entry.species, 0)
			require.Less(t, entry.species, len(Dex))
			require.Positive(t, entry.weight)
			require.Contains(t, Dex[entry.species].Habitats, World[route].Name)
			obtainable[entry.species] = true
		}
	}
	for i, s := range Dex {
		name := strings.ToLower(s.Name)
		require.False(t, seenNames[name], s.Name)
		seenNames[name] = true
		require.True(t, obtainable[i], s.Name)
		require.Less(t, s.Type, Element(len(Elements)))
		types[s.Type]++
		for _, stat := range []int{s.HP, s.ATK, s.DEF, s.Speed} {
			require.GreaterOrEqual(t, stat, 5)
			require.LessOrEqual(t, stat, 50)
		}
		moves := map[int]bool{}
		level := 0
		for _, lesson := range s.Lessons {
			require.GreaterOrEqual(t, lesson.Level, level)
			level = lesson.Level
			require.Less(t, lesson.Move, len(Moves))
			require.False(t, moves[lesson.Move], s.Name)
			moves[lesson.Move] = true
		}
		require.NotEmpty(t, createMonster(1, i, 1).Moves(), s.Name)
	}
	for e, count := range types {
		assert.GreaterOrEqual(t, count, 8, "%s needs more species", Elements[e])
	}
	for _, count := range types[:4] {
		require.GreaterOrEqual(t, count, 10)
	}
	clear(seenNames)
	for _, m := range Moves {
		require.False(t, seenNames[strings.ToLower(m.Name)])
		seenNames[strings.ToLower(m.Name)] = true
		require.Less(t, m.Type, Element(len(Elements)))
		require.NotEmpty(t, m.Description)
		require.Positive(t, m.PP)
		require.Positive(t, m.Aim)
		require.LessOrEqual(t, m.Aim, 100)
	}
	for _, trainers := range Trainers {
		for _, trainer := range trainers {
			for _, id := range trainer.Team {
				require.GreaterOrEqual(t, id, 0)
				require.Less(t, id, len(Dex))
			}
		}
	}
}

// A species learns Normal moves and, unless it is Normal, moves of its own element.
// Starters, wild monsters, trainers and gym rematches all take their moves from these
// lessons, so every species is checked fresh, through level-ups and as a rematch.
func TestMovesMatchSpeciesElement(t *testing.T) {
	for id, s := range Dex {
		allowed := func(move int) bool { return Moves[move].Type == Normal || Moves[move].Type == s.Type }
		for _, l := range s.Lessons {
			assert.True(t, allowed(l.Move), "%s (%s) learns %s move %s at level %d",
				s.Name, Elements[s.Type], Elements[Moves[l.Move].Type], Moves[l.Move].Name, l.Level)
		}
		grown := createMonster(1, id, 1)
		for level := 1; level <= MaxLevel; level++ {
			for _, m := range []Monster{createMonster(1, id, level), NewRematchMonster(id, level)} {
				for _, move := range m.Moves() {
					require.True(t, allowed(move), "%s at level %d has %s", s.Name, level, Moves[move].Name)
				}
			}
			grown.Earn(grown.NextXP() - grown.XP)
		}
		for _, move := range append(grown.Moves(), grown.PendingMoveIDs()...) {
			require.True(t, allowed(move), "%s grew into %s", s.Name, Moves[move].Name)
		}
	}
}

// Monsters caught before the learnsets were corrected keep their old moves and can
// still use them, but a stale pending lesson of an unrelated element is never offered.
func TestGrandfatheredMovesStayUsable(t *testing.T) {
	const buzz, seedFlick, drowse = 26, 30, 38
	require.Equal(t, Electric, Dex[buzz].Type)
	var p Player
	require.NoError(t, json.Unmarshal([]byte(`{"Party":[{"ID":1,"Species":26,"Level":21,"HP":40,"PP":[24,16,10,12],"Learned":[31,34,37,35]}]}`), &p))
	p.Party[0].addPending(drowse)
	legacy := &p.Party[0]
	require.Equal(t, []int{seedFlick, 33, 36, 34}, legacy.Moves())
	_, _, pending := p.NextLesson()
	assert.False(t, pending, "Drowse is no longer one of Buzz's lessons")
	foe := createMonster(2, 1, 21)
	move, ok := moveFor(legacy, 0)
	require.True(t, ok)
	require.Equal(t, Grass, move.Type)
	_, beat := strike(legacy, &foe, 0, 0)
	assert.Equal(t, seedFlick+1, beat.Move, "the client plays Seed Flick's sound")
	assert.Equal(t, 23, legacy.PP[0])
	assert.Equal(t, []int{seedFlick, 33, 36, 34}, legacy.Moves())
}

func TestFlyingElementInteractions(t *testing.T) {
	want := [8][8]int{
		{50, 50, 200, 100, 100, 100, 200, 100},
		{200, 50, 50, 100, 100, 100, 100, 100},
		{50, 200, 50, 100, 200, 50, 100, 50},
		{100, 100, 100, 100, 100, 100, 100, 100},
		{100, 200, 50, 100, 50, 200, 100, 100},
		{100, 100, 200, 100, 50, 100, 50, 200},
		{50, 50, 200, 100, 100, 200, 50, 100},
		{100, 100, 200, 100, 100, 100, 100, 50},
	}
	require.Equal(t, want, Effect)
	for _, row := range Effect {
		for _, value := range row {
			require.Contains(t, []int{0, 50, 100, 200}, value)
		}
	}
	old := [4][4]int{{50, 50, 200, 100}, {200, 50, 50, 100}, {50, 200, 50, 100}, {100, 100, 100, 100}}
	for attack := range old {
		require.Equal(t, old[attack][:], Effect[attack][:4])
	}
	electric := createMonster(1, 50, 5)
	ground := createMonster(2, 51, 5)
	require.Greater(t, Damage(electric, ground, Moves[50], 100, false), 0)
}

// Normal is neutral both ways, and every other element has a weakness, a target it beats
// and no more than four elements that resist it.
func TestTypeChartBalance(t *testing.T) {
	assert.Equal(t, 200, Effect[Grass][Electric], "Grass beats Electric")
	assert.Equal(t, 50, Effect[Electric][Grass], "Grass still resists Electric")
	for e := range Elements {
		assert.Equal(t, 100, Effect[Normal][e])
		assert.Equal(t, 100, Effect[e][Normal])
		if Element(e) == Normal {
			continue
		}
		var weak, strong, resisted int
		for other := range Elements {
			if Effect[other][e] == 200 {
				weak++
			}
			switch Effect[e][other] {
			case 200:
				strong++
			case 50, 0:
				resisted++
			}
		}
		assert.Positive(t, weak, "%s has no weakness", Elements[e])
		assert.Positive(t, strong, "%s beats nothing", Elements[e])
		assert.LessOrEqual(t, resisted, 4, "%s is resisted too widely", Elements[e])
	}
}

func TestEncountersMatchGeography(t *testing.T) {
	coastal := func(route int) bool {
		m := World[route]
		for y := range m.H {
			for x := range m.W {
				if m.Tile(x, y) == Surf {
					return true
				}
			}
		}
		return false
	}
	// Ray, flying fish, jelly, whale, manatee, mussel and fish school cannot leave the water.
	aquatic := map[int]bool{1: true, 16: true, 20: true, 24: true, 35: true, 64: true, 68: true}
	for _, route := range WildRoutes() {
		weights := map[Element]int{}
		for _, entry := range wild[route] {
			s := Dex[entry.species]
			weights[s.Type] += entry.weight
			if s.Type == Water || aquatic[entry.species] {
				assert.True(t, coastal(route), "%s is found on %s, which has no water", s.Name, World[route].Name)
			}
		}
		if route == 20 {
			for e, w := range weights {
				assert.True(t, e == Ice || w < weights[Ice], "%s outweighs Ice on %s", Elements[e], World[route].Name)
			}
		}
	}
	ridge, _ := EncounterWeight(17, 80)
	assert.Positive(t, ridge, "Ridge Trail has Ice monsters")
}

func TestCollectionAndPendingMoveHighBits(t *testing.T) {
	var p Player
	p.recordCapture(79)
	require.True(t, p.SeenSpecies(79))
	require.True(t, p.CaughtSpecies(79))
	require.Equal(t, 1, p.CollectionCount())
	m := Monster{}
	m.addPending(83)
	require.True(t, m.HasPending(83))
	require.True(t, m.hasPendingMoves())
	m.clearPending(83)
	require.False(t, m.HasPending(83))
	require.False(t, m.hasPendingMoves())
}

func TestLearnReplacementSurvivesLegacyLoadAndRejectsReplay(t *testing.T) {
	var p Player
	require.NoError(t, json.Unmarshal([]byte(`{"Party":[{"ID":1,"Species":0,"Level":21,"XP":10,"HP":44,"PP":[8,7,6,5]}]}`), &p))
	m := &p.Party[0]
	require.Equal(t, []int{0, 2, 1, 3}, m.Moves())
	p.BackfillCollection()
	require.Equal(t, 1, p.CollectionCount())
	m.Earn(m.NextXP() - m.XP)
	require.Equal(t, [4]int{8, 7, 6, 5}, m.PP)
	_, learn, pending := p.NextLesson()
	require.True(t, pending)
	data, err := json.Marshal(p)
	require.NoError(t, err)
	var reopened Player
	require.NoError(t, json.Unmarshal(data, &reopened))
	_, err = reopened.Act(ActLearn, 2, 0, time.Now())
	require.NoError(t, err)
	require.Equal(t, []int{0, 2, learn, 3}, reopened.Party[0].Moves())
	require.Equal(t, [4]int{8, 7, Moves[learn].PP, 5}, reopened.Party[0].PP)
	_, err = reopened.Act(ActLearn, 2, 0, time.Now())
	require.Error(t, err)
	reopened.Party[0].Pending = 1 << learn
	_, err = reopened.Act(ActLearn, 4, reopened.Turn, time.Now())
	require.NoError(t, err)
	require.Zero(t, reopened.Party[0].Pending)
}

func TestSharedTechniquesAndPriority(t *testing.T) {
	slow := createMonster(1, 35, 10)
	fast := createMonster(2, 16, 10)
	require.Less(t, slow.speed(), fast.speed())
	slow.Learned = [4]int{24, 25, 28, 29} // Skitter, Shell Up, Soak, Ebb.
	slow.Heal()
	require.True(t, firstAttack(&slow, &fast, 0, 0))
	before := slow.defense()
	_, _ = strike(&slow, &fast, 1, 1)
	require.Greater(t, slow.defense(), before)
	slow.HP /= 2
	before = slow.HP
	_, beat := strike(&slow, &fast, 2, 1)
	require.Greater(t, slow.HP, before)
	require.Equal(t, slow.HP, beat.SelfHP)
	require.NotEmpty(t, applyTechnique(&slow, &fast, Sleep, 0, 0))
	pp := fast.PP[0]
	_, _ = strike(&fast, &slow, 0, 0)
	require.Equal(t, pp, fast.PP[0])
	require.Zero(t, fast.Combat.Condition)
	require.NotEmpty(t, applyTechnique(&slow, &fast, Burn, 1, 0))
	require.Less(t, fast.attack(), createMonster(2, 16, 10).attack())
}
