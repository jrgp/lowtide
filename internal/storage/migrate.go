package storage

import (
	"database/sql"
	"fmt"

	"github.com/jmoiron/sqlx"
)

// playerSchema stores player state relationally. Scalars live on players, including those of
// the battle in progress; a separate table holds each one-to-many relationship, including
// the battle's opposing monsters. player_positions is the one one-to-one table: walking
// updates it constantly, and its small rowid-keyed rows batch well and keep those writes
// from rewriting the wider players row.
const playerSchema = `
CREATE TABLE players (
	id INTEGER PRIMARY KEY,
	discord_id TEXT UNIQUE,
	discord_name TEXT NOT NULL DEFAULT '',
	name TEXT NOT NULL DEFAULT '',
	appearance INTEGER NOT NULL DEFAULT 0 CHECK (appearance >= 0),
	money INTEGER NOT NULL DEFAULT 0 CHECK (money >= 0),
	next_monster_id INTEGER NOT NULL DEFAULT 1 CHECK (next_monster_id >= 0),
	turn INTEGER NOT NULL DEFAULT 0,
	respawn_map INTEGER,
	respawn_x INTEGER,
	respawn_y INTEGER,
	respawn_dir INTEGER NOT NULL DEFAULT 0,
	earlier_duel_wins INTEGER NOT NULL DEFAULT 0 CHECK (earlier_duel_wins >= 0),
	earlier_duel_losses INTEGER NOT NULL DEFAULT 0 CHECK (earlier_duel_losses >= 0),
	earlier_duel_completed INTEGER NOT NULL DEFAULT 0 CHECK (earlier_duel_completed >= 0),
	-- The wild or trainer battle in progress; battle_title is NULL outside battles.
	battle_title TEXT CHECK (battle_title <> ''),
	battle_wild INTEGER NOT NULL DEFAULT 0 CHECK (battle_wild IN (0, 1)),
	battle_trainer INTEGER CHECK (battle_trainer >= 0), -- NULL in wild battles
	battle_badge INTEGER NOT NULL DEFAULT 0 CHECK (battle_badge >= 0),
	battle_prize INTEGER NOT NULL DEFAULT 0 CHECK (battle_prize >= 0),
	battle_active INTEGER NOT NULL DEFAULT 0 CHECK (battle_active >= 0),
	battle_enemy INTEGER NOT NULL DEFAULT 0 CHECK (battle_enemy >= 0),
	-- The latest turn's messages, one per line, for display only.
	battle_log TEXT,
	unseen_duel_id INTEGER REFERENCES duels(id),
	CHECK ((respawn_map IS NULL) = (respawn_x IS NULL) AND (respawn_map IS NULL) = (respawn_y IS NULL)),
	CHECK (CASE WHEN battle_title IS NULL
		THEN (battle_wild, battle_badge, battle_prize, battle_active, battle_enemy) = (0, 0, 0, 0, 0)
			AND battle_trainer IS NULL AND battle_log IS NULL
		ELSE battle_wild = (battle_trainer IS NULL) END)
);
CREATE TABLE player_positions (
	player_id INTEGER PRIMARY KEY REFERENCES players(id),
	map INTEGER NOT NULL,
	x INTEGER NOT NULL,
	y INTEGER NOT NULL,
	dir INTEGER NOT NULL
);
CREATE TABLE player_monsters (
	player_id INTEGER NOT NULL REFERENCES players(id),
	id INTEGER NOT NULL,
	species INTEGER NOT NULL CHECK (species >= 0),
	level INTEGER NOT NULL CHECK (level >= 0),
	xp INTEGER NOT NULL CHECK (xp >= 0),
	hp INTEGER NOT NULL CHECK (hp >= 0),
	party_slot INTEGER CHECK (party_slot >= 0),
	storage_slot INTEGER CHECK (storage_slot >= 0),
	attack_stage INTEGER NOT NULL DEFAULT 0,
	defense_stage INTEGER NOT NULL DEFAULT 0,
	speed_stage INTEGER NOT NULL DEFAULT 0,
	aim_stage INTEGER NOT NULL DEFAULT 0,
	condition INTEGER NOT NULL DEFAULT 0,
	actions INTEGER NOT NULL DEFAULT 0,
	-- Party monsters that damaged the current opponent share its XP, in this order.
	battle_hit_order INTEGER CHECK (battle_hit_order > 0),
	PRIMARY KEY (player_id, id),
	CHECK ((party_slot IS NULL) <> (storage_slot IS NULL)),
	CHECK (battle_hit_order IS NULL OR party_slot IS NOT NULL)
) WITHOUT ROWID;
CREATE UNIQUE INDEX player_monsters_party ON player_monsters(player_id, party_slot) WHERE party_slot IS NOT NULL;
CREATE UNIQUE INDEX player_monsters_storage ON player_monsters(player_id, storage_slot) WHERE storage_slot IS NOT NULL;
CREATE TABLE monster_moves (
	player_id INTEGER NOT NULL,
	monster_id INTEGER NOT NULL,
	move INTEGER NOT NULL CHECK (move >= 0),
	slot INTEGER CHECK (slot BETWEEN 0 AND 3),
	pp INTEGER NOT NULL CHECK (pp >= 0),
	PRIMARY KEY (player_id, monster_id, move),
	CHECK (slot IS NOT NULL OR pp = 0),
	FOREIGN KEY (player_id, monster_id) REFERENCES player_monsters(player_id, id) DEFERRABLE INITIALLY DEFERRED
) WITHOUT ROWID;
CREATE UNIQUE INDEX monster_moves_slot ON monster_moves(player_id, monster_id, slot) WHERE slot IS NOT NULL;
-- The opposing monsters of the battle in progress, in the order they are sent out. Their
-- moves follow from species and level, so only each move slot's remaining PP is kept.
CREATE TABLE battle_foes (
	player_id INTEGER NOT NULL REFERENCES players(id),
	slot INTEGER NOT NULL CHECK (slot >= 0),
	species INTEGER NOT NULL CHECK (species >= 0),
	level INTEGER NOT NULL CHECK (level >= 0),
	hp INTEGER NOT NULL CHECK (hp >= 0),
	pp_0 INTEGER NOT NULL CHECK (pp_0 >= 0),
	pp_1 INTEGER NOT NULL CHECK (pp_1 >= 0),
	pp_2 INTEGER NOT NULL CHECK (pp_2 >= 0),
	pp_3 INTEGER NOT NULL CHECK (pp_3 >= 0),
	attack_stage INTEGER NOT NULL DEFAULT 0,
	defense_stage INTEGER NOT NULL DEFAULT 0,
	speed_stage INTEGER NOT NULL DEFAULT 0,
	aim_stage INTEGER NOT NULL DEFAULT 0,
	condition INTEGER NOT NULL DEFAULT 0,
	actions INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY (player_id, slot)
) WITHOUT ROWID;
CREATE TABLE player_inventory (
	player_id INTEGER NOT NULL REFERENCES players(id),
	item INTEGER NOT NULL CHECK (item >= 0),
	quantity INTEGER NOT NULL CHECK (quantity > 0),
	PRIMARY KEY (player_id, item)
) WITHOUT ROWID;
CREATE TABLE player_badges (
	player_id INTEGER NOT NULL REFERENCES players(id),
	badge INTEGER NOT NULL CHECK (badge >= 0),
	PRIMARY KEY (player_id, badge)
) WITHOUT ROWID;
CREATE TABLE player_collection (
	player_id INTEGER NOT NULL REFERENCES players(id),
	species INTEGER NOT NULL CHECK (species >= 0),
	caught INTEGER NOT NULL CHECK (caught IN (0, 1)),
	PRIMARY KEY (player_id, species)
) WITHOUT ROWID;
CREATE TABLE player_discoveries (
	player_id INTEGER NOT NULL REFERENCES players(id),
	map INTEGER NOT NULL CHECK (map >= 0),
	PRIMARY KEY (player_id, map)
) WITHOUT ROWID;
CREATE TABLE player_trainer_rematches (
	player_id INTEGER NOT NULL REFERENCES players(id),
	map INTEGER NOT NULL CHECK (map >= 0),
	trainer INTEGER NOT NULL CHECK (trainer >= 0),
	ready_at INTEGER NOT NULL,
	PRIMARY KEY (player_id, map, trainer)
) WITHOUT ROWID;
`

