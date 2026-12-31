package storage

import (
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"github.com/jmoiron/sqlx"
	"modernc.org/sqlite"

	"lowtide/internal/game"
)

type DB struct {
	sql *sqlx.DB
	// The player queries, prepared once when the database opens; see statements.
	stmts statements
	// accounts counts players linked to Discord and guests counts unlinked guests: read
	// when the database opens, then kept up to date by the queries that change them.
	accounts, guests atomic.Int64
	wal              *checkpointer
	closing          sync.Once
	closed           error
}

// rider_name(id, guest, name) is game.DisplayName in SQL, so every query that shows a
// rider names them the same way: riderName passes whether the row has no Discord account.
func init() {
	sqlite.MustRegisterDeterministicScalarFunction("rider_name", 3, func(_ *sqlite.FunctionContext, args []driver.Value) (driver.Value, error) {
		id, ok := args[0].(int64)
		guest, ok2 := args[1].(int64)
		if !ok || !ok2 {
			return nil, fmt.Errorf("rider_name(%v, %v, …): want integer ID and guest flag", args[0], args[1])
		}
		var name string
		switch v := args[2].(type) {
		case string:
			name = v
		case []byte:
			name = string(v)
		case nil:
		default:
			return nil, fmt.Errorf("rider_name: name is %T", v)
		}
		return game.DisplayName(id, guest != 0, name), nil
	})
}

func Open(path string) (*DB, error) {
	return open(path, checkpointSchedule{min: time.Second, max: 10 * time.Second})
}

func open(path string, checkpoints checkpointSchedule) (*DB, error) {
	db, err := sqlx.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if err = setup(db); err != nil {
		return nil, errors.Join(openError(path, err), db.Close())
	}
	stmts, err := prepare(db)
	if err != nil {
		return nil, errors.Join(err, db.Close())
	}
	out := &DB{sql: db, stmts: stmts}
	if err = out.count(); err != nil {
		return nil, errors.Join(err, stmts.close(), db.Close())
	}
	if out.wal, err = startCheckpointer(path, checkpoints); err != nil {
		return nil, errors.Join(err, stmts.close(), db.Close())
	}
	return out, nil
}

// count reads the account gauges from the database.
func (db *DB) count() error {
	var n struct {
		Accounts int64 `db:"accounts"`
		Guests   int64 `db:"guests"`
	}
	err := db.sql.Get(&n, `SELECT (SELECT COUNT(*) FROM players WHERE discord_id IS NOT NULL) AS accounts,
		(SELECT COUNT(*) FROM players WHERE `+guest+`) AS guests`)
	db.accounts.Store(n.Accounts)
	db.guests.Store(n.Guests)
	return err
}

// Accounts is the number of players linked to Discord, without querying the database.
func (db *DB) Accounts() int64 { return db.accounts.Load() }

// Guests is the number of guest players, without querying the database.
func (db *DB) Guests() int64 { return db.guests.Load() }

// openError explains the most common reason a database won't open: SQLite creates the
// database, and its -wal and -shm files, beside it, so it needs to write to the directory.
// SQLite itself only reports "unable to open database file".
func openError(path string, err error) error {
	dir := filepath.Dir(path)
	probe, perr := os.CreateTemp(dir, ".lowtide-write-check-*")
	if perr == nil {
		probe.Close()
		os.Remove(probe.Name())
		return fmt.Errorf("open database %s: %w", path, err)
	}
	return fmt.Errorf("open database %s: %w\nLowtide (user %d, group %d) can't write to %s: %v\n"+
		"SQLite creates the database and its -wal and -shm files there, so the directory must be writable by this user. "+
		"In a container, see \"Data directory\" in ARCHITECTURE.md", path, err, os.Getuid(), os.Getgid(), dir, perr)
}

type migration func(*sqlx.Tx) error

func script(sql string) migration {
	return func(tx *sqlx.Tx) error { _, err := tx.Exec(sql); return err }
}

