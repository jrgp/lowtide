//go:build js && wasm

package client

import (
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

// mergeAvatar queues a remote rider's new position for at. A rider who appears beside a door
// outside a snapshot reset has come out of it, so they walk out as the door swings.
func (c *client) mergeAvatar(a protocol.Avatar, at time.Time, reset bool) {
	old, ok := c.actors[a.ID]
	if !ok || !game.Nearby(a.Pos, old.target, 1) || old.n == len(old.steps) {
		fresh := actor{Avatar: a}
		if !ok && !reset {
			if out, arrived := c.fx.arrive(fresh, -1, at, c.now); arrived {
				fresh = out
			}
		}
		c.actors[a.ID] = remoteActor{actor: fresh, target: a.Pos}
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
