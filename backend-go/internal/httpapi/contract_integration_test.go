//go:build integration

package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
	"uuid"

	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/service"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// seededHandler wires the real stack (store → service → handler), as main does,
// on the test database: reset, migrated, seeded at the recording instant.
// Test-only wiring: production httpapi code never imports store (D-180).
func seededHandler(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	return seededHandlerAt(t, recordingInstant)
}

// seededHandlerAt is seededHandler with the services' clock fixed at now; the
// seed is still written at the recording instant.
func seededHandlerAt(t *testing.T, now time.Time) (http.Handler, *bytes.Buffer) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test-integration` (see README)")
	}
	ctx := context.Background()
	// Reset first (D-181): a stale or half-migrated schema from an earlier run
	// must not be reused; the parity run always starts from the real migrations.
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	_, err = conn.Exec(ctx, `DROP TABLE IF EXISTS sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version CASCADE`)
	_ = conn.Close(ctx)
	if err != nil {
		t.Fatal(err)
	}
	m, err := store.NewMigrator(url)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	_ = m.Close()

	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := db.SeedDemo(ctx, recordingInstant); err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	h := NewHandler(logx.New(&logs, slog.LevelDebug), testOrigins, Deps{
		Ready:  db,
		News:   service.NewNews(db, clock.Fixed{T: now}, 7), // the recorder set NEWS_RETENTION_DAYS=7
		Brief:  service.NewBrief(db, clock.Fixed{T: now}),
		Themes: service.NewThemes(db, clock.Fixed{T: now}),
		Market: service.NewMarket(db, clock.Fixed{T: now}),
		// As main does with SEED_DEMO_DATA=true, which the seed above stands for.
		LegacyMarket: true,
	})
	return h, &logs
}

// Stories 2.3a/2.3b/2.4/2.5/2.6: every recorded /news* case (list, 422s,
// categories, detail, 404, redirect, pending article), the daily brief and its
// redirect, the trends cases (empty list, then the fixture themes: list,
// active, 410, 404, redirect), every /market/* case (seeded snapshot, empty
// sectors, legacy data, then the fixture sectors) and the router-level 404/405
// cases, against the seed.
func TestContractParityWithDatabase(t *testing.T) {
	if slices.Index(replayedWithDB, pendingCase) != len(replayedWithDB)-1 {
		t.Fatalf("%s must be the last DB case: its article would change the list cases", pendingCase)
	}
	if err := themesOrder(); err != nil {
		t.Fatal(err)
	}
	if err := sectorsOrder(); err != nil {
		t.Fatal(err)
	}
	h, logs := seededHandler(t)
	for _, name := range replayedWithDB {
		t.Run(name, func(t *testing.T) {
			var subst map[string]string
			switch name {
			case pendingCase:
				subst = insertPendingArticle(t, name)
			case themesCase:
				insertFixtureThemes(t)
			case sectorsCase:
				insertFixtureSectors(t)
			}
			assertParity(t, h, name, subst)
		})
	}
	if t.Failed() {
		t.Logf("handler log:\n%s", logs.String())
	}
}

// insertPendingArticle stores the article of a GET /news/{id} fixture as a
// news_items row without an analysis — what ingest (Story 3.2) will write — under
// a fresh UUIDv4, and returns the substitution fixture id → that id, so the
// replay asks for v2's id and the body must carry exactly it (rule d).
func insertPendingArticle(t *testing.T, name string) map[string]string {
	t.Helper()
	fx := loadFixture(t, name)
	var a struct {
		ID           string          `json:"id"`
		Headline     string          `json:"headline"`
		Summary      string          `json:"summary"`
		SourceURL    string          `json:"source_url"`
		Content      string          `json:"content"`
		Category     domain.Category `json:"category"`
		PublishedAt  time.Time       `json:"published_at"`
		Source       string          `json:"source"`
		AIAnalysis   json.RawMessage `json:"ai_analysis"`
		StockImpacts json.RawMessage `json:"stock_impacts"`
		Featured     bool            `json:"featured"`
	}
	if err := json.Unmarshal(fx.Response.Body, &a); err != nil {
		t.Fatal(err)
	}
	if string(a.AIAnalysis) != "null" {
		t.Fatalf("%s: fixture article has an analysis; this helper inserts pending articles only", name)
	}
	if string(a.StockImpacts) != "[]" {
		// The INSERT relies on the column default '[]'.
		t.Fatalf("%s: fixture article has stock_impacts %s; this helper inserts none", name, a.StockImpacts)
	}
	id := uuid.NewV4().String() // v1 ids are UUIDv4; New() does not promise a version
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	hash := sha256.Sum256([]byte(a.Content))
	_, err = conn.Exec(ctx, `INSERT INTO news_items
		(id, headline, summary, source, source_url, content, content_hash, category, published_at, featured)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		id, a.Headline, a.Summary, a.Source, a.SourceURL, a.Content, hex.EncodeToString(hash[:]), string(a.Category), a.PublishedAt, a.Featured)
	if err != nil {
		t.Fatalf("insert %s article: %v", name, err)
	}
	return map[string]string{a.ID: id}
}

