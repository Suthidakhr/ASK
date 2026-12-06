package jobs

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

func isClosed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestNotifierClosesAndReplaces(t *testing.T) {
	t.Parallel()
	n := newNotifier()
	before := n.C()
	if isClosed(before) {
		t.Fatal("channel closed before Notify")
	}
	n.Notify()
	if !isClosed(before) {
		t.Error("channel taken before Notify is still open after it")
	}
	if isClosed(n.C()) {
		t.Error("the new channel is already closed")
	}
}

func TestNotifierWakesEveryWaiter(t *testing.T) {
	t.Parallel()
	n := newNotifier()
	ch := n.C()
	var ready, done sync.WaitGroup
	for range 50 {
		ready.Add(1)
		done.Add(1)
		go func() {
			defer done.Done()
			ready.Done()
			<-ch
		}()
	}
	ready.Wait()
	n.Notify()
	done.Wait() // hangs (test timeout) if any waiter missed the broadcast
}

func TestNotifyWithoutWaiters(t *testing.T) {
	t.Parallel()
	n := newNotifier()
	n.Notify()
	n.Notify() // closing a fresh channel each time: no "close of closed channel" panic
}

// Compile-time checks: the real store satisfies both consumer interfaces.
var (
	_ Store         = (*store.Store)(nil)
	_ LaneStore     = (*store.Store)(nil)
	_ RecoveryStore = (*store.Store)(nil)
)

// fakeLaneStore is an in-memory jobs table for the lane tests. It implements
// Store (FinishJob) and LaneStore (ClaimJob, NextJobRunAt) and counts calls.
type fakeLaneStore struct {
	mu                  sync.Mutex
	jobs                []store.Job
	claims              []store.ClaimParams
	nextCalls, finishes int
	updates             []store.JobUpdate
	claimErr, nextErr   error
	finishErr           error
	onClaim             func(n int) // after claim n (1-based) has been answered, without holding mu
	requeues            []int64
	requeueErr          error
	claimCtxErrs        []error // ctx.Err() of each ClaimJob when it answers (after onClaim)
}

func (f *fakeLaneStore) add(rows ...store.Job) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.jobs = append(f.jobs, rows...)
}

func (f *fakeLaneStore) InsertJob(context.Context, store.Tx, store.NewJob) (int64, bool, error) {
	return 0, false, errors.New("fakeLaneStore: InsertJob not supported")
}

func (f *fakeLaneStore) ClaimJob(ctx context.Context, p store.ClaimParams) (store.Job, bool, error) {
	f.mu.Lock()
	f.claims = append(f.claims, p)
	n, hook := len(f.claims), f.onClaim
	job, claimed, err := f.claimLocked(p)
	f.mu.Unlock()
	if hook != nil {
		hook(n)
	}
	// Like pgx: a ctx cancelled while the statement is in flight fails the
	// call although the UPDATE may have committed (the row stays running).
	cerr := ctx.Err()
	f.mu.Lock()
	f.claimCtxErrs = append(f.claimCtxErrs, cerr)
	f.mu.Unlock()
	if cerr != nil {
		return store.Job{}, false, cerr
	}
	return job, claimed, err
}

func (f *fakeLaneStore) claimLocked(p store.ClaimParams) (store.Job, bool, error) {
	if f.claimErr != nil {
		return store.Job{}, false, f.claimErr
	}
	best := -1
	for i, j := range f.jobs {
		if j.Status != "queued" || j.Lane != p.Lane || j.RunAt.After(p.Now) {
			continue
		}
		if best < 0 {
			best = i
			continue
		}
		b := f.jobs[best]
		switch p.Order {
		case store.ClaimByRunAt:
			if j.RunAt.Before(b.RunAt) || (j.RunAt.Equal(b.RunAt) && j.ID < b.ID) {
				best = i
			}
		case store.ClaimBySortAtDesc:
			if j.SortAt.After(b.SortAt) || (j.SortAt.Equal(b.SortAt) && j.ID < b.ID) {
				best = i
			}
		default:
			return store.Job{}, false, fmt.Errorf("unknown order %d", p.Order)
		}
	}
	if best < 0 {
		return store.Job{}, false, nil
	}
	j := &f.jobs[best]
	j.Status = "running"
	worker := p.Worker
	j.LockedBy = &worker
	return *j, true, nil
}

func (f *fakeLaneStore) NextJobRunAt(_ context.Context, lane string) (time.Time, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nextCalls++
	if f.nextErr != nil {
		return time.Time{}, false, f.nextErr
	}
	var at time.Time
	ok := false
	for _, j := range f.jobs {
		if j.Status == "queued" && j.Lane == lane && (!ok || j.RunAt.Before(at)) {
			at, ok = j.RunAt, true
		}
	}
	return at, ok, nil
}

