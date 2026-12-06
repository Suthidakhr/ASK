package jobs

import "time"

// Full-jitter exponential backoff (D-256): after the n-th failed attempt the
// delay is uniform in [0, min(backoffCap, backoffBase × 2^(n−1))). Jitter
// spreads retries so failed jobs do not all hit Claude or a source at once.
const (
	backoffBase = 30 * time.Second
	backoffCap  = 30 * time.Minute
)

// backoffCeiling is the exclusive upper bound of the delay after attempt n.
// It doubles step by step and stops at the cap, so a large n cannot overflow.
func backoffCeiling(attempt int) time.Duration {
	d := backoffBase
	for i := 1; i < attempt; i++ {
		if d >= backoffCap/2 {
			return backoffCap
		}
		d *= 2
	}
	return min(d, backoffCap)
}

// backoff draws the delay with randN, which returns a value in [0, n) like
// math/rand/v2's Int64N (injected so tests can seed it).
func backoff(attempt int, randN func(int64) int64) time.Duration {
	return time.Duration(randN(int64(backoffCeiling(attempt))))
}
