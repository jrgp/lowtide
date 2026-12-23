package server

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

var cyd = discordUser{ID: "80351110224678914", Username: "cy", GlobalName: "Cy"}

func page(page, size, option int) int {
	return protocol.PageQuery{Page: page, Size: size, Option: option}.Turn()
}

// ask sends a history request, waiting out the per-rider rate limit.
func ask(t *testing.T, w *world, c *websocket.Conn, id int64, op, arg, turn, kind int) protocol.Message {
	t.Helper()
	w.s.mu.Lock()
	w.s.peers[id].nextRecords = time.Time{}
	w.s.mu.Unlock()
	send(t, c, op, arg, turn)
	return next(t, c, kind)
}

func TestDuelHistoryAndRivalries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	discord := newFakeDiscord(t)
	w := startWorld(t, path, discord)
	d := newDuelists(t, w)
	anaID, benID := d.ids[0], d.ids[1]
	weak, strong := sureMonster(1, 0, 2), sureMonster(2, 1, 50)
	weak.HP = 1
	rival := sureMonster(1, 2, 40)
	parties := [2][]game.Monster{{weak, strong}, {rival}}

	// Ana wins, Ben wins on a forfeit, then a timeout with no moves is a draw.
	d.start(t, parties)
	d.round(t)
	d.act(t, 0, game.ActSwitch, strong.ID)
	d.state(t, 0)
	d.state(t, 1)
	d.setHP(0, 999)
	d.setHP(1, 1)
	first := d.round(t)[0].Result.Duel
	require.Equal(t, game.DuelWon, first.Result)
	assert.Equal(t, 1, first.Rivalry.Duels(), "the first duel starts the rivalry")
	d.start(t, parties)
	d.act(t, 0, game.ActFlee, 0)
	d.state(t, 0)
	d.state(t, 1)
	d.start(t, parties)
	w.s.mu.Lock()
	w.s.duels[anaID].deadline = time.Now().Add(-time.Second)
	w.s.mu.Unlock()
	drawn := d.state(t, 0).Result.Duel
	assert.Equal(t, game.DuelDrawn, drawn.Result)
	assert.Equal(t, game.DuelRecord{Wins: 1, Losses: 1, Draws: 1, XP: first.Rivalry.XP, Opponents: 1, BestStreak: 1,
		First: first.Rivalry.First, Last: drawn.Rivalry.Last, Recent: []int{0, -1, 1}}, *drawn.Rivalry)
	assert.Equal(t, *drawn.Rivalry, *drawn.Lifetime)
	d.state(t, 1)

	// Declined challenges and duels canceled by a restart are never recorded.
	w.s.mu.Lock()
	w.s.peers[anaID].nextInvite, w.s.peers[benID].inviteAfter = time.Time{}, time.Time{}
	w.s.mu.Unlock()
	send(t, d.conns[0], game.ActChallenge, int(benID), 0)
	offer := next(t, d.conns[1], protocol.Invite).Challenge
	send(t, d.conns[1], game.ActDecline, int(anaID), offer.ID)
	next(t, d.conns[1], protocol.Invite)
	d.start(t, parties)
	w.stop()

	w = startWorld(t, path, discord)
	a := w.dial(w.login(ana))
	defer a.CloseNow()
	next(t, a, protocol.State)
	// Ben, now offline, renames himself; his history follows him.
	renamed, err := w.db.Load(benID)
	require.NoError(t, err)
	renamed.Name, renamed.Appearance = "Benji", 31
	renamed.Badges[0] = true
	renamed.Enter(game.Pos{Map: 1, X: 1, Y: 12})
	require.NoError(t, w.db.Save(renamed))

	send(t, a, game.ActDirectoryProfile, int(benID), 0)
	profile := next(t, a, protocol.TrainerProfile).Profile
	require.NotNil(t, profile)
	assert.False(t, profile.Online)
	assert.Positive(t, profile.LastSeen)
	assert.Equal(t, "Benji", profile.Name)
	assert.Equal(t, 31, profile.Appearance)
	assert.Equal(t, 1, profile.Badges)
	assert.Equal(t, 2, profile.Places)
	assert.Positive(t, profile.Caught)
	assert.GreaterOrEqual(t, profile.Seen, profile.Caught)
	assert.Equal(t, game.DuelRecord{Wins: 1, Losses: 1, Draws: 1}, profile.Record)
	require.NotNil(t, profile.Rivalry)
	assert.Equal(t, 3, profile.Rivalry.Duels())

	records := ask(t, w, a, anaID, game.ActRecords, 0, page(0, 6, 0), protocol.BattleRecord).Records
	require.NotNil(t, records)
	assert.Equal(t, [3]int{1, 1, 1}, [3]int{records.Record.Wins, records.Record.Losses, records.Record.Draws})
	require.Len(t, records.Rivals, 1)
	assert.Equal(t, game.Rival{ID: benID, Name: "Benji", Appearance: 31, Record: game.DuelRecord{Wins: 1, Losses: 1, Draws: 1,
		BestStreak: 1, First: first.Rivalry.First, Last: drawn.Rivalry.Last}}, records.Rivals[0])

	history := ask(t, w, a, anaID, game.ActHistory, int(benID), page(0, 2, 0), protocol.DuelHistory).History
	require.NotNil(t, history.Rival)
	assert.Equal(t, "Benji", history.Rival.Name)
	assert.Equal(t, []int{0, -1, 1}, history.Rival.Record.Recent)
	assert.True(t, history.More)
	require.Len(t, history.Duels, 2)
	assert.Equal(t, game.EndTimeout, history.Duels[0].Reason)
	assert.Equal(t, game.EndForfeit, history.Duels[1].Reason)
	older := ask(t, w, a, anaID, game.ActHistory, int(benID), page(1, 2, 0), protocol.DuelHistory).History
	assert.False(t, older.More)
	require.Len(t, older.Duels, 1)
	won := older.Duels[0]
	assert.Equal(t, game.EndKnockout, won.Reason)
	assert.Equal(t, 2, won.Turns, "a round and the deciding round; the forced switch isn't a turn")
	wins := ask(t, w, a, anaID, game.ActHistory, 0, page(0, 6, protocol.Wins), protocol.DuelHistory).History
	assert.Nil(t, wins.Rival)
	require.Len(t, wins.Duels, 1)
	assert.Equal(t, won.ID, wins.Duels[0].ID)

	detail := ask(t, w, a, anaID, game.ActDuelDetail, int(won.ID), 0, protocol.DuelDetail).Detail
	require.NotNil(t, detail)
	assert.Equal(t, "Benji", detail.Sides[1].Name)
	assert.Equal(t, []game.TeamMember{
		{Species: 0, Level: 2, Moves: []int{0}, Fought: true, Fainted: true},
		{Species: 1, Level: 50, Moves: []int{0}, XP: first.Rewards[0].XP, Fought: true},
	}, detail.Sides[0].Team, "the teams as they entered the duel")
	assert.Equal(t, []game.TeamMember{{Species: 2, Level: 40, Moves: []int{0}, XP: detail.Sides[1].XP, Fought: true, Fainted: true}},
		detail.Sides[1].Team)
	assert.Equal(t, [2]int{1, 1}, [2]int{detail.Sides[0].Defeated, detail.Sides[1].Defeated})

	// Only participants see a duel; anyone may see public totals.
	c := w.dial(w.login(cyd))
	defer c.CloseNow()
	cy := next(t, c, protocol.State).Player.ID
	send(t, c, game.ActDirectoryProfile, int(benID), 0)
	public := next(t, c, protocol.TrainerProfile).Profile
	assert.Equal(t, profile.Record, public.Record)
	assert.Nil(t, public.Rivalry, "a public profile does not expose anyone else's rivalry")
	assert.Contains(t, ask(t, w, c, cy, game.ActDuelDetail, int(won.ID), 0, protocol.Error).Error, "isn't in your history")
	empty := ask(t, w, c, cy, game.ActHistory, int(benID), page(0, 6, 0), protocol.DuelHistory).History
	assert.Empty(t, empty.Duels)
	assert.Zero(t, empty.Rival.Record.Duels())
	assert.Contains(t, ask(t, w, c, cy, game.ActHistory, 999, page(0, 6, 0), protocol.Error).Error, "doesn't exist")
	assert.Contains(t, ask(t, w, c, cy, game.ActRecords, 0, page(0, 6, 3), protocol.Error).Error, "Unknown")
	send(t, c, game.ActRecords, 0, page(0, 6, 0))
	send(t, c, game.ActRecords, 0, page(0, 6, 0))
	assert.Contains(t, next(t, c, protocol.Error).Error, "Wait", "history requests are rate-limited")
}
