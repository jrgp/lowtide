package storage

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
)

func openDB(t *testing.T) *DB {
	t.Helper()
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	t.Cleanup(func() { db.Close() })
	return db
}

// newGuest creates a guest that has chosen a starter, and returns it with its session hash.
func newGuest(t *testing.T, db *DB) (game.Player, []byte) {
	t.Helper()
	hash := []byte(fmt.Sprintf("guest-%d", time.Now().UnixNano()))
	id, err := db.CreateGuest(hash, time.Now().Add(time.Hour))
	require.NoError(t, err)
	p, err := db.Load(id)
	require.NoError(t, err)
	_, err = p.Act(game.ActStarter, 0, 0, time.Now())
	require.NoError(t, err)
	p.Badges[0], p.Bag[1], p.TrainerWins = true, 3, map[int]int{1: 2}
	require.NoError(t, db.Save(p))
	return p, hash
}

func count(t *testing.T, db *DB, query string, args ...any) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.Get(&n, query, args...))
	return n
}

func TestGuestsAreOrdinaryPlayersUntilLinked(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	legacy := login(t, db, Identity{ID: "9"})
	require.NoError(t, db.sql.Get(new(int), "UPDATE players SET discord_id=NULL, last_seen=NULL WHERE id=? RETURNING id", legacy))
	require.NoError(t, db.count())
	p, hash := newGuest(t, db)
	assert.Equal(t, game.GuestName(p.ID), p.Name, "a guest is shown with its generated name")
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM players WHERE id=? AND name=''`, p.ID), "which is never stored")
	assert.Equal(t, int64(1), db.Guests())
	assert.Equal(t, int64(0), db.Accounts())

	s, err := db.Session(hash, time.Now())
	require.NoError(t, err)
	assert.Equal(t, Session{PlayerID: p.ID, Guest: true, Expires: s.Expires}, s)
	riders, _, err := db.Directory(0, 10)
	require.NoError(t, err)
	require.Len(t, riders, 1, "guests are in the directory; riders from before Discord aren't")
	assert.Equal(t, p.ID, riders[0].ID)
	assert.Equal(t, p.Name, riders[0].Name)
	_, err = db.SetNickname(p.ID, "", true)
	assert.ErrorIs(t, err, ErrNotLinked)
	name, err := db.SetNickname(p.ID, "Coral Hare", false)
	require.NoError(t, err)
	assert.Equal(t, "Coral Hare", name, "a guest can choose a name")
	name, err = db.SetNickname(p.ID, game.GuestName(p.ID), false)
	require.NoError(t, err)
	assert.Equal(t, p.Name, name)
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM players WHERE id=? AND name=''`, p.ID), "choosing the generated name goes back to it")

	stale, err := db.StaleGuests(time.Now().Add(time.Hour), 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []int64{p.ID}, stale, "only guests expire, never riders from before Discord")

	// Linking keeps the player and its progress and replaces the session.
	owner, err := db.LinkGuest(p.ID, hash, Identity{ID: "1", Name: "Ana (@ana)", Username: "ana", DisplayName: "Ana"}, []byte("linked"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Zero(t, owner)
	linked, err := db.Load(p.ID)
	require.NoError(t, err)
	p.Name = "Ana"
	assert.Equal(t, p, linked, "a guest that never chose a name takes its Discord name")
	_, err = db.Session(hash, time.Now())
	assert.ErrorIs(t, err, sql.ErrNoRows, "the guest session is replaced")
	s, err = db.Session([]byte("linked"), time.Now())
	require.NoError(t, err)
	assert.False(t, s.Guest)
	assert.Equal(t, "Ana (@ana)", s.DiscordName)
	name, err = db.SetNickname(p.ID, "", true)
	require.NoError(t, err)
	assert.Equal(t, "Ana", name, "a linked guest can use its Discord name")
	assert.Equal(t, p.ID, login(t, db, Identity{ID: "1", Name: "Ana (@ana)"}), "signing in with Discord finds the linked player")
	assert.Equal(t, [2]int64{0, 1}, [2]int64{db.Guests(), db.Accounts()})
	stale, err = db.StaleGuests(time.Now().Add(time.Hour), 0, 10)
	require.NoError(t, err)
	assert.Empty(t, stale)
	deleted, err := db.DeleteGuest(p.ID, time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.False(t, deleted, "linked players never expire")

	_, err = db.LinkGuest(p.ID, []byte("linked"), Identity{ID: "2"}, []byte("again"), time.Now().Add(time.Hour))
	assert.ErrorIs(t, err, ErrLinked)

	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	assert.Equal(t, [2]int64{0, 1}, [2]int64{db.Guests(), db.Accounts()}, "counts survive reopening")
}

func TestLinkingAnAccountWithAPlayerChangesNothing(t *testing.T) {
	db := openDB(t)
	ana := login(t, db, Identity{ID: "1", Name: "ana"})
	p, hash := newGuest(t, db)
	owner, err := db.LinkGuest(p.ID, hash, Identity{ID: "1", Name: "ana"}, []byte("new"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	assert.Equal(t, ana, owner)
	s, err := db.Session(hash, time.Now())
	require.NoError(t, err)
	assert.True(t, s.Guest, "the guest keeps its session and stays a guest")
	_, err = db.Session([]byte("new"), time.Now())
	assert.ErrorIs(t, err, sql.ErrNoRows)
	assert.Equal(t, [2]int64{1, 1}, [2]int64{db.Guests(), db.Accounts()})
	assert.Equal(t, ana, login(t, db, Identity{ID: "1"}))
}

func TestExpiredGuestsLeaveOtherPlayersIntact(t *testing.T) {
	db := openDB(t)
	future := time.Now().Add(time.Hour)
	d := login(t, db, Identity{ID: "1", Name: "dee", DisplayName: "Dee"})
	dee, err := db.Load(d)
	require.NoError(t, err)
	_, err = dee.Act(game.ActStarter, 1, 0, time.Now())
	require.NoError(t, err)
	dee.TrainerWins = map[int]int{1: 1}
	require.NoError(t, db.Save(dee))
	remembered, rememberedSession := newGuest(t, db)
	forgotten, _ := newGuest(t, db)
	partner, _ := newGuest(t, db)
	fresh, _ := newGuest(t, db)
	require.NoError(t, db.MarkSeen(fresh.ID, future.Add(time.Minute)))

	team := []game.TeamMember{{Species: 2, Level: 5}}
	duel := func(key string, a, b game.Player) int64 {
		id, err := db.SaveDuel(Duel{Key: key, Started: time.Now(), Finished: time.Now(), Turns: 3, Reason: game.EndKnockout,
			Sides: [2]game.DuelSide{{Player: a.ID, Result: game.DuelWon, Team: team}, {Player: b.ID, Result: game.DuelLost, Team: team}}}, a, b)
		require.NoError(t, err)
		return id
	}
	kept := duel("dee", dee, remembered)
	dropped := duel("guests", forgotten, partner)
	dee, err = db.Load(d)
	require.NoError(t, err)

	stale, err := db.StaleGuests(future, 0, 10)
	require.NoError(t, err)
	assert.Equal(t, []int64{remembered.ID, forgotten.ID, partner.ID}, stale)
	paged, err := db.StaleGuests(future, remembered.ID, 1)
	require.NoError(t, err)
	assert.Equal(t, []int64{forgotten.ID}, paged)
	deleted, err := db.DeleteGuest(remembered.ID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	assert.False(t, deleted, "a guest active since the cutoff is kept")
	for _, id := range stale {
		deleted, err := db.DeleteGuest(id, future)
		require.NoError(t, err)
		assert.True(t, deleted)
	}
	assert.Equal(t, int64(1), db.Guests())

	// Dee keeps her monsters and her duel against the expired guest, by its name.
	after, err := db.Load(d)
	require.NoError(t, err)
	assert.Equal(t, dee, after)
	history, _, err := db.History(d, 0, nil, 0, 10)
	require.NoError(t, err)
	require.Len(t, history, 1)
	assert.Equal(t, kept, history[0].ID)
	assert.Equal(t, remembered.Name, history[0].OpponentName)
	detail, err := db.DuelDetail(d, kept)
	require.NoError(t, err)
	assert.Equal(t, remembered.Name, detail.Sides[1].Name)
	assert.Equal(t, team, detail.Sides[1].Team)

	// The expired guests' own data is gone; only the remembered guest's name row stays.
	for _, id := range []int64{remembered.ID, forgotten.ID, partner.ID} {
		for _, table := range guestTables {
			assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM `+table+` WHERE player_id=?`, id), "%s of %d", table, id)
		}
	}
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM duel_sides WHERE player_id=?`, remembered.ID), "Dee's duel keeps both sides")
	_, err = db.Session(rememberedSession, time.Now())
	assert.ErrorIs(t, err, sql.ErrNoRows)
	_, err = db.LinkGuest(remembered.ID, rememberedSession, Identity{ID: "7"}, []byte("late"), future)
	assert.ErrorIs(t, err, ErrSessionEnded, "an expired guest can't be linked")
	var plan string
	require.NoError(t, db.sql.QueryRow(`EXPLAIN QUERY PLAN SELECT id FROM players WHERE `+guest+` AND last_seen < ? AND id > ? ORDER BY id LIMIT ?`, 0, 0, 1).Scan(new(int), new(int), new(int), &plan))
	assert.Contains(t, plan, "USING INDEX", "expiry reads only players without Discord")
	assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM players WHERE id=? AND last_seen IS NULL AND money=0`, remembered.ID))
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM players WHERE id IN (?, ?)`, forgotten.ID, partner.ID))
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM duels WHERE id=?`, dropped))
	riders, _, err := db.Directory(0, 10)
	require.NoError(t, err)
	var listed []int64
	for _, r := range riders {
		listed = append(listed, r.ID)
	}
	assert.ElementsMatch(t, []int64{d, fresh.ID}, listed)
	stale, err = db.StaleGuests(future, 0, 10)
	require.NoError(t, err)
	assert.Empty(t, stale, "an expired guest kept for history never expires again")
	assert.Equal(t, 0, count(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`))
}

// Linking and expiry are serialized by SQLite and each checks the guest again inside its
// transaction, so a guest is either linked with all its progress or expired, never both.
func TestLinkingKeepsAChosenGuestName(t *testing.T) {
	db := openDB(t)
	p, hash := newGuest(t, db)
	_, err := db.SetNickname(p.ID, "Coral Hare", false)
	require.NoError(t, err)
	_, err = db.LinkGuest(p.ID, hash, Identity{ID: "1", Name: "Ana (@ana)", Username: "ana", DisplayName: "Ana"}, []byte("linked"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	// The guest's connection saves after linking, still showing its generated name.
	saved := p
	p.Money++
	require.NoError(t, db.Update(saved, p))
	linked, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, "Coral Hare", linked.Name)

	other, hash := newGuest(t, db)
	_, err = db.LinkGuest(other.ID, hash, Identity{ID: "2", Name: "Ben (@ben)", Username: "ben", DisplayName: "Ben"}, []byte("linked-2"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	saved = other
	other.Money++
	require.NoError(t, db.Update(saved, other))
	linked, err = db.Load(other.ID)
	require.NoError(t, err)
	assert.Equal(t, "Ben", linked.Name, "a save racing the link never stores the generated name")
}

func TestLinkingAndExpiryNeverBothWin(t *testing.T) {
	db := openDB(t)
	future := time.Now().Add(time.Hour)
	outcomes := map[bool]int{}
	defer func() { t.Logf("expired: %d, linked: %d", outcomes[true], outcomes[false]) }()
	for i := range 40 {
		p, hash := newGuest(t, db)
		var wg sync.WaitGroup
		var owner int64
		var linkErr, deleteErr error
		var deleted bool
		wg.Go(func() {
			owner, linkErr = db.LinkGuest(p.ID, hash, Identity{ID: fmt.Sprint(i)}, []byte(fmt.Sprint("linked-", i)), future)
		})
		wg.Go(func() {
			time.Sleep(time.Duration(i) * 5 * time.Microsecond) // Sometimes first, sometimes second.
			deleted, deleteErr = db.DeleteGuest(p.ID, future)
		})
		wg.Wait()
		require.NoError(t, deleteErr)
		require.Zero(t, owner)
		outcomes[deleted]++
		if deleted {
			require.ErrorIs(t, linkErr, ErrSessionEnded)
			assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM players WHERE discord_id=?`, fmt.Sprint(i)))
			continue
		}
		require.NoError(t, linkErr)
		linked, err := db.Load(p.ID)
		require.NoError(t, err)
		// Without a Discord name that fits, it is named like any such Discord rider.
		p.Name = fmt.Sprintf("Rider %d", p.ID)
		assert.Equal(t, p, linked, "a linked guest keeps everything")
		assert.Equal(t, 1, count(t, db, `SELECT COUNT(*) FROM players WHERE id=? AND name=''`, p.ID))
	}
	var linked int64
	require.NoError(t, db.sql.Get(&linked, `SELECT COUNT(*) FROM players WHERE discord_id IS NOT NULL`))
	assert.Equal(t, [2]int64{0, linked}, [2]int64{db.Guests(), db.Accounts()})
	assert.Equal(t, 0, count(t, db, `SELECT COUNT(*) FROM pragma_foreign_key_check`))
}
