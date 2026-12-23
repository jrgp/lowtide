package game

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sure makes a monster's first move the guaranteed-hit move 0.
func sure(m Monster) Monster {
	m.Learned = [4]int{1}
	m.PP[0] = Moves[0].PP
	return m
}

// knockOut has side 0's lead knock out side 1's lead, which has 1 HP.
func knockOut(t *testing.T, d *Duel) int {
	t.Helper()
	d.Parties[1][d.Active[1]].HP = 1
	_, _, err := d.Choose(0, ActAttack, 0)
	require.NoError(t, err)
	winner, updated, err := d.Choose(1, ActAttack, 0)
	require.NoError(t, err)
	require.True(t, updated)
	require.Zero(t, d.Parties[1][d.Active[1]].HP)
	return winner
}

func TestDuelXPIsAFractionOfBattleXP(t *testing.T) {
	foe := createMonster(1, 2, 12)
	for _, rate := range []float64{.5, .25, 1} {
		d := NewDuel([]Monster{sure(createMonster(1, 0, 40))}, []Monster{foe}, rate)
		assert.Equal(t, 0, knockOut(t, d))
		want := int(math.Round(float64(DefeatXP(foe)) * rate))
		assert.Equal(t, map[int]int{1: want}, d.Earned[0], "rate %v", rate)
		assert.Empty(t, d.Earned[1])
		assert.Equal(t, [2]int{1, 0}, d.Defeated)
	}
	assert.Equal(t, 14+12*8, DefeatXP(foe), "wild and trainer XP is unchanged")
	assert.Equal(t, 55, int(math.Round(float64(DefeatXP(foe))*.5)), "a 110 XP knockout is worth 55 in a duel")

	off := NewDuel([]Monster{sure(createMonster(1, 0, 40))}, []Monster{foe}, 0)
	knockOut(t, off)
	assert.Empty(t, off.Earned[0], "a zero multiplier disables duel XP")
	assert.Equal(t, 1, off.Defeated[0], "knockouts still count")
}

// Duel XP follows the battle rules: the active monster and conscious helpers that damaged
// the foe split it, rounding up; fainted helpers and bystanders earn nothing.
func TestDuelXPIsSharedLikeBattleXP(t *testing.T) {
	a := []Monster{createMonster(1, 0, 20), createMonster(2, 1, 20), createMonster(3, 2, 20), createMonster(4, 0, 20)}
	foe := createMonster(9, 2, 30)
	d := NewDuel(a, []Monster{foe}, .5)
	d.hitters[0][foe.ID] = []int{2, 3, 1}
	d.Parties[0][2].HP = 0
	d.defeat(0, foe)
	share := (int(math.Round(float64(DefeatXP(foe))*.5)) + 1) / 2
	assert.Equal(t, map[int]int{1: share, 2: share}, d.Earned[0])
}

func TestBothDuelistsEarnXP(t *testing.T) {
	// Side 1's fast lead knocks out side 0's lead, then side 0's replacement wins.
	a := []Monster{sure(createMonster(1, 0, 2)), sure(createMonster(2, 1, 50))}
	b := []Monster{sure(createMonster(1, 2, 50))}
	a[0].HP = 1
	d := NewDuel(a, b, .5)
	_, _, err := d.Choose(0, ActAttack, 0)
	require.NoError(t, err)
	winner, _, err := d.Choose(1, ActAttack, 0)
	require.NoError(t, err)
	require.Equal(t, -1, winner)
	require.Zero(t, d.Parties[0][0].HP)
	_, _, err = d.Choose(0, ActSwitch, 2)
	require.NoError(t, err)
	assert.Equal(t, 0, knockOut(t, d))
	assert.Equal(t, map[int]int{2: int(math.Round(float64(DefeatXP(b[0])) * .5))}, d.Earned[0])
	assert.Equal(t, map[int]int{1: int(math.Round(float64(DefeatXP(a[0])) * .5))}, d.Earned[1], "the losing side keeps its XP")
}

func TestDuelSettlementKeepsOnlyProgression(t *testing.T) {
	// Find a species that learns a move at some level above 1.
	species, lesson := -1, Lesson{}
	for id, s := range Dex {
		for _, l := range s.Lessons {
			if l.Level > 2 && l.Level < MaxLevel {
				species, lesson = id, l
				break
			}
		}
		if species >= 0 {
			break
		}
	}
	require.GreaterOrEqual(t, species, 0)
	full := createMonster(1, species, lesson.Level-1)
	for i, slot := 0, 0; slot < 4; i++ {
		if i != lesson.Move {
			full.Learned[slot] = i + 1
			slot++
		}
	}
	full.HP -= 3
	full.PP[0]--
	open := createMonster(2, species, lesson.Level-1)
	open.Learned = [4]int{full.Learned[0]}
	idle := createMonster(3, 0, 10)
	p := Player{Party: []Monster{full, open, idle}}
	d := NewDuel(p.Party, nil, .5)
	d.Parties[0][0].HP, d.Parties[0][0].PP[0] = 1, 0 // Duel damage and PP use are discarded.
	d.Earned[0] = map[int]int{1: full.NextXP(), 2: open.NextXP()}

	d.Settle(0, &p)
	rewards := Rewards(d.Team(0, p.Party))
	require.Len(t, rewards, 2)
	assert.Equal(t, DuelReward{Species: species, XP: full.NextXP(), Level: full.Level, Reached: lesson.Level, Pending: true}, rewards[0])
	assert.Equal(t, DuelReward{Species: species, XP: open.NextXP(), Level: open.Level, Reached: lesson.Level, Learned: []int{lesson.Move}}, rewards[1])
	assert.Equal(t, lesson.Level, p.Party[0].Level)
	assert.Equal(t, full.HP+4, p.Party[0].HP, "pre-duel damage stays; the level-up adds HP as usual")
	assert.Equal(t, full.PP, p.Party[0].PP, "pre-duel PP is restored")
	assert.Equal(t, full.Learned, p.Party[0].Learned)
	m, move, ok := p.NextLesson()
	require.True(t, ok, "a full moveset waits in Learn moves")
	assert.Equal(t, 1, m.ID)
	assert.Equal(t, lesson.Move, move)
	assert.Equal(t, lesson.Move+1, p.Party[1].Learned[1], "an open slot learns the move at once")
	assert.Equal(t, idle, p.Party[2], "monsters that earned nothing are untouched")
}
