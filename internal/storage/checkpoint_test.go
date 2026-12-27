package storage

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

func fileSize(t *testing.T, path string) int64 {
	t.Helper()
	st, err := os.Stat(path)
	if os.IsNotExist(err) {
		return 0
	}
	require.NoError(t, err)
	return st.Size()
}

// fill commits n transactions of one 3 KB row each, so every commit adds at least one page
// to the WAL, pausing after every five like the game tick does.
func fill(t *testing.T, db *DB, n int, pause time.Duration) {
	t.Helper()
	_, err := db.sql.Exec("CREATE TABLE IF NOT EXISTS filler(b BLOB NOT NULL)")
	require.NoError(t, err)
	for i := range n {
		_, err := db.sql.Exec("INSERT INTO filler(b) VALUES (randomblob(3000))")
		require.NoError(t, err)
		if i%5 == 4 {
			time.Sleep(pause)
		}
	}
}

func TestCommitsDoNotCheckpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := open(path, checkpointSchedule{time.Hour, time.Hour})
	require.NoError(t, err)
	defer db.Close()
	var auto int
	require.NoError(t, db.sql.Get(&auto, "PRAGMA wal_autocheckpoint"))
	assert.Zero(t, auto)
	// SQLite's default would have checkpointed and rewound the WAL after 1000 pages.
	fill(t, db, 1100, 0)
	assert.Greater(t, fileSize(t, path+"-wal"), int64(1100*4096))
}

func TestBackgroundCheckpointsKeepTheWALSmall(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := open(path, checkpointSchedule{10 * time.Millisecond, 10 * time.Millisecond})
	require.NoError(t, err)
	defer db.Close()
	const rows = 600
	fill(t, db, rows, 20*time.Millisecond)
	// The WAL file keeps its largest size after a rewind, so count the frames the WAL holds
	// now instead. Unchecked, it would hold at least a page per commit.
	var busy, frames, copied int
	require.NoError(t, db.sql.QueryRow("PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &frames, &copied))
	assert.Less(t, frames, rows/4, "background checkpoints let the writer rewind the WAL")
	require.Eventually(t, func() bool { return fileSize(t, path) >= rows*3000 }, 5*time.Second, 10*time.Millisecond,
		"the rows reach the database file without the writer checkpointing")
}

func TestCloseCheckpointsAndStopsTheCheckpointer(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := open(path, checkpointSchedule{time.Hour, time.Hour})
	require.NoError(t, err)
	id := login(t, db, Identity{ID: "1001", Name: "anna"})
	p, err := db.Load(id)
	require.NoError(t, err)
	p.Pos, p.Money = game.Pos{Map: 3, X: 10, Y: 11}, 1234
	require.NoError(t, db.Save(p))
	fill(t, db, 200, 0)
	require.Positive(t, fileSize(t, path+"-wal"))

	require.NoError(t, db.Close())
	require.NoError(t, db.Close(), "closing twice is harmless")
	select {
	case <-db.wal.done:
	default:
		t.Fatal("the checkpointer is still running")
	}
	assert.Zero(t, fileSize(t, path+"-wal"), "Close copies the whole WAL into the database")
	assert.GreaterOrEqual(t, fileSize(t, path), int64(200*3000))

	db, err = Open(path)
	require.NoError(t, err)
	defer db.Close()
	got, err := db.Load(id)
	require.NoError(t, err)
	assert.Equal(t, p.Pos, got.Pos)
	assert.Equal(t, 1234, got.Money)
}

func TestCheckpointsFollowTheWriteRate(t *testing.T) {
	s := checkpointSchedule{min: time.Second, max: 10 * time.Second}
	assert.Equal(t, 4*time.Second, s.next(2*time.Second, 500), "aims at checkpointFrames per checkpoint")
	assert.Equal(t, time.Second, s.next(time.Second, 5000), "no sooner than min")
	assert.Equal(t, 10*time.Second, s.next(10*time.Second, 100), "no later than max")
	assert.Equal(t, 10*time.Second, s.next(time.Second, 0), "an idle WAL waits the longest")
}
