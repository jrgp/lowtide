package server

import (
	"cmp"
	"log"
	"slices"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func (c *peer) online() bool   { return c.ws != nil && !c.closing }
func (c *peer) battling() bool { return c.p.Battle != nil || c.game != nil }

func (c *peer) reject(text string) {
	c.send(protocol.Message{Kind: protocol.Error, Error: text})
}

func (c *peer) avatar() protocol.Avatar {
	return protocol.Avatar{ID: c.p.ID, Name: c.p.Name, Appearance: c.p.Appearance,
		Pos: c.p.Pos, Dir: c.p.Dir, Battling: c.battling()}
}

func (c *peer) presence() protocol.Presence {
	info := protocol.Presence{ID: c.p.ID, Name: c.p.Name, Appearance: c.p.Appearance,
		Map: c.p.Pos.Map, Battling: c.battling()}
	for _, has := range c.p.Badges {
		if has {
			info.Badges++
		}
	}
	return info
}

func (s *Server) roster(c *peer, now time.Time) {
	if now.Before(c.nextRoster) {
		c.reject("Wait a moment before refreshing the online list.")
		return
	}
	c.nextRoster = now.Add(time.Second)
	riders := make([]protocol.Presence, 0, len(s.peers))
	for _, other := range s.peers {
		if other.online() {
			riders = append(riders, other.presence())
		}
	}
	slices.SortFunc(riders, func(a, b protocol.Presence) int {
		if n := cmp.Compare(a.Name, b.Name); n != 0 {
			return n
		}
		return cmp.Compare(a.ID, b.ID)
	})
	c.send(protocol.Message{Kind: protocol.OnlineList, Riders: riders})
}

func (s *Server) interact(c, other *peer, kind int, now time.Time) {
	if now.Before(c.nextInteraction) {
		c.reject("Wait a moment before trying again.")
		return
	}
	c.nextInteraction = now.Add(250 * time.Millisecond)
	if c.battling() || other == nil || !other.online() || len(other.p.Party) == 0 ||
		other == c || !game.Nearby(c.p.Pos, other.p.Pos, 5) {
		c.reject("That trainer isn't nearby.")
		return
	}
	profile := &protocol.Profile{Presence: other.presence()}
	if kind == protocol.TrainerProfile {
		record, err := s.db.Record(other.p.ID, 0)
		var rivalry game.DuelRecord
		if err == nil {
			rivalry, err = s.db.Record(c.p.ID, other.p.ID)
		}
		if err != nil {
			log.Printf("profile records for %d: %v", other.p.ID, err)
			c.reject("Couldn't load that trainer's record. Try again.")
			return
		}
		profile.Caught = other.p.CollectionCount()
		// Other riders see only public totals; head-to-head details are the viewer's own.
		profile.Record = record.Totals(other.p.EarlierDuels).Public()
		if rivalry.Duels() > 0 {
			profile.Rivalry = &rivalry
		}
	}
	c.send(protocol.Message{Kind: kind, Profile: profile})
}

func (s *Server) talkRider(c *peer, now time.Time) bool {
	if c.p.HasLocalInteraction() {
		return false
	}
	var nearest *peer
	for _, other := range s.peers {
		if other != c && other.online() && len(other.p.Party) > 0 && game.Nearby(c.p.Pos, other.p.Pos, 1) &&
			(nearest == nil || other.p.Pos == c.p.Pos && nearest.p.Pos != c.p.Pos ||
				(other.p.Pos == c.p.Pos) == (nearest.p.Pos == c.p.Pos) && other.p.ID < nearest.p.ID) {
			nearest = other
		}
	}
	if nearest == nil {
		return false
	}
	s.interact(c, nearest, protocol.Interaction, now)
	return true
}
