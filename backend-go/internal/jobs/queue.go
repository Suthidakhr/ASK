// Package jobs is the durable job queue: rows in PostgreSQL, enqueued inside the caller's transaction, lanes woken only after COMMIT. It knows nothing about news.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync/atomic"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// Store is what Queue needs from the database; *store.Store implements it (D-077 style, consumer-defined).
type Store interface {
	InsertJob(ctx context.Context, tx store.Tx, j store.NewJob) (id int64, inserted bool, err error)
	FinishJob(ctx context.Context, u store.JobUpdate) error
	RequeueInterruptedJob(ctx context.Context, id int64, now time.Time) error
}

// RecoveryStore is what boot recovery needs (consumer-defined); *store.Store implements it.
type RecoveryStore interface {
	RecoverRunningJobs(ctx context.Context, now time.Time) ([]store.Job, error)
}

// Spec describes a job to enqueue. Build it with the constructors in
// payloads.go (IngestNews, AnalyzeArticle, …) so keys and payloads stay fixed.
type Spec struct {
	Kind        Kind
	Key         string
	Payload     any       // marshalled to a JSON object with "v" >= 1
	RunAt       time.Time // zero → clock now
	SortAt      time.Time // zero → RunAt
	MaxAttempts int
}

// Job is a claimed job as handlers see it.
type Job struct {
	ID                               int64
	Kind                             Kind
	Lane                             Lane
	Key                              string
	Payload                          json.RawMessage
	Attempts, MaxAttempts, Deferrals int
	RunAt                            time.Time
	RequestID                        string
}

// Queue enqueues jobs and writes their results. Build one in main.go and
// share it (≈ a Spring singleton bean); it holds no per-request state.
type Queue struct {
	store        Store
	clock        clock.Clock
	maxDeferrals int
	randN        func(int64) int64 // rand.Int64N (math/rand/v2, goroutine-safe); tests inject a seeded source
	notifiers    map[Lane]*notifier
	finished     atomic.Int64 // results written by Finish (D-351)
	activity     *notifier    // broadcast after every finish, park and lane stop (D-350)
}

func NewQueue(s Store, c clock.Clock, maxDeferrals int) (*Queue, error) {
	if s == nil {
		return nil, errors.New("jobs: new queue: nil store")
	}
	// Every Defer would otherwise kill the job (config already bounds 1–1000).
	if maxDeferrals < 1 {
		return nil, fmt.Errorf("jobs: new queue: max deferrals %d, want >= 1", maxDeferrals)
	}
	return &Queue{
		store:        s,
		clock:        c,
		maxDeferrals: maxDeferrals,
		randN:        rand.Int64N,
		notifiers: map[Lane]*notifier{
			LaneAnalysis: newNotifier(),
			LaneDefault:  newNotifier(),
		},
		activity: newNotifier(),
	}, nil
}

// Enqueue inserts the job in tx, the caller's transaction (transactional
// outbox, D-014): the job exists if and only if the caller's data commits.
// The lane is notified only after COMMIT, through tx.AfterCommit, so a worker
// never wakes before the row is visible (D-037). inserted is false, with no
// error, when the same kind + key was already enqueued (NFR-R01). The
// dev-only kind noop is refused: only the walkthrough's SQL creates it (D-366).
func (q *Queue) Enqueue(ctx context.Context, tx store.Tx, spec Spec) (inserted bool, err error) {
	nj, lane, err := q.prepare(ctx, spec)
	if err != nil {
		return false, err
	}
	id, inserted, err := q.store.InsertJob(ctx, tx, nj)
	if err != nil {
		return false, fmt.Errorf("jobs: enqueue %s: %w", spec.Kind, err)
	}
	if !inserted {
		return false, nil
	}
	tx.AfterCommit(func() {
		q.Notify(lane)
		logx.From(ctx).Debug("job enqueued", logx.KeyJobID, id, logx.KeyJobKind, string(spec.Kind), logx.KeyLane, string(lane))
	})
	return true, nil
}