// migrations[i] upgrades schema version i to i+1. Never edit a released migration.
var migrations = []migration{
	script(`CREATE TABLE players (
		id INTEGER PRIMARY KEY,
		token_hash BLOB UNIQUE NOT NULL,
		state TEXT NOT NULL
	);`),
	// Discord accounts replace anonymous cookie riders. Rebuilding the table keeps every
	// player ID and save but drops the anonymous token, so unlinked riders are
	// unreachable until an administrator links them to a Discord account.
	script(`CREATE TABLE players_v2 (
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
	CREATE INDEX sessions_expires ON sessions(expires);`),
	script(`CREATE TABLE duel_results (
		match_key TEXT PRIMARY KEY
	) WITHOUT ROWID;`),
	// Duel history. Each completed duel has one row in duels and one duel_sides row per
	// participant, keyed by player for history and head-to-head queries. Earlier aggregate
	// counters stay in the player state; no individual duels are invented for them. The
	// match keys in duel_results belonged to duels that have all finished, so it is replaced.
	script(`CREATE TABLE duels (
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
	DROP TABLE duel_results;`),
	// Player state moves from one JSON document per player into tables; see migrate.go.
	splitPlayerState,
	script(`ALTER TABLE players ADD COLUMN battle_rematch INTEGER NOT NULL DEFAULT 0 CHECK (battle_rematch IN (0, 1));
	CREATE TABLE player_gym_records (
		player_id INTEGER NOT NULL REFERENCES players(id),
		gym_id INTEGER NOT NULL CHECK (gym_id BETWEEN 0 AND 6),
		wins INTEGER NOT NULL CHECK (wins >= 0),
		losses INTEGER NOT NULL CHECK (losses >= 0),
		current_streak INTEGER NOT NULL CHECK (current_streak >= 0 AND current_streak <= wins),
		longest_streak INTEGER NOT NULL CHECK (longest_streak >= current_streak AND longest_streak <= wins),
		recent_history TEXT NOT NULL DEFAULT '[]',
		PRIMARY KEY (player_id, gym_id)
	) WITHOUT ROWID;`),
	script(`ALTER TABLE players ADD COLUMN last_seen INTEGER;
	CREATE INDEX players_directory ON players(last_seen DESC, id) WHERE discord_id IS NOT NULL;`),
	script(`CREATE TABLE player_streaks (
		player_id INTEGER PRIMARY KEY REFERENCES players(id),
		current_streak INTEGER NOT NULL CHECK (current_streak > 0),
		longest_streak INTEGER NOT NULL CHECK (longest_streak >= current_streak),
		last_date TEXT NOT NULL CHECK (length(last_date) = 10)
	);`),
	script(`ALTER TABLE players ADD COLUMN discord_username TEXT;
	ALTER TABLE players ADD COLUMN discord_display_name TEXT;`),
	// Pip, Prick, Kite, Knack and Mottle became Flying and gained Flying lessons. Monsters
	// already past a lesson's level get it as a pending move in Learn moves.
	script(`WITH lessons(species, move, level) AS (VALUES
		(11, 55, 1), (11, 57, 9), (11, 77, 14), (11, 81, 20),
		(46, 55, 1), (46, 57, 5), (46, 56, 14), (46, 81, 20),
		(47, 55, 1), (47, 56, 9), (47, 58, 14), (47, 59, 20),
		(66, 55, 1), (66, 57, 9), (66, 56, 20),
		(76, 55, 5), (76, 77, 9), (76, 81, 20))
	INSERT OR IGNORE INTO monster_moves(player_id, monster_id, move, slot, pp)
	SELECT m.player_id, m.id, l.move, NULL, 0
	FROM player_monsters m JOIN lessons l ON l.species = m.species AND m.level >= l.level;`),
	// Guests are players without Discord that have played, and join the directory.
	script(`DROP INDEX players_directory;
	CREATE INDEX players_directory ON players(last_seen DESC, id) WHERE discord_id IS NOT NULL OR last_seen IS NOT NULL;`),
	// Ordinary trainers can be rematched at once and grow stronger with each victory, so
	// the 45-second cooldowns give way to a count of victories per trainer, by its stable
	// game.Trainer.ID. A rider only had a cooldown after beating that trainer, so each one
	// becomes a first victory.
	script(`CREATE TABLE player_trainer_wins (
		player_id INTEGER NOT NULL REFERENCES players(id),
		trainer_id INTEGER NOT NULL CHECK (trainer_id > 0),
		wins INTEGER NOT NULL CHECK (wins > 0),
		PRIMARY KEY (player_id, trainer_id)
	) WITHOUT ROWID;
	WITH trainers(map, trainer, id) AS (VALUES (1, 0, 1), (3, 0, 2), (5, 0, 3), (10, 1, 4), (11, 1, 5), (12, 1, 6), (13, 1, 7),
		(7, 0, 8), (8, 0, 9), (9, 0, 10), (22, 0, 11), (23, 0, 12), (24, 0, 13), (25, 0, 14), (26, 0, 15), (26, 1, 16), (27, 0, 17))
	INSERT INTO player_trainer_wins(player_id, trainer_id, wins)
	SELECT r.player_id, t.id, 1 FROM player_trainer_rematches r JOIN trainers t ON t.map = r.map AND t.trainer = r.trainer;
	DROP TABLE player_trainer_rematches;`),
	// Where each monster came from: origin_kind is game.OriginKind, origin_map the map a
	// monster was caught on or chosen as a starter, and origin_name the rider it was traded
	// from, named as they were then. Monsters from before stay NULL: their origin is unknown.
	script(`ALTER TABLE player_monsters ADD COLUMN origin_kind INTEGER CHECK (origin_kind BETWEEN 1 AND 3);
	ALTER TABLE player_monsters ADD COLUMN origin_map INTEGER
		CHECK (origin_map >= 0 AND (origin_map IS NOT NULL) = (COALESCE(origin_kind, 0) IN (1, 3)));
	ALTER TABLE player_monsters ADD COLUMN origin_name TEXT
		CHECK (origin_name <> '' AND (origin_name IS NOT NULL) = (COALESCE(origin_kind, 0) = 2));`),
	// Players without Discord are named by game.GuestName unless they chose a name, and the
	// stored name is only ever a chosen one. Guests were stored as "Rider <id>", which
	// nobody chose (a guest who typed exactly that gets their generated name instead).
	script(`UPDATE players SET name='' WHERE discord_id IS NULL AND name = 'Rider ' || id;`),
}

