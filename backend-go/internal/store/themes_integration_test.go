//go:build integration

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

func testTheme(id string, last time.Time) TestTheme {
	run, _ := domain.NewDate(2026, time.June, 22)
	return TestTheme{
		Theme: domain.Theme{
			ID: id, Name: "name " + id, Description: "desc " + id, OverallSentiment: domain.SentimentBullish,
			ArticleCount: 2, LastArticleAt: last, CreatedAt: last.Add(-time.Hour),
		},
		RunDate: run,
	}
}

func insertTheme(t *testing.T, s *Store, tt TestTheme) {
	t.Helper()
	if err := s.InsertThemeForTest(context.Background(), tt); err != nil {
		t.Fatalf("insert theme %s: %v", tt.Theme.ID, err)
	}
}

// D-044: the database refuses a theme outside the contract, and a constituent
// that is not a stored article, on its own.
func TestThemeConstraints(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	addArticle(t, s, "a1", frozenNow)

	bad := testTheme("bad", frozenNow)
	bad.Theme.OverallSentiment = "mixed"
	var pgErr *pgconn.PgError
	if err := s.InsertThemeForTest(ctx, bad); !errors.As(err, &pgErr) || pgErr.ConstraintName != "ck_themes_overall_sentiment" {
		t.Errorf("bad sentiment: error = %v, want ck_themes_overall_sentiment", err)
	}

	unknown := testTheme("orphan", frozenNow)
	unknown.NewsIDs = []string{"a1", "no-such-article"}
	if err := s.InsertThemeForTest(ctx, unknown); !errors.As(err, &pgErr) || pgErr.ConstraintName != "theme_articles_news_id_fkey" {
		t.Errorf("unknown constituent: error = %v, want theme_articles_news_id_fkey", err)
	}
	if n := countRows(t, s, "themes"); n != 0 {
		t.Errorf("a refused constituent left %d themes rows (the helper writes in one transaction)", n)
	}

	// superseded_at, model and prompt_version may be NULL (the helper leaves model/prompt_version NULL).
	ok := testTheme("ok", frozenNow)
	ok.NewsIDs = []string{"a1"}
	insertTheme(t, s, ok)
	if err := s.InsertThemeForTest(ctx, testTheme("ok", frozenNow)); !errors.As(err, &pgErr) || pgErr.ConstraintName != "themes_pkey" {
		t.Errorf("duplicate theme_id: error = %v, want themes_pkey", err)
	}
}

// Both cascades (D-044): deleting an article removes its theme_articles rows
// (news retention purge), deleting a theme removes its constituents' links but
// not the articles (housekeeping).
func TestThemeArticlesCascade(t *testing.T) {
	s := migratedStore(t)
	addArticle(t, s, "a1", frozenNow)
	addArticle(t, s, "a2", frozenNow)
	th := testTheme("t1", frozenNow)
	th.NewsIDs = []string{"a1", "a2"}
	insertTheme(t, s, th)

	exec(t, s, `DELETE FROM news_items WHERE id = 'a1'`)
	if n := countRows(t, s, "theme_articles"); n != 1 {
		t.Errorf("after deleting an article: %d theme_articles rows, want 1", n)
	}
	exec(t, s, `DELETE FROM themes WHERE theme_id = 't1'`)
	if n := countRows(t, s, "theme_articles"); n != 0 {
		t.Errorf("after deleting the theme: %d theme_articles rows, want 0", n)
	}
	if n := countRows(t, s, "news_items"); n != 1 {
		t.Errorf("deleting a theme removed articles: %d left, want 1", n)
	}
}

