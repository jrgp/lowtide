package storage

import (
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// statements holds the player queries, prepared once. The database has a single
// connection, so every transaction reuses them instead of parsing the SQL again; for a
// battle turn that is most of the cost of saving. They can't be prepared lazily: a
// transaction holds the only connection, so preparing on the database would wait forever.
type statements struct {
	reads  map[string]*sqlx.Stmt
	writes map[string]*sqlx.NamedStmt
}

func prepare(db *sqlx.DB) (statements, error) {
	s := statements{reads: map[string]*sqlx.Stmt{}, writes: map[string]*sqlx.NamedStmt{}}
	reads, writes := []string{loadPlayer, loadPosition, loadStreak}, []string{updatePlayer, upsertPosition}
	for _, queries := range [][2][]string{
		pair(monsters.queries()), pair(foes.queries()), pair(moves.queries()), pair(inventory.queries()),
		pair(badges.queries()), pair(collection.queries()), pair(discoveries.queries()), pair(trainerWins.queries()), pair(gymRecords.queries()),
	} {
		reads, writes = append(reads, queries[0]...), append(writes, queries[1]...)
	}
	for _, q := range reads {
		stmt, err := db.Preparex(q)
		if err != nil {
			return s, errors.Join(err, s.close())
		}
		s.reads[q] = stmt
	}
	for _, q := range writes {
		if q == "" {
			continue // Tables whose rows never change have no update.
		}
		stmt, err := db.PrepareNamed(q)
		if err != nil {
			return s, errors.Join(err, s.close())
		}
		s.writes[q] = stmt
	}
	return s, nil
}

func pair(reads, writes []string) [2][]string { return [2][]string{reads, writes} }

func (s statements) close() error {
	var errs []error
	for _, stmt := range s.reads {
		errs = append(errs, stmt.Close())
	}
	for _, stmt := range s.writes {
		errs = append(errs, stmt.Close())
	}
	return errors.Join(errs...)
}

// txn is a transaction that runs prepared statements where they exist. Migrations run
// before anything is prepared, so their queries are prepared as they go.
type txn struct {
	*sqlx.Tx
	stmts statements
	// splitPlayerState saves through the pre-version-6 schema before its migration runs.
	legacyPlayerSchema bool
}

// legacyQueries are the player queries splitPlayerState runs in place of those that read or
// write columns added after it.
var legacyQueries = map[string]string{
	loadPlayer: loadPlayerBeforeRematches, updatePlayer: updatePlayerBeforeRematches,
	monsters.load: monstersBeforeOrigin[0], monsters.insert: monstersBeforeOrigin[1], monsters.update: monstersBeforeOrigin[2],
}

func (tx txn) query(q string) string {
	if legacy, ok := legacyQueries[q]; ok && tx.legacyPlayerSchema {
		return legacy
	}
	return q
}

func (tx txn) get(dest any, query string, args ...any) error {
	query = tx.query(query)
	if stmt := tx.stmts.reads[query]; stmt != nil {
		return tx.Stmtx(stmt).Get(dest, args...)
	}
	return tx.Get(dest, query, args...)
}

func (tx txn) selectRows(dest any, query string, args ...any) error {
	query = tx.query(query)
	if stmt := tx.stmts.reads[query]; stmt != nil {
		return tx.Stmtx(stmt).Select(dest, args...)
	}
	return tx.Select(dest, query, args...)
}

func (tx txn) exec(query string, arg any) (sql.Result, error) {
	query = tx.query(query)
	if stmt := tx.stmts.writes[query]; stmt != nil {
		return tx.NamedStmt(stmt).Exec(arg)
	}
	return tx.NamedExec(query, arg)
}
