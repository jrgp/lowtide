//go:build js && wasm

package client

import (
	"slices"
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

// walkers are the patrolling NPCs of map m as the server last placed them: npcs is the
// map's NPC list with them where they stand, for collision and talking, and actors animates
// them, keyed by NPC index. A map without patrols has neither.
type walkers struct {
	m      int
	npcs   []game.NPC
	actors map[int]actor
}

// place applies the server's NPC steps for map id; reset places them without walking.
func (w *walkers) place(id int, steps []protocol.AvatarStep, now time.Time, reset bool) {
	patrols := game.Patrols[id]
	if reset || w.m != id {
		w.m, w.npcs, w.actors = id, nil, nil
		if patrols != nil {
			w.npcs, w.actors = slices.Clone(game.World[id].NPCs), make(map[int]actor, len(patrols))
		}
	}
	for _, s := range steps {
		p, ok := patrols[int(s.ID)]
		if !ok {
			continue
		}
		n := &w.npcs[s.ID]
		at := game.Pos{Map: id, X: s.X, Y: s.Y}
		a, seen := w.actors[int(s.ID)]
		if !seen || reset {
			a = actor{}
			a.Pos, a.Dir = at, s.Dir
		} else {
			a = a.retarget(at, s.Dir, now, p.Pace)
		}
		w.actors[int(s.ID)], n.X, n.Y = a, s.X, s.Y
	}
}

// here is map id with its patrolling NPCs where the server last placed them.
func (c *client) here(id int) game.Map {
	m := game.World[id]
	if c.walk.m == id && c.walk.npcs != nil {
		m.NPCs = c.walk.npcs
	}
	return m
}

// talkable is whether Interact has anything to act on where the rider stands and faces.
func (c *client) talkable() bool {
	if c.p == nil {
		return false
	}
	at := c.move.local
	return canTalk(at.Pos, at.Dir, c.here(at.Pos.Map), c.actors, c.p.ID)
}
