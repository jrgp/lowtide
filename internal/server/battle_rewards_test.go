package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// The client shows battle messages at the player's pace, so a winning turn's rewards are
// saved before its result is sent, and repeated input or a reconnect never awards again.
func TestWildBattleRewardsPersistOnceWhateverTheClientReads(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	w.s.mu.Lock()
	rider := w.s.peers[r.id]
	foe := sureMonster(0, 9, 3)
	foe.HP = 1
	rider.p.Party[0] = sureMonster(rider.p.Party[0].ID, 1, 20)
	rider.p.Battle = &game.Battle{Wild: true, Title: "Wild Pogo", Foes: []game.Monster{foe}}
	turn, money, xp := rider.p.Turn, rider.p.Money, rider.p.Party[0].XP
	w.s.mu.Unlock()

	send(t, r.c, game.ActAttack, 0, turn)
	won := next(t, r.c, protocol.State)
	require.Nil(t, won.Player.Battle, "the battle is over on the server at once")
	require.NotNil(t, won.Result)
	kinds := []int{}
	for _, b := range won.Result.Beats {
		kinds = append(kinds, b.Kind)
	}
	assert.Contains(t, kinds, game.BeatXP)
	after := won.Player
	assert.Greater(t, after.Money, money)
	assert.Greater(t, after.Party[0].XP, xp)
	saved := r.saved()
	assert.Equal(t, after.Money, saved.Money, "rewards are saved before the messages are read")
	assert.Equal(t, after.Party[0].XP, saved.Party[0].XP)

	// Pressing on quickly, or a client that replays its last action, changes nothing.
	for range 3 {
		send(t, r.c, game.ActAttack, 0, turn)
		assert.NotEmpty(t, next(t, r.c, protocol.Error).Error)
	}
	send(t, r.c, game.ActResync, 0, 0)
	again := next(t, r.c, protocol.State)
	assert.Nil(t, again.Result)
	assert.Equal(t, after.Money, again.Player.Money)
	assert.Equal(t, after.Party, again.Player.Party)

	// A rider who drops mid-message comes back to the same rewards, not a second result.
	r.c.CloseNow()
	c := w.dial(w.login(ana))
	t.Cleanup(func() { c.CloseNow() })
	back := next(t, c, protocol.State)
	assert.Nil(t, back.Result)
	assert.Nil(t, back.Player.Battle)
	assert.Equal(t, after.Money, back.Player.Money)
	assert.Equal(t, after.Party, back.Player.Party)
	saved = r.saved()
	assert.Equal(t, after.Money, saved.Money)
	assert.Equal(t, after.Party[0].XP, saved.Party[0].XP)
}

// A tonic used on a benched monster mid-battle is saved with that monster's new HP; a
// refused target saves and spends nothing.
func TestBattleTonicOnBenchedMonsterIsSaved(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	w.s.mu.Lock()
	rider := w.s.peers[r.id]
	lead, bench := sureMonster(rider.p.Party[0].ID, 1, 20), sureMonster(rider.p.NextID, 2, 20)
	bench.HP = 5
	foe := game.Monster{Species: 9, Level: 2}
	foe.Heal()
	rider.p.Party = []game.Monster{lead, bench}
	rider.p.NextID++
	rider.p.Battle = &game.Battle{Wild: true, Title: "Wild Pogo", Foes: []game.Monster{foe}}
	turn, tonics := rider.p.Turn, rider.p.Bag[2]
	w.s.mu.Unlock()

	send(t, r.c, game.ActItem, game.ItemTarget(2, lead.ID), turn)
	assert.Equal(t, "A tonic needs an injured, conscious monster.", next(t, r.c, protocol.Error).Error)
	send(t, r.c, game.ActItem, game.ItemTarget(2, 999), turn)
	assert.Equal(t, "That monster isn't in your Party.", next(t, r.c, protocol.Error).Error)
	send(t, r.c, game.ActResync, 0, 0)
	same := next(t, r.c, protocol.State).Player
	assert.Equal(t, turn, same.Turn)
	assert.Equal(t, tonics, same.Bag[2])

	send(t, r.c, game.ActItem, game.ItemTarget(2, bench.ID), turn)
	healed := next(t, r.c, protocol.State)
	require.NotNil(t, healed.Player.Battle)
	assert.Equal(t, 35, healed.Player.Party[1].HP)
	assert.Equal(t, 0, healed.Player.Battle.Active)
	assert.Equal(t, tonics-1, healed.Player.Bag[2])
	assert.Equal(t, turn+1, healed.Player.Turn)
	saved := r.saved()
	assert.Equal(t, 35, saved.Party[1].HP, "the benched monster's HP is saved")
	assert.Equal(t, tonics-1, saved.Bag[2])
}

// A Buff Tonic used from the Party outside battle fully heals and is saved; a full-HP
// target spends nothing.
func TestBuffTonicOutsideBattleIsSaved(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	w.s.mu.Lock()
	rider := w.s.peers[r.id]
	lead := sureMonster(rider.p.Party[0].ID, 1, 20)
	rider.p.Party = []game.Monster{lead}
	rider.p.Bag[3] = 2
	turn := rider.p.Turn
	w.s.mu.Unlock()

	send(t, r.c, game.ActItem, game.ItemTarget(3, lead.ID), turn)
	assert.Equal(t, "A tonic needs an injured, conscious party monster.", next(t, r.c, protocol.Error).Error)
	w.s.mu.Lock()
	rider.p.Party[0].HP = 1
	w.s.mu.Unlock()
	send(t, r.c, game.ActItem, game.ItemTarget(3, lead.ID), turn)
	healed := next(t, r.c, protocol.State)
	require.NotNil(t, healed.Result)
	assert.Equal(t, "Used a Buff Tonic.", healed.Result.Text)
	assert.Equal(t, lead.MaxHP(), healed.Player.Party[0].HP)
	assert.Equal(t, 1, healed.Player.Bag[3])
	saved := r.saved()
	assert.Equal(t, lead.MaxHP(), saved.Party[0].HP)
	assert.Equal(t, 1, saved.Bag[3])
}

// A Cordial used outside battle revives a fainted Party monster to half its max HP and is
// saved; a conscious target spends nothing.
func TestCordialOutsideBattleIsSaved(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	w.s.mu.Lock()
	rider := w.s.peers[r.id]
	lead := sureMonster(rider.p.Party[0].ID, 1, 20)
	bench := sureMonster(rider.p.NextID, 2, 21)
	bench.HP = 0
	rider.p.Party = []game.Monster{lead, bench}
	rider.p.NextID++
	rider.p.Bag[4] = 2
	turn := rider.p.Turn
	w.s.mu.Unlock()

	send(t, r.c, game.ActItem, game.ItemTarget(4, lead.ID), turn)
	assert.Equal(t, "A Cordial needs a fainted party monster.", next(t, r.c, protocol.Error).Error)
	send(t, r.c, game.ActItem, game.ItemTarget(4, bench.ID), turn)
	revived := next(t, r.c, protocol.State)
	require.NotNil(t, revived.Result)
	assert.Equal(t, "Used a Cordial.", revived.Result.Text)
	assert.Equal(t, game.ReviveHP(bench), revived.Player.Party[1].HP)
	assert.Equal(t, 1, revived.Player.Bag[4])
	saved := r.saved()
	assert.Equal(t, bench.MaxHP()/2, saved.Party[1].HP)
	assert.Equal(t, 1, saved.Bag[4])
}
