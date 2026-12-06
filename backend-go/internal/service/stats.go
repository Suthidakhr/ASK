package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// StatsStore is what GET /internal/stats reads; *store.Store implements it.
type StatsStore interface {
	QueueStats(ctx context.Context, now time.Time) (domain.QueueStats, error)
	ListScheduleRuns(ctx context.Context) ([]store.ScheduleRun, error)
	LastSucceededByKind(ctx context.Context) (map[string]time.Time, error)
}

// Stats assembles GET /internal/stats from three aggregate queries (D-358).
type Stats struct {
	store     StatsStore
	clock     clock.Clock
	schedules []domain.ScheduleRef
}

// NewStats takes the registered schedules once (main, after scheduler Load).
func NewStats(s StatsStore, c clock.Clock, schedules []domain.ScheduleRef) *Stats {
	return &Stats{store: s, clock: c, schedules: slices.Clone(schedules)}
}

// Get reads the queue figures and the schedules. Every registered schedule is
// listed, in registration order, with nil times when it never ran or never
// succeeded; rows of unregistered names are ignored. last_slot comes from the
// DB, not scheduler memory: an AI-gated slot skipped in memory was never
// persisted (D-319) and must not look enqueued.
func (s *Stats) Get(ctx context.Context) (domain.Stats, error) {
	now := s.clock.Now()
	qs, err := s.store.QueueStats(ctx, now)
	if err != nil {
		return domain.Stats{}, fmt.Errorf("service: stats: %w", err)
	}
	runs, err := s.store.ListScheduleRuns(ctx)
	if err != nil {
		return domain.Stats{}, fmt.Errorf("service: stats: %w", err)
	}
	succeeded, err := s.store.LastSucceededByKind(ctx)
	if err != nil {
		return domain.Stats{}, fmt.Errorf("service: stats: %w", err)
	}

	out := domain.Stats{GeneratedAt: now, Queue: qs, Schedules: make([]domain.ScheduleStatus, 0, len(s.schedules))}
	if qs.OldestDueRunAt != nil {
		// Whole seconds, floored; a row due exactly now has waited 0 s.
		age := max(int64(now.Sub(*qs.OldestDueRunAt)/time.Second), 0)
		out.OldestQueuedAgeSeconds = &age
	}
	lastSlot := make(map[string]time.Time, len(runs))
	for _, r := range runs {
		lastSlot[r.Name] = r.LastSlot
	}
	for _, ref := range s.schedules {
		st := domain.ScheduleStatus{Name: ref.Name}
		if t, ok := lastSlot[ref.Name]; ok {
			st.LastSlot = &t
		}
		if t, ok := succeeded[ref.Kind]; ok {
			st.LastSuccessAt = &t
		}
		out.Schedules = append(out.Schedules, st)
	}
	return out, nil
}
