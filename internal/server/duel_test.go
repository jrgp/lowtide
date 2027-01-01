package server

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestAuthenticatedDuel(t *testing.T) {
	w := newWorld(t)
	aCookie, bCookie := w.login(ana), w.login(ben)
	a, b := w.dial(aCookie), w.dial(bCookie)
	defer a.CloseNow()
	defer b.CloseNow()
	for _, c := range []*websocket.Conn{a, b} {
		next(t, c, protocol.State)
		send(t, c, game.ActStarter, 0, 0)
	}
	pa, pb := next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	w.s.mu.Lock()
	rider := w.s.peers[pa.ID]
	rider.p.Party[0].HP--
	rider.p.Party[0].PP[0]--
	rider.dirty = true
	original := rider.p.Party[0]
	w.s.mu.Unlock()

	send(t, a, game.ActOnline, 0, 0)
	list := next(t, a, protocol.OnlineList).Riders
	require.Len(t, list, 2)
	assert.Equal(t, pa.Name, list[0].Name)
	send(t, a, game.ActTalk, 0, 0)
	near := next(t, a, protocol.Interaction).Profile
	require.NotNil(t, near)
	assert.Equal(t, pb.ID, near.ID)

	send(t, a, game.ActChallenge, int(pa.ID), 0)
	assert.NotEmpty(t, next(t, a, protocol.Error).Error)
	send(t, a, game.ActChallenge, int(pb.ID), 0)
	outgoing, incoming := next(t, a, protocol.Invite).Challenge, next(t, b, protocol.Invite).Challenge
	require.NotNil(t, outgoing)
	require.NotNil(t, incoming)
	assert.True(t, outgoing.Outgoing)
	assert.False(t, incoming.Outgoing)
	assert.Equal(t, outgoing.ID, incoming.ID)
	send(t, b, game.ActAccept, int(pa.ID), incoming.ID+1)
	assert.NotEmpty(t, next(t, b, protocol.Error).Error)
	send(t, b, game.ActAccept, int(pa.ID), incoming.ID)
	paD, pbD := next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	require.NotNil(t, paD.Battle)
	require.NotNil(t, pbD.Battle)
	id := paD.Battle.MatchID
	assert.Equal(t, pbD.Battle.MatchID, id)
	assert.Equal(t, original, paD.Party[0])

	sendDuel(t, a, game.ActAttack, 0, paD.Turn, id+1)
	assert.NotEmpty(t, next(t, a, protocol.Error).Error)
	sendDuel(t, a, game.ActAttack, 0, paD.Turn, id)
	waiting := next(t, a, protocol.State).Player
	assert.True(t, waiting.Battle.Waiting)
	assert.Equal(t, original, waiting.Party[0], "no move resolved or PP spent yet")
	send(t, b, game.ActResync, 0, 0)
	hidden := next(t, b, protocol.State).Player
	assert.False(t, hidden.Battle.Waiting)
	assert.Equal(t, pbD.Battle.Log, hidden.Battle.Log)
	sendDuel(t, a, game.ActAttack, 0, paD.Turn, id)
	assert.NotEmpty(t, next(t, a, protocol.Error).Error)

	a.CloseNow()
	away := next(t, b, protocol.State).Player
	assert.True(t, away.Battle.OpponentAway)
	sendDuel(t, b, game.ActAttack, 0, pbD.Turn, id)
	assert.Contains(t, next(t, b, protocol.Error).Error, "reconnect")
	back := w.dial(aCookie)
	defer back.CloseNow()
	recovered := next(t, back, protocol.State).Player
	assert.Equal(t, id, recovered.Battle.MatchID)
	assert.True(t, recovered.Battle.Waiting, "the submitted move survives reconnect")
	assert.False(t, next(t, b, protocol.State).Player.Battle.OpponentAway)
	sendDuel(t, b, game.ActAttack, 0, pbD.Turn, id)
	roundA, roundB := next(t, back, protocol.State), next(t, b, protocol.State)
	require.NotNil(t, roundA.Result)
	require.NotNil(t, roundB.Result)
	require.NotEmpty(t, roundA.Result.Beats)
	assert.Len(t, roundB.Result.Beats, len(roundA.Result.Beats))
	assert.Equal(t, 1-roundA.Result.Beats[0].Side, roundB.Result.Beats[0].Side)
	w.s.mu.Lock()
	m := w.s.peers[pa.ID].game
	require.NotNil(t, m)
	m.duel.Parties[m.side(pa.ID)][0].HP = 1
	w.s.mu.Unlock()
	send(t, back, game.ActResync, 0, 0)
	live := next(t, back, protocol.State).Player
	assert.Equal(t, 1, live.Party[0].HP, "the switch list reads the duel's live party")
	w.s.mu.Lock()
	assert.Equal(t, original, w.s.peers[pa.ID].p.Party[0], "the saved party is untouched")
	w.s.mu.Unlock()

	newDevice := w.dial(aCookie)
	defer newDevice.CloseNow()
	next(t, back, protocol.Replaced)
	resumed := next(t, newDevice, protocol.State).Player
	assert.Equal(t, id, resumed.Battle.MatchID)
	assert.Equal(t, roundA.Player.Turn, resumed.Turn)
	assert.True(t, next(t, b, protocol.State).Player.Battle.OpponentAway)
	assert.False(t, next(t, b, protocol.State).Player.Battle.OpponentAway)
	sendDuel(t, newDevice, game.ActFlee, 0, paD.Turn, id)
	assert.NotEmpty(t, next(t, newDevice, protocol.Error).Error)
	sendDuel(t, newDevice, game.ActFlee, 0, resumed.Turn, id)
	finalA, finalB := next(t, newDevice, protocol.State).Player, next(t, b, protocol.State).Player
	assert.Nil(t, finalA.Battle)
	assert.Nil(t, finalB.Battle)
	assert.Equal(t, []game.Monster{original}, finalA.Party)
	assert.Equal(t, pb.Party, finalB.Party)
	assert.Equal(t, pa.Pos, finalA.Pos)
	assert.Equal(t, pb.Pos, finalB.Pos)
	assert.Equal(t, pa.Bag, finalA.Bag)
	recordA, err := w.db.Record(pa.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, [3]int{0, 1, 0}, [3]int{recordA.Wins, recordA.Losses, recordA.Draws})
	recordB, err := w.db.Record(pb.ID, pa.ID)
	require.NoError(t, err)
	assert.Equal(t, [3]int{1, 0, 0}, [3]int{recordB.Wins, recordB.Losses, recordB.Draws})
	sendDuel(t, newDevice, game.ActFlee, 0, resumed.Turn, id)
	assert.NotEmpty(t, next(t, newDevice, protocol.Error).Error)
	saved, err := w.db.Load(pa.ID)
	require.NoError(t, err)
	assert.Equal(t, finalA.Party, saved.Party)
	send(t, b, game.ActProfile, int(pa.ID), 0)
	profile := next(t, b, protocol.TrainerProfile).Profile
	require.NotNil(t, profile)
	assert.Equal(t, game.DuelRecord{Losses: 1}, profile.Record, "only public totals")
	require.NotNil(t, profile.Rivalry)
	assert.Equal(t, 1, profile.Rivalry.Wins, "Ben's own record against Ana")
	assert.Equal(t, 1, profile.Caught)
}

