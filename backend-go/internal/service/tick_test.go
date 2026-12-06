package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

var tickNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

// fakeTick is the scheduler, the queue and the store of one tick; it records
// the order of the calls.
type fakeTick struct {
	mu       sync.Mutex
	calls    []string
	finished []int64 // returned by successive Finished calls (the last one repeats)
	dueN     int
	dueErr   error
	wait     func(ctx context.Context) (jobs.DrainStop, error)
	remain   int64
	countErr error

	dueDeadline time.Time
	dueHasDL    bool
	countCtxErr error
	countNow    time.Time
	waitArgs    [2]int64 // since, maxJobs
}

func (f *fakeTick) record(c string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeTick) Finished() int64 {
	f.record("Finished")
	f.mu.Lock()
	defer f.mu.Unlock()
	v := f.finished[0]
	if len(f.finished) > 1 {
		f.finished = f.finished[1:]
	}
	return v
}

func (f *fakeTick) DueCheck(ctx context.Context) (int, error) {
	f.record("DueCheck")
	f.dueDeadline, f.dueHasDL = ctx.Deadline()
	return f.dueN, f.dueErr
}

func (f *fakeTick) NotifyAll() { f.record("NotifyAll") }

func (f *fakeTick) WaitIdle(ctx context.Context, since int64, maxJobs int) (jobs.DrainStop, error) {
	f.record("WaitIdle")
	f.waitArgs = [2]int64{since, int64(maxJobs)}
	if f.wait == nil {
		return jobs.DrainIdle, nil
	}
	return f.wait(ctx)
}

func (f *fakeTick) CountDueQueuedJobs(ctx context.Context, now time.Time) (int64, error) {
	f.record("CountDueQueuedJobs")
	f.countCtxErr, f.countNow = ctx.Err(), now
	return f.remain, f.countErr
}

func newFakeTick() *fakeTick { return &fakeTick{finished: []int64{10, 12}} }

func tickerFor(f *fakeTick, maxWait time.Duration) *Ticker {
	return NewTicker(f, f, f, clock.Fixed{T: tickNow}, TickLimits{MaxJobs: 20, MaxWait: maxWait})
}