// prepare validates spec and builds the row to insert. It is pure (no DB),
// so it is unit-tested without a transaction (store.Tx is sealed, D-253).
func (q *Queue) prepare(ctx context.Context, spec Spec) (store.NewJob, Lane, error) {
	lane, ok := LaneOf(spec.Kind)
	if !ok {
		return store.NewJob{}, "", fmt.Errorf("jobs: enqueue: unknown kind %q", spec.Kind)
	}
	if spec.Kind == KindNoop {
		return store.NewJob{}, "", fmt.Errorf("jobs: enqueue %s: dev-only kind, created only by hand-written SQL (Story 4.7)", spec.Kind)
	}
	if spec.Key == "" {
		return store.NewJob{}, "", fmt.Errorf("jobs: enqueue %s: empty idempotency key", spec.Kind)
	}
	if spec.MaxAttempts < 1 {
		return store.NewJob{}, "", fmt.Errorf("jobs: enqueue %s: max attempts %d, want >= 1", spec.Kind, spec.MaxAttempts)
	}
	payload, err := encodePayload(spec.Payload)
	if err != nil {
		return store.NewJob{}, "", fmt.Errorf("jobs: enqueue %s: %w", spec.Kind, err)
	}
	now := q.clock.Now()
	runAt := spec.RunAt
	if runAt.IsZero() {
		runAt = now
	}
	sortAt := spec.SortAt
	if sortAt.IsZero() {
		sortAt = runAt
	}
	return store.NewJob{
		Kind:           string(spec.Kind),
		Lane:           string(lane),
		IdempotencyKey: spec.Key,
		Payload:        payload,
		MaxAttempts:    spec.MaxAttempts,
		RunAt:          runAt,
		SortAt:         sortAt,
		Now:            now,
		RequestID:      logx.RequestID(ctx),
	}, lane, nil
}

