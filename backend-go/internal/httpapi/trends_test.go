package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type themesStub struct {
	mu          sync.Mutex
	activeCalls int
	getIDs      []string
	active      []domain.Theme
	theme       domain.Theme
	articles    []domain.NewsItem
	err         error
}

func (s *themesStub) Active(context.Context) ([]domain.Theme, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.activeCalls++
	return s.active, s.err
}

func (s *themesStub) Get(_ context.Context, id string) (domain.Theme, []domain.NewsItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getIDs = append(s.getIDs, id)
	return s.theme, s.articles, s.err
}

func themesHandler(stub *themesStub) (http.Handler, *bytes.Buffer) {
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: stub}), &buf
}

func sampleTheme() domain.Theme {
	return domain.Theme{
		ID:               "theme-fed-energy",
		Name:             "n",
		Description:      "d",
		OverallSentiment: domain.SentimentBullish,
		ArticleCount:     2,
		// A non-UTC instant with sub-microsecond digits: the wire form is UTC, 6 digits.
		LastArticleAt: time.Date(2026, 6, 22, 7, 0, 0, 123_456_789, time.FixedZone("ICT", 7*3600)),
		CreatedAt:     time.Date(2026, 6, 21, 22, 0, 0, 0, time.UTC),
	}
}

const sampleThemeSummary = `{"theme_id":"theme-fed-energy","name":"n","description":"d","overall_sentiment":"bullish","article_count":2,` +
	`"last_article_at":"2026-06-22T00:00:00.123456Z","created_at":"2026-06-21T22:00:00.000000Z"`

// Failure modes first: no active theme is [] (never null), for a nil and an empty list (DW-33).
func TestListThemesEmpty(t *testing.T) {
	t.Parallel()
	for _, list := range [][]domain.Theme{nil, {}} {
		h, _ := themesHandler(&themesStub{active: list})
		rec := getNews(h, "/trends/")
		if rec.Code != http.StatusOK || rec.Body.String() != `[]` {
			t.Errorf("GET /trends/ with %#v = %d %s, want 200 []", list, rec.Code, rec.Body.String())
		}
	}
}

