package storage

import (
	"time"

	"lowtide/internal/game"
)

type DirectoryRider struct {
	ID         int64  `db:"id"`
	Name       string `db:"name"`
	Appearance int    `db:"appearance"`
	Map        int    `db:"map"`
	Badges     int    `db:"badges"`
	LastSeen   int64  `db:"last_seen"` // Unix milliseconds; zero for no recorded activity.
}

// listed matches the players in the directory: Discord accounts and guests, but not
// players from before Discord sign-in or expired guests kept for duel history.
const listed = `(p.discord_id IS NOT NULL OR p.last_seen IS NOT NULL)`

// MarkSeen advances activity without rewriting the player's gameplay state.
func (db *DB) MarkSeen(id int64, at time.Time) error {
	ms := at.UnixMilli()
	_, err := db.sql.Exec(`UPDATE players SET last_seen=? WHERE id=? AND (last_seen IS NULL OR last_seen < ?)`, ms, id, ms)
	return err
}

func (db *DB) Directory(offset, size int) ([]DirectoryRider, bool, error) {
	var out []DirectoryRider
	err := db.sql.Select(&out, `SELECT p.id, `+riderName+` AS name, p.appearance, pos.map,
		(SELECT COUNT(*) FROM player_badges b WHERE b.player_id=p.id) AS badges,
		COALESCE(p.last_seen, 0) AS last_seen
		FROM players p JOIN player_positions pos ON pos.player_id=p.id
		WHERE `+listed+` ORDER BY p.last_seen DESC, p.id LIMIT ? OFFSET ?`, size+1, offset)
	if err != nil {
		return nil, false, err
	}
	for i := range out {
		if out[i].Map < 0 || out[i].Map >= len(game.World) {
			out[i].Map = game.Start.Map
		}
	}
	return out[:min(size, len(out))], len(out) > size, nil
}

// LastSeen also checks that the target belongs to an account in the directory.
func (db *DB) LastSeen(id int64) (int64, error) {
	var ms int64
	err := db.sql.Get(&ms, `SELECT COALESCE(last_seen, 0) FROM players p WHERE id=? AND `+listed, id)
	return ms, err
}
