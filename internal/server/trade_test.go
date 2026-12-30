package server

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func traded(id, species, level int) game.Monster {
	m := game.Monster{ID: id, Species: species, Level: level, XP: level, PP: [4]int{9, 8, 7, 6}, Learned: [4]int{1, 2, 3, 4}}
	m.HP = m.MaxHP() - 1
	return m
}

// team gives the rider a saved Party and Storage, and lets them act again right away.
func (r *challenger) team(party, storage []game.Monster) {
	r.w.s.mu.Lock()
	defer r.w.s.mu.Unlock()
	c := r.w.s.peers[r.id]
	c.p.Party, c.p.Storage, c.p.NextID = party, storage, 10
	c.p.Caught, c.p.Seen, c.p.CaughtHigh, c.p.SeenHigh = 0, 0, 0, 0
	c.p.BackfillCollection()
	require.NoError(r.t, r.w.s.save(c))
}

// ready lifts the interaction and invitation cooldowns, as waiting would.
func (r *challenger) ready() {
	r.w.s.mu.Lock()
	defer r.w.s.mu.Unlock()
	c := r.w.s.peers[r.id]
	c.nextInteraction, c.nextInvite, c.inviteAfter = time.Time{}, time.Time{}, time.Time{}
}

func (r *challenger) live() game.Player {
	r.w.s.mu.Lock()
	defer r.w.s.mu.Unlock()
	return r.w.s.peers[r.id].p.Clone()
}

func (r *challenger) view() *protocol.TradeView {
	r.t.Helper()
	m := next(r.t, r.c, protocol.Trade)
	require.NotNil(r.t, m.Trade, "trade still open: %q", m.Error)
	return m.Trade
}

func (r *challenger) closed() string {
	r.t.Helper()
	m := next(r.t, r.c, protocol.Trade)
	require.Nil(r.t, m.Trade)
	return m.Error
}

func (r *challenger) rejected() string {
	r.t.Helper()
	return next(r.t, r.c, protocol.Error).Error
}

func (r *challenger) offer(id, trade int) {
	r.ready()
	send(r.t, r.c, game.ActTradeOffer, id, trade)
}

// offerBoth has a then b offer a monster and returns the pair's revision.
func offerBoth(t *testing.T, a, b *challenger, id, mine, theirs int) int {
	t.Helper()
	a.offer(mine, id)
	a.view()
	b.view()
	b.offer(theirs, id)
	v := a.view()
	require.Equal(t, theirs, v.Theirs.ID)
	require.Equal(t, v.Rev, b.view().Rev)
	return v.Rev
}

// traders are two nearby riders with saved teams. Ana has a Party of two and a Storage
// monster; Ben has a Party of one.
func traders(t *testing.T, w *world) (a, b *challenger) {
	a, b = newChallenger(t, w, ana), newChallenger(t, w, ben)
	a.team([]game.Monster{traded(1, 0, 5), traded(2, 12, 9)}, []game.Monster{traded(3, 20, 14)})
	b.team([]game.Monster{traded(4, 30, 11)}, nil)
	return a, b
}

// open has a offer b a trade, which b accepts.
func open(t *testing.T, a, b *challenger) int {
	t.Helper()
	a.ready()
	b.ready()
	send(t, a.c, game.ActTrade, int(b.id), 0)
	invite := next(t, b.c, protocol.Invite).Challenge
	require.NotNil(t, invite)
	assert.True(t, invite.Trade)
	require.True(t, next(t, a.c, protocol.Invite).Challenge.Outgoing)
	send(t, b.c, game.ActAccept, int(a.id), invite.ID)
	va, vb := a.view(), b.view()
	assert.True(t, va.Initiator)
	assert.False(t, vb.Initiator)
	assert.Equal(t, invite.ID, va.ID)
	assert.Equal(t, b.id, va.Partner.ID)
	assert.Equal(t, a.id, vb.Partner.ID)
	assert.Nil(t, va.Mine)
	return invite.ID
}

