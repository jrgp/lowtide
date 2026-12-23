package game

import (
	"fmt"
	"math/rand/v2"
)

type combatStats struct {
	Attack, Defense, Speed, Aim int
	Condition                   MoveEffect
	Actions                     int
}

func stage(base, stages int) int {
	if stages < 0 {
		return max(1, base*4/(4-stages))
	}
	return base * (4 + stages) / 4
}

func firstAttack(a, b *Monster, aSlot, bSlot int) bool {
	am, _ := moveFor(a, aSlot)
	bm, _ := moveFor(b, bSlot)
	if (am.Effect == Priority) != (bm.Effect == Priority) {
		return am.Effect == Priority
	}
	return a.speed() > b.speed() || a.speed() == b.speed() && rand.IntN(2) == 0
}

func applyTechnique(m, target *Monster, effect MoveEffect, damage, roll int) string {
	raise := func(stat *int, text string) string {
		if *stat == 2 {
			return "Already at its limit."
		}
		*stat++
		return text
	}
	heal := func(n int) string {
		amount := min(n, m.MaxHP()-m.HP)
		m.HP += amount
		if amount == 0 {
			return "Already at full HP."
		}
		return fmt.Sprintf("Recovered %d HP.", amount)
	}
	switch effect {
	case Heal:
		return heal(m.MaxHP() / 4)
	case Drain:
		return heal(damage / 2)
	case Recoil:
		lost := min(max(1, damage/4), m.HP-1)
		m.HP -= lost
		return fmt.Sprintf("Took %d recoil damage.", lost)
	case Boost:
		return raise(&m.Combat.Attack, "Attack rose.")
	case Guard:
		return raise(&m.Combat.Defense, "Defense rose.")
	case Haste:
		return raise(&m.Combat.Speed, "Speed rose.")
	case Focus:
		return raise(&m.Combat.Aim, "Accuracy rose.")
	case Blur:
		if target.Combat.Aim == -2 {
			return "Accuracy can't fall further."
		}
		target.Combat.Aim--
		return "The target lost focus."
	case Burn, PoisonStatus, Sleep:
		if target.HP == 0 || target.Combat.Condition != Plain || effect != Sleep && roll >= 35 {
			if effect == Sleep {
				return "The target resisted."
			}
			return ""
		}
		target.Combat.Condition = effect
		switch effect {
		case Burn:
			target.Combat.Actions = 3
			return "The target was burned."
		case PoisonStatus:
			target.Combat.Actions = 3
			return "The target was poisoned."
		case Sleep:
			target.Combat.Actions = 1
			return "The target fell asleep."
		}
	}
	return ""
}

func conditionAction(m *Monster) (string, bool) {
	switch m.Combat.Condition {
	case Sleep:
		m.Combat.Condition, m.Combat.Actions = Plain, 0
		return "Woke up, but missed this attack.", true
	case Burn, PoisonStatus:
		text := ""
		if m.Combat.Condition == PoisonStatus {
			damage := min(m.HP-1, max(1, m.MaxHP()/12))
			m.HP -= damage
			if damage != 0 {
				text = fmt.Sprintf("Poison cost %d HP. ", damage)
			}
		}
		return text, false
	}
	return "", false
}
