package storage

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

type history struct {
	t       *testing.T
	db      *DB
	players []game.Player
	at      time.Time
	n       int
}

func newHistory(t *testing.T, names ...string) *history {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	h := &history{t: t, db: db, at: time.Date(2026, 12, 1, 20, 0, 0, 0, time.UTC)}
	for i, name := range names {
		p, err := db.Load(login(t, db, Identity{ID: fmt.Sprint(100 + i), Name: name, DisplayName: name}))
		require.NoError(t, err)
		h.players = append(h.players, p)
	}
	return h
}

// duel records a duel between players a and b with a's result, a day after the last.
func (h *history) duel(a, b, result int) int64 {
	h.t.Helper()
	h.n++
	h.at = h.at.Add(24 * time.Hour)
	team := []game.TeamMember{{Species: a, Level: 5 + h.n, Moves: []int{0}, XP: 10, Fought: true}}
	d := Duel{Key: fmt.Sprint("match-", h.n), Started: h.at.Add(-3 * time.Minute), Finished: h.at, Turns: 10 + h.n,
		Reason: game.EndKnockout, Sides: [2]game.DuelSide{
			{Player: h.players[a].ID, Result: result, Defeated: 1, XP: 10 * h.n, Team: team},
			{Player: h.players[b].ID, Result: -result, Team: []game.TeamMember{{Species: b, Level: 3}}},
		}}
	require.NoError(h.t, h.db.SaveDuel(d, h.players[a], h.players[b]))
	var id int64
	require.NoError(h.t, h.db.sql.QueryRow("SELECT id FROM duels WHERE match_key=?", d.Key).Scan(&id))
	return id
}

func TestDuelIsRecordedOnceWithProgression(t *testing.T) {
	h := newHistory(t, "Ana", "Ben")
	a, b := h.players[0], h.players[1]
	a.Party = []game.Monster{{ID: 1, Species: 0, Level: 6, XP: 30}}
	d := Duel{Key: "match", Started: h.at, Finished: h.at.Add(time.Minute), Turns: 4, Reason: game.EndForfeit,
		Sides: [2]game.DuelSide{{Player: a.ID, Result: 1, XP: 30}, {Player: b.ID + 9, Result: -1}}}
	require.Error(t, h.db.SaveDuel(d, a, b), "an unknown participant fails the whole transaction")
	saved, err := h.db.Load(a.ID)
	require.NoError(t, err)
	assert.Empty(t, saved.Party, "no XP is saved without the record")
	empty, err := h.db.Record(a.ID, 0)
	require.NoError(t, err)
	assert.Zero(t, empty.Duels())

	d.Sides[1].Player = b.ID
	require.NoError(t, h.db.SaveDuel(d, a, b), "the failed attempt left no ledger row")
	a.Party[0].XP += 30
	require.ErrorIs(t, h.db.SaveDuel(d, a, b), ErrDuelRecorded, "a retried result is never applied twice")
	saved, err = h.db.Load(a.ID)
	require.NoError(t, err)
	assert.Equal(t, 30, saved.Party[0].XP)
	record, err := h.db.Record(a.ID, 0)
	require.NoError(t, err)
	assert.Equal(t, 1, record.Duels())
}