func sendDuel(t *testing.T, c *websocket.Conn, op, arg, turn, id int) {
	t.Helper()
	raw, err := protocol.Encode(protocol.Intent{Op: op, Arg: arg, Turn: turn, Match: id})
	require.NoError(t, err)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	require.NoError(t, c.Write(ctx, websocket.MessageBinary, raw))
}

func TestInvitationAndDuelDeadlines(t *testing.T) {
	w := newWorld(t)
	a, b := w.dial(w.login(ana)), w.dial(w.login(ben))
	defer a.CloseNow()
	defer b.CloseNow()
	for _, c := range []*websocket.Conn{a, b} {
		next(t, c, protocol.State)
		send(t, c, game.ActStarter, 0, 0)
	}
	pa, pb := next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	invite := func() int {
		w.s.mu.Lock()
		w.s.peers[pa.ID].nextInvite = time.Time{}
		w.s.peers[pb.ID].inviteAfter = time.Time{}
		w.s.mu.Unlock()
		send(t, a, game.ActChallenge, int(pb.ID), 0)
		offer := next(t, b, protocol.Invite).Challenge
		require.NotNil(t, offer)
		return offer.ID
	}
	id := invite()
	send(t, b, game.ActDecline, int(pa.ID), id)
	assert.Equal(t, "Challenge declined.", next(t, b, protocol.Invite).Error)
	id = invite()
	send(t, a, game.ActCancelInvite, int(pb.ID), id)
	assert.Equal(t, "Challenge canceled.", next(t, b, protocol.Invite).Error)
	id = invite()
	w.s.mu.Lock()
	w.s.peers[pb.ID].invite.until = time.Now().Add(-time.Second)
	w.s.mu.Unlock()
	assert.NotEmpty(t, next(t, b, protocol.Invite).Error)
	send(t, b, game.ActAccept, int(pa.ID), id)
	assert.NotEmpty(t, next(t, b, protocol.Error).Error)
	id = invite()
	send(t, b, game.ActAccept, int(pa.ID), id)
	pa, pb = next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	sendDuel(t, a, game.ActAttack, 0, pa.Turn, id)
	assert.True(t, next(t, a, protocol.State).Player.Battle.Waiting)
	w.s.mu.Lock()
	w.s.duels[pa.ID].deadline = time.Now().Add(-time.Second)
	w.s.mu.Unlock()
	first := next(t, a, protocol.State)
	assert.Equal(t, game.DuelWon, first.Result.Duel.Result)
	assert.Equal(t, 1, first.Player.DuelWins, "the win counts toward the rider's progress at once")
	timedOut := next(t, b, protocol.State).Result.Duel
	assert.Equal(t, game.DuelLost, timedOut.Result)
	assert.Equal(t, game.EndTimeout, timedOut.Reason)
	id = invite()
	send(t, b, game.ActAccept, int(pa.ID), id)
	next(t, a, protocol.State)
	next(t, b, protocol.State)
	b.CloseNow()
	assert.True(t, next(t, a, protocol.State).Player.Battle.OpponentAway)
	w.s.mu.Lock()
	m := w.s.duels[pa.ID]
	m.grace[m.side(pb.ID)] = 0
	w.s.mu.Unlock()
	last := next(t, a, protocol.State)
	won := last.Result.Duel
	assert.Equal(t, 2, last.Player.DuelWins)
	assert.Equal(t, game.EndDisconnect, won.Reason)
	assert.Equal(t, game.DuelRecord{Wins: 2, Opponents: 1, Streak: 2, BestStreak: 2, First: won.Rivalry.First,
		Last: won.Rivalry.Last, Recent: []int{1, 1}}, *won.Rivalry)
	assert.Equal(t, 2, won.Lifetime.Wins)
	history, _, err := w.db.History(pb.ID, 0, nil, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 2, "the absent rider's loss is recorded too")
	assert.Equal(t, []string{game.EndDisconnect, game.EndTimeout}, []string{history[0].Reason, history[1].Reason})
	// Wins come from the duel history, which reconnecting riders read again.
	a.CloseNow()
	again := w.dial(w.login(ana))
	defer again.CloseNow()
	assert.Equal(t, 2, next(t, again, protocol.State).Player.DuelWins)
}