func TestTickShuttingDownAtDueCheck(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	f.dueErr = fmt.Errorf("scheduler: due-check: %w", domain.ErrShuttingDown)
	_, err := tickerFor(f, time.Minute).Tick(context.Background())
	if !errors.Is(err, domain.ErrShuttingDown) {
		t.Fatalf("Tick() error = %v, want ErrShuttingDown", err)
	}
	if diff := cmp.Diff([]string{"Finished", "DueCheck"}, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

func TestTickScheduleErrorIsNotFatal(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	f.dueN, f.dueErr = 1, errors.New("scheduler: ingest slot …: boom")
	got, err := tickerFor(f, time.Minute).Tick(context.Background())
	if err != nil {
		t.Fatalf("Tick() error = %v, want nil", err)
	}
	if got.Enqueued != 1 || got.StoppedBy != "idle" {
		t.Errorf("Tick() = %+v, want enqueued 1, stopped_by idle", got)
	}
}

func TestTickShuttingDownWhileWaiting(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	f.wait = func(context.Context) (jobs.DrainStop, error) {
		return "", fmt.Errorf("jobs: wait idle: %w", domain.ErrShuttingDown)
	}
	_, err := tickerFor(f, time.Minute).Tick(context.Background())
	if !errors.Is(err, domain.ErrShuttingDown) {
		t.Fatalf("Tick() error = %v, want ErrShuttingDown", err)
	}
	if f.calls[len(f.calls)-1] != "WaitIdle" {
		t.Errorf("calls = %v, want nothing after WaitIdle", f.calls)
	}
}

func TestTickParentCancelledWhileWaiting(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	ctx, cancel := context.WithCancel(context.Background())
	f.wait = func(wctx context.Context) (jobs.DrainStop, error) {
		cancel()
		<-wctx.Done()
		return "", wctx.Err()
	}
	_, err := tickerFor(f, time.Minute).Tick(ctx)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("Tick() error = %v, want context.Canceled", err)
	}
	if f.calls[len(f.calls)-1] != "WaitIdle" {
		t.Errorf("calls = %v, want nothing after WaitIdle", f.calls)
	}
}

func TestTickParentCancelledDuringDueCheck(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	f.dueErr = context.Canceled
	if _, err := tickerFor(f, time.Minute).Tick(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("Tick() error = %v, want context.Canceled", err)
	}
	if diff := cmp.Diff([]string{"Finished", "DueCheck"}, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

func TestTickCountError(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	boom := errors.New("boom")
	f.countErr = boom
	if _, err := tickerFor(f, time.Minute).Tick(context.Background()); !errors.Is(err, boom) {
		t.Fatalf("Tick() error = %v, want the count error", err)
	}
}

func TestTickSuccess(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		stop jobs.DrainStop
	}{
		{"idle", jobs.DrainIdle},
		{"max_jobs", jobs.DrainMaxJobs},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := newFakeTick()
			f.dueN, f.remain = 1, 3
			f.wait = func(context.Context) (jobs.DrainStop, error) { return tc.stop, nil }
			start := time.Now()
			got, err := tickerFor(f, time.Minute).Tick(context.Background())
			end := time.Now()
			if err != nil {
				t.Fatal(err)
			}
			want := domain.TickResult{Enqueued: 1, Processed: 2, Remaining: 3, StoppedBy: tc.name}
			if diff := cmp.Diff(want, got); diff != "" {
				t.Errorf("Tick() (-want +got):\n%s", diff)
			}
			wantCalls := []string{"Finished", "DueCheck", "NotifyAll", "WaitIdle", "Finished", "CountDueQueuedJobs"}
			if diff := cmp.Diff(wantCalls, f.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
			if f.waitArgs != [2]int64{10, 20} {
				t.Errorf("WaitIdle(since, maxJobs) = %v, want [10 20]", f.waitArgs)
			}
			if !f.dueHasDL || f.dueDeadline.Before(start.Add(time.Minute)) || f.dueDeadline.After(end.Add(time.Minute)) {
				t.Errorf("DueCheck deadline = %v (set %v), want the call's start + MaxWait", f.dueDeadline, f.dueHasDL)
			}
			if !f.countNow.Equal(tickNow) {
				t.Errorf("count now = %v, want the clock's %v", f.countNow, tickNow)
			}
		})
	}
}

func TestTickMaxSeconds(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	f.wait = func(wctx context.Context) (jobs.DrainStop, error) {
		<-wctx.Done()
		return "", wctx.Err()
	}
	tk := tickerFor(f, 20*time.Millisecond)
	if tk.MaxWait() != 20*time.Millisecond {
		t.Errorf("MaxWait() = %v, want 20ms", tk.MaxWait())
	}
	got, err := tk.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.StoppedBy != "max_seconds" {
		t.Errorf("stopped_by = %q, want max_seconds", got.StoppedBy)
	}
	if f.countCtxErr != nil {
		t.Errorf("count ran on an expired ctx (%v): remaining must use a fresh one", f.countCtxErr)
	}
}

func TestTickDueCheckUsedTheWholeBudget(t *testing.T) {
	t.Parallel()
	f := newFakeTick()
	tk := tickerFor(f, 20*time.Millisecond)
	// A due-check that returns only after the tick's deadline passed.
	tk.due = dueFunc(func(ctx context.Context) (int, error) {
		f.record("DueCheck")
		<-ctx.Done()
		return 1, ctx.Err()
	})
	got, err := tk.Tick(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got.StoppedBy != "max_seconds" || got.Enqueued != 1 {
		t.Errorf("Tick() = %+v, want enqueued 1, stopped_by max_seconds", got)
	}
	wantCalls := []string{"Finished", "DueCheck", "Finished", "CountDueQueuedJobs"}
	if diff := cmp.Diff(wantCalls, f.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

type dueFunc func(ctx context.Context) (int, error)

func (d dueFunc) DueCheck(ctx context.Context) (int, error) { return d(ctx) }

// Compile-time checks: the real queue and store satisfy the tick's interfaces.
var (
	_ Lanes         = (*jobs.Queue)(nil)
	_ DueJobCounter = (*store.Store)(nil)
	_ StatsStore    = (*store.Store)(nil)
)
