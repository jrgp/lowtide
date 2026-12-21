package server

import (
	"strings"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

type invitation struct {
	from  int64
	until time.Time
}

type match struct {
	peers    [2]*peer
	duel     *game.Duel
	deadline time.Time
}

func (m *match) side(c *peer) int {
	if c == m.peers[0] {
		return 0
	}
	return 1
}

func (m *match) end(winner int, reason string) {
	for i, c := range m.peers {
		c.game = nil
		c.p.Turn++
		msg := reason
		if winner == i {
			msg += " You won the friendly duel."
		} else if winner >= 0 {
			msg += " Your opponent won the friendly duel."
		}
		var beats []game.BattleBeat
		if reason == "" {
			beats = m.duel.Beats(i)
		}
		c.state(&game.Result{Text: strings.TrimSpace(msg), Sound: "victory", Beats: beats})
	}
}

func (m *match) act(c *peer, i protocol.Intent, now time.Time) {
	if i.Op == game.ActMove {
		return
	}
	if i.Turn != c.p.Turn {
		c.send(protocol.Message{Kind: protocol.Error, Error: "That action is from an earlier turn."})
		return
	}
	winner, advance, err := m.duel.Choose(m.side(c), i.Op, i.Arg)
	if err != nil {
		c.send(protocol.Message{Kind: protocol.Error, Error: err.Error()})
		return
	}
	if winner >= 0 {
		reason := ""
		if i.Op == game.ActFlee {
			reason = "Duel forfeited."
		}
		m.end(winner, reason)
		return
	}
	if !advance {
		c.state(nil)
		return
	}
	m.deadline = now.Add(90 * time.Second)
	for side, p := range m.peers {
		p.p.Turn++
		p.state(&game.Result{Beats: m.duel.Beats(side)})
	}
}

func (s *Server) challenge(c *peer, i protocol.Intent, now time.Time) {
	other := s.peers[int64(i.Arg)]
	reject := func(text string) { c.send(protocol.Message{Kind: protocol.Error, Error: text}) }
	if i.Op == game.ActDecline {
		if c.invite.from == int64(i.Arg) {
			c.invite = invitation{}
			c.send(protocol.Message{Kind: protocol.Invite})
		}
		return
	}
	if other == nil || other == c || !game.Nearby(c.p.Pos, other.p.Pos, 5) ||
		len(c.p.Party) == 0 || len(other.p.Party) == 0 || c.p.Battle != nil || other.p.Battle != nil || c.game != nil || other.game != nil {
		reject("That trainer isn't nearby and available.")
		return
	}
	switch i.Op {
	case game.ActChallenge:
		if now.Before(c.nextInvite) || now.Before(other.invite.until) {
			reject("Wait before sending another challenge.")
			return
		}
		c.nextInvite = now.Add(7 * time.Second)
		other.invite = invitation{c.p.ID, now.Add(22 * time.Second)}
		other.send(protocol.Message{Kind: protocol.Invite, From: &protocol.Avatar{ID: c.p.ID, Name: c.p.Name}})
		c.state(&game.Result{Text: "Challenge sent to " + other.p.Name + "."})
	case game.ActAccept:
		if c.invite.from != other.p.ID || !now.Before(c.invite.until) {
			reject("That challenge is no longer available.")
			return
		}
		m := &match{peers: [2]*peer{c, other}, duel: game.NewDuel(c.p.Party, other.p.Party), deadline: now.Add(90 * time.Second)}
		for _, p := range m.peers {
			p.invite = invitation{}
			p.send(protocol.Message{Kind: protocol.Invite})
			p.game = m
			p.p.Turn++
			p.state(&game.Result{Sound: "encounter"})
		}
	}
}