func TestWorldInterestTracksMapAndRidersDoNotBlock(t *testing.T) {
	w := newWorld(t)
	a, b := w.dial(w.login(ana)), w.dial(w.login(ben))
	defer a.CloseNow()
	defer b.CloseNow()
	for _, c := range []*websocket.Conn{a, b} {
		next(t, c, protocol.State)
		send(t, c, game.ActStarter, 0, 0)
	}
	pa, pb := next(t, a, protocol.State).Player, next(t, b, protocol.State).Player
	send(t, a, game.ActMove, 2, 0)
	want := game.Pos{Map: 0, X: game.Start.X + 1, Y: game.Start.Y}
	for m := next(t, a, protocol.World); *m.Pos != want; m = next(t, a, protocol.World) {
	}
	send(t, b, game.ActMove, 2, 0)
	for m := next(t, b, protocol.World); *m.Pos != want; m = next(t, b, protocol.World) {
	}
	w.s.mu.Lock()
	w.s.peers[pa.ID].p.Pos = game.Pos{Map: 0, X: 30, Y: 12}
	w.s.mu.Unlock()
	for {
		m := next(t, b, protocol.World)
		if len(m.Steps) == 1 && m.Steps[0].ID == pa.ID && m.Steps[0].X == 30 {
			break // Far away on the same map is still in view.
		}
	}
	send(t, a, game.ActMove, 2, 0)
	for m := next(t, a, protocol.World); ; m = next(t, a, protocol.World) {
		if m.Pos.Map == 14 {
			assert.True(t, m.Reset)
			assert.Empty(t, m.Nearby)
			break
		}
	}
	for m := next(t, b, protocol.World); ; m = next(t, b, protocol.World) {
		if len(m.Left) > 0 {
			assert.Equal(t, []int64{pa.ID}, m.Left)
			break
		}
	}
	send(t, a, game.ActInteract, int(pb.ID), 0)
	assert.Contains(t, next(t, a, protocol.Error).Error, "isn't nearby")
	send(t, a, game.ActChallenge, int(pb.ID), 0)
	assert.Contains(t, next(t, a, protocol.Error).Error, "isn't nearby")
}
