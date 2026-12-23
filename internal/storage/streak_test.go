package storage

import (
	"path/filepath"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

func TestGameplayStreakMigrationAtomicReward(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	oldDatabase(t, path, 7, `INSERT INTO players(id, name) VALUES (1, 'Rider');
		INSERT INTO player_inventory(player_id, item, quantity) VALUES (1, 0, 99)`)
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	saved, err := db.Load(1)
	require.NoError(t, err)
	assert.Zero(t, saved.Streak)
	assert.Equal(t, 99, saved.Bag[0])

	next := saved
	next.Streak = game.Streak{Current: 2, Longest: 2, LastDate: "2026-12-23"}
	next.Bag[0]++
	_, err = db.sql.Exec(`CREATE TRIGGER reject_reward BEFORE UPDATE ON player_inventory
		BEGIN SELECT RAISE(FAIL, 'test reward rollback'); END`)
	require.NoError(t, err)
	require.ErrorContains(t, db.Update(saved, next), "test reward rollback")
	p, err := db.Load(1)
	require.NoError(t, err)
	assert.Equal(t, saved.Streak, p.Streak)
	assert.Equal(t, saved.Bag, p.Bag)
	_, err = db.sql.Exec(`DROP TRIGGER reject_reward`)
	require.NoError(t, err)

	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs <- db.Update(saved, next)
		}()
	}
	wg.Wait()
	close(errs)
	succeeded, stale := 0, 0
	for err := range errs {
		if err == nil {
			succeeded++
		} else {
			require.ErrorIs(t, err, ErrStreakChanged)
			stale++
		}
	}
	assert.Equal(t, 1, succeeded)
	assert.Equal(t, 1, stale)
	p, err = db.Load(1)
	require.NoError(t, err)
	assert.Equal(t, next.Streak, p.Streak)
	assert.Equal(t, next.Bag, p.Bag)
}