func TestTradeExchangesMonsters(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	before := b.saved()
	require.False(t, before.CaughtSpecies(20))
	id := open(t, a, b)

	b.offer(4, id)
	assert.Contains(t, b.rejected(), "Wait for", "the initiator offers first")
	a.offer(3, id)
	va, vb := a.view(), b.view()
	assert.Equal(t, traded(3, 20, 14), *va.Mine)
	assert.Equal(t, traded(3, 20, 14), *vb.Theirs, "the partner sees exactly the offered monster")
	assert.Nil(t, vb.Mine)

	send(t, a.c, game.ActTradeConfirm, va.Rev, id)
	assert.Contains(t, a.rejected(), "changed", "nothing to confirm before both offer")
	b.offer(4, id)
	va, vb = a.view(), b.view()
	assert.Equal(t, traded(4, 30, 11), *va.Theirs)
	assert.Equal(t, va.Rev, vb.Rev)

	send(t, b.c, game.ActTradeConfirm, vb.Rev, id)
	assert.Contains(t, b.rejected(), "confirm first", "the initiator confirms first")
	send(t, a.c, game.ActTradeConfirm, va.Rev-1, id)
	assert.Contains(t, a.rejected(), "changed", "a stale revision")
	send(t, a.c, game.ActTradeConfirm, va.Rev, id)
	va, vb = a.view(), b.view()
	assert.Equal(t, [2]bool{true, false}, va.Confirmed)
	assert.Equal(t, [2]bool{false, true}, vb.Confirmed)
	send(t, a.c, game.ActTradeConfirm, va.Rev, id)
	assert.Contains(t, a.rejected(), "already")

	send(t, b.c, game.ActTradeConfirm, vb.Rev, id)
	send(t, b.c, game.ActTradeConfirm, vb.Rev, id) // A replay, or a double tap.
	assert.Empty(t, a.closed())
	assert.Empty(t, b.closed())
	sa, sb := next(t, a.c, protocol.State), next(t, b.c, protocol.State)
	assert.Equal(t, "Traded "+game.Dex[20].Name+" for "+game.Dex[30].Name+"!", sa.Result.Text)
	assert.Equal(t, "Traded "+game.Dex[30].Name+" for "+game.Dex[20].Name+"!", sb.Result.Text)
	assert.Contains(t, b.rejected(), "no longer open", "the replayed confirmation finds no trade")

	got, gave := traded(10, 30, 11), traded(10, 20, 14)
	got.Origin = game.Origin{Kind: game.OriginTraded, From: "ben"}
	gave.Origin = game.Origin{Kind: game.OriginTraded, From: "Ana Lopez"}
	for _, p := range []game.Player{*sa.Player, a.saved()} {
		assert.Equal(t, []game.Monster{traded(1, 0, 5), traded(2, 12, 9)}, p.Party)
		assert.Equal(t, []game.Monster{got}, p.Storage, "the received monster arrives where the given one was")
		assert.Equal(t, 11, p.NextID)
		assert.True(t, p.CaughtSpecies(30))
		assert.True(t, p.CaughtSpecies(20), "the given species stays in the collection")
	}
	for _, p := range []game.Player{*sb.Player, b.saved()} {
		assert.Equal(t, []game.Monster{gave}, p.Party, "level, XP, HP, PP and moves travel with it")
		assert.Empty(t, p.Storage)
		assert.True(t, p.CaughtSpecies(20), "a previously unowned species is collected")
		assert.True(t, p.CaughtSpecies(30))
	}
	assert.Equal(t, a.saved(), a.live(), "the exchange is saved before either rider hears of it")
	assert.Equal(t, []map[string]any{event(t, "trade completed", "trade_id", id, "player_a_id", a.id, "player_a", "Ana Lopez", "player_b_id", b.id, "player_b", "ben",
		"monster_a_species", game.Dex[20].Name, "monster_a_level", 14, "monster_a_id", 3, "monster_a_new_id", 10,
		"monster_b_species", game.Dex[30].Name, "monster_b_level", 11, "monster_b_id", 4, "monster_b_new_id", 10)}, w.logs.logged(t, "trade completed"))
	assert.Equal(t, b.saved(), b.live())

	// Both can move on: a fresh trade starts from nothing.
	id2 := open(t, a, b)
	assert.NotEqual(t, id, id2)
}

