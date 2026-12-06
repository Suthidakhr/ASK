package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/google/go-cmp/cmp"
)

var (
	testNow   = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	testRunAt = time.Date(2026, 6, 22, 2, 0, 0, 0, time.UTC)
	errBoom   = errors.New("boom")
)

// highestDraw makes backoff deterministic: the delay is ceiling − 1 ns.
func highestDraw(n int64) int64 { return n - 1 }

func testJob(attempts, maxAttempts, deferrals int) Job {
	return Job{
		ID:          7,
		Kind:        KindAnalyzeArticle,
		Lane:        LaneAnalysis,
		Payload:     json.RawMessage(`{"v":1,"news_id":"n1"}`),
		Attempts:    attempts,
		MaxAttempts: maxAttempts,
		Deferrals:   deferrals,
		RunAt:       testRunAt,
	}
}

func TestNextTransitions(t *testing.T) {
	t.Parallel()
	payload := json.RawMessage(`{"v":1,"news_id":"n1"}`)
	until := testNow.Add(10 * time.Minute)
	tests := []struct {
		name         string
		job          Job
		result       Result
		maxDeferrals int
		want         Transition
	}{
		// Failure modes first.
		{
			name: "zero result is a permanent failure", job: testJob(0, 5, 0), result: Result{}, maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 1, RunAt: testRunAt, Payload: payload, Outcome: OutcomeFailed, LastError: "jobs: handler returned no result", FinishedAt: testNow},
		},
		{
			name: "permanent at attempt 0", job: testJob(0, 5, 0), result: Permanent(errBoom), maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 1, RunAt: testRunAt, Payload: payload, Outcome: OutcomeFailed, LastError: "boom", FinishedAt: testNow},
		},
		{
			name: "permanent at max keeps attempts at max", job: testJob(5, 5, 2), result: Permanent(errBoom), maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 5, Deferrals: 2, RunAt: testRunAt, Payload: payload, Outcome: OutcomeFailed, LastError: "boom", FinishedAt: testNow},
		},
		{
			name: "retry with attempts exhausted is dead", job: testJob(2, 3, 0), result: Retry(errBoom), maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 3, RunAt: testRunAt, Payload: payload, Outcome: OutcomeFailed, LastError: "boom", FinishedAt: testNow},
		},
		{
			name: "retry on a job already at max stays at max", job: testJob(3, 3, 0), result: Retry(errBoom), maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 3, RunAt: testRunAt, Payload: payload, Outcome: OutcomeFailed, LastError: "boom", FinishedAt: testNow},
		},
		{
			name: "retry with nil error", job: testJob(0, 3, 0), result: Retry(nil), maxDeferrals: 50,
			want: Transition{Status: StatusQueued, Attempts: 1, RunAt: testNow.Add(30*time.Second - time.Nanosecond), Payload: payload, LastError: "unspecified error"},
		},
		{
			name: "50th deferral is dead", job: testJob(1, 5, 49), result: Defer(until, "deferred_overloaded"), maxDeferrals: 50,
			want: Transition{Status: StatusDead, Attempts: 1, Deferrals: 50, RunAt: testRunAt, Payload: payload, Outcome: OutcomeDeferralLimit, FinishedAt: testNow},
		},
		{
			name: "max deferrals 1: the first deferral kills", job: testJob(0, 5, 0), result: Defer(until, "deferred_budget"), maxDeferrals: 1,
			want: Transition{Status: StatusDead, Deferrals: 1, RunAt: testRunAt, Payload: payload, Outcome: OutcomeDeferralLimit, FinishedAt: testNow},
		},
		// Happy paths.
		{
			name: "retry with attempts left", job: testJob(1, 3, 4), result: Retry(errBoom), maxDeferrals: 50,
			want: Transition{Status: StatusQueued, Attempts: 2, Deferrals: 4, RunAt: testNow.Add(time.Minute - time.Nanosecond), Payload: payload, LastError: "boom"},
		},
		{
			name: "49th deferral is queued, attempts unchanged", job: testJob(2, 5, 48), result: Defer(until, "deferred_overloaded"), maxDeferrals: 50,
			want: Transition{Status: StatusQueued, Attempts: 2, Deferrals: 49, RunAt: until, Payload: payload, Outcome: "deferred_overloaded"},
		},
		{
			name: "done keeps run_at, payload and last_error", job: testJob(2, 5, 3), result: Done("analysed"), maxDeferrals: 50,
			want: Transition{Status: StatusSucceeded, Attempts: 2, Deferrals: 3, RunAt: testRunAt, Payload: payload, Outcome: "analysed", FinishedAt: testNow},
		},
		{
			name: "done with empty outcome", job: testJob(0, 5, 0), result: Done(""), maxDeferrals: 50,
			want: Transition{Status: StatusSucceeded, RunAt: testRunAt, Payload: payload, FinishedAt: testNow},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := next(tc.job, tc.result, testNow, tc.maxDeferrals, highestDraw)
			if err != nil {
				t.Fatalf("next() error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("next() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestNextRetryWith(t *testing.T) {
	t.Parallel()
	patch := map[string]any{"retry_with_more_tokens": true, "news_id": "n2"}
	tests := []struct {
		name       string
		job        Job
		wantStatus Status
	}{
		{"queued", testJob(0, 5, 0), StatusQueued},
		{"dead keeps the patch", testJob(4, 5, 0), StatusDead},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := next(tc.job, RetryWith(errBoom, patch), testNow, 50, highestDraw)
			if err != nil {
				t.Fatalf("next() error = %v", err)
			}
			if got.Status != tc.wantStatus || got.Attempts != tc.job.Attempts+1 || got.LastError != "boom" {
				t.Errorf("transition = %+v", got)
			}
			var p map[string]any
			if err := json.Unmarshal(got.Payload, &p); err != nil {
				t.Fatal(err)
			}
			want := map[string]any{"v": float64(1), "news_id": "n2", "retry_with_more_tokens": true}
			if diff := cmp.Diff(want, p); diff != "" {
				t.Errorf("payload mismatch (-want +got):\n%s", diff)
			}
		})
	}
	t.Run("keeps keys the patch does not name", func(t *testing.T) {
		t.Parallel()
		got, err := next(testJob(0, 5, 0), RetryWith(errBoom, map[string]any{"retry_with_more_tokens": true}), testNow, 50, highestDraw)
		if err != nil {
			t.Fatalf("next() error = %v", err)
		}
		var p map[string]any
		if err := json.Unmarshal(got.Payload, &p); err != nil {
			t.Fatal(err)
		}
		want := map[string]any{"v": float64(1), "news_id": "n1", "retry_with_more_tokens": true}
		if diff := cmp.Diff(want, p); diff != "" {
			t.Errorf("payload mismatch (-want +got):\n%s", diff)
		}
	})
}

func TestNextRetryWithBadPayload(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		patch   map[string]any
	}{
		{"payload is an array", `[]`, map[string]any{"k": 1}},
		{"payload is null", `null`, map[string]any{"k": 1}},
		{"patch cannot be marshalled", `{"v":1}`, map[string]any{"k": make(chan int)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			j := testJob(0, 5, 0)
			j.Payload = json.RawMessage(tc.payload)
			if _, err := next(j, RetryWith(errBoom, tc.patch), testNow, 50, highestDraw); err == nil {
				t.Error("next() error = nil, want an error")
			}
		})
	}
}

