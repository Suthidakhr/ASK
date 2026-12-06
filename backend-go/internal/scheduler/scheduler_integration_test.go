//go:build integration

package scheduler

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// schedDB resets the shared test database, migrates it, and returns a store
// and a queue on it (D-099: no t.Parallel, one package at a time).
func schedDB(t *testing.T) (*store.Store, *jobs.Queue) {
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
	return db, newQueue(t, db)
}

func newQueue(t *testing.T, db *store.Store) *jobs.Queue {
	t.Helper()
	q, err := jobs.NewQueue(db, clock.System{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	return q
}

// countingStore delegates to the real store, counts the scheduler's calls
// (each one is a DB access) and can fail UpsertScheduleRun.
type countingStore struct {
	*store.Store
	mu         sync.Mutex
	calls      int
	failUpsert bool
}

var errUpsert = errors.New("injected upsert failure")

func (c *countingStore) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.calls
}

func (c *countingStore) setFailUpsert(v bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.failUpsert = v
}

func (c *countingStore) ListScheduleRuns(ctx context.Context) ([]store.ScheduleRun, error) {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return c.Store.ListScheduleRuns(ctx)
}

func (c *countingStore) WithTx(ctx context.Context, fn func(tx store.Tx) error) error {
	c.mu.Lock()
	c.calls++
	c.mu.Unlock()
	return c.Store.WithTx(ctx, fn)
}

func (c *countingStore) UpsertScheduleRun(ctx context.Context, tx store.Tx, name string, slot, now time.Time) error {
	c.mu.Lock()
	c.calls++
	fail := c.failUpsert
	c.mu.Unlock()
	if fail {
		return errUpsert
	}
	return c.Store.UpsertScheduleRun(ctx, tx, name, slot, now)
}

func newIntegrationScheduler(t *testing.T, s Store, q Enqueuer, clk clock.Clock) *Scheduler {
	t.Helper()
	sched, err := New(s, q, clk, false)
	if err != nil {
		t.Fatal(err)
	}
	if err := sched.Register(marketEntry(t)); err != nil {
		t.Fatal(err)
	}
	return sched
}

func countJobs(t *testing.T, db *store.Store) int {
	t.Helper()
	n, err := db.CountJobsForTest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func scheduleRuns(t *testing.T, db *store.Store) []store.ScheduleRun {
	t.Helper()
	runs, err := db.ListScheduleRuns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

// Epic AC: a restart within the same slot does not enqueue twice.
func TestRestartWithinTheSameSlotDoesNotEnqueueTwice(t *testing.T) {
	db, q := schedDB(t)
	ctx, _ := logCtx()
	a := newIntegrationScheduler(t, db, q, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)))
	load(ctx, t, a)
	dueCheck(ctx, t, a, 1)
	if n := countJobs(t, db); n != 1 {
		t.Fatalf("jobs = %d, want 1", n)
	}
	slot, at := utc(t, "2026-06-22T03:00:00Z"), utc(t, "2026-06-22T03:05:00Z")
	want := []store.ScheduleRun{{Name: "ingest_news_market", LastSlot: slot, LastEnqueuedAt: at}}
	if diff := cmp.Diff(want, scheduleRuns(t, db)); diff != "" {
		t.Fatalf("schedule_runs (-want +got):\n%s", diff)
	}
	job, err := db.GetJob(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if !job.RunAt.Equal(slot) || job.IdempotencyKey != "slot:2026-06-22T03:00:00Z" {
		t.Errorf("job run_at %s key %s, want the slot %s", job.RunAt, job.IdempotencyKey, slot)
	}

	// "Restart": a new queue and scheduler on the same database, 15 min later.
	cs := &countingStore{Store: db}
	b := newIntegrationScheduler(t, cs, newQueue(t, db), clock.NewSettable(bkk(2026, 6, 22, 10, 20, 0)))
	load(ctx, t, b)
	dueCheck(ctx, t, b, 0)
	if n := countJobs(t, db); n != 1 {
		t.Errorf("jobs after restart = %d, want still 1", n)
	}
	if diff := cmp.Diff(want, scheduleRuns(t, db)); diff != "" {
		t.Errorf("schedule_runs after restart (-want +got):\n%s", diff)
	}
	if cs.count() != 1 {
		t.Errorf("DB calls after restart = %d, want 1 (the boot list only)", cs.count())
	}
}

func TestSlotJobAndScheduleRunCommitTogether(t *testing.T) {
	db, q := schedDB(t)
	ctx, _ := logCtx()
	cs := &countingStore{Store: db, failUpsert: true}
	s := newIntegrationScheduler(t, cs, q, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)))
	load(ctx, t, s)
	if n, err := s.DueCheck(ctx); n != 0 || !errors.Is(err, errUpsert) {
		t.Fatalf("DueCheck() = (%d, %v), want (0, injected upsert failure)", n, err)
	}
	if n, runs := countJobs(t, db), scheduleRuns(t, db); n != 0 || len(runs) != 0 {
		t.Fatalf("jobs = %d, schedule_runs = %v; want the job rolled back with the row", n, runs)
	}
	cs.setFailUpsert(false)
	dueCheck(ctx, t, s, 1)
	if n, runs := countJobs(t, db), scheduleRuns(t, db); n != 1 || len(runs) != 1 {
		t.Errorf("jobs = %d, schedule_runs = %v; want 1 and 1 after the retry", n, runs)
	}
}

func TestMissingScheduleRunCollapsesOnTheJobKey(t *testing.T) {
	db, q := schedDB(t)
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0))
	a := newIntegrationScheduler(t, db, q, clk)
	load(ctx, t, a)
	dueCheck(ctx, t, a, 1)
	if err := db.DeleteScheduleRunsForTest(context.Background()); err != nil {
		t.Fatal(err)
	}
	b := newIntegrationScheduler(t, db, q, clk)
	load(ctx, t, b)
	dueCheck(ctx, t, b, 0)
	if n := countJobs(t, db); n != 1 {
		t.Errorf("jobs = %d, want still 1", n)
	}
	if runs := scheduleRuns(t, db); len(runs) != 1 || !runs[0].LastSlot.Equal(utc(t, "2026-06-22T03:00:00Z")) {
		t.Errorf("schedule_runs = %v, want the row restored at 03:00Z", runs)
	}
	if d := linesWith(t, buf, "schedule slot duplicate"); len(d) != 1 {
		t.Errorf("schedule slot duplicate lines = %v, want 1", d)
	}
}

func TestLaneNotifiedOnlyAfterCommit(t *testing.T) {
	db, q := schedDB(t)
	ctx, _ := logCtx()

	cs := &countingStore{Store: db, failUpsert: true}
	failing := newIntegrationScheduler(t, cs, q, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)))
	load(ctx, t, failing)
	ch := q.Notified(jobs.LaneDefault)
	if _, err := failing.DueCheck(ctx); err == nil {
		t.Fatal("DueCheck() = nil error, want the injected upsert failure")
	}
	select {
	case <-ch:
		t.Fatal("lane notified although the transaction rolled back")
	case <-time.After(200 * time.Millisecond):
	}

	ok := newIntegrationScheduler(t, db, q, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)))
	load(ctx, t, ok)
	ch = q.Notified(jobs.LaneDefault)
	dueCheck(ctx, t, ok, 1)
	select {
	case <-ch:
	default:
		t.Fatal("lane not notified after COMMIT")
	}
}
