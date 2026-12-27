package server

import (
	"net/http"
	"time"

	"github.com/VictoriaMetrics/metrics"
)

var processStarted = time.Now()

// newMetrics reads only atomics, so scrapes never wait for the simulation lock.
func (s *Server) newMetrics() *metrics.Set {
	set := metrics.NewSet()
	set.NewGauge("lowtide_uptime_seconds", func() float64 { return time.Since(processStarted).Seconds() })
	set.NewGauge("lowtide_connected_players", func() float64 { return float64(s.connected.Load()) })
	set.NewGauge("lowtide_active_battles", func() float64 { return float64(s.battles.Load()) })
	set.NewGauge("lowtide_player_accounts", func() float64 { return float64(s.db.Accounts()) })
	return set
}

func (s *Server) serveMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	s.metrics.WritePrometheus(w)
}

// join counts the rider as connected once, however many connections replace each other.
// The caller holds s.mu.
func (s *Server) join(c *peer) {
	if _, ok := s.present[c.p.ID]; ok {
		return
	}
	s.present[c.p.ID] = struct{}{}
	s.connected.Add(1)
	s.log.Info("player connected", "player_id", c.p.ID, "nickname", c.p.Name, "ip", c.ip)
}

// leave ends the rider's presence that join started. The caller holds s.mu.
// c is the rider's last connection, so the log names the address it connected from.
func (s *Server) leave(c *peer) {
	if _, ok := s.present[c.p.ID]; !ok {
		return
	}
	delete(s.present, c.p.ID)
	s.connected.Add(-1)
	s.log.Info("player disconnected", "player_id", c.p.ID, "nickname", c.p.Name, "ip", c.ip)
}

// countBattle counts c's wild or trainer battle while c is connected; duels are counted
// when they start and finish. The caller holds s.mu.
func (s *Server) countBattle(c *peer, battling bool) {
	if battling == c.counted {
		return
	}
	c.counted = battling
	if battling {
		s.battles.Add(1)
	} else {
		s.battles.Add(-1)
	}
}
