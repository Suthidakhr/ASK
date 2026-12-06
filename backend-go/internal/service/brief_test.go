package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// fakeBriefStore answers like the store query: the newest brief dated in
// [oldest, newest], else ErrNotFound. It records the range it was asked for.
type fakeBriefStore struct {
	briefs         []domain.DailyBrief
	err            error
	oldest, newest domain.Date
}

func (f *fakeBriefStore) LatestDailyBrief(_ context.Context, oldest, newest domain.Date) (domain.DailyBrief, error) {
	f.oldest, f.newest = oldest, newest
	if f.err != nil {
		return domain.DailyBrief{}, f.err
	}
	var best *domain.DailyBrief
	for i, b := range f.briefs {
		if b.BriefDate.String() < oldest.String() || b.BriefDate.String() > newest.String() {
			continue
		}
		if best == nil || b.BriefDate.String() > best.BriefDate.String() {
			best = &f.briefs[i]
		}
	}
	if best == nil {
		return domain.DailyBrief{}, fmt.Errorf("fake: %w", domain.ErrNotFound)
	}
	return *best, nil
}

func date(t *testing.T, s string) domain.Date {
	t.Helper()
	d, err := domain.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func briefOn(t *testing.T, s string) domain.DailyBrief {
	return domain.DailyBrief{BriefDate: date(t, s), OverallSentiment: domain.SentimentNeutral}
}

// AC: "today" is the Bangkok calendar date, not the UTC one — 00:00–07:00 in
// Bangkok is still the previous day in UTC.
func TestBriefTodayIsTheBangkokDate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		now                   time.Time
		wantToday, wantYester string
	}{
		{time.Date(2026, 6, 21, 18, 30, 0, 0, time.UTC), "2026-06-22", "2026-06-21"}, // 01:30 on 22 June in Bangkok
		{time.Date(2026, 6, 21, 16, 59, 59, 0, time.UTC), "2026-06-21", "2026-06-20"},
		{time.Date(2026, 6, 21, 17, 0, 0, 0, time.UTC), "2026-06-22", "2026-06-21"},
		{time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC), "2026-06-22", "2026-06-21"}, // the fixture instant
		{time.Date(2026, 12, 31, 17, 0, 0, 0, time.UTC), "2027-01-01", "2026-12-31"},
		{time.Date(2026, 6, 22, 3, 0, 0, 0, time.FixedZone("EDT", -4*3600)), "2026-06-22", "2026-06-21"}, // 07:00Z: the clock's own zone does not matter
	}
	for _, tc := range tests {
		t.Run(tc.now.Format(time.RFC3339), func(t *testing.T) {
			t.Parallel()
			fs := &fakeBriefStore{briefs: []domain.DailyBrief{briefOn(t, tc.wantToday)}}
			brief, fallback, err := NewBrief(fs, clock.Fixed{T: tc.now}).Current(context.Background())
			if fs.newest.String() != tc.wantToday || fs.oldest.String() != tc.wantYester {
				t.Errorf("store asked for %s..%s, want %s..%s", fs.oldest, fs.newest, tc.wantYester, tc.wantToday)
			}
			if err != nil {
				t.Fatal(err)
			}
			if brief.BriefDate.String() != tc.wantToday || fallback {
				t.Errorf("Current() = %s fallback %v, want %s fallback false", brief.BriefDate, fallback, tc.wantToday)
			}
		})
	}
}

func TestBriefFallback(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 21, 18, 30, 0, 0, time.UTC) // Bangkok 2026-06-22 01:30
	tests := []struct {
		name         string
		stored       []string
		wantDate     string
		wantFallback bool
		wantNotFound bool
	}{
		{"nothing stored", nil, "", false, true},
		{"today only", []string{"2026-06-22"}, "2026-06-22", false, false},
		{"today and yesterday: today wins", []string{"2026-06-21", "2026-06-22"}, "2026-06-22", false, false},
		{"UTC today is Bangkok yesterday: fallback", []string{"2026-06-21"}, "2026-06-21", true, false},
		{"two days old: none (D-054 default)", []string{"2026-06-20"}, "", false, true},
		{"tomorrow is never served", []string{"2026-06-23"}, "", false, true},
		{"tomorrow and yesterday: yesterday", []string{"2026-06-23", "2026-06-21"}, "2026-06-21", true, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := &fakeBriefStore{}
			for _, d := range tc.stored {
				fs.briefs = append(fs.briefs, briefOn(t, d))
			}
			brief, fallback, err := NewBrief(fs, clock.Fixed{T: now}).Current(context.Background())
			if tc.wantNotFound {
				if !errors.Is(err, domain.ErrNotFound) {
					t.Fatalf("Current() error = %v, want ErrNotFound", err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if brief.BriefDate.String() != tc.wantDate || fallback != tc.wantFallback {
				t.Errorf("Current() = %s fallback %v, want %s fallback %v", brief.BriefDate, fallback, tc.wantDate, tc.wantFallback)
			}
		})
	}
}

func TestBriefWrapsStoreErrors(t *testing.T) {
	t.Parallel()
	cause := errors.New("db down")
	_, _, err := NewBrief(&fakeBriefStore{err: cause}, clock.Fixed{T: time.Now()}).Current(context.Background())
	if !errors.Is(err, cause) || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Current() error = %v, want it to wrap the cause", err)
	}
}