// splitPlayerState converts every JSON save into the tables of playerSchema, using the
// same conversion the game saves with. Sessions and duels keep their player IDs.
func splitPlayerState(tx *sqlx.Tx) error {
	var old []struct {
		ID          int64          `db:"id"`
		DiscordID   sql.NullString `db:"discord_id"`
		DiscordName string         `db:"discord_name"`
		State       string         `db:"state"`
	}
	if err := tx.Select(&old, "SELECT id, discord_id, discord_name, state FROM players ORDER BY id"); err != nil {
		return err
	}
	if _, err := tx.Exec("DROP TABLE players;" + playerSchema); err != nil {
		return err
	}
	for _, row := range old {
		p, unseen, err := decodeSave([]byte(row.State))
		if err != nil {
			return fmt.Errorf("player %d: %w", row.ID, err)
		}
		p.ID = row.ID
		if unseen {
			// A rider away when a duel ended can't have dueled since, so it was their latest.
			if err := tx.Get(&p.UnseenDuel, "SELECT COALESCE(MAX(duel_id), 0) FROM duel_sides WHERE player_id=?", p.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec("INSERT INTO players(id, discord_id, discord_name) VALUES (?,?,?)", row.ID, row.DiscordID, row.DiscordName); err != nil {
			return err
		}
		// Migrations run before statements are prepared, so this save prepares its own.
		if err := save(txn{Tx: tx, legacyPlayerSchema: true}, p); err != nil {
			return fmt.Errorf("player %d: %w", row.ID, err)
		}
	}
	return nil
}
