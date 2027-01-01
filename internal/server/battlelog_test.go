package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// battleLogs returns the battle_started or battle_ended events without their battle ID
// and duration, after checking both are present, and the IDs in order.
func battleLogs(t *testing.T, w *world, msg string) ([]map[string]any, []string) {
	t.Helper()
	var ids []string
	events := w.logs.logged(t, msg)
	for _, e := range events {
		id, ok := e["battle_id"].(string)
		require.True(t, ok, e)
		require.NotEmpty(t, id)
		ids = append(ids, id)
		delete(e, "battle_id")
		if msg == "battle_ended" {
			ms, ok := e["duration_ms"].(float64)
			require.True(t, ok, e)
			assert.GreaterOrEqual(t, ms, 0.0)
			delete(e, "duration_ms")
		}
	}
	return events, ids
}

// lastBattle returns the latest battle_started or battle_ended event and its battle ID.
func lastBattle(t *testing.T, w *world, msg string) (map[string]any, string) {
	t.Helper()
	events, ids := battleLogs(t, w, msg)
	require.NotEmpty(t, events, msg)
	return events[len(events)-1], ids[len(ids)-1]
}

// requireOneEach checks that every battle each rider took part in started and ended once.
func requireOneEach(t *testing.T, w *world) {
	t.Helper()
	type side struct {
		battle string
		player float64
	}
	counts := map[side][2]int{}
	for i, msg := range []string{"battle_started", "battle_ended"} {
		events, ids := battleLogs(t, w, msg)
		for j, e := range events {
			k := side{ids[j], e["player_id"].(float64)}
			n := counts[k]
			n[i]++
			counts[k] = n
		}
	}
	require.NotEmpty(t, counts)
	for k, n := range counts {
		assert.Equal(t, [2]int{1, 1}, n, "battle %s of player %v", k.battle, k.player)
	}
}

// waitNPCBattles waits for the scraped NPC battle gauge.
func (w *world) waitNPCBattles(want float64) {
	w.t.Helper()
	require.EventuallyWithT(w.t, func(c *assert.CollectT) {
		assert.Equal(c, want, gauge(w.t, w.scrape(), "lowtide_npc_battles_in_progress"))
	}, 3*time.Second, 10*time.Millisecond)
}

func withResult(start map[string]any, result string, extra ...any) map[string]any {
	e := map[string]any{}
	for k, v := range start {
		e[k] = v
	}
	e["msg"], e["result"] = "battle_ended", result
	for i := 0; i < len(extra); i += 2 {
		e[extra[i].(string)] = extra[i+1]
	}
	return e
}

