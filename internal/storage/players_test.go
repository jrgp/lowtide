package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

// legacySave uses every field of the pre-relational JSON save.
const legacySave = `{"Name":"Mara","Appearance":3,"Pos":{"Map":2,"X":5,"Y":6},"Dir":1,
	"Party":[{"ID":1,"Species":0,"Level":5,"XP":12,"HP":20,"PP":[30,20,0,0]},
		{"ID":3,"Species":2,"Level":9,"HP":0,"PP":[5,0,7,0],"Learned":[3,0,8,0],"Pending":16,"Combat":{"Attack":1,"Condition":2,"Actions":1}}],
	"Storage":[{"ID":2,"Species":1,"Level":3,"HP":15,"PP":[25,0,0,0],"Learned":[1,0,0,0]}],
	"NextID":4,"Money":321,"Bag":[2,0,5],"Badges":[true,false,true],"Visits":5,"Seen":72,"Caught":64,
	"Duels":{"Wins":1,"Losses":2,"Completed":3},"Respawn":{"Map":2,"X":7,"Y":11},"RespawnDir":3,
	"ReadyAt":[[0,0],[0,1999999999]],"Turn":17,
	"Battle":{"Wild":true,"Title":"Wild Pogo","Foes":[{"ID":0,"Species":9,"Level":3,"HP":4,"PP":[25,0,0,0]}],"Log":["Wild Pogo appeared!"]},
	"DuelResult":{"Text":"Reconnect time expired."}}`

func TestSplitPlayerStateKeepsEverySave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v4.db")
	oldDatabase(t, path, 4, `
		INSERT INTO players(id, discord_id, discord_name, state) VALUES (8, '800', 'mara', '`+legacySave+`'), (9, '900', 'rook', '{}');
		INSERT INTO sessions(token_hash, player_id, expires) VALUES (x'aa', 8, 4000000000);
		INSERT INTO duels(id, match_key, started, finished, turns, reason) VALUES (41, 'm41', 1, 2, 3, 'disconnect');
		INSERT INTO duel_sides VALUES (8, 41, 9, -1, 0, 0, '[]'), (9, 41, 8, 1, 0, 0, '[]')`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()

	want, _, err := decodeSave([]byte(legacySave))
	require.NoError(t, err)
	want.ID, want.UnseenDuel = 8, 41
	// The first monster's moves came from its species; they're now recorded.
	for i, id := range want.Party[0].Moves() {
		want.Party[0].Learned[i] = id + 1
	}
	got, err := db.Load(8)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.EqualValues(t, 1|1<<1|1<<2|1<<6, got.Caught, "the collection is filled in from the party and storage")
	assert.Equal(t, []int{4}, ids(got.Party[1].Pending))

	empty, err := db.Load(9)
	require.NoError(t, err)
	assert.Equal(t, "Rider 9", empty.Name)
	session, err := db.Session([]byte{0xaa}, time.Now())
	require.NoError(t, err)
	assert.Equal(t, int64(8), session.PlayerID)
	assert.Equal(t, "mara", session.DiscordName)
	players, err := db.Players()
	require.NoError(t, err)
	assert.Equal(t, Summary{ID: 8, DiscordID: "800", DiscordName: "mara", Name: "Mara", Party: 2, Stored: 1, Money: 321, Badges: 2}, players[0])

	before := changes(t, db)
	require.NoError(t, db.Save(got))
	assert.Equal(t, before, changes(t, db), "saving an unchanged player writes nothing")
	var columns int
	require.NoError(t, db.sql.Get(&columns, "SELECT COUNT(*) FROM pragma_table_info('players') WHERE name='state'"))
	assert.Zero(t, columns, "the JSON column is gone")
	_, err = db.sql.Exec("INSERT INTO player_badges VALUES (99, 0)")
	assert.ErrorContains(t, err, "FOREIGN KEY", "foreign keys are enforced after migrating")
}