func (f *fakeLaneStore) FinishJob(_ context.Context, u store.JobUpdate) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishes++
	if f.finishErr != nil {
		return f.finishErr
	}
	f.updates = append(f.updates, u)
	for i := range f.jobs {
		if f.jobs[i].ID == u.ID && f.jobs[i].Status == "running" {
			f.jobs[i].Status, f.jobs[i].RunAt = u.Status, u.RunAt
			f.jobs[i].Attempts, f.jobs[i].Deferrals = u.Attempts, u.Deferrals
			f.jobs[i].LockedBy = nil
			return nil
		}
	}
	return fmt.Errorf("fakeLaneStore: job %d not running", u.ID)
}

func (f *fakeLaneStore) RequeueInterruptedJob(_ context.Context, id int64, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requeues = append(f.requeues, id)
	if f.requeueErr != nil {
		return f.requeueErr
	}
	for i := range f.jobs {
		if f.jobs[i].ID == id && f.jobs[i].Status == "running" {
			f.jobs[i].Status, f.jobs[i].RunAt, f.jobs[i].LockedBy = "queued", now, nil
			return nil
		}
	}
	return fmt.Errorf("fakeLaneStore: job %d not running", id)
}

func (f *fakeLaneStore) requeued() []int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.requeues)
}

// counts returns (claims, next-run reads, finishes).
func (f *fakeLaneStore) counts() (int, int, int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.claims), f.nextCalls, f.finishes
}

func (f *fakeLaneStore) snapshot() ([]store.ClaimParams, []store.JobUpdate) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.claims), slices.Clone(f.updates)
}

// laneRow is a queued row of kind k on k's lane.
func laneRow(id int64, k Kind, runAt time.Time) store.Job {
	lane, _ := LaneOf(k)
	return store.Job{
		ID: id, Kind: string(k), Lane: string(lane), IdempotencyKey: fmt.Sprintf("k%d", id), Status: "queued",
		Payload: []byte(`{"v":1}`), MaxAttempts: 5, RunAt: runAt, SortAt: runAt,
	}
}

// syncBuffer is a log sink that several workers can write to while the test reads it.
type syncBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	s.mu.Lock()
	cp := bytes.NewBufferString(s.b.String())
	s.mu.Unlock()
	return logLines(t, cp)
}

func findLines(lines []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, l := range lines {
		if l["msg"] == msg {
			out = append(out, l)
		}
	}
	return out
}

// waitFor polls cond every 5 ms until it holds or 5 s pass.
func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond) // polling interval of the deadline helper, not a wait for work
	}
}

// laneRun is a started Runner. stop cancels Run's ctx and waits for it to return.
type laneRun struct {
	r      *Runner
	cancel context.CancelFunc
	done   chan struct{}
	logs   *syncBuffer
}

func (lr *laneRun) stop(t *testing.T) {
	t.Helper()
	lr.cancel()
	select {
	case <-lr.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after its ctx was cancelled")
	}
}

func startLane(t *testing.T, q *Queue, s LaneStore, cfg RunnerConfig) *laneRun {
	t.Helper()
	r, err := q.NewRunner(s, cfg)
	if err != nil {
		t.Fatal(err)
	}
	logs := &syncBuffer{}
	ctx, cancel := context.WithCancel(logx.NewContext(context.Background(), logx.New(logs, slog.LevelDebug)))
	lr := &laneRun{r: r, cancel: cancel, done: make(chan struct{}), logs: logs}
	go func() {
		r.Run(ctx)
		close(lr.done)
	}()
	t.Cleanup(func() { lr.stop(t) })
	return lr
}

func done(outcome string) Handler {
	return func(context.Context, Job) Result { return Done(outcome) }
}

func TestNewRunnerRejects(t *testing.T) {
	t.Parallel()
	q := newTestQueue(&fakeStore{})
	ok := RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")}
	tests := []struct {
		name   string
		store  LaneStore
		mutate func(*RunnerConfig)
	}{
		{"unknown lane", &fakeLaneStore{}, func(c *RunnerConfig) { c.Lane = "x" }},
		{"workers 0", &fakeLaneStore{}, func(c *RunnerConfig) { c.Workers = 0 }},
		{"nil handler", &fakeLaneStore{}, func(c *RunnerConfig) { c.Handler = nil }},
		{"nil store", nil, func(*RunnerConfig) {}},
		{"negative grace", &fakeLaneStore{}, func(c *RunnerConfig) { c.Grace = -1 }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := ok
			tc.mutate(&cfg)
			if _, err := q.NewRunner(tc.store, cfg); err == nil || !strings.HasPrefix(err.Error(), "jobs: new runner") {
				t.Errorf("NewRunner() error = %v, want a jobs: new runner error", err)
			}
		})
	}
	r, err := q.NewRunner(&fakeLaneStore{}, ok)
	if err != nil {
		t.Fatalf("NewRunner(valid) = %v", err)
	}
	if r.grace != ShutdownGrace {
		t.Errorf("grace = %v with Grace 0, want ShutdownGrace (%v)", r.grace, ShutdownGrace)
	}
}

