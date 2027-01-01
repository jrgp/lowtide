package server

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// beckonsUntilState resyncs c and returns the NPC emotes that arrive before its state.
func beckonsUntilState(t *testing.T, c *websocket.Conn) []protocol.EmoteBubble {
	t.Helper()
	send(t, c, game.ActResync, 0, 0)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	var seen []protocol.EmoteBubble
	for {
		_, raw, err := c.Read(ctx)
		require.NoError(t, err)
		var m protocol.Message
		require.NoError(t, msgpack.Unmarshal(raw, &m))
		if m.Kind == protocol.State {
			return seen
		}
		if m.NPCEmote != nil {
			assert.Nil(t, m.Emote)
			seen = append(seen, *m.NPCEmote)
		}
	}
}

func TestOpeningTrainerBeckonsRidersNotTalkingOrBattling(t *testing.T) {
	w := newWorld(t)
	a, b := newChallenger(t, w, ana), newChallenger(t, w, ben)
	duel := []protocol.EmoteBubble{{Rider: 4, Emote: 2, Map: 0}}
	// A crowd made in the future: the server's own ticks never find a beckon due, so only
	// the calls here send them.
	at := time.Now().Add(time.Hour)
	beckon := func(after time.Duration) {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		w.s.beckon(at.Add(after))
	}
	w.s.mu.Lock()
	w.s.crowd = game.NewCrowd(at)
	w.s.mu.Unlock()
	beckonsUntilState(t, a.c)
	beckonsUntilState(t, b.c)

	beckon(0)
	assert.Equal(t, duel, beckonsUntilState(t, a.c), "riders at spawn see the opener beckon")
	assert.Equal(t, duel, beckonsUntilState(t, b.c))
	beckon(time.Second)
	assert.Empty(t, beckonsUntilState(t, a.c), "not before the next beat")

	remy := game.World[0].NPCs[4]
	a.place(below(0, remy), [7]bool{})
	beckon(game.BeckonEvery)
	assert.Empty(t, beckonsUntilState(t, a.c), "not while talking to them")
	assert.Equal(t, duel, beckonsUntilState(t, b.c), "but still to everyone else")

	talk := a.talk()
	require.NotNil(t, talk.Offer)
	assert.Equal(t, "Welcome to Lowtide! Want to try a friendly duel?", talk.Text)
	send(t, a.c, game.ActBattle, talk.Offer.Arg(), a.saved().Turn)
	started := next(t, a.c, protocol.State)
	require.NotNil(t, started.Player.Battle)
	require.Len(t, started.Player.Battle.Foes, 1)
	assert.Equal(t, 3, started.Player.Battle.Foes[0].Level)
	w.s.mu.Lock()
	w.s.peers[a.id].p.Dir = game.South
	w.s.mu.Unlock()
	beckon(2 * game.BeckonEvery)
	assert.Empty(t, beckonsUntilState(t, a.c), "not while battling")
	assert.Equal(t, duel, beckonsUntilState(t, b.c))

	for turn := started.Player.Turn; ; {
		w.s.mu.Lock()
		w.s.peers[a.id].p.Battle.Foes[0].HP = 1
		w.s.mu.Unlock()
		send(t, a.c, game.ActAttack, 0, turn)
		m := next(t, a.c, protocol.State)
		if m.Player.Battle == nil {
			break
		}
		turn = m.Player.Turn
	}
	assert.Equal(t, map[int]int{game.Trainers[0][4].ID: 1}, a.saved().TrainerWins)
	beckon(3 * game.BeckonEvery)
	assert.Equal(t, duel, beckonsUntilState(t, a.c), "beckoning resumes after the battle")
	assert.Equal(t, duel, beckonsUntilState(t, b.c), "once per beat")

	a.place(game.Pos{Map: 1, X: 5, Y: 5}, [7]bool{})
	beckon(4 * game.BeckonEvery)
	assert.Empty(t, beckonsUntilState(t, a.c), "not on another map")
	assert.Equal(t, duel, beckonsUntilState(t, b.c))
}

func TestOpeningTrainerBeckonsEveryFourSeconds(t *testing.T) {
	w := newWorld(t)
	r := newChallenger(t, w, ana)
	w.s.mu.Lock()
	w.s.crowd = game.NewCrowd(time.Now())
	w.s.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), 3*game.BeckonEvery)
	defer cancel()
	var times []time.Time
	for len(times) < 2 {
		_, raw, err := r.c.Read(ctx)
		require.NoError(t, err)
		var m protocol.Message
		require.NoError(t, msgpack.Unmarshal(raw, &m))
		if m.NPCEmote != nil {
			assert.Equal(t, protocol.EmoteBubble{Rider: 4, Emote: 2, Map: 0}, *m.NPCEmote)
			times = append(times, time.Now())
		}
	}
	assert.InDelta(t, game.BeckonEvery, times[1].Sub(times[0]), float64(500*time.Millisecond))
}
