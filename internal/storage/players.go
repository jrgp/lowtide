package storage

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math/bits"
	"slices"
	"strings"

	"lowtide/internal/game"
)

// The row types mirror the player tables. A player's state is one players row, one
// player_positions row and sets of child rows, all keyed by player_id.
type (
	playerRow struct {
		ID               int64          `db:"id"`
		Name             string         `db:"name"`
		Appearance       int            `db:"appearance"`
		Money            int            `db:"money"`
		NextMonsterID    int            `db:"next_monster_id"`
		Turn             int            `db:"turn"`
		RespawnMap       sql.NullInt64  `db:"respawn_map"`
		RespawnX         sql.NullInt64  `db:"respawn_x"`
		RespawnY         sql.NullInt64  `db:"respawn_y"`
		RespawnDir       int            `db:"respawn_dir"`
		EarlierWins      int            `db:"earlier_duel_wins"`
		EarlierLosses    int            `db:"earlier_duel_losses"`
		EarlierCompleted int            `db:"earlier_duel_completed"`
		BattleTitle      sql.NullString `db:"battle_title"`
		BattleWild       bool           `db:"battle_wild"`
		BattleTrainer    sql.NullInt64  `db:"battle_trainer"`
		BattleBadge      int            `db:"battle_badge"`
		BattleRematch    bool           `db:"battle_rematch"`
		BattlePrize      int            `db:"battle_prize"`
		BattleActive     int            `db:"battle_active"`
		BattleEnemy      int            `db:"battle_enemy"`
		BattleLog        sql.NullString `db:"battle_log"`
		UnseenDuel       sql.NullInt64  `db:"unseen_duel_id"`
	}
	positionRow struct {
		PlayerID int64 `db:"player_id"`
		Map      int   `db:"map"`
		X        int   `db:"x"`
		Y        int   `db:"y"`
		Dir      int   `db:"dir"`
	}
	monsterRow struct {
		PlayerID     int64         `db:"player_id"`
		ID           int           `db:"id"`
		Species      int           `db:"species"`
		Level        int           `db:"level"`
		XP           int           `db:"xp"`
		HP           int           `db:"hp"`
		PartySlot    sql.NullInt64 `db:"party_slot"`
		StorageSlot  sql.NullInt64 `db:"storage_slot"`
		AttackStage  int           `db:"attack_stage"`
		DefenseStage int           `db:"defense_stage"`
		SpeedStage   int           `db:"speed_stage"`
		AimStage     int           `db:"aim_stage"`
		Condition    int           `db:"condition"`
		Actions      int           `db:"actions"`
		HitOrder     sql.NullInt64 `db:"battle_hit_order"`
		// How the monster came to the rider; all NULL when that wasn't recorded.
		OriginKind sql.NullInt64  `db:"origin_kind"`
		OriginMap  sql.NullInt64  `db:"origin_map"`
		OriginName sql.NullString `db:"origin_name"`
	}
	foeRow struct {
		PlayerID     int64 `db:"player_id"`
		Slot         int   `db:"slot"`
		Species      int   `db:"species"`
		Level        int   `db:"level"`
		HP           int   `db:"hp"`
		PP0          int   `db:"pp_0"`
		PP1          int   `db:"pp_1"`
		PP2          int   `db:"pp_2"`
		PP3          int   `db:"pp_3"`
		AttackStage  int   `db:"attack_stage"`
		DefenseStage int   `db:"defense_stage"`
		SpeedStage   int   `db:"speed_stage"`
		AimStage     int   `db:"aim_stage"`
		Condition    int   `db:"condition"`
		Actions      int   `db:"actions"`
	}
	moveRow struct {
		PlayerID  int64         `db:"player_id"`
		MonsterID int           `db:"monster_id"`
		Move      int           `db:"move"`
		Slot      sql.NullInt64 `db:"slot"`
		PP        int           `db:"pp"`
	}
	inventoryRow struct {
		PlayerID int64 `db:"player_id"`
		Item     int   `db:"item"`
		Quantity int   `db:"quantity"`
	}
	badgeRow struct {
		PlayerID int64 `db:"player_id"`
		Badge    int   `db:"badge"`
	}
	collectionRow struct {
		PlayerID int64 `db:"player_id"`
		Species  int   `db:"species"`
		Caught   bool  `db:"caught"`
	}
	discoveryRow struct {
		PlayerID int64 `db:"player_id"`
		Map      int   `db:"map"`
	}
	trainerWinRow struct {
		PlayerID  int64 `db:"player_id"`
		TrainerID int   `db:"trainer_id"`
		Wins      int   `db:"wins"`
	}
	gymRecordRow struct {
		PlayerID      int64  `db:"player_id"`
		GymID         int    `db:"gym_id"`
		Wins          int    `db:"wins"`
		Losses        int    `db:"losses"`
		CurrentStreak int    `db:"current_streak"`
		LongestStreak int    `db:"longest_streak"`
		RecentHistory string `db:"recent_history"`
	}
)

// table is a player's child rows, identified by key. Saving deletes rows that disappeared,
// updates rows that changed in place and inserts new rows. A row that changes place, a
// unique slot among the player's rows, is deleted and inserted instead, after every other
// deletion, so rows can trade slots, as when the party is reordered. Updates leave place
// columns out of their SET lists, so SQLite doesn't rewrite the slot indexes.
type table[R comparable] struct {
	load, insert, update, delete string
	key, place                   func(R) any
}

