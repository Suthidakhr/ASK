//go:build integration

package store

import (
	"context"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

const day = 24 * time.Hour

// columnValues returns the given column of a table, ordered, for exact assertions.
func columnValues(t *testing.T, s *Store, sql string) []string {
	t.Helper()
	rows, err := s.pool.Query(context.Background(), sql)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			t.Fatal(err)
		}
		out = append(out, v)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// purgeInTx runs one purge statement inside s.WithTx, as the service does.
func purgeInTx(t *testing.T, s *Store, fn func(tx Tx) (int64, error)) int64 {
	t.Helper()
	var n int64
	err := s.WithTx(context.Background(), func(tx Tx) error {
		var err error
		n, err = fn(tx)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// D-343: every foreign key the purge crosses cascades, and there is no other.
// A new FK into news_items, themes or jobs without ON DELETE CASCADE would make
// the 03:30 purge fail; this test fails first, in CI.
func TestPurgeForeignKeysAllCascade(t *testing.T) {
	s := migratedStore(t)
	rows, err := s.pool.Query(context.Background(), `
		SELECT conname, confdeltype::text FROM pg_constraint
		WHERE contype = 'f' AND confrelid IN ('news_items'::regclass, 'themes'::regclass, 'jobs'::regclass)
		ORDER BY conname`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]string{}
	for rows.Next() {
		var name, del string
		if err := rows.Scan(&name, &del); err != nil {
			t.Fatal(err)
		}
		got[name] = del
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{
		"ai_analyses_news_id_fkey":     "c",
		"theme_articles_news_id_fkey":  "c",
		"theme_articles_theme_id_fkey": "c",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("foreign keys into news_items/themes/jobs and their delete rule, 'c' = cascade (-want +got):\n%s", diff)
	}
}

func TestDeleteExpiredThemes(t *testing.T) {
	s := migratedStore(t)
	supersededBefore := frozenNow.Add(-7 * day)
	lastArticleBefore := frozenNow.Add(-9 * day)
	for _, id := range []string{"a1", "a2", "a3", "a4", "a5"} {
		addArticle(t, s, id, frozenNow.Add(-20*day))
	}
	superseded := func(id string, at time.Time, newsID string) TestTheme {
		tt := testTheme(id, frozenNow.Add(-time.Hour))
		tt.Theme.SupersededAt = &at
		tt.NewsIDs = []string{newsID}
		return tt
	}
	aged := func(id string, last time.Time, newsID string) TestTheme {
		tt := testTheme(id, last)
		tt.NewsIDs = []string{newsID}
		return tt
	}
	insertTheme(t, s, superseded("sup-before", supersededBefore.Add(-time.Microsecond), "a1"))
	insertTheme(t, s, superseded("sup-at", supersededBefore, "a2"))
	insertTheme(t, s, aged("aged-before", lastArticleBefore.Add(-time.Microsecond), "a3"))
	insertTheme(t, s, aged("aged-at", lastArticleBefore, "a4"))
	insertTheme(t, s, aged("active", frozenNow.Add(-time.Hour), "a5"))

	n := purgeInTx(t, s, func(tx Tx) (int64, error) {
		return s.DeleteExpiredThemes(context.Background(), tx, supersededBefore, lastArticleBefore)
	})
	if n != 2 {
		t.Errorf("deleted = %d, want 2", n)
	}
	if diff := cmp.Diff([]string{"active", "aged-at", "sup-at"}, columnValues(t, s, `SELECT theme_id FROM themes ORDER BY 1`)); diff != "" {
		t.Errorf("themes kept (-want +got):\n%s", diff)
	}
	// The deleted themes' links went by cascade; their articles stay.
	if diff := cmp.Diff([]string{"a2", "a4", "a5"}, columnValues(t, s, `SELECT news_id FROM theme_articles ORDER BY 1`)); diff != "" {
		t.Errorf("theme_articles kept (-want +got):\n%s", diff)
	}
	if n := countRows(t, s, "news_items"); n != 5 {
		t.Errorf("news_items = %d, want 5 (a theme purge never deletes articles)", n)
	}
}

func TestDeleteExpiredNews(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	cutoff := frozenNow.Add(-30 * day)
	addArticle(t, s, "before", cutoff.Add(-time.Microsecond))
	addArticle(t, s, "at", cutoff)
	err := s.WithTx(ctx, func(tx Tx) error {
		return s.UpsertWebhookAnalysis(ctx, tx, "before", domain.AIAnalysis{Summary: "s", Sentiment: domain.SentimentNeutral, AnalysisAt: cutoff}, cutoff)
	})
	if err != nil {
		t.Fatal(err)
	}
	kept := testTheme("kept", frozenNow.Add(-time.Hour))
	kept.NewsIDs = []string{"before", "at"}
	insertTheme(t, s, kept)

	n := purgeInTx(t, s, func(tx Tx) (int64, error) { return s.DeleteExpiredNews(ctx, tx, cutoff) })
	if n != 1 {
		t.Errorf("deleted = %d, want 1", n)
	}
	if diff := cmp.Diff([]string{"at"}, columnValues(t, s, `SELECT id FROM news_items ORDER BY 1`)); diff != "" {
		t.Errorf("news_items kept (-want +got):\n%s", diff)
	}
	if n := countRows(t, s, "ai_analyses"); n != 0 {
		t.Errorf("ai_analyses = %d, want 0 (cascade with the article)", n)
	}
	if diff := cmp.Diff([]string{"kept/at"}, columnValues(t, s, `SELECT theme_id || '/' || news_id FROM theme_articles ORDER BY 1`)); diff != "" {
		t.Errorf("theme_articles kept (-want +got):\n%s", diff)
	}
	if n := countRows(t, s, "themes"); n != 1 {
		t.Errorf("themes = %d, want 1 (an article purge never deletes themes)", n)
	}
}

// insertJob writes one jobs row with every CHECK satisfied (setup SQL, D-160).
func insertJob(t *testing.T, s *Store, key, kind, lane, status string, finished *time.Time, created time.Time) {
	t.Helper()
	_, err := s.pool.Exec(context.Background(), `
		INSERT INTO jobs (kind, lane, payload, idempotency_key, status, attempts, max_attempts, run_at, sort_at, created_at, updated_at, finished_at)
		VALUES ($1, $2, '{"v":1}', $3, $4, 1, 3, $5, $5, $5, $5, $6)`,
		kind, lane, key, status, created, finished)
	if err != nil {
		t.Fatalf("insert job %s: %v", key, err)
	}
}

func TestDeleteFinishedJobs(t *testing.T) {
	s := migratedStore(t)
	cutoff := frozenNow.Add(-14 * day)
	at := func(d time.Time) *time.Time { return &d }
	old := frozenNow.Add(-20 * day)
	insertJob(t, s, "succeeded-before", "housekeeping", "default", "succeeded", at(cutoff.Add(-time.Microsecond)), old)
	insertJob(t, s, "dead-before", "housekeeping", "default", "dead", at(cutoff.Add(-time.Microsecond)), old)
	insertJob(t, s, "succeeded-at", "housekeeping", "default", "succeeded", at(cutoff), old)
	insertJob(t, s, "queued-requeued", "housekeeping", "default", "queued", at(old), old) // re-queued by hand
	insertJob(t, s, "running", "analyze_article", "analysis", "running", nil, old)
	insertJob(t, s, "queued-old", "housekeeping", "default", "queued", nil, old)

	n := purgeInTx(t, s, func(tx Tx) (int64, error) { return s.DeleteFinishedJobs(context.Background(), tx, cutoff) })
	if n != 2 {
		t.Errorf("deleted = %d, want 2", n)
	}
	want := []string{"queued-old", "queued-requeued", "running", "succeeded-at"}
	if diff := cmp.Diff(want, columnValues(t, s, `SELECT idempotency_key FROM jobs ORDER BY 1`)); diff != "" {
		t.Errorf("jobs kept (-want +got):\n%s", diff)
	}
	// A second run deletes nothing (idempotent).
	if n := purgeInTx(t, s, func(tx Tx) (int64, error) { return s.DeleteFinishedJobs(context.Background(), tx, cutoff) }); n != 0 {
		t.Errorf("second run deleted = %d, want 0", n)
	}
}
