package game

import (
	"fmt"
	"math"
	"slices"
)

type duelChoice struct {
	op, arg      int
	xpMultiplier float64
}

type DuelStats struct {
	Wins, Losses, Completed int
}

type Duel struct {
	Parties [2][]Monster
	Active  [2]int
	Log     []string
	// Earned is the XP each side's monsters have earned, by monster ID. It is applied to
	// the real parties only when the duel ends, so levels never change mid-duel.
	Earned [2]map[int]int
	bonus  [2]map[int]int
	// Defeated counts the opposing monsters each side knocked out.
	Defeated [2]int
	// Turns counts resolved rounds; Fought lists the IDs of each side's monsters sent out.
	Turns  int
	Fought [2][]int
	xpRate float64
	// hitters[side] maps an opposing monster's ID to the IDs of side's monsters that damaged it.
	hitters [2]map[int][]int
	beats   []BattleBeat
	choices [2]duelChoice
}

// NewDuel copies both parties. Defeating an opposing monster earns xpRate times the
// experience it would be worth in a wild or trainer battle.
func NewDuel(a, b []Monster, xpRate float64) *Duel {
	d := &Duel{Parties: [2][]Monster{slices.Clone(a), slices.Clone(b)}, xpRate: xpRate,
		Log: []string{"Friendly duel. Monsters earn some XP; parties are restored afterwards."}}
	for i := range d.Parties {
		d.Earned[i], d.bonus[i], d.hitters[i] = map[int]int{}, map[int]int{}, map[int][]int{}
		for j := range d.Parties[i] {
			d.Parties[i][j].Combat = combatStats{}
		}
		if first := slices.IndexFunc(d.Parties[i], func(m Monster) bool { return m.HP > 0 }); first >= 0 {
			d.Active[i] = first
			d.Fought[i] = []int{d.Parties[i][first].ID}
		}
	}
	return d
}

// TimedOut returns the winner, or -1 if neither player acted and the duel is drawn.
func (d *Duel) TimedOut() int {
	for side := range d.Parties {
		if d.Parties[side][d.Active[side]].HP == 0 {
			return 1 - side
		}
		if d.choices[side].op != 0 {
			return side
		}
	}
	return -1
}

func (d *Duel) Waiting(side int) bool {
	if d.Parties[1-side][d.Active[1-side]].HP == 0 {
		return true
	}
	return d.choices[side].op != 0
}

func (d *Duel) ValidateChoice(side, op, arg int) error {
	my := &d.Parties[side][d.Active[side]]
	if op == ActFlee {
		return nil
	}
	if d.Waiting(side) {
		return fmt.Errorf("Waiting for the other trainer.")
	}
	switch op {
	case ActSwitch:
		i := find(d.Parties[side], arg)
		if i < 0 || i == d.Active[side] || d.Parties[side][i].HP == 0 {
			return fmt.Errorf("Choose a different conscious party monster.")
		}
	case ActAttack:
		if my.HP == 0 {
			return fmt.Errorf("Choose a replacement first.")
		}
		if _, ok := moveFor(my, arg); !ok {
			return fmt.Errorf("That move is unavailable.")
		}
	default:
		return fmt.Errorf("Only moves and switches are allowed in a friendly duel.")
	}
	return nil
}

// Choose returns -1 while the duel is active; otherwise it returns the winning side.
func (d *Duel) Choose(side, op, arg int) (winner int, updated bool, err error) {
	if err := d.ValidateChoice(side, op, arg); err != nil {
		return -1, false, err
	}
	winner, updated = d.ApplyChoice(side, op, arg, 1)
	return winner, updated, nil
}

// ApplyChoice applies a validated choice and keeps its multiplier until the round resolves.
func (d *Duel) ApplyChoice(side, op, arg int, xpMultiplier float64) (winner int, updated bool) {
	their := 1 - side
	my := &d.Parties[side][d.Active[side]]
	d.beats = d.beats[:0]
	if op == ActFlee {
		return their, true
	}
	if op == ActSwitch && my.HP == 0 {
		i := find(d.Parties[side], arg)
		d.Active[side] = i
		d.fight(side)
		d.Log = []string{"Go, " + Dex[d.Parties[side][i].Species].Name + "!"}
		d.beats = append(d.beats, BattleBeat{Kind: BeatSend, Side: side, Monster: d.Parties[side][i], Text: d.Log[0]})
		return -1, true
	}
	d.choices[side] = duelChoice{op, arg, xpMultiplier}
	if d.choices[their].op == 0 {
		return -1, false
	}
	d.Log = nil
	d.Turns++
	for i, choice := range d.choices {
		if choice.op == ActSwitch {
			d.Active[i] = find(d.Parties[i], choice.arg)
			d.fight(i)
			d.Log = append(d.Log, "Go, "+Dex[d.Parties[i][d.Active[i]].Species].Name+"!")
			d.beats = append(d.beats, BattleBeat{Kind: BeatSend, Side: i, Monster: d.Parties[i][d.Active[i]], Text: d.Log[len(d.Log)-1]})
		}
	}
	my, foe := &d.Parties[side][d.Active[side]], &d.Parties[their][d.Active[their]]
	order := [2]int{side, their}
	if !firstAttack(my, foe, d.choices[side].arg, d.choices[their].arg) {
		order = [2]int{their, side}
	}
	for _, i := range order {
		m, target := &d.Parties[i][d.Active[i]], &d.Parties[1-i][d.Active[1-i]]
		if d.choices[i].op == ActAttack && m.HP > 0 {
			before := target.HP
			line, beat := strike(m, target, d.choices[i].arg, 1-i)
			d.Log = append(d.Log, line)
			d.beats = append(d.beats, beat)
			if target.HP < before && !slices.Contains(d.hitters[i][target.ID], m.ID) {
				d.hitters[i][target.ID] = append(d.hitters[i][target.ID], m.ID)
			}
			if target.HP == 0 {
				d.beats = append(d.beats, faintBeat(*target, 1-i))
				d.Log = append(d.Log, Dex[target.Species].Name+" fainted.")
				d.defeat(i, *target)
				if !slices.ContainsFunc(d.Parties[1-i], func(m Monster) bool { return m.HP > 0 }) {
					return i, true
				}

			}
		}
	}
	d.choices = [2]duelChoice{}
	return -1, true
}