var (
	monsters = table[monsterRow]{
		load: `SELECT player_id, id, species, level, xp, hp, party_slot, storage_slot, attack_stage, defense_stage,
			speed_stage, aim_stage, condition, actions, battle_hit_order, origin_kind, origin_map, origin_name
			FROM player_monsters WHERE player_id=? ORDER BY party_slot IS NULL, party_slot, storage_slot`,
		insert: `INSERT INTO player_monsters(player_id, id, species, level, xp, hp, party_slot, storage_slot,
			attack_stage, defense_stage, speed_stage, aim_stage, condition, actions, battle_hit_order, origin_kind, origin_map, origin_name)
			VALUES (:player_id, :id, :species, :level, :xp, :hp, :party_slot, :storage_slot,
			:attack_stage, :defense_stage, :speed_stage, :aim_stage, :condition, :actions, :battle_hit_order, :origin_kind, :origin_map, :origin_name)`,
		update: `UPDATE player_monsters SET species=:species, level=:level, xp=:xp, hp=:hp, attack_stage=:attack_stage,
			defense_stage=:defense_stage, speed_stage=:speed_stage, aim_stage=:aim_stage, condition=:condition, actions=:actions,
			battle_hit_order=:battle_hit_order, origin_kind=:origin_kind, origin_map=:origin_map, origin_name=:origin_name
			WHERE player_id=:player_id AND id=:id`,
		delete: `DELETE FROM player_monsters WHERE player_id=:player_id AND id=:id`,
		key:    func(r monsterRow) any { return r.ID },
		place:  func(r monsterRow) any { return [2]sql.NullInt64{r.PartySlot, r.StorageSlot} },
	}
	// monstersBeforeOrigin is monsters' queries before origins were recorded, for
	// splitPlayerState; see legacyQueries.
	monstersBeforeOrigin = [3]string{`SELECT player_id, id, species, level, xp, hp, party_slot, storage_slot, attack_stage, defense_stage,
			speed_stage, aim_stage, condition, actions, battle_hit_order
			FROM player_monsters WHERE player_id=? ORDER BY party_slot IS NULL, party_slot, storage_slot`,
		`INSERT INTO player_monsters(player_id, id, species, level, xp, hp, party_slot, storage_slot,
			attack_stage, defense_stage, speed_stage, aim_stage, condition, actions, battle_hit_order) VALUES (:player_id, :id, :species, :level, :xp, :hp, :party_slot, :storage_slot,
			:attack_stage, :defense_stage, :speed_stage, :aim_stage, :condition, :actions, :battle_hit_order)`,
		`UPDATE player_monsters SET species=:species, level=:level, xp=:xp, hp=:hp, attack_stage=:attack_stage,
			defense_stage=:defense_stage, speed_stage=:speed_stage, aim_stage=:aim_stage, condition=:condition, actions=:actions,
			battle_hit_order=:battle_hit_order WHERE player_id=:player_id AND id=:id`}
	foes = table[foeRow]{
		load: `SELECT player_id, slot, species, level, hp, pp_0, pp_1, pp_2, pp_3, attack_stage, defense_stage, speed_stage,
			aim_stage, condition, actions FROM battle_foes WHERE player_id=? ORDER BY slot`,
		insert: `INSERT INTO battle_foes(player_id, slot, species, level, hp, pp_0, pp_1, pp_2, pp_3, attack_stage, defense_stage,
			speed_stage, aim_stage, condition, actions) VALUES (:player_id, :slot, :species, :level, :hp, :pp_0, :pp_1, :pp_2, :pp_3,
			:attack_stage, :defense_stage, :speed_stage, :aim_stage, :condition, :actions)`,
		update: `UPDATE battle_foes SET species=:species, level=:level, hp=:hp, pp_0=:pp_0, pp_1=:pp_1, pp_2=:pp_2, pp_3=:pp_3,
			attack_stage=:attack_stage, defense_stage=:defense_stage, speed_stage=:speed_stage, aim_stage=:aim_stage,
			condition=:condition, actions=:actions WHERE player_id=:player_id AND slot=:slot`,
		delete: `DELETE FROM battle_foes WHERE player_id=:player_id AND slot=:slot`,
		key:    func(r foeRow) any { return r.Slot },
	}
	moves = table[moveRow]{
		load:   `SELECT player_id, monster_id, move, slot, pp FROM monster_moves WHERE player_id=? ORDER BY monster_id, slot IS NULL, slot, move`,
		insert: `INSERT INTO monster_moves(player_id, monster_id, move, slot, pp) VALUES (:player_id, :monster_id, :move, :slot, :pp)`,
		update: `UPDATE monster_moves SET pp=:pp WHERE player_id=:player_id AND monster_id=:monster_id AND move=:move`,
		delete: `DELETE FROM monster_moves WHERE player_id=:player_id AND monster_id=:monster_id AND move=:move`,
		key:    func(r moveRow) any { return [2]int{r.MonsterID, r.Move} },
		place:  func(r moveRow) any { return r.Slot },
	}
	inventory = table[inventoryRow]{
		load:   `SELECT player_id, item, quantity FROM player_inventory WHERE player_id=? ORDER BY item`,
		insert: `INSERT INTO player_inventory(player_id, item, quantity) VALUES (:player_id, :item, :quantity)`,
		update: `UPDATE player_inventory SET quantity=:quantity WHERE player_id=:player_id AND item=:item`,
		delete: `DELETE FROM player_inventory WHERE player_id=:player_id AND item=:item`,
		key:    func(r inventoryRow) any { return r.Item },
	}
	badges = table[badgeRow]{
		load:   `SELECT player_id, badge FROM player_badges WHERE player_id=? ORDER BY badge`,
		insert: `INSERT INTO player_badges(player_id, badge) VALUES (:player_id, :badge)`,
		delete: `DELETE FROM player_badges WHERE player_id=:player_id AND badge=:badge`,
		key:    func(r badgeRow) any { return r.Badge },
	}
	collection = table[collectionRow]{
		load:   `SELECT player_id, species, caught FROM player_collection WHERE player_id=? ORDER BY species`,
		insert: `INSERT INTO player_collection(player_id, species, caught) VALUES (:player_id, :species, :caught)`,
		update: `UPDATE player_collection SET caught=:caught WHERE player_id=:player_id AND species=:species`,
		delete: `DELETE FROM player_collection WHERE player_id=:player_id AND species=:species`,
		key:    func(r collectionRow) any { return r.Species },
	}
	discoveries = table[discoveryRow]{
		load:   `SELECT player_id, map FROM player_discoveries WHERE player_id=? ORDER BY map`,
		insert: `INSERT INTO player_discoveries(player_id, map) VALUES (:player_id, :map)`,
		delete: `DELETE FROM player_discoveries WHERE player_id=:player_id AND map=:map`,
		key:    func(r discoveryRow) any { return r.Map },
	}
	trainerWins = table[trainerWinRow]{
		load:   `SELECT player_id, trainer_id, wins FROM player_trainer_wins WHERE player_id=? ORDER BY trainer_id`,
		insert: `INSERT INTO player_trainer_wins(player_id, trainer_id, wins) VALUES (:player_id, :trainer_id, :wins)`,
		update: `UPDATE player_trainer_wins SET wins=:wins WHERE player_id=:player_id AND trainer_id=:trainer_id`,
		delete: `DELETE FROM player_trainer_wins WHERE player_id=:player_id AND trainer_id=:trainer_id`,
		key:    func(r trainerWinRow) any { return r.TrainerID },
	}
	gymRecords = table[gymRecordRow]{
		load: `SELECT player_id, gym_id, wins, losses, current_streak, longest_streak, recent_history
			FROM player_gym_records WHERE player_id=? ORDER BY gym_id`,
		insert: `INSERT INTO player_gym_records(player_id, gym_id, wins, losses, current_streak, longest_streak, recent_history)
			VALUES (:player_id, :gym_id, :wins, :losses, :current_streak, :longest_streak, :recent_history)`,
		update: `UPDATE player_gym_records SET wins=:wins, losses=:losses, current_streak=:current_streak,
			longest_streak=:longest_streak, recent_history=:recent_history WHERE player_id=:player_id AND gym_id=:gym_id`,
		delete: `DELETE FROM player_gym_records WHERE player_id=:player_id AND gym_id=:gym_id`,
		key:    func(r gymRecordRow) any { return r.GymID },
	}
)

