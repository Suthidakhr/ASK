//go:build integration

package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

const insertBrief = `INSERT INTO daily_briefs (brief_date, overall_sentiment, key_developments, opportunities, risks, generated_at, model, prompt_version)
VALUES ($1::date, $2, $3, $4, $5, $6, $7, $8)`

func addBrief(t *testing.T, s *Store, day string, generated time.Time) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), insertBrief, day, "neutral", []string{day + " a", "b", "c"}, []string{}, []string{"r"}, generated, nil, nil); err != nil {
		t.Fatalf("insert brief %s: %v", day, err)
	}
}

func mustDate(t *testing.T, s string) domain.Date {
	t.Helper()
	d, err := domain.ParseDate(s)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

// D-044: the database refuses a brief outside the contract on its own.
func TestDailyBriefConstraints(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	three, five := []string{"a", "b", "c"}, []string{"a", "b", "c", "d", "e"}
	tests := []struct {
		name      string
		sentiment string
		devs      []string
		want      string
	}{
		{"unknown sentiment", "mixed", three, "ck_daily_briefs_overall_sentiment"},
		{"two developments", "neutral", []string{"a", "b"}, "ck_daily_briefs_key_developments_count"},
		{"six developments", "neutral", append(five, "f"), "ck_daily_briefs_key_developments_count"},
		{"no developments", "neutral", []string{}, "ck_daily_briefs_key_developments_count"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.pool.Exec(ctx, insertBrief, "2026-06-22", tc.sentiment, tc.devs, []string{}, []string{}, frozenNow, nil, nil)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tc.want {
				t.Errorf("error = %v, want a violation of %s", err, tc.want)
			}
		})
	}
	// Allowed: 3 and 5 developments, empty opportunities/risks, NULL model and
	// prompt_version (seed) or both set (the brief job, Story 7.1).
	if _, err := s.pool.Exec(ctx, insertBrief, "2026-06-21", "bullish", three, []string{}, []string{}, frozenNow, nil, nil); err != nil {
		t.Errorf("seed-style brief refused: %v", err)
	}
	if _, err := s.pool.Exec(ctx, insertBrief, "2026-06-22", "bearish", five, []string{}, []string{}, frozenNow, "m", "p"); err != nil {
		t.Errorf("worker-style brief refused: %v", err)
	}
	// brief_date is the key: a second brief for the same date is refused.
	_, err := s.pool.Exec(ctx, insertBrief, "2026-06-22", "neutral", three, []string{}, []string{}, frozenNow, nil, nil)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "daily_briefs_pkey" {
		t.Errorf("duplicate date: error = %v, want a primary key violation", err)
	}
}

func TestLatestDailyBrief(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	yesterday, today := mustDate(t, "2026-06-21"), mustDate(t, "2026-06-22")

	_, err := s.LatestDailyBrief(ctx, yesterday, today)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("empty table: error = %v, want ErrNotFound", err)
	}

	addBrief(t, s, "2026-06-20", frozenNow) // two days old: outside the range
	addBrief(t, s, "2026-06-23", frozenNow) // after today: outside the range
	if _, err := s.LatestDailyBrief(ctx, yesterday, today); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("only out-of-range briefs: error = %v, want ErrNotFound", err)
	}

	addBrief(t, s, "2026-06-21", frozenNow.Add(-24*time.Hour))
	got, err := s.LatestDailyBrief(ctx, yesterday, today)
	if err != nil || got.BriefDate != yesterday {
		t.Fatalf("yesterday only: got %s, %v; want 2026-06-21", got.BriefDate, err)
	}

	addBrief(t, s, "2026-06-22", frozenNow.Add(123456*time.Microsecond))
	got, err = s.LatestDailyBrief(ctx, yesterday, today)
	if err != nil {
		t.Fatal(err)
	}
	want := domain.DailyBrief{
		BriefDate:        today,
		OverallSentiment: domain.SentimentNeutral,
		KeyDevelopments:  []string{"2026-06-22 a", "b", "c"},
		Opportunities:    []string{},
		Risks:            []string{"r"},
		GeneratedAt:      frozenNow.Add(123456 * time.Microsecond),
	}
	if diff := cmp.Diff(want, got, cmp.AllowUnexported(domain.Date{})); diff != "" {
		t.Errorf("today's brief (-want +got):\n%s", diff)
	}
	if got.GeneratedAt.Location() != time.UTC {
		t.Errorf("generated_at location = %v, want UTC", got.GeneratedAt.Location())
	}
}

