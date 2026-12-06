//go:build integration

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func upsertRun(t *testing.T, s *Store, name string, slot, now time.Time) {
	t.Helper()
	ctx := context.Background()
	if err := s.WithTx(ctx, func(tx Tx) error { return s.UpsertScheduleRun(ctx, tx, name, slot, now) }); err != nil {
		t.Fatal(err)
	}
}

func listRuns(t *testing.T, s *Store) []ScheduleRun {
	t.Helper()
	runs, err := s.ListScheduleRuns(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return runs
}

func TestListScheduleRunsEmptyIsNonNil(t *testing.T) {
	s := migratedStore(t)
	runs := listRuns(t, s)
	if runs == nil || len(runs) != 0 {
		t.Fatalf("ListScheduleRuns() = %#v, want a non-nil empty slice", runs)
	}
}

func TestUpsertScheduleRunInsertsThenOverwrites(t *testing.T) {
	s := migratedStore(t)
	slot := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	now := slot.Add(5 * time.Minute)
	// A non-UTC input comes back as the same instant in UTC.
	upsertRun(t, s, "ingest_news_market", slot.In(time.FixedZone("BKK", 7*3600)), now)
	want := []ScheduleRun{{Name: "ingest_news_market", LastSlot: slot, LastEnqueuedAt: now}}
	if diff := cmp.Diff(want, listRuns(t, s)); diff != "" {
		t.Fatalf("after insert (-want +got):\n%s", diff)
	}

	slot2, now2 := slot.Add(30*time.Minute), slot.Add(31*time.Minute)
	upsertRun(t, s, "ingest_news_market", slot2, now2)
	want = []ScheduleRun{{Name: "ingest_news_market", LastSlot: slot2, LastEnqueuedAt: now2}}
	if diff := cmp.Diff(want, listRuns(t, s)); diff != "" {
		t.Fatalf("after overwrite (-want +got):\n%s", diff)
	}
}

func TestUpsertScheduleRunRolledBackLeavesNoRow(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	slot := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	boom := errors.New("boom")
	err := s.WithTx(ctx, func(tx Tx) error {
		if err := s.UpsertScheduleRun(ctx, tx, "housekeeping", slot, slot); err != nil {
			return err
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("WithTx() = %v, want boom", err)
	}
	if runs := listRuns(t, s); len(runs) != 0 {
		t.Fatalf("ListScheduleRuns() = %v, want no row after rollback", runs)
	}
}

func TestListScheduleRunsOrderedByName(t *testing.T) {
	s := migratedStore(t)
	slot := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	upsertRun(t, s, "ingest_news_off_hours", slot, slot)
	upsertRun(t, s, "housekeeping", slot.Add(-time.Hour), slot)
	want := []ScheduleRun{
		{Name: "housekeeping", LastSlot: slot.Add(-time.Hour), LastEnqueuedAt: slot},
		{Name: "ingest_news_off_hours", LastSlot: slot, LastEnqueuedAt: slot},
	}
	if diff := cmp.Diff(want, listRuns(t, s)); diff != "" {
		t.Fatalf("(-want +got):\n%s", diff)
	}
}