// queries lists the table's reads and writes, for preparing.
func (t table[R]) queries() (reads, writes []string) {
	return []string{t.load}, []string{t.insert, t.update, t.delete}
}

func (t table[R]) read(tx txn, id int64) ([]R, error) {
	var rows []R
	return rows, tx.selectRows(&rows, t.load, id)
}

func (t table[R]) sync(tx txn, old, new []R) error {
	next := make(map[any]R, len(new))
	for _, r := range new {
		next[t.key(r)] = r
	}
	kept := make(map[any]bool, len(old))
	exec := func(query string, r R) error { _, err := tx.exec(query, r); return err }
	for _, r := range old {
		n, ok := next[t.key(r)]
		var err error
		switch {
		case !ok || t.place != nil && t.place(n) != t.place(r):
			err = exec(t.delete, r)
		case n != r:
			kept[t.key(r)] = true
			err = exec(t.update, n)
		default:
			kept[t.key(r)] = true
		}
		if err != nil {
			return err
		}
	}
	for _, r := range new {
		if !kept[t.key(r)] {
			if err := exec(t.insert, r); err != nil {
				return err
			}
		}
	}
	return nil
}

// record is a player's state as table rows.
type record struct {
	player      playerRow
	position    positionRow
	streak      game.Streak
	monsters    []monsterRow
	foes        []foeRow
	moves       []moveRow
	inventory   []inventoryRow
	badges      []badgeRow
	collection  []collectionRow
	discoveries []discoveryRow
	trainerWins []trainerWinRow
	gymRecords  []gymRecordRow
}

