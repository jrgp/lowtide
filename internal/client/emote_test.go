package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestEmoteBubbles(t *testing.T) {
	at := time.Unix(1000, 0)
	var b bubbles
	b.show(7, 1, 3, at)
	b.show(9, 4, 3, at)
	got, ok := b.emote(7, 3, at.Add(emoteShown-time.Millisecond))
	assert.True(t, ok)
	assert.Equal(t, 1, got)
	_, ok = b.emote(7, 4, at)
	assert.False(t, ok, "a bubble belongs to the map it was shown on")
	_, ok = b.emote(7, 3, at.Add(emoteShown))
	assert.False(t, ok, "a bubble lasts exactly five seconds")

	// A newer emote replaces the bubble and restarts its five seconds.
	b.show(7, 2, 3, at.Add(4*time.Second))
	got, ok = b.emote(7, 3, at.Add(8*time.Second))
	assert.True(t, ok)
	assert.Equal(t, 2, got)
	b.expire(at.Add(emoteShown))
	assert.Len(t, b, 1, "expired bubbles are forgotten")
	_, ok = b[9]
	assert.False(t, ok)

	b.leave(7)
	assert.Empty(t, b, "a rider who leaves takes their bubble")

	b.show(1, 0, 3, at)
	b.show(2, 0, 5, at)
	b.moved(5)
	assert.Equal(t, bubbles{2: {0, 5, at.Add(emoteShown)}}, b, "changing map drops the old map's bubbles")
}
