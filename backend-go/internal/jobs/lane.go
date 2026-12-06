package jobs

import (
	"context"
	"fmt"
	"runtime/debug"
	"sync"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// notifier is a broadcast: Notify closes the current channel and replaces it, so
// every worker waiting on the old channel wakes. Never send on it (project-context).
// Java comparison: Condition.signalAll(), but waiters use select, so they can
// also wait on a timer and on shutdown at the same time.
//
// For a lane it also tracks which workers are parked (D-350): workers is the
// lane's worker count, parked how many of them finished a drain pass and wait
// on the current channel, stopped whether the lane stopped claiming. POST
// /internal/tick reads them (Queue.WaitIdle) instead of polling the jobs table.
type notifier struct {
	mu      sync.Mutex
	ch      chan struct{}
	workers int
	parked  int
	stopped bool
}

func newNotifier() *notifier {
	return &notifier{ch: make(chan struct{})}
}

func (n *notifier) Notify() {
	n.mu.Lock()
	defer n.mu.Unlock()
	close(n.ch)
	n.ch = make(chan struct{})
	// A notify makes the lane busy synchronously: every worker must drain again
	// before it counts as parked, so a tick that looks right after NotifyAll
	// cannot see "all parked" before any worker woke (D-350).
	n.parked = 0
}

// register adds k workers to the lane (NewRunner, before the lane runs).
func (n *notifier) register(k int) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.workers += k
}

// park counts a worker as parked if ch, the channel it took before its drain,
// is still the current one; after a notify it will drain again, so it does not
// count. It reports whether the worker was counted.
func (n *notifier) park(ch <-chan struct{}) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if ch != n.ch {
		return false
	}
	n.parked++
	return true
}

// stop marks the lane stopped and reports whether that changed anything.
func (n *notifier) stop() bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.stopped {
		return false
	}
	n.stopped = true
	return true
}

// idle reports whether every worker is parked (a lane without workers is idle)
// and whether the lane stopped claiming.
func (n *notifier) idle() (idle, stopped bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.workers == 0 || n.parked == n.workers, n.stopped
}

// C returns the channel the next Notify closes.
func (n *notifier) C() <-chan struct{} {
	n.mu.Lock()
	defer n.mu.Unlock()
	return n.ch
}

// LaneStore is what a lane's workers read from the database (consumer-defined,
// D-077 style); *store.Store implements it. Results are written through Queue.Finish.
type LaneStore interface {
	ClaimJob(ctx context.Context, p store.ClaimParams) (store.Job, bool, error)
	NextJobRunAt(ctx context.Context, lane string) (time.Time, bool, error)
}

// Budget is called before every claim (D-077, D-280). Epic 6's AIBudget
// implements it for the analysis lane; nil means no hook.
// Java comparison: a port interface owned by the consumer (hexagonal
// architecture); the implementing package imports jobs, never the reverse.
type Budget interface {
	// Reserve reserves room for one job. ok=false refuses. On ok, the claimed
	// job's handler runs under a ctx derived from rctx — its values (Epic 6
	// carries the reservation in them), not its cancellation or deadline, which
	// the handler ctx replaces (D-278); release is called by the lane only when
	// no handler ran.
	Reserve(ctx context.Context) (rctx context.Context, release func(), ok bool)
	// Refused is called once per refusal, before the worker waits again
	// (Epic 6: the lane-wide budget deferral). It must leave no due queued job
	// in the lane (move them to a future run_at): the worker then arms the
	// timer from the DB, and a due row would re-arm at now + minRearm, so every
	// worker would poll the DB once a second until the budget allows a claim.
	Refused(ctx context.Context)
}

// RunnerConfig configures one lane's workers.
type RunnerConfig struct {
	Lane    Lane
	Workers int           // >= 1
	Handler Handler       // required; main passes Registry.Handle
	Budget  Budget        // nil: no hook
	Grace   time.Duration // 0 → ShutdownGrace; < 0 → NewRunner error
}