func toRecord(p game.Player) (record, error) {
	id := p.ID
	r := record{
		player: playerRow{ID: id, Name: p.Name, Appearance: p.Appearance, Money: p.Money, NextMonsterID: p.NextID, Turn: p.Turn,
			RespawnDir: p.RespawnDir, EarlierWins: p.EarlierDuels.Wins, EarlierLosses: p.EarlierDuels.Losses,
			EarlierCompleted: p.EarlierDuels.Completed, UnseenDuel: sql.NullInt64{Int64: p.UnseenDuel, Valid: p.UnseenDuel != 0}},
		position: positionRow{PlayerID: id, Map: p.Pos.Map, X: p.Pos.X, Y: p.Pos.Y, Dir: p.Dir},
		streak:   p.Streak,
	}
	if p.Respawn != nil {
		r.player.RespawnMap = sql.NullInt64{Int64: int64(p.Respawn.Map), Valid: true}
		r.player.RespawnX = sql.NullInt64{Int64: int64(p.Respawn.X), Valid: true}
		r.player.RespawnY = sql.NullInt64{Int64: int64(p.Respawn.Y), Valid: true}
	}
	hitOrder := map[int]int64{}
	if b := p.Battle; b != nil {
		if b.Duel || b.Title == "" {
			return r, errors.New("only a wild or trainer battle with a title can be saved")
		}
		r.player.BattleTitle = sql.NullString{String: b.Title, Valid: true}
		r.player.BattleWild, r.player.BattleBadge, r.player.BattlePrize = b.Wild, b.Badge, b.Prize
		r.player.BattleRematch = b.Rematch
		if !b.Wild {
			// Wild battles have no trainer; the game marks that with -1.
			r.player.BattleTrainer = sql.NullInt64{Int64: int64(b.Trainer), Valid: true}
		}
		r.player.BattleActive, r.player.BattleEnemy = b.Active, b.Enemy
		if len(b.Log) > 0 {
			r.player.BattleLog = sql.NullString{String: strings.Join(b.Log, "\n"), Valid: true}
		}
		for i, id := range b.Hitters {
			if find(p.Party, id) < 0 {
				return r, fmt.Errorf("battle hitter %d is not in the party", id)
			}
			hitOrder[id] = int64(i + 1)
		}
		for i, m := range b.Foes {
			// Opponents are built from species and level, so their moves need no rows.
			if m.ID != 0 || m.XP != 0 || m.Pending != 0 || m.PendingHigh != 0 || !slices.Equal(m.Moves(), foeMoves(m, b.Rematch)) {
				return r, fmt.Errorf("opposing monster %d isn't a plain level %d %d", i, m.Level, m.Species)
			}
			r.foes = append(r.foes, foeRow{PlayerID: id, Slot: i, Species: m.Species, Level: m.Level, HP: m.HP,
				PP0: m.PP[0], PP1: m.PP[1], PP2: m.PP[2], PP3: m.PP[3], AttackStage: m.Combat.Attack, DefenseStage: m.Combat.Defense,
				SpeedStage: m.Combat.Speed, AimStage: m.Combat.Aim, Condition: int(m.Combat.Condition), Actions: m.Combat.Actions})
		}
	}
	for place, list := range [][]game.Monster{p.Party, p.Storage} {
		for i, m := range list {
			slot := sql.NullInt64{Int64: int64(i), Valid: true}
			row := monsterRow{PlayerID: id, ID: m.ID, Species: m.Species, Level: m.Level, XP: m.XP, HP: m.HP,
				AttackStage: m.Combat.Attack, DefenseStage: m.Combat.Defense, SpeedStage: m.Combat.Speed, AimStage: m.Combat.Aim,
				Condition: int(m.Combat.Condition), Actions: m.Combat.Actions}
			switch o := m.Origin; o.Kind {
			case game.OriginUnknown:
			case game.OriginCaught, game.OriginStarter:
				row.OriginKind = sql.NullInt64{Int64: int64(o.Kind), Valid: true}
				row.OriginMap = sql.NullInt64{Int64: int64(o.Map), Valid: true}
			case game.OriginTraded:
				row.OriginKind = sql.NullInt64{Int64: int64(o.Kind), Valid: true}
				row.OriginName = sql.NullString{String: o.From, Valid: true}
			default:
				return r, fmt.Errorf("monster %d has unknown origin %d", m.ID, o.Kind)
			}
			if place == 0 {
				row.PartySlot = slot
				if n, ok := hitOrder[m.ID]; ok {
					row.HitOrder = sql.NullInt64{Int64: n, Valid: true}
				}
			} else {
				row.StorageSlot = slot
			}
			r.monsters = append(r.monsters, row)
			learned := m.Learned
			if learned[0] == 0 {
				// Monsters from early saves have no recorded moves; Moves derives them from the species.
				for slot, move := range m.Moves() {
					learned[slot] = move + 1
				}
			}
			for slot, move := range learned {
				if move != 0 {
					r.moves = append(r.moves, moveRow{PlayerID: id, MonsterID: m.ID, Move: move - 1,
						Slot: sql.NullInt64{Int64: int64(slot), Valid: true}, PP: m.PP[slot]})
				}
			}
			for _, move := range m.PendingMoveIDs() {
				r.moves = append(r.moves, moveRow{PlayerID: id, MonsterID: m.ID, Move: move})
			}
		}
	}
	for item, n := range p.Bag {
		if n != 0 {
			r.inventory = append(r.inventory, inventoryRow{PlayerID: id, Item: item, Quantity: n})
		}
	}
	for badge, earned := range p.Badges {
		if earned {
			r.badges = append(r.badges, badgeRow{PlayerID: id, Badge: badge})
		}
	}
	for _, species := range ids128(p.Seen|p.Caught, p.SeenHigh|p.CaughtHigh) {
		r.collection = append(r.collection, collectionRow{PlayerID: id, Species: species, Caught: p.CaughtSpecies(species)})
	}
	for _, m := range ids(p.Visits) {
		r.discoveries = append(r.discoveries, discoveryRow{PlayerID: id, Map: m})
	}
	for _, trainer := range slices.Sorted(maps.Keys(p.TrainerWins)) {
		r.trainerWins = append(r.trainerWins, trainerWinRow{PlayerID: id, TrainerID: trainer, Wins: p.TrainerWins[trainer]})
	}
	for gymID, record := range p.GymRecords {
		if record.Wins+record.Losses == 0 {
			continue
		}
		history, err := json.Marshal(record.Recent)
		if err != nil {
			return r, err
		}
		r.gymRecords = append(r.gymRecords, gymRecordRow{PlayerID: id, GymID: gymID, Wins: record.Wins, Losses: record.Losses,
			CurrentStreak: record.CurrentStreak, LongestStreak: record.LongestStreak, RecentHistory: string(history)})
	}
	return r, nil
}

