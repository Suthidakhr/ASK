//go:build integration

package jobs

import (
	"context"
	"errors"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// countingStore wraps the real store and counts every call, so a test can
// prove an idle lane makes no DB call (D-037). It is the Queue's Store and the
// Runner's LaneStore.
type countingStore struct {
	s                                      *store.Store
	total, inserts, finishes, claims, next atomic.Int64
	failRequeue                            bool // RequeueInterruptedJob returns an error instead of writing
}

func (c *countingStore) InsertJob(ctx context.Context, tx store.Tx, j store.NewJob) (int64, bool, error) {
	c.total.Add(1)
	c.inserts.Add(1)
	return c.s.InsertJob(ctx, tx, j)
}

func (c *countingStore) FinishJob(ctx context.Context, u store.JobUpdate) error {
	c.total.Add(1)
	c.finishes.Add(1)
	return c.s.FinishJob(ctx, u)
}

func (c *countingStore) RequeueInterruptedJob(ctx context.Context, id int64, now time.Time) error {
	c.total.Add(1)
	if c.failRequeue {
		return errors.New("countingStore: requeue failed (test)")
	}
	return c.s.RequeueInterruptedJob(ctx, id, now)
}

func (c *countingStore) ClaimJob(ctx context.Context, p store.ClaimParams) (store.Job, bool, error) {
	c.total.Add(1)
	c.claims.Add(1)
	return c.s.ClaimJob(ctx, p)
}

func (c *countingStore) NextJobRunAt(ctx context.Context, lane string) (time.Time, bool, error) {
	c.total.Add(1)
	c.next.Add(1)
	return c.s.NextJobRunAt(ctx, lane)
}

// laneDB is queueDB for worker tests: the system clock (the timer and the
// claim must see time move; DW-3 not needed, D-284) and a goroutine-safe,
// deterministic randN — the first retry backoff is 300 ms.
func laneDB(t *testing.T) (*store.Store, *countingStore, *Queue) {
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
	cs := &countingStore{s: db}
	q, err := NewQueue(cs, clock.System{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	q.randN = func(n int64) int64 { return min(n-1, int64(300*time.Millisecond)) }
	return db, cs, q
}

// waitStatus waits until job id has the given status.
func waitStatus(t *testing.T, db *store.Store, id int64, status string) store.Job {
	t.Helper()
	var row store.Job
	waitFor(t, "job status "+status, func() bool {
		var err error
		row, err = db.GetJob(context.Background(), id)
		return err == nil && row.Status == status
	})
	return row
}

// waitStartDrain waits until every worker has finished its first drain.
func waitStartDrain(t *testing.T, cs *countingStore, workers int64) {
	t.Helper()
	waitFor(t, "the start drain", func() bool { return cs.next.Load() >= workers })
}

// (a) a job enqueued in a committed transaction is run by a worker already waiting.
func TestLaneRunsJobAfterCommit(t *testing.T) {
	db, cs, q := laneDB(t)
	ran := make(chan int64, 1)
	h := func(_ context.Context, j Job) Result {
		ran <- j.ID
		return Done("analysed")
	}
	startLane(t, q, cs, RunnerConfig{Lane: LaneAnalysis, Workers: 2, Handler: h})
	waitStartDrain(t, cs, 2)

	enqueue(t, db, q, AnalyzeArticle("n1", "3", time.Now()))
	select {
	case id := <-ran:
		if id != 1 {
			t.Errorf("handler ran job %d, want 1", id)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the committed job was not run")
	}
	row := waitStatus(t, db, 1, "succeeded")
	if row.LockedAt != nil || row.LockedBy != nil || deref(row.Outcome) != "analysed" || row.Attempts != 0 {
		t.Errorf("row = %+v, want succeeded with the lease cleared", row)
	}
}

// (b) a job enqueued in a rolled-back transaction is never run.
func TestLaneNeverRunsRolledBackJob(t *testing.T) {
	db, cs, q := laneDB(t)
	var mu sync.Mutex
	var keys []string
	ran := make(chan struct{}, 1)
	h := func(_ context.Context, j Job) Result {
		mu.Lock()
		keys = append(keys, j.Key)
		mu.Unlock()
		ran <- struct{}{}
		return Done("analysed")
	}
	startLane(t, q, cs, RunnerConfig{Lane: LaneAnalysis, Workers: 2, Handler: h})
	waitStartDrain(t, cs, 2)

	ctx := context.Background()
	errBoom := errors.New("boom")
	err := db.WithTx(ctx, func(tx store.Tx) error {
		if _, err := q.Enqueue(ctx, tx, AnalyzeArticle("rolled-back", "3", time.Now())); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("WithTx() = %v, want errBoom", err)
	}
	enqueue(t, db, q, AnalyzeArticle("committed", "3", time.Now()))
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the committed job was not run")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(keys) != 1 || keys[0] != NewsPromptKey("committed", "3") {
		t.Errorf("handler saw %v, want only the committed job", keys)
	}
	if n := countJobs(t, db); n != 1 {
		t.Errorf("rows = %d, want 1", n)
	}
}

// (c) a Retry with a future run_at is picked up by the DB-armed timer, with no
// enqueue or notify in between, and not before its run_at.
func TestLaneTimerPicksUpRetry(t *testing.T) {
	db, cs, q := laneDB(t)
	calls := make(chan time.Time, 2)
	h := func(_ context.Context, j Job) Result {
		calls <- time.Now()
		if j.Attempts == 0 {
			return Retry(errors.New("transient"))
		}
		return Done("analysed")
	}
	startLane(t, q, cs, RunnerConfig{Lane: LaneAnalysis, Workers: 2, Handler: h})
	waitStartDrain(t, cs, 2)
	enqueue(t, db, q, AnalyzeArticle("n1", "3", time.Now()))

	var first, second time.Time
	for i, at := range []*time.Time{&first, &second} {
		select {
		case *at = <-calls:
		case <-time.After(5 * time.Second):
			t.Fatalf("handler call %d did not happen", i+1)
		}
	}
	row := waitStatus(t, db, 1, "succeeded")
	// Done keeps run_at, so the row still holds the retry's run_at.
	if second.Before(row.RunAt) {
		t.Errorf("second attempt at %v, before the retry's run_at %v", second, row.RunAt)
	}
	if gap := second.Sub(first); gap < 250*time.Millisecond {
		t.Errorf("second attempt %v after the first, want ≈ 300 ms (the backoff)", gap)
	}
	if row.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", row.Attempts)
	}
	if n := cs.inserts.Load(); n != 1 {
		t.Errorf("inserts = %d, want 1 (nothing enqueued between the attempts)", n)
	}
}

// (d) a job enqueued with a future RunAt runs at that time, with no further enqueue.
func TestLaneTimerRunsFutureJob(t *testing.T) {
	db, cs, q := laneDB(t)
	called := make(chan time.Time, 1)
	h := func(context.Context, Job) Result {
		called <- time.Now()
		return Done("analysed")
	}
	startLane(t, q, cs, RunnerConfig{Lane: LaneAnalysis, Workers: 1, Handler: h})
	waitStartDrain(t, cs, 1)

	spec := AnalyzeArticle("n1", "3", time.Now())
	spec.RunAt = time.Now().Add(300 * time.Millisecond)
	enqueue(t, db, q, spec)
	select {
	case at := <-called:
		if at.Before(spec.RunAt) {
			t.Errorf("ran at %v, before its run_at %v", at, spec.RunAt)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the future job was not run")
	}
	waitStatus(t, db, 1, "succeeded")
	if n := cs.inserts.Load(); n != 1 {
		t.Errorf("inserts = %d, want 1", n)
	}
}

// (e) four workers, 30 due jobs: each runs exactly once.
func TestLaneNoJobRunsTwice(t *testing.T) {
	db, cs, q := laneDB(t)
	const n = 30
	var mu sync.Mutex
	seen := map[int64]int{}
	h := func(_ context.Context, j Job) Result {
		mu.Lock()
		seen[j.ID]++
		mu.Unlock()
		return Done("ingested")
	}
	startLane(t, q, cs, RunnerConfig{Lane: LaneDefault, Workers: 4, Handler: h})
	waitStartDrain(t, cs, 4)

	ctx := context.Background()
	base := time.Now().Add(-time.Hour)
	err := db.WithTx(ctx, func(tx store.Tx) error {
		for i := range n {
			if _, err := q.Enqueue(ctx, tx, IngestNews(base.Add(time.Duration(i)*time.Minute))); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for id := int64(1); id <= n; id++ {
		waitStatus(t, db, id, "succeeded")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != n {
		t.Errorf("handled %d distinct jobs, want %d", len(seen), n)
	}
	for id, c := range seen {
		if c != 1 {
			t.Errorf("job %d handled %d times, want 1", id, c)
		}
	}
}

// (f) with nothing due, a lane makes zero DB calls: after its start drain, and
// again after finishing a job.
func TestLaneIdleMakesNoDBCalls(t *testing.T) {
	db, cs, q := laneDB(t)
	const workers = 2
	lr := startLane(t, q, cs, RunnerConfig{Lane: LaneAnalysis, Workers: workers, Handler: done("analysed")})
	waitStartDrain(t, cs, workers)
	if d := deadlineOf(lr.r.timer); !d.IsZero() {
		t.Errorf("lane timer armed at %v after the start drain, want unarmed (a re-arm would poll)", d)
	}
	assertNoCalls(t, cs, "after the start drain")

	enqueue(t, db, q, AnalyzeArticle("n1", "3", time.Now()))
	waitStatus(t, db, 1, "succeeded")
	// Idle again: every worker re-read the next run after its wake-up drain, no
	// timer is pending, and the counter has stopped moving.
	waitFor(t, "the lane to be idle again", func() bool {
		before := cs.total.Load()
		time.Sleep(50 * time.Millisecond) // stability window of this condition, not a wait for work
		return cs.next.Load() >= 2*workers && deadlineOf(lr.r.timer).IsZero() && cs.total.Load() == before
	})
	assertNoCalls(t, cs, "after finishing a job")
}

func assertNoCalls(t *testing.T, cs *countingStore, when string) {
	t.Helper()
	before := cs.total.Load()
	time.Sleep(500 * time.Millisecond) // asserts an absence: no DB call may happen in this interval
	if after := cs.total.Load(); after != before {
		t.Errorf("%s: %d DB calls while idle, want 0", when, after-before)
	}
}