func TestNPCBattleLifecycleLogsAndGauge(t *testing.T) {
	w := newWorld(t)
	a := newChallenger(t, w, ana)
	session := w.guest()
	g := &challenger{t, w, w.dial(session), 0}
	t.Cleanup(func() { g.c.CloseNow() })
	next(t, g.c, protocol.State)
	send(t, g.c, game.ActStarter, 0, 0)
	g.id = next(t, g.c, protocol.State).Player.ID
	w.waitNPCBattles(0)

	// A wild battle won.
	turn := a.wildBattle()
	w.waitNPCBattles(1)
	start, id := lastBattle(t, w, "battle_started")
	assert.Equal(t, event(t, "battle_started", "player_id", a.id, "account", "discord", "player_name", "Ana Lopez",
		"map_id", 0, "map_name", game.World[0].Name, "opponent_kind", "npc", "opponent_type", "wild", "opponent_id", 9,
		"opponent_name", "Wild Pogo", "resumed", false), start)
	send(t, a.c, game.ActAttack, 0, turn)
	require.Nil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitNPCBattles(0)
	end, endID := lastBattle(t, w, "battle_ended")
	assert.Equal(t, id, endID)
	assert.Equal(t, withResult(start, "victory"), end)

	// A guest's trainer battle lost.
	dale := game.World[1].NPCs[0]
	g.place(below(1, dale), [7]bool{})
	offer := g.talk().Offer
	require.NotNil(t, offer)
	send(t, g.c, game.ActBattle, offer.Arg(), g.saved().Turn)
	p := next(t, g.c, protocol.State).Player
	require.NotNil(t, p.Battle)
	w.waitNPCBattles(1)
	start, id = lastBattle(t, w, "battle_started")
	assert.Equal(t, event(t, "battle_started", "player_id", g.id, "account", "guest", "player_name", game.GuestName(g.id),
		"map_id", 1, "map_name", game.World[1].Name, "opponent_kind", "npc", "opponent_type", "trainer",
		"opponent_id", game.Trainers[1][0].ID, "opponent_name", "Dale", "resumed", false), start)
	for range 50 {
		w.s.mu.Lock()
		rider := w.s.peers[g.id]
		rider.p.Party[0] = sureMonster(rider.p.Party[0].ID, rider.p.Party[0].Species, 1)
		rider.p.Party[0].HP = 1
		w.s.mu.Unlock()
		send(t, g.c, game.ActAttack, 0, p.Turn)
		m := next(t, g.c, protocol.State)
		p = m.Player
		if p.Battle == nil {
			require.Equal(t, game.OutcomeDefeat, m.Result.Outcome)
			break
		}
	}
	require.Nil(t, p.Battle, "Dale wins")
	w.waitNPCBattles(0)
	end, endID = lastBattle(t, w, "battle_ended")
	assert.Equal(t, id, endID)
	assert.Equal(t, withResult(start, "defeat"), end)

	// Running from a wild battle forfeits it.
	g.place(game.Start, [7]bool{})
	turn = g.wildBattle()
	w.waitNPCBattles(1)
	start, id = lastBattle(t, w, "battle_started")
	send(t, g.c, game.ActFlee, 0, turn)
	require.Nil(t, next(t, g.c, protocol.State).Player.Battle)
	w.waitNPCBattles(0)
	end, endID = lastBattle(t, w, "battle_ended")
	assert.Equal(t, id, endID)
	assert.Equal(t, withResult(start, "forfeit"), end)

	// A battle cleared outside the rules is logged as an error.
	g.wildBattle()
	w.waitNPCBattles(1)
	start, id = lastBattle(t, w, "battle_started")
	w.s.mu.Lock()
	w.s.peers[g.id].p.Battle = nil
	w.s.mu.Unlock()
	send(t, g.c, game.ActResync, 0, 0)
	next(t, g.c, protocol.State)
	w.waitNPCBattles(0)
	end, endID = lastBattle(t, w, "battle_ended")
	assert.Equal(t, id, endID)
	assert.Equal(t, withResult(start, "error"), end)

	// A replacing connection carries the battle on without ending it.
	turn = a.wildBattle()
	w.waitNPCBattles(1)
	_, id = lastBattle(t, w, "battle_started")
	old := a.c
	a.c = w.dial(w.login(ana))
	t.Cleanup(func() { a.c.CloseNow() })
	next(t, old, protocol.Replaced)
	require.NotNil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitNPCBattles(1)
	_, latest := lastBattle(t, w, "battle_started")
	assert.Equal(t, id, latest, "no new battle starts")
	_, endID = lastBattle(t, w, "battle_ended")
	assert.NotEqual(t, id, endID, "the battle hasn't ended")

	// Disconnecting ends it; reconnecting resumes the saved battle as a new one.
	a.c.CloseNow()
	w.waitNPCBattles(0)
	require.EventuallyWithT(t, func(c *assert.CollectT) {
		_, ids := battleLogs(t, w, "battle_ended")
		assert.Equal(c, id, ids[len(ids)-1])
	}, 3*time.Second, 10*time.Millisecond)
	end, _ = lastBattle(t, w, "battle_ended")
	assert.Equal(t, "disconnect", end["result"])
	a.c = w.dial(w.login(ana))
	require.NotNil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitNPCBattles(1)
	start, resumed := lastBattle(t, w, "battle_started")
	assert.NotEqual(t, id, resumed)
	assert.Equal(t, true, start["resumed"])
	send(t, a.c, game.ActAttack, 0, turn)
	require.Nil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitNPCBattles(0)
	end, endID = lastBattle(t, w, "battle_ended")
	assert.Equal(t, resumed, endID)
	assert.Equal(t, withResult(start, "victory"), end)

	// Ending a battle again changes nothing, and the gauge never goes below zero.
	w.s.mu.Lock()
	rider := w.s.peers[a.id]
	rider.run = w.s.startBattle(rider, "twice", true, time.Now())
	run := rider.run
	w.s.endBattle(rider, resultCancelled, time.Now())
	run.end(w.s, resultError, time.Now())
	w.s.endBattle(rider, resultError, time.Now())
	w.s.mu.Unlock()
	w.waitNPCBattles(0)
	assert.Zero(t, w.s.battles.Load())
	twice := 0
	for _, e := range w.logs.logged(t, "battle_ended") {
		if e["battle_id"] == "twice" {
			twice++
		}
	}
	assert.Equal(t, 1, twice)

	// Shutting down cancels battles in progress.
	a.wildBattle()
	w.waitNPCBattles(1)
	_, id = lastBattle(t, w, "battle_started")
	w.stop()
	assert.Zero(t, w.s.npcBattles.Load())
	end, endID = lastBattle(t, w, "battle_ended")
	assert.Equal(t, id, endID)
	assert.Equal(t, "cancelled", end["result"])
	requireOneEach(t, w)
	for _, msg := range []string{"battle_started", "battle_ended"} {
		for _, e := range w.logs.logged(t, msg) {
			assert.NotContains(t, e, "ip", "battle events never carry addresses")
		}
	}
}

