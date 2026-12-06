package store

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// ScheduleRun is one schedule_runs row: the last slot a schedule enqueued
// (D-012). Times are UTC.
type ScheduleRun struct {
	Name           string
	LastSlot       time.Time
	LastEnqueuedAt time.Time
}

// ListScheduleRuns returns every row ordered by name; an empty table gives a
// non-nil empty slice.
func (s *Store) ListScheduleRuns(ctx context.Context) ([]ScheduleRun, error) {
	rows, err := s.q.ListScheduleRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list schedule runs: %w", err)
	}
	runs := make([]ScheduleRun, 0, len(rows))
	for _, r := range rows {
		runs = append(runs, ScheduleRun{
			Name:           r.ScheduleName,
			LastSlot:       r.LastSlot.Time.UTC(),
			LastEnqueuedAt: r.LastEnqueuedAt.Time.UTC(),
		})
	}
	return runs, nil
}

// UpsertScheduleRun records slot as name's last enqueued slot inside t, the
// transaction that enqueues the slot's job (D-317).
func (s *Store) UpsertScheduleRun(ctx context.Context, t Tx, name string, slot, now time.Time) error {
	err := s.q.WithTx(t.conn()).UpsertScheduleRun(ctx, sqlc.UpsertScheduleRunParams{
		ScheduleName: name,
		LastSlot:     timestamptz(slot),
		Now:          timestamptz(now),
	})
	if err != nil {
		return fmt.Errorf("store: upsert schedule run %s: %w", name, err)
	}
	return nil
}