func TestLaneTimerArm(t *testing.T) {
	t.Parallel()
	type step struct {
		at          time.Duration // target, relative to testNow
		wantArmedAt time.Duration
		wantChanged bool
	}
	tests := []struct {
		name  string
		steps []step
	}{
		{"first arm sets the deadline", []step{{time.Hour, time.Hour, true}}},
		{"a later target is ignored", []step{{time.Hour, time.Hour, true}, {2 * time.Hour, time.Hour, false}}},
		{"an equal target is ignored", []step{{time.Hour, time.Hour, true}, {time.Hour, time.Hour, false}}},
		{"an earlier target replaces it", []step{{time.Hour, time.Hour, true}, {30 * time.Minute, 30 * time.Minute, true}}},
		{"a target at now arms at now + 1s", []step{{0, minRearm, true}}},
		{"a past target arms at now + 1s", []step{{-time.Minute, minRearm, true}}},
		{"a past target replaces a later deadline", []step{{time.Hour, time.Hour, true}, {-time.Minute, minRearm, true}}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			lt := newLaneTimer(func() {})
			defer lt.stop()
			for i, s := range tc.steps {
				armedAt, changed := lt.arm(testNow.Add(s.at), testNow)
				if !armedAt.Equal(testNow.Add(s.wantArmedAt)) || changed != s.wantChanged {
					t.Errorf("step %d: arm() = (%v, %v), want (%v, %v)", i, armedAt, changed, testNow.Add(s.wantArmedAt), s.wantChanged)
				}
			}
			last := tc.steps[len(tc.steps)-1]
			if got := deadlineOf(lt); !got.Equal(testNow.Add(last.wantArmedAt)) {
				t.Errorf("deadline = %v, want %v", got, testNow.Add(last.wantArmedAt))
			}
			lt.stop()
			if got := deadlineOf(lt); !got.IsZero() {
				t.Errorf("deadline after stop = %v, want zero", got)
			}
		})
	}
	t.Run("a stale past deadline does not block a later target", func(t *testing.T) {
		t.Parallel()
		lt := newLaneTimer(func() {})
		defer lt.stop()
		lt.arm(testNow.Add(time.Minute), testNow)
		// The wall clock jumped past the deadline before the timer fired
		// (suspend, NTP step): the next real target must still be armed.
		now := testNow.Add(10 * time.Minute)
		at := now.Add(time.Hour)
		if armedAt, changed := lt.arm(at, now); !armedAt.Equal(at) || !changed {
			t.Errorf("arm() = (%v, %v), want (%v, true)", armedAt, changed, at)
		}
	})
	t.Run("firing clears the deadline and broadcasts the lane notify", func(t *testing.T) {
		t.Parallel()
		q := newTestQueue(&fakeStore{})
		lt := newLaneTimer(func() { q.Notify(LaneDefault) })
		defer lt.stop()
		ch := q.Notified(LaneDefault)
		lt.arm(testNow.Add(20*time.Millisecond), testNow)
		select {
		case <-ch:
		case <-time.After(2 * time.Second):
			t.Fatal("timer did not notify the lane")
		}
		waitFor(t, "deadline cleared", func() bool { return deadlineOf(lt).IsZero() })
	})
}

func deadlineOf(lt *laneTimer) time.Time {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	return lt.deadline
}

func TestRunnerRunsDueJobsAndStops(t *testing.T) {
	t.Parallel()
	tests := []struct {
		lane       Lane
		kind       Kind
		wantOrder  store.ClaimOrder
		wantWorker string
	}{
		{LaneAnalysis, KindAnalyzeArticle, store.ClaimBySortAtDesc, "analysis-1"},
		{LaneDefault, KindIngestNews, store.ClaimByRunAt, "default-1"},
	}
	for _, tc := range tests {
		t.Run(string(tc.lane), func(t *testing.T) {
			t.Parallel()
			fs := &fakeLaneStore{}
			fs.add(laneRow(1, tc.kind, testRunAt), laneRow(2, tc.kind, testRunAt.Add(time.Minute)))
			var mu sync.Mutex
			var seen []int64
			h := func(_ context.Context, j Job) Result {
				mu.Lock()
				defer mu.Unlock()
				seen = append(seen, j.ID)
				return Done("ok")
			}
			lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: tc.lane, Workers: 1, Handler: h})
			waitFor(t, "two results", func() bool { _, _, f := fs.counts(); return f == 2 })
			lr.stop(t)

			claims, updates := fs.snapshot()
			for _, u := range updates {
				if u.Status != "succeeded" {
					t.Errorf("update %+v, want succeeded", u)
				}
			}
			mu.Lock()
			if len(seen) != 2 {
				t.Errorf("handler saw %v, want both jobs", seen)
			}
			mu.Unlock()
			for _, c := range claims {
				if c.Order != tc.wantOrder || c.Worker != tc.wantWorker || c.Lane != string(tc.lane) || !c.Now.Equal(testNow) {
					t.Errorf("claim %+v, want order %d, worker %s, lane %s, now %v", c, tc.wantOrder, tc.wantWorker, tc.lane, testNow)
				}
			}
		})
	}
}

