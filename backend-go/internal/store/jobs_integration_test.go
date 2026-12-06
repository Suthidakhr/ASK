//go:build integration

package store

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

var jobsNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

func testNewJob(key string) NewJob {
	return NewJob{
		Kind: "ingest_news", Lane: "default", IdempotencyKey: key,
		Payload: []byte(`{"v":1,"slot":"2026-06-22T02:30:00Z"}`), MaxAttempts: 3,
		RunAt: jobsNow, SortAt: jobsNow, Now: jobsNow,
	}
}

func insertTestJob(t *testing.T, s *Store, j NewJob) int64 {
	t.Helper()
	var id int64
	err := s.WithTx(context.Background(), func(tx Tx) error {
		var inserted bool
		var err error
		id, inserted, err = s.InsertJob(context.Background(), tx, j)
		if err == nil && !inserted {
			t.Errorf("InsertJob(%s) inserted = false", j.IdempotencyKey)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestJobsPartialIndexes(t *testing.T) {
	s := migratedStore(t)
	tests := []struct{ name, want string }{
		{"idx_jobs_lane_run_at", "(lane, run_at) WHERE (status = 'queued'::text)"},
		{"idx_jobs_lane_sort_at", "(lane, sort_at DESC) WHERE (status = 'queued'::text)"},
	}
	for _, tc := range tests {
		var def string
		if err := s.pool.QueryRow(context.Background(), `SELECT indexdef FROM pg_indexes WHERE indexname = $1`, tc.name).Scan(&def); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if !strings.HasSuffix(def, tc.want) {
			t.Errorf("%s = %q, want suffix %q", tc.name, def, tc.want)
		}
	}
}

func TestJobsCheckConstraints(t *testing.T) {
	s := migratedStore(t)
	id := insertTestJob(t, s, testNewJob("slot:a"))
	tests := []struct{ name, sql string }{
		{"unknown status", `UPDATE jobs SET status = 'done' WHERE id = $1`},
		{"unknown lane", `UPDATE jobs SET lane = 'x' WHERE id = $1`},
		{"negative attempts", `UPDATE jobs SET attempts = -1 WHERE id = $1`},
		{"attempts above max", `UPDATE jobs SET attempts = max_attempts + 1 WHERE id = $1`},
		{"payload not an object", `UPDATE jobs SET payload = '[]' WHERE id = $1`},
		{"max attempts 0", `UPDATE jobs SET max_attempts = 0 WHERE id = $1`},
		{"negative deferrals", `UPDATE jobs SET deferrals = -1 WHERE id = $1`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.pool.Exec(context.Background(), tc.sql, id)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
				t.Errorf("err = %v, want a check violation (23514)", err)
			}
		})
	}
}

func TestInsertJobDuplicateKeepsTxUsable(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	first := insertTestJob(t, s, testNewJob("slot:a"))

	err := s.WithTx(ctx, func(tx Tx) error {
		id, inserted, err := s.InsertJob(ctx, tx, testNewJob("slot:a"))
		if err != nil || inserted || id != 0 {
			t.Errorf("duplicate InsertJob() = %d, %v, %v; want 0, false, nil", id, inserted, err)
		}
		// The transaction is not aborted: a second statement in it succeeds.
		_, inserted, err = s.InsertJob(ctx, tx, testNewJob("slot:b"))
		if err != nil || !inserted {
			t.Errorf("InsertJob after duplicate = %v, %v; want true, nil", inserted, err)
		}
		return err
	})
	if err != nil {
		t.Fatalf("WithTx() = %v", err)
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 2 {
		t.Errorf("rows = %d, want 2", n)
	}
	if _, err := s.GetJob(ctx, first); err != nil {
		t.Errorf("GetJob(first) = %v", err)
	}
}

func TestInsertJobOtherConstraintStillErrors(t *testing.T) {
	s := migratedStore(t)
	j := testNewJob("slot:a")
	j.Lane = "x"
	err := s.WithTx(context.Background(), func(tx Tx) error {
		_, _, err := s.InsertJob(context.Background(), tx, j)
		return err
	})
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "23514" {
		t.Errorf("err = %v, want a check violation (23514), not a silent no-op", err)
	}
}

func TestFinishJobOnlyChangesARunningJob(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	id := insertTestJob(t, s, testNewJob("slot:a"))
	before, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	err = s.FinishJob(ctx, JobUpdate{ID: id, Status: "succeeded", RunAt: jobsNow, Payload: before.Payload, FinishedAt: jobsNow, Now: jobsNow.Add(time.Minute)})
	if !errors.Is(err, domain.ErrConflict) {
		t.Errorf("FinishJob(queued job) = %v, want ErrConflict", err)
	}
	after, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != "queued" || !after.UpdatedAt.Equal(before.UpdatedAt) || after.FinishedAt != nil {
		t.Errorf("row changed: %+v", after)
	}
	if err := s.FinishJob(ctx, JobUpdate{ID: 999999, Status: "succeeded", RunAt: jobsNow, Payload: before.Payload, Now: jobsNow}); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("FinishJob(unknown id) = %v, want ErrConflict", err)
	}
}

func TestFinishJobKeepsStoredErrorWhenNoneGiven(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	id := insertTestJob(t, s, testNewJob("slot:a"))
	payload := []byte(`{"v":1,"slot":"2026-06-22T02:30:00Z"}`)

	if err := s.MarkJobRunningForTest(ctx, id); err != nil {
		t.Fatal(err)
	}
	retryAt := jobsNow.Add(time.Minute)
	if err := s.FinishJob(ctx, JobUpdate{ID: id, Status: "queued", Attempts: 1, RunAt: retryAt, Payload: payload, LastError: "boom", Now: jobsNow}); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkJobRunningForTest(ctx, id); err != nil {
		t.Fatal(err)
	}
	if err := s.FinishJob(ctx, JobUpdate{ID: id, Status: "succeeded", Attempts: 1, RunAt: retryAt, Payload: payload, Outcome: "ingested", FinishedAt: jobsNow, Now: jobsNow}); err != nil {
		t.Fatal(err)
	}
	got, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if got.LastError == nil || *got.LastError != "boom" {
		t.Errorf("last_error = %v, want the stored \"boom\"", got.LastError)
	}
	if got.Status != "succeeded" || got.Outcome == nil || *got.Outcome != "ingested" || got.LockedAt != nil || got.LockedBy != nil {
		t.Errorf("row = %+v", got)
	}
}

func TestGetJobUnknown(t *testing.T) {
	s := migratedStore(t)
	if _, err := s.GetJob(context.Background(), 42); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("GetJob(unknown) = %v, want ErrNotFound", err)
	}
}

// analysisJob is a queued analysis-lane row with the given run_at and sort_at.
func analysisJob(key string, runAt, sortAt time.Time) NewJob {
	return NewJob{
		Kind: "analyze_article", Lane: "analysis", IdempotencyKey: key,
		Payload: []byte(`{"v":1,"news_id":"n1"}`), MaxAttempts: 5,
		RunAt: runAt, SortAt: sortAt, Now: jobsNow,
	}
}

func defaultJob(key string, runAt time.Time) NewJob {
	j := testNewJob(key)
	j.RunAt, j.SortAt = runAt, runAt
	return j
}

func claimIDs(t *testing.T, s *Store, p ClaimParams, n int) []int64 {
	t.Helper()
	var ids []int64
	for range n {
		job, claimed, err := s.ClaimJob(context.Background(), p)
		if err != nil || !claimed {
			t.Fatalf("ClaimJob() = %v, %v, want a job", claimed, err)
		}
		ids = append(ids, job.ID)
	}
	if _, claimed, err := s.ClaimJob(context.Background(), p); err != nil || claimed {
		t.Fatalf("ClaimJob() after %d claims = %v, %v, want nothing", n, claimed, err)
	}
	return ids
}

func TestClaimJobOrder(t *testing.T) {
	t.Run("default lane: oldest run_at first, then lower id", func(t *testing.T) {
		s := migratedStore(t)
		a := insertTestJob(t, s, defaultJob("a", jobsNow.Add(-3*time.Minute)))
		b := insertTestJob(t, s, defaultJob("b", jobsNow.Add(-1*time.Minute)))
		c := insertTestJob(t, s, defaultJob("c", jobsNow.Add(-2*time.Minute)))
		d := insertTestJob(t, s, defaultJob("d", jobsNow.Add(-2*time.Minute)))
		got := claimIDs(t, s, ClaimParams{Lane: "default", Worker: "default-1", Order: ClaimByRunAt, Now: jobsNow}, 4)
		if want := []int64{a, c, d, b}; !slices.Equal(got, want) {
			t.Errorf("claim order = %v, want %v", got, want)
		}
	})
	t.Run("analysis lane: newest sort_at first, then lower id", func(t *testing.T) {
		s := migratedStore(t)
		due := jobsNow.Add(-time.Hour)
		s1 := insertTestJob(t, s, analysisJob("s1", due, jobsNow.Add(-3*time.Hour)))
		s3 := insertTestJob(t, s, analysisJob("s3", due, jobsNow.Add(-time.Hour)))
		s2 := insertTestJob(t, s, analysisJob("s2", due, jobsNow.Add(-2*time.Hour)))
		s3b := insertTestJob(t, s, analysisJob("s3b", due, jobsNow.Add(-time.Hour)))
		got := claimIDs(t, s, ClaimParams{Lane: "analysis", Worker: "analysis-1", Order: ClaimBySortAtDesc, Now: jobsNow}, 4)
		if want := []int64{s3, s3b, s2, s1}; !slices.Equal(got, want) {
			t.Errorf("claim order = %v, want %v", got, want)
		}
	})
}

func TestClaimJobUnknownOrder(t *testing.T) {
	s := migratedStore(t)
	if _, _, err := s.ClaimJob(context.Background(), ClaimParams{Lane: "default", Worker: "w", Now: jobsNow}); err == nil {
		t.Error("ClaimJob(order 0) error = nil, want an error")
	}
}

func TestClaimJobSkipsNotDueOtherLaneAndNonQueued(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	insertTestJob(t, s, defaultJob("future", jobsNow.Add(time.Second)))
	insertTestJob(t, s, analysisJob("other-lane", jobsNow.Add(-time.Hour), jobsNow))
	running := insertTestJob(t, s, defaultJob("running", jobsNow.Add(-time.Hour)))
	if err := s.MarkJobRunningForTest(ctx, running); err != nil {
		t.Fatal(err)
	}
	for _, order := range []ClaimOrder{ClaimByRunAt, ClaimBySortAtDesc} {
		job, claimed, err := s.ClaimJob(ctx, ClaimParams{Lane: "default", Worker: "default-1", Order: order, Now: jobsNow})
		if err != nil || claimed {
			t.Errorf("ClaimJob(order %d) = %+v, %v, %v; want nothing", order, job, claimed, err)
		}
	}
}

func TestClaimJobWritesLease(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	runAt := jobsNow.Add(-time.Minute)
	id := insertTestJob(t, s, defaultJob("a", runAt))
	before, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	claimAt := jobsNow.Add(5 * time.Second)
	got, claimed, err := s.ClaimJob(ctx, ClaimParams{Lane: "default", Worker: "default-2", Order: ClaimByRunAt, Now: claimAt})
	if err != nil || !claimed {
		t.Fatalf("ClaimJob() = %v, %v", claimed, err)
	}
	row, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(row, got); diff != "" {
		t.Errorf("returned job differs from the stored row (-row +returned):\n%s", diff)
	}
	if row.Status != "running" || row.LockedAt == nil || !row.LockedAt.Equal(claimAt) ||
		row.LockedBy == nil || *row.LockedBy != "default-2" || !row.UpdatedAt.Equal(claimAt) {
		t.Errorf("lease not written: %+v", row)
	}
	if row.Attempts != before.Attempts || row.Deferrals != before.Deferrals || !row.RunAt.Equal(before.RunAt) ||
		string(row.Payload) != string(before.Payload) || !row.CreatedAt.Equal(before.CreatedAt) {
		t.Errorf("claim changed more than the lease: before %+v, after %+v", before, row)
	}
}

func TestClaimJobSkipsLockedRow(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	id := insertTestJob(t, s, defaultJob("a", jobsNow.Add(-time.Minute)))
	unlock, err := s.LockJobForTest(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	p := ClaimParams{Lane: "default", Worker: "default-1", Order: ClaimByRunAt, Now: jobsNow}
	// Without SKIP LOCKED the claim would block on the row lock until this deadline.
	cctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	_, claimed, err := s.ClaimJob(cctx, p)
	cancel()
	if err != nil || claimed {
		unlock()
		t.Fatalf("ClaimJob() with the row locked = %v, %v; want (false, nil)", claimed, err)
	}
	unlock()
	job, claimed, err := s.ClaimJob(ctx, p)
	if err != nil || !claimed || job.ID != id {
		t.Errorf("ClaimJob() after unlock = %d, %v, %v; want job %d", job.ID, claimed, err, id)
	}
}

func TestClaimJobConcurrent(t *testing.T) {
	s := migratedStore(t)
	insertTestJob(t, s, defaultJob("a", jobsNow.Add(-time.Minute)))
	const n = 8
	var (
		start sync.WaitGroup
		done  sync.WaitGroup
		wins  atomic.Int64
		errs  = make(chan error, n)
	)
	start.Add(1)
	for i := range n {
		done.Add(1)
		go func() {
			defer done.Done()
			start.Wait() // a start barrier: every claim is sent at about the same moment
			_, claimed, err := s.ClaimJob(context.Background(), ClaimParams{
				Lane: "default", Worker: fmt.Sprintf("default-%d", i+1), Order: ClaimByRunAt, Now: jobsNow,
			})
			if err != nil {
				errs <- err
			}
			if claimed {
				wins.Add(1)
			}
		}()
	}
	start.Done()
	done.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("ClaimJob() error = %v", err)
	}
	if got := wins.Load(); got != 1 {
		t.Errorf("claims won = %d, want exactly 1", got)
	}
}

func TestNextJobRunAt(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if _, ok, err := s.NextJobRunAt(ctx, "default"); err != nil || ok {
		t.Fatalf("NextJobRunAt(empty) = %v, %v; want ok false", ok, err)
	}
	bkk := time.FixedZone("ICT", 7*3600)
	want := jobsNow.Add(-2 * time.Minute).In(bkk) // a non-UTC instant: the result must come back in UTC
	insertTestJob(t, s, defaultJob("later", jobsNow.Add(time.Hour)))
	insertTestJob(t, s, defaultJob("min", want))
	running := insertTestJob(t, s, defaultJob("running", jobsNow.Add(-time.Hour)))
	if err := s.MarkJobRunningForTest(ctx, running); err != nil {
		t.Fatal(err)
	}
	insertTestJob(t, s, analysisJob("other-lane", jobsNow.Add(-3*time.Hour), jobsNow))
	got, ok, err := s.NextJobRunAt(ctx, "default")
	if err != nil || !ok {
		t.Fatalf("NextJobRunAt() = %v, %v", ok, err)
	}
	if !got.Equal(want) || got.Location() != time.UTC {
		t.Errorf("NextJobRunAt() = %v, want %v in UTC", got, want)
	}
}

const recoveryError = "jobs: the process stopped while this job was running (boot recovery)"

// jobInState inserts a job and moves it to status with the given attempts
// and deferrals through the real write paths (claim stand-in + FinishJob).
func jobInState(t *testing.T, s *Store, key, status string, attempts, deferrals int, lastError string) int64 {
	t.Helper()
	ctx := context.Background()
	id := insertTestJob(t, s, testNewJob(key))
	if status == "queued" && attempts == 0 && deferrals == 0 && lastError == "" {
		return id
	}
	if err := s.MarkJobRunningForTest(ctx, id); err != nil {
		t.Fatal(err)
	}
	u := JobUpdate{ID: id, Status: "queued", Attempts: attempts, Deferrals: deferrals, RunAt: jobsNow, Payload: []byte(`{"v":1,"slot":"2026-06-22T02:30:00Z"}`), LastError: lastError, Now: jobsNow}
	switch status {
	case "succeeded":
		u.Status, u.Outcome, u.FinishedAt = "succeeded", "ingested", jobsNow
	case "dead":
		u.Status, u.Outcome, u.FinishedAt = "dead", "failed", jobsNow
	}
	if err := s.FinishJob(ctx, u); err != nil {
		t.Fatal(err)
	}
	if status == "running" {
		if err := s.MarkJobRunningForTest(ctx, id); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

func TestRecoverRunningJobs(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	a := jobInState(t, s, "a", "running", 0, 0, "")    // fresh lease (locked_at = now())
	b := jobInState(t, s, "b", "running", 2, 1, "old") // attempts 2/3: the lost run is the last
	c := jobInState(t, s, "c", "queued", 0, 0, "")
	d := jobInState(t, s, "d", "succeeded", 0, 0, "")
	e := jobInState(t, s, "e", "dead", 3, 0, "boom")
	before := map[int64]Job{}
	for _, id := range []int64{a, b, c, d, e} {
		row, err := s.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		before[id] = row
	}
	now := jobsNow.Add(time.Hour)

	got, err := s.RecoverRunningJobs(ctx, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].ID != a || got[1].ID != b {
		t.Fatalf("returned %+v, want jobs %d and %d in id order", got, a, b)
	}
	for _, id := range []int64{c, d, e} {
		row, err := s.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(before[id], row); diff != "" {
			t.Errorf("job %d (%s) changed (-before +after):\n%s", id, before[id].Status, diff)
		}
	}
	for i, tc := range []struct {
		id         int64
		status     string
		attempts   int
		outcome    *string
		finishedAt *time.Time
	}{
		{a, "queued", 1, nil, nil},
		{b, "dead", 3, ptr("failed"), &now},
	} {
		row, err := s.GetJob(ctx, tc.id)
		if err != nil {
			t.Fatal(err)
		}
		if diff := cmp.Diff(row, got[i]); diff != "" {
			t.Errorf("job %d: returned row differs from the stored row (-stored +returned):\n%s", tc.id, diff)
		}
		old := before[tc.id]
		want := old
		want.Status, want.Attempts, want.Outcome, want.FinishedAt = tc.status, tc.attempts, tc.outcome, tc.finishedAt
		want.LastError = ptr(recoveryError)
		want.LockedAt, want.LockedBy = nil, nil
		want.UpdatedAt = now
		if diff := cmp.Diff(want, row); diff != "" {
			t.Errorf("job %d recovered row mismatch (-want +got):\n%s", tc.id, diff)
		}
	}

	again, err := s.RecoverRunningJobs(ctx, now)
	if err != nil || len(again) != 0 {
		t.Errorf("second RecoverRunningJobs() = %+v, %v; want none", again, err)
	}
}

func ptr[T any](v T) *T { return &v }

// A job that crashes the process on every run dies after max_attempts boots
// instead of crash-looping (D-296).
func TestRecoverRunningJobsBoundsACrashLoop(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	id := insertTestJob(t, s, testNewJob("crash")) // max_attempts 3
	for round, want := range []struct {
		status   string
		attempts int
	}{{"queued", 1}, {"queued", 2}, {"dead", 3}} {
		if err := s.MarkJobRunningForTest(ctx, id); err != nil {
			t.Fatal(err)
		}
		if _, err := s.RecoverRunningJobs(ctx, jobsNow); err != nil {
			t.Fatal(err)
		}
		row, err := s.GetJob(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if row.Status != want.status || row.Attempts != want.attempts {
			t.Fatalf("boot %d: status %s attempts %d, want %s %d", round+1, row.Status, row.Attempts, want.status, want.attempts)
		}
		if want.status == "dead" && (row.Outcome == nil || *row.Outcome != "failed" || row.FinishedAt == nil) {
			t.Errorf("dead row = %+v, want outcome failed and finished_at set", row)
		}
	}
}

func TestRequeueInterruptedJob(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	id := jobInState(t, s, "a", "running", 1, 2, "boom")
	before, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	now := jobsNow.Add(time.Hour)
	if err := s.RequeueInterruptedJob(ctx, id, now); err != nil {
		t.Fatal(err)
	}
	row, err := s.GetJob(ctx, id)
	if err != nil {
		t.Fatal(err)
	}
	want := before
	want.Status, want.RunAt, want.Outcome = "queued", now, ptr("interrupted")
	want.LockedAt, want.LockedBy, want.UpdatedAt = nil, nil, now
	if diff := cmp.Diff(want, row); diff != "" {
		t.Errorf("re-queued row mismatch (-want +got):\n%s", diff)
	}
	if err := s.RequeueInterruptedJob(ctx, id, now); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("RequeueInterruptedJob(queued job) = %v, want ErrConflict", err)
	}
	other := jobInState(t, s, "b", "queued", 0, 0, "")
	if err := s.RequeueInterruptedJob(ctx, other, now); !errors.Is(err, domain.ErrConflict) {
		t.Errorf("RequeueInterruptedJob(never running) = %v, want ErrConflict", err)
	}
}
