package server

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

type request struct {
	protocol.Intent
	received time.Time
}

// Keep one head request across ticks so an early movement packet waits for
// its slot rather than being dropped. Later actions must not overtake it.
func (s *Server) processQueue(c *peer, tick int64, clock func() time.Time) {
	n := len(c.in)
	if c.head.Op != 0 {
		n++
	}
	travelled := false
	for range n {
		if c.head.Op == 0 {
			c.head = <-c.in
		}
		r := c.head
		if r.Op == game.ActMove {
			fresh := r.Seq == 0 && c.move.Seq == 0 || r.Seq > c.move.Seq
			allowed := fresh && !travelled && c.game == nil && c.trade == nil && c.p.Battle == nil && len(c.p.Party) > 0 && r.Arg < len(game.DX)
			if allowed && tick < c.nextStep {
				break
			}
			c.head = request{}
			if fresh && r.Seq != 0 {
				c.move.Seq = r.Seq
			}
			before := c.p.Pos
			if allowed {
				c.nextStep = tick + int64(game.StepInterval/tickInterval)
				s.process(c, r.Intent, clock())
			}
			if c.p.Pos == before {
				c.move.Rejected++
			}
			c.move.ServerUS = time.Since(r.received).Microseconds()
			c.moveChanged = true
			continue
		}
		c.head = request{}
		// A successful transition supersedes movement already in this tick's queue.
		travelled = s.process(c, r.Intent, clock()) || travelled
	}
	// Actions end battles with their outcome; a battle gone any other way is an error.
	s.trackBattle(c, resultError, false, clock())
}