func TestRunnerNotifyBetweenClaimAndWaitIsNotLost(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	q := newTestQueue(fs)
	ran := make(chan int64, 1)
	fs.onClaim = func(n int) {
		if n == 1 {
			// An enqueue that commits after the first (empty) claim answered,
			// before the worker waits: the row appears and the lane is notified.
			fs.add(laneRow(9, KindIngestNews, testRunAt))
			q.Notify(LaneDefault)
		}
	}
	h := func(_ context.Context, j Job) Result {
		ran <- j.ID
		return Done("ok")
	}
	startLane(t, q, fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h})
	// Well under minRearm: the 1 s re-arm (the row is due) must not be what runs it.
	select {
	case id := <-ran:
		if id != 9 {
			t.Errorf("ran job %d, want 9", id)
		}
	case <-time.After(minRearm / 2):
		t.Fatal("job enqueued during the drain was not run: the notify was lost")
	}
}

type ctxKey struct{}

func TestRunnerHandlerContext(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindAnalyzeArticle, testRunAt))
	started, unblock := make(chan struct{}), make(chan struct{})
	var (
		deadline   time.Time
		hasDL      bool
		errAfter   error
		calledFrom time.Time
	)
	h := func(ctx context.Context, _ Job) Result {
		calledFrom = time.Now()
		deadline, hasDL = ctx.Deadline()
		logx.From(ctx).Info("in handler")
		close(started)
		<-unblock
		errAfter = ctx.Err()
		return Done("ok")
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneAnalysis, Workers: 1, Handler: h})
	<-started
	lr.cancel() // shutdown while the handler blocks
	close(unblock)
	lr.stop(t)

	if !hasDL || deadline.Sub(calledFrom) < timeoutAnalyze-time.Second || deadline.Sub(calledFrom) > timeoutAnalyze+time.Second {
		t.Errorf("handler deadline = %v (set %v), want ≈ %v from the call", deadline.Sub(calledFrom), hasDL, timeoutAnalyze)
	}
	if errAfter != nil {
		t.Errorf("handler ctx err after Run's ctx was cancelled = %v, want nil", errAfter)
	}
	if _, updates := fs.snapshot(); len(updates) != 1 || updates[0].Status != "succeeded" {
		t.Errorf("updates = %+v, want one succeeded (result written after shutdown)", updates)
	}
	lines := findLines(lr.logs.lines(t), "in handler")
	if len(lines) != 1 {
		t.Fatalf("handler log lines = %v", lines)
	}
	l := lines[0]
	if l[logx.KeyJobID] != float64(1) || l[logx.KeyJobKind] != "analyze_article" || l[logx.KeyLane] != "analysis" || l[logx.KeyAttempt] != float64(1) {
		t.Errorf("handler log line = %v, want the job attributes", l)
	}
}

func TestRunnerPanicIsRetry(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	h := func(context.Context, Job) Result { panic("kaboom") }
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h})
	waitFor(t, "the result", func() bool { _, _, f := fs.counts(); return f == 1 })
	waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
	lr.stop(t)

	_, updates := fs.snapshot()
	if len(updates) != 1 || updates[0].Status != "queued" || updates[0].Attempts != 1 || !strings.Contains(updates[0].LastError, "handler panic") {
		t.Fatalf("updates = %+v, want one queued retry with the panic", updates)
	}
	lines := lr.logs.lines(t)
	p := findLines(lines, "job handler panicked")
	if len(p) != 1 || p[0]["level"] != "ERROR" || p[0][logx.KeyErr] != "kaboom" || !strings.Contains(fmt.Sprint(p[0][logx.KeyStack]), "goroutine") {
		t.Errorf("panic line = %v", p)
	}
	if r := findLines(lines, "job retry scheduled"); len(r) != 1 || r[0]["level"] != "WARN" {
		t.Errorf("retry line = %v", r)
	}
	if f := findLines(lines, "job finished"); len(f) != 1 || f[0]["level"] != "INFO" || f[0][logx.KeyOutcome] != "retry" {
		t.Errorf("finished line = %v", f)
	}
}

