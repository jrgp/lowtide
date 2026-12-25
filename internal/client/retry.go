package client

import "time"

// stableConnection is how long a game connection must last before a drop counts as a fresh
// start rather than another failure.
const stableConnection = 5 * time.Second

// retry paces reconnection: quick at first, then doubling up to a cap while attempts keep
// failing. A connection that ends soon after it opened counts as a failure, so a socket the
// server keeps closing (another tab, a broken session) can't reconnect several times a second.
type retry struct {
	wait     time.Duration
	failures int
}

func newRetry() retry { return retry{wait: 300 * time.Millisecond} }

// lasted records a connection that stayed open for d; a stable one resets the pacing.
func (r *retry) lasted(d time.Duration) {
	if d >= stableConnection {
		*r = newRetry()
	}
}

// failed counts a failed or short-lived attempt and returns how long to wait before the next.
func (r *retry) failed() time.Duration {
	r.failures++
	wait := r.wait
	r.wait = min(4*time.Second, r.wait*2)
	return wait
}
