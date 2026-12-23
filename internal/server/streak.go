package server

import (
	"slices"
	"time"

	"lowtide/internal/game"
	"lowtide/internal/protocol"
)

func defaultStreakRules() game.StreakRules {
	return game.StreakRules{SnareDay: 2, XPDay: 4, XPMultiplier: 2}
}

func qualifies(op int, before, after game.Player) bool {
	switch op {
	case game.ActMove:
		return before.Pos != after.Pos
	case game.ActTalk:
		// Starting a battle or actually healing/setting a checkpoint is gameplay;
		// opening a shop or reading dialogue is not.
		return after.Battle != nil || !slices.Equal(before.Party, after.Party) ||
			after.Respawn != nil && (before.Respawn == nil || *before.Respawn != *after.Respawn)
	case game.ActLead:
		return before.Party[0].ID != after.Party[0].ID
	case game.ActStarter, game.ActAttack, game.ActSwitch, game.ActItem, game.ActFlee,
		game.ActBuy, game.ActUse, game.ActDeposit, game.ActWithdraw, game.ActLearn:
		return true
	}
	return false
}

// stageStreak is called only after an action is validated. The reward and the
// date are committed together with the action before either is published.
func (s *Server) stageStreak(p *game.Player, next game.Streak, now time.Time) game.StreakStatus {
	view := s.streak.Status(next, now)
	p.Streak = next
	if view.PlayedToday && next.Current >= s.streak.SnareDay {
		p.Bag[0]++ // Earned Snares may exceed the shop's purchase limit.
		view.SnareAwarded = true
	}
	view.XPActivated = s.streak.Multiplier(next, now) > 1
	return view
}

func (c *peer) sendStreak(view game.StreakStatus) {
	c.streakReset = view.ResetMS
	c.send(protocol.Message{Kind: protocol.GameplayStreak, Streak: &view})
}
