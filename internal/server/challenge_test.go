package server

import (
	"testing"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

type challenger struct {
	t  *testing.T
	w  *world
	c  *websocket.Conn
	id int64
}

func newChallenger(t *testing.T, w *world, u discordUser) *challenger {
	c := w.dial(w.login(u))
	t.Cleanup(func() { c.CloseNow() })
	next(t, c, protocol.State)
	send(t, c, game.ActStarter, 0, 0)
	return &challenger{t, w, c, next(t, c, protocol.State).Player.ID}
}

// place stands the rider at pos facing north, and with badges.
func (r *challenger) place(pos game.Pos, badges [7]bool) {
	r.w.s.mu.Lock()
	defer r.w.s.mu.Unlock()
	rider := r.w.s.peers[r.id]
	rider.p.Pos, rider.p.Dir, rider.p.Badges = pos, game.North, badges
	rider.p.Party[0].Level = game.MaxLevel
}

func (r *challenger) talk() *game.Result {
	send(r.t, r.c, game.ActTalk, 0, 0)
	m := next(r.t, r.c, protocol.State)
	require.NotNil(r.t, m.Result)
	assert.Nil(r.t, m.Player.Battle, "talking never starts a battle")
	return m.Result
}

func (r *challenger) saved() game.Player {
	p, err := r.w.db.Load(r.id)
	require.NoError(r.t, err)
	return p
}

func below(m int, npc game.NPC) game.Pos { return game.Pos{Map: m, X: npc.X, Y: npc.Y + 1} }

func TestTrainerBattlesNeedConfirmation(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	dale := game.World[1].NPCs[0]
	r.place(below(1, dale), [7]bool{})

	talk := r.talk()
	require.NotNil(t, talk.Offer)
	assert.Equal(t, "Dale", talk.Speaker)
	assert.Equal(t, game.BattleOffer{Map: 1, NPC: 0, Name: "Dale", Role: "Trainer", Greeting: game.Trainers[1][0].Greeting,
		Monsters: 2, MinLevel: 4, MaxLevel: 5}, *talk.Offer)

	// Declining is purely the client closing the prompt: nothing starts or is saved.
	send(t, r.c, game.ActResync, 0, 0)
	assert.Nil(t, next(t, r.c, protocol.State).Player.Battle)
	assert.Nil(t, r.saved().Battle)

	turn := r.saved().Turn
	send(t, r.c, game.ActBattle, talk.Offer.Arg(), turn)
	started := next(t, r.c, protocol.State)
	require.NotNil(t, started.Player.Battle)
	assert.Equal(t, "Dale", started.Player.Battle.Title)
	assert.Equal(t, dale.Text, started.Result.Text)
	assert.Equal(t, "encounter", started.Result.Sound)
	saved := r.saved()
	require.NotNil(t, saved.Battle, "the accepted battle is saved")
	assert.Len(t, saved.Battle.Foes, 2)

	for _, again := range []int{turn, started.Player.Turn} {
		send(t, r.c, game.ActBattle, talk.Offer.Arg(), again)
		assert.NotEmpty(t, next(t, r.c, protocol.Error).Error, "a duplicate acceptance is refused")
	}
	again := r.saved()
	assert.Equal(t, saved.Turn, again.Turn)
	assert.Equal(t, saved.Battle.Foes, again.Battle.Foes)
}

func TestForgedBattleAcceptancesAreRefused(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	leader := game.World[8].NPCs[1]
	arg := game.BattleOffer{Map: 8, NPC: 1}.Arg()
	for _, pos := range []game.Pos{
		{Map: 8, X: leader.X, Y: leader.Y + 3}, // within sight, out of reach
		below(7, game.World[7].NPCs[1]),        // beside the same spot's leader on another map
		game.Start,
	} {
		r.place(pos, [7]bool{})
		send(t, r.c, game.ActBattle, arg, 0)
		assert.Equal(t, "Move next to that trainer to battle.", next(t, r.c, protocol.Error).Error, "from %v", pos)
	}
	send(t, r.c, game.ActResync, 0, 0)
	assert.Nil(t, next(t, r.c, protocol.State).Player.Battle)
	assert.Nil(t, r.saved().Battle)

	// Skipping progression doesn't work either: a leader whose badge the rider has can't be
	// rematched before the campaign is complete.
	r.place(below(8, leader), [7]bool{1: true})
	talk := r.talk()
	require.NotNil(t, talk.Offer)
	assert.Contains(t, talk.Offer.Reason, "Rematches unlock")
	assert.Zero(t, talk.Offer.Monsters)
	send(t, r.c, game.ActBattle, arg, 0)
	refused := next(t, r.c, protocol.Error)
	assert.Equal(t, "Gardener Lee", refused.Speaker)
	assert.Contains(t, refused.Error, "Rematches unlock")
	assert.Nil(t, r.saved().Battle)
}

func TestGymRematchOfferAndAcceptance(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	r.place(below(8, game.World[8].NPCs[1]), [7]bool{true, true, true, true, true, true, true})
	talk := r.talk()
	require.NotNil(t, talk.Offer)
	assert.True(t, talk.Offer.Rematch)
	assert.Equal(t, "Grass Gym Leader", talk.Offer.Role)
	assert.Equal(t, game.GymRematches[8].Greeting, talk.Text)
	assert.Equal(t, [3]int{6, 47, 52}, [3]int{talk.Offer.Monsters, talk.Offer.MinLevel, talk.Offer.MaxLevel})

	send(t, r.c, game.ActBattle, talk.Offer.Arg(), 0)
	b := next(t, r.c, protocol.State).Player.Battle
	require.NotNil(t, b)
	assert.True(t, b.Rematch)
	assert.Equal(t, 2, b.Badge)
}

func TestBattleAcceptanceWaitsForADuelChallenge(t *testing.T) {
	w := newWorld(t)
	a, b := newChallenger(t, w, ana), newChallenger(t, w, ben)
	send(t, a.c, game.ActChallenge, int(b.id), 0)
	next(t, a.c, protocol.Invite)
	a.place(below(1, game.World[1].NPCs[0]), [7]bool{})
	send(t, a.c, game.ActBattle, game.BattleOffer{Map: 1}.Arg(), 0)
	assert.Contains(t, next(t, a.c, protocol.Error).Error, "duel challenge")
	assert.Nil(t, a.saved().Battle)
}
