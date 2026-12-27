package storage

import (
	"database/sql"
	"errors"
	"log/slog"
	"time"
)

// checkpointFrames is how many new WAL pages each background checkpoint aims to copy: the
// size at which SQLite would checkpoint by itself. Each checkpoint lets the writer rewind
// the WAL, and the first commit after a rewind syncs the WAL header, so checkpointing much
// more often would add syncs to the game tick.
const checkpointFrames = 1000

// checkpointSchedule bounds the wait between background checkpoints. Between the bounds the
// wait follows the write rate, aiming at checkpointFrames per checkpoint.
type checkpointSchedule struct{ min, max time.Duration }

// next is the wait after a checkpoint that found frames new WAL pages, written over about
// the last wait.
func (s checkpointSchedule) next(wait time.Duration, frames int) time.Duration {
	if frames <= 0 {
		return s.max
	}
	return min(max(wait*checkpointFrames/time.Duration(frames), s.min), s.max)
}

// checkpointer copies committed WAL frames into the database file on its own connection.
// The writer connection runs with wal_autocheckpoint=0: otherwise the commit that crossed
// checkpointFrames WAL pages would run the checkpoint, and its fsyncs, inside the game tick
// while the world is locked. A PASSIVE checkpoint neither takes the write lock nor waits
// for readers, so the writer keeps committing while it runs. One goroutine runs
// checkpoints, so they never overlap or queue up.
type checkpointer struct {
	db   *sql.DB
	stop chan struct{}
	done chan struct{}
}

func startCheckpointer(path string, every checkpointSchedule) (*checkpointer, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	for _, stmt := range []string{"PRAGMA busy_timeout=5000", "PRAGMA synchronous=NORMAL"} {
		if _, err := db.Exec(stmt); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	c := &checkpointer{db: db, stop: make(chan struct{}), done: make(chan struct{})}
	go c.run(every)
	return c, nil
}

func (c *checkpointer) run(every checkpointSchedule) {
	defer close(c.done)
	wait := every.min
	timer := time.NewTimer(wait)
	defer timer.Stop()
	for {
		select {
		case <-c.stop:
			return
		case <-timer.C:
		}
		frames, err := c.checkpoint(time.Now().Add(every.min))
		if err != nil {
			slog.Error("checkpoint SQLite WAL", "err", err)
		}
		wait = every.next(wait, frames)
		timer.Reset(wait)
	}
}

// checkpoint copies every WAL frame it can. The writer rewinds the WAL to its start only
// when it begins a transaction after every frame has been copied, so frames committed
// during a pass are copied by another pass, until a pass finds nothing new or the deadline
// passes; otherwise steady writes could keep the WAL growing. A pass that finds nothing
// new returns at once, without syncing anything. It returns the WAL's length in pages when
// it started.
func (c *checkpointer) checkpoint(deadline time.Time) (int, error) {
	first, last := 0, -1
	for {
		var busy, frames, copied int
		if err := c.db.QueryRow("PRAGMA wal_checkpoint(PASSIVE)").Scan(&busy, &frames, &copied); err != nil {
			return first, err
		}
		if last < 0 {
			first = frames
		}
		// Another pass now can't help if nothing was committed since the last one, or a
		// reader still needs frames that weren't copied.
		if busy != 0 || copied < frames || frames <= last || time.Now().After(deadline) {
			return first, nil
		}
		last = frames
	}
}

// halt stops the background checkpoints and waits for one in progress to finish.
func (c *checkpointer) halt() {
	close(c.stop)
	<-c.done
}

// close copies the rest of the WAL into the database and truncates it. Call it after halt
// and after the writer has closed.
func (c *checkpointer) close() error {
	var busy, frames, copied int
	err := c.db.QueryRow("PRAGMA wal_checkpoint(TRUNCATE)").Scan(&busy, &frames, &copied)
	if err == nil && busy != 0 {
		err = errors.New("final WAL checkpoint was blocked by another connection")
	}
	return errors.Join(err, c.db.Close())
}
