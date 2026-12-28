package server

import (
	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func (s *Server) travel(c *peer, i protocol.Intent) bool {
	if c.battling() || c.invite != nil {
		c.reject("Finish your battle or duel challenge before using Fast Travel.")
		return false
	}
	if !c.p.CanFly() {
		c.reject(game.FlyingPartyRequired)
		return false
	}
	var dest game.Pos
	var ok bool
	if i.Op == game.ActTravelMap {
		dest, ok = game.MapLanding(i.Arg)
		if !ok {
			c.reject("Fast Travel on the atlas is only available to outdoor destinations.")
			return false
		}
	} else {
		target := s.peers[int64(i.Arg)]
		if target == c {
			c.reject("Choose another trainer to travel to.")
			return false
		}
		if target == nil || !target.online() {
			c.reject("That trainer is no longer online.")
			return false
		}
		if len(target.p.Party) > 0 {
			occupied := make(map[game.Pos]bool)
			for _, rider := range s.peers {
				if rider != c && rider.online() && rider.p.Pos.Map == target.p.Pos.Map && len(rider.p.Party) > 0 {
					occupied[rider.p.Pos] = true
				}
			}
			here := s.crowd.Map(target.p.Pos.Map)
			dest, ok = game.RiderLanding(target.p.Pos, func(p game.Pos) bool { return occupied[p] || !here.Passable(p.X, p.Y) })
		}
		if !ok {
			c.reject("There is no safe landing near that trainer right now.")
			return false
		}
	}

	before, dirty := c.p, c.dirty
	c.p.Enter(dest)
	c.p.Dir = game.South
	if err := s.save(c); err != nil {
		c.p, c.dirty = before, dirty
		s.log.Error("save fast travel", "player_id", c.p.ID, "err", err)
		c.reject("Could not save your travel. Try again.")
		return false
	}
	c.nextStep, c.seen = 0, false
	c.state(&game.Result{Travel: true, Sound: "select"})
	return true
}
