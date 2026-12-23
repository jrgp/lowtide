package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jmoiron/sqlx"

	"lowtide/internal/game"
)

// ErrDuelRecorded reports a duel whose result was already saved. The saved players are
// authoritative; reload them rather than applying the result again.
var ErrDuelRecorded = errors.New("duel result already recorded")

// Duel is a completed duel. Sides are in the same order as the players passed to SaveDuel.
type Duel struct {
	Key               string
	Started, Finished time.Time
	Turns             int
	Reason            string
	Sides             [2]game.DuelSide
	// Unseen marks sides whose rider was away when the duel ended.
	Unseen [2]bool
}

// SaveDuel records a completed duel and saves both players, with the XP they earned, in
// one transaction, returning the duel's ID. The match key makes completion retryable and
// the record unique. Set a player's UnseenDuel to the returned ID after saving if they
// missed the results screen; SaveDuel saves it with them for sides marked Unseen.
func (db *DB) SaveDuel(d Duel, a, b game.Player) (int64, error) {
	var id int64
	return id, db.transact(func(tx *sqlx.Tx) error {
		err := tx.Get(&id, `INSERT INTO duels(match_key, started, finished, turns, reason) VALUES (?,?,?,?,?)
			ON CONFLICT(match_key) DO NOTHING RETURNING id`,
			d.Key, d.Started.UnixMilli(), d.Finished.UnixMilli(), d.Turns, d.Reason)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrDuelRecorded
		}
		if err != nil {
			return err
		}
		for i, side := range d.Sides {
			team, err := json.Marshal(side.Team)
			if err != nil {
				return err
			}
			if _, err := tx.Exec(`INSERT INTO duel_sides(player_id, duel_id, opponent_id, result, defeated, xp, team)
				VALUES (?,?,?,?,?,?,?)`, side.Player, id, d.Sides[1-i].Player, side.Result, side.Defeated, side.XP, string(team)); err != nil {
				return err
			}
		}
		for i, p := range []game.Player{a, b} {
			if d.Unseen[i] {
				p.UnseenDuel = id
			}
			if err := save(tx, p); err != nil {
				return err
			}
		}
		return nil
	})
}

// Players' current names and looks come from the players table, so renames and new looks
// apply to their whole history.
const (
	riderName       = `COALESCE(NULLIF(p.name, ''), 'Rider ' || p.id)`
	riderAppearance = `p.appearance`
)

// Record derives a player's record from their recorded duels, against one opponent or,
// when opponent is zero, everyone.
func (db *DB) Record(player, opponent int64) (game.DuelRecord, error) {
	where, args := "s.player_id=?", []any{player}
	if opponent != 0 {
		where, args = where+" AND s.opponent_id=?", append(args, opponent)
	}
	var r game.DuelRecord
	err := db.sql.QueryRow(`SELECT COALESCE(SUM(s.result=1), 0), COALESCE(SUM(s.result=-1), 0), COALESCE(SUM(s.result=0), 0),
		COALESCE(SUM(s.xp), 0), COUNT(DISTINCT s.opponent_id), COALESCE(MIN(d.finished), 0), COALESCE(MAX(d.finished), 0)
		FROM duel_sides s JOIN duels d ON d.id = s.duel_id WHERE `+where, args...).
		Scan(&r.Wins, &r.Losses, &r.Draws, &r.XP, &r.Opponents, &r.First, &r.Last)
	if err != nil || r.Duels() == 0 {
		return r, err
	}
	// Consecutive equal results form runs: each result's row number among all duels minus
	// its row number among duels with the same result is constant within a run.
	err = db.sql.QueryRow(`WITH s AS (
			SELECT s.duel_id, s.result, ROW_NUMBER() OVER (ORDER BY s.duel_id) -
				ROW_NUMBER() OVER (PARTITION BY s.result ORDER BY s.duel_id) AS run
			FROM duel_sides s WHERE `+where+`),
		runs AS (SELECT result, COUNT(*) AS n, MAX(duel_id) AS last FROM s GROUP BY result, run)
		SELECT COALESCE((SELECT MAX(n) FROM runs WHERE result=1), 0),
			(SELECT result*n FROM runs ORDER BY last DESC LIMIT 1)`, args...).Scan(&r.BestStreak, &r.Streak)
	if err != nil {
		return r, err
	}
	rows, err := db.sql.Query(`SELECT s.result FROM duel_sides s WHERE `+where+` ORDER BY s.duel_id DESC LIMIT 10`, args...)
	if err != nil {
		return r, err
	}
	for rows.Next() {
		var result int
		if err = rows.Scan(&result); err != nil {
			break
		}
		r.Recent = append(r.Recent, result)
	}
	return r, errors.Join(err, rows.Err(), rows.Close())
}

// Rival orders.
const (
	ByRecent = iota
	ByDuels
	ByWinRate
)

