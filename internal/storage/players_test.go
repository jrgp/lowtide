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

// legacySave uses every field of the pre-relational JSON save.
const legacySave = `{"Name":"Mara","Appearance":3,"Pos":{"Map":2,"X":5,"Y":10},"Dir":1,
	"Party":[{"ID":1,"Species":0,"Level":5,"XP":12,"HP":20,"PP":[30,20,0,0]},
		{"ID":3,"Species":2,"Level":9,"HP":0,"PP":[5,0,7,0],"Learned":[3,0,8,0],"Pending":16,"Combat":{"Attack":1,"Condition":2,"Actions":1}}],
	"Storage":[{"ID":2,"Species":1,"Level":3,"HP":15,"PP":[25,0,0,0],"Learned":[1,0,0,0]}],
	"NextID":4,"Money":321,"Bag":[2,0,5],"Badges":[true,false,true],"Visits":5,"Seen":72,"Caught":64,
	"Duels":{"Wins":1,"Losses":2,"Completed":3},"Respawn":{"Map":2,"X":4,"Y":9},"RespawnDir":3,
	"ReadyAt":[[0,0],[0,1999999999]],"Turn":17,
	"Battle":{"Wild":true,"Title":"Wild Pogo","Trainer":-1,"Foes":[{"ID":0,"Species":9,"Level":3,"HP":4,"PP":[25,0,0,0],"Combat":{"Speed":-1,"Condition":1}}],
		"Log":["Pogo used Kick.",""],"Hitters":[3,1]},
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
	// The respawn in front of Key Largo's old outdoor nurse moves across her counter in the clinic.
	clinic, moved := game.RelocateRespawn(*want.Respawn)
	require.True(t, moved)
	assert.Equal(t, game.RoomOf(2, "clinic"), clinic.Map)
	want.Respawn = &clinic
	// The first monster's moves came from its species; they're now recorded.
	for _, m := range []*game.Monster{&want.Party[0], &want.Battle.Foes[0]} {
		for i, id := range m.Moves() {
			m.Learned[i] = id + 1
		}
	}
	got, err := db.Load(8)
	require.NoError(t, err)
	assert.Equal(t, want, got)
	assert.Equal(t, [7]bool{true, false, true}, got.Badges, "legacy badge indexes remain Water, Grass, Fire")
	assert.EqualValues(t, 1|1<<1|1<<2|1<<6, got.Caught, "the collection is filled in from the party and storage")
	assert.Empty(t, got.GymRecords, "legacy battles are not backfilled as gym records")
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

	require.NoError(t, db.Save(got), "the moved respawn is written once")
	before := changes(t, db)
	require.NoError(t, db.Save(got))
	assert.Equal(t, before, changes(t, db), "saving an unchanged player writes nothing")
	var columns int
	require.NoError(t, db.sql.Get(&columns, "SELECT COUNT(*) FROM pragma_table_info('players') WHERE name='state'"))
	assert.Zero(t, columns, "the JSON column is gone")
	_, err = db.sql.Exec("INSERT INTO player_badges VALUES (99, 0)")
	assert.ErrorContains(t, err, "FOREIGN KEY", "foreign keys are enforced after migrating")
}

func TestGymRecordsAndRematchBattlesPersistAcrossRestart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "gyms.db")
	db, err := Open(path)
	require.NoError(t, err)
	id := login(t, db, Identity{ID: "gym-records", Name: "rider", DisplayName: "Rider"})
	p, err := db.Load(id)
	require.NoError(t, err)
	p.Party = []game.Monster{game.NewRematchMonster(64, 45)}
	p.Badges = [7]bool{true, true, true, true, true, true, true}
	p.GymRecords[0] = game.GymRecord{
		Wins: 2, Losses: 1, CurrentStreak: 1, LongestStreak: 2,
		Recent: []string{"W", "L", "W"},
	}
	p.Pos = game.Pos{Map: 7, X: 8, Y: 5}
	p.Battle = &game.Battle{
		Title: "Captain Rio", Trainer: 1, Badge: 1, Prize: 2_500, Rematch: true,
		Foes: []game.Monster{
			game.NewRematchMonster(64, 45),
			game.NewRematchMonster(68, 46),
		},
	}
	p.Battle.Foes[0].HP--
	p.Battle.Foes[0].PP[0]--
	require.NoError(t, db.Save(p))
	require.NoError(t, db.Close())

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	got, err := db.Load(id)
	require.NoError(t, err)
	assert.Equal(t, p.GymRecords, got.GymRecords)
	require.NotNil(t, got.Battle)
	assert.True(t, got.Battle.Rematch)
	assert.Equal(t, p.Battle.Foes, got.Battle.Foes, "opponent moves, damage and PP resume exactly")
	before := changes(t, db)
	require.NoError(t, db.Save(got))
	assert.Equal(t, before, changes(t, db), "an unchanged record row is not rewritten")
}

func TestLegacyFlyingGymFoesAndOwnedMonstersReload(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "former-ground-gym.db"))
	require.NoError(t, err)
	defer db.Close()
	id := login(t, db, Identity{ID: "old-gym", Name: "rider", DisplayName: "Rider"})
	for _, tc := range []struct {
		name, battle string
		moves        []int
		level        int
	}{
		{"ordinary", `"Foes":[{"Species":51,"Level":30,"HP":120,"PP":[2,3,4,5]},
			{"Species":71,"Level":31,"HP":167,"PP":[25,20,12,6]},
			{"Species":55,"Level":32,"HP":168,"PP":[25,20,12,12]}]`, []int{40, 55, 41, 57}, 30},
		{"rematch", `"Rematch":true,"Foes":[{"Species":51,"Level":53,"HP":178,"PP":[2,3,4,5],"Learned":[42,58,59,60]},
			{"Species":55,"Level":54,"HP":256,"PP":[12,12,12,6],"Learned":[57,58,59,60]}]`, []int{41, 57, 58, 59}, 53},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, _, err := decodeSave([]byte(`{"Name":"Rider","Pos":{"Map":23,"X":8,"Y":5},"NextID":8,"Turn":9,
				"Party":[{"ID":7,"Species":51,"Level":21,"XP":47,"HP":0,"PP":[2,3,4,5],"Learned":[41,56,42,58]}],
				"Badges":[true,true,true,true,true,true,true],"GymRecords":[{},{},{},{},{"Wins":2,"Recent":["W","W"]}],
				"SeenHigh":128,"CaughtHigh":128,"Battle":{"Title":"Rafe Calder","Trainer":1,"Badge":5,"Prize":930,` + tc.battle + `}}`))
			require.NoError(t, err)
			p.ID = id
			require.NoError(t, db.Save(p))
			got, err := db.Load(id)
			require.NoError(t, err)
			assert.Equal(t, p.Party, got.Party)
			assert.True(t, got.CaughtSpecies(51))
			assert.True(t, got.CaughtSpecies(71))
			assert.True(t, got.Badges[4])
			assert.Equal(t, p.GymRecords[4], got.GymRecords[4])
			assert.Equal(t, p.Pos, got.Pos)
			require.NotNil(t, got.Battle)
			assert.Equal(t, tc.moves, got.Battle.Foes[0].Moves())
			assert.Equal(t, tc.level, got.Battle.Foes[0].Level)
			assert.Equal(t, [4]int{2, 3, 4, 5}, got.Battle.Foes[0].PP)
			for i, foe := range got.Battle.Foes {
				assert.Equal(t, p.Battle.Foes[i].Species, foe.Species, "saved lineup, not the new trainer lineup")
				assert.Equal(t, p.Battle.Foes[i].PP, foe.PP)
			}
			before := changes(t, db)
			require.NoError(t, db.Save(got))
			assert.Equal(t, before, changes(t, db))
		})
	}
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
	step("buying a Buff Tonic adds one inventory row", 1, func() { p.Bag[3] = 1 })
	step("buying a Cordial adds one inventory row", 1, func() { p.Bag[4] = 1 })
	step("earning money updates the player row", 1, func() { p.Money++ })
	step("high species and move IDs roundtrip", 2, func() {
		p.SeenHigh, p.CaughtHigh = uint64(1)<<15, uint64(1)<<15
		p.Party[0].PendingHigh = uint64(1) << (83 - 64)
	})
	require.True(t, p.SeenSpecies(79))
	require.True(t, p.CaughtSpecies(79))
	require.True(t, p.Party[0].HasPending(83))

	// A battle's scalars share the players row that every action already updates.
	foe := func(species, level int) game.Monster {
		m := game.Monster{Species: species, Level: level}
		for i, id := range m.Moves() {
			m.Learned[i] = id + 1
		}
		m.Heal()
		return m
	}
	step("starting a battle adds its opponents", 3, func() {
		p.Battle = &game.Battle{Title: "Trainer Dale", Trainer: 1, Prize: 65, Foes: []game.Monster{foe(9, 4), foe(13, 5)},
			Log: []string{"Trainer Dale challenges you!"}}
		p.Turn++
	})
	step("a battle turn updates the player, both monsters and one move", 4, func() {
		b := p.Battle
		b.Foes[0].HP -= 3
		b.Foes[0].Combat.Speed = -1
		p.Party[0].HP--
		p.Party[0].PP[0]--
		b.Hitters = []int{p.Party[0].ID}
		b.Log = []string{"Smog used Ember.", ""}
		p.Turn++
	})
	step("a second hitter updates its monster row", 2, func() {
		p.Battle.Active = 1
		p.Battle.Hitters = append(p.Battle.Hitters, p.Party[1].ID)
		p.Turn++
	})
	step("the next opponent clears the hitters", 4, func() {
		b := p.Battle
		b.Foes[0].HP, b.Enemy, b.Hitters = 0, 1, nil
		p.Turn++
	})
	step("ending the battle removes its opponents", 3, func() { p.Battle = nil; p.Turn++ })

	invalid := p.Clone()
	invalid.Battle = &game.Battle{Title: "Wild Pogo", Wild: true, Foes: []game.Monster{foe(9, 3)}}
	invalid.Battle.Foes[0].Learned[0] = 40
	assert.ErrorContains(t, db.Save(invalid), "opposing monster", "an opponent's moves must follow from its species")
	invalid.Battle = &game.Battle{Title: "Duel", Duel: true}
	assert.Error(t, db.Save(invalid), "duels are never saved as battles")
	invalid.Battle = &game.Battle{Title: "Wild Pogo", Wild: true, Foes: []game.Monster{foe(9, 3)}, Hitters: []int{77}}
	assert.ErrorContains(t, db.Save(invalid), "hitter")
	step("reordering the party moves monsters between unique slots", 4, func() { p.Party[0], p.Party[2] = p.Party[2], p.Party[0] })
	step("storing a monster moves it", 2, func() { p.Storage, p.Party = p.Party[2:], p.Party[:2] })
	step("releasing a monster deletes its moves", 1+len(p.Storage[0].Moves())+len(p.Storage[0].PendingMoveIDs()), func() { p.Storage = nil })

	moved := p
	moved.Pos, moved.Dir, moved.Money = game.Pos{Map: 3, X: 4, Y: 6}, 2, 0
	before := changes(t, db)
	require.NoError(t, db.SavePositions([]game.Player{moved}))
	assert.Equal(t, 1, changes(t, db)-before)
	saved, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, moved.Pos, saved.Pos)
	assert.Equal(t, p.Money, saved.Money, "saving positions writes nothing else")

	// A save from an older layout: lawn beside Red Grade's old road is now a rock outcrop, and the
	// old road ran past today's east edge. Both load on the nearest open tile of the same map.
	stale := saved
	stale.Pos, stale.Respawn = game.Pos{Map: 5, X: 3, Y: 10}, &game.Pos{Map: 5, X: 30, Y: 12}
	require.NoError(t, db.Update(saved, stale))
	loaded, err := db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, game.Relocate(stale.Pos), loaded.Pos)
	assert.NotEqual(t, stale.Pos, loaded.Pos)
	assert.Equal(t, 5, loaded.Pos.Map)
	require.NotNil(t, loaded.Respawn)
	assert.Equal(t, game.Relocate(*stale.Respawn), *loaded.Respawn)
	assert.Equal(t, 5, loaded.Respawn.Map)
	assert.Equal(t, saved.Visits, loaded.Visits, "discoveries are kept")

	// Saved inside the walls of Key Largo's gym.
	roofed := loaded
	roofed.Pos, roofed.Respawn = game.Pos{Map: 2, X: 25, Y: 5}, &game.Pos{Map: 2, X: 25, Y: 4}
	require.NoError(t, db.Update(loaded, roofed))
	loaded, err = db.Load(p.ID)
	require.NoError(t, err)
	assert.True(t, game.Standable(2)(loaded.Pos.X, loaded.Pos.Y), "loaded at %+v", loaded.Pos)
	assert.Equal(t, 2, loaded.Pos.Map)
	require.NotNil(t, loaded.Respawn)
	assert.True(t, game.Standable(2)(loaded.Respawn.X, loaded.Respawn.Y), "respawn at %+v", *loaded.Respawn)

	// Saved on St. Augustine's old main road, which the Castillo's moat now fills, with a
	// respawn in front of where Tahoe's nurse stood before the town became a lakeside village.
	redesigned := loaded
	redesigned.Pos, redesigned.Respawn = game.Pos{Map: 12, X: 21, Y: 11}, &game.Pos{Map: 13, X: 7, Y: 11}
	require.False(t, game.Standable(12)(21, 11))
	require.NoError(t, db.Update(loaded, redesigned))
	loaded, err = db.Load(p.ID)
	require.NoError(t, err)
	assert.Equal(t, 12, loaded.Pos.Map)
	assert.True(t, game.Standable(12)(loaded.Pos.X, loaded.Pos.Y), "loaded at %+v", loaded.Pos)
	require.NotNil(t, loaded.Respawn)
	front, _ := game.RelocateRespawn(game.Pos{Map: 13})
	assert.Equal(t, front, *loaded.Respawn, "the respawn moves in front of Tahoe's nurse")
	assert.Equal(t, game.RoomOf(13, "clinic"), loaded.Respawn.Map, "inside the Tahoe clinic")
	assert.True(t, game.Standable(loaded.Respawn.Map)(loaded.Respawn.X, loaded.Respawn.Y))

	gone := p
	gone.ID, gone.Money = 99, 1
	assert.ErrorIs(t, db.Update(game.Player{ID: 99}, gone), sql.ErrNoRows)
	assert.Error(t, db.Update(p, gone), "the kept copy must be the same player's")
}

func TestRealBattleTurnsRoundTrip(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "world.db"))
	require.NoError(t, err)
	defer db.Close()
	id := login(t, db, Identity{ID: "1", Name: "ana", DisplayName: "Ana"})
	save := `{"Name":"Ana","Party":[{"ID":1,"Species":0,"Level":30,"HP":110,"PP":[25,20,15,10],"Learned":[1,2,3,4]},
		{"ID":2,"Species":2,"Level":30,"HP":110,"PP":[25,20,0,0],"Learned":[1,3,0,0]}],"NextID":3,"Bag":[5,0,3],"Turn":1,
		"Battle":{"Title":"Trainer Dale","Trainer":1,"Prize":65,"Log":["Trainer Dale challenges you!"],
			"Foes":[{"Species":9,"Level":12,"HP":60,"PP":[25,20,0,0]},{"Species":13,"Level":14,"HP":70,"PP":[25,20,0,0]}]}}`
	require.NoError(t, db.Import(id, []byte(save)))
	p, err := db.Load(id)
	require.NoError(t, err)
	saved := p.Clone()
	now := time.Now()
	for turn := 0; p.Battle != nil && turn < 60; turn++ {
		op, arg := game.ActAttack, 0
		if turn == 1 {
			op, arg = game.ActSwitch, 2 // A second monster joins in, so the opponent's XP is shared.
		}
		if p.Party[p.Battle.Active].HP == 0 {
			op, arg = game.ActSwitch, p.Party[1-p.Battle.Active].ID
		}
		_, err := p.Act(op, arg, p.Turn, now)
		require.NoError(t, err)
		require.NoError(t, db.Update(saved, p))
		saved = p.Clone()
		loaded, err := db.Load(id)
		require.NoError(t, err)
		require.Equal(t, p, loaded, "turn %d", turn)
	}
	assert.Nil(t, p.Battle, "the battle finished")
	var foes int
	require.NoError(t, db.sql.Get(&foes, "SELECT COUNT(*) FROM battle_foes"))
	assert.Zero(t, foes)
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
	assert.Equal(t, [len(game.Items)]int{5, 0, 3, 0, 0}, p.Bag, "saves from before the Buff Tonic and Cordial have none")
	assert.ErrorIs(t, db.Import(99, []byte(save)), sql.ErrNoRows)
}

func TestSaveTradeIsAtomic(t *testing.T) {
	h := newHistory(t, "Ana", "Ben")
	saved := [2]game.Player{h.players[0], h.players[1]}
	for i := range saved {
		saved[i].Party = []game.Monster{{ID: 1, Species: i, Level: 5, HP: 20, PP: [4]int{30}}, {ID: 2, Species: 10 + i, Level: 9 + i, XP: 7, HP: 11, PP: [4]int{4, 3}, Learned: [4]int{2, 6}}}
		saved[i].NextID = 3
		saved[i].BackfillCollection()
		require.NoError(t, h.db.Save(saved[i]))
		var err error
		saved[i], err = h.db.Load(saved[i].ID)
		require.NoError(t, err)
	}
	traded := [2]game.Player{saved[0].Clone(), saved[1].Clone()}
	require.NoError(t, game.Trade(&traded[0], &traded[1], 2, 2))

	// Fault injection: Ben's new monster can't be written, so Ana's half rolls back too.
	_, err := h.db.sql.Exec(`CREATE TRIGGER no_trade BEFORE INSERT ON player_monsters WHEN NEW.player_id = ` +
		fmt.Sprint(saved[1].ID) + ` BEGIN SELECT RAISE(ABORT, 'injected failure'); END`)
	require.NoError(t, err)
	require.ErrorContains(t, h.db.SaveTrade(saved[0], traded[0], saved[1], traded[1]), "injected failure")
	for i := range saved {
		p, err := h.db.Load(saved[i].ID)
		require.NoError(t, err)
		assert.Equal(t, saved[i].Party, p.Party, "neither monster changed owners")
		assert.Equal(t, saved[i].Caught, p.Caught)
	}

	_, err = h.db.sql.Exec(`DROP TRIGGER no_trade`)
	require.NoError(t, err)
	require.NoError(t, h.db.SaveTrade(saved[0], traded[0], saved[1], traded[1]))
	for i := range saved {
		p, err := h.db.Load(saved[i].ID)
		require.NoError(t, err)
		assert.Equal(t, traded[i].Party, p.Party)
		assert.Equal(t, 4, p.NextID)
		assert.True(t, p.CaughtSpecies(11-i), "the received species is collected")
		assert.True(t, p.CaughtSpecies(10+i), "the traded-away species stays collected")
	}
	assert.Equal(t, 11, traded[0].Party[1].Species)
	assert.Equal(t, game.Monster{ID: 3, Species: 11, Level: 10, XP: 7, HP: 11, PP: [4]int{4, 3}, Learned: [4]int{2, 6},
		Origin: game.Origin{Kind: game.OriginTraded, From: "Ben"}}, traded[0].Party[1])
}

// A Buzz caught while it still learned Grass moves keeps them, with no migration,
// through saving, loading and trading.
func TestGrandfatheredMovesSurviveSaveAndTrade(t *testing.T) {
	h := newHistory(t, "Ana", "Ben")
	legacy := game.Monster{ID: 2, Species: 26, Level: 21, HP: 30, PP: [4]int{20, 16, 9, 12}, Learned: [4]int{31, 34, 37, 35}}
	for i := range h.players {
		h.players[i].Party = []game.Monster{{ID: 1, Species: i, Level: 5, HP: 20, PP: [4]int{30}}}
		h.players[i].NextID = 2
	}
	h.players[0].Party = append(h.players[0].Party, legacy)
	h.players[0].NextID = 3
	var saved [2]game.Player
	for i, p := range h.players {
		require.NoError(t, h.db.Save(p))
		var err error
		saved[i], err = h.db.Load(p.ID)
		require.NoError(t, err)
	}
	require.Equal(t, legacy, saved[0].Party[1])
	traded := [2]game.Player{saved[0].Clone(), saved[1].Clone()}
	require.NoError(t, game.Trade(&traded[0], &traded[1], 2, 1))
	require.NoError(t, h.db.SaveTrade(saved[0], traded[0], saved[1], traded[1]))
	ben, err := h.db.Load(saved[1].ID)
	require.NoError(t, err)
	got, ok := ben.Monster(2)
	require.True(t, ok)
	assert.Equal(t, 26, got.Species)
	assert.Equal(t, []int{30, 33, 36, 34}, got.Moves(), "Seed Flick, Switchgrass, Sap Tap and Ivy Itch are kept")
	assert.Equal(t, legacy.PP, got.PP)
}

// Where a monster came from survives moving it between Party and Storage, reopening the
// database and the other rider's later rename; monsters saved before it was recorded have
// no origin.
func TestMonsterOriginsPersist(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v12.db")
	oldDatabase(t, path, 12, `
		INSERT INTO players(id, name, next_monster_id) VALUES (1, 'Ana', 3);
		INSERT INTO player_monsters(player_id, id, species, level, xp, hp, party_slot) VALUES (1, 1, 0, 5, 0, 20, 0);
		INSERT INTO monster_moves(player_id, monster_id, move, slot, pp) VALUES (1, 1, 0, 0, 30)`)
	db, err := Open(path)
	require.NoError(t, err)
	ana, err := db.Load(1)
	require.NoError(t, err)
	require.Len(t, ana.Party, 1)
	assert.Equal(t, game.Origin{}, ana.Party[0].Origin, "a monster from before origins were recorded")

	caught := game.Origin{Kind: game.OriginCaught, Map: 14}
	ana.Party = append(ana.Party, game.Monster{ID: 2, Species: 9, Level: 3, HP: 12, PP: [4]int{20}, Origin: caught})
	ana.Party[0].Origin = game.Origin{Kind: game.OriginStarter, Map: 0}
	require.NoError(t, db.Save(ana))
	ben := ana.Clone()
	ben.ID, ben.Name = login(t, db, Identity{ID: "ben", Name: "ben", DisplayName: "Ben"}), "Ben"
	ben.Party = []game.Monster{{ID: 1, Species: 1, Level: 5, HP: 20, PP: [4]int{30}}}
	ben.NextID = 2
	require.NoError(t, db.Save(ben))

	// Ana moves the caught monster to Storage, then trades it to Ben.
	moved := ana.Clone()
	moved.Party, moved.Storage = moved.Party[:1], []game.Monster{moved.Party[1]}
	require.NoError(t, db.Save(moved))
	got, err := db.Load(1)
	require.NoError(t, err)
	require.Len(t, got.Storage, 1)
	assert.Equal(t, caught, got.Storage[0].Origin, "moving to Storage keeps the origin")
	assert.Equal(t, game.Origin{Kind: game.OriginStarter, Map: 0}, got.Party[0].Origin)
	traded := [2]game.Player{got.Clone(), ben.Clone()}
	require.NoError(t, game.Trade(&traded[0], &traded[1], 2, 1))
	require.NoError(t, db.SaveTrade(got, traded[0], ben, traded[1]))
	require.NoError(t, db.Close())

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	_, err = db.sql.Exec(`UPDATE players SET name = 'Annie' WHERE id = 1`)
	require.NoError(t, err)
	ben, err = db.Load(ben.ID)
	require.NoError(t, err)
	received, ok := ben.Monster(2)
	require.True(t, ok)
	assert.Equal(t, 9, received.Species)
	assert.Equal(t, game.Origin{Kind: game.OriginTraded, From: "Ana"}, received.Origin, "named as Ana was at the trade")
	ana, err = db.Load(1)
	require.NoError(t, err)
	_, ok = ana.Monster(2)
	assert.False(t, ok, "Ana no longer has it")
	got2, ok := ana.Monster(3)
	require.True(t, ok)
	assert.Equal(t, game.Origin{Kind: game.OriginTraded, From: "Ben"}, got2.Origin)

	_, err = db.sql.Exec(`UPDATE player_monsters SET origin_name = NULL WHERE player_id = ? AND id = 2`, ben.ID)
	assert.Error(t, err, "a traded monster must name its trader")
	_, err = db.sql.Exec(`UPDATE player_monsters SET origin_map = 3 WHERE player_id = ? AND id = 2`, ben.ID)
	assert.Error(t, err, "a traded monster has no map")
}
