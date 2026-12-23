package game

import (
	"math"
	"time"
)

// Streak records the run as of LastDate (a UTC calendar date), even after it expires.
type Streak struct {
	Current  int    `db:"current_streak"`
	Longest  int    `db:"longest_streak"`
	LastDate string `db:"last_date"`
}

func streakDates(now time.Time) (today, yesterday string, midnight time.Time) {
	now = now.UTC()
	midnight = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	return midnight.Format(time.DateOnly), midnight.AddDate(0, 0, -1).Format(time.DateOnly), midnight.AddDate(0, 0, 1)
}

func (s Streak) Qualify(now time.Time) Streak {
	today, yesterday, _ := streakDates(now)
	if s.LastDate >= today {
		return s
	}
	if s.LastDate == yesterday {
		s.Current++
	} else {
		s.Current = 1
	}
	s.LastDate, s.Longest = today, max(s.Longest, s.Current)
	return s
}

type StreakRules struct {
	SnareDay, XPDay int
	XPMultiplier    float64
}

type StreakStatus struct {
	StreakRules
	Current, Longest  int
	PlayedToday       bool
	ServerMS, ResetMS int64
	SnareAwarded      bool `msgpack:",omitempty"`
	XPActivated       bool `msgpack:",omitempty"`
}

func (r StreakRules) Status(s Streak, now time.Time) StreakStatus {
	today, yesterday, reset := streakDates(now)
	view := StreakStatus{StreakRules: r, Longest: s.Longest, PlayedToday: s.LastDate == today,
		ServerMS: now.UnixMilli(), ResetMS: reset.UnixMilli()}
	if view.PlayedToday || s.LastDate == yesterday {
		view.Current = s.Current
	}
	return view
}

func (r StreakRules) Multiplier(s Streak, now time.Time) float64 {
	if s.Current >= r.XPDay && s.LastDate == now.UTC().Format(time.DateOnly) {
		return r.XPMultiplier
	}
	return 1
}

func streakXP(base int, multiplier float64) (total, bonus int) {
	total = base
	if multiplier > 1 {
		total = int(math.Round(float64(base) * multiplier))
	}
	return total, total - base
}