// Rivals lists a player's opponents with their head-to-head records, one page at a time.
// more reports whether another page follows.
func (db *DB) Rivals(player int64, order, offset, limit int) (rivals []game.Rival, more bool, err error) {
	sort := map[int]string{
		ByRecent:  "t.last DESC",
		ByDuels:   "t.n DESC, t.last DESC",
		ByWinRate: "CAST(t.w AS REAL) / t.n DESC, t.n DESC, t.last DESC",
	}[order]
	if sort == "" {
		return nil, false, fmt.Errorf("unknown rival order %d", order)
	}
	rows, err := db.sql.Query(`WITH mine AS (SELECT opponent_id, duel_id, result FROM duel_sides WHERE player_id=?),
		s AS (SELECT opponent_id, duel_id, result,
			ROW_NUMBER() OVER (PARTITION BY opponent_id ORDER BY duel_id) -
			ROW_NUMBER() OVER (PARTITION BY opponent_id, result ORDER BY duel_id) AS run FROM mine),
		runs AS (SELECT opponent_id, result, COUNT(*) AS n, MAX(duel_id) AS last FROM s GROUP BY opponent_id, result, run),
		-- SQLite takes the bare result*n from the row holding MAX(last): the latest run.
		streaks AS (SELECT opponent_id, result*n AS streak, MAX(last) FROM runs GROUP BY opponent_id),
		best AS (SELECT opponent_id, MAX(n) AS best FROM runs WHERE result=1 GROUP BY opponent_id),
		t AS (SELECT opponent_id, SUM(result=1) AS w, SUM(result=-1) AS l, SUM(result=0) AS dr, COUNT(*) AS n,
			MIN(duel_id) AS first, MAX(duel_id) AS last FROM mine GROUP BY opponent_id)
		SELECT t.opponent_id, `+riderName+`, `+riderAppearance+`, t.w, t.l, t.dr, st.streak, COALESCE(b.best, 0),
			f.finished, d.finished
		FROM t JOIN players p ON p.id = t.opponent_id JOIN streaks st ON st.opponent_id = t.opponent_id
		LEFT JOIN best b ON b.opponent_id = t.opponent_id
		JOIN duels f ON f.id = t.first JOIN duels d ON d.id = t.last
		ORDER BY `+sort+` LIMIT ? OFFSET ?`, player, limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var r game.Rival
		if err = rows.Scan(&r.ID, &r.Name, &r.Appearance, &r.Record.Wins, &r.Record.Losses, &r.Record.Draws,
			&r.Record.Streak, &r.Record.BestStreak, &r.Record.First, &r.Record.Last); err != nil {
			break
		}
		rivals = append(rivals, r)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return nil, false, err
	}
	if len(rivals) > limit {
		return rivals[:limit], true, nil
	}
	return rivals, false, nil
}

// Rival returns an opponent's current name and look with the player's record against them.
func (db *DB) Rival(player, opponent int64) (game.Rival, error) {
	r := game.Rival{ID: opponent}
	err := db.sql.QueryRow(`SELECT `+riderName+`, `+riderAppearance+` FROM players p WHERE p.id=?`, opponent).Scan(&r.Name, &r.Appearance)
	if err != nil {
		return r, err
	}
	r.Record, err = db.Record(player, opponent)
	return r, err
}

// History lists a player's duels, newest first, optionally against one opponent and with
// one result (-1, 0 or 1; nil for all).
func (db *DB) History(player, opponent int64, result *int, offset, limit int) (duels []game.DuelEntry, more bool, err error) {
	where, args := "s.player_id=?", []any{player}
	if opponent != 0 {
		where, args = where+" AND s.opponent_id=?", append(args, opponent)
	}
	if result != nil {
		where, args = where+" AND s.result=?", append(args, *result)
	}
	rows, err := db.sql.Query(`SELECT d.id, s.opponent_id, `+riderName+`, d.started, d.finished, d.turns, s.result, d.reason,
		s.defeated, s.xp FROM duel_sides s JOIN duels d ON d.id = s.duel_id JOIN players p ON p.id = s.opponent_id
		WHERE `+where+` ORDER BY s.duel_id DESC LIMIT ? OFFSET ?`, append(args, limit+1, offset)...)
	if err != nil {
		return nil, false, err
	}
	for rows.Next() {
		var e game.DuelEntry
		if err = rows.Scan(&e.ID, &e.Opponent, &e.OpponentName, &e.Started, &e.Finished, &e.Turns, &e.Result, &e.Reason,
			&e.Defeated, &e.XP); err != nil {
			break
		}
		duels = append(duels, e)
	}
	if err = errors.Join(err, rows.Err(), rows.Close()); err != nil {
		return nil, false, err
	}
	if len(duels) > limit {
		return duels[:limit], true, nil
	}
	return duels, false, nil
}

// DuelDetail returns one of the player's duels with both teams. It returns sql.ErrNoRows
// unless the player took part.
func (db *DB) DuelDetail(player, duel int64) (game.DuelDetail, error) {
	var d game.DuelDetail
	var teams [2]string
	me, them := &d.Sides[0], &d.Sides[1]
	err := db.sql.QueryRow(`SELECT d.id, d.started, d.finished, d.turns, d.reason,
		me.player_id, me.result, me.defeated, me.xp, me.team, them.player_id, them.result, them.defeated, them.xp, them.team,
		`+riderName+`, `+riderAppearance+`
		FROM duels d JOIN duel_sides me ON me.duel_id = d.id AND me.player_id = ?
		JOIN duel_sides them ON them.duel_id = d.id AND them.player_id = me.opponent_id
		JOIN players p ON p.id = them.player_id WHERE d.id = ?`, player, duel).
		Scan(&d.ID, &d.Started, &d.Finished, &d.Turns, &d.Reason,
			&me.Player, &me.Result, &me.Defeated, &me.XP, &teams[0], &them.Player, &them.Result, &them.Defeated, &them.XP, &teams[1],
			&them.Name, &them.Appearance)
	if err != nil {
		return d, err
	}
	for i, raw := range teams {
		if err := json.Unmarshal([]byte(raw), &d.Sides[i].Team); err != nil {
			return d, fmt.Errorf("duel %d team: %w", duel, err)
		}
	}
	d.Opponent, d.OpponentName, d.Result, d.Defeated, d.XP = them.Player, them.Name, me.Result, me.Defeated, me.XP
	return d, nil
}
