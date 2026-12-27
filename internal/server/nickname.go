package server

import (
	"errors"
	"time"

	"github.com/vmihailenco/msgpack/v5"
	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

func (s *Server) nickname(c *peer, i protocol.Intent, now time.Time) {
	fail := func(text string) { c.send(protocol.Message{Kind: protocol.TrainerName, Error: text}) }
	reset := i.Op == game.ActResetNickname
	if !reset {
		if err := game.ValidateNickname(i.Nickname); err != nil {
			fail(err.Error())
			return
		}
	}
	if now.Before(c.nextNickname) {
		fail("Wait a moment before changing your nickname again.")
		return
	}
	c.nextNickname = now.Add(time.Second)
	name, err := s.db.SetNickname(c.p.ID, i.Nickname, reset)
	if errors.Is(err, storage.ErrDiscordNameUnknown) {
		fail("Sign in again with Discord before resetting your nickname.")
		return
	}
	if errors.Is(err, storage.ErrNotLinked) {
		fail("Link Discord in Settings > Account to use your Discord name.")
		return
	}
	if err != nil {
		s.log.Error("save nickname", "player_id", c.p.ID, "err", err)
		fail("Couldn't save your nickname. Try again.")
		return
	}
	changed := c.p.Name != name
	c.p.Name, c.saved.Name = name, name
	delta := protocol.Message{Kind: protocol.TrainerName, Name: &protocol.NameChange{ID: c.p.ID, Name: name}}
	if !changed {
		c.send(delta)
		return
	}
	raw, err := msgpack.Marshal(delta)
	if err != nil {
		s.log.Error("encode nickname", "player_id", c.p.ID, "err", err)
		c.cancel()
		return
	}
	// Serialize once and enqueue under the simulation lock, after earlier snapshots
	// and before later ones. Keep replication's name baseline in step with the delta.
	for _, other := range s.peers {
		if !other.online() {
			continue
		}
		other.enqueue(raw)
		for index := range other.nearby {
			if other.nearby[index].ID == c.p.ID {
				other.nearby[index].Name = name
				break
			}
		}
	}
}
