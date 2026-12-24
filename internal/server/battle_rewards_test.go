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
