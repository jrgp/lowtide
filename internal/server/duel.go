package server

import (
	"crypto/rand"
	"errors"
	"log"
	"slices"
	"strings"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
	"lowtide/internal/storage"
)

const (
	duelTurn   = 30 * time.Second
	duelGrace  = 12 * time.Second
	inviteLife = 22 * time.Second
)

type invitation struct {
	from, to *peer
	id       int
	until    time.Time
}

func (i *invitation) clear(reason string) {
	for _, c := range []*peer{i.from, i.to} {
		c.invite = nil
		c.send(protocol.Message{Kind: protocol.Invite, Error: reason})
	}
}

type match struct {
	peers     [2]*peer
	duel      *game.Duel
	id        int
	key       string
	deadline  time.Time
	away      [2]time.Time
	grace     [2]time.Duration
	remaining time.Duration
	winner    int
	reason    string
	finishing bool
	retry     time.Time
}

func (m *match) side(id int64) int {
	if id == m.peers[0].p.ID {
		return 0
	}
	return 1
}

func (m *match) paused() bool {
	return m.finishing || !m.away[0].IsZero() || !m.away[1].IsZero()
}

func (m *match) detach(c *peer, now time.Time) {
	side := m.side(c.p.ID)
	if !m.paused() {
		m.remaining = max(0, m.deadline.Sub(now))
	}
	m.away[side] = now
	if m.away[1-side].IsZero() {
		m.peers[1-side].state(nil)
	}
}

func (s *Server) resumeDuel(c *peer, m *match, now time.Time) {
	side := m.side(c.p.ID)
	m.expire(s, now)
	c.p = m.peers[side].p
	if s.duels[c.p.ID] == nil {
		return
	}
	if m.away[side].IsZero() {
		return
	}
	m.grace[side] = max(0, m.grace[side]-now.Sub(m.away[side]))
	m.away[side] = time.Time{}
	m.peers[side], c.game = c, m
	if !m.paused() {
		m.deadline = now.Add(m.remaining)
		m.peers[1-side].state(nil)
	}
}

func (m *match) complete(s *Server, now time.Time, winner int, reason string) {
	if !m.finishing {
		m.finishing, m.winner, m.reason = true, winner, reason
	}
	if now.Before(m.retry) {
		return
	}
	// Settle on copies: a failed save must leave the riders unchanged for the retry.
	players := [2]game.Player{m.peers[0].p.Clone(), m.peers[1].p.Clone()}
	var rewards [2][]game.DuelReward
	for i := range players {
		p := &players[i]
		rewards[i] = m.duel.Settle(i, p)
		p.Turn++
		p.Duels.Completed++
		if m.winner == i {
			p.Duels.Wins++
		} else if m.winner >= 0 {
			p.Duels.Losses++
		}
	}
	err := s.db.SaveDuel(m.key, players[0], players[1])
	if errors.Is(err, storage.ErrDuelRecorded) {
		// An earlier attempt committed but reported failure; the saved riders are authoritative.
		for i := range players {
			if players[i], err = s.db.Load(players[i].ID); err != nil {
				break
			}
		}
	}
	if err != nil {
		log.Printf("record duel %d: %v", m.id, err)
		if m.retry.IsZero() {
			for i, c := range m.peers {
				if m.away[i].IsZero() {
					c.state(&game.Result{Text: "Saving the duel result. Retrying…"})
				}
			}
		}
		m.retry = now.Add(time.Second)
		return
	}
	for i, c := range m.peers {
		delete(s.duels, c.p.ID)
		c.p, c.dirty, c.game = players[i], false, nil
		if m.away[i].IsZero() {
			summary := &game.DuelSummary{Opponent: players[1-i].Name, OpponentID: players[1-i].ID, Result: game.DuelDrawn,
				Reason: m.reason, Rewards: rewards[i]}
			msg := m.reason
			switch m.winner {
			case i:
				msg += " You won the friendly duel."
				summary.Result = game.DuelWon
			case 1 - i:
				msg += " Your opponent won the friendly duel."
				summary.Result = game.DuelLost
			default:
				msg += " The duel ended in a draw."
			}
			var beats []game.BattleBeat
			if m.reason == "" {
				beats = m.duel.Beats(i)
			}
			beats = append(beats, m.duel.RewardBeats(i)...)
			c.state(&game.Result{Text: strings.TrimSpace(msg), Sound: "victory", Beats: beats, Duel: summary})
		}
	}
}

