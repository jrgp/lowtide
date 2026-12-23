package client

import (
	"fmt"
	"time"

	"lowtide/internal/game"
)

// resultMark is the letter shown with each result, so outcomes never rely on color alone.
func resultMark(result int) string {
	switch result {
	case game.DuelWon:
		return "W"
	case game.DuelLost:
		return "L"
	}
	return "D"
}

// score is a record as "12W – 8L", with draws only when there are any.
func score(r game.DuelRecord) string {
	s := fmt.Sprintf("%dW – %dL", r.Wins, r.Losses)
	if r.Draws > 0 {
		s += fmt.Sprintf(" – %dD", r.Draws)
	}
	return s
}

func percent(r game.DuelRecord) string {
	return fmt.Sprintf("%.1f%%", 100*r.WinRate())
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}

func lastSeenText(ms int64, now time.Time) string {
	if ms == 0 {
		return "Last seen unknown"
	}
	ago := now.Sub(time.UnixMilli(ms))
	switch {
	case ago < time.Minute:
		return "Last seen just now"
	case ago < time.Hour:
		return fmt.Sprintf("Last seen %d min ago", ago/time.Minute)
	case ago < 24*time.Hour:
		return "Last seen " + plural(int(ago/time.Hour), "hour", "hours") + " ago"
	case ago < 7*24*time.Hour:
		return "Last seen " + plural(int(ago/(24*time.Hour)), "day", "days") + " ago"
	default:
		return "Last seen " + time.UnixMilli(ms).In(now.Location()).Format("Jan 2, 2006")
	}
}

// streakText names a run of wins or losses; a draw ends any streak.
func streakText(streak int) string {
	switch {
	case streak > 0:
		return plural(streak, "win", "wins")
	case streak < 0:
		return plural(-streak, "loss", "losses")
	}
	return "None"
}

// rivalryLine says how the latest duels against an opponent have gone.
func rivalryLine(r game.DuelRecord, opponent string) string {
	switch {
	case r.Duels() == 1:
		return "Your rivalry with " + opponent + " has begun."
	case r.Streak > 1:
		return fmt.Sprintf("You've won your last %d duels against %s.", r.Streak, opponent)
	case r.Streak < -1:
		return fmt.Sprintf("%s has won your last %d duels.", opponent, -r.Streak)
	case r.Streak == 1:
		return "You won your last duel against " + opponent + "."
	case r.Streak == -1:
		return opponent + " won your last duel."
	}
	return "Your last duel with " + opponent + " was a draw."
}

func day(ms int64, now time.Time) string {
	t := time.UnixMilli(ms).In(now.Location())
	if t.Year() != now.Year() {
		return t.Format("Jan 2, 2006")
	}
	return t.Format("Jan 2")
}

func month(ms int64) string { return time.UnixMilli(ms).Format("January 2006") }

func clock(ms int64) string { return time.UnixMilli(ms).Format("3:04 PM") }

func duration(ms int64) string {
	d := time.Duration(ms) * time.Millisecond
	if d < time.Minute {
		return fmt.Sprintf("%ds", int(d.Seconds()))
	}
	return fmt.Sprintf("%dm %02ds", int(d.Minutes()), int(d.Seconds())%60)
}
