package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

var statsNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

type fakeStatsStore struct {
	qs                      domain.QueueStats
	runs                    []store.ScheduleRun
	succeeded               map[string]time.Time
	qsErr, runsErr, succErr error
	qsNow                   time.Time
}

func (f *fakeStatsStore) QueueStats(_ context.Context, now time.Time) (domain.QueueStats, error) {
	f.qsNow = now
	return f.qs, f.qsErr
}

func (f *fakeStatsStore) ListScheduleRuns(context.Context) ([]store.ScheduleRun, error) {
	return f.runs, f.runsErr
}

func (f *fakeStatsStore) LastSucceededByKind(context.Context) (map[string]time.Time, error) {
	return f.succeeded, f.succErr
}

func TestStatsQueryErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := []struct {
		name string
		set  func(*fakeStatsStore)
	}{
		{"queue stats", func(f *fakeStatsStore) { f.qsErr = boom }},
		{"schedule runs", func(f *fakeStatsStore) { f.runsErr = boom }},
		{"last success", func(f *fakeStatsStore) { f.succErr = boom }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeStatsStore{}
			tc.set(f)
			_, err := NewStats(f, clock.Fixed{T: statsNow}, nil).Get(context.Background())
			if !errors.Is(err, boom) || err.Error() != "service: stats: boom" {
				t.Errorf("Get() error = %v, want %q", err, "service: stats: boom")
			}
		})
	}
}

func TestStatsGet(t *testing.T) {
	t.Parallel()
	oldest := statsNow.Add(-90900 * time.Millisecond) // 90.9 s ago → 90
	slot := statsNow.Add(-30 * time.Minute)
	success := statsNow.Add(-29 * time.Minute)
	f := &fakeStatsStore{
		qs: domain.QueueStats{Default: domain.LaneCounts{Queued: 1}, OldestDueRunAt: &oldest},
		runs: []store.ScheduleRun{
			{Name: "unregistered", LastSlot: slot},
			{Name: "ingest_news_market", LastSlot: slot},
		},
		succeeded: map[string]time.Time{"ingest_news": success, "daily_brief": success},
	}
	refs := []domain.ScheduleRef{
		{Name: "ingest_news_market", Kind: "ingest_news"},
		{Name: "housekeeping", Kind: "housekeeping"},
	}
	svc := NewStats(f, clock.Fixed{T: statsNow}, refs)
	refs[0].Name = "mutated" // NewStats keeps its own copy
	got, err := svc.Get(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	age := int64(90)
	want := domain.Stats{
		GeneratedAt:            statsNow,
		Queue:                  f.qs,
		OldestQueuedAgeSeconds: &age,
		Schedules: []domain.ScheduleStatus{
			{Name: "ingest_news_market", LastSlot: &slot, LastSuccessAt: &success},
			{Name: "housekeeping"},
		},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("Get() (-want +got):\n%s", diff)
	}
	if !f.qsNow.Equal(statsNow) {
		t.Errorf("QueueStats now = %v, want %v", f.qsNow, statsNow)
	}
}

func TestStatsOldestAge(t *testing.T) {
	t.Parallel()
	at := func(d time.Duration) *time.Time { t := statsNow.Add(d); return &t }
	tests := []struct {
		name   string
		oldest *time.Time
		want   *int64
	}{
		{"none due", nil, nil},
		{"due exactly now", at(0), ptr(int64(0))},
		{"sub-second", at(-999 * time.Millisecond), ptr(int64(0))},
		{"after now (clock skew) clamps to 0", at(time.Second), ptr(int64(0))},
		{"one hour", at(-time.Hour), ptr(int64(3600))},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			f := &fakeStatsStore{qs: domain.QueueStats{OldestDueRunAt: tc.oldest}}
			got, err := NewStats(f, clock.Fixed{T: statsNow}, nil).Get(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tc.want, got.OldestQueuedAgeSeconds); diff != "" {
				t.Errorf("age (-want +got):\n%s", diff)
			}
			if got.Schedules == nil {
				t.Error("Schedules is nil, want an empty slice")
			}
		})
	}
}

func ptr[T any](v T) *T { return &v }
