package client

import (
	"testing"

	"github.com/stretchr/testify/assert"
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