func TestTradedOriginOutlivesRenamesMovesAndRestarts(t *testing.T) {
	path, discord := filepath.Join(t.TempDir(), "world.db"), newFakeDiscord(t)
	w := startWorld(t, path, discord)
	a, b := traders(t, w)
	caught := traded(4, 30, 11)
	caught.Origin = game.Origin{Kind: game.OriginCaught, Map: 14}
	b.team([]game.Monster{caught}, nil)
	id := open(t, a, b)
	rev := offerBoth(t, a, b, id, 3, 4)
	send(t, a.c, game.ActTradeConfirm, rev, id)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeConfirm, rev, id)
	a.closed()
	b.closed()
	next(t, a.c, protocol.State)
	next(t, b.c, protocol.State)

	// Ana renames herself after the trade; Ben's monster remembers who she was.
	editNickname(t, a.c, "Annie")
	require.Equal(t, "Annie", next(t, a.c, protocol.TrainerName).Name.Name)
	// Moving the received monster from Storage to the Party keeps where it came from.
	send(t, a.c, game.ActWithdraw, 10, 0)
	moved := next(t, a.c, protocol.State).Player
	require.Len(t, moved.Party, 3)
	fromBen := game.Origin{Kind: game.OriginTraded, From: "ben"}
	fromAna := game.Origin{Kind: game.OriginTraded, From: "Ana Lopez"}
	assert.Equal(t, fromBen, moved.Party[2].Origin, "the caught origin gives way to the trade")
	a.c.CloseNow()
	b.c.CloseNow()

	b.c = w.dial(w.login(ben))
	assert.Equal(t, fromAna, next(t, b.c, protocol.State).Player.Party[0].Origin, "after reconnecting")
	b.c.CloseNow()
	w.stop()

	w = startWorld(t, path, discord)
	for u, want := range map[discordUser]game.Origin{ana: fromBen, ben: fromAna} {
		c := w.dial(w.login(u))
		p := next(t, c, protocol.State).Player
		assert.Equal(t, want, p.Party[len(p.Party)-1].Origin, "after a restart: %s", u.Username)
		c.CloseNow()
	}
}

func TestTradeInvitationsDeclinedAndCanceled(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	before := [2]game.Player{a.saved(), b.saved()}

	send(t, a.c, game.ActTrade, int(b.id), 0)
	next(t, a.c, protocol.Invite)
	invite := next(t, b.c, protocol.Invite).Challenge
	require.True(t, invite.Trade)
	send(t, b.c, game.ActDecline, int(a.id), invite.ID)
	assert.Equal(t, "Trade offer declined.", next(t, a.c, protocol.Invite).Error)
	assert.Equal(t, "Trade offer declined.", next(t, b.c, protocol.Invite).Error)

	a.ready()
	b.ready()
	send(t, a.c, game.ActTrade, int(b.id), 0)
	next(t, a.c, protocol.Invite)
	invite = next(t, b.c, protocol.Invite).Challenge
	send(t, a.c, game.ActCancelInvite, int(b.id), invite.ID)
	assert.Equal(t, "Trade offer canceled.", next(t, b.c, protocol.Invite).Error)
	assert.Equal(t, "Trade offer canceled.", next(t, a.c, protocol.Invite).Error)
	send(t, b.c, game.ActAccept, int(a.id), invite.ID)
	assert.NotEmpty(t, b.rejected(), "a canceled offer can't be accepted")

	// The partner declines the initiator's offer by canceling the trade.
	b.ready()
	id := open(t, a, b)
	a.offer(2, id)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeCancel, 0, id)
	assert.Equal(t, "Trade canceled. Nothing was traded.", b.closed())
	assert.Equal(t, b.live().Name+" canceled the trade.", a.closed())

	// The initiator can cancel while reviewing.
	id = open(t, a, b)
	offerBoth(t, a, b, id, 2, 4)
	send(t, a.c, game.ActTradeCancel, 0, id)
	assert.Contains(t, a.closed(), "Nothing was traded")
	assert.Contains(t, b.closed(), "canceled the trade")
	send(t, b.c, game.ActTradeConfirm, 1, id)
	assert.Contains(t, b.rejected(), "no longer open")
	assert.Equal(t, before, [2]game.Player{a.saved(), b.saved()})
}

func TestTradeConfirmationsBindTheExactPair(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	id := open(t, a, b)
	a.offer(2, id)
	a.view()
	b.view()
	b.offer(4, id)
	va := a.view()
	b.view()
	send(t, a.c, game.ActTradeConfirm, va.Rev, id)
	a.view()
	vb := b.view()
	require.True(t, vb.Confirmed[1])

	// Ana changes her offer after confirming: both confirmations are void.
	a.offer(3, id)
	changed := a.view()
	vb2 := b.view()
	assert.Greater(t, changed.Rev, va.Rev)
	assert.Equal(t, [2]bool{}, vb2.Confirmed)
	assert.Equal(t, 3, vb2.Theirs.ID)
	send(t, b.c, game.ActTradeConfirm, vb.Rev, id)
	assert.Contains(t, b.rejected(), "changed", "Ben's confirmation of the old pair is stale")
	send(t, b.c, game.ActTradeConfirm, vb2.Rev, id)
	assert.Contains(t, b.rejected(), "confirm first", "Ana's old confirmation no longer counts")

	send(t, a.c, game.ActTradeConfirm, changed.Rev, id)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeConfirm, vb2.Rev, id)
	a.closed()
	b.closed()
	assert.Equal(t, 20, b.saved().Party[0].Species, "the monster traded is the one last offered")
	assert.Equal(t, 30, a.saved().Storage[0].Species)
	assert.Equal(t, 12, a.saved().Party[1].Species)
}