func setup(db *sqlx.DB) error {
	// Foreign keys stay off while migrating so tables can be rebuilt; they're checked
	// before the migration commits. Commits never checkpoint the WAL; see checkpointer.
	for _, stmt := range []string{"PRAGMA busy_timeout=5000", "PRAGMA journal_mode=WAL", "PRAGMA synchronous=NORMAL", "PRAGMA wal_autocheckpoint=0", "PRAGMA foreign_keys=OFF"} {
		if _, err := db.Exec(stmt); err != nil {
			return err
		}
	}
	tx, err := db.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var version int
	if err = tx.Get(&version, "PRAGMA user_version"); err != nil {
		return err
	}
	if version > len(migrations) {
		return fmt.Errorf("unsupported database schema version %d", version)
	}
	for ; version < len(migrations); version++ {
		if err = migrations[version](tx); err != nil {
			return fmt.Errorf("migrate schema to version %d: %w", version+1, err)
		}
	}
	var broken []struct {
		Table  string        `db:"table"`
		Row    sql.NullInt64 `db:"rowid"`
		Parent string        `db:"parent"`
		FKID   int           `db:"fkid"`
	}
	if err = tx.Select(&broken, "PRAGMA foreign_key_check"); err != nil {
		return err
	}
	if len(broken) > 0 {
		return fmt.Errorf("migrated database has %d rows with missing references, such as in %s to %s", len(broken), broken[0].Table, broken[0].Parent)
	}
	if _, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", version)); err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	_, err = db.Exec("PRAGMA foreign_keys=ON")
	return err
}

// Identity is a verified Discord account. ID is Discord's immutable user ID.
type Identity struct {
	ID, Name              string // Name is the account label displayed in Account.
	Username, DisplayName string // Verified username and optional global display name.
}

// Login finds or creates the player for a Discord account and starts a session for it.
// A returning account keeps its rider name and progress; Discord name and activity are refreshed.
func (db *DB) Login(who Identity, tokenHash []byte, expires time.Time) (int64, error) {
	var id int64
	created := false
	err := db.transact(func(tx txn) error {
		created = false
		now := time.Now().UnixMilli()
		name := game.DiscordTrainerName(who.DisplayName, who.Username)
		err := tx.Get(&id, `INSERT INTO players(discord_id, discord_name, discord_username, discord_display_name, name, last_seen)
			VALUES (?,?,NULLIF(?, ''),NULLIF(?, ''),?,?) ON CONFLICT(discord_id) DO NOTHING RETURNING id`,
			who.ID, who.Name, who.Username, who.DisplayName, name, now)
		switch {
		case err == nil:
			created = true
			fresh := game.NewPlayer()
			fresh.ID, fresh.Name = id, name
			err = save(tx, fresh)
		case errors.Is(err, sql.ErrNoRows):
			err = tx.Get(&id, `UPDATE players SET discord_name=?, discord_username=NULLIF(?, ''),
				discord_display_name=NULLIF(?, ''), last_seen=MAX(COALESCE(last_seen, ?), ?)
				WHERE discord_id=? RETURNING id`, who.Name, who.Username, who.DisplayName, now, now, who.ID)
		}
		if err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO sessions(token_hash, player_id, expires) VALUES (?,?,?)", tokenHash, id, expires.Unix())
		return err
	})
	if err == nil && created {
		db.accounts.Add(1)
	}
	return id, err
}