// foeMoves is the moves of a fresh monster of m's species and level.
func foeMoves(m game.Monster, rematch bool) []int {
	if rematch {
		return game.RematchMoves(m.Species, m.Level)
	}
	return game.Monster{Species: m.Species, Level: m.Level}.Moves()
}

// find returns the index of the monster with the given ID, or -1.
func find(list []game.Monster, id int) int {
	return slices.IndexFunc(list, func(m game.Monster) bool { return m.ID == id })
}

// ids lists the set bits of a bitset.
func ids(set uint64) []int {
	var out []int
	for set != 0 {
		i := bits.TrailingZeros64(set)
		out = append(out, i)
		set &^= 1 << i
	}
	return out
}

func ids128(low, high uint64) []int {
	out := ids(low)
	for _, id := range ids(high) {
		out = append(out, id+64)
	}
	return out
}

func (r record) toPlayer() (game.Player, error) {
	row := r.player
	p := game.Player{ID: row.ID, Name: row.Name, Appearance: row.Appearance, Money: row.Money, NextID: row.NextMonsterID,
		Streak: r.streak,
		Turn:   row.Turn, RespawnDir: row.RespawnDir, UnseenDuel: row.UnseenDuel.Int64,
		EarlierDuels: game.DuelStats{Wins: row.EarlierWins, Losses: row.EarlierLosses, Completed: row.EarlierCompleted},
		Pos:          game.Relocate(game.Pos{Map: r.position.Map, X: r.position.X, Y: r.position.Y}), Dir: r.position.Dir}
	if row.RespawnMap.Valid {
		spot, moved := game.RelocateRespawn(game.Pos{Map: int(row.RespawnMap.Int64), X: int(row.RespawnX.Int64), Y: int(row.RespawnY.Int64)})
		p.Respawn = &spot
		if moved {
			p.RespawnDir = game.North
		}
	}
	if row.BattleTitle.Valid {
		b := &game.Battle{Title: row.BattleTitle.String, Wild: row.BattleWild, Trainer: -1, Badge: row.BattleBadge,
			Prize: row.BattlePrize, Active: row.BattleActive, Enemy: row.BattleEnemy, Rematch: row.BattleRematch}
		if row.BattleTrainer.Valid {
			b.Trainer = int(row.BattleTrainer.Int64)
		}
		if row.BattleLog.Valid {
			b.Log = strings.Split(row.BattleLog.String, "\n")
		}
		for i, f := range r.foes {
			if f.Slot != i {
				return p, fmt.Errorf("opposing monster in slot %d after %d others", f.Slot, i)
			}
			if f.Species < 0 || f.Species >= len(game.Dex) {
				return p, fmt.Errorf("opposing monster has unknown species %d", f.Species)
			}
			m := game.Monster{Species: f.Species, Level: f.Level, HP: f.HP, PP: [4]int{f.PP0, f.PP1, f.PP2, f.PP3}}
			for slot, move := range foeMoves(m, b.Rematch) {
				m.Learned[slot] = move + 1
			}
			m.Combat.Attack, m.Combat.Defense, m.Combat.Speed, m.Combat.Aim = f.AttackStage, f.DefenseStage, f.SpeedStage, f.AimStage
			m.Combat.Condition, m.Combat.Actions = game.MoveEffect(f.Condition), f.Actions
			b.Foes = append(b.Foes, m)
		}
		if b.Enemy >= len(b.Foes) {
			return p, fmt.Errorf("battle against opponent %d of %d", b.Enemy, len(b.Foes))
		}
		p.Battle = b
	} else if len(r.foes) > 0 {
		return p, errors.New("opposing monsters without a battle")
	}
	var hitters []monsterRow
	index := map[int]*game.Monster{}
	for _, m := range r.monsters {
		monster := game.Monster{ID: m.ID, Species: m.Species, Level: m.Level, XP: m.XP, HP: m.HP}
		monster.Combat.Attack, monster.Combat.Defense, monster.Combat.Speed, monster.Combat.Aim = m.AttackStage, m.DefenseStage, m.SpeedStage, m.AimStage
		monster.Combat.Condition, monster.Combat.Actions = game.MoveEffect(m.Condition), m.Actions
		if m.OriginKind.Valid {
			monster.Origin = game.Origin{Kind: game.OriginKind(m.OriginKind.Int64), Map: int(m.OriginMap.Int64), From: m.OriginName.String}
		}
		if m.HitOrder.Valid {
			hitters = append(hitters, m)
		}
		list, slot := &p.Party, m.PartySlot
		if !slot.Valid {
			list, slot = &p.Storage, m.StorageSlot
		}
		// Rows are loaded in slot order, so each slot must be the next one.
		if slot.Int64 != int64(len(*list)) {
			return p, fmt.Errorf("monster %d is in slot %d after %d others", m.ID, slot.Int64, len(*list))
		}
		*list = append(*list, monster)
	}
	for _, list := range [][]game.Monster{p.Party, p.Storage} {
		for i := range list {
			index[list[i].ID] = &list[i]
		}
	}
	if len(hitters) > 0 && p.Battle == nil {
		return p, errors.New("battle hitters without a battle")
	}
	if p.Battle != nil && p.Battle.Active >= len(p.Party) {
		return p, fmt.Errorf("battle with party monster %d of %d", p.Battle.Active, len(p.Party))
	}
	slices.SortFunc(hitters, func(a, b monsterRow) int { return int(a.HitOrder.Int64 - b.HitOrder.Int64) })
	for _, m := range hitters {
		p.Battle.Hitters = append(p.Battle.Hitters, m.ID)
	}
	for _, mv := range r.moves {
		m := index[mv.MonsterID]
		switch {
		case m == nil || mv.Move < 0 || mv.Move >= len(game.Moves):
			return p, fmt.Errorf("monster %d has invalid move %d", mv.MonsterID, mv.Move)
		case !mv.Slot.Valid:
			if mv.Move < 64 {
				m.Pending |= uint64(1) << mv.Move
			} else {
				m.PendingHigh |= uint64(1) << (mv.Move - 64)
			}
		case mv.Slot.Int64 < int64(len(m.Learned)):
			m.Learned[mv.Slot.Int64], m.PP[mv.Slot.Int64] = mv.Move+1, mv.PP
		default:
			return p, fmt.Errorf("monster %d has a move in slot %d", mv.MonsterID, mv.Slot.Int64)
		}
	}
	for _, i := range r.inventory {
		if i.Item < 0 || i.Item >= len(p.Bag) {
			return p, fmt.Errorf("unknown item %d", i.Item)
		}
		p.Bag[i.Item] = i.Quantity
	}
	for _, b := range r.badges {
		if b.Badge < 0 || b.Badge >= len(p.Badges) {
			return p, fmt.Errorf("unknown badge %d", b.Badge)
		}
		p.Badges[b.Badge] = true
	}
	for _, c := range r.collection {
		if c.Species < 0 || c.Species >= len(game.Dex) || c.Species >= 128 {
			return p, fmt.Errorf("unknown species %d", c.Species)
		}
		if c.Species < 64 {
			p.Seen |= uint64(1) << c.Species
		} else {
			p.SeenHigh |= uint64(1) << (c.Species - 64)
		}
		if c.Caught {
			if c.Species < 64 {
				p.Caught |= uint64(1) << c.Species
			} else {
				p.CaughtHigh |= uint64(1) << (c.Species - 64)
			}
		}
	}
	for _, d := range r.discoveries {
		if d.Map < 0 || d.Map >= 64 {
			return p, fmt.Errorf("unknown map %d", d.Map)
		}
		p.Visits |= 1 << d.Map
	}
	for _, t := range r.trainerWins {
		if !game.KnownTrainer(t.TrainerID) || t.Wins <= 0 {
			return p, fmt.Errorf("%d wins over unknown trainer %d", t.Wins, t.TrainerID)
		}
		if p.TrainerWins == nil {
			p.TrainerWins = map[int]int{}
		}
		p.TrainerWins[t.TrainerID] = t.Wins
	}
	for _, row := range r.gymRecords {
		if row.GymID < 0 || row.GymID >= len(p.GymRecords) {
			return p, fmt.Errorf("unknown gym record %d", row.GymID)
		}
		var recent []string
		if err := json.Unmarshal([]byte(row.RecentHistory), &recent); err != nil {
			return p, fmt.Errorf("gym %d recent history: %w", row.GymID, err)
		}
		if len(recent) > 10 {
			return p, fmt.Errorf("gym %d has %d recent results", row.GymID, len(recent))
		}
		for _, outcome := range recent {
			if outcome != "W" && outcome != "L" {
				return p, fmt.Errorf("gym %d has unknown recent result %q", row.GymID, outcome)
			}
		}
		p.GymRecords[row.GymID] = game.GymRecord{Wins: row.Wins, Losses: row.Losses,
			CurrentStreak: row.CurrentStreak, LongestStreak: row.LongestStreak, Recent: recent}
	}
	return p, nil
}

