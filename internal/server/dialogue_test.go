package server

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// NPC lines and refusals reach the client with the NPC's name; system messages have none.
func TestDialogueCarriesTheSpeaker(t *testing.T) {
	w := newWorld(t)
	c := w.dial(w.login(ana))
	defer c.CloseNow()
	next(t, c, protocol.State)
	send(t, c, game.ActStarter, 0, 0)
	p := next(t, c, protocol.State).Player

	face := func(m int, npc game.NPC) {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		rider := w.s.peers[p.ID]
		rider.p.Pos = game.World[m].ServiceFront(m, npc)
		rider.p.Dir = 3
		rider.p.Badges[1] = true
	}
	face(8, game.World[8].NPCs[1])
	send(t, c, game.ActTalk, 0, 0)
	refusal := next(t, c, protocol.State).Result
	require.NotNil(t, refusal)
	require.NotNil(t, refusal.Offer)
	assert.Equal(t, "Gardener Lee", refusal.Speaker)
	assert.Contains(t, refusal.Text, "Rematches unlock after completing the gym campaign.")
	assert.Contains(t, refusal.Text, "Gym record:")
	send(t, c, game.ActBattle, refusal.Offer.Arg(), 0)
	refused := next(t, c, protocol.Error)
	assert.Equal(t, "Gardener Lee", refused.Speaker)
	assert.Equal(t, refusal.Text, refused.Error)

	clinic := game.RoomOf(2, "clinic")
	face(clinic, game.World[clinic].NPCs[0])
	send(t, c, game.ActTalk, 0, 0)
	healed := next(t, c, protocol.State).Result
	require.NotNil(t, healed)
	assert.Equal(t, "Nurse Coral", healed.Speaker)

	send(t, c, game.ActChallenge, int(p.ID), 0)
	system := next(t, c, protocol.Error)
	assert.NotEmpty(t, system.Error)
	assert.Empty(t, system.Speaker)
}
