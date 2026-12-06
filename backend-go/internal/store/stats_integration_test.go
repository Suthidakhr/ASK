//go:build integration

package store

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// statsRow is one jobs row written by SQL with explicit timestamps.
type statsRow struct {
	kind, lane, status, outcome string // outcome "" → NULL
	runAt, finishedAt           time.Time
}

const insertStatsRow = `INSERT INTO jobs (kind, lane, payload, idempotency_key, status, max_attempts, run_at, sort_at, outcome, created_at, updated_at, finished_at)
VALUES ($1, $2, '{"v":1}', $3, $4, 5, $5, $5, NULLIF($6, ''), $7, $7, $8)`

func addStatsRows(t *testing.T, s *Store, rows ...statsRow) {
	t.Helper()
	for i, r := range rows {
		var finished *time.Time
		if !r.finishedAt.IsZero() {
			finished = &r.finishedAt
		}
		key := fmt.Sprintf("k%d", i)
		if _, err := s.pool.Exec(context.Background(), insertStatsRow, r.kind, r.lane, key, r.status, r.runAt, r.outcome, frozenNow, finished); err != nil {
			t.Fatalf("insert row %d %+v: %v", i, r, err)
		}
	}
}

func TestCountDueQueuedJobs(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	n, err := s.CountDueQueuedJobs(ctx, frozenNow)
	if err != nil || n != 0 {
		t.Fatalf("empty table: CountDueQueuedJobs = (%d, %v), want (0, nil)", n, err)
	}
	addStatsRows(t, s,
		statsRow{kind: "ingest_news", lane: "default", status: "queued", runAt: frozenNow},                                      // due at now: counted
		statsRow{kind: "analyze_article", lane: "analysis", status: "queued", runAt: frozenNow.Add(-time.Hour)},                 // other lane: counted
		statsRow{kind: "ingest_news", lane: "default", status: "queued", runAt: frozenNow.Add(time.Microsecond)},                // future: not counted
		statsRow{kind: "ingest_news", lane: "default", status: "running", runAt: frozenNow.Add(-time.Hour)},                     // not queued
		statsRow{kind: "ingest_news", lane: "default", status: "dead", runAt: frozenNow.Add(-time.Hour), finishedAt: frozenNow}, // not queued
		statsRow{kind: "ingest_news", lane: "default", status: "succeeded", runAt: frozenNow.Add(-time.Hour), finishedAt: frozenNow},
	)
	if n, err = s.CountDueQueuedJobs(ctx, frozenNow); err != nil || n != 2 {
		t.Errorf("CountDueQueuedJobs = (%d, %v), want (2, nil)", n, err)
	}
}

func TestQueueStats(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()

	got, err := s.QueueStats(ctx, frozenNow)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(domain.QueueStats{}, got); diff != "" {
		t.Errorf("empty table (-want +got):\n%s", diff)
	}

	oldestDue := frozenNow.Add(-90 * time.Second)
	addStatsRows(t, s,
		// analysis lane: 4 queued (1 budget-deferred, 1 overload-deferred), 2 running, 2 dead, 1 succeeded
		statsRow{kind: "analyze_article", lane: "analysis", status: "queued", runAt: frozenNow.Add(-time.Second)},
		statsRow{kind: "analyze_article", lane: "analysis", status: "queued", outcome: "deferred_budget", runAt: frozenNow.Add(10 * time.Hour)},
		statsRow{kind: "analyze_article", lane: "analysis", status: "queued", outcome: "deferred_overloaded", runAt: frozenNow.Add(time.Minute)},
		statsRow{kind: "analyze_article", lane: "analysis", status: "queued", runAt: frozenNow.Add(time.Hour)},   // future: not the oldest due
		statsRow{kind: "analyze_article", lane: "analysis", status: "running", runAt: frozenNow.Add(-time.Hour)}, // older, but running
		// A claimed deferred job keeps its outcome while it runs: running, not deferred.
		statsRow{kind: "analyze_article", lane: "analysis", status: "running", outcome: "deferred_budget", runAt: frozenNow.Add(-time.Hour)},
		statsRow{kind: "analyze_article", lane: "analysis", status: "dead", outcome: "failed", runAt: frozenNow, finishedAt: frozenNow},
		statsRow{kind: "analyze_article", lane: "analysis", status: "dead", outcome: "deferral_limit", runAt: frozenNow, finishedAt: frozenNow}, // dead, not deferred
		statsRow{kind: "analyze_article", lane: "analysis", status: "succeeded", outcome: "analysed", runAt: frozenNow, finishedAt: frozenNow},
		// default lane: 2 queued (1 interrupted, which is not a deferral), 1 running, 1 dead, 1 succeeded
		statsRow{kind: "ingest_news", lane: "default", status: "queued", runAt: oldestDue},
		statsRow{kind: "ingest_news", lane: "default", status: "queued", outcome: "interrupted", runAt: frozenNow},
		statsRow{kind: "ingest_news", lane: "default", status: "running", runAt: frozenNow.Add(-time.Hour)},
		statsRow{kind: "housekeeping", lane: "default", status: "dead", outcome: "failed", runAt: frozenNow, finishedAt: frozenNow},
		statsRow{kind: "housekeeping", lane: "default", status: "succeeded", outcome: "purged", runAt: frozenNow, finishedAt: frozenNow},
	)
	got, err = s.QueueStats(ctx, frozenNow)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.QueueStats{
		Analysis:           domain.LaneCounts{Queued: 4, Running: 2, Dead: 2, Deferred: 2},
		Default:            domain.LaneCounts{Queued: 2, Running: 1, Dead: 1, Deferred: 0},
		DeferredBudget:     1,
		DeferredOverloaded: 1,
		OldestDueRunAt:     &oldestDue,
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("QueueStats mismatch (-want +got):\n%s", diff)
	}
	if got.OldestDueRunAt != nil && got.OldestDueRunAt.Location() != time.UTC {
		t.Errorf("OldestDueRunAt location = %v, want UTC", got.OldestDueRunAt.Location())
	}

	// Only future queued rows: nothing is due.
	got, err = s.QueueStats(ctx, oldestDue.Add(-time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if got.OldestDueRunAt != nil {
		t.Errorf("OldestDueRunAt with nothing due = %v, want nil", got.OldestDueRunAt)
	}
}

func TestLastSucceededByKind(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	got, err := s.LastSucceededByKind(ctx)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: LastSucceededByKind = (%v, %v), want an empty map", got, err)
	}
	addStatsRows(t, s,
		statsRow{kind: "housekeeping", lane: "default", status: "succeeded", runAt: frozenNow, finishedAt: frozenNow.Add(-48 * time.Hour)},
		statsRow{kind: "housekeeping", lane: "default", status: "succeeded", runAt: frozenNow, finishedAt: frozenNow.Add(-24 * time.Hour)},
		statsRow{kind: "housekeeping", lane: "default", status: "dead", runAt: frozenNow, finishedAt: frozenNow}, // dead: ignored
		statsRow{kind: "ingest_news", lane: "default", status: "succeeded", runAt: frozenNow, finishedAt: frozenNow.Add(-time.Minute)},
		statsRow{kind: "daily_brief", lane: "default", status: "queued", runAt: frozenNow}, // queued: ignored
	)
	got, err = s.LastSucceededByKind(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]time.Time{
		"housekeeping": frozenNow.Add(-24 * time.Hour),
		"ingest_news":  frozenNow.Add(-time.Minute),
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("LastSucceededByKind mismatch (-want +got):\n%s", diff)
	}
}