func load(tx txn, id int64) (record, error) {
	var r record
	if err := tx.get(&r.player, loadPlayer, id); err != nil {
		return r, err
	}
	// Every player has a position; a missing one is left zero, as a fresh save would have.
	err := tx.get(&r.position, loadPosition, id)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return r, err
	}
	reads := []func() error{
		func() (err error) { r.monsters, err = monsters.read(tx, id); return },
		func() (err error) { r.foes, err = foes.read(tx, id); return },
		func() (err error) { r.moves, err = moves.read(tx, id); return },
		func() (err error) { r.inventory, err = inventory.read(tx, id); return },
		func() (err error) { r.badges, err = badges.read(tx, id); return },
		func() (err error) { r.collection, err = collection.read(tx, id); return },
		func() (err error) { r.discoveries, err = discoveries.read(tx, id); return },
	}
	if !tx.legacyPlayerSchema {
		reads = append(reads, func() (err error) { r.trainerWins, err = trainerWins.read(tx, id); return })
		reads = append(reads, func() (err error) { r.gymRecords, err = gymRecords.read(tx, id); return })
		reads = append(reads, func() error {
			err := tx.get(&r.streak, loadStreak, id)
			if errors.Is(err, sql.ErrNoRows) {
				return nil
			}
			return err
		})
	}
	for _, read := range reads {
		if err := read(); err != nil {
			return r, err
		}
	}
	return r, nil
}

