package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

func laneIdle(q *Queue, l Lane) bool {
	idle, _ := q.notifiers[l].idle()
	return idle
}

type waitResult struct {
	stop DrainStop
	err  error
}

// waitIdleAsync runs WaitIdle on its own goroutine and returns its result channel.
func waitIdleAsync(ctx context.Context, q *Queue, since int64, maxJobs int) <-chan waitResult {
	out := make(chan waitResult, 1)
	go func() {
		stop, err := q.WaitIdle(ctx, since, maxJobs)
		out <- waitResult{stop, err}
	}()
	return out
}

func receive(t *testing.T, ch <-chan waitResult, within time.Duration) waitResult {
	t.Helper()
	select {
	case r := <-ch:
		return r
	case <-time.After(within):
		t.Fatalf("WaitIdle did not return within %s", within)
		return waitResult{}
	}
}

// blockingHandler returns a handler that waits for one value (or a close) on
// release before answering Done; started reports every job it began.
func blockingHandler(release <-chan struct{}, started chan<- int64) Handler {
	return func(_ context.Context, j Job) Result {
		if started != nil {
			started <- j.ID
		}
		<-release
		return Done("ok")
	}
}

func TestNotifierParkCountsOnlyTheCurrentChannel(t *testing.T) {
	t.Parallel()
	n := newNotifier()
	n.register(2)
	if idle, stopped := n.idle(); idle || stopped {
		t.Fatalf("fresh lane idle() = (%v, %v), want (false, false)", idle, stopped)
	}
	stale := n.C()
	if !n.park(stale) {
		t.Fatal("park on the current channel was not counted")
	}
	n.Notify()
	if n.park(stale) {
		t.Error("park on a channel closed by Notify was counted")
	}
	if idle, _ := n.idle(); idle {
		t.Error("lane idle right after Notify, want busy (parked reset to 0)")
	}
	cur := n.C()
	n.park(cur)
	if idle, _ := n.idle(); idle {
		t.Error("lane idle with 1 of 2 workers parked")
	}
	n.park(cur)
	if idle, stopped := n.idle(); !idle || stopped {
		t.Errorf("idle() with every worker parked = (%v, %v), want (true, false)", idle, stopped)
	}
	if !n.stop() || n.stop() {
		t.Error("stop() should report a change once, then none")
	}
	if _, stopped := n.idle(); !stopped {
		t.Error("idle() stopped = false after stop()")
	}
	if idle, _ := newNotifier().idle(); !idle {
		t.Error("a lane without workers is not idle")
	}
}

func TestWaitIdleNeverIdleRightAfterNotifyAll(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	startLane(t, q, fs, RunnerConfig{Lane: LaneAnalysis, Workers: 2, Handler: done("ok")})
	waitFor(t, "both workers parked", func() bool { return laneIdle(q, LaneAnalysis) })
	q.NotifyAll()
	if laneIdle(q, LaneAnalysis) {
		t.Fatal("lane idle right after NotifyAll: a tick could return before any worker drained")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if stop, err := q.WaitIdle(ctx, q.Finished(), 20); err != nil || stop != DrainIdle {
		t.Errorf("WaitIdle() = (%q, %v), want (idle, nil)", stop, err)
	}
}

func TestWaitIdleReturnsIdleAfterDrain(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")})
	waitFor(t, "the worker parked", func() bool { return laneIdle(q, LaneDefault) })
	fs.add(laneRow(1, KindIngestNews, testRunAt), laneRow(2, KindIngestNews, testRunAt), laneRow(3, KindIngestNews, testRunAt))
	since := q.Finished()
	q.NotifyAll()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	stop, err := q.WaitIdle(ctx, since, 20)
	if err != nil || stop != DrainIdle {
		t.Fatalf("WaitIdle() = (%q, %v), want (idle, nil)", stop, err)
	}
	if got := q.Finished() - since; got != 3 {
		t.Errorf("processed = %d, want 3", got)
	}
}

func TestWaitIdleStopsAtMaxJobs(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	release := make(chan struct{})
	startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: blockingHandler(release, nil)})
	t.Cleanup(func() { close(release) }) // runs before the lane's stop (LIFO)
	waitFor(t, "the worker parked", func() bool { return laneIdle(q, LaneDefault) })
	for id := int64(1); id <= 5; id++ {
		fs.add(laneRow(id, KindIngestNews, testRunAt))
	}
	since := q.Finished()
	q.NotifyAll()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	res := waitIdleAsync(ctx, q, since, 2)
	release <- struct{}{}
	release <- struct{}{}
	r := receive(t, res, 5*time.Second)
	if r.err != nil || r.stop != DrainMaxJobs {
		t.Fatalf("WaitIdle() = (%q, %v), want (max_jobs, nil)", r.stop, r.err)
	}
	if got := q.Finished() - since; got != 2 {
		t.Errorf("processed = %d, want 2", got)
	}
}

