package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"

	"lowtide/internal/game"
	_ "modernc.org/sqlite"
)

type DB struct{ sql *sql.DB }

func Open(path string) (*DB, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = setup(db); err != nil {
		return nil, errors.Join(err, db.Close())
	}
	return &DB{db}, nil
}

func setup(db *sql.DB) error {
	for _, stmt := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL"} {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	switch version {
	case 0:
		if _, err = tx.Exec(`CREATE TABLE players (
			id INTEGER PRIMARY KEY,
			token_hash BLOB UNIQUE NOT NULL,
			state TEXT NOT NULL
		);
		PRAGMA user_version=1;`); err != nil {
			return err
		}
	case 1:
	default:
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	return tx.Commit()
}

func (db *DB) Create(hash []byte) (game.Player, error) {
	p := game.NewPlayer()
	tx, err := db.sql.Begin()
	if err != nil {
		return p, err
	}
	defer tx.Rollback()
	if err = tx.QueryRow("INSERT INTO players(token_hash,state) VALUES (?,'{}') RETURNING id", hash).Scan(&p.ID); err != nil {
		return p, err
	}
	p.Name = fmt.Sprintf("Rider %d", p.ID)
	raw, err := json.Marshal(p)
	if err != nil {
		return p, err
	}
	if _, err = tx.Exec("UPDATE players SET state=? WHERE id=?", string(raw), p.ID); err != nil {
		return p, err
	}
	return p, tx.Commit()
}

func (db *DB) Load(hash []byte) (game.Player, error) {
	var p game.Player
	var id int64
	var raw string
	err := db.sql.QueryRow("SELECT id,state FROM players WHERE token_hash=?", hash).Scan(&id, &raw)
	if err != nil {
		return p, err
	}
	if err = json.Unmarshal([]byte(raw), &p); err != nil {
		return p, err
	}
	p.ID = id
	// Older JSON saves had no visit history; only the saved location is known.
	p.MarkCurrentVisit()
	if p.Name == "" {
		p.Name = fmt.Sprintf("Rider %d", id)
	}
	return p, nil
}

// Each player's complete state is committed in one SQLite statement.
func (db *DB) Save(p game.Player) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	result, err := db.sql.Exec("UPDATE players SET state=? WHERE id=?", string(raw), p.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}

func (db *DB) Close() error { return db.sql.Close() }
