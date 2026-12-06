package store

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"math"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// NewJob is one jobs row to insert. Payload is a JSON object. RequestID "" → NULL.
type NewJob struct {
	Kind, Lane, IdempotencyKey string
	Payload                    []byte
	MaxAttempts                int
	RunAt, SortAt, Now         time.Time
	RequestID                  string
}

// JobUpdate is a handler result to write. Outcome "" → NULL; LastError "" → keep
// the stored value; FinishedAt zero → NULL.
type JobUpdate struct {
	ID                  int64
	Status              string
	Attempts, Deferrals int
	RunAt               time.Time
	Payload             []byte
	Outcome, LastError  string
	FinishedAt, Now     time.Time
}

// Job is a full jobs row; nullable columns are pointers.
type Job struct {
	ID                                      int64
	Kind, Lane, IdempotencyKey, Status      string
	Payload                                 []byte
	Attempts, MaxAttempts, Deferrals        int
	RunAt, SortAt, CreatedAt, UpdatedAt     time.Time
	LockedAt, FinishedAt                    *time.Time
	LockedBy, LastError, Outcome, RequestID *string
}

// InsertJob enqueues j inside tx. inserted is false, with no error and id 0,
// when a row with the same kind and idempotency key exists (D-014); the
// transaction stays usable.
func (s *Store) InsertJob(ctx context.Context, t Tx, j NewJob) (id int64, inserted bool, err error) {
	maxAttempts, err := int32Of(j.MaxAttempts)
	if err != nil {
		return 0, false, fmt.Errorf("store: insert job %s/%s: max attempts: %w", j.Kind, j.IdempotencyKey, err)
	}
	id, err = s.q.WithTx(t.conn()).InsertJob(ctx, sqlc.InsertJobParams{
		Kind:           j.Kind,
		Lane:           j.Lane,
		Payload:        string(j.Payload),
		IdempotencyKey: j.IdempotencyKey,
		MaxAttempts:    maxAttempts,
		RunAt:          timestamptz(j.RunAt),
		SortAt:         timestamptz(j.SortAt),
		RequestID:      nullText(j.RequestID),
		Now:            timestamptz(j.Now),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, fmt.Errorf("store: insert job %s/%s: %w", j.Kind, j.IdempotencyKey, err)
	}
	return id, true, nil
}

// FinishJob writes a handler result to a running job. A job that is not
// running (or does not exist) is an error matching domain.ErrConflict.
func (s *Store) FinishJob(ctx context.Context, u JobUpdate) error {
	attempts, err := int32Of(u.Attempts)
	if err != nil {
		return fmt.Errorf("store: finish job %d: attempts: %w", u.ID, err)
	}
	deferrals, err := int32Of(u.Deferrals)
	if err != nil {
		return fmt.Errorf("store: finish job %d: deferrals: %w", u.ID, err)
	}
	var finishedAt pgtype.Timestamptz
	if !u.FinishedAt.IsZero() {
		finishedAt = timestamptz(u.FinishedAt)
	}
	n, err := s.q.FinishJob(ctx, sqlc.FinishJobParams{
		Status:     u.Status,
		Attempts:   attempts,
		Deferrals:  deferrals,
		RunAt:      timestamptz(u.RunAt),
		Payload:    string(u.Payload),
		Outcome:    nullText(u.Outcome),
		LastError:  nullText(u.LastError),
		FinishedAt: finishedAt,
		Now:        timestamptz(u.Now),
		ID:         u.ID,
	})
	if err != nil {
		return fmt.Errorf("store: finish job %d: %w", u.ID, err)
	}
	if n == 0 {
		return fmt.Errorf("store: finish job %d: not running: %w", u.ID, domain.ErrConflict)
	}
	return nil
}

// GetJob returns one jobs row, or an error matching domain.ErrNotFound.
func (s *Store) GetJob(ctx context.Context, id int64) (Job, error) {
	r, err := s.q.GetJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, fmt.Errorf("store: get job %d: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return Job{}, fmt.Errorf("store: get job %d: %w", id, err)
	}
	return jobFromRow(r), nil
}

// jobFromRow maps a generated jobs row to Job (times in UTC, NULLs as nil).
func jobFromRow(r sqlc.Job) Job {
	return Job{
		ID:             r.ID,
		Kind:           r.Kind,
		Lane:           r.Lane,
		IdempotencyKey: r.IdempotencyKey,
		Status:         r.Status,
		Payload:        r.Payload,
		Attempts:       int(r.Attempts),
		MaxAttempts:    int(r.MaxAttempts),
		Deferrals:      int(r.Deferrals),
		RunAt:          r.RunAt.Time.UTC(),
		SortAt:         r.SortAt.Time.UTC(),
		CreatedAt:      r.CreatedAt.Time.UTC(),
		UpdatedAt:      r.UpdatedAt.Time.UTC(),
		LockedAt:       timePtr(r.LockedAt),
		FinishedAt:     timePtr(r.FinishedAt),
		LockedBy:       textPtr(r.LockedBy),
		LastError:      textPtr(r.LastError),
		Outcome:        textPtr(r.Outcome),
		RequestID:      textPtr(r.RequestID),
	}
}

// ClaimOrder is the order a lane claims due jobs in (D-066).
type ClaimOrder int

const (
	ClaimByRunAt      ClaimOrder = iota + 1 // default lane: oldest run_at first
	ClaimBySortAtDesc                       // analysis lane: newest sort_at first
)

// ClaimParams selects one due job. Now is the claim time from the caller's clock.
type ClaimParams struct {
	Lane, Worker string
	Order        ClaimOrder
	Now          time.Time
}

// ClaimJob moves one due queued job of p.Lane to running, leased to p.Worker
// (locked_at = locked_by set, attempts unchanged, D-072), and returns it.
// claimed is false, with no error, when nothing is due. A row another
// transaction holds is skipped, not waited for (FOR UPDATE SKIP LOCKED). One
// autocommit statement on the pool: the claim is visible as soon as it returns.
func (s *Store) ClaimJob(ctx context.Context, p ClaimParams) (job Job, claimed bool, err error) {
	now := timestamptz(p.Now)
	worker := nullText(p.Worker)
	var r sqlc.Job
	switch p.Order {
	case ClaimByRunAt:
		r, err = s.q.ClaimJobByRunAt(ctx, sqlc.ClaimJobByRunAtParams{Now: now, Worker: worker, Lane: p.Lane})
	case ClaimBySortAtDesc:
		r, err = s.q.ClaimJobBySortAt(ctx, sqlc.ClaimJobBySortAtParams{Now: now, Worker: worker, Lane: p.Lane})
	default:
		return Job{}, false, fmt.Errorf("store: claim job on lane %s: unknown order %d", p.Lane, p.Order)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("store: claim job on lane %s: %w", p.Lane, err)
	}
	return jobFromRow(r), true, nil
}

// NextJobRunAt returns the earliest run_at of lane's queued jobs (the lane
// timer's target, D-037); ok is false when the lane has none.
func (s *Store) NextJobRunAt(ctx context.Context, lane string) (at time.Time, ok bool, err error) {
	t, err := s.q.NextJobRunAt(ctx, lane)
	if err != nil {
		return time.Time{}, false, fmt.Errorf("store: next run of lane %s: %w", lane, err)
	}
	if !t.Valid {
		return time.Time{}, false, nil
	}
	return t.Time.UTC(), true, nil
}

// RecoverRunningJobs re-queues (or, at max_attempts, kills) every running
// job — boot recovery, D-092/D-296 — and returns the changed rows by id.
func (s *Store) RecoverRunningJobs(ctx context.Context, now time.Time) ([]Job, error) {
	rows, err := s.q.RecoverRunningJobs(ctx, timestamptz(now))
	if err != nil {
		return nil, fmt.Errorf("store: recover running jobs: %w", err)
	}
	jobs := make([]Job, 0, len(rows))
	for _, r := range rows {
		jobs = append(jobs, jobFromRow(r))
	}
	// UPDATE … RETURNING has no order; sorted so the boot log is deterministic.
	slices.SortFunc(jobs, func(a, b Job) int { return cmp.Compare(a.ID, b.ID) })
	return jobs, nil
}

// RequeueInterruptedJob puts a running job back to queued with run_at = now
// and outcome interrupted, attempts unchanged (D-093). A job that is not
// running is an error matching domain.ErrConflict.
func (s *Store) RequeueInterruptedJob(ctx context.Context, id int64, now time.Time) error {
	n, err := s.q.RequeueInterruptedJob(ctx, sqlc.RequeueInterruptedJobParams{Now: timestamptz(now), ID: id})
	if err != nil {
		return fmt.Errorf("store: requeue interrupted job %d: %w", id, err)
	}
	if n == 0 {
		return fmt.Errorf("store: requeue interrupted job %d: not running: %w", id, domain.ErrConflict)
	}
	return nil
}

// int32Of narrows n to an integer column; an explicit range check instead of
// a bare conversion, which would wrap silently (gosec G115).
func int32Of(n int) (int32, error) {
	if n < math.MinInt32 || n > math.MaxInt32 {
		return 0, fmt.Errorf("%d out of range", n)
	}
	return int32(n), nil
}

func nullText(s string) pgtype.Text {
	return pgtype.Text{String: s, Valid: s != ""}
}

func textPtr(t pgtype.Text) *string {
	if !t.Valid {
		return nil
	}
	return &t.String
}

func timePtr(t pgtype.Timestamptz) *time.Time {
	if !t.Valid {
		return nil
	}
	u := t.Time.UTC()
	return &u
}