func TestDuelStatistics(t *testing.T) {
	h := newHistory(t, "Ana", "Ben", "Cy", "Dee")
	ana, ben, cy, dee := h.players[0].ID, h.players[1].ID, h.players[2].ID, h.players[3].ID
	// Ana against Ben: W L W W D W W W L; then against Cy: W W; Ben and Cy duel without Ana.
	for _, r := range []int{1, -1, 1, 1, 0, 1, 1, 1, -1} {
		h.duel(0, 1, r)
	}
	first := h.duel(0, 2, 1)
	h.duel(2, 0, -1)
	private := h.duel(1, 2, 1)

	all, err := h.db.Record(ana, 0)
	require.NoError(t, err)
	assert.Equal(t, 8, all.Wins)
	assert.Equal(t, 2, all.Losses)
	assert.Equal(t, 1, all.Draws)
	assert.InDelta(t, 8.0/11, all.WinRate(), 1e-9, "draws count as duels not won")
	assert.Equal(t, 2, all.Streak, "two wins against Cy since the last loss")
	assert.Equal(t, 3, all.BestStreak, "the draw split the earlier run of wins")
	assert.Equal(t, 2, all.Opponents)
	assert.Equal(t, []int{1, 1, -1, 1, 1, 1, 0, 1, 1, -1}, all.Recent, "the ten newest, newest first")
	assert.Equal(t, 10*(1+2+3+4+5+6+7+8+9+10), all.XP, "XP from Ana's own sides only")
	assert.Equal(t, time.Date(2026, 12, 2, 20, 0, 0, 0, time.UTC).UnixMilli(), all.First)

	versus, err := h.db.Record(ana, ben)
	require.NoError(t, err)
	assert.Equal(t, game.DuelRecord{Wins: 6, Losses: 2, Draws: 1, XP: versus.XP, Opponents: 1, Streak: -1, BestStreak: 3,
		First: all.First, Last: versus.Last, Recent: []int{-1, 1, 1, 1, 0, 1, 1, -1, 1}}, versus)
	mirror, err := h.db.Record(ben, ana)
	require.NoError(t, err)
	assert.Equal(t, [3]int{2, 6, 1}, [3]int{mirror.Wins, mirror.Losses, mirror.Draws}, "the opponent's view is the mirror image")
	assert.Equal(t, 1, mirror.Streak)
	assert.Equal(t, 1, mirror.BestStreak)
	none, err := h.db.Record(dee, 0)
	require.NoError(t, err)
	assert.Equal(t, game.DuelRecord{}, none)

	// Ben renames and changes look; his whole history follows.
	b := h.players[1]
	b.Name, b.Appearance = "Benji", 24
	require.NoError(t, h.db.Save(b))
	rivals, more, err := h.db.Rivals(ana, ByRecent, 0, 10)
	require.NoError(t, err)
	assert.False(t, more)
	require.Len(t, rivals, 2)
	assert.Equal(t, cy, rivals[0].ID, "most recent opponent first")
	assert.Equal(t, "Benji", rivals[1].Name)
	assert.Equal(t, 24, rivals[1].Appearance)
	assert.Equal(t, [5]int{6, 2, 1, -1, 3}, [5]int{rivals[1].Record.Wins, rivals[1].Record.Losses, rivals[1].Record.Draws,
		rivals[1].Record.Streak, rivals[1].Record.BestStreak})
	assert.Equal(t, versus.First, rivals[1].Record.First)
	assert.Equal(t, versus.Last, rivals[1].Record.Last)
	byDuels, more, err := h.db.Rivals(ana, ByDuels, 0, 1)
	require.NoError(t, err)
	assert.True(t, more)
	assert.Equal(t, ben, byDuels[0].ID)
	byRate, _, err := h.db.Rivals(ana, ByWinRate, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []int64{cy, ben}, []int64{byRate[0].ID, byRate[1].ID})
	page2, more, err := h.db.Rivals(ana, ByRecent, 1, 1)
	require.NoError(t, err)
	assert.False(t, more)
	assert.Equal(t, ben, page2[0].ID)

	recent, more, err := h.db.History(ana, 0, nil, 0, 3)
	require.NoError(t, err)
	assert.True(t, more)
	require.Len(t, recent, 3)
	assert.Greater(t, recent[0].Finished, recent[1].Finished, "newest first")
	assert.Equal(t, "Cy", recent[0].OpponentName)
	assert.Equal(t, -1, recent[2].Result)
	assert.Equal(t, 3*time.Minute, time.Duration(recent[0].Finished-recent[0].Started)*time.Millisecond)
	losses := -1
	lost, _, err := h.db.History(ana, ben, &losses, 0, 10)
	require.NoError(t, err)
	assert.Len(t, lost, 2)
	draws := 0
	drawn, more, err := h.db.History(ana, 0, &draws, 0, 10)
	require.NoError(t, err)
	assert.False(t, more)
	require.Len(t, drawn, 1)
	assert.Equal(t, "Benji", drawn[0].OpponentName)
	tail, more, err := h.db.History(ana, ben, nil, 8, 3)
	require.NoError(t, err)
	assert.False(t, more)
	assert.Len(t, tail, 1, "the ninth and oldest duel against Ben")

	detail, err := h.db.DuelDetail(ana, first)
	require.NoError(t, err)
	assert.Equal(t, cy, detail.Opponent)
	assert.Equal(t, "Cy", detail.Sides[1].Name)
	assert.Equal(t, []game.TeamMember{{Species: 0, Level: 15, Moves: []int{0}, XP: 10, Fought: true}}, detail.Sides[0].Team)
	assert.Equal(t, []game.TeamMember{{Species: 2, Level: 3}}, detail.Sides[1].Team)
	fromCy, err := h.db.DuelDetail(cy, first)
	require.NoError(t, err)
	assert.Equal(t, detail.Sides[0].Team, fromCy.Sides[1].Team, "each participant sees both teams")
	_, err = h.db.DuelDetail(ana, private)
	assert.ErrorIs(t, err, sql.ErrNoRows, "only participants can see a duel")
	_, err = h.db.DuelDetail(dee, first)
	assert.ErrorIs(t, err, sql.ErrNoRows)

	// Snapshots don't follow later changes to the party.
	a := h.players[0]
	a.Party = []game.Monster{{ID: 1, Species: 0, Level: 40}}
	require.NoError(t, h.db.Save(a))
	again, err := h.db.DuelDetail(ana, first)
	require.NoError(t, err)
	assert.Equal(t, detail, again)
}

// A version-3 database keeps its aggregate duel counters as earlier totals.
func TestMigrateDuelCountersToHistory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v3.db")
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = raw.Exec(migrations[0] + migrations[1] + migrations[2] + `
		INSERT INTO players(id, discord_id, state) VALUES (7, '700', '{"Name":"Vet","Duels":{"Wins":3,"Losses":2,"Completed":6}}');
		INSERT INTO duel_results(match_key) VALUES ('old');
		PRAGMA user_version=3;`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	p, err := db.Load(7)
	require.NoError(t, err)
	assert.Equal(t, game.DuelStats{Wins: 3, Losses: 2, Completed: 6}, p.EarlierDuels)
	record, err := db.Record(7, 0)
	require.NoError(t, err)
	assert.Zero(t, record.Duels(), "no individual duels are invented")
	total := record.Totals(p.EarlierDuels)
	assert.Equal(t, [3]int{3, 2, 1}, [3]int{total.Wins, total.Losses, total.Draws})
	require.NoError(t, db.Save(p))
	saved, err := db.Load(7)
	require.NoError(t, err)
	assert.Equal(t, p.EarlierDuels, saved.EarlierDuels, "the totals keep their saved name")
	var tables int
	require.NoError(t, db.sql.QueryRow("SELECT COUNT(*) FROM sqlite_master WHERE name='duel_results'").Scan(&tables))
	assert.Zero(t, tables)
}
