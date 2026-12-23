package game

import (
	"math/bits"
	"slices"
)

func (p *Player) BackfillCollection() {
	for _, list := range [][]Monster{p.Party, p.Storage} {
		for _, m := range list {
			p.recordCapture(m.Species)
		}
	}
	if p.Battle != nil {
		for _, m := range p.Battle.Foes[:min(len(p.Battle.Foes), p.Battle.Enemy+1)] {
			p.recordSeen(m.Species)
		}
	}
}

func (p *Player) recordSeen(species int) {
	if species < 64 {
		p.Seen |= uint64(1) << species
	} else if species < 128 {
		p.SeenHigh |= uint64(1) << (species - 64)
	}
}

func (p *Player) recordCapture(species int) {
	p.recordSeen(species)
	if species < 64 {
		p.Caught |= uint64(1) << species
	} else if species < 128 {
		p.CaughtHigh |= uint64(1) << (species - 64)
	}
}

func (p Player) SeenSpecies(species int) bool {
	if species < 0 || species >= 128 {
		return false
	}
	if species < 64 {
		return p.Seen&(uint64(1)<<species) != 0
	}
	return p.SeenHigh&(uint64(1)<<(species-64)) != 0
}

func (p Player) CaughtSpecies(species int) bool {
	if species < 0 || species >= 128 {
		return false
	}
	if species < 64 {
		return p.Caught&(uint64(1)<<species) != 0
	}
	return p.CaughtHigh&(uint64(1)<<(species-64)) != 0
}

func (m Monster) HasPending(id int) bool {
	if id < 0 || id >= 128 {
		return false
	}
	if id < 64 {
		return m.Pending&(uint64(1)<<id) != 0
	}
	return m.PendingHigh&(uint64(1)<<(id-64)) != 0
}

func (m *Monster) addPending(id int) {
	if id < 64 {
		m.Pending |= uint64(1) << id
	} else if id < 128 {
		m.PendingHigh |= uint64(1) << (id - 64)
	}
}

func (m *Monster) clearPending(id int) {
	if id < 64 {
		m.Pending &^= uint64(1) << id
	} else if id < 128 {
		m.PendingHigh &^= uint64(1) << (id - 64)
	}
}

func (m Monster) hasPendingMoves() bool { return m.Pending != 0 || m.PendingHigh != 0 }

func (m Monster) PendingMoveIDs() []int {
	return append(ids(m.Pending), idsOffset(m.PendingHigh, 64)...)
}

func ids(set uint64) []int {
	var out []int
	for set != 0 {
		i := bits.TrailingZeros64(set)
		out = append(out, i)
		set &^= uint64(1) << i
	}
	return out
}

func idsOffset(set uint64, offset int) []int {
	out := ids(set)
	for i := range out {
		out[i] += offset
	}
	return out
}

func (p Player) CollectionCount() int {
	return bits.OnesCount64(p.Caught) + bits.OnesCount64(p.CaughtHigh)
}

func (p *Player) NextLesson() (*Monster, int, bool) {
	for _, list := range [][]Monster{p.Party, p.Storage} {
		for i := range list {
			m := &list[i]
			if !m.hasPendingMoves() {
				continue
			}
			for _, lesson := range Dex[m.Species].Lessons {
				if m.HasPending(lesson.Move) {
					return m, lesson.Move, true
				}
			}
		}
	}
	return nil, 0, false
}

func (m *Monster) materializeMoves() {
	if m.Learned[0] != 0 {
		return
	}
	for i, id := range m.Moves() {
		m.Learned[i] = id + 1
	}
}

func (m *Monster) addLesson(id int) {
	if slices.Contains(m.Learned[:], id+1) {
		return
	}
	for i, move := range m.Learned {
		if move == 0 {
			m.Learned[i], m.PP[i] = id+1, Moves[id].PP
			return
		}
	}
	m.addPending(id)
}
