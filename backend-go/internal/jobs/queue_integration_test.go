//go:build integration

package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"math/rand/v2"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

var integrationNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

// queueDB resets the schema, applies the real migrations and returns the store
// with a Queue on a fixed clock. Integration tests share one database, so they
// never run in parallel (D-099).
func queueDB(t *testing.T) (*store.Store, *Queue) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test-integration` (see README)")
	}
	ctx := context.Background()
	if err := store.DropAppTablesForTest(ctx, url); err != nil {
		t.Fatal(err)
	}
	m, err := store.NewMigrator(url)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	_ = m.Close()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	q, err := NewQueue(db, clock.Fixed{T: integrationNow}, 50)
	if err != nil {
		t.Fatal(err)
	}
	// A *rand.Rand is not goroutine-safe; Finish is only called from the test goroutine.
	q.randN = rand.New(rand.NewPCG(1, 2)).Int64N //nolint:gosec // G404: seeded test jitter, not a secret
	return db, q
}

func enqueue(t *testing.T, db *store.Store, q *Queue, spec Spec) bool {
	t.Helper()
	ctx := context.Background()
	var inserted bool
	err := db.WithTx(ctx, func(tx store.Tx) error {
		var err error
		inserted, err = q.Enqueue(ctx, tx, spec)
		return err
	})
	if err != nil {
		t.Fatalf("Enqueue(%s) = %v", spec.Key, err)
	}
	return inserted
}

func countJobs(t *testing.T, db *store.Store) int {
	t.Helper()
	n, err := db.CountJobsForTest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func samePayload(t *testing.T, got []byte, want string) {
	t.Helper()
	// jsonb reorders keys and adds spaces: compare decoded values, never bytes.
	var g, w any
	if err := json.Unmarshal(got, &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(w, g); diff != "" {
		t.Errorf("payload mismatch (-want +got):\n%s", diff)
	}
}

// (b) failure mode first: a rollback leaves no row and wakes no worker.
func TestEnqueueRollbackLeavesNoRowAndNoNotify(t *testing.T) {
	db, q := queueDB(t)
	ctx := context.Background()
	ch := q.Notified(LaneAnalysis)
	errBoom := errors.New("boom")
	err := db.WithTx(ctx, func(tx store.Tx) error {
		if _, err := q.Enqueue(ctx, tx, AnalyzeArticle("n1", "3", integrationNow)); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("WithTx() = %v, want errBoom", err)
	}
	if n := countJobs(t, db); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
	if isClosed(ch) {
		t.Error("lane notified although the transaction rolled back")
	}
}

func TestEnqueueUnknownKindRollsBack(t *testing.T) {
	db, q := queueDB(t)
	ctx := context.Background()
	err := db.WithTx(ctx, func(tx store.Tx) error {
		if _, err := q.Enqueue(ctx, tx, AnalyzeArticle("n1", "3", integrationNow)); err != nil {
			return err
		}
		_, err := q.Enqueue(ctx, tx, Spec{Kind: "no_such_kind", Key: "k", Payload: map[string]any{"v": 1}, MaxAttempts: 1})
		return err
	})
	if err == nil {
		t.Fatal("WithTx() = nil, want the unknown-kind error")
	}
	if n := countJobs(t, db); n != 0 {
		t.Errorf("rows = %d, want 0 (the whole transaction rolled back)", n)
	}
}

// (a) commit: the row is written as specified and the lane is notified only after COMMIT.
func TestEnqueueCommitWritesRowThenNotifies(t *testing.T) {
	db, q := queueDB(t)
	ctx := logx.WithRequestID(context.Background(), "req-1")
	pub := time.Date(2026, 6, 22, 1, 15, 0, 0, time.UTC)
	analysis, def := q.Notified(LaneAnalysis), q.Notified(LaneDefault)

	var inserted bool
	err := db.WithTx(ctx, func(tx store.Tx) error {
		var err error
		inserted, err = q.Enqueue(ctx, tx, AnalyzeArticle("n1", "3", pub))
		if isClosed(analysis) {
			t.Error("lane notified before COMMIT")
		}
		return err
	})
	if err != nil || !inserted {
		t.Fatalf("Enqueue = %v, %v; want true, nil", inserted, err)
	}
	if !isClosed(analysis) {
		t.Error("analysis lane not notified after COMMIT")
	}
	if isClosed(def) {
		t.Error("default lane notified for an analysis job")
	}

	got, err := db.GetJob(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	samePayload(t, got.Payload, `{"v":1,"news_id":"n1"}`)
	got.Payload = nil
	reqID := "req-1"
	want := store.Job{
		ID: 1, Kind: "analyze_article", Lane: "analysis", IdempotencyKey: "news:n1:prompt:3", Status: "queued",
		Attempts: 0, MaxAttempts: 5, Deferrals: 0,
		RunAt: integrationNow, SortAt: pub, CreatedAt: integrationNow, UpdatedAt: integrationNow,
		RequestID: &reqID,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("row mismatch (-want +got):\n%s", diff)
	}
}

// (c) a duplicate, in a later or the same transaction, writes nothing and notifies nobody.
func TestEnqueueDuplicateIsANoOp(t *testing.T) {
	db, q := queueDB(t)
	ctx := context.Background()
	if !enqueue(t, db, q, AnalyzeArticle("n1", "3", integrationNow)) {
		t.Fatal("first Enqueue inserted = false")
	}

	ch := q.Notified(LaneAnalysis)
	dup := AnalyzeArticle("n1", "3", integrationNow)
	dup.Payload = AnalyzeArticlePayload{V: 1, NewsID: "other"}
	if enqueue(t, db, q, dup) {
		t.Error("duplicate in a later transaction inserted = true")
	}
	if isClosed(ch) {
		t.Error("lane notified for a duplicate")
	}
	got, err := db.GetJob(ctx, 1)
	if err != nil {
		t.Fatal(err)
	}
	samePayload(t, got.Payload, `{"v":1,"news_id":"n1"}`)

	var first, second bool
	err = db.WithTx(ctx, func(tx store.Tx) error {
		var err error
		if first, err = q.Enqueue(ctx, tx, IngestNews(integrationNow)); err != nil {
			return err
		}
		second, err = q.Enqueue(ctx, tx, IngestNews(integrationNow))
		return err
	})
	if err != nil || !first || second {
		t.Errorf("same-tx Enqueue = %v, %v, %v; want true, false, nil", first, second, err)
	}
	if n := countJobs(t, db); n != 2 {
		t.Errorf("rows = %d, want 2", n)
	}
}

// (d) the key is unique per kind; no request id in ctx → NULL.
func TestEnqueueSameKeyDifferentKind(t *testing.T) {
	db, q := queueDB(t)
	ctx := context.Background()
	if !enqueue(t, db, q, DailyBrief(integrationNow)) || !enqueue(t, db, q, ClusterThemes(integrationNow)) {
		t.Fatal("same key under two kinds: want both inserted")
	}
	for id := int64(1); id <= 2; id++ {
		got, err := db.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got.IdempotencyKey != "date:2026-06-22" || got.RequestID != nil {
			t.Errorf("job %d: key %q, request_id %v; want date:2026-06-22, NULL", id, got.IdempotencyKey, got.RequestID)
		}
	}
}

// (e) two concurrent transactions with the same kind + key: one row, no error.
func TestEnqueueConcurrentDuplicates(t *testing.T) {
	db, q := queueDB(t)
	ctx := context.Background()
	start := make(chan struct{})
	var wg sync.WaitGroup
	results := make([]bool, 2)
	errs := make([]error, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errs[i] = db.WithTx(ctx, func(tx store.Tx) error {
				var err error
				results[i], err = q.Enqueue(ctx, tx, IngestNews(integrationNow))
				return err
			})
		}()
	}
	close(start)
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("goroutine %d: %v", i, err)
		}
	}
	if results[0] == results[1] {
		t.Errorf("inserted = %v, want exactly one true", results)
	}
	if n := countJobs(t, db); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

// (f) Finish round trip: the row equals the Transition for every result kind.
func TestFinishRoundTrip(t *testing.T) {
	until := integrationNow.Add(2 * time.Hour)
	tests := []struct {
		name      string
		deferrals int
		result    Result
		want      Status
	}{
		{"done", 0, Done("analysed"), StatusSucceeded},
		{"retry", 0, Retry(errors.New("boom")), StatusQueued},
		{"retry with", 0, RetryWith(errors.New("max_tokens"), map[string]any{"retry_with_more_tokens": true}), StatusQueued},
		{"defer", 0, Defer(until, "deferred_overloaded"), StatusQueued},
		{"permanent", 0, Permanent(errors.New("refused")), StatusDead},
		{"50th deferral", 49, Defer(until, "deferred_overloaded"), StatusDead},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			db, q := queueDB(t)
			ctx := context.Background()
			enqueue(t, db, q, AnalyzeArticle("n1", "3", integrationNow))
			if tc.deferrals > 0 {
				// Test setup: give the row a deferral history, as 49 earlier Finish calls would.
				for range tc.deferrals {
					if err := db.MarkJobRunningForTest(ctx, 1); err != nil {
						t.Fatal(err)
					}
					if _, err := q.Finish(ctx, mustJob(t, db), Defer(until, "deferred_overloaded")); err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := db.MarkJobRunningForTest(ctx, 1); err != nil {
				t.Fatal(err)
			}
			tr, err := q.Finish(ctx, mustJob(t, db), tc.result)
			if err != nil {
				t.Fatalf("Finish() = %v", err)
			}
			if tr.Status != tc.want {
				t.Errorf("status = %s, want %s", tr.Status, tc.want)
			}
			row, err := db.GetJob(ctx, 1)
			if err != nil {
				t.Fatal(err)
			}
			samePayload(t, row.Payload, string(tr.Payload))
			if row.Status != string(tr.Status) || row.Attempts != tr.Attempts || row.Deferrals != tr.Deferrals ||
				!row.RunAt.Equal(tr.RunAt.Truncate(time.Microsecond)) || !row.UpdatedAt.Equal(integrationNow) ||
				row.LockedAt != nil || row.LockedBy != nil {
				t.Errorf("row %+v does not match transition %+v", row, tr)
			}
			if got, want := deref(row.Outcome), tr.Outcome; got != want {
				t.Errorf("outcome = %q, want %q", got, want)
			}
			if got, want := deref(row.LastError), tr.LastError; got != want {
				t.Errorf("last_error = %q, want %q", got, want)
			}
			if (row.FinishedAt == nil) != tr.FinishedAt.IsZero() || (row.FinishedAt != nil && !row.FinishedAt.Equal(tr.FinishedAt)) {
				t.Errorf("finished_at = %v, want %v", row.FinishedAt, tr.FinishedAt)
			}

			// The row is no longer running: a second Finish is refused.
			if _, err := q.Finish(ctx, mustJob(t, db), Done("analysed")); err == nil {
				t.Error("second Finish() = nil, want an error (job not running)")
			}
		})
	}
}

func mustJob(t *testing.T, db *store.Store) Job {
	t.Helper()
	row, err := db.GetJob(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	j, err := JobFromRow(row)
	if err != nil {
		t.Fatal(err)
	}
	return j
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
