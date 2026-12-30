package storage

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

// battleDale saves every turn of a battle with Dale, as the server does, until it ends in
// victory or, with win false, defeat.
func battleDale(t *testing.T, db *DB, p *game.Player, win bool) {
	t.Helper()
	dale := game.World[1].NPCs[0]
	p.Pos, p.Dir = game.Pos{Map: 1, X: dale.X, Y: dale.Y + 1}, 3
	p.Party[0].Heal()
	talk, err := p.Act(game.ActTalk, 0, 0, time.Now())
	require.NoError(t, err)
	require.NotNil(t, talk.Offer)
	saved := p.Clone()
	_, err = p.Act(game.ActBattle, talk.Offer.Arg(), p.Turn, time.Now())
	require.NoError(t, err)
	require.NoError(t, db.Update(saved, *p))
	for p.Battle != nil {
		saved = p.Clone()
		if win {
			p.Battle.Foes[p.Battle.Enemy].HP = 1
		} else {
			p.Party[0].HP = 1
			p.Battle.Foes[p.Battle.Enemy].HP = 999
		}
		_, err = p.Act(game.ActAttack, 0, p.Turn, time.Now())
		require.NoError(t, err)
		require.NoError(t, db.Update(saved, *p))
	}
}

func TestTrainerWinsAreCountedPerPlayerOnlyOnVictory(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	var players [2]game.Player
	for i := range players {
		players[i], err = db.Load(login(t, db, Identity{ID: string(rune('1' + i))}))
		require.NoError(t, err)
		_, err = players[i].Act(game.ActStarter, 0, 0, time.Now())
		require.NoError(t, err)
		players[i].Party[0].Level = 30
		require.NoError(t, db.Save(players[i]))
	}
	a, b := &players[0], &players[1]
	dale := game.Trainers[1][0].ID
	wins := func(id int64) int {
		return count(t, db, `SELECT COALESCE(SUM(wins), 0) FROM player_trainer_wins WHERE player_id=? AND trainer_id=?`, id, dale)
	}
	rows := func() int { return count(t, db, `SELECT COUNT(*) FROM player_trainer_wins`) }

	battleDale(t, db, a, false)
	assert.Zero(t, rows(), "a loss creates no record")
	battleDale(t, db, a, true)
	assert.Equal(t, 1, wins(a.ID), "the first victory creates the record")
	assert.Zero(t, wins(b.ID), "another rider's progress is their own")
	battleDale(t, db, a, false)
	assert.Equal(t, 1, wins(a.ID), "losing a rematch changes nothing")

	// A rematch in progress is restored as it was when the rider reconnects.
	dalePos := game.World[1].NPCs[0]
	a.Pos, a.Dir = game.Pos{Map: 1, X: dalePos.X, Y: dalePos.Y + 1}, 3
	talk, err := a.Act(game.ActTalk, 0, 0, time.Now())
	require.NoError(t, err)
	saved := a.Clone()
	_, err = a.Act(game.ActBattle, talk.Offer.Arg(), a.Turn, time.Now())
	require.NoError(t, err)
	require.NoError(t, db.Update(saved, *a))
	want := game.Trainers[1][0].Rematch(a.ID, 1)
	for i, foe := range a.Battle.Foes {
		assert.Equal(t, game.NewRematchMonster(want.Team[i], want.Level+i), foe)
	}
	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	reloaded, err := db.Load(a.ID)
	require.NoError(t, err)
	assert.Equal(t, a.Battle, reloaded.Battle, "the rematch and its foes survive a restart")
	assert.Equal(t, a.TrainerWins, reloaded.TrainerWins)
	assert.Equal(t, 1, wins(a.ID))

	for a.Battle != nil {
		saved = a.Clone()
		a.Battle.Foes[a.Battle.Enemy].HP = 1
		_, err = a.Act(game.ActAttack, 0, a.Turn, time.Now())
		require.NoError(t, err)
		require.NoError(t, db.Update(saved, *a))
	}
	assert.Equal(t, 2, wins(a.ID), "each victory adds one")
	assert.Equal(t, 1, rows(), "one row per rider and trainer")
	got, err := db.Load(a.ID)
	require.NoError(t, err)
	assert.Equal(t, map[int]int{dale: 2}, got.TrainerWins)
	got, err = db.Load(b.ID)
	require.NoError(t, err)
	assert.Nil(t, got.TrainerWins)

	_, err = db.sql.Exec(`INSERT INTO player_trainer_wins(player_id, trainer_id, wins) VALUES (?, 99, 1)`, b.ID)
	require.NoError(t, err)
	_, err = db.Load(b.ID)
	assert.ErrorContains(t, err, "unknown trainer 99", "progress against a trainer the game doesn't have is an error")
}