func TestRunnerLogsStartAndFinish(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ingested")})
	waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
	lr.stop(t)

	lines := lr.logs.lines(t)
	var msgs []string
	for _, l := range lines {
		if l["msg"] == "job started" || l["msg"] == "job finished" {
			msgs = append(msgs, l["msg"].(string))
		}
	}
	if !slices.Equal(msgs, []string{"job started", "job finished"}) {
		t.Fatalf("lines = %v, want job started then job finished", msgs)
	}
	s := findLines(lines, "job started")[0]
	if s["level"] != "INFO" || s[logx.KeyJobID] != float64(1) || s[logx.KeyJobKind] != "ingest_news" || s[logx.KeyLane] != "default" || s[logx.KeyAttempt] != float64(1) {
		t.Errorf("job started = %v", s)
	}
	if _, has := s[logx.KeyOutcome]; has {
		t.Errorf("job started has an outcome: %v", s)
	}
	f := findLines(lines, "job finished")[0]
	if _, has := f[logx.KeyDurationMS]; f["level"] != "INFO" || f[logx.KeyOutcome] != "ingested" || !has || f[logx.KeyJobID] != float64(1) {
		t.Errorf("job finished = %v", f)
	}
}

// fakeBudget counts calls; every reservation gets its own release counter.
type fakeBudget struct {
	mu       sync.Mutex
	refuse   bool
	refused  int
	releases []int // releases[i]: release calls of reservation i
}

func (b *fakeBudget) Reserve(ctx context.Context) (context.Context, func(), bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.refuse {
		return nil, nil, false
	}
	i := len(b.releases)
	b.releases = append(b.releases, 0)
	release := func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		b.releases[i]++
	}
	return context.WithValue(ctx, ctxKey{}, fmt.Sprintf("reservation-%d", i)), release, true
}

func (b *fakeBudget) Refused(context.Context) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.refused++
}

func (b *fakeBudget) state() (refused int, releases []int) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.refused, slices.Clone(b.releases)
}

// nilBudget grants every reservation with a nil rctx and a nil release.
type nilBudget struct{}

func (nilBudget) Reserve(context.Context) (context.Context, func(), bool) { return nil, nil, true }
func (nilBudget) Refused(context.Context)                                 {}

func TestRunnerBudgetNilValues(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	ran := make(chan struct{}, 1)
	h := func(context.Context, Job) Result { ran <- struct{}{}; return Done("ok") }
	startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Budget: nilBudget{}})
	select {
	case <-ran:
	case <-time.After(5 * time.Second):
		t.Fatal("the job was not run with a nil rctx")
	}
	// The next (empty) claim calls the nil release: the worker must survive it.
	waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
}

func TestRunnerRefusedRow(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	row := laneRow(1, KindIngestNews, testRunAt)
	row.Kind = "no_such_kind" // a kind this binary does not know
	fs.add(row)
	b := &fakeBudget{}
	called := false
	h := func(context.Context, Job) Result { called = true; return Done("ok") }
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Budget: b})
	waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
	lr.stop(t)

	if called {
		t.Error("handler called for a refused row")
	}
	_, updates := fs.snapshot()
	if len(updates) != 1 || updates[0].Status != "dead" || updates[0].Outcome != OutcomeFailed || !strings.Contains(updates[0].LastError, "unknown kind") {
		t.Errorf("updates = %+v, want one dead/failed", updates)
	}
	lines := lr.logs.lines(t)
	if d := findLines(lines, "job dead"); len(d) != 1 || d[0]["level"] != "ERROR" || d[0][logx.KeyJobKind] != "no_such_kind" {
		t.Errorf("job dead lines = %v", d)
	}
	if s := findLines(lines, "job started"); len(s) != 0 {
		t.Errorf("job started logged for a refused row: %v", s)
	}
	// Reservation 0 held the refused row, reservation 1 the empty claim: each released once.
	if _, rel := b.state(); !slices.Equal(rel, []int{1, 1}) {
		t.Errorf("releases per reservation = %v, want [1 1]", rel)
	}
}

func TestRunnerBudget(t *testing.T) {
	t.Parallel()
	t.Run("refused: no claim, timer armed from the DB", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{}
		fs.add(laneRow(1, KindAnalyzeArticle, testNow.Add(time.Hour)))
		b := &fakeBudget{refuse: true}
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneAnalysis, Workers: 1, Handler: done("ok"), Budget: b})
		waitFor(t, "the timer lookup", func() bool { _, n, _ := fs.counts(); return n == 1 })
		lr.stop(t)
		claims, next, _ := fs.counts()
		if refused, _ := b.state(); refused != 1 || claims != 0 || next != 1 {
			t.Errorf("Refused = %d, claims = %d, next-run reads = %d; want 1, 0, 1", refused, claims, next)
		}
		if got := deadlineOf(lr.r.timer); !got.IsZero() {
			t.Errorf("timer deadline after stop = %v, want zero (Run stops it)", got)
		}
	})
	t.Run("ok and nothing due: release once", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{}
		b := &fakeBudget{}
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneAnalysis, Workers: 1, Handler: done("ok"), Budget: b})
		waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
		lr.stop(t)
		if _, rel := b.state(); !slices.Equal(rel, []int{1}) {
			t.Errorf("releases per reservation = %v, want [1]", rel)
		}
	})
	t.Run("ok and a job: the handler runs under rctx, the lane does not release", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{}
		fs.add(laneRow(1, KindAnalyzeArticle, testRunAt))
		b := &fakeBudget{}
		var got any
		h := func(ctx context.Context, _ Job) Result { got = ctx.Value(ctxKey{}); return Done("ok") }
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneAnalysis, Workers: 1, Handler: h, Budget: b})
		waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
		lr.stop(t)
		if got != "reservation-0" {
			t.Errorf("handler ctx value = %v, want reservation-0", got)
		}
		if _, rel := b.state(); !slices.Equal(rel, []int{0, 1}) {
			t.Errorf("releases per reservation = %v, want [0 1] (the job's reservation is the handler's)", rel)
		}
	})
}

