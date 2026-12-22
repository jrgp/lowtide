package client

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

const moveWindow = 4

type actor struct {
	protocol.Avatar
	fromX, fromY float64
	start        time.Time
	duration     time.Duration
}

func (a actor) point(now time.Time) (float64, float64) {
	if a.duration == 0 {
		return float64(a.Pos.X), float64(a.Pos.Y)
	}
	k := min(1, max(0, float64(now.Sub(a.start))/float64(a.duration)))
	return a.fromX + (float64(a.Pos.X)-a.fromX)*k, a.fromY + (float64(a.Pos.Y)-a.fromY)*k
}

func (a actor) retarget(p game.Pos, dir int, at time.Time, duration time.Duration) actor {
	if a.Pos == p {
		a.Dir = dir
		return a
	}
	x, y := a.point(at)
	a.Pos, a.Dir, a.fromX, a.fromY, a.start, a.duration = p, dir, x, y, at, duration
	return a
}

type predictedStep struct {
	seq, dir int
	exit     bool
}

type movement struct {
	pending     [moveWindow]predictedStep
	n, seq      int
	next        time.Time
	local       actor
	corrections int
}

func (m *movement) reset(p game.Pos, dir int) {
	m.n = 0
	m.next = time.Time{}
	m.local = actor{Avatar: protocol.Avatar{Pos: p, Dir: dir}}
}

func (m *movement) candidate(world game.Map, dir int, now time.Time) (game.Pos, bool) {
	pos := m.local.Pos
	if m.n == len(m.pending) || now.Before(m.next) || m.n > 0 && m.pending[m.n-1].exit {
		return pos, false
	}
	to, ok := world.Step(pos, dir)
	return to, ok || dir != m.local.Dir
}

func (m *movement) predict(to game.Pos, dir int, now time.Time) {
	start := now
	if late := now.Sub(m.next); late >= 0 && late < game.StepInterval/2 {
		start = m.next
	}
	m.next = start.Add(game.StepInterval)
	m.seq++
	exit := to.Map != m.local.Pos.Map
	m.pending[m.n] = predictedStep{m.seq, dir, exit}
	m.n++
	if !exit {
		m.local = m.local.retarget(to, dir, start, game.StepInterval)
	}
}

func (m *movement) reconcile(world game.Map, p game.Pos, dir int, ack protocol.MoveAck, now time.Time, rejected bool) {
	n := 0
	for n < m.n && m.pending[n].seq <= ack.Seq {
		n++
	}
	m.n = copy(m.pending[:], m.pending[n:m.n])
	if p.Map != m.local.Pos.Map {
		m.reset(p, dir)
		return
	}
	for _, step := range m.pending[:m.n] {
		dir = step.dir
		to, ok := world.Step(p, dir)
		if !ok {
			continue
		}
		if to.Map != p.Map {
			break
		}
		p = to
	}
	if p != m.local.Pos {
		m.corrections++
		if rejected || !game.Nearby(m.local.Pos, p, 1) {
			m.local = actor{Avatar: protocol.Avatar{Pos: p, Dir: dir}}
			return
		}
	}
	m.local = m.local.retarget(p, dir, now, game.StepInterval/2)
}
