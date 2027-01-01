package storage

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jmoiron/sqlx"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"

	"lowtide/internal/game"
)

// oldDatabase creates a database at an earlier schema version and runs seed in it.
func oldDatabase(t *testing.T, path string, version int, seed string) {
	t.Helper()
	db, err := sqlx.Open("sqlite", path)
	require.NoError(t, err)
	defer db.Close()
	tx, err := db.Beginx()
	require.NoError(t, err)
	for _, m := range migrations[:version] {
		require.NoError(t, m(tx))
	}
	_, err = tx.Exec(seed + fmt.Sprintf(";PRAGMA user_version=%d", version))
	require.NoError(t, err)
	require.NoError(t, tx.Commit())
}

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
	a.Bag[1], a.Bag[3], a.Bag[4] = 7, 2, 1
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
	assert.EqualValues(t, 1, db.Accounts(), "racing logins create one account")
}

func TestAccountsCountNewPlayersAndSurviveReopening(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	assert.Zero(t, db.Accounts())
	later := time.Now().Add(time.Hour)
	_, err = db.Login(Identity{ID: "1", Name: "ana"}, []byte("a1"), later)
	require.NoError(t, err)
	_, err = db.Login(Identity{ID: "1", Name: "ana"}, []byte("a2"), later)
	require.NoError(t, err)
	assert.EqualValues(t, 1, db.Accounts(), "a returning player isn't a new account")
	_, err = db.Login(Identity{ID: "2", Name: "ben"}, []byte("b1"), later)
	require.NoError(t, err)
	_, err = db.Login(Identity{ID: "3", Name: "cy"}, []byte("b1"), later)
	require.Error(t, err, "a reused session token rolls the login back")
	assert.EqualValues(t, 2, db.Accounts(), "a rolled-back account isn't counted")
	_, err = db.sql.Exec("INSERT INTO players(name) VALUES ('test rider')")
	require.NoError(t, err)
	require.NoError(t, db.Close())

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	assert.EqualValues(t, 2, db.Accounts(), "a rider without Discord isn't an account")
}

func TestVisitsResumeAndLegacySaveKnowsCurrentDistrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atlas.db")
	oldDatabase(t, path, 4, `INSERT INTO players(id, discord_id, state) VALUES (2, '2', '{"Pos":{"Map":8,"X":8,"Y":13},"Money":99}')`)
	db, err := Open(path)
	require.NoError(t, err)
	p, err := db.Load(login(t, db, Identity{ID: "1", Name: "visitor"}))
	require.NoError(t, err)
	p.Enter(game.Pos{Map: 1, X: 1, Y: 12})
	p.Enter(game.Pos{Map: 2, X: 1, Y: 12})
	require.NoError(t, db.Save(p))
	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	saved, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, p.Visits, saved.Visits)
	assert.EqualValues(t, 7, saved.Visits)
	legacy := int64(2)
	saved, err = db.Load(legacy)
	require.NoError(t, err)
	assert.EqualValues(t, 1<<4, saved.Visits)
	assert.Equal(t, 99, saved.Money)
	assert.Equal(t, game.Pos{Map: 8, X: 8, Y: 13}, saved.Pos)
}

// An anonymous version-1 database keeps every rider; they are unreachable until linked.
func TestMigrateAnonymousRidersAndLink(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v1.db")
	oldDatabase(t, path, 1, `INSERT INTO players(id, token_hash, state) VALUES
		(4, x'01', '{"Name":"Rider 4","Money":174,"Party":[{"Species":1,"Level":7}]}'),
		(5, x'02', '{}')`)

	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	players, err := db.Players()
	require.NoError(t, err)
	require.Len(t, players, 2)
	assert.Equal(t, Summary{ID: 4, Name: game.GuestName(4), Party: 1, Money: 174}, players[0], "unlinked riders are named like guests")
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
	assert.Equal(t, "Rider 4", p.Name, "a linked rider without a name is named after its ID")
	var version int
	require.NoError(t, db.sql.QueryRow("PRAGMA user_version").Scan(&version))
	assert.Equal(t, len(migrations), version)
}

func TestNicknameMigrationDoesNotGuessDiscordNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v8.db")
	oldDatabase(t, path, 8, `
		INSERT INTO players(id, discord_id, discord_name, name, money)
		VALUES (4, '900', 'Old display (@handle)', 'Existing name', 174);
		INSERT INTO sessions(token_hash, player_id, expires) VALUES (x'01', 4, 4102444800);`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	s, err := db.Session([]byte{1}, time.Now())
	require.NoError(t, err)
	assert.EqualValues(t, 4, s.PlayerID)
	assert.Equal(t, "Old display (@handle)", s.DiscordName)
	p, err := db.Load(s.PlayerID)
	require.NoError(t, err)
	assert.Equal(t, "Existing name", p.Name)
	assert.Equal(t, 174, p.Money)
	_, err = db.SetNickname(p.ID, "", true)
	require.ErrorIs(t, err, ErrDiscordNameUnknown)

	_, err = db.SetNickname(p.ID, "New nickname", false)
	require.NoError(t, err)
	assert.Equal(t, p.ID, login(t, db, Identity{ID: "900", Name: "Current (@new)", Username: "new", DisplayName: "Current"}))
	current, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, "New nickname", current.Name)
	name, err := db.SetNickname(p.ID, "", true)
	require.NoError(t, err)
	assert.Equal(t, "Current", name)
}

