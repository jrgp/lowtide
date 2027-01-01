package server

import (
	"crypto/rand"
	"time"

	"lowtide/internal/game"
)

// Battle end results logged by battle_ended.
const (
	resultVictory    = "victory"
	resultDefeat     = "defeat"
	resultForfeit    = "forfeit"
	resultDisconnect = "disconnect"
	resultCancelled  = "cancelled"
	resultTimeout    = "timeout"
	resultError      = "error"
)

// battleRun is one battle's lifecycle as seen by one rider in this server process: it
// logs battle_started when created and battle_ended, and adjusts the gauges, once.
type battleRun struct {
	id      string
	npc     bool
	started time.Time
	attrs   []any
	ended   bool
}

// startBattle logs the start of a battle of c against attrs' opponent. The caller holds s.mu.
func (s *Server) startBattle(c *peer, id string, npc bool, now time.Time, opponent ...any) *battleRun {
	attrs := append([]any{"battle_id", id, "player_id", c.p.ID, "account", account(c.guest), "player_name", c.p.Name,
		"map_id", c.p.Pos.Map, "map_name", game.World[c.p.Pos.Map].Name}, opponent...)
	run := &battleRun{id: id, npc: npc, started: now, attrs: attrs}
	// Logged before counting, so a scrape that sees the battle finds its event too.
	s.log.Info("battle_started", attrs...)
	if npc {
		s.battles.Add(1)
		s.npcBattles.Add(1)
	}
	return run
}

// end logs how the battle ended, once. The caller holds s.mu.
func (r *battleRun) end(s *Server, result string, now time.Time, extra ...any) {
	if r == nil || r.ended {
		return
	}
	r.ended = true
	attrs := append(append(append([]any{}, r.attrs...), "result", result, "duration_ms", now.Sub(r.started).Milliseconds()), extra...)
	s.log.Info("battle_ended", attrs...)
	if r.npc {
		s.battles.Add(-1)
		s.npcBattles.Add(-1)
	}
}

// trackBattle starts or ends c's wild or trainer battle to match c.p.Battle, ending it with
// result. resumed marks a saved battle the rider brings to a new connection. The caller
// holds s.mu.
func (s *Server) trackBattle(c *peer, result string, resumed bool, now time.Time) {
	b := c.p.Battle
	if c.run != nil && b == nil {
		c.run.end(s, result, now)
		c.run = nil
	}
	if c.run == nil && b != nil && !b.Duel {
		kind, id := "trainer", 0
		switch {
		case b.Wild:
			kind = "wild"
			if len(b.Foes) > 0 {
				id = b.Foes[0].Species
			}
		case b.Badge > 0 && b.Rematch:
			kind = "gym_rematch"
		case b.Badge > 0:
			kind = "gym"
		}
		if !b.Wild {
			id = game.Trainers[c.p.Pos.Map][b.Trainer].ID
		}
		c.run = s.startBattle(c, rand.Text(), true, now, "opponent_kind", "npc", "opponent_type", kind,
			"opponent_id", id, "opponent_name", b.Title, "resumed", resumed)
	}
}

// endBattle ends c's wild or trainer battle, if any, with result. The caller holds s.mu.
func (s *Server) endBattle(c *peer, result string, now time.Time) {
	c.run.end(s, result, now)
	c.run = nil
}

// outcome is the result of a wild or trainer battle that an action ended.
func outcome(r game.Result) string {
	switch r.Outcome {
	case game.OutcomeDefeat:
		return resultDefeat
	case game.OutcomeEscape:
		return resultForfeit
	}
	return resultVictory
}

// startDuelRuns logs the start of duel m for each rider.
func (s *Server) startDuelRuns(m *match, now time.Time) {
	for i, c := range m.peers {
		other := m.peers[1-i]
		m.runs[i] = s.startBattle(c, m.key, false, now, "opponent_kind", "player", "opponent_type", "duel",
			"opponent_id", other.p.ID, "opponent_name", other.p.Name, "duel_id", m.id)
	}
}

// endDuelRuns logs the end of duel m for each rider: a knockout is a victory or a defeat,
// and any other ending is named by its reason.
func (s *Server) endDuelRuns(m *match, result string, winner int, now time.Time) {
	for i, r := range m.runs {
		res, side := result, "drawn"
		if winner == i {
			side = "won"
		} else if winner >= 0 {
			side = "lost"
		}
		if result == game.EndKnockout {
			res = resultDefeat
			if winner == i {
				res = resultVictory
			}
		}
		if result == resultCancelled {
			r.end(s, res, now)
		} else {
			r.end(s, res, now, "duel_result", side)
		}
	}
}