// insertFixtureThemes stores the themes the fixture script pushed to v1 through
// POST /webhooks/themes (themeInputs), with the same field values, through the
// test-only store helper — what the themes job (Epic 7, Story 7.2) will write (D-081).
// run_date, which v1 did not have, is the Bangkok date of created_at.
func insertFixtureThemes(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	db, err := store.Open(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range themeInputs {
		fx := loadFixture(t, name)
		var p struct {
			ThemeID               string           `json:"theme_id"`
			Name                  string           `json:"name"`
			Description           string           `json:"description"`
			OverallSentiment      domain.Sentiment `json:"overall_sentiment"`
			ArticleCount          int              `json:"article_count"`
			LastArticleAt         time.Time        `json:"last_article_at"`
			CreatedAt             time.Time        `json:"created_at"`
			ConstituentArticleIDs []string         `json:"constituent_article_ids"`
		}
		dec := json.NewDecoder(bytes.NewReader(fx.Request.Body))
		dec.DisallowUnknownFields() // a re-recorded payload with a new field must be looked at
		if err := dec.Decode(&p); err != nil {
			t.Fatalf("%s request body: %v", name, err)
		}
		err := db.InsertThemeForTest(ctx, store.TestTheme{
			Theme: domain.Theme{
				ID:               p.ThemeID,
				Name:             p.Name,
				Description:      p.Description,
				OverallSentiment: p.OverallSentiment,
				ArticleCount:     p.ArticleCount,
				LastArticleAt:    p.LastArticleAt,
				CreatedAt:        p.CreatedAt,
			},
			RunDate: domain.DateOf(p.CreatedAt.In(clock.Bangkok)),
			NewsIDs: p.ConstituentArticleIDs,
		})
		if err != nil {
			t.Fatalf("insert %s theme: %v", name, err)
		}
	}
}

// insertFixtureSectors stores the sectors the fixture script pushed to v1
// through POST /webhooks/sector-performance (sectorInput), with the same values
// in the same order, through the test-only store helper — what a market-data
// provider (D-052) would write.
func insertFixtureSectors(t *testing.T) {
	t.Helper()
	fx := loadFixture(t, sectorInput)
	var rows []struct {
		SectorName   string           `json:"sector_name"`
		ChangePct    float64          `json:"change_pct"`
		Direction    domain.Direction `json:"direction"`
		TopArticleID *string          `json:"top_article_id"`
		UpdatedAt    time.Time        `json:"updated_at"`
	}
	dec := json.NewDecoder(bytes.NewReader(fx.Request.Body))
	dec.DisallowUnknownFields() // a re-recorded payload with a new field must be looked at
	if err := dec.Decode(&rows); err != nil {
		t.Fatalf("%s request body: %v", sectorInput, err)
	}
	sectors := make([]domain.SectorPerformance, 0, len(rows))
	for _, r := range rows {
		sectors = append(sectors, domain.SectorPerformance(r))
	}
	ctx := context.Background()
	db, err := store.Open(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := db.InsertSectorsForTest(ctx, sectors); err != nil {
		t.Fatalf("insert %s sectors: %v", sectorInput, err)
	}
}

// AC 3 on the full stack: a stored snapshot the widgets must not show (a
// direction against the sign, a number beyond float64) is a logged 500, never
// served; removing the row gives the honest 404.
func TestMarketSnapshotBadDataWithDatabase(t *testing.T) {
	h, logs := seededHandler(t)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, payload := range []string{
		`{"indices":[{"name":"SET Index","value":1384.52,"change_pct":-0.6,"direction":"positive"}],"tickers":[],"market_open":true}`,
		`{"indices":[{"name":"SET Index","value":1e400,"change_pct":0.6,"direction":"positive"}],"tickers":[],"market_open":true}`,
	} {
		if _, err := conn.Exec(ctx, `UPDATE market_snapshot SET payload = $1::text::jsonb WHERE id = 1`, payload); err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/market/snapshot", nil))
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
			t.Errorf("payload %s: GET /market/snapshot = %d %s, want the generic 500", payload, rec.Code, rec.Body.String())
		}
	}
	if n := strings.Count(logs.String(), `"msg":"get market snapshot failed"`); n != 2 {
		t.Errorf("want two ERROR \"get market snapshot failed\" lines, got %d:\n%s", n, logs.String())
	}
	if _, err := conn.Exec(ctx, `DELETE FROM market_snapshot`); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/market/snapshot", nil))
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"No market snapshot available"}` {
		t.Errorf("no row: GET /market/snapshot = %d %s, want 404", rec.Code, rec.Body.String())
	}
}

// DW-40 on the real stack: pgx fails a query on a cancelled context, and the
// handlers answer it as a client disconnect (499, INFO), not a database error.
func TestCancelledRequestWithDatabase(t *testing.T) {
	h, logs := seededHandler(t)
	for _, path := range []string{"/news/", "/news/news-001", "/ready", "/daily-brief/", "/trends/", "/trends/x", "/market/snapshot", "/market/sectors"} {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx))
		if rec.Code != statusClientClosedRequest || rec.Body.Len() != 0 {
			t.Errorf("GET %s with a cancelled context = %d %q, want 499 and no body", path, rec.Code, rec.Body.String())
		}
	}
	if s := logs.String(); strings.Contains(s, `"level":"ERROR"`) || strings.Contains(s, `"level":"WARN"`) || strings.Count(s, `"msg":"request cancelled"`) != 8 {
		t.Errorf("want eight INFO \"request cancelled\" lines and no ERROR/WARN:\n%s", s)
	}
}

// Story 2.4 on the full stack: the seed's brief (dated 2026-06-22) is today's
// from 17:00Z on 21 June (00:00 in Bangkok), yesterday's fallback one Bangkok
// day later, and gone (404) two days later — the D-054 default (⏳ OWNER, M-4).
func TestDailyBriefFallbackWithDatabase(t *testing.T) {
	tests := []struct {
		name       string
		now        time.Time
		wantStatus int
		wantBody   string
	}{
		{"01:30 Bangkok, still 21 June in UTC: today", time.Date(2026, 6, 21, 18, 30, 0, 0, time.UTC), 200, `"brief_date":"2026-06-22","is_fallback":false}`},
		{"23:59 Bangkok on 22 June: today", time.Date(2026, 6, 22, 16, 59, 59, 0, time.UTC), 200, `"brief_date":"2026-06-22","is_fallback":false}`},
		{"00:00 Bangkok on 23 June: yesterday's, as fallback", time.Date(2026, 6, 22, 17, 0, 0, 0, time.UTC), 200, `"brief_date":"2026-06-22","is_fallback":true}`},
		{"23:59 Bangkok on 23 June: still the fallback", time.Date(2026, 6, 23, 16, 59, 59, 0, time.UTC), 200, `"brief_date":"2026-06-22","is_fallback":true}`},
		{"00:00 Bangkok on 24 June: none", time.Date(2026, 6, 23, 17, 0, 0, 0, time.UTC), 404, `{"detail":"No daily brief available"}`},
		{"20 June in Bangkok: a brief dated after today is not served", time.Date(2026, 6, 20, 3, 0, 0, 0, time.UTC), 404, `{"detail":"No daily brief available"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, logs := seededHandlerAt(t, tc.now)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/daily-brief/", nil))
			if rec.Code != tc.wantStatus || !strings.HasSuffix(rec.Body.String(), tc.wantBody) {
				t.Errorf("GET /daily-brief/ = %d %s, want %d …%s", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if strings.Contains(logs.String(), `"level":"ERROR"`) {
				t.Errorf("unexpected ERROR:\n%s", logs.String())
			}
		})
	}
}

