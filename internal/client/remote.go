//go:build js && wasm

package client

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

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

func (c *client) mergeAvatar(a protocol.Avatar, at time.Time) {
	old, ok := c.actors[a.ID]
	if !ok || !game.Nearby(a.Pos, old.target, 1) || old.n == len(old.steps) {
		c.actors[a.ID] = remoteActor{actor: actor{Avatar: a}, target: a.Pos}
		return
	}
	old.Name, old.Appearance, old.Battling = a.Name, a.Appearance, a.Battling
	if old.n > 0 && at.Before(old.steps[old.n-1].at) {
		at = old.steps[old.n-1].at
	}
	old.steps[old.n] = remoteStep{a.Pos, a.Dir, at}
	old.n++
	old.target = a.Pos
	c.actors[a.ID] = old
}

func (a *remoteActor) advance(now time.Time) bool {
	n := 0
	for n < a.n && !now.Before(a.steps[n].at) {
		s := a.steps[n]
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
