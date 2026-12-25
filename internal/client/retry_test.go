package client

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// A connection the server keeps closing at once must back off like a failure, not reconnect
// every 300 ms forever (two tabs fighting over a rider looked exactly like that).
func TestShortConnectionsBackOff(t *testing.T) {
	r := newRetry()
	var waits []time.Duration
	for range 6 {
		r.lasted(50 * time.Millisecond)
		waits = append(waits, r.failed())
	}
	assert.Equal(t, []time.Duration{300 * time.Millisecond, 600 * time.Millisecond, 1200 * time.Millisecond,
		2400 * time.Millisecond, 4 * time.Second, 4 * time.Second}, waits)
	assert.Equal(t, 6, r.failures)
}

func TestStableConnectionResetsTheBackOff(t *testing.T) {
	r := newRetry()
	for range 4 {
		r.failed()
	}
	r.lasted(stableConnection)
	assert.Equal(t, 300*time.Millisecond, r.failed(), "a drop after a stable connection retries quickly")
	assert.Equal(t, 1, r.failures)
}
