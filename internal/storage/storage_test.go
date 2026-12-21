package storage

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"lowtide/internal/game"
)

func TestReopenAndIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "world.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := db.Create([]byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := db.Create([]byte("second"))
	if err != nil {
		t.Fatal(err)
	}
	if a.ID == b.ID {
		t.Fatal("identities collided")
	}
	if _, err = a.Act(game.ActStarter, 0, 0, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.Pos = game.Pos{Map: 3, X: 10, Y: 11}
	a.Bag[1] = 7
	a.Badges[0] = true
	a.Party[0].HP = 4
	a.Party[0].PP[1] = 2
	if err = db.Save(a); err != nil {
		t.Fatal(err)
	}
	if err = db.Close(); err != nil {
		t.Fatal(err)
	}
	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	got, err := db.Load([]byte("first"))
	if err != nil || got.ID != a.ID || got.Pos != a.Pos || got.Bag != a.Bag || got.Badges != a.Badges || len(got.Party) != 1 || got.Party[0] != a.Party[0] {
		t.Fatalf("resume: %+v, %v", got, err)
	}
	other, err := db.Load([]byte("second"))
	if err != nil || other.ID != b.ID || len(other.Party) != 0 || other.Bag != b.Bag {
		t.Fatalf("isolation: %+v, %v", other, err)
	}
	if _, err = db.Load([]byte("unknown")); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown token: %v", err)
	}
}
