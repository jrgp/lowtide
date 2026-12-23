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
	_ "modernc.org/sqlite"

	"lowtide/internal/game"
)

func login(t *testing.T, db *DB, who Identity) int64 {
	t.Helper()
	id, err := db.Login(who, []byte(fmt.Sprintf("token-%s-%d", who.ID, time.Now().UnixNano())), time.Now().Add(time.Hour))
	require.NoError(t, err)
	return id
}

func TestReopenAndIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	aid := login(t, db, Identity{ID: "1001", Name: "anna", DisplayName: "Anna"})
	bid := login(t, db, Identity{ID: "1002", Name: "ben", DisplayName: ""})
	require.NotEqual(t, aid, bid)
	a, err := db.Load(aid)
	require.NoError(t, err)
	assert.Equal(t, "Anna", a.Name)
	_, err = a.Act(game.ActStarter, 0, 0, time.Now())
	require.NoError(t, err)
	require.Len(t, a.Party, 1)
	a.Pos = game.Pos{Map: 3, X: 10, Y: 11}
	a.Bag[1] = 7
	a.Badges[0] = true
	a.Party[0].HP = 4
	a.Party[0].PP[1] = 2
	require.NoError(t, db.Save(a))
	require.NoError(t, db.Close())
	reopened, err := Open(path)
	require.NoError(t, err)
	defer reopened.Close()
	assert.Equal(t, aid, login(t, reopened, Identity{ID: "1001", Name: "anna-renamed", DisplayName: "Someone Else"}),
		"a renamed Discord account keeps its player")
	got, err := reopened.Load(aid)
	require.NoError(t, err)
	assert.Equal(t, "Anna", got.Name, "the in-game name is only set when the player is created")
	assert.Equal(t, a.Pos, got.Pos)
	assert.Equal(t, a.Bag, got.Bag)
	assert.Equal(t, a.Badges, got.Badges)
	assert.Equal(t, a.Party, got.Party)
	other, err := reopened.Load(bid)
	require.NoError(t, err)
	assert.Equal(t, fmt.Sprintf("Rider %d", bid), other.Name)
	assert.Empty(t, other.Party)
	_, err = reopened.Load(999)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestSessionsExpireAndRevoke(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	now := time.Now()
	id, err := db.Login(Identity{ID: "42", Name: "kai"}, []byte("live"), now.Add(time.Hour))
	require.NoError(t, err)
	_, err = db.Login(Identity{ID: "42", Name: "kai"}, []byte("old"), now.Add(-time.Second))
	require.NoError(t, err)
	s, err := db.Session([]byte("live"), now)
	require.NoError(t, err)
	assert.Equal(t, id, s.PlayerID)
	assert.Equal(t, "kai", s.DiscordName)
	_, err = db.Session([]byte("old"), now)
	assert.ErrorIs(t, err, sql.ErrNoRows, "expired")
	n, err := db.DeleteExpiredSessions(now)
	require.NoError(t, err)
	assert.EqualValues(t, 1, n)
	require.NoError(t, db.Revoke([]byte("live")))
	_, err = db.Session([]byte("live"), now)
	assert.ErrorIs(t, err, sql.ErrNoRows, "revoked")
	_, err = db.Load(id)
	assert.NoError(t, err, "ending sessions never removes the player")
}

func TestDuelResultIsAtomicAndIdempotent(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	a, err := db.Load(login(t, db, Identity{ID: "1", Name: "Anna"}))
	require.NoError(t, err)
	b, err := db.Load(login(t, db, Identity{ID: "2", Name: "Ben"}))
	require.NoError(t, err)
	a.Duels = game.DuelStats{Wins: 1, Completed: 1}
	b.Duels = game.DuelStats{Losses: 1, Completed: 1}
	require.ErrorIs(t, db.SaveDuel("match", a, game.Player{ID: b.ID + 1}), sql.ErrNoRows)
	reloaded, err := db.Load(a.ID)
	require.NoError(t, err)
	assert.Empty(t, reloaded.Duels)
	require.NoError(t, db.SaveDuel("match", a, b), "the failed transaction must leave no ledger row")
	a.Duels.Wins++
	b.Duels.Losses++
	require.ErrorIs(t, db.SaveDuel("match", a, b), ErrDuelRecorded, "a retried result is never applied twice")
	reloaded, err = db.Load(a.ID)
	require.NoError(t, err)
	assert.Equal(t, game.DuelStats{Wins: 1, Completed: 1}, reloaded.Duels)
	reloaded, err = db.Load(b.ID)
	require.NoError(t, err)
	assert.Equal(t, game.DuelStats{Losses: 1, Completed: 1}, reloaded.Duels)
}

