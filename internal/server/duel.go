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
	trade    bool // An offer to trade monsters rather than a duel challenge.
}

func (i *invitation) noun() string {
	if i.trade {
		return "Trade offer"
	}
	return "Challenge"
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
	reason    string // game.EndKnockout and friends
	started   time.Time
	ended     time.Time
	finishing bool
	retry     time.Time
}

var endings = map[string]string{
	game.EndForfeit:    "Duel forfeited.",
	game.EndDisconnect: "Reconnect time expired.",
	game.EndTimeout:    "Turn time expired.",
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
	c.p, c.saved = m.peers[side].p, m.peers[side].saved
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
		m.finishing, m.winner, m.reason, m.ended = true, winner, reason, now
	}
	if now.Before(m.retry) {
		return
	}
	// Settle on copies: a failed save must leave the riders unchanged for the retry.
	players := [2]game.Player{m.peers[0].p.Clone(), m.peers[1].p.Clone()}
	results := [2]int{game.DuelDrawn, game.DuelDrawn}
	if m.winner >= 0 {
		results[m.winner], results[1-m.winner] = game.DuelWon, game.DuelLost
	}
	record := storage.Duel{Key: m.key, Started: m.started, Finished: m.ended, Turns: m.duel.Turns, Reason: m.reason}
	for i := range players {
		p := &players[i]
		m.duel.Settle(i, p)
		p.Turn++
		side := game.DuelSide{Player: p.ID, Result: results[i], Defeated: m.duel.Defeated[i], Team: m.duel.Team(i, p.Party)}
		for _, member := range side.Team {
			side.XP += member.XP
		}
		record.Sides[i] = side
		// Nobody is watching an away side; its results screen waits for the next connection.
		record.Unseen[i] = !m.away[i].IsZero()
	}
	id, err := s.db.SaveDuel(record, players[0], players[1])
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
		if record.Unseen[i] && id != 0 {
			players[i].UnseenDuel = id
		}
		c.p, c.saved, c.dirty, c.game = players[i], players[i].Clone(), false, nil
		if record.Unseen[i] {
			continue
		}
		side := record.Sides[i]
		res := duelResult(m.reason, side.Result, players[1-i].Name, players[1-i].ID, side.Team)
		s.addRecords(&c.p, res.Duel)
		if m.reason == game.EndKnockout {
			res.Beats = m.duel.Beats(i)
		}
		res.Beats = append(res.Beats, m.duel.RewardBeats(i)...)
		c.state(&res)
	}
}

// duelResult is the results screen of a recorded duel from one side.
func duelResult(reason string, result int, opponent string, opponentID int64, team []game.TeamMember) game.Result {
	msg := endings[reason] + " " + map[int]string{game.DuelWon: "You won the friendly duel.",
		game.DuelLost: "Your opponent won the friendly duel.", game.DuelDrawn: "The duel ended in a draw."}[result]
	return game.Result{Text: strings.TrimSpace(msg), Sound: "victory", Duel: &game.DuelSummary{Opponent: opponent,
		OpponentID: opponentID, Result: result, Reason: reason, Rewards: game.Rewards(team)}}
}

// addRecords puts the rider's head-to-head and lifetime records, which include the duel,
// on its results screen. The result is already saved, so a failed read only leaves them off.
func (s *Server) addRecords(p *game.Player, summary *game.DuelSummary) {
	if rivalry, err := s.db.Record(p.ID, summary.OpponentID); err == nil {
		summary.Rivalry = &rivalry
	} else {
		log.Printf("head-to-head record for %d: %v", p.ID, err)
	}
	if lifetime, err := s.db.Record(p.ID, 0); err == nil {
		lifetime = lifetime.Totals(p.EarlierDuels)
		summary.Lifetime = &lifetime
	} else {
		log.Printf("duel record for %d: %v", p.ID, err)
	}
}

