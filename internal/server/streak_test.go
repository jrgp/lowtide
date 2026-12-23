package server

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

func TestGameplayStreakMovementUTCAndReconnect(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	w := startWorld(t, path, newFakeDiscord(t))
	cookie := w.login(ana)
	ws := w.dial(cookie)
	defer ws.CloseNow()
	p := next(t, ws, protocol.State).Player
	assert.Zero(t, next(t, ws, protocol.GameplayStreak).Streak.Current, "sign-in cannot qualify")
	now := time.Now().UTC()
	yesterday := now.AddDate(0, 0, -1).Format(time.DateOnly)
	require.NoError(t, ws.CloseNow())
	w.s.mu.Lock()
	c := w.s.peers[p.ID]
	w.s.mu.Unlock()
	if c != nil {
		select {
		case <-c.done:
		case <-time.After(3 * time.Second):
			t.Fatal("first connection did not disconnect")
		}
	}

	require.NotNil(t, p)
	_, err := p.Act(game.ActStarter, 0, 0, now)
	require.NoError(t, err)
	p.Streak = game.Streak{Current: 1, Longest: 1, LastDate: yesterday}
	p.Bag[0] = 99
	require.NoError(t, w.db.Save(*p))

	a := w.dial(cookie)
	defer a.CloseNow()
	next(t, a, protocol.State)
	assert.False(t, next(t, a, protocol.GameplayStreak).Streak.PlayedToday)
	send(t, a, game.ActDirectory, 0, 0)
	next(t, a, protocol.PlayerDirectory)
	send(t, a, game.ActBuy, 0, 0)
	next(t, a, protocol.Error)
	send(t, a, game.ActMove, 2, 0)
	played := next(t, a, protocol.State).Player
	assert.Equal(t, 100, played.Bag[0])
	view := next(t, a, protocol.GameplayStreak).Streak
	assert.True(t, view.PlayedToday)
	assert.True(t, view.SnareAwarded)
	assert.False(t, view.XPActivated)
	assert.Equal(t, 2, view.Current)
	saved, err := w.db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, played.Pos, saved.Pos, "first daily step persists without waiting for a flush")
	assert.Equal(t, 100, saved.Bag[0])

	b := w.dial(cookie)
	defer b.CloseNow()
	assert.Equal(t, 100, next(t, b, protocol.State).Player.Bag[0])
	assert.False(t, next(t, b, protocol.GameplayStreak).Streak.SnareAwarded, "a reconnect does not re-award or re-notify")
	send(t, b, game.ActMove, 2, 0)
	for {
		m := next(t, b, protocol.World)
		if m.Pos != nil && m.Pos.X == played.Pos.X+1 {
			break
		}
	}
	saved, err = w.db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, played.Pos, saved.Pos, "later steps remain batched")
	assert.Equal(t, 100, saved.Bag[0])
}

func TestGameplayStreakPvEUsesSameActionAndUTCDate(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	s, c := streakRider(t, path)
	now := time.Date(2026, 12, 31, 16, 0, 0, 0, time.FixedZone("PST", -8*60*60))
	c.p.Streak = game.Streak{Current: 3, Longest: 3, LastDate: "2026-12-31"}
	foe := game.Monster{Species: 0, Level: 2}
	foe.Heal()
	foe.HP = 1
	c.p.Battle = &game.Battle{Title: "Wild test", Wild: true, Trainer: -1, Foes: []game.Monster{foe}}
	c.p.Party = []game.Monster{sureMonster(1, 2, 12)}
	require.NoError(t, s.db.Save(c.p))
	c.saved = c.p.Clone()
	s.process(c, protocol.Intent{Op: game.ActAttack, Arg: 99}, now)
	assert.Equal(t, c.saved, c.p)

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer raw.Close()
	_, err = raw.Exec(`CREATE TRIGGER reject_reward BEFORE UPDATE ON player_inventory
		BEGIN SELECT RAISE(FAIL, 'test reward rollback'); END`)
	require.NoError(t, err)
	s.process(c, protocol.Intent{Op: game.ActAttack}, now)
	assert.Equal(t, c.saved, c.p, "save failure rolls back the reward, date, and knockout together")
	_, err = raw.Exec(`DROP TRIGGER reject_reward`)
	require.NoError(t, err)

	s.process(c, protocol.Intent{Op: game.ActAttack}, now)
	require.Nil(t, c.p.Battle)
	assert.Equal(t, 2*game.DefeatXP(foe), c.p.Party[0].XP)
	assert.Equal(t, game.Streak{Current: 4, Longest: 4, LastDate: "2027-01-01"}, c.p.Streak)
	assert.Equal(t, c.saved, c.p)
	assert.Equal(t, 6, c.p.Bag[0])
	view := s.streak.Status(c.p.Streak, now.AddDate(0, 0, 2))
	assert.Zero(t, view.Current)
	assert.Equal(t, 4, view.Longest)
	assert.False(t, view.PlayedToday)
	s.process(c, protocol.Intent{Op: game.ActMove, Arg: 2}, now.AddDate(0, 0, 2))
	assert.Equal(t, game.Streak{Current: 1, Longest: 4, LastDate: "2027-01-03"}, c.p.Streak)
	assert.Equal(t, 6, c.p.Bag[0])
}

