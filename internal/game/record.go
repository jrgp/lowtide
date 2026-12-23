package game

// Reasons a duel ended, as stored in duel history.
const (
	EndKnockout   = "knockout"
	EndForfeit    = "forfeit"
	EndDisconnect = "disconnect"
	EndTimeout    = "timeout"
)

// DuelEndText describes how a duel ended.
func DuelEndText(reason string) string {
	switch reason {
	case EndForfeit:
		return "Forfeit"
	case EndDisconnect:
		return "Disconnect"
	case EndTimeout:
		return "Turn timer"
	}
	return "Knockout"
}

// DuelResultText names a duel result from the player's perspective.
func DuelResultText(result int) string {
	switch result {
	case DuelWon:
		return "Victory"
	case DuelLost:
		return "Defeat"
	}
	return "Draw"
}

// DuelRecord summarizes completed duels: all of a player's, or those against one opponent.
// The win rate is wins over all completed duels, so a draw counts as a duel not won. A
// streak is a run of wins (positive) or losses (negative); a draw ends it.
type DuelRecord struct {
	Wins, Losses, Draws int
	XP                  int `msgpack:",omitempty"`
	Opponents           int `msgpack:",omitempty"`
	Streak, BestStreak  int `msgpack:",omitempty"`
	// First and Last are Unix milliseconds of the first and latest recorded duels.
	First, Last int64 `msgpack:",omitempty"`
	// Recent holds up to ten results, newest first.
	Recent []int `msgpack:",omitempty"`
}

func (r DuelRecord) Duels() int { return r.Wins + r.Losses + r.Draws }

func (r DuelRecord) WinRate() float64 {
	if n := r.Duels(); n > 0 {
		return float64(r.Wins) / float64(n)
	}
	return 0
}

// Totals adds counters kept before individual duels were recorded. Only the win, loss
// and draw counts include them; streaks, opponents and XP come from recorded duels.
func (r DuelRecord) Totals(earlier DuelStats) DuelRecord {
	r.Wins += earlier.Wins
	r.Losses += earlier.Losses
	r.Draws += max(0, earlier.Completed-earlier.Wins-earlier.Losses)
	return r
}

// Public keeps only the totals other players may see.
func (r DuelRecord) Public() DuelRecord {
	return DuelRecord{Wins: r.Wins, Losses: r.Losses, Draws: r.Draws}
}

// TeamMember is a party monster as it entered a duel, with what it earned there.
type TeamMember struct {
	Species, Level int
	Moves          []int `msgpack:",omitempty"`
	XP             int   `msgpack:",omitempty"`
	StreakXP       int   `json:",omitempty" msgpack:",omitempty"`
	// Reached is the level after settling XP, or zero if the level didn't change.
	Reached int  `msgpack:",omitempty"`
	Fought  bool `msgpack:",omitempty"`
	Fainted bool `msgpack:",omitempty"`
	// Learned lists moves the settled XP taught; Pending is set when a move waits in Learn moves.
	Learned []int `json:",omitempty" msgpack:",omitempty"`
	Pending bool  `json:",omitempty" msgpack:",omitempty"`
}

// Rewards lists the progression of team members that earned XP, in party order.
func Rewards(team []TeamMember) []DuelReward {
	var rewards []DuelReward
	for _, t := range team {
		if t.XP == 0 {
			continue
		}
		reached := t.Reached
		if reached == 0 {
			reached = t.Level
		}
		rewards = append(rewards, DuelReward{Species: t.Species, XP: t.XP, StreakXP: t.StreakXP, Level: t.Level, Reached: reached,
			Learned: t.Learned, Pending: t.Pending})
	}
	return rewards
}

// DuelSide is one participant's part of a recorded duel.
type DuelSide struct {
	Player       int64
	Result       int
	Defeated, XP int
	Team         []TeamMember
	Name         string `json:"-" msgpack:",omitempty"`
	Appearance   int    `json:"-" msgpack:",omitempty"`
}

// DuelEntry is a recorded duel from one player's perspective. Times are Unix milliseconds.
type DuelEntry struct {
	ID                int64
	Opponent          int64
	OpponentName      string
	Started, Finished int64
	Turns, Result     int
	Reason            string
	Defeated, XP      int `msgpack:",omitempty"`
}

// DuelDetail is a recorded duel with both teams; Sides[0] is the viewer's.
type DuelDetail struct {
	DuelEntry
	Sides [2]DuelSide
}

// Rival is an opponent with the head-to-head record against them.
type Rival struct {
	ID         int64
	Name       string
	Appearance int
	Record     DuelRecord
}