func TestRunnerDBErrors(t *testing.T) {
	t.Parallel()
	t.Run("claim error: WARN, re-arm in 30s, no spin", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{claimErr: errBoom}
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")})
		waitFor(t, "the timer to be armed", func() bool { return !deadlineOf(lr.r.timer).IsZero() })
		if got := deadlineOf(lr.r.timer); !got.Equal(testNow.Add(errorRearm)) {
			t.Errorf("deadline = %v, want now + 30s", got)
		}
		lr.stop(t)
		if claims, next, _ := fs.counts(); claims != 1 || next != 0 {
			t.Errorf("claims = %d, next-run reads = %d; want 1, 0", claims, next)
		}
		if w := findLines(lr.logs.lines(t), "job claim failed"); len(w) != 1 || w[0]["level"] != "WARN" || w[0][logx.KeyLane] != "default" || w[0][logx.KeyErr] == nil {
			t.Errorf("claim failed lines = %v", w)
		}
	})
	t.Run("lookup error: WARN, re-arm in 30s", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{nextErr: errBoom}
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")})
		waitFor(t, "the timer to be armed", func() bool { return !deadlineOf(lr.r.timer).IsZero() })
		if got := deadlineOf(lr.r.timer); !got.Equal(testNow.Add(errorRearm)) {
			t.Errorf("deadline = %v, want now + 30s", got)
		}
		lr.stop(t)
		if claims, next, _ := fs.counts(); claims != 1 || next != 1 {
			t.Errorf("claims = %d, next-run reads = %d; want 1, 1 (no spin)", claims, next)
		}
		if w := findLines(lr.logs.lines(t), "lane timer lookup failed"); len(w) != 1 || w[0]["level"] != "WARN" || w[0][logx.KeyLane] != "default" {
			t.Errorf("lookup failed lines = %v", w)
		}
	})
	t.Run("finish error: ERROR, no job finished line", func(t *testing.T) {
		t.Parallel()
		fs := &fakeLaneStore{finishErr: errBoom}
		fs.add(laneRow(1, KindIngestNews, testRunAt))
		lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok")})
		waitFor(t, "the lane to be idle", func() bool { _, n, _ := fs.counts(); return n == 1 })
		lr.stop(t)
		lines := lr.logs.lines(t)
		if e := findLines(lines, "job finish failed"); len(e) != 1 || e[0]["level"] != "ERROR" || e[0][logx.KeyJobID] != float64(1) {
			t.Errorf("finish failed lines = %v", e)
		}
		if f := findLines(lines, "job finished"); len(f) != 0 {
			t.Errorf("job finished logged although the write failed: %v", f)
		}
	})
}

func TestRunnerIdleMakesNoCalls(t *testing.T) {
	t.Parallel()
	const workers = 3
	fs := &fakeLaneStore{}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneAnalysis, Workers: workers, Handler: done("ok")})
	waitFor(t, "every worker's start drain", func() bool { _, n, _ := fs.counts(); return n == workers })
	// No pending timer either: a re-arm (e.g. the 1 s floor) would poll later
	// than this 200 ms window could see.
	if d := deadlineOf(lr.r.timer); !d.IsZero() {
		t.Errorf("lane timer armed at %v while idle, want unarmed", d)
	}
	c1, n1, f1 := fs.counts()
	time.Sleep(200 * time.Millisecond) // asserts an absence: nothing may happen in this interval
	if c2, n2, f2 := fs.counts(); c2 != c1 || n2 != n1 || f2 != f1 {
		t.Errorf("calls while idle: claims %d→%d, next-run reads %d→%d, finishes %d→%d", c1, c2, n1, n2, f1, f2)
	}
}

// waitDone waits for Run to return (5 s deadline) without cancelling it.
func (lr *laneRun) waitDone(t *testing.T) {
	t.Helper()
	select {
	case <-lr.done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return")
	}
}