func TestGameplayStreakDuelPendingAcrossMidnightAndSettlement(t *testing.T) {
	s, a := streakRider(t, filepath.Join(t.TempDir(), "world.db"))
	id, err := s.db.Login(storage.Identity{ID: "2", DisplayName: "Rival"}, []byte("rival"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	bp, err := s.db.Load(id)
	require.NoError(t, err)
	b := &peer{p: bp, out: make(chan []byte, 24)}
	now := time.Date(2026, 12, 31, 23, 59, 59, 0, time.UTC)
	a.p.Party = []game.Monster{sureMonster(1, 2, 12)}
	a.p.Streak = game.Streak{Current: 3, Longest: 3, LastDate: "2026-12-30"}
	b.p.Streak = game.Streak{Current: 1, Longest: 1, LastDate: "2026-12-31"}
	foe := sureMonster(1, 0, 2)
	foe.HP = 1
	reserve := sureMonster(2, 0, 2)
	reserve.HP = 1
	b.p.Party = []game.Monster{foe, reserve}
	for _, c := range []*peer{a, b} {
		c.p.NextID = 3
		require.NoError(t, s.db.Save(c.p))
		c.saved = c.p.Clone()
	}
	s.pvpXP = DefaultPvPXPMultiplier
	m := &match{peers: [2]*peer{a, b}, duel: game.NewDuel(a.p.Party, b.p.Party, s.pvpXP),
		id: 42, key: "streak-duel", started: now, deadline: now.Add(duelTurn)}
	a.game, b.game = m, m
	s.duels[a.p.ID], s.duels[b.p.ID] = m, m
	m.act(s, a, protocol.Intent{Op: game.ActAttack, Arg: 99, Match: 42}, now)
	assert.Equal(t, 3, a.p.Streak.Current)
	m.act(s, a, protocol.Intent{Op: game.ActAttack, Match: 42}, now)
	require.True(t, m.duel.Waiting(0))
	pending, err := s.db.Load(a.p.ID)
	require.NoError(t, err)
	assert.Equal(t, 4, pending.Streak.Current)
	assert.Equal(t, 6, pending.Bag[0])
	assert.Zero(t, pending.Party[0].XP, "XP still settles only at the end of the duel")
	after := now.Add(time.Second)
	m.act(s, b, protocol.Intent{Op: game.ActAttack, Match: 42}, after)
	base := duelXP(foe.Level)
	assert.Equal(t, 2*base, m.duel.Earned[0][1], "the pending choice uses its own acceptance date")
	assert.Equal(t, 2, b.p.Streak.Current)
	assert.Equal(t, 6, b.p.Bag[0])
	assert.Equal(t, "2026-12-31", a.p.Streak.LastDate, "resolving another player's choice does not qualify this side")
	m.act(s, b, protocol.Intent{Op: game.ActSwitch, Arg: 2, Match: 42, Turn: 1}, after)
	m.act(s, a, protocol.Intent{Op: game.ActAttack, Match: 42, Turn: 2}, after)
	m.act(s, b, protocol.Intent{Op: game.ActAttack, Match: 42, Turn: 2}, after)
	require.Nil(t, a.game)
	assert.Equal(t, 4*base, a.p.Party[0].XP)
	assert.Equal(t, 7, a.p.Bag[0])
	assert.Equal(t, 5, a.p.Streak.Current)
	assert.Equal(t, 6, b.p.Bag[0])
	rec, err := s.db.Record(a.p.ID, b.p.ID)
	require.NoError(t, err)
	assert.Equal(t, 4*base, rec.XP)
	page, _, err := s.db.History(a.p.ID, b.p.ID, nil, 0, 1)
	require.NoError(t, err)
	require.Len(t, page, 1)
	detail, err := s.db.DuelDetail(a.p.ID, page[0].ID)
	require.NoError(t, err)
	assert.Equal(t, 2*base, detail.Sides[0].Team[0].StreakXP)
}

func streakRider(t *testing.T, path string) (*Server, *peer) {
	t.Helper()
	db, err := storage.Open(path)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, db.Close()) })
	id, err := db.Login(storage.Identity{ID: "1", DisplayName: "Rider"}, []byte("rider"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	p, err := db.Load(id)
	require.NoError(t, err)
	return New(db, nil, Config{}), &peer{p: p, saved: p.Clone(), out: make(chan []byte, 24)}
}

func TestGameplayStreakConfiguration(t *testing.T) {
	values := map[string]string{
		"PUBLIC_URL": "https://game.example.org", "DISCORD_CLIENT_ID": "123", "DISCORD_CLIENT_SECRET": "fake",
	}
	get := func(k string) string { return values[k] }
	c, err := ConfigFromEnv(get)
	require.NoError(t, err)
	assert.Equal(t, game.StreakRules{SnareDay: 2, XPDay: 4, XPMultiplier: 2}, c.Streak)
	values["STREAK_SNARE_DAY"], values["STREAK_XP_DAY"], values["STREAK_XP_MULTIPLIER"] = " 3 ", "5", "1.5"
	c, err = ConfigFromEnv(get)
	require.NoError(t, err)
	assert.Equal(t, game.StreakRules{SnareDay: 3, XPDay: 5, XPMultiplier: 1.5}, New(nil, nil, c).streak)
	values["STREAK_SNARE_DAY"], values["STREAK_XP_DAY"], values["STREAK_XP_MULTIPLIER"] = "7", "4", "NaN"
	_, err = ConfigFromEnv(get)
	require.ErrorContains(t, err, "STREAK_XP_DAY")
	require.ErrorContains(t, err, "STREAK_XP_MULTIPLIER")
}