// Runner runs one lane's workers. Build it with Queue.NewRunner.
type Runner struct {
	q       *Queue
	store   LaneStore
	lane    Lane
	order   store.ClaimOrder
	workers int
	handler Handler
	budget  Budget
	grace   time.Duration
	timer   *laneTimer
}

// ShutdownGrace is how long handlers still running when the lane stops
// claiming get to finish before they are cancelled (architecture
// "Graceful shutdown"); main passes it to every Runner.
const ShutdownGrace = 20 * time.Second

const (
	minRearm   = 1 * time.Second  // a due row another worker is claiming: look again shortly, never spin (D-276)
	errorRearm = 30 * time.Second // a DB error: look again later instead of stranding due jobs (D-276)

	// finishTimeout bounds the result write, detached from shutdown (D-278;
	// the same bound as D-093's interrupted write).
	finishTimeout = 5 * time.Second

	// claimTimeout bounds a claim that shutdown no longer cancels (DW-75 a, D-298).
	claimTimeout = 5 * time.Second
)

// NewRunner builds the workers of one lane. The analysis lane claims the
// newest article first, the default lane the oldest run_at first (D-066).
func (q *Queue) NewRunner(s LaneStore, cfg RunnerConfig) (*Runner, error) {
	var order store.ClaimOrder
	switch cfg.Lane {
	case LaneAnalysis:
		order = store.ClaimBySortAtDesc
	case LaneDefault:
		order = store.ClaimByRunAt
	default:
		return nil, fmt.Errorf("jobs: new runner: unknown lane %q", cfg.Lane)
	}
	if cfg.Workers < 1 {
		return nil, fmt.Errorf("jobs: new runner %s: workers %d, want >= 1", cfg.Lane, cfg.Workers)
	}
	if cfg.Handler == nil {
		return nil, fmt.Errorf("jobs: new runner %s: nil handler", cfg.Lane)
	}
	if s == nil {
		return nil, fmt.Errorf("jobs: new runner %s: nil store", cfg.Lane)
	}
	if cfg.Grace < 0 {
		return nil, fmt.Errorf("jobs: new runner %s: grace %s, want >= 0", cfg.Lane, cfg.Grace)
	}
	grace := cfg.Grace
	if grace == 0 {
		grace = ShutdownGrace
	}
	lane := cfg.Lane
	q.notifiers[lane].register(cfg.Workers)
	return &Runner{
		q:       q,
		store:   s,
		lane:    lane,
		order:   order,
		workers: cfg.Workers,
		handler: cfg.Handler,
		budget:  cfg.Budget,
		grace:   grace,
		timer:   newLaneTimer(func() { q.Notify(lane) }),
	}, nil
}

// Run starts the lane's workers and blocks until ctx is cancelled and every
// worker has returned (no worker outlives Run; a lane-timer callback that was
// already firing may still call the lane's Notify afterwards, which is
// harmless). Cancelling ctx means "stop claiming": a waiting worker returns
// at once; a handler already running gets the grace to finish and its result
// is written; when the grace runs out the lane cancels the handlers still
// running and re-queues their jobs as interrupted (D-093, D-295).
// Java comparison: ExecutorService.shutdown() → awaitTermination(grace) →
// shutdownNow(); a cancelled ctx is Go's cooperative Thread.interrupt().
// A handler that ignores cancellation keeps Run waiting (a handler bug; a
// second signal force-quits, DW-76).
func (r *Runner) Run(ctx context.Context) {
	// abort cancels the handlers still running when the grace runs out. It
	// keeps ctx's values (logger) but not its cancellation.
	abort, cancelAbort := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelAbort()
	var wg sync.WaitGroup
	for i := 1; i <= r.workers; i++ {
		worker := fmt.Sprintf("%s-%d", r.lane, i)
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.work(ctx, abort, worker)
		}()
	}
	// Owned by Run, which waits for stopped before returning.
	stopped := make(chan struct{})
	go func() {
		wg.Wait()
		close(stopped)
	}()

	<-ctx.Done() // stop claiming: workers return once their current job is written
	// Before the grace: a waiting POST /internal/tick answers 503 now instead
	// of waiting for the handlers still running (D-356).
	r.q.laneStopped(r.lane)
	grace := time.NewTimer(r.grace)
	defer grace.Stop()
	select {
	case <-stopped:
	case <-grace.C:
		logx.From(ctx).Warn("lane shutdown grace expired", logx.KeyLane, string(r.lane))
		cancelAbort()
		<-stopped
	}
	r.timer.stop()
}