func TestTradeValidatesOffers(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	fainted := [2]game.Monster{traded(2, 12, 9), traded(4, 30, 11)}
	fainted[0].HP, fainted[1].HP = 0, 0
	a.team([]game.Monster{traded(1, 0, 5), fainted[0]}, []game.Monster{traded(3, 20, 14)})
	b.team([]game.Monster{traded(5, 31, 4), fainted[1]}, nil)
	id := open(t, a, b)

	for _, bad := range []int{0, 5, 99} {
		a.offer(bad, id)
		assert.Contains(t, a.rejected(), "no longer available", "Ana doesn't own monster %d", bad)
	}
	a.offer(1, id)
	a.view()
	b.view()
	b.offer(3, id)
	assert.Contains(t, b.rejected(), "no longer available", "Ben can't offer Ana's monster")
	b.offer(4, id)
	assert.Contains(t, b.rejected(), "conscious", "Ana would be left with only fainted monsters")
	b.offer(5, id)
	a.view()
	assert.Equal(t, 5, b.view().Mine.ID)
	a.offer(2, id)
	assert.Contains(t, a.rejected(), "conscious", "Ben would be left with only fainted monsters")
	a.offer(3, id)
	assert.Equal(t, 3, a.view().Mine.ID, "a Storage monster for a Party one is fine")
	b.view()

	send(t, a.c, game.ActTradeOffer, 2, id+1)
	assert.Contains(t, a.rejected(), "no longer open", "another trade's ID")
	assert.Equal(t, a.live().Party, a.saved().Party, "offers change nothing")
}

func TestTradeBlocksEverythingElse(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	c := newChallenger(t, w, cyd)
	id := open(t, a, b)
	pos := a.live().Pos

	for _, op := range []int{game.ActTalk, game.ActDeposit, game.ActWithdraw, game.ActLead, game.ActBuy, game.ActUse,
		game.ActChallenge, game.ActTrade, game.ActTravelMap, game.ActInteract, game.ActBattle} {
		send(t, a.c, op, 2, 0)
		assert.Equal(t, "Finish or cancel your trade first.", a.rejected(), "op %d", op)
	}
	send(t, a.c, game.ActMove, game.East, 0)
	send(t, a.c, game.ActResync, 0, 0)
	assert.Equal(t, pos, next(t, a.c, protocol.State).Player.Pos, "trading riders stand still")
	assert.Equal(t, id, a.view().ID, "a resync restores the trade screen")

	for _, op := range []int{game.ActChallenge, game.ActTrade} {
		c.ready()
		send(t, c.c, op, int(a.id), 0)
		assert.Contains(t, c.rejected(), "available", "trading riders can't be invited")
	}
}

func TestTradeConcurrentRequests(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	c := newChallenger(t, w, cyd)

	// Two riders offer Ben a trade at once: only one invitation stands.
	var wg sync.WaitGroup
	for _, r := range []*challenger{a, c} {
		wg.Go(func() { send(t, r.c, game.ActTrade, int(b.id), 0) })
	}
	wg.Wait()
	invite := next(t, b.c, protocol.Invite).Challenge
	winner, loser := a, c
	if invite.Rider.ID == c.id {
		winner, loser = c, a
	}
	assert.Contains(t, loser.rejected(), "Wait before")
	send(t, b.c, game.ActDecline, int(invite.Rider.ID), invite.ID)
	assert.NotEmpty(t, next(t, b.c, protocol.Invite).Error)
	assert.True(t, next(t, winner.c, protocol.Invite).Challenge.Outgoing)
	assert.NotEmpty(t, next(t, winner.c, protocol.Invite).Error)

	b.ready()
	id := open(t, a, b)
	rev := offerBoth(t, a, b, id, 2, 4)
	send(t, a.c, game.ActTradeConfirm, rev+1, id)
	assert.NotEmpty(t, a.rejected())
	send(t, a.c, game.ActTradeConfirm, rev, id)
	a.view()
	b.view()
	// Ben double-taps Confirm from two places at once: one trade happens.
	for range 3 {
		wg.Go(func() { send(t, b.c, game.ActTradeConfirm, rev, id) })
	}
	wg.Wait()
	assert.Empty(t, b.closed())
	for range 2 {
		assert.Contains(t, b.rejected(), "no longer open")
	}
	assert.Len(t, a.saved().Party, 2)
	assert.Equal(t, 30, a.saved().Party[1].Species)
	assert.Len(t, b.saved().Party, 1)
	assert.Equal(t, 12, b.saved().Party[0].Species)
}