func TestDuelBattleLifecycleLogs(t *testing.T) {
	w := newWorld(t)
	d := newDuelists(t, w)
	names := [2]string{"Ana Lopez", "ben"}
	party := func() [2][]game.Monster {
		return [2][]game.Monster{{sureMonster(1, 1, 50)}, {sureMonster(1, 2, 50)}}
	}
	// ended checks the two battle_ended lines of the latest duel: results by side.
	ended := func(results [2]string, duelResults [2]string) {
		t.Helper()
		starts, startIDs := battleLogs(t, w, "battle_started")
		var ends []map[string]any
		var endIDs []string
		require.EventuallyWithT(t, func(c *assert.CollectT) {
			ends, endIDs = battleLogs(t, w, "battle_ended")
			assert.GreaterOrEqual(c, len(ends), 2)
			if len(ends) >= 2 {
				assert.Equal(c, endIDs[len(endIDs)-1], startIDs[len(startIDs)-1])
				assert.Equal(c, endIDs[len(endIDs)-2], startIDs[len(startIDs)-1])
			}
		}, 3*time.Second, 10*time.Millisecond)
		for i := range 2 {
			start := starts[len(starts)-2+i]
			end := ends[len(ends)-2+i]
			side := 0
			if start["player_id"] == float64(d.ids[1]) {
				side = 1
			}
			extra := []any{}
			if duelResults[side] != "" {
				extra = append(extra, "duel_result", duelResults[side])
			}
			assert.Equal(t, withResult(start, results[side], extra...), end)
		}
	}

	d.start(t, party())
	starts, ids := battleLogs(t, w, "battle_started")
	require.Len(t, starts, 2, "one start for each rider")
	assert.Equal(t, ids[0], ids[1], "both riders share the battle ID")
	w.s.mu.Lock()
	assert.Equal(t, w.s.duels[d.ids[0]].key, ids[0])
	w.s.mu.Unlock()
	for i, id := range d.ids {
		other := 1 - i
		assert.Contains(t, starts, event(t, "battle_started", "player_id", id, "account", "discord", "player_name", names[i],
			"map_id", 0, "map_name", game.World[0].Name, "opponent_kind", "player", "opponent_type", "duel",
			"opponent_id", d.ids[other], "opponent_name", names[other], "duel_id", d.match))
	}
	w.waitGauges(2, 1)
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_npc_battles_in_progress"), "duels aren't NPC battles")

	// A knockout: victory and defeat.
	d.setHP(0, 999)
	d.setHP(1, 1)
	for _, m := range d.round(t) {
		require.NotNil(t, m.Result.Duel)
	}
	ended([2]string{"victory", "defeat"}, [2]string{"won", "lost"})

	// Ben forfeits.
	d.start(t, party())
	d.act(t, 1, game.ActFlee, 0)
	d.state(t, 0)
	d.state(t, 1)
	ended([2]string{"forfeit", "forfeit"}, [2]string{"won", "lost"})

	// Ana's turn timer runs out while Ben waits.
	d.start(t, party())
	d.act(t, 1, game.ActAttack, 0)
	d.state(t, 1)
	w.s.mu.Lock()
	w.s.duels[d.ids[0]].deadline = time.Now().Add(-time.Second)
	w.s.mu.Unlock()
	d.state(t, 0)
	d.state(t, 1)
	ended([2]string{"timeout", "timeout"}, [2]string{"lost", "won"})

	// Ben never comes back.
	d.start(t, party())
	d.conns[1].CloseNow()
	assert.True(t, d.state(t, 0).Player.Battle.OpponentAway)
	w.s.mu.Lock()
	m := w.s.duels[d.ids[0]]
	m.grace[m.side(d.ids[1])] = 0
	w.s.mu.Unlock()
	require.NotNil(t, d.state(t, 0).Result.Duel)
	ended([2]string{"disconnect", "disconnect"}, [2]string{"won", "lost"})

	// A duel in progress at shutdown is cancelled.
	d.conns[1] = w.dial(w.login(ben))
	next(t, d.conns[1], protocol.State)
	d.start(t, party())
	w.stop()
	ended([2]string{"cancelled", "cancelled"}, [2]string{})
	assert.Zero(t, w.s.npcBattles.Load())
	requireOneEach(t, w)
}
