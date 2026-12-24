package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/scenery"
)

func TestMovementPredictionReplaysWithoutRestartingWalk(t *testing.T) {
	m := movement{}
	p := game.Start
	w := game.World[p.Map]
	now := time.Now()
	m.reset(p, 2)
	first, ok := m.candidate(w, 2, now)
	require.True(t, ok)
	m.predict(first, 2, now)
	_, ok = m.candidate(w, 2, now.Add(game.StepInterval-time.Millisecond))
	require.False(t, ok)
	late := now.Add(game.StepInterval + 12*time.Millisecond)
	second, ok := m.candidate(w, 2, late)
	require.True(t, ok)
	m.predict(second, 2, late)
	require.Equal(t, now.Add(game.StepInterval), m.local.start)
	require.NotEqual(t, float64(first.X), pointX(m.local, late))
	animated := m.local
	m.reconcile(w, first, 2, protocol.MoveAck{Seq: 1}, late, false)
	require.Equal(t, 1, m.n)
	require.Equal(t, animated, m.local, "accepting a prediction must not restart interpolation")
	m.reconcile(w, first, 2, protocol.MoveAck{Seq: 2, Rejected: 1}, late, true)
	require.Equal(t, 0, m.n)
	require.Equal(t, 1, m.corrections)
	require.Equal(t, float64(first.X), pointX(m.local, late), "invalid movement snaps to authority")
}

// A tap that starts just after the previous step ended must not inherit that step's
// cadence: started late, its step would fall due again before the tap is let go.
func TestMovementTapAfterStepTakesOneStep(t *testing.T) {
	m := movement{}
	w := game.World[0]
	now := time.Now()
	frame := time.Second / 60
	steps := 0
	press := func(dir int, held time.Duration) {
		for end := now.Add(held); now.Before(end); now = now.Add(frame) {
			if to, ok := m.candidate(w, dir, now); ok {
				m.predict(to, dir, now)
				steps++
			}
		}
	}
	m.reset(game.Pos{Map: 0, X: 12, Y: 11}, 2)
	press(3, 90*time.Millisecond)
	require.Equal(t, 1, steps)
	require.Equal(t, game.Pos{Map: 0, X: 12, Y: 10}, m.local.Pos)
	now = m.next.Add(40 * time.Millisecond)
	start := now
	press(2, 130*time.Millisecond)
	require.Equal(t, 2, steps, "a 130 ms tap is one step")
	require.Equal(t, game.Pos{Map: 0, X: 13, Y: 10}, m.local.Pos)
	require.Equal(t, start, m.local.start, "a new press starts its step when pressed")
	now = start.Add(game.StepInterval)
	press(2, game.StepInterval+frame)
	require.Equal(t, 4, steps, "holding on keeps one step per interval")
}

func TestMovementWaitsAtExitAndBoundsOutstandingSteps(t *testing.T) {
	m := movement{}
	now := time.Now()
	w := game.World[game.Start.Map]
	m.reset(game.Start, 2)
	for range moveWindow {
		p, ok := m.candidate(w, 2, now)
		require.True(t, ok)
		m.predict(p, 2, now)
		now = now.Add(game.StepInterval)
	}
	_, ok := m.candidate(w, 2, now)
	require.False(t, ok)
	// Use a real map exit for both client and authoritative step rules.
	e := w.Exits[0]
	m.reset(game.Pos{X: e.X - 1, Y: e.Y}, 2)
	p, ok := m.candidate(w, 2, now)
	require.True(t, ok)
	require.Equal(t, e.To, p)
	m.predict(p, 2, now)
	_, ok = m.candidate(w, 2, now.Add(game.StepInterval))
	require.False(t, ok)
	require.Zero(t, m.local.Pos.Map)
	exit := e.To
	m.reconcile(game.World[exit.Map], exit, 2, protocol.MoveAck{Seq: m.seq}, now, false)
	require.Equal(t, exit, m.local.Pos)
	require.Zero(t, m.n)
}

func pointX(a actor, t time.Time) float64 {
	x, _ := a.point(t)
	return x
}

func TestIdleBreathingAndWalkFrames(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	var frames [2]map[int]bool
	for i := range frames {
		frames[i] = map[int]bool{}
		for k := range 40 {
			frames[i][standingFrame(now.Add(time.Duration(k)*breathCycle/40), breathPhase(uint64(i)))] = true
		}
	}
	require.Equal(t, map[int]bool{0: true, scenery.PersonBreath: true}, frames[0], "standing alternates stand and breath only")
	var apart int
	for k := range 40 {
		at := now.Add(time.Duration(k) * breathCycle / 40)
		if standingFrame(at, breathPhase(7)) != standingFrame(at, breathPhase(8)) {
			apart++
		}
	}
	require.Positive(t, apart, "neighbouring characters breathe out of step")

	a := actor{Avatar: protocol.Avatar{Pos: game.Pos{X: 4, Y: 4}, Dir: 1}}
	a = a.retarget(game.Pos{X: 5, Y: 4}, 3, now, game.StepInterval)
	require.Equal(t, 3, a.Dir, "walking keeps the step's facing")
	for d := time.Duration(0); d < game.StepInterval; d += game.StepInterval / 8 {
		f := a.frame(now.Add(d), 0)
		require.True(t, f >= 1 && f <= 8, "a step shows walk frames, got %d", f)
	}
	stop := now.Add(game.StepInterval + time.Second/60)
	require.Equal(t, 0, a.frame(stop, breathPhase(99)), "stopping returns straight to the standing frame")
	require.Equal(t, 0, a.frame(stop.Add(breathCycle-breathHold-time.Millisecond), 0))
	require.Equal(t, scenery.PersonBreath, a.frame(stop.Add(breathCycle-breathHold), 0))
	turned := a.retarget(a.Pos, 0, stop.Add(time.Second), game.StepInterval)
	require.Equal(t, 0, turned.Dir, "turning in place changes facing without walking")
	require.Equal(t, a.frame(stop.Add(time.Second), 0), turned.frame(stop.Add(time.Second), 0))
	stand, breath := scenery.PersonFrame("s", 0, 0, 2, 0), scenery.PersonFrame("s", 0, 0, 2, scenery.PersonBreath)
	require.Equal(t, stand.Src.Min.Y, breath.Src.Min.Y, "breathing keeps the facing row")
	require.Equal(t, stand.Src.Size(), breath.Src.Size())
	require.Equal(t, stand.X, breath.X, "breathing never shifts the character's footing")
}
