//go:build integration

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// The fixture instant: v1's seed was recorded with "now" frozen here.
var frozenNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

const insertArticle = `INSERT INTO news_items (id, headline, source, source_url, content, content_hash, category, published_at)
VALUES ($1, 'h', 'S', $2, 'c', $3, 'พลังงาน', $4)`

func addArticle(t *testing.T, s *Store, id string, published time.Time) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), insertArticle, id, "https://x.test/"+id, domain.ContentHash(id), published); err != nil {
		t.Fatalf("insert %s: %v", id, err)
	}
}

func TestSchemaNamesFollowTheConventions(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	rows, err := s.pool.Query(ctx, `
		SELECT conname FROM pg_constraint
		WHERE conrelid IN ('news_items'::regclass, 'ai_analyses'::regclass, 'daily_briefs'::regclass, 'themes'::regclass, 'theme_articles'::regclass,
		                  'market_snapshot'::regclass, 'sector_performance'::regclass) AND contype IN ('u', 'c')
		UNION ALL
		SELECT indexname FROM pg_indexes WHERE tablename IN ('news_items', 'ai_analyses', 'daily_briefs', 'themes', 'theme_articles', 'market_snapshot', 'sector_performance') AND indexname LIKE 'idx_%'
		ORDER BY 1`)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"ck_ai_analyses_affected_sectors_max", "ck_ai_analyses_affected_stocks_max",
		"ck_ai_analyses_model_prompt_version", "ck_ai_analyses_sentiment", "ck_ai_analyses_source",
		"ck_daily_briefs_key_developments_count", "ck_daily_briefs_overall_sentiment",
		"ck_market_snapshot_single_row",
		"ck_news_items_category", "ck_news_items_source_url", "ck_news_items_stock_impacts_array",
		"ck_sector_performance_change_pct_finite", "ck_sector_performance_direction", "ck_sector_performance_direction_sign",
		"ck_themes_overall_sentiment",
		"idx_news_items_category_published_at", "idx_news_items_published_at",
		"uq_news_items_content_hash", "uq_news_items_source_url",
	}
	if diff := cmp.Diff(want, names); diff != "" {
		t.Errorf("constraint and index names (-want +got):\n%s", diff)
	}
}

