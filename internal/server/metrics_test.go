package server

import (
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/VictoriaMetrics/metrics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func (w *world) scrape() string {
	w.t.Helper()
	resp, err := http.Get(w.url + "/metrics")
	require.NoError(w.t, err)
	defer resp.Body.Close()
	require.Equal(w.t, http.StatusOK, resp.StatusCode)
	raw, err := io.ReadAll(resp.Body)
	require.NoError(w.t, err)
	return string(raw)
}

func gauge(t *testing.T, exposition, name string) float64 {
	t.Helper()
	for line := range strings.Lines(exposition) {
		if value, ok := strings.CutPrefix(line, name+" "); ok {
			v, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
			require.NoError(t, err)
			return v
		}
	}
	require.Failf(t, "missing metric", "%s in\n%s", name, exposition)
	return 0
}

// waitGauges waits for the scraped connected riders and active battles.
func (w *world) waitGauges(players, battles float64) {
	w.t.Helper()
	require.EventuallyWithT(w.t, func(c *assert.CollectT) {
		body := w.scrape()
		assert.Equal(c, players, gauge(w.t, body, "lowtide_connected_players"))
		assert.Equal(c, battles, gauge(w.t, body, "lowtide_active_battles"))
	}, 3*time.Second, 10*time.Millisecond)
}

// startDuel has a challenge b, who accepts, and returns the duel's ID and turn.
func startDuel(t *testing.T, a, b *challenger) (id, turn int) {
	t.Helper()
	a.ready()
	b.ready()
	send(t, a.c, game.ActChallenge, int(b.id), 0)
	invite := next(t, b.c, protocol.Invite).Challenge
	require.NotNil(t, invite)
	send(t, b.c, game.ActAccept, int(a.id), invite.ID)
	p := next(t, a.c, protocol.State).Player
	next(t, b.c, protocol.State)
	require.NotNil(t, p.Battle)
	return p.Battle.MatchID, p.Turn
}

// wildBattle puts r in a wild battle that one attack wins and returns the battle's turn.
func (r *challenger) wildBattle() int {
	r.w.s.mu.Lock()
	rider := r.w.s.peers[r.id]
	foe := game.Monster{Species: 9, Level: 3}
	foe.Heal()
	foe.HP = 1
	rider.p.Party[0] = sureMonster(rider.p.Party[0].ID, 1, 20)
	rider.p.Battle = &game.Battle{Wild: true, Title: "Wild Pogo", Foes: []game.Monster{foe}}
	turn := rider.p.Turn
	err := r.w.s.save(rider)
	r.w.s.mu.Unlock()
	require.NoError(r.t, err)
	send(r.t, r.c, game.ActResync, 0, 0)
	next(r.t, r.c, protocol.State)
	return turn
}

func TestMetricsAndLifecycleLogs(t *testing.T) {
	metrics.ExposeMetadata(true)
	t.Cleanup(func() { metrics.ExposeMetadata(false) })
	w := newWorld(t)
	body := w.scrape()
	for _, name := range []string{"lowtide_uptime_seconds", "lowtide_connected_players", "lowtide_active_battles", "lowtide_player_accounts",
		"lowtide_guest_accounts", "lowtide_connected_guests", "lowtide_npc_battles_in_progress"} {
		assert.Contains(t, body, "# TYPE "+name+" gauge\n")
	}
	uptime := gauge(t, body, "lowtide_uptime_seconds")
	assert.Greater(t, uptime, 0.0)
	assert.LessOrEqual(t, uptime, time.Since(processStarted).Seconds())
	w.waitGauges(0, 0)

	// Scrapes run alongside gameplay; the race detector checks they share nothing unsafely.
	stop := make(chan struct{})
	var scrapes sync.WaitGroup
	scrapes.Go(func() {
		for {
			select {
			case <-stop:
				return
			default:
				w.s.metrics.WritePrometheus(io.Discard)
			}
		}
	})
	defer func() { close(stop); scrapes.Wait() }()

	session := w.login(ana)
	a := &challenger{t, w, w.dial(session), 0}
	t.Cleanup(func() { a.c.CloseNow() })
	next(t, a.c, protocol.State)
	send(t, a.c, game.ActStarter, 0, 0)
	a.id = next(t, a.c, protocol.State).Player.ID
	b := newChallenger(t, w, ben)
	w.waitGauges(2, 0)
	assert.Equal(t, 2.0, gauge(t, w.scrape(), "lowtide_player_accounts"))
	assert.Greater(t, gauge(t, w.scrape(), "lowtide_uptime_seconds"), uptime, "uptime is measured at each scrape")
	assert.Contains(t, w.logs.logged(t, "player connected"), event(t, "player connected", "player_id", a.id, "nickname", "Ana Lopez", "ip", "127.0.0.1", "account", "discord"))

	turn := a.wildBattle()
	w.waitGauges(2, 1)
	assert.Equal(t, 1.0, gauge(t, w.scrape(), "lowtide_npc_battles_in_progress"))
	send(t, a.c, game.ActAttack, 0, turn)
	require.Nil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitGauges(2, 0)
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_npc_battles_in_progress"))

	id, turn := startDuel(t, a, b)
	w.waitGauges(2, 1)
	assert.Equal(t, 0.0, gauge(t, w.scrape(), "lowtide_npc_battles_in_progress"), "duels aren't NPC battles")
	assert.Contains(t, w.logs.logged(t, "duel started"), event(t, "duel started", "duel_id", id, "player_a_id", b.id, "player_a", "ben", "player_b_id", a.id, "player_b", "Ana Lopez"))
	sendDuel(t, a.c, game.ActFlee, 0, turn, id)
	next(t, a.c, protocol.State)
	w.waitGauges(2, 0)
	assert.Contains(t, w.logs.logged(t, "duel completed"), event(t, "duel completed", "duel_id", id, "player_a_id", b.id, "player_a", "ben", "player_b_id", a.id, "player_b", "Ana Lopez",
		"outcome", "forfeit", "draw", false, "winner_id", b.id, "winner", "ben"))

	// A newer connection replaces Ana's without her ever leaving; her battle moves with her.
	turn = a.wildBattle()
	w.waitGauges(2, 1)
	old := a.c
	a.c = w.dial(session)
	t.Cleanup(func() { a.c.CloseNow() })
	next(t, old, protocol.Replaced)
	next(t, a.c, protocol.State)
	w.waitGauges(2, 1)
	assert.Equal(t, []map[string]any{event(t, "player connection replaced", "player_id", a.id, "ip", "127.0.0.1")}, w.logs.logged(t, "player connection replaced"))
	assert.Empty(t, w.logs.logged(t, "player disconnected"))
	assert.Equal(t, []map[string]any{
		event(t, "player connected", "player_id", a.id, "nickname", "Ana Lopez", "ip", "127.0.0.1", "account", "discord"),
		event(t, "player connected", "player_id", b.id, "nickname", "ben", "ip", "127.0.0.1", "account", "discord"),
	}, w.logs.logged(t, "player connected"), "the replacing connection doesn't connect Ana again")

	// Leaving ends the rider's battle too.
	a.c.CloseNow()
	w.waitGauges(1, 0)
	assert.Equal(t, []map[string]any{event(t, "player disconnected", "player_id", a.id, "nickname", "Ana Lopez", "ip", "127.0.0.1", "account", "discord")}, w.logs.logged(t, "player disconnected"))

	// The saved battle resumes, and counts again, when Ana comes back.
	a.c = w.dial(session)
	require.NotNil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitGauges(2, 1)
	send(t, a.c, game.ActAttack, 0, turn)
	require.Nil(t, next(t, a.c, protocol.State).Player.Battle)
	w.waitGauges(2, 0)

	// Shutting down ends every connection and duel.
	startDuel(t, a, b)
	w.waitGauges(2, 1)
	w.stop()
	assert.Zero(t, w.s.connected.Load())
	assert.Zero(t, w.s.battles.Load())
	assert.Zero(t, w.s.npcBattles.Load())
	assert.Contains(t, w.logs.logged(t, "player disconnected"), event(t, "player disconnected", "player_id", b.id, "nickname", "ben", "ip", "127.0.0.1", "account", "discord"))
	assert.NotContains(t, w.logs.String(), session.Value, "session tokens are never logged")
}