// work is one worker: drain, then block until notified (enqueue, lane timer)
// or shut down. While blocked it makes no DB call.
func (r *Runner) work(ctx, abort context.Context, worker string) {
	for {
		// Take the channel before looking for work: a notify that arrives
		// during the drain closes this channel, so the select below returns at
		// once and the worker drains again instead of missing the job (D-037).
		ch := r.q.Notified(r.lane)
		r.drain(ctx, abort, worker)
		r.q.park(r.lane, ch)
		select {
		case <-ctx.Done():
			return
		case <-ch:
		}
	}
}

// drain claims and runs due jobs until none is due, then arms the lane timer
// from the database (the next run_at is never kept only in memory). abort is
// passed through to runJob (Run's grace-expired signal).
func (r *Runner) drain(ctx, abort context.Context, worker string) {
	logger := logx.From(ctx)
	for ctx.Err() == nil {
		parent, release := ctx, func() {}
		if r.budget != nil {
			rctx, rel, ok := r.budget.Reserve(ctx)
			if !ok {
				r.budget.Refused(ctx)
				break
			}
			// A nil rctx or release ("nothing to carry or give back") must not
			// panic the worker outside the handler's recover.
			if rctx != nil {
				parent = rctx
			}
			if rel != nil {
				release = rel
			}
			// Reserve may block; a stop that arrived meanwhile must not start a
			// claim on the detached ctx below.
			if ctx.Err() != nil {
				release()
				break
			}
		}
		// Detached from shutdown (DW-75 a, D-298): cancelling a claim in flight
		// would not undo an UPDATE the server may already have committed, and
		// the row would stay running until the next boot. No claim starts after
		// ctx is cancelled (the loop condition); one in flight completes and its
		// job runs under the grace.
		cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
		row, claimed, err := r.store.ClaimJob(cctx, store.ClaimParams{
			Lane: string(r.lane), Worker: worker, Order: r.order, Now: r.q.clock.Now(),
		})
		ccancel()
		if err != nil {
			release()
			logger.Warn("job claim failed", logx.KeyLane, string(r.lane), logx.KeyErr, err.Error())
			if ctx.Err() != nil {
				return // shutting down: no re-arm
			}
			r.armAt(ctx, r.q.clock.Now().Add(errorRearm))
			return
		}
		if !claimed {
			release()
			break
		}
		r.runJob(ctx, abort, parent, row, release)
	}
	if ctx.Err() != nil {
		return
	}
	at, ok, err := r.store.NextJobRunAt(ctx, string(r.lane))
	switch {
	case err != nil && ctx.Err() == nil:
		logger.Warn("lane timer lookup failed", logx.KeyLane, string(r.lane), logx.KeyErr, err.Error())
		r.armAt(ctx, r.q.clock.Now().Add(errorRearm))
	case err != nil:
		return
	case !ok:
		logger.Debug("lane idle", logx.KeyLane, string(r.lane))
	default:
		r.armAt(ctx, at)
	}
}

// armAt arms the lane timer for at (earliest wins) and logs when it changed.
func (r *Runner) armAt(ctx context.Context, at time.Time) {
	armedAt, changed := r.timer.arm(at, r.q.clock.Now())
	if changed {
		logx.From(ctx).Debug("lane timer armed", logx.KeyLane, string(r.lane), logx.KeyNextRunAt, armedAt.UTC())
	}
}

