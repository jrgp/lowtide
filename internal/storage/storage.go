package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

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

// migrations[i] upgrades schema version i to i+1. Never edit a released migration.
var migrations = []string{
	`CREATE TABLE players (
		id INTEGER PRIMARY KEY,
		token_hash BLOB UNIQUE NOT NULL,
		state TEXT NOT NULL
	);`,
	// Discord accounts replace anonymous cookie riders. Rebuilding the table keeps every
	// player ID and save but drops the anonymous token, so unlinked riders are
	// unreachable until an administrator links them to a Discord account.
	`CREATE TABLE players_v2 (
		id INTEGER PRIMARY KEY,
		discord_id TEXT UNIQUE,
		discord_name TEXT NOT NULL DEFAULT '',
		state TEXT NOT NULL
	);
	INSERT INTO players_v2(id, state) SELECT id, state FROM players;
	DROP TABLE players;
	ALTER TABLE players_v2 RENAME TO players;
	CREATE TABLE sessions (
		token_hash BLOB PRIMARY KEY,
		player_id INTEGER NOT NULL REFERENCES players(id),
		expires INTEGER NOT NULL
	);
	CREATE INDEX sessions_player ON sessions(player_id);
	CREATE INDEX sessions_expires ON sessions(expires);`,
	`CREATE TABLE duel_results (
		match_key TEXT PRIMARY KEY
	) WITHOUT ROWID;`,
	// Duel history. Each completed duel has one row in duels and one duel_sides row per
	// participant, keyed by player for history and head-to-head queries. Earlier aggregate
	// counters stay in the player state; no individual duels are invented for them. The
	// match keys in duel_results belonged to duels that have all finished, so it is replaced.
	`CREATE TABLE duels (
		id INTEGER PRIMARY KEY,
		match_key TEXT NOT NULL UNIQUE,
		started INTEGER NOT NULL,
		finished INTEGER NOT NULL,
		turns INTEGER NOT NULL,
		reason TEXT NOT NULL
	);
	CREATE TABLE duel_sides (
		player_id INTEGER NOT NULL REFERENCES players(id),
		duel_id INTEGER NOT NULL REFERENCES duels(id),
		opponent_id INTEGER NOT NULL REFERENCES players(id),
		result INTEGER NOT NULL CHECK (result BETWEEN -1 AND 1),
		defeated INTEGER NOT NULL,
		xp INTEGER NOT NULL,
		team TEXT NOT NULL,
		PRIMARY KEY (player_id, duel_id)
	) WITHOUT ROWID;
	CREATE INDEX duel_sides_rival ON duel_sides(player_id, opponent_id, duel_id);
	DROP TABLE duel_results;`,
}

