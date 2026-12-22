package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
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
