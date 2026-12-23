package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"lowtide/internal/game"
)

func TestLastSeenText(t *testing.T) {
	now := time.Date(2026, 12, 23, 12, 0, 0, 0, time.UTC)
	assert.Equal(t, "Last seen unknown", lastSeenText(0, now))
	assert.Equal(t, "Last seen just now", lastSeenText(now.Add(time.Second).UnixMilli(), now))
	assert.Equal(t, "Last seen 15 min ago", lastSeenText(now.Add(-15*time.Minute).UnixMilli(), now))
	assert.Equal(t, "Last seen 1 hour ago", lastSeenText(now.Add(-time.Hour).UnixMilli(), now))
	assert.Equal(t, "Last seen 2 days ago", lastSeenText(now.Add(-48*time.Hour).UnixMilli(), now))
	assert.Equal(t, "Last seen Dec 16, 2026", lastSeenText(now.Add(-7*24*time.Hour).UnixMilli(), now))
}

func TestRecordText(t *testing.T) {
	r := game.DuelRecord{Wins: 29, Losses: 18}
	assert.Equal(t, "29W – 18L", score(r))
	assert.Equal(t, "61.7%", percent(r))
	r.Draws = 1
	assert.Equal(t, "29W – 18L – 1D", score(r))
	assert.Equal(t, "60.4%", percent(r), "a draw is a duel not won")
	assert.Equal(t, "0.0%", percent(game.DuelRecord{}))
	assert.Equal(t, "4 wins", streakText(4))
	assert.Equal(t, "1 loss", streakText(-1))
	assert.Equal(t, "None", streakText(0))
	assert.Equal(t, []string{"W", "D", "L"}, []string{resultMark(1), resultMark(0), resultMark(-1)})
	for want, rec := range map[string]game.DuelRecord{
		"Your rivalry with Ryan has begun.":          {Wins: 1, Streak: 1},
		"You've won your last 4 duels against Ryan.": {Wins: 12, Losses: 8, Streak: 4},
		"Ryan has won your last 2 duels.":            {Wins: 3, Losses: 2, Streak: -2},
		"Ryan won your last duel.":                   {Wins: 3, Losses: 2, Streak: -1},
		"Your last duel with Ryan was a draw.":       {Wins: 3, Draws: 1},
	} {
		assert.Equal(t, want, rivalryLine(rec, "Ryan"))
	}
	assert.Equal(t, "3m 07s", duration(187_000))
	assert.Equal(t, "45s", duration(45_000))
}
