package store

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// CountDueQueuedJobs counts the queued jobs of both lanes due at now
// (POST /internal/tick "remaining", D-098).
func (s *Store) CountDueQueuedJobs(ctx context.Context, now time.Time) (int64, error) {
	n, err := s.q.CountDueQueuedJobs(ctx, timestamptz(now))
	if err != nil {
		return 0, fmt.Errorf("store: count due jobs: %w", err)
	}
	return n, nil
}

// QueueStats reads the GET /internal/stats queue block in one query (D-358).
// OldestDueRunAt is nil when no queued job is due at now.
func (s *Store) QueueStats(ctx context.Context, now time.Time) (domain.QueueStats, error) {
	r, err := s.q.QueueStats(ctx, timestamptz(now))
	if err != nil {
		return domain.QueueStats{}, fmt.Errorf("store: queue stats: %w", err)
	}
	qs := domain.QueueStats{
		Analysis:           domain.LaneCounts{Queued: r.AnalysisQueued, Running: r.AnalysisRunning, Dead: r.AnalysisDead, Deferred: r.AnalysisDeferred},
		Default:            domain.LaneCounts{Queued: r.DefaultQueued, Running: r.DefaultRunning, Dead: r.DefaultDead, Deferred: r.DefaultDeferred},
		DeferredBudget:     r.DeferredBudget,
		DeferredOverloaded: r.DeferredOverloaded,
	}
	if r.OldestDueRunAt.Valid {
		t := r.OldestDueRunAt.Time.UTC()
		qs.OldestDueRunAt = &t
	}
	return qs, nil
}

// LastSucceededByKind maps each job kind that has a succeeded row to its
// newest finished_at (UTC); kinds without one are absent.
func (s *Store) LastSucceededByKind(ctx context.Context) (map[string]time.Time, error) {
	rows, err := s.q.LastSucceededByKind(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: last success by kind: %w", err)
	}
	out := make(map[string]time.Time, len(rows))
	for _, r := range rows {
		if r.LastSuccessAt.Valid {
			out[r.Kind] = r.LastSuccessAt.Time.UTC()
		}
	}
	return out, nil
}
