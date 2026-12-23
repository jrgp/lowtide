package game

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestExpandedRoster(t *testing.T) {
	require.Len(t, Dex, 80)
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
	for _, count := range types {
		require.GreaterOrEqual(t, count, 4)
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

func TestElementChartAndGroundImmunity(t *testing.T) {
	want := [8][8]int{
		{50, 50, 200, 100, 100, 100, 200, 100},
		{200, 50, 50, 100, 100, 200, 100, 100},
		{50, 200, 50, 100, 50, 200, 50, 50},
		{100, 100, 100, 100, 100, 100, 100, 100},
		{100, 200, 50, 100, 50, 0, 100, 100},
		{200, 100, 50, 100, 200, 50, 100, 200},
		{50, 50, 200, 100, 100, 200, 50, 100},
		{100, 100, 200, 100, 100, 50, 100, 50},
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
	require.Zero(t, Damage(electric, ground, Moves[50], 100, false))
	before := ground.HP
	line, _ := strike(&electric, &ground, 1, 0)
	require.Contains(t, line, "It has no effect.")
	require.Equal(t, before, ground.HP)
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