// runJob runs one claimed row and writes its result. ctx is Run's ctx; abort
// is cancelled when the shutdown grace runs out; parent is the ctx the
// handler's ctx derives from (the budget's rctx, or ctx); release gives the
// budget reservation back and is called only when no handler runs.
func (r *Runner) runJob(ctx, abort, parent context.Context, row store.Job, release func()) {
	job, err := JobFromRow(row)
	var timeout time.Duration
	if err == nil {
		var ok bool
		if timeout, ok = timeoutOf(job.Kind); !ok {
			// A kind added to LaneOf but not to timeoutOf: never hand the
			// handler an already-expired ctx (WithTimeout(…, 0)).
			err = fmt.Errorf("jobs: job %d: no timeout for kind %q", row.ID, row.Kind)
		}
	}
	if err != nil {
		// A row the queue cannot run (unknown kind, wrong lane, no timeout):
		// retrying cannot help, so it is written dead without calling the
		// handler (D-281).
		release()
		job = Job{
			ID: row.ID, Kind: Kind(row.Kind), Lane: r.lane, Key: row.IdempotencyKey, Payload: row.Payload,
			Attempts: row.Attempts, MaxAttempts: row.MaxAttempts, Deferrals: row.Deferrals, RunAt: row.RunAt,
		}
		if row.RequestID != nil {
			job.RequestID = *row.RequestID
		}
		r.finish(logContext(ctx, job), job, Permanent(err), time.Time{})
		return
	}

	jctx := logContext(parent, job)
	start := r.q.clock.Now()
	// A claim in flight when the grace ran out returns with abort already
	// done: re-queue the job without starting a handler that would be
	// cancelled at once (AfterFunc runs cancel on its own goroutine, so the
	// handler could begin work first).
	if abort.Err() != nil {
		release()
		r.interrupt(jctx, job, start)
		return
	}
	logx.From(jctx).Info("job started")

	// The handler's ctx keeps the log attributes and the budget's values but not
	// Run's cancellation (WithoutCancel ≈ copying the MDC to a task that is not
	// interrupted with its parent); its deadline is the kind's timeout (D-278).
	hctx, cancel := context.WithTimeout(context.WithoutCancel(jctx), timeout)
	// Shutdown after the grace cancels the handler too (D-295). AfterFunc
	// registers cancel to run when abort is done, starting no goroutine
	// before that; stop() unregisters it and reports false if it already ran.
	stopAbort := context.AfterFunc(abort, cancel)
	res := r.call(hctx, job)
	aborted := !stopAbort() // the abort fired before the handler returned
	cancel()
	// Done wins: the work committed, re-running it would repeat it. Any other
	// result after the abort is most likely caused by it (D-093, D-295).
	if aborted && !res.isDone() {
		r.interrupt(jctx, job, start)
		return
	}
	r.finish(jctx, job, res, start)
}

// interrupt re-queues a job cancelled by shutdown (D-093) on a ctx detached
// from shutdown and bounded like finish. A failed write leaves the row
// running until the next boot's Recover (D-296).
func (r *Runner) interrupt(jctx context.Context, job Job, start time.Time) {
	ictx, icancel := context.WithTimeout(context.WithoutCancel(jctx), finishTimeout)
	err := r.q.interrupt(ictx, job)
	icancel()
	if err != nil {
		logx.From(jctx).Error("job interrupt failed", logx.KeyErr, err.Error())
		return
	}
	logx.From(jctx).Info("job finished", logx.KeyOutcome, OutcomeInterrupted, logx.KeyDurationMS, r.q.clock.Now().Sub(start).Milliseconds())
}