// encodePayload marshals p and checks it is a JSON object with an integer
// "v" >= 1 (versioned payloads, D-254).
func encodePayload(p any) ([]byte, error) {
	b, err := json.Marshal(p)
	if err != nil {
		return nil, fmt.Errorf("payload: %w", err)
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(b, &obj); err != nil || obj == nil {
		return nil, errors.New("payload: not a JSON object")
	}
	rawV, ok := obj["v"]
	if !ok {
		return nil, errors.New(`payload: missing "v"`)
	}
	var v int
	if err := json.Unmarshal(rawV, &v); err != nil || v < 1 {
		return nil, fmt.Errorf(`payload: "v" = %s, want an integer >= 1`, rawV)
	}
	return b, nil
}

// Finish writes the handler's result to the job's row (it must still be
// running) and logs retries, deferrals and dead jobs. ctx should carry the
// job's log attributes (logContext). It returns the transition written.
// A result that cannot be applied (a RetryWith patch that cannot be merged
// into the payload) is written as Permanent with that error, so the job never
// stays running because of a bad result (D-279); the only error returned is
// the store's.
func (q *Queue) Finish(ctx context.Context, job Job, r Result) (Transition, error) {
	r = r.orPermanent()
	now := q.clock.Now()
	tr, err := next(job, r, now, q.maxDeferrals, q.randN)
	if err != nil {
		r = Permanent(err)
		tr, _ = next(job, r, now, q.maxDeferrals, q.randN) // Permanent never fails
	}
	err = q.store.FinishJob(ctx, store.JobUpdate{
		ID:         job.ID,
		Status:     string(tr.Status),
		Attempts:   tr.Attempts,
		Deferrals:  tr.Deferrals,
		RunAt:      tr.RunAt,
		Payload:    tr.Payload,
		Outcome:    tr.Outcome,
		LastError:  tr.LastError,
		FinishedAt: tr.FinishedAt,
		Now:        now,
	})
	if err != nil {
		return Transition{}, fmt.Errorf("jobs: finish job %d: %w", job.ID, err)
	}
	q.finished.Add(1)
	q.activity.Notify()

	logger := logx.From(ctx)
	switch {
	case tr.Status == StatusDead:
		args := []any{logx.KeyOutcome, tr.Outcome}
		// Log err whenever this result wrote one (also Retry(nil) → "unspecified
		// error"), so the line matches last_error; a deferral_limit death has none.
		if tr.LastError != "" {
			args = append(args, logx.KeyErr, tr.LastError)
		}
		logger.Error("job dead", args...)
	case tr.Status == StatusQueued && r.kind == resultDefer:
		logger.Warn("job deferred", logx.KeyOutcome, tr.Outcome)
	case tr.Status == StatusQueued:
		logger.Warn("job retry scheduled", logx.KeyErr, tr.LastError)
	}
	return tr, nil
}

// Recover is boot recovery (D-092, D-296): one statement re-queues every
// running job left by the previous process, counting the lost run as an
// attempt, and kills the ones that reach max_attempts. Call it before any
// Runner of this process starts (D-297). It does not notify: main notifies
// both lanes after the runners start. A DB error fails the boot.
func (q *Queue) Recover(ctx context.Context, s RecoveryStore) (int, error) {
	rows, err := s.RecoverRunningJobs(ctx, q.clock.Now())
	if err != nil {
		return 0, fmt.Errorf("jobs: boot recovery: %w", err)
	}
	for _, row := range rows {
		// Not logContext: attempt here names the attempt that was lost (the
		// row's new attempts), not the next one.
		args := []any{logx.KeyJobID, row.ID, logx.KeyJobKind, row.Kind, logx.KeyLane, row.Lane, logx.KeyAttempt, row.Attempts}
		if row.RequestID != nil {
			args = append(args, logx.KeyRequestID, *row.RequestID)
		}
		logger := logx.From(ctx).With(args...)
		if row.Status == string(StatusDead) {
			lastErr := ""
			if row.LastError != nil {
				lastErr = *row.LastError
			}
			logger.Error("job dead", logx.KeyOutcome, OutcomeFailed, logx.KeyErr, lastErr)
			continue
		}
		logger.Warn("job recovered")
	}
	return len(rows), nil
}

// interrupt re-queues a job cancelled by shutdown (D-093): run_at = now, no
// attempt used. ctx carries the job's log attributes (logContext).
func (q *Queue) interrupt(ctx context.Context, job Job) error {
	if err := q.store.RequeueInterruptedJob(ctx, job.ID, q.clock.Now()); err != nil {
		return fmt.Errorf("jobs: interrupt job %d: %w", job.ID, err)
	}
	logx.From(ctx).Warn("job interrupted", logx.KeyOutcome, OutcomeInterrupted)
	return nil
}

// Notify wakes every worker waiting on lane l. An unknown lane is a no-op.
func (q *Queue) Notify(l Lane) {
	if n, ok := q.notifiers[l]; ok {
		n.Notify()
	}
}

// Notified returns the channel the next Notify of lane l closes; nil for an
// unknown lane. Take it before looking for work, then wait on it, so a notify
// in between is not lost.
func (q *Queue) Notified(l Lane) <-chan struct{} {
	if n, ok := q.notifiers[l]; ok {
		return n.C()
	}
	return nil
}

// JobFromRow converts a claimed row into the handler's view.
func JobFromRow(r store.Job) (Job, error) {
	kind := Kind(r.Kind)
	lane, ok := LaneOf(kind)
	if !ok {
		return Job{}, fmt.Errorf("jobs: job %d: unknown kind %q", r.ID, r.Kind)
	}
	// The lane is derived from the kind at enqueue; a row edited by hand onto
	// another lane would run in the wrong pool (ordering, budget), so refuse it.
	if Lane(r.Lane) != lane {
		return Job{}, fmt.Errorf("jobs: job %d: kind %q is on lane %q, want %q", r.ID, r.Kind, r.Lane, lane)
	}
	j := Job{
		ID:          r.ID,
		Kind:        kind,
		Lane:        lane,
		Key:         r.IdempotencyKey,
		Payload:     json.RawMessage(r.Payload),
		Attempts:    r.Attempts,
		MaxAttempts: r.MaxAttempts,
		Deferrals:   r.Deferrals,
		RunAt:       r.RunAt,
	}
	if r.RequestID != nil {
		j.RequestID = *r.RequestID
	}
	return j, nil
}

// logContext adds the job's attributes to ctx's logger, so every line a
// handler logs can be found by job_id (and by the request that enqueued it).
func logContext(ctx context.Context, j Job) context.Context {
	args := []any{
		logx.KeyJobID, j.ID,
		logx.KeyJobKind, string(j.Kind),
		logx.KeyLane, string(j.Lane),
		logx.KeyAttempt, j.Attempts + 1,
	}
	if j.RequestID != "" {
		args = append(args, logx.KeyRequestID, j.RequestID)
	}
	return logx.With(ctx, args...)
}
