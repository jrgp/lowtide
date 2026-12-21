package game

import (
	"fmt"
	"math/rand/v2"
	"slices"
)

type duelChoice struct{ op, arg int }

type Duel struct {
	Parties [2][]Monster
	Active  [2]int
	Log     []string
	choices [2]duelChoice
}

func NewDuel(a, b []Monster) *Duel {
	d := &Duel{Parties: [2][]Monster{slices.Clone(a), slices.Clone(b)}, Log: []string{"Friendly duel. No progress or items are at stake."}}
	for i := range d.Parties {
		for j := range d.Parties[i] {
			d.Parties[i][j].Heal()
		}
	}
	return d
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
		}
	}
	my, foe = &d.Parties[side][d.Active[side]], &d.Parties[their][d.Active[their]]
	order := [2]int{side, their}
	if foe.speed() > my.speed() || (foe.speed() == my.speed() && rand.IntN(2) == 0) {
		order = [2]int{their, side}
	}
	for _, i := range order {
		m, target := &d.Parties[i][d.Active[i]], &d.Parties[1-i][d.Active[1-i]]
		if d.choices[i].op == ActAttack && m.HP > 0 {
			d.Log = append(d.Log, strike(m, target, d.choices[i].arg))
			if target.HP == 0 {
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
