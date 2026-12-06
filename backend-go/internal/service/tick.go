package service

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
)

// DueChecker is (*scheduler.Scheduler).DueCheck: enqueue every due slot,
// catch-up included (D-317). Declared here so service does not import scheduler.
type DueChecker interface {
	DueCheck(ctx context.Context) (int, error)
}

// Lanes is what a tick needs from the queue; *jobs.Queue implements it (D-350).
type Lanes interface {
	Finished() int64
	NotifyAll()
	WaitIdle(ctx context.Context, since int64, maxJobs int) (jobs.DrainStop, error)
}

// DueJobCounter counts the queued jobs due at now; *store.Store implements it.
type DueJobCounter interface {
	CountDueQueuedJobs(ctx context.Context, now time.Time) (int64, error)
}

// TickLimits bound one tick (TICK_MAX_JOBS, TICK_MAX_SECONDS; D-045).
type TickLimits struct {
	MaxJobs int
	MaxWait time.Duration
}

// stopMaxSeconds is the third stopped_by value, next to jobs.DrainIdle and
// jobs.DrainMaxJobs: the tick's own deadline, which jobs does not know.
const stopMaxSeconds = "max_seconds"

// remainingTimeout bounds the final count, on a ctx of its own: the tick's
// wait ctx may already be expired (D-353).
const remainingTimeout = 5 * time.Second

// Ticker is POST /internal/tick (D-019, D-349): run the due-check, wake both
// lanes and wait, without polling the database, until they are idle or a
// limit is hit.
type Ticker struct {
	due    DueChecker
	lanes  Lanes
	store  DueJobCounter
	clock  clock.Clock
	limits TickLimits
}

func NewTicker(d DueChecker, l Lanes, s DueJobCounter, c clock.Clock, lim TickLimits) *Ticker {
	return &Ticker{due: d, lanes: l, store: s, clock: c, limits: lim}
}

// MaxWait is TICK_MAX_SECONDS; the handler extends its write deadline by it.
func (t *Ticker) MaxWait() time.Duration { return t.limits.MaxWait }

// Tick runs one tick. processed counts every result written during the call,
// including jobs started before it and jobs of a concurrent tick (D-355);
// remaining is the number of queued jobs due when the tick ends. It returns
// domain.ErrShuttingDown once shutdown began, and the parent ctx's error when
// the caller went away. Per-schedule due-check errors are not fatal: the
// scheduler logged them and retries the slot at the next due-check.
func (t *Ticker) Tick(ctx context.Context) (domain.TickResult, error) {
	since := t.lanes.Finished()
	wctx, cancel := context.WithTimeout(ctx, t.limits.MaxWait)
	defer cancel()

	enqueued, err := t.due.DueCheck(wctx)
	var stop string
	switch {
	case errors.Is(err, domain.ErrShuttingDown):
		return domain.TickResult{}, err
	case ctx.Err() != nil:
		return domain.TickResult{}, ctx.Err()
	case wctx.Err() != nil:
		stop = stopMaxSeconds // the whole budget went to the due-check
	}

	if stop == "" {
		t.lanes.NotifyAll()
		ds, err := t.lanes.WaitIdle(wctx, since, t.limits.MaxJobs)
		switch {
		case err == nil:
			stop = string(ds)
		case errors.Is(err, context.DeadlineExceeded) && ctx.Err() == nil:
			stop = stopMaxSeconds
		default:
			return domain.TickResult{}, err
		}
	}

	processed := t.lanes.Finished() - since
	rctx, rcancel := context.WithTimeout(ctx, remainingTimeout)
	defer rcancel()
	remaining, err := t.store.CountDueQueuedJobs(rctx, t.clock.Now())
	if err != nil {
		return domain.TickResult{}, fmt.Errorf("service: tick: %w", err)
	}
	return domain.TickResult{
		Enqueued:  enqueued,
		Processed: int(processed),
		Remaining: int(remaining),
		StoppedBy: stop,
	}, nil
}