func (d *Duel) Beats(side int) []BattleBeat {
	out := slices.Clone(d.beats)
	for i := range out {
		out[i].Side ^= side
	}
	return out
}

func (d *Duel) fight(side int) {
	if id := d.Parties[side][d.Active[side]].ID; !slices.Contains(d.Fought[side], id) {
		d.Fought[side] = append(d.Fought[side], id)
	}
}

// Team snapshots side's party as it entered the duel; settled is the same party after
// Settle, which supplies the levels reached.
func (d *Duel) Team(side int, settled []Monster) []TeamMember {
	team := make([]TeamMember, len(d.Parties[side]))
	for i, m := range d.Parties[side] {
		t := TeamMember{Species: m.Species, Level: m.Level, Moves: m.Moves(), XP: d.Earned[side][m.ID], StreakXP: d.bonus[side][m.ID],
			Fought: slices.Contains(d.Fought[side], m.ID)}
		t.Fainted = t.Fought && m.HP == 0
		if settled[i].Level != m.Level {
			t.Reached = settled[i].Level
		}
		for _, id := range settled[i].Moves() {
			if !slices.Contains(t.Moves, id) {
				t.Learned = append(t.Learned, id)
			}
		}
		t.Pending = settled[i].Pending&^m.Pending != 0 || settled[i].PendingHigh&^m.PendingHigh != 0
		team[i] = t
	}
	return team
}

// defeat records that side knocked out foe. Like shareXP, the XP is split evenly, rounding
// up, between the active monster and the side's other conscious monsters that damaged foe.
func (d *Duel) defeat(side int, foe Monster) {
	d.Defeated[side]++
	xp := int(math.Round(float64(DefeatXP(foe)) * d.xpRate))
	if xp <= 0 {
		return
	}
	party := d.Parties[side]
	earners := []int{party[d.Active[side]].ID}
	for _, id := range d.hitters[side][foe.ID] {
		if i := find(party, id); i >= 0 && i != d.Active[side] && party[i].HP > 0 {
			earners = append(earners, id)
		}
	}
	share, bonus := streakXP((xp+len(earners)-1)/len(earners), d.choices[side].xpMultiplier)
	for _, id := range earners {
		d.Earned[side][id] += share
		d.bonus[side][id] += bonus
	}
}

// Duel results, from one player's perspective.
const (
	DuelLost  = -1
	DuelDrawn = 0
	DuelWon   = 1
)

// DuelSummary is one player's view of a finished duel, shown on the results screen.
type DuelSummary struct {
	Opponent   string
	OpponentID int64
	Result     int
	Reason     string
	Rewards    []DuelReward `msgpack:",omitempty"`
	// Rivalry is the head-to-head record including this duel; Lifetime is the player's
	// overall record. Both are missing if they couldn't be read after saving.
	Rivalry  *DuelRecord `msgpack:",omitempty"`
	Lifetime *DuelRecord `msgpack:",omitempty"`
}

// DuelReward is one monster's progression from a duel.
type DuelReward struct {
	Species, XP int
	StreakXP    int `msgpack:",omitempty"`
	// Level is the monster's level before the duel; Reached is its level afterwards.
	Level, Reached int
	// Learned lists moves added to an empty slot; Pending is set when a move waits in Learn moves.
	Learned []int `msgpack:",omitempty"`
	Pending bool  `msgpack:",omitempty"`
}

// Settle applies side's earned XP to p's own party, which is otherwise left exactly as it
// was before the duel. Team then records what each monster gained.
func (d *Duel) Settle(side int, p *Player) {
	for i := range p.Party {
		m := &p.Party[i]
		if xp := d.Earned[side][m.ID]; xp != 0 {
			m.Earn(xp)
		}
	}
}

// RewardBeats presents side's rewards with the battle's usual XP animation, applied to
// the monster as it stands at the end of the duel.
func (d *Duel) RewardBeats(side int) []BattleBeat {
	var beats []BattleBeat
	for _, m := range d.Parties[side] {
		xp := d.Earned[side][m.ID]
		if xp == 0 {
			continue
		}
		b := BattleBeat{Kind: BeatXP, Text: fmt.Sprintf("%s earned %d XP!", Dex[m.Species].Name, xp), Value: xp}
		if bonus := d.bonus[side][m.ID]; bonus != 0 {
			b.Text += fmt.Sprintf(" (+%d streak bonus)", bonus)
		}
		if m.Earn(xp) {
			b.Detail = fmt.Sprintf("%s reached level %d!", Dex[m.Species].Name, m.Level)
		}
		b.Monster = m
		beats = append(beats, b)
	}
	return beats
}
