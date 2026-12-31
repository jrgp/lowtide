package storage

import (
	"database/sql"
	"errors"
	"time"

	"lowtide/internal/game"
)

// guest matches guest players: no Discord account, and activity recorded. Players from
// before Discord sign-in, and expired guests kept for other players' duel history, have no
// recorded activity, so they are neither guests nor ever expired.
const guest = `discord_id IS NULL AND last_seen IS NOT NULL`

// expired matches the rows of expired guests kept for other players' duel history.
const expired = `discord_id IS NULL AND last_seen IS NULL AND NOT EXISTS (SELECT 1 FROM player_positions pos WHERE pos.player_id=players.id)`

// ErrSessionEnded means the session that asked to link a guest no longer exists, for
// example because the guest expired.
var ErrSessionEnded = errors.New("session ended")

// CreateGuest creates a guest player and starts a session for it. The guest has no name
// stored, so it is shown with its generated name, game.GuestName.
func (db *DB) CreateGuest(tokenHash []byte, expires time.Time) (int64, error) {
	var id int64
	err := db.transact(func(tx txn) error {
		if err := tx.Get(&id, `INSERT INTO players(last_seen) VALUES (?) RETURNING id`, time.Now().UnixMilli()); err != nil {
			return err
		}
		fresh := game.NewPlayer()
		fresh.ID = id
		if err := save(tx, fresh); err != nil {
			return err
		}
		_, err := tx.Exec("INSERT INTO sessions(token_hash, player_id, expires) VALUES (?,?,?)", tokenHash, id, expires.Unix())
		return err
	})
	if err == nil {
		db.guests.Add(1)
	}
	return id, err
}

// RenewSession extends an unexpired session.
func (db *DB) RenewSession(tokenHash []byte, now, expires time.Time) error {
	_, err := db.sql.Exec("UPDATE sessions SET expires=? WHERE token_hash=? AND expires>?", expires.Unix(), tokenHash, now.Unix())
	return err
}

// LinkGuest attaches a verified Discord account to the guest whose session is session,
// keeping the player and all its progress, and replaces that session with a new one. If
// another player already has the Discord account, nothing changes and that player's ID
// is returned. It fails with ErrSessionEnded if the session has ended, such as when the
// guest expired, and with ErrLinked if the guest was linked meanwhile.
func (db *DB) LinkGuest(id int64, session []byte, who Identity, tokenHash []byte, expires time.Time) (owner int64, err error) {
	err = db.transact(func(tx txn) error {
		owner = 0
		now := time.Now()
		var ok bool
		err := tx.Get(&ok, `SELECT 1 FROM sessions WHERE token_hash=? AND player_id=? AND expires>?`, session, id, now.Unix())
		if errors.Is(err, sql.ErrNoRows) {
			return ErrSessionEnded
		}
		if err != nil {
			return err
		}
		err = tx.Get(&owner, `SELECT id FROM players WHERE discord_id=?`, who.ID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		// A guest that never chose a name takes its Discord name, as a new Discord rider does.
		result, err := tx.Exec(`UPDATE players SET discord_id=?, discord_name=?, discord_username=NULLIF(?, ''),
			discord_display_name=NULLIF(?, ''), name=CASE WHEN name='' THEN ? ELSE name END,
			last_seen=MAX(COALESCE(last_seen, ?), ?) WHERE id=? AND discord_id IS NULL`,
			who.ID, who.Name, who.Username, who.DisplayName, game.DiscordTrainerName(who.DisplayName, who.Username),
			now.UnixMilli(), now.UnixMilli(), id)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, ErrLinked)
		}
		if _, err = tx.Exec("DELETE FROM sessions WHERE token_hash=?", session); err != nil {
			return err
		}
		_, err = tx.Exec("INSERT INTO sessions(token_hash, player_id, expires) VALUES (?,?,?)", tokenHash, id, expires.Unix())
		return err
	})
	if err == nil && owner == 0 {
		db.guests.Add(-1)
		db.accounts.Add(1)
	}
	return owner, err
}

