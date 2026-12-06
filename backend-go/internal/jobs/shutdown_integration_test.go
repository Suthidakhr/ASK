//go:build integration

package jobs

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// interruptOnShutdown runs one due IngestNews job on a default lane with a
// 200 ms grace and a handler that blocks until its ctx is cancelled, then
// stops claiming and waits for Run to return. It returns the job id (1: laneDB
// recreates the table) and the stop time.
func interruptOnShutdown(t *testing.T, db *store.Store, cs *countingStore, q *Queue) (int64, time.Time) {
	t.Helper()
	started := make(chan struct{})
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-ctx.Done()
		return Retry(ctx.Err())
	}
	lr := startLane(t, q, cs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 200 * time.Millisecond})
	enqueue(t, db, q, IngestNews(time.Now().Add(-time.Minute)))
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("the handler did not start")
	}
	t0 := time.Now()
	lr.cancel()
	lr.waitDone(t)
	return 1, t0
}

// runToSuccess starts a new lane with a Done handler and waits until job id succeeds.
func runToSuccess(t *testing.T, db *store.Store, cs *countingStore, q *Queue, id int64) store.Job {
	t.Helper()
	startLane(t, q, cs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ingested")})
	return waitStatus(t, db, id, "succeeded")
}

// AC 9 (i): SIGTERM with a running job → after the grace the row is queued,
// run_at = the interrupt time, attempts unchanged, outcome interrupted.
func TestShutdownRequeuesInterruptedJob(t *testing.T) {
	db, cs, q := laneDB(t)
	id, t0 := interruptOnShutdown(t, db, cs, q)

	row, err := db.GetJob(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	lo := t0.Add(150 * time.Millisecond).Truncate(time.Microsecond)
	if row.Status != "queued" || row.Attempts != 0 || deref(row.Outcome) != "interrupted" || row.LockedBy != nil || row.LockedAt != nil || row.FinishedAt != nil {
		t.Errorf("row = %+v, want queued, attempts 0, outcome interrupted, no lease", row)
	}
	if row.RunAt.Before(lo) || row.RunAt.After(time.Now()) {
		t.Errorf("run_at = %v, want within [%v, now] (the interrupt time)", row.RunAt, lo)
	}

	got := runToSuccess(t, db, cs, q, id)
	if got.Attempts != 0 || deref(got.Outcome) != "ingested" {
		t.Errorf("after the re-run: %+v, want succeeded with attempts 0", got)
	}
}

// AC 9 (ii): the interrupted write fails → the row stays running → the next
// boot's Recover re-queues it (counting the attempt) and a new lane runs it.
func TestShutdownInterruptWriteFailureIsRecoveredAtBoot(t *testing.T) {
	db, cs, q := laneDB(t)
	cs.failRequeue = true
	id, _ := interruptOnShutdown(t, db, cs, q)
	cs.failRequeue = false // Run has returned: no goroutine reads it any more

	row, err := db.GetJob(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "running" || row.LockedBy == nil || *row.LockedBy != "default-1" {
		t.Fatalf("row = %+v, want still running, locked by default-1", row)
	}

	logs := &syncBuffer{}
	ctx := logx.NewContext(context.Background(), logx.New(logs, slog.LevelDebug))
	n, err := q.Recover(ctx, db)
	if err != nil || n != 1 {
		t.Fatalf("Recover() = %d, %v; want 1, nil", n, err)
	}
	row, err = db.GetJob(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "queued" || row.Attempts != 1 || deref(row.LastError) != "jobs: the process stopped while this job was running (boot recovery)" {
		t.Errorf("recovered row = %+v, want queued, attempts 1, the recovery error", row)
	}
	if l := findLines(logs.lines(t), "job recovered"); len(l) != 1 || l[0]["level"] != "WARN" || l[0][logx.KeyJobID] != float64(id) {
		t.Errorf("job recovered lines = %v", l)
	}

	if got := runToSuccess(t, db, cs, q, id); got.Attempts != 1 {
		t.Errorf("after the re-run: attempts %d, want 1", got.Attempts)
	}
}

// Architecture "boot with a stale running job recovers it": even a lease
// taken a moment ago is the previous process's (one instance).
func TestBootRecoveryThenLaneRunsJob(t *testing.T) {
	db, cs, q := laneDB(t)
	ctx := logx.NewContext(context.Background(), logx.New(&syncBuffer{}, slog.LevelDebug))
	enqueue(t, db, q, IngestNews(time.Now().Add(-time.Minute)))
	if err := db.MarkJobRunningForTest(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if n, err := q.Recover(ctx, db); err != nil || n != 1 {
		t.Fatalf("Recover() = %d, %v; want 1, nil", n, err)
	}
	if got := runToSuccess(t, db, cs, q, 1); got.Attempts != 1 {
		t.Errorf("attempts = %d, want 1 (the lost run counted)", got.Attempts)
	}
}
