package server

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func TestMovementQueueKeepsEarlyStepAndValidatesBlockedAndDuplicateInputs(t *testing.T) {
	now := time.Now()
	s := &Server{}
	c := &peer{
		p:  game.Player{Pos: game.Start, Party: []game.Monster{{Species: 0}}},
		in: make(chan request, 8), out: make(chan []byte, 8),
	}

	c.p.MarkCurrentVisit()
	send := func(dir, seq int) {
		c.in <- request{protocol.Intent{Op: game.ActMove, Arg: dir, Seq: seq}, now}
	}
	send(2, 1)
	send(2, 2)
	s.processQueue(c, 1, now)
	require.Equal(t, game.Start.X+1, c.p.Pos.X)
	require.Equal(t, 1, c.move.Seq)
	s.processQueue(c, 3, now)
	require.Equal(t, 1, c.move.Seq, "an early request waits for the next legal step")
	s.processQueue(c, 4, now)
	require.Equal(t, game.Start.X+2, c.p.Pos.X)
	require.Equal(t, 2, c.move.Seq)
	require.Zero(t, c.move.Rejected)

	c.p.Pos = game.Pos{Map: 0, X: 2, Y: 0}
	send(3, 3)
	send(2, 3)
	s.processQueue(c, 7, now)
	require.Equal(t, game.Pos{Map: 0, X: 2, Y: 0}, c.p.Pos)
	require.Equal(t, 3, c.move.Seq)
	require.Equal(t, 2, c.move.Rejected)
	require.True(t, c.moveChanged, "even an unchanged position or facing must carry the ack")
}

func TestLegacyMovementDoesNotTreatBattleTurnAsSequence(t *testing.T) {
	now := time.Now()
	s := &Server{}
	c := &peer{
		p:  game.Player{Pos: game.Start, Party: []game.Monster{{Species: 0}}},
		in: make(chan request, 2),
	}
	c.p.MarkCurrentVisit()
	for _, tick := range []int64{1, 4} {
		c.in <- request{protocol.Intent{Op: game.ActMove, Arg: 2, Turn: 17}, now}
		s.processQueue(c, tick, now)
	}
	require.Equal(t, game.Start.X+2, c.p.Pos.X)
	require.Zero(t, c.move.Rejected)
}