// StaleGuests lists up to limit guests, after the ID after, last active before cutoff.
func (db *DB) StaleGuests(cutoff time.Time, after int64, limit int) ([]int64, error) {
	var ids []int64
	return ids, db.sql.Select(&ids, `SELECT id FROM players WHERE `+guest+` AND last_seen < ? AND id > ? ORDER BY id LIMIT ?`,
		cutoff.UnixMilli(), after, limit)
}

// guestTables hold only the guest's own data, children before parents.
var guestTables = []string{"monster_moves", "battle_foes", "player_monsters", "player_positions", "player_inventory",
	"player_badges", "player_collection", "player_discoveries", "player_trainer_wins", "player_gym_records",
	"player_streaks", "sessions"}

// DeleteGuest deletes a guest last active before cutoff, with its sessions, monsters and
// progress, in one transaction. It reports false, changing nothing, if the player is not
// such a guest, for example because it played or linked Discord since it was listed.
//
// Other players keep their duels against the guest. While any remain, the guest's row and
// its side of those duels stay, with only the name and appearance the history shows and
// no position or activity, so it is no longer a guest, in the directory or able to play.
// Duels against players that are gone are nobody's history and are deleted.
func (db *DB) DeleteGuest(id int64, cutoff time.Time) (bool, error) {
	deleted := false
	err := db.transact(func(tx txn) error {
		deleted = false
		var ok bool
		err := tx.Get(&ok, `SELECT 1 FROM players WHERE id=? AND `+guest+` AND last_seen < ?`, id, cutoff.UnixMilli())
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		for _, table := range guestTables {
			if _, err := tx.Exec(`DELETE FROM `+table+` WHERE player_id=?`, id); err != nil {
				return err
			}
		}
		// Every player that can still play has a position.
		var orphans []struct {
			Duel     int64 `db:"duel_id"`
			Opponent int64 `db:"opponent_id"`
		}
		if err := tx.Select(&orphans, `SELECT duel_id, opponent_id FROM duel_sides s WHERE player_id=? AND NOT EXISTS
			(SELECT 1 FROM player_positions pos WHERE pos.player_id=s.opponent_id)`, id); err != nil {
			return err
		}
		for _, o := range orphans {
			if _, err := tx.Exec(`DELETE FROM duel_sides WHERE duel_id=?`, o.Duel); err != nil {
				return err
			}
		}
		var remembered bool
		if err := tx.Get(&remembered, `SELECT EXISTS(SELECT 1 FROM duel_sides WHERE player_id=?)`, id); err != nil {
			return err
		}
		if remembered {
			_, err = tx.Exec(`UPDATE players SET last_seen=NULL, discord_name='', money=0, next_monster_id=1, turn=0,
				respawn_map=NULL, respawn_x=NULL, respawn_y=NULL, respawn_dir=0, earlier_duel_wins=0, earlier_duel_losses=0,
				earlier_duel_completed=0, battle_title=NULL, battle_wild=0, battle_trainer=NULL, battle_badge=0, battle_rematch=0,
				battle_prize=0, battle_active=0, battle_enemy=0, battle_log=NULL, unseen_duel_id=NULL WHERE id=?`, id)
		} else {
			_, err = tx.Exec(`DELETE FROM players WHERE id=?`, id)
		}
		if err != nil {
			return err
		}
		for _, o := range orphans {
			if _, err := tx.Exec(`DELETE FROM duels WHERE id=?`, o.Duel); err != nil {
				return err
			}
			// An expired guest kept only for this duel isn't needed any more.
			if _, err := tx.Exec(`DELETE FROM players WHERE id=? AND `+expired+` AND NOT EXISTS
				(SELECT 1 FROM duel_sides WHERE player_id=players.id)`, o.Opponent); err != nil {
				return err
			}
		}
		deleted = true
		return nil
	})
	if err == nil && deleted {
		db.guests.Add(-1)
	}
	return deleted, err
}