const (
	loadPlayer = `SELECT id, rider_name(id, discord_id IS NULL, name) AS name, appearance, money, next_monster_id, turn, respawn_map, respawn_x, respawn_y, respawn_dir,
		earlier_duel_wins, earlier_duel_losses, earlier_duel_completed, battle_title, battle_wild, battle_trainer, battle_badge, battle_rematch,
		battle_prize, battle_active, battle_enemy, battle_log, unseen_duel_id FROM players WHERE id=?`
	loadPlayerBeforeRematches = `SELECT id, name, appearance, money, next_monster_id, turn, respawn_map, respawn_x, respawn_y, respawn_dir,
		earlier_duel_wins, earlier_duel_losses, earlier_duel_completed, battle_title, battle_wild, battle_trainer, battle_badge,
		battle_prize, battle_active, battle_enemy, battle_log, unseen_duel_id FROM players WHERE id=?`
	// Loading resolves the shown name (game.DisplayName), but a guest's generated name is
	// never stored: saving it leaves the chosen name, if any, as it was, even if the guest
	// has just linked Discord.
	updatePlayer = `UPDATE players SET name=CASE WHEN :name = rider_name(id, 1, '') THEN name ELSE :name END,
		appearance=:appearance, money=:money,
		next_monster_id=:next_monster_id, turn=:turn, respawn_map=:respawn_map, respawn_x=:respawn_x, respawn_y=:respawn_y,
		respawn_dir=:respawn_dir, earlier_duel_wins=:earlier_duel_wins, earlier_duel_losses=:earlier_duel_losses,
		earlier_duel_completed=:earlier_duel_completed, battle_title=:battle_title, battle_wild=:battle_wild,
		battle_trainer=:battle_trainer, battle_badge=:battle_badge, battle_rematch=:battle_rematch,
		battle_prize=:battle_prize, battle_active=:battle_active,
		battle_enemy=:battle_enemy, battle_log=:battle_log, unseen_duel_id=:unseen_duel_id WHERE id=:id`
	updatePlayerBeforeRematches = `UPDATE players SET name=:name, appearance=:appearance, money=:money,
		next_monster_id=:next_monster_id, turn=:turn, respawn_map=:respawn_map, respawn_x=:respawn_x, respawn_y=:respawn_y,
		respawn_dir=:respawn_dir, earlier_duel_wins=:earlier_duel_wins, earlier_duel_losses=:earlier_duel_losses,
		earlier_duel_completed=:earlier_duel_completed, battle_title=:battle_title, battle_wild=:battle_wild,
		battle_trainer=:battle_trainer, battle_badge=:battle_badge, battle_prize=:battle_prize, battle_active=:battle_active,
		battle_enemy=:battle_enemy, battle_log=:battle_log, unseen_duel_id=:unseen_duel_id WHERE id=:id`
	loadPosition   = `SELECT player_id, map, x, y, dir FROM player_positions WHERE player_id=?`
	loadStreak     = `SELECT current_streak, longest_streak, last_date FROM player_streaks WHERE player_id=?`
	upsertPosition = `INSERT INTO player_positions(player_id, map, x, y, dir) VALUES (:player_id, :map, :x, :y, :dir)
		ON CONFLICT(player_id) DO UPDATE SET map=excluded.map, x=excluded.x, y=excluded.y, dir=excluded.dir`
)

// write changes the saved rows from old to new.
func write(tx txn, old, new record) error {
	if old.streak != new.streak {
		if err := writeStreak(tx, new.player.ID, old.streak, new.streak); err != nil {
			return err
		}
	}
	if old.player != new.player {
		result, err := tx.exec(updatePlayer, new.player)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return errors.Join(err, sql.ErrNoRows)
		}
	}
	if old.position != new.position {
		if err := savePosition(tx, new.position); err != nil {
			return err
		}
	}
	syncs := []func() error{
		func() error { return moves.sync(tx, old.moves, new.moves) },
		func() error { return monsters.sync(tx, old.monsters, new.monsters) },
		func() error { return foes.sync(tx, old.foes, new.foes) },
		func() error { return inventory.sync(tx, old.inventory, new.inventory) },
		func() error { return badges.sync(tx, old.badges, new.badges) },
		func() error { return collection.sync(tx, old.collection, new.collection) },
		func() error { return discoveries.sync(tx, old.discoveries, new.discoveries) },
	}
	if !tx.legacyPlayerSchema {
		syncs = append(syncs, func() error { return trainerWins.sync(tx, old.trainerWins, new.trainerWins) })
		syncs = append(syncs, func() error { return gymRecords.sync(tx, old.gymRecords, new.gymRecords) })
	}
	for _, sync := range syncs {
		if err := sync(); err != nil {
			return err
		}
	}
	return nil
}