func TestWaitIdleHonoursCtx(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	release := make(chan struct{})
	started := make(chan int64, 1)
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: blockingHandler(release, started)})
	t.Cleanup(func() { close(release) })
	<-started

	dctx, dcancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer dcancel()
	if _, err := q.WaitIdle(dctx, q.Finished(), 20); err != context.DeadlineExceeded || !errors.Is(err, context.DeadlineExceeded) { //nolint:errorlint // the error must be unwrapped
		t.Errorf("WaitIdle(deadline) error = %v, want context.DeadlineExceeded unwrapped", err)
	}

	cctx, ccancel := context.WithCancel(context.Background())
	res := waitIdleAsync(cctx, q, q.Finished(), 20)
	ccancel()
	if r := receive(t, res, 5*time.Second); r.err != context.Canceled { //nolint:errorlint // the error must be unwrapped
		t.Errorf("WaitIdle(cancelled) error = %v, want context.Canceled unwrapped", r.err)
	}
}

func TestWaitIdleReportsShutdown(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	release := make(chan struct{})
	started := make(chan int64, 1)
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	lr := startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: blockingHandler(release, started), Grace: 5 * time.Second})
	t.Cleanup(func() { close(release) })
	<-started

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res := waitIdleAsync(ctx, q, q.Finished(), 20)
	lr.cancel() // stop claiming; the handler keeps running under the 5 s grace
	r := receive(t, res, time.Second)
	if !errors.Is(r.err, domain.ErrShuttingDown) {
		t.Errorf("WaitIdle() error = %v, want ErrShuttingDown", r.err)
	}
}

func TestFinishedCountsWrittenResultsOnly(t *testing.T) {
	t.Parallel()
	t.Run("Finish and interrupt", func(t *testing.T) {
		t.Parallel()
		fs := &fakeStore{}
		q := newTestQueue(fs)
		ctx := context.Background()
		for i, r := range []Result{Done("ok"), Retry(errBoom), Defer(testNow.Add(time.Hour), "deferred_overloaded"), Permanent(errBoom)} {
			if _, err := q.Finish(ctx, testJob(0, 5, 0), r); err != nil {
				t.Fatalf("Finish(%d) error = %v", i, err)
			}
			if got := q.Finished(); got != int64(i+1) {
				t.Errorf("after result %d Finished() = %d, want %d", i, got, i+1)
			}
		}
		fs.finishErr = errBoom
		if _, err := q.Finish(ctx, testJob(0, 5, 0), Done("ok")); err == nil {
			t.Fatal("Finish() with a store error returned nil")
		}
		if got := q.Finished(); got != 4 {
			t.Errorf("after a failed write Finished() = %d, want 4", got)
		}
		if err := q.interrupt(ctx, testJob(0, 5, 0)); err != nil {
			t.Fatalf("interrupt() error = %v", err)
		}
		if got := q.Finished(); got != 4 {
			t.Errorf("after an interrupted re-queue Finished() = %d, want 4", got)
		}
	})
	t.Run("refused row written dead", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{}
		row := laneRow(1, KindIngestNews, testRunAt)
		row.Kind = "no_such_kind"
		fs.add(row)
		q := newTestQueue(fs)
		startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")})
		waitFor(t, "the refused row counted", func() bool { return q.Finished() == 1 })
		_, updates := fs.snapshot()
		if len(updates) != 1 || updates[0].Status != "dead" {
			t.Errorf("updates = %+v, want one dead row", updates)
		}
	})
}

func TestLaneWithoutRunnerCountsAsIdle(t *testing.T) {
	t.Parallel()
	q := newTestQueue(&fakeStore{})
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if stop, err := q.WaitIdle(ctx, 0, 20); err != nil || stop != DrainIdle {
		t.Errorf("WaitIdle() = (%q, %v), want (idle, nil)", stop, err)
	}
}