func TestSanitizeError(t *testing.T) {
	t.Parallel()
	thai := strings.Repeat("ข่าว", 200) // 3-byte runes, > 1024 bytes
	tests := []struct {
		name string
		err  error
		want string
	}{
		{"nil", nil, "unspecified error"},
		{"empty text", errors.New(""), "unspecified error"},
		{"only NUL", errors.New("\x00"), "unspecified error"},
		{"NUL removed", errors.New("a\x00b"), "ab"},
		{"invalid UTF-8 replaced", errors.New("a\xffb"), "a�b"},
		{"short kept", fmt.Errorf("wrap: %w", errBoom), "wrap: boom"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := sanitizeError(tc.err); got != tc.want {
				t.Errorf("sanitizeError() = %q, want %q", got, tc.want)
			}
		})
	}
	t.Run("long Thai text truncated on a rune boundary", func(t *testing.T) {
		t.Parallel()
		got := sanitizeError(errors.New(thai))
		if len(got) > maxErrorBytes || len(got) < maxErrorBytes-3 {
			t.Errorf("len = %d, want in [%d, %d]", len(got), maxErrorBytes-3, maxErrorBytes)
		}
		if !utf8.ValidString(got) || !strings.HasPrefix(thai, got) {
			t.Error("truncated text is not a valid UTF-8 prefix of the input")
		}
	})
}
