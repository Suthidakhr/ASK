//go:build integration

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// The epic AC on the real database (D-343): the purge with themes and
// analyses present succeeds and leaves the active theme intact. Fixture: story
// v2-4-5 Dev Notes "AC test fixture".

var purgeClock = clock.Fixed{T: time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)}

func seedPurgeFixture(t *testing.T, db *store.Store, conn *pgx.Conn) {
	t.Helper()
	ctx := context.Background()
	now := purgeClock.T
	d := 24 * time.Hour
	articles := []struct {
		id        string
		published time.Time
	}{
		{"old-1", time.Date(2026, 5, 22, 3, 0, 0, 0, time.UTC)},
		{"old-2", time.Date(2026, 5, 22, 3, 0, 0, 0, time.UTC)},
		{"edge-30d", time.Date(2026, 5, 23, 3, 0, 0, 0, time.UTC)}, // exactly at the cutoff: kept
		{"new-1", now.Add(-2 * time.Hour)},
		{"new-2", now.Add(-time.Hour)},
	}
	for _, a := range articles {
		// created_at is the real insert time (column default), so a purge that
		// used created_at instead of published_at would keep the old rows.
		if _, err := conn.Exec(ctx, `INSERT INTO news_items (id, headline, source, source_url, content, content_hash, category, published_at)
			VALUES ($1, 'h', 'S', $2, 'c', $3, 'พลังงาน', $4)`, a.id, "https://x.test/"+a.id, domain.ContentHash(a.id), a.published); err != nil {
			t.Fatalf("insert %s: %v", a.id, err)
		}
		err := db.WithTx(ctx, func(tx store.Tx) error {
			return db.UpsertWebhookAnalysis(ctx, tx, a.id, domain.AIAnalysis{Summary: "s", Sentiment: domain.SentimentNeutral, AnalysisAt: a.published}, a.published)
		})
		if err != nil {
			t.Fatalf("analysis %s: %v", a.id, err)
		}
	}
	run, _ := domain.NewDate(2026, time.June, 22)
	theme := func(id string, last time.Time, superseded *time.Time, news ...string) {
		err := db.InsertThemeForTest(ctx, store.TestTheme{
			Theme: domain.Theme{
				ID: id, Name: id, Description: id, OverallSentiment: domain.SentimentBullish,
				ArticleCount: len(news), LastArticleAt: last, CreatedAt: last, SupersededAt: superseded,
			},
			RunDate: run,
			NewsIDs: news,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	at := func(t time.Time) *time.Time { return &t }
	theme("t-active", now.Add(-time.Hour), nil, "new-1", "new-2")
	theme("t-superseded-old", now.Add(-8*d), at(now.Add(-8*d)), "old-1")
	theme("t-aged-out", now.Add(-10*d), nil, "old-1")
	theme("t-superseded-recent", now.Add(-2*time.Hour), at(now.Add(-d)), "old-2", "new-1")

	jobs := []struct {
		key, kind, lane, status string
		finished                *time.Time
	}{
		{"A", "housekeeping", "default", "succeeded", at(now.Add(-15 * d))},
		{"B", "ingest_news", "default", "dead", at(now.Add(-15 * d))},
		{"C", "daily_brief", "default", "succeeded", at(now.Add(-13 * d))},
		{"D", "ingest_news", "default", "queued", at(now.Add(-20 * d))}, // re-queued by hand
		{"E", "analyze_article", "analysis", "running", nil},
	}
	for _, j := range jobs {
		created := now.Add(-20 * d)
		if _, err := conn.Exec(ctx, `INSERT INTO jobs (kind, lane, payload, idempotency_key, status, attempts, max_attempts, run_at, sort_at, created_at, updated_at, finished_at)
			VALUES ($1, $2, '{"v":1}', $3, $4, 1, 3, $5, $5, $5, $5, $6)`, j.kind, j.lane, j.key, j.status, created, j.finished); err != nil {
			t.Fatalf("insert job %s: %v", j.key, err)
		}
	}
}

func column(t *testing.T, conn *pgx.Conn, sql string) []string {
	t.Helper()
	rows, err := conn.Query(context.Background(), sql)
	if err != nil {
		t.Fatal(err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	return out
}

type purgeSnapshot struct {
	News, Analyses, Themes, Links, Jobs []string
}

func snapshot(t *testing.T, conn *pgx.Conn) purgeSnapshot {
	t.Helper()
	return purgeSnapshot{
		News:     column(t, conn, `SELECT id FROM news_items ORDER BY 1`),
		Analyses: column(t, conn, `SELECT news_id FROM ai_analyses ORDER BY 1`),
		Themes:   column(t, conn, `SELECT theme_id FROM themes ORDER BY 1`),
		Links:    column(t, conn, `SELECT theme_id || '/' || news_id FROM theme_articles ORDER BY 1`),
		Jobs:     column(t, conn, `SELECT idempotency_key FROM jobs ORDER BY 1`),
	}
}

func TestHousekeepingPurgeKeepsActiveThemes(t *testing.T) {
	db, conn := ingestDB(t)
	seedPurgeFixture(t, db, conn)
	h := NewHousekeeping(db, purgeClock)

	got, err := h.Purge(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := (domain.PurgeCounts{Themes: 2, News: 2, Jobs: 2}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	want := purgeSnapshot{
		News:     []string{"edge-30d", "new-1", "new-2"},
		Analyses: []string{"edge-30d", "new-1", "new-2"},
		Themes:   []string{"t-active", "t-superseded-recent"},
		// The active theme keeps both constituents; the recent superseded one
		// loses only the link to the purged old-2.
		Links: []string{"t-active/new-1", "t-active/new-2", "t-superseded-recent/new-1"},
		Jobs:  []string{"C", "D", "E"},
	}
	if diff := cmp.Diff(want, snapshot(t, conn)); diff != "" {
		t.Errorf("rows after the purge (-want +got):\n%s", diff)
	}

	// Idempotent (NFR-R01): a second run deletes nothing.
	again, err := h.Purge(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if again != (domain.PurgeCounts{}) {
		t.Errorf("second purge = %+v, want zero counts", again)
	}
}

// failingJobs is the real store with one statement failing: the purge's third
// DELETE. Not a DB mock — every other call reaches PostgreSQL.
type failingJobs struct{ *store.Store }

var errInjectedJobs = errors.New("injected")

func (failingJobs) DeleteFinishedJobs(context.Context, store.Tx, time.Time) (int64, error) {
	return 0, errInjectedJobs
}

func TestHousekeepingPurgeIsOneTransaction(t *testing.T) {
	db, conn := ingestDB(t)
	seedPurgeFixture(t, db, conn)
	before := snapshot(t, conn)

	got, err := NewHousekeeping(failingJobs{db}, purgeClock).Purge(context.Background())
	if !errors.Is(err, errInjectedJobs) {
		t.Fatalf("error = %v, want the injected jobs error", err)
	}
	if got != (domain.PurgeCounts{}) {
		t.Errorf("counts = %+v, want zero", got)
	}
	// The themes and news DELETEs ran and were rolled back with the failure.
	if diff := cmp.Diff(before, snapshot(t, conn)); diff != "" {
		t.Errorf("rows changed by a failed purge (-before +after):\n%s", diff)
	}
}