// Guests were stored as "Rider <id>"; that default becomes their generated name, and
// chosen names, and Discord accounts, are unchanged.
func TestGuestNameMigrationClearsOnlyDefaultGuestNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v13.db")
	oldDatabase(t, path, 13, `
		INSERT INTO players(id, discord_id, name, last_seen) VALUES
			(7, NULL, 'Rider 7', 1), (8, NULL, 'Rider 99', 1), (9, NULL, 'Bob', 1), (10, '900', 'Rider 10', 1), (11, NULL, 'Rider 11', NULL);
		INSERT INTO player_positions(player_id, map, x, y, dir) VALUES (7, 0, 6, 12, 0), (8, 0, 6, 12, 0), (9, 0, 6, 12, 0), (10, 0, 6, 12, 0);`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	for id, want := range map[int64]string{7: game.GuestName(7), 8: "Rider 99", 9: "Bob", 10: "Rider 10"} {
		p, err := db.Load(id)
		require.NoError(t, err)
		assert.Equal(t, want, p.Name, "player %d", id)
		require.NoError(t, db.Save(p))
	}
	var stored []string
	require.NoError(t, db.sql.Select(&stored, `SELECT name FROM players ORDER BY id`))
	assert.Equal(t, []string{"", "Rider 99", "Bob", "Rider 10", ""}, stored, "saving never stores a default name")
	summary, err := db.Summary(11)
	require.NoError(t, err)
	assert.Equal(t, game.GuestName(11), summary.Name, "an expired guest kept for duel history too")
}

func TestOpenExplainsAnUnwritableDirectory(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can write to any directory")
	}
	dir := t.TempDir()
	require.NoError(t, os.Chmod(dir, 0o500))
	t.Cleanup(func() { os.Chmod(dir, 0o700) })
	_, err := Open(filepath.Join(dir, "lowtide.db"))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "can't write to "+dir)
	assert.Contains(t, err.Error(), "-wal and -shm")

	require.NoError(t, os.Chmod(dir, 0o700))
	db, err := Open(filepath.Join(dir, "lowtide.db"))
	require.NoError(t, err, "a missing database is created")
	defer db.Close()
	players, err := db.Players()
	require.NoError(t, err)
	assert.Empty(t, players)
}

func TestFlyingLessonMigrationQueuesPastLessons(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v9.db")
	oldDatabase(t, path, 9, `
		INSERT INTO players(id, discord_id, discord_name, name) VALUES (4, '900', 'Rider', 'Rider');
		INSERT INTO player_monsters(player_id, id, species, level, xp, hp, party_slot) VALUES (4, 1, 47, 10, 0, 30, 0);
		INSERT INTO monster_moves(player_id, monster_id, move, slot, pp) VALUES
			(4, 1, 40, 0, 10), (4, 1, 55, 1, 20), (4, 1, 43, 2, 10), (4, 1, 42, 3, 10);`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	p, err := db.Load(4)
	require.NoError(t, err)
	kite := p.Party[0]
	assert.Equal(t, []int{40, 55, 43, 42}, kite.Moves())
	assert.Equal(t, []int{56}, kite.PendingMoveIDs(), "Downburst is Kite's only unlearned Flying lesson at or below level 10")
	for _, l := range game.Dex[47].Lessons {
		assert.Equal(t, l.Level <= 10 && game.Moves[l.Move].Type == game.Flying && l.Move != 55, kite.HasPending(l.Move), "move %d", l.Move)
	}
}

func TestNewPlayersStartWithOneSnareAndExistingSavesKeepTheirs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	rider := login(t, db, Identity{ID: "1001", Name: "anna"})
	guest, err := db.CreateGuest([]byte("guest-token"), time.Now().Add(time.Hour))
	require.NoError(t, err)
	for _, id := range []int64{rider, guest} {
		p, err := db.Load(id)
		require.NoError(t, err)
		assert.Equal(t, 1, p.Bag[0], "player %d starts with one Snare", id)
	}

	spent, err := db.Load(rider)
	require.NoError(t, err)
	spent.Bag[0] = 0
	require.NoError(t, db.Save(spent))
	require.NoError(t, db.Close())
	reopened, err := Open(path)
	require.NoError(t, err)
	defer reopened.Close()
	assert.Equal(t, rider, login(t, reopened, Identity{ID: "1001", Name: "anna"}))
	got, err := reopened.Load(rider)
	require.NoError(t, err)
	assert.Zero(t, got.Bag[0], "signing in again grants no Snare")
}
