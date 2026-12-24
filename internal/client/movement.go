package client

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

const moveWindow = 4

// heldGap is the longest pause between two asks for a step that still counts as one held
// direction rather than a release and a new press.
const heldGap = game.StepInterval / 3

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

// Characters standing still breathe: the standing frame holds, then the sheet's breathing
// frame shows for breathHold of every breathCycle.
const (
	breathCycle = 2600 * time.Millisecond
	breathHold  = 1000 * time.Millisecond
)

// breathPhase spreads characters' breathing across the cycle so a crowd never breathes in step.
func breathPhase(key uint64) time.Duration {
	return time.Duration(key * 2654435761 % uint64(breathCycle))
}

// idleFrame is the frame for a character that has stood still for elapsed.
func idleFrame(elapsed time.Duration) int {
	if elapsed%breathCycle >= breathCycle-breathHold {
		return scenery.PersonBreath
	}
	return 0
}

// standingFrame is the frame at now for a character that has never moved.
func standingFrame(now time.Time, phase time.Duration) int {
	return idleFrame(time.Duration(now.UnixNano()) + phase)
}

// frame is a's sheet column at now: a step plays half of the eight-frame LPC walk cycle,
// alternating feet. Standing still, a breathes, starting from the standing frame when a step
// ends; phase offsets characters that have not moved.
func (a actor) frame(now time.Time, phase time.Duration) int {
	if a.duration == 0 {
		return standingFrame(now, phase)
	}
	d := now.Sub(a.start)
	if end := a.duration + time.Second/60; d >= end {
		return idleFrame(d - end)
	}
	return 1 + 4*((a.Pos.X+a.Pos.Y)%2) + min(3, int(max(0, d)*4/a.duration))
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
	// asked is when a step was last asked for, and held whether the ask before the latest
	// one came within heldGap of it, so the direction has been held all along.
	asked time.Time
	held  bool
}

func (m *movement) reset(p game.Pos, dir int) {
	m.n = 0
	m.next = time.Time{}
	m.local = actor{Avatar: protocol.Avatar{Pos: p, Dir: dir}}
}

func (m *movement) candidate(world game.Map, dir int, now time.Time) (game.Pos, bool) {
	m.held = !m.asked.IsZero() && now.Sub(m.asked) <= heldGap
	m.asked = now
	pos := m.local.Pos
	if m.n == len(m.pending) || now.Before(m.next) || m.n > 0 && m.pending[m.n-1].exit {
		return pos, false
	}
	to, ok := world.Step(pos, dir)
	return to, ok || dir != m.local.Dir
}

// predict takes a step to to facing dir and returns when the step starts. A held direction
// keeps its cadence: a step asked for a frame after it fell due starts on time. A new press
// starts now, so a tap shorter than a step never takes two.
func (m *movement) predict(to game.Pos, dir int, now time.Time) time.Time {
	start := now
	if late := now.Sub(m.next); m.held && late >= 0 && late < game.StepInterval/2 {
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
	return start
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

// Remote riders replay the server's steps at their own pace: each step is queued for when it
// should start and applied once due.
type remoteStep struct {
	pos game.Pos
	dir int
	at  time.Time
}

type remoteActor struct {
	actor
	target game.Pos
	steps  [4]remoteStep
	n      int
}

func timeClamp(t, lo, hi time.Time) time.Time {
	if t.Before(lo) {
		return lo
	}
	if t.After(hi) {
		return hi
	}
	return t
}

// advance applies a's steps that are due by now, letting fx stir the grass they pass.
func (a *remoteActor) advance(now time.Time, fx *effects) bool {
	n := 0
	for n < a.n && !now.Before(a.steps[n].at) {
		s := a.steps[n]
		if fx != nil {
			fx.stepped(a.Pos, s.pos, s.at)
		}
		a.actor = a.retarget(s.pos, s.dir, s.at, game.StepInterval)
		n++
	}
	if n == 0 {
		return false
	}
	copy(a.steps[:], a.steps[n:a.n])
	a.n -= n
	return true
}
