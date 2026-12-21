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

func TestReopenAndIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	require.NoError(t, err)
	defer db.Close()
	a, err := db.Create([]byte("first"))
	require.NoError(t, err)
	b, err := db.Create([]byte("second"))
	require.NoError(t, err)
	require.NotEqual(t, a.ID, b.ID)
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
	got, err := reopened.Load([]byte("first"))
	require.NoError(t, err)
	assert.Equal(t, a.ID, got.ID)
	assert.Equal(t, a.Pos, got.Pos)
	assert.Equal(t, a.Bag, got.Bag)
	assert.Equal(t, a.Badges, got.Badges)
	assert.Equal(t, a.Party, got.Party)
	other, err := reopened.Load([]byte("second"))
	require.NoError(t, err)
	assert.Equal(t, b.ID, other.ID)
	assert.Empty(t, other.Party)
	assert.Equal(t, b.Bag, other.Bag)
	_, err = reopened.Load([]byte("unknown"))
	assert.ErrorIs(t, err, sql.ErrNoRows)
}

func TestVisitsResumeAndLegacySaveKnowsCurrentDistrict(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atlas.db")
	db, err := Open(path)
	require.NoError(t, err)
	p, err := db.Create([]byte("visitor"))
	require.NoError(t, err)
	p.Enter(game.Pos{Map: 1, X: 1, Y: 12})
	p.Enter(game.Pos{Map: 2, X: 1, Y: 12})
	require.NoError(t, db.Save(p))
	legacy, err := db.Create([]byte("legacy"))
	require.NoError(t, err)
	_, err = db.sql.Exec(`UPDATE players SET state=? WHERE id=?`, `{"Pos":{"Map":8,"X":8,"Y":13},"Money":99}`, legacy.ID)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	saved, err := db.Load([]byte("visitor"))
	require.NoError(t, err)
	assert.Equal(t, p.Visits, saved.Visits)
	assert.EqualValues(t, 7, saved.Visits)
	saved, err = db.Load([]byte("legacy"))
	require.NoError(t, err)
	assert.EqualValues(t, 1<<4, saved.Visits)
	assert.Equal(t, 99, saved.Money)
	assert.Equal(t, game.Pos{Map: 8, X: 8, Y: 13}, saved.Pos)
}