// Story 2.5 on the full stack (real SQL and service rule together): the fixture
// theme is active until its newest article is exactly 48 h old, then 410 and
// gone from the list; a superseded theme is 410 even with a recent article.
func TestTrendsArchiveWithDatabase(t *testing.T) {
	lastArticle := time.Date(2026, 6, 22, 0, 0, 0, 0, time.UTC) // theme-fed-energy
	tests := []struct {
		name       string
		now        time.Time
		wantList   string
		wantStatus int
	}{
		{"recording instant", recordingInstant, `[{"theme_id":"theme-fed-energy"`, 200},
		{"1 ns before 48 h", lastArticle.Add(48*time.Hour - time.Nanosecond), `[{"theme_id":"theme-fed-energy"`, 200},
		{"exactly 48 h", lastArticle.Add(48 * time.Hour), `[]`, 410},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			h, logs := seededHandlerAt(t, tc.now)
			insertFixtureThemes(t)
			list := httptest.NewRecorder()
			h.ServeHTTP(list, httptest.NewRequest(http.MethodGet, "/trends/", nil))
			if list.Code != 200 || !strings.HasPrefix(list.Body.String(), tc.wantList) {
				t.Errorf("GET /trends/ = %d %s, want 200 %s…", list.Code, list.Body.String(), tc.wantList)
			}
			item := httptest.NewRecorder()
			h.ServeHTTP(item, httptest.NewRequest(http.MethodGet, "/trends/theme-fed-energy", nil))
			if item.Code != tc.wantStatus {
				t.Errorf("GET /trends/theme-fed-energy = %d %s, want %d", item.Code, item.Body.String(), tc.wantStatus)
			}
			if strings.Contains(logs.String(), `"level":"ERROR"`) {
				t.Errorf("unexpected ERROR:\n%s", logs.String())
			}
		})
	}

	t.Run("superseded with a recent article", func(t *testing.T) {
		h, _ := seededHandler(t)
		superseded := recordingInstant.Add(-time.Hour)
		db, err := store.Open(context.Background(), os.Getenv("TEST_DATABASE_URL"))
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		err = db.InsertThemeForTest(context.Background(), store.TestTheme{
			Theme: domain.Theme{
				ID: "theme-replaced", Name: "n", Description: "d", OverallSentiment: domain.SentimentNeutral,
				ArticleCount: 2, LastArticleAt: recordingInstant.Add(-time.Minute), CreatedAt: recordingInstant.Add(-2 * time.Hour),
				SupersededAt: &superseded,
			},
			RunDate: domain.DateOf(recordingInstant.In(clock.Bangkok)),
			NewsIDs: []string{"news-001", "news-002"},
		})
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/trends/theme-replaced", nil))
		if rec.Code != http.StatusGone || rec.Body.String() != `{"detail":"Theme archived"}` {
			t.Errorf("GET /trends/theme-replaced = %d %s, want 410 Theme archived", rec.Code, rec.Body.String())
		}
		rec = httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/trends/", nil))
		if rec.Body.String() != `[]` {
			t.Errorf("GET /trends/ = %s, want [] (a superseded theme is not listed)", rec.Body.String())
		}
	})
}