func TestListActiveThemes(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	cutoff := frozenNow.Add(-48 * time.Hour)

	got, err := s.ListActiveThemes(ctx, cutoff)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: %#v, %v; want an empty, non-nil list", got, err)
	}

	superseded := frozenNow.Add(-time.Hour)
	replaced := testTheme("replaced", frozenNow)
	replaced.Theme.SupersededAt = &superseded
	insertTheme(t, s, replaced)
	insertTheme(t, s, testTheme("at-cutoff", cutoff))                         // exactly 48 h: archived
	insertTheme(t, s, testTheme("just-inside", cutoff.Add(time.Microsecond))) // timestamptz resolution
	insertTheme(t, s, testTheme("newest", frozenNow.Add(-time.Hour)))
	insertTheme(t, s, testTheme("tie-b", frozenNow.Add(-2*time.Hour)))
	insertTheme(t, s, testTheme("tie-a", frozenNow.Add(-2*time.Hour)))

	got, err = s.ListActiveThemes(ctx, cutoff)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, th := range got {
		ids = append(ids, th.ID)
	}
	if diff := cmp.Diff([]string{"newest", "tie-a", "tie-b", "just-inside"}, ids); diff != "" {
		t.Errorf("active ids (-want +got):\n%s", diff)
	}
	want := testTheme("newest", frozenNow.Add(-time.Hour)).Theme
	if diff := cmp.Diff(want, got[0]); diff != "" {
		t.Errorf("round trip (-want +got):\n%s", diff)
	}
	if got[0].LastArticleAt.Location() != time.UTC {
		t.Errorf("LastArticleAt location = %v, want UTC", got[0].LastArticleAt.Location())
	}
}

func TestGetTheme(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if _, err := s.GetTheme(ctx, "missing"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown id: error = %v, want ErrNotFound", err)
	}
	// An archived or superseded theme is still returned: the service decides 410.
	superseded := time.Date(2026, 6, 22, 1, 2, 3, 456_789_000, time.UTC)
	old := testTheme("old", frozenNow.Add(-72*time.Hour))
	old.Theme.SupersededAt = &superseded
	insertTheme(t, s, old)
	got, err := s.GetTheme(ctx, "old")
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(old.Theme, got); diff != "" {
		t.Errorf("round trip (-want +got):\n%s", diff)
	}
}

// Constituents come back newest first (id breaks ties), with the analysis
// joined in or nil while pending; a theme without links has an empty list.
func TestListThemeArticles(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	addArticle(t, s, "older", frozenNow.Add(-3*time.Hour))
	addArticle(t, s, "newest", frozenNow.Add(-time.Hour))
	addArticle(t, s, "tie-b", frozenNow.Add(-2*time.Hour))
	addArticle(t, s, "tie-a", frozenNow.Add(-2*time.Hour))
	addArticle(t, s, "not-in-theme", frozenNow)
	exec(t, s, `INSERT INTO ai_analyses (news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at, source)
		VALUES ('newest', 's', '{พลังงาน}', '{PTT}', 'bullish', '2026-06-22T02:15:00Z', 'webhook')`)
	th := testTheme("t1", frozenNow)
	th.NewsIDs = []string{"older", "tie-b", "newest", "tie-a"}
	insertTheme(t, s, th)
	insertTheme(t, s, testTheme("empty", frozenNow))

	got, err := s.ListThemeArticles(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, n := range got {
		ids = append(ids, n.ID)
	}
	if diff := cmp.Diff([]string{"newest", "tie-a", "tie-b", "older"}, ids); diff != "" {
		t.Errorf("constituent order (-want +got):\n%s", diff)
	}
	if a := got[0].AIAnalysis; a == nil || a.Sentiment != domain.SentimentBullish || len(a.AffectedStocks) != 1 {
		t.Errorf("newest article analysis = %+v, want the joined analysis", a)
	}
	if got[1].AIAnalysis != nil || got[1].StockImpacts == nil {
		t.Errorf("pending article = %+v, want nil analysis and non-nil impacts", got[1])
	}

	for _, id := range []string{"empty", "missing"} {
		got, err := s.ListThemeArticles(ctx, id)
		if err != nil || got == nil || len(got) != 0 {
			t.Errorf("ListThemeArticles(%q) = %#v, %v; want an empty, non-nil list", id, got, err)
		}
	}
}
