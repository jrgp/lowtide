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
	p.Seen |= uint64(1) << species
}

func (p *Player) recordCapture(species int) {
	p.recordSeen(species)
	p.Caught |= uint64(1) << species
}

func (p Player) CollectionCount() int { return bits.OnesCount64(p.Caught) }

func (p *Player) NextLesson() (*Monster, int, bool) {
	for _, list := range [][]Monster{p.Party, p.Storage} {
		for i := range list {
			m := &list[i]
			if m.Pending == 0 {
				continue
			}
			for _, lesson := range Dex[m.Species].Lessons {
				if m.Pending&(uint64(1)<<lesson.Move) != 0 {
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
	m.Pending |= uint64(1) << id
}