func setup(db *sql.DB) error {
	for _, stmt := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL", "PRAGMA foreign_keys=ON"} {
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
	if version > len(migrations) {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	for ; version < len(migrations); version++ {
		if _, err = tx.Exec(migrations[version]); err != nil {
			return fmt.Errorf("migrate schema to version %d: %w", version+1, err)
		}
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
		return err
	}
	return tx.Commit()
}

// Identity is a verified Discord account. ID is Discord's immutable user ID.
type Identity struct{ ID, Name, DisplayName string }

// Login finds or creates the player for a Discord account and starts a session for it.
// A returning account keeps its player and progress; only its Discord name is refreshed.
func (db *DB) Login(who Identity, tokenHash []byte, expires time.Time) (int64, error) {
	fresh := game.NewPlayer()
	fresh.Name = who.DisplayName
	raw, err := json.Marshal(fresh)
	if err != nil {
		return 0, err
	}
	tx, err := db.sql.Begin()
	if err != nil {
		return 0, err
	}
	defer tx.Rollback()
	var id int64
	err = tx.QueryRow(`INSERT INTO players(discord_id, discord_name, state) VALUES (?,?,?)
		ON CONFLICT(discord_id) DO UPDATE SET discord_name=excluded.discord_name RETURNING id`,
		who.ID, who.Name, string(raw)).Scan(&id)
	if err != nil {
		return 0, err
	}
	if _, err = tx.Exec("INSERT INTO sessions(token_hash, player_id, expires) VALUES (?,?,?)", tokenHash, id, expires.Unix()); err != nil {
		return 0, err
	}
	return id, tx.Commit()
}

type Session struct {
	PlayerID    int64
	DiscordName string
	Expires     time.Time
}

// Session returns the unexpired session for a token hash, or sql.ErrNoRows.
func (db *DB) Session(tokenHash []byte, now time.Time) (Session, error) {
	var s Session
	var expires int64
	err := db.sql.QueryRow(`SELECT s.player_id, p.discord_name, s.expires FROM sessions s
		JOIN players p ON p.id = s.player_id WHERE s.token_hash=? AND s.expires>?`, tokenHash, now.Unix()).
		Scan(&s.PlayerID, &s.DiscordName, &expires)
	s.Expires = time.Unix(expires, 0)
	return s, err
}

func (db *DB) Revoke(tokenHash []byte) error {
	_, err := db.sql.Exec("DELETE FROM sessions WHERE token_hash=?", tokenHash)
	return err
}

func (db *DB) DeleteExpiredSessions(now time.Time) (int64, error) {
	result, err := db.sql.Exec("DELETE FROM sessions WHERE expires<=?", now.Unix())
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (db *DB) Load(id int64) (game.Player, error) {
	var p game.Player
	var raw string
	if err := db.sql.QueryRow("SELECT state FROM players WHERE id=?", id).Scan(&raw); err != nil {
		return p, err
	}
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		return p, err
	}
	p.ID = id
	// Older JSON saves had no visit history; only the saved location is known.
	p.MarkCurrentVisit()
	p.BackfillCollection()
	if p.Name == "" {
		p.Name = fmt.Sprintf("Rider %d", id)
	}
	return p, nil
}

// Each player's complete state is committed in one SQLite statement.
func (db *DB) Save(p game.Player) error {
	return save(db.sql, p)
}

type playerWriter interface {
	Exec(string, ...any) (sql.Result, error)
}

func save(writer playerWriter, p game.Player) error {
	raw, err := json.Marshal(p)
	if err != nil {
		return err
	}
	result, err := writer.Exec("UPDATE players SET state=? WHERE id=?", string(raw), p.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err == nil && n != 1 {
		return sql.ErrNoRows
	}
	return err
}

// Summary describes a saved player for administrators.
type Summary struct {
	ID          int64
	DiscordID   string
	DiscordName string
	Name        string
	Party       int
	Stored      int
	Money       int
	Badges      int
}

func (db *DB) Players() ([]Summary, error) {
	rows, err := db.sql.Query("SELECT id, COALESCE(discord_id,''), discord_name FROM players ORDER BY id")
	if err != nil {
		return nil, err
	}
	var out []Summary
	for rows.Next() {
		var s Summary
		if err = rows.Scan(&s.ID, &s.DiscordID, &s.DiscordName); err != nil {
			rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	if err = errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	for i := range out {
		p, err := db.Load(out[i].ID)
		if err != nil {
			return nil, fmt.Errorf("player %d: %w", out[i].ID, err)
		}
		out[i].Name, out[i].Party, out[i].Stored, out[i].Money = p.Name, len(p.Party), len(p.Storage), p.Money
		for _, b := range p.Badges {
			if b {
				out[i].Badges++
			}
		}
	}
	return out, nil
}

var ErrLinked = errors.New("player is already linked to a Discord account")

// Link attaches an unlinked player, such as a pre-Discord anonymous rider, to a Discord
// user ID. If that account already has a rider that never chose a starter, the empty rider
// is unlinked rather than deleted.
func (db *DB) Link(playerID int64, discordID string) error {
	tx, err := db.sql.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var current sql.NullString
	if err = tx.QueryRow("SELECT discord_id FROM players WHERE id=?", playerID).Scan(&current); err != nil {
		return fmt.Errorf("player %d: %w", playerID, err)
	}
	if current.Valid {
		return fmt.Errorf("%w (%s)", ErrLinked, current.String)
	}
	var other int64
	var raw string
	switch err = tx.QueryRow("SELECT id, state FROM players WHERE discord_id=?", discordID).Scan(&other, &raw); {
	case err == nil:
		var p game.Player
		if err = json.Unmarshal([]byte(raw), &p); err != nil {
			return fmt.Errorf("player %d: %w", other, err)
		}
		if len(p.Party) > 0 || len(p.Storage) > 0 {
			return fmt.Errorf("Discord user %s already plays as player %d", discordID, other)
		}
		// Its sessions end too, so that browser signs in again and reaches the linked rider.
		if _, err = tx.Exec("UPDATE players SET discord_id=NULL WHERE id=?", other); err != nil {
			return err
		}
		if _, err = tx.Exec("DELETE FROM sessions WHERE player_id=?", other); err != nil {
			return err
		}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if _, err = tx.Exec("UPDATE players SET discord_id=?, discord_name=COALESCE((SELECT discord_name FROM players WHERE id=?), '') WHERE id=?", discordID, other, playerID); err != nil {
		return err
	}
	return tx.Commit()
}

func (db *DB) Close() error { return db.sql.Close() }
