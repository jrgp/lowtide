package game

import (
	"math/rand/v2"
	"slices"
)

// Rematch is the team ordinary trainer t sends against the rider with the given player ID
// after the rider has beaten t wins times. With no wins it is t itself. Every victory k
// raises the team by 3–5 levels, drawn from a generator seeded with (player, t.ID, k), up
// to MaxLevel. The team of rematch wins is drawn from the generator for k = wins: each
// slot takes a species of the same element as t's original monster in that slot, so a
// specialist keeps its element, without repeating species, and the order is shuffled.
// Nothing about a rematch is stored but wins; the same inputs give the same team.
func (t Trainer) Rematch(player int64, wins int) Trainer {
	if wins <= 0 || t.ID == 0 {
		return t
	}
	bonus := 0
	for k := 1; k <= wins && t.Level+bonus < MaxLevel; k++ {
		bonus += 3 + rematchRand(player, t.ID, k).IntN(3)
	}
	r := rematchRand(player, t.ID, wins)
	r.IntN(3) // The level step of this victory, drawn above.
	team := make([]int, len(t.Team))
	for i, species := range t.Team {
		var pool []int
		for id, s := range Dex {
			if s.Type == Dex[species].Type && !slices.Contains(team[:i], id) {
				pool = append(pool, id)
			}
		}
		team[i] = pool[r.IntN(len(pool))]
	}
	r.Shuffle(len(team), func(i, j int) { team[i], team[j] = team[j], team[i] })
	t.Team, t.Level = team, min(MaxLevel, t.Level+bonus)
	return t
}

// level is the level of the monster in slot i of t's team. Ordinary trainers stop at
// MaxLevel; gym rematch teams are fixed and may exceed it.
func (t Trainer) level(i int) int {
	if t.Badge == 0 {
		return min(MaxLevel, t.Level+i)
	}
	return t.Level + i
}

func rematchRand(player int64, trainer, victory int) *rand.Rand {
	return rand.New(rand.NewPCG(uint64(player), uint64(trainer)<<32|uint64(uint32(victory))))
}

// KnownTrainer reports whether id is an ordinary trainer's Trainer.ID.
func KnownTrainer(id int) bool {
	for _, trainers := range Trainers {
		for _, t := range trainers {
			if t.ID == id && t.Badge == 0 && id != 0 {
				return true
			}
		}
	}
	return false
}
