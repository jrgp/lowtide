package server

import (
	"cmp"
	"database/sql"
	"errors"
	"math/bits"
	"slices"
	"time"

	"github.com/vmihailenco/msgpack/v5"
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

func playerPresence(p game.Player) protocol.Presence {
	info := protocol.Presence{ID: p.ID, Name: p.Name, Appearance: p.Appearance, Map: p.Pos.Map}
	for _, has := range p.Badges {
		if has {
			info.Badges++
		}
	}
	return info
}

func (c *peer) presence() protocol.Presence {
	info := playerPresence(c.p)
	info.Online, info.Battling = c.online(), c.battling()
	return info
}

func (s *Server) markSeen(c *peer, now time.Time) {
	if err := s.db.MarkSeen(c.p.ID, now); err != nil {
		s.log.Error("record last seen", "player_id", c.p.ID, "err", err)
	}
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

func (s *Server) directory(c *peer, q protocol.PageQuery, now time.Time) {
	if now.Before(c.nextDirectory) {
		c.reject("Wait a moment before requesting another directory page.")
		return
	}
	c.nextDirectory = now.Add(250 * time.Millisecond)
	rows, more, err := s.db.Directory(q.Page*q.Size, q.Size)
	if err != nil {
		s.log.Error("load player directory", "err", err)
		c.reject("Couldn't load the player directory. Try again.")
		return
	}
	page := &protocol.DirectoryPage{Query: q, More: more}
	for _, row := range rows {
		rider := protocol.Presence{ID: row.ID, Name: row.Name, Map: row.Map, Appearance: row.Appearance, Badges: row.Badges}
		if live := s.peers[row.ID]; live != nil && live.online() {
			rider = live.presence()
		}
		rider.LastSeen = row.LastSeen
		page.Riders = append(page.Riders, rider)
	}
	c.send(protocol.Message{Kind: protocol.PlayerDirectory, Directory: page})
}

func (c *peer) allowInteraction(now time.Time) bool {
	if now.Before(c.nextInteraction) {
		c.reject("Wait a moment before trying again.")
		return false
	}
	c.nextInteraction = now.Add(250 * time.Millisecond)
	return true
}

func (s *Server) interact(c, other *peer, kind int, now time.Time) {
	if !c.allowInteraction(now) {
		return
	}
	if c.battling() || other == nil || !other.online() || len(other.p.Party) == 0 ||
		other == c || !game.Nearby(c.p.Pos, other.p.Pos, 5) {
		c.reject("That trainer isn't nearby.")
		return
	}
	if kind == protocol.TrainerProfile {
		s.profile(c, other.p, other.presence())
		return
	}
	c.send(protocol.Message{Kind: kind, Profile: &protocol.Profile{Presence: other.presence()}})
}

func (s *Server) directoryProfile(c *peer, id int64, now time.Time) {
	if !c.allowInteraction(now) {
		return
	}
	lastSeen, err := s.db.LastSeen(id)
	if errors.Is(err, sql.ErrNoRows) {
		c.reject("That rider isn't in the player directory.")
		return
	}
	if err == nil {
		if live := s.peers[id]; live != nil && live.online() {
			rider := live.presence()
			rider.LastSeen = lastSeen
			s.profile(c, live.p, rider)
			return
		}
		var saved game.Player
		if saved, err = s.db.Load(id); err == nil {
			rider := playerPresence(saved)
			rider.LastSeen = lastSeen
			s.profile(c, saved, rider)
			return
		}
	}
	s.log.Error("load directory profile", "player_id", id, "err", err)
	c.reject("Couldn't load that trainer's profile. Try again.")
}

func (s *Server) profile(c *peer, player game.Player, rider protocol.Presence) {
	record, err := s.db.Record(player.ID, 0)
	var rivalry game.DuelRecord
	if err == nil && player.ID != c.p.ID {
		rivalry, err = s.db.Record(c.p.ID, player.ID)
	}
	if err != nil {
		s.log.Error("load profile records", "player_id", player.ID, "err", err)
		c.reject("Couldn't load that trainer's record. Try again.")
		return
	}
	// Other riders see only public totals; head-to-head details are the viewer's own.
	profile := &protocol.Profile{Presence: rider, Caught: player.CollectionCount(),
		Seen: bits.OnesCount64(player.Seen) + bits.OnesCount64(player.SeenHigh), Places: bits.OnesCount64(player.Visits),
		Record: record.Totals(player.EarlierDuels).Public()}
	if rivalry.Duels() > 0 {
		profile.Rivalry = &rivalry
	}
	c.send(protocol.Message{Kind: protocol.TrainerProfile, Profile: profile})
}

func (s *Server) talkRider(c *peer, now time.Time) bool {
	if c.p.HasLocalInteraction(s.crowd) {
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

// emote shows game.Emotes[id] over c to every rider on c's map, c included. There is no
// cooldown beyond the connection's intent rate limit. Battles are private, so a rider in a
// battle or duel can't emote.
func (s *Server) emote(c *peer, id int) {
	switch {
	case id < 0 || id >= len(game.Emotes):
		c.reject("Unknown emote.")
		return
	case len(c.p.Party) == 0:
		c.reject("Choose your first monster before emoting.")
		return
	case c.battling():
		c.reject("You can't emote during a battle.")
		return
	}
	raw, err := msgpack.Marshal(protocol.Message{Kind: protocol.Emote,
		Emote: &protocol.EmoteBubble{Rider: c.p.ID, Emote: id, Map: c.p.Pos.Map}})
	if err != nil {
		s.log.Error("encode emote", "player_id", c.p.ID, "err", err)
		return
	}
	for _, other := range s.peers {
		if other.online() && other.p.Pos.Map == c.p.Pos.Map {
			other.enqueue(raw)
		}
	}
}

// beckon shows each beckoning NPC's emote that is due at now (game.Crowd.Beckoning) to the
// riders on its map, except those battling, including battling it, and those beside it
// facing it, as when talking to it. Each rider is left out only while that lasts: trainer
// battles are private, so the NPC keeps beckoning everyone else, and it reaches the rider
// again at its next beckon after they turn away or the battle ends.
func (s *Server) beckon(now time.Time) {
	for _, b := range s.crowd.Beckoning(now) {
		npc := s.crowd.Map(b.Map).NPCs[b.NPC]
		var raw []byte
		for _, c := range s.peers {
			if !c.online() || c.p.Pos.Map != b.Map || len(c.p.Party) == 0 || c.battling() ||
				c.p.Pos.X+game.DX[c.p.Dir] == npc.X && c.p.Pos.Y+game.DY[c.p.Dir] == npc.Y {
				continue
			}
			if raw == nil {
				var err error
				raw, err = msgpack.Marshal(protocol.Message{Kind: protocol.Emote,
					NPCEmote: &protocol.EmoteBubble{Rider: int64(b.NPC), Emote: b.Emote, Map: b.Map}})
				if err != nil {
					s.log.Error("encode NPC emote", "map", b.Map, "npc", b.NPC, "err", err)
					break
				}
			}
			c.enqueue(raw)
		}
	}
}