// call runs the handler, turning a panic into a Retry (D-281). recover only
// works in a deferred func of the goroutine that panicked, so it lives here,
// around each job ≈ try { … } catch (Throwable t) in a Java worker thread.
func (r *Runner) call(ctx context.Context, job Job) (res Result) {
	defer func() {
		if p := recover(); p != nil {
			logx.From(ctx).Error("job handler panicked", logx.KeyErr, fmt.Sprint(p), logx.KeyStack, string(debug.Stack()))
			res = Retry(fmt.Errorf("jobs: handler panic: %v", p))
		}
	}()
	return r.handler(ctx, job)
}

// finish writes res on a ctx detached from shutdown and bounded by
// finishTimeout. start zero: no handler ran, so no "job finished" line.
// A failed write leaves the row running until the next boot's Recover
// re-queues it, counting the attempt (D-296); it is not retried here.
func (r *Runner) finish(jctx context.Context, job Job, res Result, start time.Time) {
	fctx, fcancel := context.WithTimeout(context.WithoutCancel(jctx), finishTimeout)
	tr, err := r.q.Finish(fctx, job, res)
	fcancel()
	logger := logx.From(jctx)
	if err != nil {
		logger.Error("job finish failed", logx.KeyErr, err.Error())
		return
	}
	if start.IsZero() {
		return
	}
	logger.Info("job finished", logx.KeyOutcome, logOutcome(tr), logx.KeyDurationMS, r.q.clock.Now().Sub(start).Milliseconds())
}

// logOutcome is the outcome of the "job finished" line (D-282): the row's
// outcome, or what happened when the result set none.
func logOutcome(tr Transition) string {
	switch {
	case tr.Outcome != "":
		return tr.Outcome
	case tr.Status == StatusQueued:
		return "retry"
	case tr.Status == StatusSucceeded:
		return "succeeded"
	default:
		return string(tr.Status)
	}
}

// laneTimer is the lane's DB-armed timer (D-037): when it fires it broadcasts
// the lane notify, so every worker of the lane wakes (a timer channel would
// wake only one).
type laneTimer struct {
	mu       sync.Mutex
	t        *time.Timer // time.AfterFunc(…, fired); created stopped
	deadline time.Time   // zero: not armed
	fire     func()
}

func newLaneTimer(fire func()) *laneTimer {
	lt := &laneTimer{fire: fire}
	lt.t = time.AfterFunc(time.Hour, lt.fired)
	lt.t.Stop()
	return lt
}

// fired runs on the timer's own goroutine. fire is called without holding mu,
// so a worker arming the timer meanwhile never waits on the notify.
func (lt *laneTimer) fired() {
	lt.mu.Lock()
	lt.deadline = time.Time{}
	lt.mu.Unlock()
	lt.fire()
}

// arm sets the timer for at unless an earlier deadline is pending (earliest
// wins, D-276; a pending deadline already in the past does not count). An at that is not after now becomes now + minRearm: the row is
// being claimed by another worker, so look again shortly instead of spinning.
func (lt *laneTimer) arm(at, now time.Time) (armedAt time.Time, changed bool) {
	if !at.After(now) {
		at = now.Add(minRearm)
	}
	lt.mu.Lock()
	defer lt.mu.Unlock()
	// A deadline that is not after now is stale: the wall clock stepped forward
	// or the host was suspended (AfterFunc counts monotonic time, at.Sub(now)
	// wall time), so the pending timer may fire much later than it says. It must
	// not keep a later, real target from being armed.
	if !lt.deadline.IsZero() && lt.deadline.After(now) && !at.Before(lt.deadline) {
		return lt.deadline, false
	}
	lt.deadline = at
	// Go >= 1.23 timers: Reset needs no Stop-and-drain first (project-context).
	lt.t.Reset(at.Sub(now))
	return at, true
}

func (lt *laneTimer) stop() {
	lt.mu.Lock()
	defer lt.mu.Unlock()
	lt.t.Stop()
	lt.deadline = time.Time{}
}