var (
	ErrDiscordNameUnknown = errors.New("sign in again with Discord before resetting your nickname")
	ErrNotLinked          = errors.New("player is not linked to a Discord account")
)

// SetNickname changes only the presentation name and returns the name now shown. Reset
// reads the most recent verified Discord identity in the same transaction as the update.
func (db *DB) SetNickname(id int64, name string, reset bool) (string, error) {
	err := db.transact(func(tx txn) error {
		if reset {
			var linked bool
			var display, username sql.NullString
			err := tx.QueryRow(`SELECT discord_id IS NOT NULL, discord_display_name, discord_username FROM players WHERE id=?`, id).
				Scan(&linked, &display, &username)
			if err != nil {
				return err
			}
			if !linked {
				return ErrNotLinked
			}
			if !display.Valid && !username.Valid {
				return ErrDiscordNameUnknown
			}
			name = game.DiscordTrainerName(display.String, username.String)
			if name == "" {
				name = fmt.Sprintf("Rider %d", id)
			}
		}
		// A guest's generated name is never stored: choosing it clears the chosen name.
		return tx.Get(&name, `UPDATE players SET name=CASE WHEN discord_id IS NULL AND ?1 = rider_name(id, 1, '') THEN '' ELSE ?1 END
			WHERE id=?2 RETURNING rider_name(id, discord_id IS NULL, name)`, name, id)
	})
	return name, err
}

type Session struct {
	PlayerID    int64
	DiscordName string
	// Guest is whether the player has no Discord account.
	Guest   bool
	Expires time.Time
}

// Session returns the unexpired session for a token hash, or sql.ErrNoRows.
func (db *DB) Session(tokenHash []byte, now time.Time) (Session, error) {
	var s Session
	var expires int64
	err := db.sql.QueryRow(`SELECT s.player_id, p.discord_name, p.discord_id IS NULL, s.expires FROM sessions s
		JOIN players p ON p.id = s.player_id WHERE s.token_hash=? AND s.expires>?`, tokenHash, now.Unix()).
		Scan(&s.PlayerID, &s.DiscordName, &s.Guest, &expires)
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

// Summary describes a saved player for administrators.
type Summary struct {
	ID          int64  `db:"id"`
	DiscordID   string `db:"discord_id"`
	DiscordName string `db:"discord_name"`
	Name        string `db:"name"`
	Party       int    `db:"party"`
	Stored      int    `db:"stored"`
	Money       int    `db:"money"`
	Badges      int    `db:"badges"`
	LastSeen    int64  `db:"last_seen"` // Unix milliseconds; zero for no recorded activity.
}

const summary = `SELECT p.id, COALESCE(p.discord_id, '') AS discord_id, p.discord_name, ` + riderName + ` AS name,
	(SELECT COUNT(*) FROM player_monsters m WHERE m.player_id = p.id AND m.party_slot IS NOT NULL) AS party,
	(SELECT COUNT(*) FROM player_monsters m WHERE m.player_id = p.id AND m.storage_slot IS NOT NULL) AS stored,
	p.money, (SELECT COUNT(*) FROM player_badges b WHERE b.player_id = p.id) AS badges, COALESCE(p.last_seen, 0) AS last_seen
	FROM players p`

func (db *DB) Players() ([]Summary, error) {
	var out []Summary
	return out, db.sql.Select(&out, summary+` ORDER BY p.id`)
}

// Summary describes one player, or returns sql.ErrNoRows.
func (db *DB) Summary(id int64) (Summary, error) {
	var out Summary
	return out, db.sql.Get(&out, summary+` WHERE p.id=?`, id)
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
	var started bool
	switch err = tx.QueryRow(`SELECT id, EXISTS(SELECT 1 FROM player_monsters m WHERE m.player_id = p.id)
		FROM players p WHERE discord_id=?`, discordID).Scan(&other, &started); {
	case err == nil:
		if started {
			return fmt.Errorf("Discord user %s already plays as player %d", discordID, other)
		}
		// Its sessions end too, so that browser signs in again and reaches the linked rider.
		if _, err = tx.Exec("UPDATE players SET discord_id=NULL, discord_username=NULL, discord_display_name=NULL WHERE id=?", other); err != nil {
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
	if err = tx.Commit(); err != nil {
		return err
	}
	return db.count()
}

// Close stops the background checkpoints, closes the writer and then checkpoints the whole
// WAL into the database file. Later calls return the first call's result.
func (db *DB) Close() error {
	db.closing.Do(func() {
		db.wal.halt()
		err := errors.Join(db.stmts.close(), db.sql.Close())
		db.closed = errors.Join(err, db.wal.close())
	})
	return db.closed
}