func TestThemeNotFoundAndArchived(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantBody   string
	}{
		{"unknown", fmt.Errorf("service: get theme: %w", domain.ErrNotFound), 404, `{"detail":"Theme not found"}`},
		{"archived", fmt.Errorf("service: theme %q: %w", "x", domain.ErrArchived), 410, `{"detail":"Theme archived"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, logs := themesHandler(&themesStub{err: tc.err})
			rec := getNews(h, "/trends/x")
			if rec.Code != tc.wantStatus || rec.Body.String() != tc.wantBody || rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("GET /trends/x = %d %s, want %d %s", rec.Code, rec.Body.String(), tc.wantStatus, tc.wantBody)
			}
			if strings.Contains(logs.String(), `"level":"ERROR"`) {
				t.Errorf("a %s theme must not log an ERROR:\n%s", tc.name, logs.String())
			}
		})
	}
}

func TestThemesStoreFailureIs500(t *testing.T) {
	t.Parallel()
	for path, msg := range map[string]string{"/trends/": "list themes failed", "/trends/x": "get theme failed"} {
		h, logs := themesHandler(&themesStub{err: errors.New("db down")})
		rec := getNews(h, path)
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
			t.Errorf("GET %s = %d %s, want the generic 500", path, rec.Code, rec.Body.String())
		}
		if got := linesWithMsg(logLines(t, logs), msg); len(got) != 1 || got[0]["level"] != "ERROR" || got[0]["err"] != "db down" {
			t.Errorf("GET %s: want one ERROR %q with the cause, got %v", path, msg, got)
		}
	}
}

func TestListThemesBody(t *testing.T) {
	t.Parallel()
	other := sampleTheme()
	other.ID, other.OverallSentiment = "theme-b", domain.SentimentBearish
	h, _ := themesHandler(&themesStub{active: []domain.Theme{sampleTheme(), other}})
	rec := getNews(h, "/trends/")
	want := `[` + sampleThemeSummary + `},` + strings.Replace(strings.Replace(sampleThemeSummary, "theme-fed-energy", "theme-b", 1), "bullish", "bearish", 1) + `}]`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("GET /trends/ = %d\n got %s\nwant %s", rec.Code, rec.Body.String(), want)
	}
}

// The detail is the summary plus constituent_articles as full NewsItems, in the
// order the service returned them (newest first).
func TestGetThemeBody(t *testing.T) {
	t.Parallel()
	stub := &themesStub{
		theme: sampleTheme(),
		articles: []domain.NewsItem{
			{ID: "news-002", Category: domain.Category("พลังงาน"), PublishedAt: time.Date(2026, 6, 21, 22, 0, 0, 0, time.UTC)},
			{ID: "news-001", Category: domain.Category("ดอกเบี้ยโลก"), PublishedAt: time.Date(2026, 6, 21, 21, 0, 0, 0, time.UTC),
				AIAnalysis: &domain.AIAnalysis{Sentiment: domain.SentimentBullish, AnalysisAt: time.Date(2026, 6, 21, 21, 15, 0, 0, time.UTC)}},
		},
	}
	h, _ := themesHandler(stub)
	rec := getNews(h, "/trends/theme-fed-energy")
	want := sampleThemeSummary + `,"constituent_articles":[` +
		`{"id":"news-002","headline":"","summary":"","source_url":"","content":"","category":"พลังงาน","published_at":"2026-06-21T22:00:00.000000Z","source":"","ai_analysis":null,"stock_impacts":[],"featured":false},` +
		`{"id":"news-001","headline":"","summary":"","source_url":"","content":"","category":"ดอกเบี้ยโลก","published_at":"2026-06-21T21:00:00.000000Z","source":"",` +
		`"ai_analysis":{"summary":"","affected_sectors":[],"affected_stocks":[],"sentiment":"bullish","analysis_at":"2026-06-21T21:15:00.000000Z"},"stock_impacts":[],"featured":false}]}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("GET /trends/theme-fed-energy = %d\n got %s\nwant %s", rec.Code, rec.Body.String(), want)
	}
	if len(stub.getIDs) != 1 || stub.getIDs[0] != "theme-fed-energy" {
		t.Errorf("service asked for %q, want [theme-fed-energy]", stub.getIDs)
	}

	// No constituents (all purged): [] and never null.
	h, _ = themesHandler(&themesStub{theme: sampleTheme()})
	if rec := getNews(h, "/trends/theme-fed-energy"); !strings.HasSuffix(rec.Body.String(), `"constituent_articles":[]}`) {
		t.Errorf("theme without articles = %s, want constituent_articles []", rec.Body.String())
	}
}

// Same id guards as GET /news/{id} (D-184): answered before any service call.
func TestGetThemeIDGuards(t *testing.T) {
	t.Parallel()
	tests := []struct{ path, want string }{
		{"/trends/%FF", `{"detail":"Theme not found"}`},
		{"/trends/a%00b", `{"detail":"Theme not found"}`},
		{"/trends/a%2Fb", `{"detail":"Not Found"}`},
	}
	for _, tc := range tests {
		stub := &themesStub{theme: sampleTheme()}
		h, _ := themesHandler(stub)
		rec := getNews(h, tc.path)
		if rec.Code != http.StatusNotFound || rec.Body.String() != tc.want {
			t.Errorf("GET %s = %d %s, want 404 %s", tc.path, rec.Code, rec.Body.String(), tc.want)
		}
		if len(stub.getIDs) != 0 {
			t.Errorf("GET %s called the service with %q", tc.path, stub.getIDs)
		}
	}
}

func TestTrendsRedirectsDoNotRead(t *testing.T) {
	t.Parallel()
	stub := &themesStub{}
	h, _ := themesHandler(stub)
	for _, path := range []string{"/trends", "/trends/x/"} {
		if rec := getNews(h, path); rec.Code != http.StatusTemporaryRedirect || rec.Body.Len() != 0 {
			t.Errorf("GET %s = %d %q, want 307 with no body", path, rec.Code, rec.Body.String())
		}
	}
	if stub.activeCalls != 0 || len(stub.getIDs) != 0 {
		t.Errorf("a redirect called the service (%d lists, gets %q)", stub.activeCalls, stub.getIDs)
	}
}
