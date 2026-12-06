package jobs

import (
	"math/rand/v2"
	"testing"
	"time"
)

func TestBackoffCeiling(t *testing.T) {
	t.Parallel()
	tests := []struct {
		attempt int
		want    time.Duration
	}{
		{-1, 30 * time.Second},
		{0, 30 * time.Second},
		{1, 30 * time.Second},
		{2, time.Minute},
		{3, 2 * time.Minute},
		{4, 4 * time.Minute},
		{5, 8 * time.Minute},
		{6, 16 * time.Minute},
		{7, 30 * time.Minute},
		{100, 30 * time.Minute},
		{1 << 40, 30 * time.Minute},
	}
	for _, tc := range tests {
		if got := backoffCeiling(tc.attempt); got != tc.want {
			t.Errorf("backoffCeiling(%d) = %v, want %v", tc.attempt, got, tc.want)
		}
	}
}

func TestBackoffStaysInRange(t *testing.T) {
	t.Parallel()
	// A *rand.Rand is not goroutine-safe; this test uses it on one goroutine only.
	r := rand.New(rand.NewPCG(1, 2)) //nolint:gosec // G404: seeded test jitter, not a secret
	for attempt := 1; attempt <= 10; attempt++ {
		ceiling := backoffCeiling(attempt)
		for range 1000 {
			d := backoff(attempt, r.Int64N)
			if d < 0 || d >= ceiling {
				t.Fatalf("backoff(%d) = %v, want in [0, %v)", attempt, d, ceiling)
			}
		}
	}
}

func TestBackoffBounds(t *testing.T) {
	t.Parallel()
	highest := func(n int64) int64 { return n - 1 }
	lowest := func(int64) int64 { return 0 }
	if got, want := backoff(3, highest), 2*time.Minute-time.Nanosecond; got != want {
		t.Errorf("backoff(3, highest) = %v, want %v", got, want)
	}
	if got := backoff(3, lowest); got != 0 {
		t.Errorf("backoff(3, lowest) = %v, want 0", got)
	}
	if got, want := backoff(1000, highest), 30*time.Minute-time.Nanosecond; got != want {
		t.Errorf("backoff(1000, highest) = %v, want %v", got, want)
	}
}
