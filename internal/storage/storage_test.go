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
