package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"lowtide/internal/game"
)

func TestDialogueHeadingNamesTheSpeaker(t *testing.T) {
	const town = "Del Mar"
	assert.Equal(t, town, line{}.heading(town), "idle, the box names the place")
	assert.Equal(t, "Nurse Jo", line{speaker: "Nurse Jo", text: "Your party and moves are fully restored."}.heading(town))
	assert.Equal(t, "Sign", line{speaker: "Sign", text: "Del Mar — a quiet port."}.heading(town))
	assert.Equal(t, systemHeading, line{text: "Bought Snare."}.heading(town), "system messages have no speaker")

	// Consecutive conversations replace the speaker rather than keeping the first one's.
	said := line{speaker: "Nurse Jo", text: "Rest well.", place: 2}
	said = line{speaker: "Clerk Sol", text: "Welcome!", place: 2}
	assert.Equal(t, "Clerk Sol", said.on(2).heading(town))
	said = line{text: "Not enough coins.", place: 2}
	assert.Equal(t, systemHeading, said.on(2).heading(town))
}

func TestDialogueEndsWhenTheRiderLeavesTheMap(t *testing.T) {
	said := line{speaker: "Gardener Lee", text: "You've already earned my badge.", place: 8}
	assert.Equal(t, said, said.on(8))
	assert.Equal(t, line{}, said.on(2), "a stale speaker never follows the rider to another map")
	assert.Equal(t, "Seabreeze Route", said.on(3).heading("Seabreeze Route"))
}

func TestChallengePromptFocusesChallenge(t *testing.T) {
	now := time.Unix(1000, 0)
	offer := game.BattleOffer{Map: 8, NPC: 1, Name: "Gardener Lee", Role: "Grass Gym Leader",
		Greeting: "Welcome!", Monsters: 3, MinLevel: 13, MaxLevel: 17}
	l := challengeLine(offer, 8, now, false)
	require.True(t, l.prompt())
	assert.Equal(t, []string{"Not Now", "Challenge"}, l.labels(), "Challenge is on the right")
	assert.Equal(t, "Challenge", l.responses[l.focus].label)
	assert.Equal(t, response{label: "Challenge", op: game.ActBattle, arg: offer.Arg()}, l.responses[1])
	_, ok := l.choose(l.focus, now)
	assert.False(t, ok, "the focused Challenge can't be confirmed before the prompt is armed")
	assert.Equal(t, "Team: 3 monsters, levels 13–17", l.facts)
	assert.Equal(t, "Welcome!", l.text)

	offer.Rematch = true
	assert.Equal(t, []string{"Not Now", "Rematch"}, challengeLine(offer, 8, now, false).labels())

	assert.Equal(t, "Team: 1 monster, level 5", teamFacts(game.BattleOffer{Monsters: 1, MinLevel: 5, MaxLevel: 5}))
}

func TestUnavailableChallengeOnlyCloses(t *testing.T) {
	now := time.Unix(1000, 0)
	l := challengeLine(game.BattleOffer{Name: "Gardener Lee", Reason: "Come back later."}, 8, now, false)
	assert.Equal(t, []string{"OK"}, l.labels())
	assert.Equal(t, "Come back later.", l.text)
	assert.Empty(t, l.facts, "an unavailable team isn't described")
	r, ok := l.choose(0, now.Add(promptArming))
	assert.True(t, ok)
	assert.Zero(t, r.op, "OK sends nothing")
}

func TestChallengeIgnoresTheInteractPress(t *testing.T) {
	now := time.Unix(1000, 0)
	l := challengeLine(game.BattleOffer{Name: "Ace Kai", Monsters: 2, MinLevel: 4, MaxLevel: 5}, 2, now, true)

	_, ok := l.choose(0, now.Add(time.Second))
	assert.False(t, ok, "the key that asked is still held")
	l.release(true)
	_, ok = l.choose(0, now.Add(2*time.Second))
	assert.False(t, ok, "key repeat keeps it held")
	l.release(false)
	_, ok = l.choose(0, now.Add(promptArming-time.Millisecond))
	assert.False(t, ok, "a quick double press is too soon")
	l.release(true)
	_, ok = l.choose(0, now.Add(promptArming))
	assert.True(t, ok, "a new press after release and the arming delay answers")
	_, ok = l.choose(2, now.Add(time.Hour))
	assert.False(t, ok)

	l.cycle(1)
	assert.Equal(t, 0, l.focus, "focus wraps from Challenge to Not Now")
	l.cycle(-1)
	assert.Equal(t, 1, l.focus)
	l.cycle(1)
	l.cycle(1)
	assert.Equal(t, 1, l.focus)
}

func TestOrdinaryLinesAreNotPrompts(t *testing.T) {
	assert.False(t, line{speaker: "Nurse Jo", text: "Rest well.", place: 2}.prompt())
}

func TestOrdinaryDialogueEndsWhenTheRiderWalksAway(t *testing.T) {
	here := game.Pos{Map: 28, X: 5, Y: 3}
	said := line{speaker: "Nurse Jo", text: "Your party and moves are fully restored.", place: 28, at: here}
	assert.False(t, said.walkedAway(here), "standing still, or turning, keeps the line")
	assert.True(t, said.walkedAway(game.Pos{Map: 28, X: 5, Y: 4}), "one step away closes it")
	assert.True(t, said.walkedAway(game.Pos{Map: 0, X: 5, Y: 3}), "so does another map")
	assert.True(t, line{speaker: game.SignSpeaker, text: "Del Mar", at: here}.walkedAway(game.Pos{Map: 28, X: 4, Y: 3}), "signs too")
	assert.False(t, line{}.walkedAway(game.Pos{Map: 28, X: 4, Y: 3}))

	prompt := challengeLine(game.BattleOffer{Name: "Gardener Lee", Greeting: "Welcome!", Monsters: 1, MinLevel: 5, MaxLevel: 5}, 28, time.Unix(1000, 0), false)
	assert.False(t, prompt.walkedAway(game.Pos{Map: 28, X: 4, Y: 3}), "a prompt waits for an answer")
}
