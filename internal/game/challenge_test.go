package game

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// accept talks to the trainer the rider faces and accepts their challenge.
func accept(t *testing.T, p *Player, now time.Time) Result {
	t.Helper()
	talk, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	require.NotNil(t, talk.Offer)
	require.Empty(t, talk.Offer.Reason)
	require.Nil(t, p.Battle, "talking never starts a battle")
	result, err := p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
	require.NoError(t, err)
	require.NotNil(t, p.Battle)
	return result
}

func TestEveryTrainerOffersAGreetingAndTeamSummary(t *testing.T) {
	for id, m := range World {
		for n, npc := range m.NPCs {
			if npc.Role != "trainer" {
				continue
			}
			trainer, ok := Trainers[id][n]
			require.True(t, ok, "%s in %s has a team", npc.Name, m.Name)
			assert.NotEmpty(t, trainer.Greeting, "%s in %s", npc.Name, m.Name)
			p := NewPlayer()
			p.Party = []Monster{createMonster(1, 9, MaxLevel)}
			p.Pos, p.Dir = Pos{id, npc.X, npc.Y + 1}, North
			o, _ := p.offer(n)
			size := len(trainer.Team)
			if Openers[id][n] {
				size = 1 // The first battle is one easy monster.
			}
			assert.Equal(t, BattleOffer{Map: id, NPC: n, Name: npc.Name, Role: TrainerRole(id, n), Greeting: trainer.Greeting,
				Monsters: size, MinLevel: trainer.Level, MaxLevel: trainer.Level + size - 1}, o)
		}
	}
	for id, rematch := range GymRematches {
		assert.NotEmpty(t, rematch.Greeting, "rematch in %s", World[id].Name)
	}
	assert.Equal(t, "Grass Gym Leader", TrainerRole(8, 1))
	assert.Equal(t, "Grass Gym Trainer", TrainerRole(8, 0))
	assert.Equal(t, "Trainer", TrainerRole(1, 0))
}

func TestTrainerBattlesStartOnlyWhenAccepted(t *testing.T) {
	now := time.Now()
	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 9, 10)}
	dale := World[1].NPCs[0]
	p.Pos, p.Dir = Pos{1, dale.X, dale.Y + 1}, North
	before := p.Clone()

	talk, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	require.NotNil(t, talk.Offer)
	assert.Equal(t, BattleOffer{Map: 1, NPC: 0, Name: "Dale", Role: "Trainer", Greeting: Trainers[1][0].Greeting,
		Monsters: 2, MinLevel: 4, MaxLevel: 5}, *talk.Offer)
	assert.Equal(t, "Dale", talk.Speaker)
	assert.Equal(t, Trainers[1][0].Greeting, talk.Text)
	assert.Empty(t, talk.Panel)
	assert.Equal(t, before, p, "talking, and so declining, changes nothing")

	stale := p.Turn
	result, err := p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
	require.NoError(t, err)
	require.NotNil(t, p.Battle)
	assert.Equal(t, Result{Speaker: "Dale", Text: dale.Text, Sound: "encounter"}, result)
	assert.Equal(t, "Dale", p.Battle.Title)
	assert.Equal(t, 0, p.Battle.Trainer)
	require.Len(t, p.Battle.Foes, 2)
	assert.Equal(t, []int{4, 5}, []int{p.Battle.Foes[0].Level, p.Battle.Foes[1].Level})

	battle, turn := *p.Battle, p.Turn
	for _, again := range []int{stale, p.Turn} {
		_, err = p.Act(ActBattle, talk.Offer.Arg(), again, now)
		require.Error(t, err, "a repeated acceptance starts nothing")
		assert.Equal(t, battle.Foes, p.Battle.Foes)
		assert.Equal(t, turn, p.Turn)
	}

	for p.Battle != nil {
		p.Battle.Foes[p.Battle.Enemy].HP = 1
		_, err = p.Act(ActAttack, 0, p.Turn, now)
		require.NoError(t, err)
	}
	money := p.Money
	_, err = p.Act(ActBattle, talk.Offer.Arg(), stale, now)
	require.Error(t, err, "a delayed duplicate acceptance starts nothing")
	assert.Nil(t, p.Battle)
	assert.Equal(t, money, p.Money)

	assert.Equal(t, map[int]int{Trainers[1][0].ID: 1}, p.TrainerWins, "the victory is counted")

	talk, err = p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	rematch := Trainers[1][0].Rematch(p.ID, 1)
	assert.Equal(t, BattleOffer{Map: 1, NPC: 0, Name: "Dale", Role: "Trainer", Greeting: Trainers[1][0].Greeting,
		Monsters: 2, MinLevel: rematch.Level, MaxLevel: rematch.Level + 1, Rematch: true}, *talk.Offer, "a beaten trainer can be rematched at once")
	_, err = p.Act(ActBattle, talk.Offer.Arg(), p.Turn, now)
	require.NoError(t, err)
	require.True(t, p.Battle.Rematch)
	for i, foe := range p.Battle.Foes {
		assert.Equal(t, NewRematchMonster(rematch.Team[i], rematch.Level+i), foe)
	}
}

func TestAcceptingABattleRequiresStandingBesideThatTrainer(t *testing.T) {
	now := time.Now()
	leader := World[8].NPCs[1]
	arg := BattleOffer{Map: 8, NPC: 1}.Arg()
	for _, test := range []struct {
		name string
		pos  Pos
		arg  int
	}{
		{"two tiles away", Pos{8, leader.X, leader.Y + 2}, arg},
		{"diagonal", Pos{8, leader.X + 1, leader.Y + 1}, arg},
		{"another map", Pos{7, leader.X, leader.Y + 1}, arg},
		{"another trainer", Pos{8, leader.X, leader.Y + 1}, BattleOffer{Map: 8, NPC: 0}.Arg()},
		{"no such NPC", Pos{8, leader.X, leader.Y + 1}, BattleOffer{Map: 8, NPC: 9}.Arg()},
		{"not a trainer", Pos{2, World[2].NPCs[0].X, World[2].NPCs[0].Y + 1}, BattleOffer{Map: 2, NPC: 0}.Arg()},
	} {
		t.Run(test.name, func(t *testing.T) {
			p := NewPlayer()
			p.Party = []Monster{createMonster(1, 9, 20)}
			p.Pos, p.Dir = test.pos, North
			_, err := p.Act(ActBattle, test.arg, p.Turn, now)
			require.Error(t, err)
			assert.Nil(t, p.Battle)
		})
	}

	p := NewPlayer()
	p.Party = []Monster{createMonster(1, 9, 20)}
	p.Pos, p.Dir = Pos{8, leader.X - 1, leader.Y}, East
	talk, err := p.Act(ActTalk, 0, 0, now)
	require.NoError(t, err)
	assert.Equal(t, "Grass Gym Leader", talk.Offer.Role)
	assert.Equal(t, [3]int{2, 12, 13}, [3]int{talk.Offer.Monsters, talk.Offer.MinLevel, talk.Offer.MaxLevel})
	assert.False(t, talk.Offer.Rematch)
	_, err = p.Act(ActBattle, arg, p.Turn, now)
	require.NoError(t, err, "beside the leader is close enough")
	assert.Equal(t, 2, p.Battle.Badge)
}
