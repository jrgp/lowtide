package game

import (
	"fmt"
	"slices"
)

type duelChoice struct{ op, arg int }

type DuelStats struct {
	Wins, Losses, Completed int
}

type Duel struct {
	Parties [2][]Monster
	Active  [2]int
	Log     []string
	beats   []BattleBeat
	choices [2]duelChoice
}

func NewDuel(a, b []Monster) *Duel {
	d := &Duel{Parties: [2][]Monster{slices.Clone(a), slices.Clone(b)}, Log: []string{"Friendly duel. No progress or items are at stake."}}
	for i := range d.Parties {
		for j := range d.Parties[i] {
			d.Parties[i][j].Combat = combatStats{}
		}
		if first := slices.IndexFunc(d.Parties[i], func(m Monster) bool { return m.HP > 0 }); first >= 0 {
			d.Active[i] = first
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

// Choose returns -1 while the duel is active; otherwise it returns the winning side.
func (d *Duel) Choose(side, op, arg int) (winner int, updated bool, err error) {
	their := 1 - side
	my := &d.Parties[side][d.Active[side]]
	foe := &d.Parties[their][d.Active[their]]
	d.beats = d.beats[:0]
	if op == ActFlee {
		return their, true, nil
	}
	if d.Waiting(side) {
		return -1, false, fmt.Errorf("Waiting for the other trainer.")
	}
	switch op {
	case ActSwitch:
		i := find(d.Parties[side], arg)
		if i < 0 || i == d.Active[side] || d.Parties[side][i].HP == 0 {
			return -1, false, fmt.Errorf("Choose a different conscious party monster.")
		}
		if my.HP == 0 {
			d.Active[side] = i
			d.Log = []string{"Go, " + Dex[d.Parties[side][i].Species].Name + "!"}
			d.beats = append(d.beats, BattleBeat{Kind: BeatSend, Side: side, Monster: d.Parties[side][i], Text: d.Log[0]})
			return -1, true, nil
		}
	case ActAttack:
		if my.HP == 0 {
			return -1, false, fmt.Errorf("Choose a replacement first.")
		}
		if _, ok := moveFor(my, arg); !ok {
			return -1, false, fmt.Errorf("That move is unavailable.")
		}
	default:
		return -1, false, fmt.Errorf("Only moves and switches are allowed in a friendly duel.")
	}
	d.choices[side] = duelChoice{op, arg}
	if d.choices[their].op == 0 {
		return -1, false, nil
	}
	d.Log = nil
	for i, choice := range d.choices {
		if choice.op == ActSwitch {
			d.Active[i] = find(d.Parties[i], choice.arg)
			d.Log = append(d.Log, "Go, "+Dex[d.Parties[i][d.Active[i]].Species].Name+"!")
			d.beats = append(d.beats, BattleBeat{Kind: BeatSend, Side: i, Monster: d.Parties[i][d.Active[i]], Text: d.Log[len(d.Log)-1]})
		}
	}
	my, foe = &d.Parties[side][d.Active[side]], &d.Parties[their][d.Active[their]]
	order := [2]int{side, their}
	if !firstAttack(my, foe, d.choices[side].arg, d.choices[their].arg) {
		order = [2]int{their, side}
	}
	for _, i := range order {
		m, target := &d.Parties[i][d.Active[i]], &d.Parties[1-i][d.Active[1-i]]
		if d.choices[i].op == ActAttack && m.HP > 0 {
			line, beat := strike(m, target, d.choices[i].arg, 1-i)
			d.Log = append(d.Log, line)
			d.beats = append(d.beats, beat)
			if target.HP == 0 {
				d.beats = append(d.beats, faintBeat(*target, 1-i))
				d.Log = append(d.Log, Dex[target.Species].Name+" fainted.")
				if !slices.ContainsFunc(d.Parties[1-i], func(m Monster) bool { return m.HP > 0 }) {
					return i, true, nil
				}

			}
		}
	}
	d.choices = [2]duelChoice{}
	return -1, true, nil
}

func (d *Duel) Beats(side int) []BattleBeat {
	out := slices.Clone(d.beats)
	for i := range out {
		out[i].Side ^= side
	}
	return out
}