// A date column has no zone: whatever the session's TimeZone, the date read
// back is the date written (it is never converted through an instant).
func TestDailyBriefDateIgnoresTheSessionTimeZone(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	addBrief(t, s, "2026-06-22", frozenNow)
	sep := "?"
	if strings.Contains(testURL(t), "?") {
		sep = "&"
	}
	for _, tz := range []string{"Pacific/Kiritimati", "Pacific/Pago_Pago", "Asia/Bangkok"} {
		// pgx sends an unknown connection-string key as a session parameter.
		s2, err := Open(ctx, testURL(t)+sep+"timezone="+tz)
		if err != nil {
			t.Fatal(err)
		}
		var session string
		if err := s2.pool.QueryRow(ctx, `SHOW TimeZone`).Scan(&session); err != nil || session != tz {
			t.Fatalf("session TimeZone = %q, %v; want %s", session, err, tz)
		}
		got, err := s2.LatestDailyBrief(ctx, mustDate(t, "2026-06-22"), mustDate(t, "2026-06-22"))
		s2.Close()
		if err != nil || got.BriefDate.String() != "2026-06-22" || !got.GeneratedAt.Equal(frozenNow) {
			t.Errorf("TimeZone %s: got %s %v, %v", tz, got.BriefDate, got.GeneratedAt, err)
		}
	}
}

// AC: v1's DAILY_BRIEF_DATA, dated as v1 dated it (the UTC date of now,
// generated 30 min before now), idempotent, model and prompt_version NULL.
func TestSeedDemoBrief(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	if err := s.SeedDemo(ctx, frozenNow.Add(time.Hour)); err != nil { // same UTC date: refreshes the row
		t.Fatal(err)
	}
	if n := countRows(t, s, "daily_briefs"); n != 1 {
		t.Fatalf("after two seeds on one date: %d briefs, want 1", n)
	}
	var generated time.Time
	var model, promptVersion *string
	var devs, opps, risks int
	err := s.pool.QueryRow(ctx, `SELECT generated_at, model, prompt_version, cardinality(key_developments), cardinality(opportunities), cardinality(risks)
		FROM daily_briefs WHERE brief_date = '2026-06-22'`).Scan(&generated, &model, &promptVersion, &devs, &opps, &risks)
	if err != nil {
		t.Fatal(err)
	}
	if !generated.Equal(frozenNow.Add(30*time.Minute)) || model != nil || promptVersion != nil || devs != 4 || opps != 4 || risks != 3 {
		t.Errorf("seed brief: generated %v model %v prompt %v counts %d/%d/%d", generated, model, promptVersion, devs, opps, risks)
	}

	// 18:30Z on 21 June is 01:30 on 22 June in Bangkok; v1 dated its seed by
	// the UTC date, so the row is 2026-06-21.
	if err := s.SeedDemo(ctx, time.Date(2026, 6, 21, 18, 30, 0, 0, time.UTC)); err != nil {
		t.Fatal(err)
	}
	var dates []string
	rows, err := s.pool.Query(ctx, `SELECT brief_date::text FROM daily_briefs ORDER BY brief_date`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var d string
		if err := rows.Scan(&d); err != nil {
			t.Fatal(err)
		}
		dates = append(dates, d)
	}
	rows.Close()
	if diff := cmp.Diff([]string{"2026-06-21", "2026-06-22"}, dates); diff != "" {
		t.Errorf("seeded dates (-want +got):\n%s", diff)
	}
}

// The seed never overwrites a brief the brief job wrote (model set) for the
// same date, so a mis-set SEED_DEMO_DATA cannot replace a real brief.
func TestSeedDemoKeepsAWorkerBrief(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if _, err := s.pool.Exec(ctx, insertBrief, "2026-06-22", "bearish", []string{"x", "y", "z"}, []string{}, []string{}, frozenNow, "m", "p"); err != nil {
		t.Fatal(err)
	}
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	got, err := s.LatestDailyBrief(ctx, mustDate(t, "2026-06-22"), mustDate(t, "2026-06-22"))
	if err != nil || got.OverallSentiment != domain.SentimentBearish || got.KeyDevelopments[0] != "x" {
		t.Errorf("worker brief after seeding = %+v, %v; want it unchanged", got, err)
	}
}