// The database enforces the invariants itself (D-044): each bad row is refused
// by the named constraint.
func TestSchemaConstraintsRejectBadRows(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	addArticle(t, s, "a1", frozenNow)
	const analysis = `INSERT INTO ai_analyses (news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at, source, model, prompt_version)
		VALUES ($1, 's', $2, $3, $4, now(), $5, $6, $7)`
	tests := []struct {
		name, sql string
		args      []any
		want      string
	}{
		{"ftp url", insertArticle, []any{"b1", "ftp://x.test/b1", domain.ContentHash("b1"), frozenNow}, "ck_news_items_source_url"},
		{"same url", insertArticle, []any{"b2", "https://x.test/a1", domain.ContentHash("b2"), frozenNow}, "uq_news_items_source_url"},
		{"same content hash", insertArticle, []any{"b3", "https://x.test/b3", domain.ContentHash("a1"), frozenNow}, "uq_news_items_content_hash"},
		{"stock_impacts not an array (DW-39)", `UPDATE news_items SET stock_impacts = '{}' WHERE id = $1`, []any{"a1"}, "ck_news_items_stock_impacts_array"},
		{"unknown category", `INSERT INTO news_items (id, headline, source, source_url, content, content_hash, category, published_at) VALUES ('b4', 'h', 'S', 'https://x.test/b4', 'c', $1, 'energy', now())`, []any{domain.ContentHash("b4")}, "ck_news_items_category"},
		{"sentiment", analysis, []any{"a1", []string{}, []string{}, "very-bullish", "webhook", nil, nil}, "ck_ai_analyses_sentiment"},
		{"4 sectors", analysis, []any{"a1", []string{"a", "b", "c", "d"}, []string{}, "neutral", "webhook", nil, nil}, "ck_ai_analyses_affected_sectors_max"},
		{"6 stocks", analysis, []any{"a1", []string{}, []string{"A", "B", "C", "D", "E", "F"}, "neutral", "webhook", nil, nil}, "ck_ai_analyses_affected_stocks_max"},
		{"unknown source", analysis, []any{"a1", []string{}, []string{}, "neutral", "seed", "m", "p"}, "ck_ai_analyses_source"},
		{"worker without model", analysis, []any{"a1", []string{}, []string{}, "neutral", "worker", nil, "p"}, "ck_ai_analyses_model_prompt_version"},
		{"worker without prompt version", analysis, []any{"a1", []string{}, []string{}, "neutral", "worker", "m", nil}, "ck_ai_analyses_model_prompt_version"},
		{"unknown article", analysis, []any{"nope", []string{}, []string{}, "neutral", "webhook", nil, nil}, "ai_analyses_news_id_fkey"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := s.pool.Exec(ctx, tc.sql, tc.args...)
			var pgErr *pgconn.PgError
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tc.want {
				t.Errorf("error = %v, want a violation of %s", err, tc.want)
			}
		})
	}

	// Allowed: a worker analysis with model and prompt version, at the limits.
	if _, err := s.pool.Exec(ctx, analysis, "a1", []string{"a", "b", "c"}, []string{"A", "B", "C", "D", "E"}, "bearish", "worker", "m", "p"); err != nil {
		t.Fatalf("valid worker analysis refused: %v", err)
	}
	// ON DELETE CASCADE: deleting the article removes its analysis.
	exec(t, s, `DELETE FROM news_items WHERE id = 'a1'`)
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM ai_analyses`).Scan(&n); err != nil || n != 0 {
		t.Errorf("analyses after deleting the article = %d, %v; want 0", n, err)
	}
}

func countRows(t *testing.T, s *Store, table string) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// AC: the seed runs twice without duplicates; the second run refreshes the
// timestamps to the new now (v1 rebuilt its seed at every start) and keeps created_at.
func TestSeedDemoTwice(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	later := frozenNow.Add(48 * time.Hour)
	if err := s.SeedDemo(ctx, later); err != nil {
		t.Fatal(err)
	}
	if a, b := countRows(t, s, "news_items"), countRows(t, s, "ai_analyses"); a != 5 || b != 5 {
		t.Fatalf("after two seeds: %d articles, %d analyses; want 5 and 5", a, b)
	}
	var published, analysed, created time.Time
	var source string
	var tracked bool
	err := s.pool.QueryRow(ctx, `SELECT n.published_at, a.analysis_at, n.created_at, a.source, n.analysis_tracked
		FROM news_items n JOIN ai_analyses a ON a.news_id = n.id WHERE n.id = 'news-001'`).Scan(&published, &analysed, &created, &source, &tracked)
	if err != nil {
		t.Fatal(err)
	}
	if !published.Equal(later.Add(-6*time.Hour)) || !analysed.Equal(later.Add(-5*time.Hour-45*time.Minute)) {
		t.Errorf("news-001 published %v analysed %v, want relative to the second seed's now", published, analysed)
	}
	if !created.Equal(frozenNow) || source != "webhook" || tracked {
		t.Errorf("news-001 created_at %v source %q tracked %v; want the first seed's now, webhook, false", created, source, tracked)
	}
}

func ids(items []domain.NewsItem) []string {
	out := make([]string, 0, len(items))
	for _, it := range items {
		out = append(out, it.ID)
	}
	return out
}

func TestListNewsFromTheSeed(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	since := frozenNow.Add(-7 * 24 * time.Hour)

	items, err := s.ListNews(ctx, since, "", 20)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"news-005", "news-004", "news-003", "news-002", "news-001"}, ids(items)); diff != "" {
		t.Fatalf("ids (-want +got):\n%s", diff)
	}
	first := items[4] // news-001, the featured one
	if !first.PublishedAt.Equal(time.Date(2026, 6, 21, 21, 0, 0, 0, time.UTC)) || !first.Featured || first.Category != domain.CategoryGlobalRates || first.Source != "Bloomberg" {
		t.Errorf("news-001 = %+v", first)
	}
	if first.AIAnalysis == nil || first.AIAnalysis.Sentiment != domain.SentimentBullish ||
		!first.AIAnalysis.AnalysisAt.Equal(time.Date(2026, 6, 21, 21, 15, 0, 0, time.UTC)) ||
		!slices.Equal(first.AIAnalysis.AffectedSectors, []string{"อสังหาฯ", "สาธารณูปโภค", "ธนาคาร"}) {
		t.Errorf("news-001 analysis = %+v", first.AIAnalysis)
	}
	if len(first.StockImpacts) != 6 || first.StockImpacts[0] != (domain.StockImpact{Symbol: "SPALI", Direction: domain.DirectionPositive}) || first.StockImpacts[5].Reason != nil {
		t.Errorf("news-001 stock impacts = %+v", first.StockImpacts)
	}

	energy, err := s.ListNews(ctx, since, domain.CategoryEnergy, 20)
	if err != nil || !slices.Equal(ids(energy), []string{"news-002"}) {
		t.Errorf("energy = %v, %v", ids(energy), err)
	}
	one, err := s.ListNews(ctx, since, "", 1)
	if err != nil || !slices.Equal(ids(one), []string{"news-005"}) {
		t.Errorf("limit 1 = %v, %v", ids(one), err)
	}
	none, err := s.ListNews(ctx, frozenNow.Add(time.Hour), "", 20)
	if err != nil || none == nil || len(none) != 0 {
		t.Errorf("nothing in the window = %#v, %v; want an empty, non-nil slice", none, err)
	}
}

// DW-21(b): the retention window is "published_at >= now − N days" exactly as
// in v1 — an article at the cutoff is listed, one a microsecond older is not.
// A pending article (no analysis row) lists with a nil analysis and no impacts.
func TestListNewsRetentionBoundaryAndPendingItem(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	since := frozenNow.Add(-7 * 24 * time.Hour)
	addArticle(t, s, "at-cutoff", since)
	addArticle(t, s, "too-old", since.Add(-time.Microsecond))
	addArticle(t, s, "pending", frozenNow.Add(-time.Hour))

	items, err := s.ListNews(ctx, since, "", 50)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"pending", "at-cutoff"}, ids(items)); diff != "" {
		t.Fatalf("ids (-want +got):\n%s", diff)
	}
	p := items[0]
	if p.AIAnalysis != nil || p.StockImpacts == nil || len(p.StockImpacts) != 0 || p.Featured || p.Summary != "" || p.SourceURL == "" || p.Source == "" {
		t.Errorf("pending item = %+v; want nil analysis, empty impacts, defaults", p)
	}
}

// Equal published_at: id breaks the tie, so the order never depends on the plan.
func TestListNewsTieOrder(t *testing.T) {
	s := migratedStore(t)
	for _, id := range []string{"c", "a", "b"} {
		addArticle(t, s, id, frozenNow)
	}
	items, err := s.ListNews(context.Background(), frozenNow.Add(-time.Hour), "", 20)
	if err != nil || !slices.Equal(ids(items), []string{"a", "b", "c"}) {
		t.Errorf("tie order = %v, %v; want a, b, c", ids(items), err)
	}
}

// GET /news/{id}: the same mapping as the feed, any age, ErrNotFound when absent.
func TestGetNews(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	addArticle(t, s, "pending", frozenNow.Add(-time.Hour))
	addArticle(t, s, "ancient", frozenNow.Add(-365*24*time.Hour)) // far outside any retention window

	seeded, err := s.GetNews(ctx, "news-001")
	if err != nil {
		t.Fatal(err)
	}
	listed, err := s.ListNews(ctx, frozenNow.Add(-7*24*time.Hour), domain.CategoryGlobalRates, 1)
	if err != nil || len(listed) != 1 {
		t.Fatalf("list = %v, %v", ids(listed), err)
	}
	if diff := cmp.Diff(listed[0], seeded); diff != "" {
		t.Errorf("GetNews(news-001) differs from the feed's item (-list +get):\n%s", diff)
	}

	p, err := s.GetNews(ctx, "pending")
	if err != nil || p.AIAnalysis != nil || p.StockImpacts == nil || len(p.StockImpacts) != 0 {
		t.Errorf("pending = %+v, %v; want nil analysis and empty impacts", p, err)
	}
	if old, err := s.GetNews(ctx, "ancient"); err != nil || old.ID != "ancient" {
		t.Errorf("ancient = %+v, %v; detail has no retention window", old, err)
	}
	for _, id := range []string{"does-not-exist", "", "NEWS-001"} {
		if _, err := s.GetNews(ctx, id); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("GetNews(%q) error = %v, want domain.ErrNotFound", id, err)
		}
	}
}