func TestTradeDisconnectAndTimeout(t *testing.T) {
	w := newWorld(t)
	a, b := traders(t, w)
	before := [2]game.Player{a.saved(), b.saved()}
	id := open(t, a, b)
	rev := offerBoth(t, a, b, id, 2, 4)
	send(t, a.c, game.ActTradeConfirm, rev, id)
	a.view()
	b.view()
	a.c.CloseNow()
	assert.Equal(t, before[0].Name+" left. Nothing was traded.", b.closed())
	send(t, b.c, game.ActTradeConfirm, rev, id)
	assert.Contains(t, b.rejected(), "no longer open")
	assert.Equal(t, before[1].Party, b.live().Party, "the partner keeps their monster")
	require.Eventually(t, func() bool {
		w.s.mu.Lock()
		defer w.s.mu.Unlock()
		return w.s.peers[a.id] == nil
	}, 3*time.Second, 10*time.Millisecond)
	assert.Equal(t, before, [2]game.Player{a.saved(), b.saved()})

	a = &challenger{t, w, w.dial(w.login(ana)), a.id}
	t.Cleanup(func() { a.c.CloseNow() })
	next(t, a.c, protocol.State)
	b.ready()
	id = open(t, a, b)
	w.s.mu.Lock()
	w.s.peers[a.id].trade.until = time.Now()
	w.s.mu.Unlock()
	assert.Equal(t, "The trade timed out. Nothing was traded.", a.closed())
	assert.Equal(t, "The trade timed out. Nothing was traded.", b.closed())
	send(t, a.c, game.ActTradeOffer, 2, id)
	assert.Contains(t, a.rejected(), "no longer open")
	assert.Equal(t, before, [2]game.Player{a.saved(), b.saved()})
}

func TestTradeRollsBackWhenTheSaveFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	w := startWorld(t, path, newFakeDiscord(t))
	a, b := traders(t, w)
	before := [2]game.Player{a.live(), b.live()}

	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	defer raw.Close()
	_, err = raw.Exec(fmt.Sprintf(`CREATE TRIGGER fail_trade BEFORE INSERT ON player_monsters
		WHEN NEW.player_id = %d BEGIN SELECT RAISE(ABORT, 'injected trade failure'); END`, b.id))
	require.NoError(t, err)

	id := open(t, a, b)
	rev := offerBoth(t, a, b, id, 3, 4)
	send(t, a.c, game.ActTradeConfirm, rev, id)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeConfirm, rev, id)
	assert.Equal(t, "The trade couldn't be saved. Nothing was traded.", a.closed())
	assert.Equal(t, "The trade couldn't be saved. Nothing was traded.", b.closed())
	for i, r := range []*challenger{a, b} {
		live := r.live()
		assert.Equal(t, [2][]game.Monster{before[i].Party, before[i].Storage}, [2][]game.Monster{live.Party, live.Storage}, "neither rider's monsters changed")
		assert.Equal(t, before[i].NextID, live.NextID)
	}
	assert.Equal(t, before[0].Storage, a.saved().Storage, "Ana's half of the exchange was rolled back")
	assert.Equal(t, before[1].Party, b.saved().Party)
	assert.Empty(t, w.logs.logged(t, "trade completed"), "only committed trades are logged")

	_, err = raw.Exec(`DROP TRIGGER fail_trade`)
	require.NoError(t, err)
	b.ready()
	id = open(t, a, b)
	rev = offerBoth(t, a, b, id, 3, 4)
	send(t, a.c, game.ActTradeConfirm, rev, id)
	a.view()
	b.view()
	send(t, b.c, game.ActTradeConfirm, rev, id)
	assert.Empty(t, b.closed())
	assert.Equal(t, 20, b.saved().Party[0].Species)
}