// ErrStreakChanged means another writer already updated this player's streak.
var ErrStreakChanged = errors.New("saved gameplay streak changed")

func writeStreak(tx txn, id int64, old, next game.Streak) error {
	var result sql.Result
	var err error
	if old.LastDate == "" {
		result, err = tx.Exec(`INSERT INTO player_streaks(player_id, current_streak, longest_streak, last_date)
			VALUES (?,?,?,?) ON CONFLICT(player_id) DO NOTHING`, id, next.Current, next.Longest, next.LastDate)
	} else {
		result, err = tx.Exec(`UPDATE player_streaks SET current_streak=?, longest_streak=?, last_date=?
			WHERE player_id=? AND last_date=?`, next.Current, next.Longest, next.LastDate, id, old.LastDate)
	}
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return errors.Join(err, ErrStreakChanged)
	}
	return nil
}

func savePosition(tx txn, p positionRow) error {
	_, err := tx.exec(upsertPosition, p)
	return err
}

// Load reads a player's saved state.
func (db *DB) Load(id int64) (game.Player, error) {
	tx, err := db.sql.Beginx()
	if err != nil {
		return game.Player{}, err
	}
	defer tx.Rollback()
	r, err := load(txn{Tx: tx, stmts: db.stmts}, id)
	if err != nil {
		return game.Player{}, err
	}
	p, err := r.toPlayer()
	if err != nil {
		return p, fmt.Errorf("player %d: %w", id, err)
	}
	return p, nil
}

// Save stores a player's state. It reads the saved state first and writes only the rows
// that differ.
func (db *DB) Save(p game.Player) error {
	return db.transact(func(tx txn) error { return save(tx, p) })
}

// Update stores a player's state without reading it first: saved must be the state last
// saved for the player, such as a copy the server kept. Only the rows that differ are written.
func (db *DB) Update(saved, p game.Player) error {
	if saved.ID != p.ID {
		return fmt.Errorf("update player %d from player %d's state", p.ID, saved.ID)
	}
	old, err := toRecord(saved)
	if err != nil {
		return err
	}
	new, err := toRecord(p)
	if err != nil {
		return err
	}
	return db.transact(func(tx txn) error { return write(tx, old, new) })
}

func save(tx txn, p game.Player) error {
	old, err := load(tx, p.ID)
	if err != nil {
		return err
	}
	new, err := toRecord(p)
	if err != nil {
		return err
	}
	// Legacy JSON imports have no streak data.
	if new.streak.LastDate == "" {
		new.streak = old.streak
	}
	return write(tx, old, new)
}

// SavePositions stores where each player stands, in one transaction. Walking changes only
// the position, so the server batches it rather than saving whole players.
func (db *DB) SavePositions(players []game.Player) error {
	return db.transact(func(tx txn) error {
		for _, p := range players {
			if err := savePosition(tx, positionRow{PlayerID: p.ID, Map: p.Pos.Map, X: p.Pos.X, Y: p.Pos.Y, Dir: p.Dir}); err != nil {
				return err
			}
		}
		return nil
	})
}

func (db *DB) transact(f func(txn) error) error {
	tx, err := db.sql.Beginx()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := f(txn{Tx: tx, stmts: db.stmts}); err != nil {
		return err
	}
	return tx.Commit()
}

// Import replaces a player's state with a JSON save in the format players were stored in
// before the relational schema. Tools use it to set up test riders.
func (db *DB) Import(id int64, raw []byte) error {
	p, unseen, err := decodeSave(raw)
	if err != nil {
		return err
	}
	if unseen {
		return fmt.Errorf("imported saves can't have an unseen duel result")
	}
	p.ID = id
	return db.Save(p)
}

// decodeSave reads a pre-relational JSON save. Early saves lack later fields, so the
// visited district and collection are filled in from what the save does know.
func decodeSave(raw []byte) (p game.Player, unseenDuel bool, err error) {
	var save struct {
		game.Player
		DuelResult json.RawMessage
	}
	if err = json.Unmarshal(raw, &save); err != nil {
		return p, false, err
	}
	p = save.Player
	p.MarkCurrentVisit()
	p.BackfillCollection()
	return p, len(save.DuelResult) > 0 && string(save.DuelResult) != "null", nil
}

// SaveTrade stores both riders of a monster trade in one transaction, so either both
// ownership changes are saved or neither is. Like Update, savedA and savedB must be the
// states last saved for the two riders.
func (db *DB) SaveTrade(savedA, a, savedB, b game.Player) error {
	var old, new [2]record
	for i, pair := range [][2]game.Player{{savedA, a}, {savedB, b}} {
		if pair[0].ID != pair[1].ID {
			return fmt.Errorf("update player %d from player %d's state", pair[1].ID, pair[0].ID)
		}
		var err error
		if old[i], err = toRecord(pair[0]); err != nil {
			return err
		}
		if new[i], err = toRecord(pair[1]); err != nil {
			return err
		}
	}
	return db.transact(func(tx txn) error {
		for i := range old {
			if err := write(tx, old[i], new[i]); err != nil {
				return err
			}
		}
		return nil
	})
}
