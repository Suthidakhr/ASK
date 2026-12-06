package jobs

import (
	"context"
	"fmt"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// DrainStop says why WaitIdle returned without an error.
type DrainStop string

const (
	DrainIdle    DrainStop = "idle"     // every worker of both lanes is parked
	DrainMaxJobs DrainStop = "max_jobs" // maxJobs results were written since the baseline
)

// laneOrder is the fixed order WaitIdle looks at the lanes in.
var laneOrder = [...]Lane{LaneDefault, LaneAnalysis}

// Finished is the number of results Finish has written since the queue was
// built: any result (succeeded, retry, deferral, dead), not an interrupted
// re-queue and not a failed write (D-351). Take it as a baseline before a
// tick; the difference afterwards is what the tick saw processed.
func (q *Queue) Finished() int64 {
	return q.finished.Load()
}

// NotifyAll wakes every worker of both lanes (POST /internal/tick, D-019).
func (q *Queue) NotifyAll() {
	for _, l := range laneOrder {
		q.Notify(l)
	}
}

// WaitIdle blocks until every worker of both lanes is parked (DrainIdle), or
// maxJobs results were written since the baseline since (DrainMaxJobs), or a
// lane stopped claiming (domain.ErrShuttingDown), or ctx is done (ctx.Err(),
// unwrapped, so the caller can tell a deadline from a cancel). It makes no DB
// call and starts no goroutine or timer: it re-checks the predicate after
// every activity broadcast (a finish, a park, a lane stop) on the caller's
// goroutine (D-350).
// Java comparison: condition.await() on a ReentrantLock, re-checking the
// predicate after each signalAll() — like polling Spring Batch's JobExplorer
// until the step is done, minus the polling.
func (q *Queue) WaitIdle(ctx context.Context, since int64, maxJobs int) (DrainStop, error) {
	for {
		// Take the channel before checking, so a change between the check and
		// the wait closes it and is not missed.
		ch := q.activity.C()
		allIdle := true
		for _, l := range laneOrder {
			idle, stopped := q.notifiers[l].idle()
			if stopped {
				return "", fmt.Errorf("jobs: wait idle: %w", domain.ErrShuttingDown)
			}
			allIdle = allIdle && idle
		}
		if allIdle {
			// The lanes are read one after the other: a handler of the lane read
			// last may have enqueued into a lane already read as idle, then
			// finished and parked. Its finish closed ch, so look again (D-364).
			select {
			case <-ch:
				continue
			default:
			}
			return DrainIdle, nil
		}
		if q.Finished()-since >= int64(maxJobs) {
			return DrainMaxJobs, nil
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return "", ctx.Err()
		}
	}
}

// park counts a worker of lane l as parked on ch and, if it counted, tells
// WaitIdle to look again.
func (q *Queue) park(l Lane, ch <-chan struct{}) {
	if q.notifiers[l].park(ch) {
		q.activity.Notify()
	}
}

// laneStopped marks lane l stopped (its Runner's ctx is done) and tells
// WaitIdle once.
func (q *Queue) laneStopped(l Lane) {
	if q.notifiers[l].stop() {
		q.activity.Notify()
	}
}