func TestTrainerCooldownsBecomeFirstVictories(t *testing.T) {
	path := filepath.Join(t.TempDir(), "v11.db")
	oldDatabase(t, path, 11, `
		INSERT INTO players(id, name) VALUES (1, 'Ana'), (2, 'Ben');
		INSERT INTO player_trainer_rematches(player_id, map, trainer, ready_at) VALUES
			(1, 1, 0, 100), (1, 26, 1, 200), (2, 13, 1, 300), (2, 2, 0, 400)`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	var got []trainerWinRow
	require.NoError(t, db.sql.Select(&got, `SELECT player_id, trainer_id, wins FROM player_trainer_wins ORDER BY player_id, trainer_id`))
	assert.Equal(t, []trainerWinRow{
		{1, game.Trainers[1][0].ID, 1}, {1, game.Trainers[26][1].ID, 1}, {2, game.Trainers[13][1].ID, 1},
	}, got, "every cooldown was a victory; one on a map without that trainer is dropped")
	assert.Zero(t, count(t, db, `SELECT COUNT(*) FROM sqlite_schema WHERE name='player_trainer_rematches'`))
}

func TestGymRematchWinsArePerPlayerAndSurviveRestarts(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	var players [2]game.Player
	for i := range players {
		players[i], err = db.Load(login(t, db, Identity{ID: string(rune('1' + i))}))
		require.NoError(t, err)
		_, err = players[i].Act(game.ActStarter, 0, 0, time.Now())
		require.NoError(t, err)
		players[i].Party[0].Level = game.MaxLevel
		players[i].Badges = [7]bool{true, true, true, true, true, true, true}
		require.NoError(t, db.Save(players[i]))
	}
	a, b := &players[0], &players[1]
	water := game.GymRematches[7]
	wins := func(id int64) int {
		return count(t, db, `SELECT COALESCE(SUM(wins), 0) FROM player_trainer_wins WHERE player_id=? AND trainer_id=?`, id, water.ID)
	}
	start := func(p *game.Player) {
		saved := p.Clone()
		p.Pos, p.Dir = game.Pos{Map: 7, X: 8, Y: 5}, 0
		p.Party[0].Heal()
		require.NoError(t, db.Update(saved, *p))
		talk, err := p.Act(game.ActTalk, 0, 0, time.Now())
		require.NoError(t, err)
		require.NotNil(t, talk.Offer)
		require.True(t, talk.Offer.Rematch)
		saved = p.Clone()
		_, err = p.Act(game.ActBattle, talk.Offer.Arg(), p.Turn, time.Now())
		require.NoError(t, err)
		require.NoError(t, db.Update(saved, *p))
		want := water.Rematch(p.ID, p.TrainerWins[water.ID])
		for i, foe := range p.Battle.Foes {
			require.Equal(t, game.NewRematchMonster(want.Team[i], want.Level+i), foe)
		}
	}
	finish := func(p *game.Player, win bool) {
		for p.Battle != nil {
			saved := p.Clone()
			if win {
				p.Party[0].HP, p.Party[0].Combat.Speed = p.Party[0].MaxHP(), 1_000
				p.Battle.Foes[p.Battle.Enemy].HP = 1
			} else {
				p.Party[0].HP = 1
				p.Battle.Foes[p.Battle.Enemy].HP = 9_999
			}
			_, err := p.Act(game.ActAttack, 0, p.Turn, time.Now())
			require.NoError(t, err)
			require.NoError(t, db.Update(saved, *p))
		}
	}

	start(a)
	finish(a, false)
	assert.Zero(t, wins(a.ID), "a loss creates no record")
	start(a)
	finish(a, true)
	assert.Equal(t, 1, wins(a.ID), "the first victory creates the record")
	assert.Zero(t, wins(b.ID), "another rider's progress is their own")

	// A rematch interrupted by a restart is restored with the same foes and is not rerolled.
	start(a)
	foes := a.Battle.Foes
	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	reloaded, err := db.Load(a.ID)
	require.NoError(t, err)
	assert.Equal(t, foes, reloaded.Battle.Foes)
	assert.Equal(t, map[int]int{water.ID: 1}, reloaded.TrainerWins)
	*a = reloaded
	finish(a, true)
	assert.Equal(t, 2, wins(a.ID), "each victory adds exactly one")

	reloaded, err = db.Load(a.ID)
	require.NoError(t, err)
	next := water.Rematch(a.ID, 2)
	reloaded.Pos, reloaded.Dir = game.Pos{Map: 7, X: 8, Y: 5}, 0
	talk, err := reloaded.Act(game.ActTalk, 0, 0, time.Now())
	require.NoError(t, err)
	assert.Equal(t, next.Level, talk.Offer.MinLevel, "the next rematch is derived from the saved wins")
	got, err := db.Load(b.ID)
	require.NoError(t, err)
	assert.Nil(t, got.TrainerWins)
}
