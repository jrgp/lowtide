package server

import (
	"math"
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// duelists are two signed-in riders with chosen parties; the session cookies let tests reconnect.
type duelists struct {
	w     *world
	conns [2]*websocket.Conn
	ids   [2]int64
	turns [2]int
	match int
}

func newDuelists(t *testing.T, w *world) *duelists {
	t.Helper()
	d := &duelists{w: w}
	for i, u := range []discordUser{ana, ben} {
		d.conns[i] = w.dial(w.login(u))
		t.Cleanup(func() { d.conns[i].CloseNow() })
		next(t, d.conns[i], protocol.State)
		send(t, d.conns[i], game.ActStarter, 0, 0)
		d.ids[i] = next(t, d.conns[i], protocol.State).Player.ID
	}
	return d
}

func sureMonster(id, species, level int) game.Monster {
	m := game.Monster{ID: id, Species: species, Level: level, Learned: [4]int{1}}
	m.Heal()
	return m
}

// start replaces both parties and begins a duel.
func (d *duelists) start(t *testing.T, parties [2][]game.Monster) {
	t.Helper()
	d.w.s.mu.Lock()
	for i, id := range d.ids {
		c := d.w.s.peers[id]
		c.p.Party, c.p.NextID, c.dirty = parties[i], 10, true
		c.nextInvite, c.inviteAfter = time.Time{}, time.Time{}
	}
	d.w.s.mu.Unlock()
	send(t, d.conns[0], game.ActChallenge, int(d.ids[1]), 0)
	offer := next(t, d.conns[1], protocol.Invite).Challenge
	require.NotNil(t, offer)
	next(t, d.conns[0], protocol.Invite)
	send(t, d.conns[1], game.ActAccept, int(d.ids[0]), offer.ID)
	for i := range 2 {
		p := next(t, d.conns[i], protocol.State).Player
		require.NotNil(t, p.Battle)
		require.Equal(t, parties[i], p.Party)
		d.turns[i], d.match = p.Turn, p.Battle.MatchID
	}
}

// act sends side's duel action.
func (d *duelists) act(t *testing.T, side, op, arg int) {
	t.Helper()
	sendDuel(t, d.conns[side], op, arg, d.turns[side], d.match)
}

// state reads side's next state and tracks its turn.
func (d *duelists) state(t *testing.T, side int) protocol.Message {
	t.Helper()
	m := next(t, d.conns[side], protocol.State)
	d.turns[side] = m.Player.Turn
	return m
}

// round has both sides attack and returns both resulting states.
func (d *duelists) round(t *testing.T) [2]protocol.Message {
	t.Helper()
	d.act(t, 0, game.ActAttack, 0)
	d.state(t, 0) // Waiting for the other side.
	d.act(t, 1, game.ActAttack, 0)
	return [2]protocol.Message{d.state(t, 0), d.state(t, 1)}
}

// setHP changes the HP of side's active duel monster; the real party is untouched.
func (d *duelists) setHP(side, hp int) {
	d.w.s.mu.Lock()
	m := d.w.s.duels[d.ids[side]]
	i := m.side(d.ids[side])
	m.duel.Parties[i][m.duel.Active[i]].HP = hp
	d.w.s.mu.Unlock()
}

func duelXP(level int) int {
	return int(math.Round(float64(game.DefeatXP(game.Monster{Level: level})) * DefaultPvPXPMultiplier))
}

func TestDuelXPSettlesOnceAndPersists(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	d := newDuelists(t, w)
	// Ana's weak lead falls to Ben's faster lead, then her level-50 reserve wins.
	weak, strong := sureMonster(1, 0, 2), sureMonster(2, 1, 50)
	weak.HP = 1
	rival := sureMonster(1, 2, 49)
	rival.XP = rival.NextXP() - 1
	d.start(t, [2][]game.Monster{{weak, strong}, {rival}})

	d.round(t)
	d.act(t, 0, game.ActSwitch, strong.ID)
	d.state(t, 0)
	d.state(t, 1)

	// Ben reconnects mid-duel; the XP his lead already earned is kept.
	d.conns[1].CloseNow()
	assert.True(t, d.state(t, 0).Player.Battle.OpponentAway)
	d.conns[1] = w.dial(w.login(ben))
	require.NotNil(t, d.state(t, 1).Player.Battle)
	assert.False(t, d.state(t, 0).Player.Battle.OpponentAway)

	d.setHP(0, 999)
	d.setHP(1, 1)
	final := d.round(t)
	for _, m := range final {
		require.Nil(t, m.Player.Battle)
		require.NotNil(t, m.Result.Duel)
	}
	won, lost := final[0].Result.Duel, final[1].Result.Duel
	assert.Equal(t, game.DuelWon, won.Result)
	assert.Equal(t, game.DuelLost, lost.Result)
	assert.Equal(t, []game.DuelReward{{Species: 1, XP: duelXP(49), Level: 50, Reached: 50}}, won.Rewards)
	assert.Equal(t, []game.DuelReward{{Species: 2, XP: duelXP(2), Level: 49, Reached: 50}}, lost.Rewards, "the loser's knockout still counts")

	anaParty := final[0].Player.Party
	grown := strong
	grown.XP = duelXP(49)
	assert.Equal(t, []game.Monster{weak, grown}, anaParty, "Ana's party is restored, and her level-50 monster keeps growing")
	benLead := final[1].Player.Party[0]
	assert.Equal(t, 50, benLead.Level)
	assert.Equal(t, benLead.MaxHP(), benLead.HP, "a full-health monster gains its level-up HP")
	assert.Equal(t, rival.PP, benLead.PP, "duel PP use is restored")
	xpBeats := 0
	for _, b := range final[1].Result.Beats {
		if b.Kind == game.BeatXP {
			xpBeats++
			assert.Contains(t, b.Detail, "level 50")
		}
	}
	assert.Equal(t, 1, xpBeats, "the usual XP animation presents the reward")

	// Repeated or stale results change nothing.
	d.act(t, 0, game.ActFlee, 0)
	assert.NotEmpty(t, next(t, d.conns[0], protocol.Error).Error)
	send(t, d.conns[1], game.ActResync, 0, 0)
	assert.Equal(t, final[1].Player.Party, d.state(t, 1).Player.Party)

	w.stop()
	w = startWorld(t, path, discord)
	for i, u := range []discordUser{ana, ben} {
		c := w.dial(w.login(u))
		defer c.CloseNow()
		assert.Equal(t, final[i].Player.Party, next(t, c, protocol.State).Player.Party, "progression survives a restart")
	}
}

func TestDuelXPOnlyForKnockouts(t *testing.T) {
	w := newWorld(t)
	d := newDuelists(t, w)
	weak, strong := sureMonster(1, 0, 2), sureMonster(2, 1, 50)
	weak.HP = 1
	rival := sureMonster(1, 2, 40)
	parties := [2][]game.Monster{{weak, strong}, {rival}}
	gained := func(t *testing.T, side int, before game.Monster) int {
		t.Helper()
		saved, err := w.db.Load(d.ids[side])
		require.NoError(t, err)
		return saved.Party[0].XP - before.XP
	}

	t.Run("forfeit", func(t *testing.T) {
		d.start(t, parties)
		d.round(t)
		d.act(t, 0, game.ActFlee, 0)
		forfeit, winner := d.state(t, 0).Result.Duel, d.state(t, 1).Result.Duel
		assert.Equal(t, game.DuelLost, forfeit.Result)
		assert.Empty(t, forfeit.Rewards, "forfeiting earns nothing for the knockouts it avoided")
		assert.Equal(t, []game.DuelReward{{Species: 2, XP: duelXP(2), Level: 40, Reached: 40}}, winner.Rewards)
		assert.Equal(t, duelXP(2), gained(t, 1, rival))
		assert.Zero(t, gained(t, 0, weak))
	})

	t.Run("disconnect", func(t *testing.T) {
		d.start(t, parties)
		d.round(t)
		d.conns[1].CloseNow()
		d.state(t, 0)
		w.s.mu.Lock()
		m := w.s.duels[d.ids[0]]
		m.grace[m.side(d.ids[1])] = 0
		w.s.mu.Unlock()
		won := d.state(t, 0).Result.Duel
		assert.Equal(t, game.DuelWon, won.Result)
		assert.Empty(t, won.Rewards, "a disconnect is not a knockout")
		assert.Equal(t, duelXP(2), gained(t, 1, rival), "the absent rider keeps the XP it earned")
		d.conns[1] = w.dial(w.login(ben))
		d.state(t, 1)
	})

	t.Run("zero multiplier", func(t *testing.T) {
		w.s.mu.Lock()
		w.s.pvpXP = 0
		w.s.mu.Unlock()
		saved, err := w.db.Load(d.ids[1])
		require.NoError(t, err)
		d.start(t, [2][]game.Monster{parties[0], saved.Party})
		d.round(t)
		d.act(t, 0, game.ActFlee, 0)
		d.state(t, 0)
		assert.Empty(t, d.state(t, 1).Result.Duel.Rewards)
		assert.Zero(t, gained(t, 1, saved.Party[0]))
	})
}

func TestAbsentRiderSeesDuelResultsLater(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	d := newDuelists(t, w)
	weak, strong := sureMonster(1, 0, 2), sureMonster(2, 1, 50)
	weak.HP = 1
	rival := sureMonster(1, 2, 49)
	rival.XP = rival.NextXP() - 1
	d.start(t, [2][]game.Monster{{weak, strong}, {rival}})

	// Ben knocks out Ana's lead, then drops out for good and loses by disconnect.
	d.round(t)
	d.conns[1].CloseNow()
	assert.True(t, d.state(t, 0).Player.Battle.OpponentAway)
	w.s.mu.Lock()
	m := w.s.duels[d.ids[0]]
	m.grace[m.side(d.ids[1])] = 0
	w.s.mu.Unlock()
	won := d.state(t, 0).Result.Duel
	require.NotNil(t, won)
	assert.Equal(t, game.EndDisconnect, won.Reason)

	// The results screen waits in Ben's save, through a restart, until he connects.
	w.stop()
	w = startWorld(t, path, discord)
	ben1 := w.dial(w.login(ben))
	defer ben1.CloseNow()
	first := next(t, ben1, protocol.State)
	require.NotNil(t, first.Result)
	lost := first.Result.Duel
	require.NotNil(t, lost, "the absent rider sees the duel results when they return")
	assert.Equal(t, game.DuelLost, lost.Result)
	assert.Equal(t, game.EndDisconnect, lost.Reason)
	assert.Equal(t, d.ids[0], lost.OpponentID)
	assert.Equal(t, []game.DuelReward{{Species: 2, XP: duelXP(2), Level: 49, Reached: 50}}, lost.Rewards)
	require.NotNil(t, lost.Rivalry)
	assert.Equal(t, 1, lost.Rivalry.Losses)
	assert.Equal(t, -1, lost.Rivalry.Streak)
	require.NotNil(t, lost.Lifetime)
	assert.Equal(t, 1, lost.Lifetime.Losses)
	assert.Equal(t, 50, first.Player.Party[0].Level, "the reward was settled with the record")
	assert.Nil(t, first.Player.Battle)

	// It is shown once, on one device.
	ben1.CloseNow()
	ben2 := w.dial(w.login(ben))
	defer ben2.CloseNow()
	assert.Nil(t, next(t, ben2, protocol.State).Result, "the results screen is not repeated")
	ana2 := w.dial(w.login(ana))
	defer ana2.CloseNow()
	assert.Nil(t, next(t, ana2, protocol.State).Result, "the rider who saw the results live has none waiting")
	history, _, err := w.db.History(d.ids[1], 0, nil, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 1, "the duel is still recorded once")
}

func TestPendingDuelResultIsShownOnReconnectWithoutRestart(t *testing.T) {
	w := newWorld(t)
	d := newDuelists(t, w)
	d.start(t, [2][]game.Monster{{sureMonster(1, 0, 5)}, {sureMonster(1, 2, 5)}})
	d.conns[0].CloseNow()
	d.conns[1].CloseNow()
	w.s.mu.Lock()
	m := w.s.duels[d.ids[0]]
	m.grace = [2]time.Duration{}
	w.s.mu.Unlock()
	require.Eventually(t, func() bool {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		return w.s.duels[d.ids[0]] == nil
	}, 3*time.Second, 10*time.Millisecond)
	for _, u := range []discordUser{ana, ben} {
		c := w.dial(w.login(u))
		defer c.CloseNow()
		msg := next(t, c, protocol.State)
		require.NotNil(t, msg.Result)
		require.NotNil(t, msg.Result.Duel, "both absent riders see the draw")
		assert.Equal(t, game.DuelDrawn, msg.Result.Duel.Result)
		assert.Equal(t, 1, msg.Result.Duel.Rivalry.Draws)
	}
}