func TestRunnerShutdownInterruptsAfterGrace(t *testing.T) {
	t.Parallel()
	const grace = 100 * time.Millisecond
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	started, ctxDone := make(chan struct{}), make(chan time.Time, 1)
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-ctx.Done()
		ctxDone <- time.Now()
		return Retry(ctx.Err())
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: grace})
	<-started
	t0 := time.Now()
	lr.cancel()
	lr.waitDone(t)

	if d := (<-ctxDone).Sub(t0); d < grace-10*time.Millisecond || d > grace+2*time.Second {
		t.Errorf("handler ctx done %v after stop claiming, want ≈ the %v grace", d, grace)
	}
	if got := fs.requeued(); !slices.Equal(got, []int64{1}) {
		t.Errorf("requeues = %v, want [1]", got)
	}
	if _, _, f := fs.counts(); f != 0 {
		t.Errorf("FinishJob calls = %d, want 0 (interrupted is not a Result)", f)
	}
	var got []string
	for _, l := range lr.logs.lines(t) {
		switch l["msg"] {
		case "lane shutdown grace expired":
			if l["level"] != "WARN" || l[logx.KeyLane] != "default" {
				t.Errorf("grace line = %v", l)
			}
		case "job interrupted":
			if l["level"] != "WARN" || l[logx.KeyOutcome] != "interrupted" || l[logx.KeyJobID] != float64(1) || l[logx.KeyJobKind] != "ingest_news" {
				t.Errorf("interrupted line = %v", l)
			}
		case "job finished":
			if _, has := l[logx.KeyDurationMS]; l["level"] != "INFO" || l[logx.KeyOutcome] != "interrupted" || !has {
				t.Errorf("finished line = %v", l)
			}
		default:
			continue
		}
		got = append(got, l["msg"].(string))
	}
	if want := []string{"lane shutdown grace expired", "job interrupted", "job finished"}; !slices.Equal(got, want) {
		t.Errorf("shutdown lines = %v, want %v", got, want)
	}
}

func TestRunnerShutdownJobFinishesWithinGrace(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	started, unblock := make(chan struct{}), make(chan struct{})
	var errAtReturn error
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-unblock
		// Return a little after stop claiming (Task 6.8), so a lane that
		// cancelled handlers at once instead of granting the grace would fail.
		time.Sleep(20 * time.Millisecond)
		errAtReturn = ctx.Err()
		return Done("ok")
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 5 * time.Second})
	<-started
	t0 := time.Now()
	lr.cancel()
	close(unblock)
	lr.waitDone(t)

	if d := time.Since(t0); d >= 2*time.Second {
		t.Errorf("Run returned %v after stop claiming, want well under the 5s grace", d)
	}
	if errAtReturn != nil {
		t.Errorf("handler ctx err = %v, want nil (within the grace)", errAtReturn)
	}
	if _, updates := fs.snapshot(); len(updates) != 1 || updates[0].Status != "succeeded" {
		t.Errorf("updates = %+v, want one succeeded", updates)
	}
	if got := fs.requeued(); len(got) != 0 {
		t.Errorf("requeues = %v, want none", got)
	}
	if g := findLines(lr.logs.lines(t), "lane shutdown grace expired"); len(g) != 0 {
		t.Errorf("grace expired logged: %v", g)
	}
}

func TestRunnerShutdownKeepsDoneAfterAbort(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	started := make(chan struct{})
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-ctx.Done()
		return Done("late") // the work committed as the abort fired
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 50 * time.Millisecond})
	<-started
	lr.cancel()
	lr.waitDone(t)

	if _, updates := fs.snapshot(); len(updates) != 1 || updates[0].Status != "succeeded" || updates[0].Outcome != "late" {
		t.Errorf("updates = %+v, want one succeeded with outcome late", updates)
	}
	if got := fs.requeued(); len(got) != 0 {
		t.Errorf("requeues = %v, want none (Done wins)", got)
	}
}

func TestRunnerShutdownPanicAfterAbortIsInterrupted(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	started := make(chan struct{})
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-ctx.Done()
		panic("cancelled mid-write")
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 50 * time.Millisecond})
	<-started
	lr.cancel()
	lr.waitDone(t)

	if got := fs.requeued(); !slices.Equal(got, []int64{1}) {
		t.Errorf("requeues = %v, want [1]", got)
	}
	if _, _, f := fs.counts(); f != 0 {
		t.Errorf("FinishJob calls = %d, want 0 (not a Retry write)", f)
	}
	if p := findLines(lr.logs.lines(t), "job handler panicked"); len(p) != 1 || p[0]["level"] != "ERROR" {
		t.Errorf("panic lines = %v", p)
	}
}

func TestRunnerInterruptWriteFails(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{requeueErr: errBoom}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	started := make(chan struct{})
	h := func(ctx context.Context, _ Job) Result {
		close(started)
		<-ctx.Done()
		return Retry(ctx.Err())
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 50 * time.Millisecond})
	<-started
	lr.cancel()
	lr.waitDone(t)

	lines := lr.logs.lines(t)
	if e := findLines(lines, "job interrupt failed"); len(e) != 1 || e[0]["level"] != "ERROR" || e[0][logx.KeyJobID] != float64(1) ||
		!strings.Contains(fmt.Sprint(e[0][logx.KeyErr]), "boom") {
		t.Errorf("interrupt failed lines = %v", e)
	}
	if f := findLines(lines, "job finished"); len(f) != 0 {
		t.Errorf("job finished logged although the write failed: %v", f)
	}
}