func TestConcurrentLoginsCreateOnePlayer(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	ids := make([]int64, 16)
	var wg sync.WaitGroup
	for i := range ids {
		wg.Go(func() {
			id, err := db.Login(Identity{ID: "7", Name: "sam"}, []byte{byte(i)}, time.Now().Add(time.Hour))
			assert.NoError(t, err)
			ids[i] = id
		})
	}
	wg.Wait()
	for _, id := range ids {
		assert.Equal(t, ids[0], id)
	}
	players, err := db.Players()
	require.NoError(t, err)
	assert.Len(t, players, 1)
}

func TestVisitsResumeAndLegacySaveKnowsCurrentDistrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atlas.db")
	db, err := Open(path)
	require.NoError(t, err)
	p, err := db.Load(login(t, db, Identity{ID: "1", Name: "visitor"}))
	require.NoError(t, err)
	p.Enter(game.Pos{Map: 1, X: 1, Y: 12})
	p.Enter(game.Pos{Map: 2, X: 1, Y: 12})
	require.NoError(t, db.Save(p))
	legacy := login(t, db, Identity{ID: "2", Name: "legacy"})
	_, err = db.sql.Exec(`UPDATE players SET state=? WHERE id=?`, `{"Pos":{"Map":8,"X":8,"Y":13},"Money":99}`, legacy)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	saved, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, p.Visits, saved.Visits)
	assert.EqualValues(t, 7, saved.Visits)
	saved, err = db.Load(legacy)
	require.NoError(t, err)
	assert.EqualValues(t, 1<<4, saved.Visits)
	assert.Equal(t, 99, saved.Money)
	assert.Equal(t, game.Pos{Map: 8, X: 8, Y: 13}, saved.Pos)
}

// An anonymous version-1 database keeps every rider; they are unreachable until linked.
func TestMigrateAnonymousRidersAndLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	raw, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = raw.Exec(migrations[0] + `INSERT INTO players(id, token_hash, state) VALUES
		(4, x'01', '{"Name":"Rider 4","Money":174,"Party":[{"Species":1,"Level":7}]}'),
		(5, x'02', '{}');
		PRAGMA user_version=1;`)
	require.NoError(t, err)
	require.NoError(t, raw.Close())

	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	players, err := db.Players()
	require.NoError(t, err)
	require.Len(t, players, 2)
	assert.Equal(t, Summary{ID: 4, Name: "Rider 4", Party: 1, Money: 174}, players[0])
	assert.Empty(t, players[1].DiscordID)

	require.NoError(t, db.Link(4, "900"))
	assert.ErrorIs(t, db.Link(4, "901"), ErrLinked)
	assert.ErrorContains(t, db.Link(5, "900"), "already plays as player 4")
	assert.ErrorIs(t, db.Link(99, "902"), sql.ErrNoRows)
	assert.EqualValues(t, 4, login(t, db, Identity{ID: "900", Name: "owner", DisplayName: "Owner"}))

	// Signing in before linking leaves an empty rider, which linking replaces without deleting.
	fresh, err := db.Login(Identity{ID: "903", Name: "newcomer"}, []byte("early"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	require.NoError(t, db.Link(5, "903"))
	_, err = db.Session([]byte("early"), time.Now())
	assert.ErrorIs(t, err, sql.ErrNoRows, "the empty rider's browser must sign in again")
	assert.EqualValues(t, 5, login(t, db, Identity{ID: "903", Name: "newcomer"}))
	_, err = db.Load(fresh)
	assert.NoError(t, err)
	p, err := db.Load(4)
	require.NoError(t, err)
	assert.Equal(t, 174, p.Money)
	assert.Equal(t, "Rider 4", p.Name, "linking keeps the existing rider name")
	var version int
	require.NoError(t, db.sql.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, len(migrations), version)
}