func changes(t *testing.T, db *DB) int {
	t.Helper()
	var n int
	require.NoError(t, db.sql.Get(&n, "SELECT total_changes()"))
	return n
}

func TestSaveWritesOnlyChangedRows(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	p, err := db.Load(login(t, db, Identity{ID: "1", Name: "ana", DisplayName: "Ana"}))
	require.NoError(t, err)
	_, err = p.Act(game.ActStarter, 0, 0, time.Now())
	require.NoError(t, err)
	p.Party = append(p.Party, p.Party[0], p.Party[0])
	p.Party[1].ID, p.Party[1].Species, p.Party[2].ID, p.Party[2].Species, p.NextID = 2, 1, 3, 2, 4
	require.NoError(t, db.Save(p))

	// Odd steps save by reading the saved state first; even steps diff against a kept copy.
	n := 0
	step := func(what string, rows int, change func()) {
		t.Helper()
		saved := p.Clone()
		change()
		before := changes(t, db)
		if n++; n%2 == 0 {
			require.NoError(t, db.Update(saved, p), what)
		} else {
			require.NoError(t, db.Save(p), what)
		}
		assert.Equal(t, rows, changes(t, db)-before, what)
		loaded, err := db.Load(p.ID)
		require.NoError(t, err)
		assert.Equal(t, p, loaded, what)
	}
	step("walking", 1, func() { p.Pos.X++ })
	step("damage updates one monster row", 1, func() { p.Party[0].HP-- })
	step("using a move updates one move row", 1, func() { p.Party[0].PP[0]-- })
	step("a battle turn", 3, func() { p.Party[0].HP--; p.Party[0].PP[0]--; p.Turn++ })
	step("buying adds one inventory row", 1, func() { p.Bag[1] = 1 })
	step("earning money updates the player row", 1, func() { p.Money++ })
	step("reordering the party moves monsters between unique slots", 4, func() { p.Party[0], p.Party[2] = p.Party[2], p.Party[0] })
	step("storing a monster moves it", 2, func() { p.Storage, p.Party = p.Party[2:], p.Party[:2] })
	step("releasing a monster deletes its moves", 1+len(p.Storage[0].Moves()), func() { p.Storage = nil })

	moved := p
	moved.Pos, moved.Dir, moved.Money = game.Pos{Map: 3, X: 4, Y: 5}, 2, 0
	before := changes(t, db)
	require.NoError(t, db.SavePositions([]game.Player{moved}))
	assert.Equal(t, 1, changes(t, db)-before)
	saved, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, moved.Pos, saved.Pos)
	assert.Equal(t, p.Money, saved.Money, "saving positions writes nothing else")

	gone := p
	gone.ID, gone.Money = 99, 1
	assert.ErrorIs(t, db.Update(game.Player{ID: 99}, gone), sql.ErrNoRows)
	assert.Error(t, db.Update(p, gone), "the kept copy must be the same player's")
}

func TestImportReplacesASave(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	id := login(t, db, Identity{ID: "1", Name: "ana", DisplayName: "Ana"})
	require.ErrorContains(t, db.Import(id, []byte(legacySave)), "unseen duel")
	save := `{"Name":"Ana","Party":[{"ID":1,"Species":2,"Level":49,"HP":5,"PP":[25,0,0,0],"Learned":[1,0,0,0]}],
		"NextID":2,"Bag":[5,0,3],"Money":140,"Pos":{"Map":0,"X":7,"Y":12},"Dir":2,"Turn":1}`
	require.NoError(t, db.Import(id, []byte(save)))
	p, err := db.Load(id)
	require.NoError(t, err)
	assert.Equal(t, 49, p.Party[0].Level)
	assert.Equal(t, game.Pos{Map: 0, X: 7, Y: 12}, p.Pos)
	assert.Equal(t, [3]int{5, 0, 3}, p.Bag)
	assert.ErrorIs(t, db.Import(99, []byte(save)), sql.ErrNoRows)
}