// pendingDuel returns, and clears, the results screen of a duel that ended while c was
// away, rebuilt from the duel's record.
func (s *Server) pendingDuel(c *peer) *game.Result {
	id := c.p.UnseenDuel
	if id == 0 || c.game != nil {
		return nil
	}
	d, err := s.db.DuelDetail(c.p.ID, id)
	if err != nil {
		log.Printf("unseen duel %d for %d: %v", id, c.p.ID, err)
		return nil
	}
	c.p.UnseenDuel = 0
	if err := s.save(c); err != nil {
		// It will be shown again next time; that's better than never.
		log.Printf("clear unseen duel for %d: %v", c.p.ID, err)
		c.p.UnseenDuel = id
	}
	res := duelResult(d.Reason, d.Result, d.OpponentName, d.Opponent, d.Sides[0].Team)
	s.addRecords(&c.p, res.Duel)
	return &res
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
			m.complete(s, now, winner, game.EndDisconnect)
			return true
		}
	}
	if !m.paused() && !now.Before(m.deadline) {
		m.complete(s, now, m.duel.TimedOut(), game.EndTimeout)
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
	side := m.side(c.p.ID)
	if err := m.duel.ValidateChoice(side, i.Op, i.Arg); err != nil {
		c.reject(err.Error())
		return
	}
	// A choice qualifies its author, not the other player. Persist the daily
	// reward before making the choice pending or resolving a round.
	if next := c.p.Streak.Qualify(now); i.Op != game.ActFlee && next != c.p.Streak {
		before := c.p
		view := s.stageStreak(&c.p, next, now)
		if err := s.save(c); err != nil {
			c.p = before
			log.Printf("save player %d: %v", c.p.ID, err)
			c.reject("Could not save your action. Try again.")
			return
		}
		c.sendStreak(view)
	}
	winner, advance := m.duel.ApplyChoice(side, i.Op, i.Arg, s.streak.Multiplier(c.p.Streak, now))
	if winner >= 0 {
		reason := game.EndKnockout
		if i.Op == game.ActFlee {
			reason = game.EndForfeit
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
	return c != nil && c.online() && c.p.Battle == nil && c.game == nil && c.trade == nil &&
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
			c.reject("That invitation is no longer available.")
			return
		}
		reason := invite.noun() + " declined."
		if i.Op == game.ActCancelInvite {
			reason = invite.noun() + " canceled."
		}
		invite.clear(reason)
	case game.ActChallenge, game.ActTrade:
		if !canDuel(c, other) {
			c.reject("That trainer isn't nearby and available.")
			return
		}
		if invite != nil || other.invite != nil || now.Before(c.nextInvite) || now.Before(other.inviteAfter) {
			c.reject("Wait before sending another invitation.")
			return
		}
		c.nextInvite, other.inviteAfter = now.Add(7*time.Second), now.Add(7*time.Second)
		s.nextMatch++
		invite = &invitation{from: c, to: other, id: s.nextMatch, until: now.Add(inviteLife), trade: i.Op == game.ActTrade}
		c.invite, other.invite = invite, invite
		for _, rider := range []*peer{c, other} {
			target := c
			if rider == c {
				target = other
			}
			challenge := &protocol.Challenge{Rider: target.presence(), ID: invite.id, Outgoing: rider == c, RemainingMS: inviteLife.Milliseconds(), Trade: invite.trade}
			rider.send(protocol.Message{Kind: protocol.Invite, Challenge: challenge})
		}
	case game.ActAccept:
		if invite == nil || invite.to != c || invite.from != other || i.Turn != invite.id ||
			!now.Before(invite.until) || !canDuel(c, other) {
			c.reject("That invitation is no longer available.")
			return
		}
		invite.clear("")
		if invite.trade {
			s.startTrade(other, c, invite.id, now)
			return
		}
		m := &match{peers: [2]*peer{c, other}, duel: game.NewDuel(c.p.Party, other.p.Party, s.pvpXP), id: invite.id,
			key: rand.Text(), started: now, deadline: now.Add(duelTurn), grace: [2]time.Duration{duelGrace, duelGrace}}
		for _, p := range m.peers {
			s.duels[p.p.ID] = m
			p.game = m
			p.p.Turn++
			p.state(&game.Result{Sound: "encounter"})
		}
	}
}
