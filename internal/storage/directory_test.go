package storage

import (
	"database/sql"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDirectoryMigrationAndOrder(t *testing.T) {
	path := filepath.Join(t.TempDir(), "directory.db")
	oldDatabase(t, path, 6, `INSERT INTO players(id, discord_id, name, appearance) VALUES
		(1, '10', 'Old rider', 4), (2, '20', 'Same time', 7), (3, '30', '', 0), (4, NULL, 'Unlinked rider', 0);
		INSERT INTO player_positions(player_id, map, x, y, dir) VALUES
		(1, 2, 1, 1, 0), (2, 0, 1, 1, 0), (3, 0, 1, 1, 0), (4, 0, 1, 1, 0);
		INSERT INTO player_badges(player_id, badge) VALUES (1, 0)`)
	db, err := Open(path)
	require.NoError(t, err)
	for id := int64(1); id <= 3; id++ {
		seen, err := db.LastSeen(id)
		require.NoError(t, err)
		assert.Zero(t, seen, "the migration doesn't invent a timestamp for existing accounts")
	}
	before := time.Now().Add(-time.Hour)
	for _, id := range []int64{2, 1} {
		require.NoError(t, db.MarkSeen(id, before))
	}
	require.NoError(t, db.MarkSeen(1, before.Add(-time.Hour)))
	start := time.Now().UnixMilli()
	fresh := login(t, db, Identity{ID: "50", DisplayName: "Just signed in"})
	require.NoError(t, db.Close())

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	first, more, err := db.Directory(0, 2)
	require.NoError(t, err)
	require.Len(t, first, 2)
	assert.True(t, more)
	assert.Equal(t, fresh, first[0].ID)
	assert.GreaterOrEqual(t, first[0].LastSeen, start, "login alone records activity")
	assert.Equal(t, DirectoryRider{ID: 1, Name: "Old rider", Appearance: 4, Map: 2, Badges: 1, LastSeen: before.UnixMilli()}, first[1])
	last, more, err := db.Directory(2, 2)
	require.NoError(t, err)
	assert.False(t, more)
	assert.Equal(t, []DirectoryRider{
		{ID: 2, Name: "Same time", Appearance: 7, LastSeen: before.UnixMilli()},
		{ID: 3, Name: "Rider 3"},
	}, last)
	_, err = db.LastSeen(4)
	assert.ErrorIs(t, err, sql.ErrNoRows)
}