func TestRunnerStopsClaimingOnCancel(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt), laneRow(2, KindIngestNews, testRunAt))
	cancelRun := make(chan context.CancelFunc, 1)
	h := func(context.Context, Job) Result {
		(<-cancelRun)()
		return Done("ok")
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h})
	cancelRun <- lr.cancel
	lr.waitDone(t)

	if c, _, f := fs.counts(); c != 1 || f != 1 {
		t.Errorf("claims = %d, finishes = %d; want 1, 1", c, f)
	}
	fs.mu.Lock()
	second := fs.jobs[1].Status
	fs.mu.Unlock()
	if second != "queued" {
		t.Errorf("second row status = %s, want queued", second)
	}
}

func TestRunnerClaimSurvivesShutdown(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	cancelRun := make(chan context.CancelFunc, 1)
	fs.onClaim = func(n int) {
		if n == 1 {
			(<-cancelRun)() // shutdown while the claim is in flight
		}
	}
	ran := make(chan struct{}, 1)
	h := func(context.Context, Job) Result {
		ran <- struct{}{}
		return Done("ok")
	}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h})
	cancelRun <- lr.cancel
	lr.waitDone(t)

	fs.mu.Lock()
	errs := slices.Clone(fs.claimCtxErrs)
	fs.mu.Unlock()
	if len(errs) != 1 || errs[0] != nil {
		t.Errorf("claim ctx errs = %v, want [nil] (claim detached from shutdown)", errs)
	}
	select {
	case <-ran:
	default:
		t.Error("the claimed job's handler did not run")
	}
	if _, updates := fs.snapshot(); len(updates) != 1 || updates[0].Status != "succeeded" {
		t.Errorf("updates = %+v, want one succeeded", updates)
	}
}

// stopDuringReserve is a Budget whose Reserve cancels Run's ctx (a stop that
// arrives while Reserve blocks) and then grants the reservation.
type stopDuringReserve struct {
	fakeBudget
	cancel chan context.CancelFunc
}

func (b *stopDuringReserve) Reserve(ctx context.Context) (context.Context, func(), bool) {
	(<-b.cancel)()
	return b.fakeBudget.Reserve(ctx)
}

func TestRunnerNoClaimAfterStopDuringReserve(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	b := &stopDuringReserve{cancel: make(chan context.CancelFunc, 1)}
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: done("ok"), Budget: b})
	b.cancel <- lr.cancel
	lr.waitDone(t)

	if c, _, f := fs.counts(); c != 0 || f != 0 {
		t.Errorf("ClaimJob calls = %d, FinishJob calls = %d, want 0 and 0 (stop arrived during Reserve)", c, f)
	}
	if _, rel := b.state(); !slices.Equal(rel, []int{1}) {
		t.Errorf("releases = %v, want [1] (the unused reservation is given back)", rel)
	}
}

func TestRunnerClaimAfterGraceSkipsHandler(t *testing.T) {
	t.Parallel()
	fs := &fakeLaneStore{}
	fs.add(laneRow(1, KindIngestNews, testRunAt))
	lrc := make(chan *laneRun, 1)
	fs.onClaim = func(n int) {
		if n != 1 {
			return
		}
		lr := <-lrc
		lr.cancel() // stop claiming while this claim is in flight …
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) { // … and answer only after the grace ran out
			lr.logs.mu.Lock()
			expired := strings.Contains(lr.logs.b.String(), "lane shutdown grace expired")
			lr.logs.mu.Unlock()
			if expired {
				return
			}
			time.Sleep(5 * time.Millisecond) // polling interval, not a wait for work
		}
	}
	ran := make(chan struct{}, 1)
	h := func(context.Context, Job) Result { ran <- struct{}{}; return Done("ok") }
	lr := startLane(t, newTestQueue(fs), fs, RunnerConfig{Lane: LaneDefault, Workers: 1, Handler: h, Grace: 50 * time.Millisecond})
	lrc <- lr
	lr.waitDone(t)

	select {
	case <-ran:
		t.Error("the handler ran although the grace had already run out")
	default:
	}
	if got := fs.requeued(); !slices.Equal(got, []int64{1}) {
		t.Errorf("requeues = %v, want [1]", got)
	}
	if _, _, f := fs.counts(); f != 0 {
		t.Errorf("FinishJob calls = %d, want 0", f)
	}
	if n := len(findLines(lr.logs.lines(t), "job started")); n != 0 {
		t.Errorf("job started lines = %d, want 0", n)
	}
}
