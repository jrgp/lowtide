package game

import (
	"math/rand/v2"
	"slices"
)

// GymRematchMaxLevel bounds gym rematch levels far above the campaign so their stats,
// damage and level labels stay well within safe integer and layout limits.
const GymRematchMaxLevel = 9_999

// rematchGeneration is mixed into every rematch seed. Saved progress is only win counts,
// so changing it rerolls every rider's rematch teams.
const rematchGeneration uint64 = 0

// Rematch is the team trainer t sends against the rider with the given player ID after the
// rider has won wins rematch-counted victories over t. Every victory k raises the team by
// 3–5 levels, drawn from a generator seeded with (player, t.ID, k); ordinary trainers stop
// at MaxLevel and gym rematch teams at GymRematchMaxLevel. The team for wins is drawn from
// the generator for k = wins without repeating species, then shuffled: each slot of an
// ordinary trainer takes a species of the same element as t's original monster in that
// slot, and every slot of a gym rematch takes the gym's element. With no wins an ordinary
// trainer is t itself; a gym rematch team is still drawn and shuffled. Nothing about a
// rematch is stored but wins; the same inputs give the same team.
func (t Trainer) Rematch(player int64, wins int) Trainer {
	if t.ID == 0 || wins < 0 || wins == 0 && t.Badge == 0 {
		return t
	}
	limit := MaxLevel
	if t.Badge > 0 {
		limit = GymRematchMaxLevel - len(t.Team) + 1
	}
	bonus := 0
	for k := 1; k <= wins && t.Level+bonus < limit; k++ {
		bonus += 3 + rematchRand(player, t.ID, k).IntN(3)
	}
	r := rematchRand(player, t.ID, wins)
	r.IntN(3) // The level step of this victory, drawn above.
	team := make([]int, len(t.Team))
	for i, species := range t.Team {
		element := Dex[species].Type
		if t.Badge > 0 {
			element = GymElement(t.Badge)
		}
		var pool []int
		for id, s := range Dex {
			if s.Type == element && !slices.Contains(team[:i], id) {
				pool = append(pool, id)
			}
		}
		team[i] = pool[r.IntN(len(pool))]
	}
	r.Shuffle(len(team), func(i, j int) { team[i], team[j] = team[j], team[i] })
	t.Team, t.Level = team, min(limit, t.Level+bonus)
	return t
}

// GymElement is the element the gym awarding badge specializes in, named by its badge.
func GymElement(badge int) Element {
	return Element(slices.Index(Elements[:], BadgeNames[badge-1]))
}

// level is the level of the monster in slot i of t's team. Ordinary trainers stop at
// MaxLevel; gym rematch teams may exceed it.
func (t Trainer) level(i int) int {
	if t.Badge == 0 {
		return min(MaxLevel, t.Level+i)
	}
	return t.Level + i
}

func rematchRand(player int64, trainer, victory int) *rand.Rand {
	return rand.New(rand.NewPCG(uint64(player)^rematchGeneration<<56, uint64(trainer)<<32|uint64(uint32(victory))))
}

// KnownTrainer reports whether id is the Trainer.ID of an ordinary trainer or of a gym
// rematch team, the keys of saved rematch progress.
func KnownTrainer(id int) bool {
	if id == 0 {
		return false
	}
	for _, trainers := range Trainers {
		for _, t := range trainers {
			if t.ID == id && t.Badge == 0 {
				return true
			}
		}
	}
	for _, t := range GymRematches {
		if t.ID == id {
			return true
		}
	}
	return false
}