func (m *match) expire(s *Server, now time.Time) bool {
	if m.finishing {
		m.complete(s, now, m.winner, m.reason)
		return true
	}
	away := [2]bool{!m.away[0].IsZero(), !m.away[1].IsZero()}
	for side, at := range m.away {
		if away[side] && !now.Before(at.Add(m.grace[side])) {
			winner := 1 - side
			if away[winner] {
				winner = -1
			}
			m.complete(s, now, winner, "Reconnect time expired.")
			return true
		}
	}
	if !m.paused() && !now.Before(m.deadline) {
		m.complete(s, now, m.duel.TimedOut(), "Turn time expired.")
		return true
	}
	return false
}

func (m *match) act(s *Server, c *peer, i protocol.Intent, now time.Time) {
	if m.expire(s, now) {
		return
	}
	if i.Match != m.id || i.Turn != c.p.Turn {
		c.reject("That action belongs to an earlier duel or turn.")
		return
	}
	if m.paused() && i.Op != game.ActFlee {
		c.reject("Waiting for your opponent to reconnect.")
		return
	}
	winner, advance, err := m.duel.Choose(m.side(c.p.ID), i.Op, i.Arg)
	if err != nil {
		c.reject(err.Error())
		return
	}
	if winner >= 0 {
		reason := ""
		if i.Op == game.ActFlee {
			reason = "Duel forfeited."
		}
		m.complete(s, now, winner, reason)
		return
	}
	if !advance {
		c.state(nil)
		return
	}
	m.deadline = now.Add(duelTurn)
	for side, p := range m.peers {
		p.p.Turn++
		p.state(&game.Result{Beats: m.duel.Beats(side)})
	}
}

func availableForDuel(c *peer) bool {
	return c != nil && c.online() && c.p.Battle == nil && c.game == nil &&
		slices.ContainsFunc(c.p.Party, func(m game.Monster) bool { return m.HP > 0 })
}

func canDuel(c, other *peer) bool {
	return c != other && availableForDuel(c) && availableForDuel(other) && game.Nearby(c.p.Pos, other.p.Pos, 5)
}

func (s *Server) challenge(c *peer, i protocol.Intent, now time.Time) {
	other := s.peers[int64(i.Arg)]
	invite := c.invite
	switch i.Op {
	case game.ActDecline, game.ActCancelInvite:
		if invite == nil || i.Turn != invite.id ||
			(i.Op == game.ActDecline && (invite.to != c || invite.from != other)) ||
			(i.Op == game.ActCancelInvite && (invite.from != c || invite.to != other)) {
			c.reject("That challenge is no longer available.")
			return
		}
		reason := "Challenge declined."
		if i.Op == game.ActCancelInvite {
			reason = "Challenge canceled."
		}
		invite.clear(reason)
	case game.ActChallenge:
		if !canDuel(c, other) {
			c.reject("That trainer isn't nearby and available.")
			return
		}
		if invite != nil || other.invite != nil || now.Before(c.nextInvite) || now.Before(other.inviteAfter) {
			c.reject("Wait before sending another challenge.")
			return
		}
		c.nextInvite, other.inviteAfter = now.Add(7*time.Second), now.Add(7*time.Second)
		s.nextMatch++
		invite = &invitation{from: c, to: other, id: s.nextMatch, until: now.Add(inviteLife)}
		c.invite, other.invite = invite, invite
		for _, rider := range []*peer{c, other} {
			target := c
			if rider == c {
				target = other
			}
			challenge := &protocol.Challenge{Rider: target.presence(), ID: invite.id, Outgoing: rider == c, RemainingMS: inviteLife.Milliseconds()}
			rider.send(protocol.Message{Kind: protocol.Invite, Challenge: challenge})
		}
	case game.ActAccept:
		if invite == nil || invite.to != c || invite.from != other || i.Turn != invite.id ||
			!now.Before(invite.until) || !canDuel(c, other) {
			c.reject("That challenge is no longer available.")
			return
		}
		invite.clear("")
		m := &match{peers: [2]*peer{c, other}, duel: game.NewDuel(c.p.Party, other.p.Party, s.pvpXP), id: invite.id,
			key: rand.Text(), deadline: now.Add(duelTurn), grace: [2]time.Duration{duelGrace, duelGrace}}
		for _, p := range m.peers {
			s.duels[p.p.ID] = m
			p.game = m
			p.p.Turn++
			p.state(&game.Result{Sound: "encounter"})
		}
	}
}
