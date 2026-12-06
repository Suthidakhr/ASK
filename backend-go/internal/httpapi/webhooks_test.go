package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// fakeIngester records what the handler passes on and answers res, err.
type fakeIngester struct {
	mu  sync.Mutex
	got []domain.NewArticle
	res domain.IngestResult
	err error
}

func (f *fakeIngester) Ingest(_ context.Context, a domain.NewArticle) (domain.IngestResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.got = append(f.got, a)
	return f.res, f.err
}

func (f *fakeIngester) calls() []domain.NewArticle {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.got
}

const (
	ingestPath     = "/webhooks/news-ingest"
	ingestHeadline = "ธปท. คงดอกเบี้ยนโยบายที่ 2.00%"
	ingestContent  = "<p>คณะกรรมการนโยบายการเงินมีมติคงอัตราดอกเบี้ย</p>"
)

// ingestFields is a valid v1 payload; tests copy and change it.
func ingestFields() map[string]any {
	return map[string]any{
		"headline":     ingestHeadline,
		"source":       "Bangkok Post",
		"source_url":   "https://www.bangkokpost.com/business/x",
		"published_at": "2026-06-21T16:00:00+07:00",
		"category":     "ดอกเบี้ยโลก",
		"content":      ingestContent,
		"summary":      "กนง. คงดอกเบี้ยตามคาด",
		"featured":     false,
	}
}

func ingestBody(t *testing.T, change func(m map[string]any)) string {
	t.Helper()
	m := ingestFields()
	if change != nil {
		change(m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type ingestHarness struct {
	h     http.Handler
	logs  *bytes.Buffer
	token string
	fake  *fakeIngester
}

// newIngestHarness is a full handler (middleware, guard, route) with a fake
// ingester; each test gets its own, so its own rate-limit bucket.
func newIngestHarness(t *testing.T, fake *fakeIngester) ingestHarness {
	t.Helper()
	var buf bytes.Buffer
	token := throwawayToken(t)
	h := newHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: &marketStub{now: recordingInstant}, Ingest: fake, Machine: MachineAuth{WebhookToken: token},
	}, newFakeNow().Now)
	return ingestHarness{h: h, logs: &buf, token: token, fake: fake}
}

func (ih ingestHarness) post(body io.Reader, contentLength int64) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, ingestPath, body)
	if contentLength != 0 {
		r.ContentLength = contentLength
	}
	r.Header.Set("Authorization", "Bearer "+ih.token)
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ih.h.ServeHTTP(rec, r)
	return rec
}

func (ih ingestHarness) postString(body string) *httptest.ResponseRecorder {
	return ih.post(strings.NewReader(body), 0)
}

// locs returns "field" (or "" for a body-level error) per 422 item, checking
// that each loc starts with "body" and that msg and type are present.
func locs(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d %s, want 422", rec.Code, rec.Body)
	}
	var body struct {
		Detail []struct {
			Loc  []string `json:"loc"`
			Msg  string   `json:"msg"`
			Type string   `json:"type"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("422 body %s: %v", rec.Body, err)
	}
	out := []string{}
	for _, d := range body.Detail {
		if len(d.Loc) == 0 || d.Loc[0] != "body" || len(d.Loc) > 2 || d.Msg == "" || d.Type == "" {
			t.Errorf("malformed item %+v", d)
			continue
		}
		field := ""
		if len(d.Loc) == 2 {
			field = d.Loc[1]
		}
		out = append(out, field)
	}
	return out
}

func TestNewsIngestValidation(t *testing.T) {
	t.Parallel()
	set := func(k string, v any) func(map[string]any) { return func(m map[string]any) { m[k] = v } }
	drop := func(keys ...string) func(map[string]any) {
		return func(m map[string]any) {
			for _, k := range keys {
				delete(m, k)
			}
		}
	}
	allRequired := []string{"headline", "source", "source_url", "published_at", "category", "content"}
	tests := []struct {
		name   string
		body   string               // used when change is nil and body is set
		change func(map[string]any) // applied to a valid payload
		want   []string
	}{
		{name: "headline missing", change: drop("headline"), want: []string{"headline"}},
		{name: "headline null", change: set("headline", nil), want: []string{"headline"}},
		{name: "headline a number", change: set("headline", 5), want: []string{"headline"}},
		{name: "headline empty", change: set("headline", ""), want: []string{"headline"}},
		{name: "source missing", change: drop("source"), want: []string{"source"}},
		{name: "source empty", change: set("source", ""), want: []string{"source"}},
		{name: "content missing", change: drop("content"), want: []string{"content"}},
		{name: "content empty", change: set("content", ""), want: []string{"content"}},
		{name: "content an object", change: set("content", map[string]any{}), want: []string{"content"}},
		{name: "content with no text after HTML (D-224)", change: set("content", "<p> </p>"), want: []string{"content"}},
		{name: "NUL in headline (D-224)", change: set("headline", "a\u0000b"), want: []string{"headline"}},
		{name: "NUL in content (D-224)", change: set("content", "text\u0000"), want: []string{"content"}},
		{name: "source_url ftp", change: set("source_url", "ftp://www.example.com/x"), want: []string{"source_url"}},
		{name: "source_url without scheme", change: set("source_url", "www.example.com"), want: []string{"source_url"}},
		{name: "source_url missing", change: drop("source_url"), want: []string{"source_url"}},
		{name: "source_url null", change: set("source_url", nil), want: []string{"source_url"}},
		{name: "published_at missing", change: drop("published_at"), want: []string{"published_at"}},
		{name: "published_at null", change: set("published_at", nil), want: []string{"published_at"}},
		{name: "published_at a number", change: set("published_at", 1750000000), want: []string{"published_at"}},
		{name: "published_at without offset", change: set("published_at", "2026-06-21T16:00:00"), want: []string{"published_at"}},
		{name: "published_at without offset, with fraction", change: set("published_at", "2026-06-21T16:00:00.123"), want: []string{"published_at"}},
		{name: "published_at a date only", change: set("published_at", "2026-06-21"), want: []string{"published_at"}},
		{name: "published_at garbage", change: set("published_at", "yesterday"), want: []string{"published_at"}},
		{name: "category unknown", change: set("category", "energy"), want: []string{"category"}},
		{name: "category a number", change: set("category", 1), want: []string{"category"}},
		{name: "category missing", change: drop("category"), want: []string{"category"}},
		{name: "summary null", change: set("summary", nil), want: []string{"summary"}},
		{name: "summary a number", change: set("summary", 5), want: []string{"summary"}},
		{name: "NUL in summary", change: set("summary", "\u0000"), want: []string{"summary"}},
		{name: "featured a string (D-223)", change: set("featured", "true"), want: []string{"featured"}},
		{name: "featured a number", change: set("featured", 1), want: []string{"featured"}},
		{name: "featured null", change: set("featured", nil), want: []string{"featured"}},
		{
			name: "several at once: one list, v1 order, one item per field",
			change: func(m map[string]any) {
				delete(m, "headline")
				m["featured"] = "yes"
				m["category"] = "x"
				m["source_url"] = "ftp://x"
				m["content"] = nil
				m["published_at"] = "2026-06-21T16:00:00"
				m["summary"] = 3
			},
			want: []string{"headline", "source_url", "published_at", "category", "content", "summary", "featured"},
		},
		{name: "empty object", body: `{}`, want: allRequired},
		{name: "body null", body: `null`, want: allRequired},
		{name: "invalid JSON", body: `{"headline":`, want: []string{""}},
		{name: "trailing data", body: `{} {}`, want: []string{""}},
		{name: "empty body", body: ``, want: []string{""}},
		{name: "array body", body: `[]`, want: []string{""}},
		{name: "string body", body: `"x"`, want: []string{""}},
		{name: "number body", body: `5`, want: []string{""}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ih := newIngestHarness(t, &fakeIngester{})
			body := tc.body
			if tc.change != nil {
				body = ingestBody(t, tc.change)
			}
			rec := ih.postString(body)
			if diff := cmp.Diff(tc.want, locs(t, rec)); diff != "" {
				t.Errorf("422 locs (-want +got):\n%s", diff)
			}
			if n := len(ih.fake.calls()); n != 0 {
				t.Errorf("ingester called %d times on an invalid body", n)
			}
		})
	}
}

func TestNewsIngestDecodesTheArticle(t *testing.T) {
	t.Parallel()
	wantTime := time.Date(2026, 6, 21, 9, 0, 0, 0, time.UTC)
	base := domain.NewArticle{
		Headline:    ingestHeadline,
		Summary:     "กนง. คงดอกเบี้ยตามคาด",
		Source:      "Bangkok Post",
		SourceURL:   "https://www.bangkokpost.com/business/x",
		Content:     ingestContent, // verbatim: only the hash is normalised
		Category:    domain.CategoryGlobalRates,
		PublishedAt: wantTime,
	}
	tests := []struct {
		name   string
		body   string
		change func(*domain.NewArticle)
	}{
		{"full payload, +07:00 offset", ingestBody(t, nil), nil},
		{"Z offset", ingestBody(t, func(m map[string]any) { m["published_at"] = "2026-06-21T09:00:00Z" }), nil},
		{"summary and featured default", ingestBody(t, func(m map[string]any) { delete(m, "summary"); delete(m, "featured") }),
			func(a *domain.NewArticle) { a.Summary = "" }},
		{"featured true", ingestBody(t, func(m map[string]any) { m["featured"] = true }), func(a *domain.NewArticle) { a.Featured = true }},
		{"whitespace-only headline accepted (v1 min_length=1)", ingestBody(t, func(m map[string]any) { m["headline"] = " " }),
			func(a *domain.NewArticle) { a.Headline = " " }},
		{
			"server-set and unknown fields ignored",
			ingestBody(t, func(m map[string]any) {
				m["id"] = "attacker-id"
				m["stock_impacts"] = []any{map[string]any{"symbol": "PTT", "direction": "positive"}}
				m["ai_analysis"] = map[string]any{"summary": "x"}
				m["extra"] = 1
			}),
			nil,
		},
		{
			// encoding/json matches keys case-insensitively; v1 would 422 here.
			// Accepted and documented (D-223).
			"capitalised key accepted",
			strings.Replace(ingestBody(t, nil), `"headline"`, `"Headline"`, 1),
			nil,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeIngester{res: domain.IngestResult{ID: "id-1", Status: domain.IngestCreated}}
			ih := newIngestHarness(t, fake)
			rec := ih.postString(tc.body)
			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d %s, want 200", rec.Code, rec.Body)
			}
			want := base
			if tc.change != nil {
				tc.change(&want)
			}
			calls := fake.calls()
			if len(calls) != 1 {
				t.Fatalf("ingester called %d times, want 1", len(calls))
			}
			if !calls[0].PublishedAt.Equal(want.PublishedAt) {
				t.Errorf("PublishedAt = %v, want the instant %v", calls[0].PublishedAt, want.PublishedAt)
			}
			calls[0].PublishedAt = want.PublishedAt
			if diff := cmp.Diff(want, calls[0]); diff != "" {
				t.Errorf("article (-want +got):\n%s", diff)
			}
		})
	}
}

func TestNewsIngestResponsesAndLogs(t *testing.T) {
	t.Parallel()
	tests := []struct {
		res      domain.IngestResult
		wantBody string
		wantMsg  string
	}{
		{domain.IngestResult{ID: "new-uuid", Status: domain.IngestCreated}, `{"event_id":"new-uuid","status":"created"}`, "news ingested"},
		{domain.IngestResult{ID: "url-row", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL}, `{"event_id":"url-row","status":"duplicate"}`, "news ingest duplicate: source_url"},
		{domain.IngestResult{ID: "news-001", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedByContentHash}, `{"event_id":"news-001","status":"duplicate"}`, "news ingest duplicate: content_hash"},
	}
	for _, tc := range tests {
		t.Run(tc.wantMsg, func(t *testing.T) {
			t.Parallel()
			ih := newIngestHarness(t, &fakeIngester{res: tc.res})
			rec := ih.postString(ingestBody(t, nil))
			if rec.Code != http.StatusOK || rec.Body.String() != tc.wantBody || rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("response = %d %s (%s), want 200 %s", rec.Code, rec.Body, rec.Header().Get("Content-Type"), tc.wantBody)
			}
			entries := logLines(t, ih.logs)
			lines := linesWithMsg(entries, tc.wantMsg)
			if len(lines) != 1 || lines[0]["level"] != "INFO" || lines[0][logx.KeyNewsID] != tc.res.ID || lines[0][logx.KeyRequestID] == nil {
				t.Errorf("%q lines = %v, want one INFO line with news_id %s and request_id", tc.wantMsg, lines, tc.res.ID)
			}
			assertNoArticleInLogs(t, ih)
		})
	}
}

func assertNoArticleInLogs(t *testing.T, ih ingestHarness) {
	t.Helper()
	s := ih.logs.String()
	for _, secret := range []string{ingestHeadline, "คณะกรรมการ", ih.token} {
		if strings.Contains(s, secret) {
			t.Errorf("log contains %q:\n%s", secret, s)
		}
	}
}

func TestNewsIngestServiceErrors(t *testing.T) {
	t.Parallel()
	t.Run("store failure: generic 500 and one ERROR line", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{err: fmt.Errorf("service: ingest: %w", errors.New("connection refused"))})
		rec := ih.postString(ingestBody(t, nil))
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
			t.Errorf("response = %d %s, want the generic 500", rec.Code, rec.Body)
		}
		lines := linesWithMsg(logLines(t, ih.logs), "news ingest failed")
		if len(lines) != 1 || lines[0]["level"] != "ERROR" || !strings.Contains(fmt.Sprint(lines[0][logx.KeyErr]), "connection refused") {
			t.Errorf("news ingest failed lines = %v, want one ERROR with the cause", lines)
		}
		assertNoArticleInLogs(t, ih)
	})
	t.Run("validation error from the service: 422 body loc", func(t *testing.T) {
		t.Parallel()
		ve := &domain.ValidationError{Fields: []domain.FieldError{{Field: "content", Msg: "m", Type: "value_error"}}}
		ih := newIngestHarness(t, &fakeIngester{err: fmt.Errorf("service: ingest: %w", ve)})
		if diff := cmp.Diff([]string{"content"}, locs(t, ih.postString(ingestBody(t, nil)))); diff != "" {
			t.Errorf("locs (-want +got):\n%s", diff)
		}
	})
	t.Run("client gone: 499, no ERROR", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{err: context.Canceled})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, ingestPath, strings.NewReader(ingestBody(t, nil)))
		r.Header.Set("Authorization", "Bearer "+ih.token)
		rec := httptest.NewRecorder()
		ih.h.ServeHTTP(rec, r)
		if rec.Code != statusClientClosedRequest || strings.Contains(ih.logs.String(), `"level":"ERROR"`) {
			t.Errorf("status = %d, logs:\n%s", rec.Code, ih.logs)
		}
	})
}

// unreadable fails the test if anything reads it: a refused body must not be read.
type unreadable struct{ t *testing.T }

func (u unreadable) Read([]byte) (int, error) {
	u.t.Error("the body was read")
	return 0, io.EOF
}

func TestNewsIngestBodyLimit(t *testing.T) {
	t.Parallel()
	assert413 := func(t *testing.T, ih ingestHarness, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusRequestEntityTooLarge || rec.Body.String() != `{"detail":"Request Entity Too Large"}` {
			t.Errorf("response = %d %s, want 413 Request Entity Too Large", rec.Code, rec.Body)
		}
		if rec.Header().Get("Connection") != "close" {
			t.Errorf("Connection = %q, want close", rec.Header().Get("Connection"))
		}
		if n := len(ih.fake.calls()); n != 0 {
			t.Errorf("ingester called %d times", n)
		}
	}
	t.Run("declared Content-Length over 1 MiB: refused before reading", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{})
		assert413(t, ih, ih.post(unreadable{t}, maxBodyBytes+1))
	})
	t.Run("streamed body over 1 MiB", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{})
		assert413(t, ih, ih.post(strings.NewReader(strings.Repeat(" ", maxBodyBytes+1)), -1))
	})
	t.Run("exactly 1 MiB is accepted", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{res: domain.IngestResult{ID: "x", Status: domain.IngestCreated}})
		body := ingestBody(t, nil)
		body += strings.Repeat(" ", maxBodyBytes-len(body))
		if rec := ih.post(strings.NewReader(body), -1); rec.Code != http.StatusOK {
			t.Errorf("1 MiB body = %d %s, want 200", rec.Code, rec.Body)
		}
	})
	t.Run("without a token the body is never read", func(t *testing.T) {
		t.Parallel()
		ih := newIngestHarness(t, &fakeIngester{})
		r := httptest.NewRequest(http.MethodPost, ingestPath, unreadable{t})
		r.ContentLength = -1
		rec := httptest.NewRecorder()
		ih.h.ServeHTTP(rec, r)
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("status = %d, want 401", rec.Code)
		}
	})
}

// --- POST /webhooks/ai-analysis (Story 3.3) ---

// fakeAttacher records what the handler passes on and answers status, err.
type fakeAttacher struct {
	mu     sync.Mutex
	ids    []string
	got    []domain.AIAnalysis
	status domain.AttachStatus
	err    error
}

func (f *fakeAttacher) AttachAnalysis(_ context.Context, newsID string, a domain.AIAnalysis) (domain.AttachStatus, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, newsID)
	f.got = append(f.got, a)
	return f.status, f.err
}

func (f *fakeAttacher) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.got)
}

const (
	analysisPath    = "/webhooks/ai-analysis"
	analysisSummary = "กนง. คงดอกเบี้ย หนุนกลุ่มธนาคาร"
)

// analysisFields is a valid v1 payload; tests copy and change it.
func analysisFields() map[string]any {
	return map[string]any{
		"news_id":          "news-001",
		"summary":          analysisSummary,
		"affected_sectors": []any{"Banking", "Finance"},
		"affected_stocks":  []any{"KBANK", "SCB"},
		"sentiment":        "bullish",
		"analysis_at":      "2026-06-21T16:05:00+07:00",
	}
}

func analysisBody(t *testing.T, change func(m map[string]any)) string {
	t.Helper()
	m := analysisFields()
	if change != nil {
		change(m)
	}
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

type analysisHarness struct {
	h     http.Handler
	logs  *bytes.Buffer
	token string
	fake  *fakeAttacher
}

func newAnalysisHarness(t *testing.T, fake *fakeAttacher) analysisHarness {
	t.Helper()
	var buf bytes.Buffer
	token := throwawayToken(t)
	h := newHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: &marketStub{now: recordingInstant}, Attach: fake, Machine: MachineAuth{WebhookToken: token},
	}, newFakeNow().Now)
	return analysisHarness{h: h, logs: &buf, token: token, fake: fake}
}

func (ah analysisHarness) post(body io.Reader, contentLength int64) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodPost, analysisPath, body)
	if contentLength != 0 {
		r.ContentLength = contentLength
	}
	r.Header.Set("Authorization", "Bearer "+ah.token)
	r.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	ah.h.ServeHTTP(rec, r)
	return rec
}

func (ah analysisHarness) postString(body string) *httptest.ResponseRecorder {
	return ah.post(strings.NewReader(body), 0)
}

// locsAny returns each 422 item's loc without the leading "body", joined with
// "/", keeping the JSON kind of a list index visible: "affected_sectors/1"
// only when the index is a JSON number (a string "1" fails the test).
func locsAny(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d %s, want 422", rec.Code, rec.Body)
	}
	var body struct {
		Detail []struct {
			Loc  []any  `json:"loc"`
			Msg  string `json:"msg"`
			Type string `json:"type"`
		} `json:"detail"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("422 body %s: %v", rec.Body, err)
	}
	out := []string{}
	for _, d := range body.Detail {
		if len(d.Loc) == 0 || d.Loc[0] != "body" || len(d.Loc) > 3 || d.Msg == "" || d.Type == "" {
			t.Errorf("malformed item %+v", d)
			continue
		}
		parts := []string{}
		for i, l := range d.Loc[1:] {
			switch v := l.(type) {
			case string:
				if i == 1 {
					t.Errorf("index %q is a JSON string, want a number", v)
				}
				parts = append(parts, v)
			case float64:
				if i != 1 {
					t.Errorf("number %v in field position", v)
				}
				parts = append(parts, fmt.Sprint(v))
			default:
				t.Errorf("loc element %v of kind %T", l, l)
			}
		}
		out = append(out, strings.Join(parts, "/")+":"+d.Type)
	}
	return out
}

func TestAIAnalysisValidation(t *testing.T) {
	t.Parallel()
	set := func(field string, v any) func(m map[string]any) {
		return func(m map[string]any) { m[field] = v }
	}
	del := func(field string) func(m map[string]any) {
		return func(m map[string]any) { delete(m, field) }
	}
	tests := []struct {
		name string
		body string // used when change is nil
		chg  func(m map[string]any)
		want []string
	}{
		{name: "news_id missing", chg: del("news_id"), want: []string{"news_id:missing"}},
		{name: "news_id null", chg: set("news_id", nil), want: []string{"news_id:string_type"}},
		{name: "news_id number", chg: set("news_id", 1), want: []string{"news_id:string_type"}},
		{name: "summary missing", chg: del("summary"), want: []string{"summary:missing"}},
		{name: "summary null", chg: set("summary", nil), want: []string{"summary:string_type"}},
		{name: "summary empty", chg: set("summary", ""), want: []string{"summary:string_too_short"}},
		{name: "summary with NUL", chg: set("summary", "a\x00b"), want: []string{"summary:value_error"}},
		{name: "4 sectors (D-047)", chg: set("affected_sectors", []any{"a", "b", "c", "d"}), want: []string{"affected_sectors:too_long"}},
		{name: "6 stocks (D-047)", chg: set("affected_stocks", []any{"A", "B", "C", "D", "E", "F"}), want: []string{"affected_stocks:too_long"}},
		{name: "too many and bad elements: only too_long", chg: set("affected_sectors", []any{1, 2, 3, 4}), want: []string{"affected_sectors:too_long"}},
		{name: "non-string element: its index, a number", chg: set("affected_sectors", []any{"a", 5, "b"}), want: []string{"affected_sectors/1:string_type"}},
		{name: "null element", chg: set("affected_stocks", []any{"A", nil}), want: []string{"affected_stocks/1:string_type"}},
		{name: "NUL in an element", chg: set("affected_stocks", []any{"A", "B", "C\x00"}), want: []string{"affected_stocks/2:value_error"}},
		{name: "bad and NUL elements: index order", chg: set("affected_sectors", []any{"x\x00", 7}), want: []string{"affected_sectors/0:value_error", "affected_sectors/1:string_type"}},
		{name: "list null", chg: set("affected_sectors", nil), want: []string{"affected_sectors:list_type"}},
		{name: "list is a string", chg: set("affected_stocks", "KBANK"), want: []string{"affected_stocks:list_type"}},
		{name: "list is an object", chg: set("affected_stocks", map[string]any{}), want: []string{"affected_stocks:list_type"}},
		{name: "list missing", chg: del("affected_stocks"), want: []string{"affected_stocks:missing"}},
		{name: "sentiment other case", chg: set("sentiment", "Bullish"), want: []string{"sentiment:literal_error"}},
		{name: "sentiment null", chg: set("sentiment", nil), want: []string{"sentiment:literal_error"}},
		{name: "sentiment number", chg: set("sentiment", 1), want: []string{"sentiment:literal_error"}},
		{name: "sentiment missing", chg: del("sentiment"), want: []string{"sentiment:missing"}},
		{name: "analysis_at naive", chg: set("analysis_at", "2026-06-21T16:05:00"), want: []string{"analysis_at:timezone_aware"}},
		{name: "analysis_at date only", chg: set("analysis_at", "2026-06-21"), want: []string{"analysis_at:datetime_from_date_parsing"}},
		{name: "analysis_at number", chg: set("analysis_at", 1750000000), want: []string{"analysis_at:datetime_type"}},
		{name: "analysis_at missing", chg: del("analysis_at"), want: []string{"analysis_at:missing"}},
		{name: "invalid JSON", body: `{"news_id":`, want: []string{":json_invalid"}},
		{name: "array body", body: `[]`, want: []string{":model_attributes_type"}},
		{
			name: "null body: every field missing",
			body: `null`,
			want: []string{"news_id:missing", "summary:missing", "affected_sectors:missing", "affected_stocks:missing", "sentiment:missing", "analysis_at:missing"},
		},
		{
			name: "several at once: v1 order, index order, no field twice",
			chg: func(m map[string]any) {
				m["analysis_at"] = "yesterday"
				m["sentiment"] = "up"
				m["affected_stocks"] = []any{true, "ok", 3}
				m["affected_sectors"] = []any{"a", "b", "c", "d"}
				m["summary"] = ""
				m["news_id"] = nil
			},
			want: []string{
				"news_id:string_type", "summary:string_too_short", "affected_sectors:too_long",
				"affected_stocks/0:string_type", "affected_stocks/2:string_type",
				"sentiment:literal_error", "analysis_at:datetime_from_date_parsing",
			},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ah := newAnalysisHarness(t, &fakeAttacher{status: domain.AttachAttached})
			body := tc.body
			if tc.chg != nil {
				body = analysisBody(t, tc.chg)
			}
			if diff := cmp.Diff(tc.want, locsAny(t, ah.postString(body))); diff != "" {
				t.Errorf("locs (-want +got):\n%s", diff)
			}
			if n := ah.fake.calls(); n != 0 {
				t.Errorf("attacher called %d times", n)
			}
		})
	}
}

func TestAIAnalysisDecodesThePayload(t *testing.T) {
	t.Parallel()
	ict := time.FixedZone("", 7*3600)
	tests := []struct {
		name   string
		chg    func(m map[string]any)
		wantID string
		want   domain.AIAnalysis
	}{
		{
			name:   "v1 payload, +07:00 kept as that instant",
			wantID: "news-001",
			want: domain.AIAnalysis{
				Summary: analysisSummary, AffectedSectors: []string{"Banking", "Finance"}, AffectedStocks: []string{"KBANK", "SCB"},
				Sentiment: domain.SentimentBullish, AnalysisAt: time.Date(2026, 6, 21, 16, 5, 0, 0, ict),
			},
		},
		{
			name: "empty lists, empty and duplicate elements, whitespace summary, unknown fields (v1)",
			chg: func(m map[string]any) {
				m["affected_sectors"] = []any{}
				m["affected_stocks"] = []any{"", "PTT", "PTT"}
				m["summary"] = " "
				m["extra"] = map[string]any{"x": 1}
				m["sentiment"] = "neutral"
			},
			wantID: "news-001",
			want: domain.AIAnalysis{
				Summary: " ", AffectedSectors: []string{}, AffectedStocks: []string{"", "PTT", "PTT"},
				Sentiment: domain.SentimentNeutral, AnalysisAt: time.Date(2026, 6, 21, 16, 5, 0, 0, ict),
			},
		},
		{
			name:   "empty news_id passes validation (404 comes from the service)",
			chg:    func(m map[string]any) { m["news_id"] = "" },
			wantID: "",
		},
		{
			name:   "NUL in news_id reaches the service (D-240)",
			chg:    func(m map[string]any) { m["news_id"] = "news\x00" },
			wantID: "news\x00",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fake := &fakeAttacher{status: domain.AttachAttached}
			ah := newAnalysisHarness(t, fake)
			if rec := ah.postString(analysisBody(t, tc.chg)); rec.Code != http.StatusOK {
				t.Fatalf("status = %d %s", rec.Code, rec.Body)
			}
			if len(fake.ids) != 1 || fake.ids[0] != tc.wantID {
				t.Fatalf("ids = %q, want [%q]", fake.ids, tc.wantID)
			}
			if tc.want.Summary == "" {
				return
			}
			if diff := cmp.Diff(tc.want, fake.got[0]); diff != "" {
				t.Errorf("analysis (-want +got):\n%s", diff)
			}
			if fake.got[0].AffectedSectors == nil || fake.got[0].AffectedStocks == nil {
				t.Error("a list reached the service as nil")
			}
		})
	}
}

func TestAIAnalysisResponsesAndLogs(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.AttachStatus{domain.AttachAttached, domain.AttachUpdated} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			ah := newAnalysisHarness(t, &fakeAttacher{status: status})
			rec := ah.postString(analysisBody(t, nil))
			want := `{"status":"` + string(status) + `"}`
			if rec.Code != http.StatusOK || rec.Body.String() != want || rec.Header().Get("Content-Type") != "application/json" {
				t.Errorf("response = %d %s, want 200 %s", rec.Code, rec.Body, want)
			}
			msg := "analysis " + string(status)
			lines := linesWithMsg(logLines(t, ah.logs), msg)
			if len(lines) != 1 || lines[0]["level"] != "INFO" || lines[0][logx.KeyNewsID] != "news-001" || lines[0][logx.KeyRequestID] == nil {
				t.Errorf("%q lines = %v, want one INFO line with news_id and request_id", msg, lines)
			}
			assertNoAnalysisInLogs(t, ah)
		})
	}
}

func assertNoAnalysisInLogs(t *testing.T, ah analysisHarness) {
	t.Helper()
	s := ah.logs.String()
	for _, secret := range []string{analysisSummary, ah.token} {
		if strings.Contains(s, secret) {
			t.Errorf("log contains %q:\n%s", secret, s)
		}
	}
}

func TestAIAnalysisServiceErrors(t *testing.T) {
	t.Parallel()
	t.Run("unknown article: 404 News item not found, no extra line", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{err: fmt.Errorf("service: attach analysis: %w", domain.ErrNotFound)})
		rec := ah.postString(analysisBody(t, func(m map[string]any) { m["news_id"] = "does-not-exist" }))
		if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"News item not found"}` {
			t.Errorf("response = %d %s, want 404 News item not found", rec.Code, rec.Body)
		}
		if strings.Contains(ah.logs.String(), "does-not-exist") {
			t.Errorf("the caller's unknown id was logged:\n%s", ah.logs)
		}
		for _, e := range logLines(t, ah.logs) {
			if msg, _ := e["msg"].(string); strings.HasPrefix(msg, "analysis ") {
				t.Errorf("unexpected line %v", e)
			}
		}
	})
	t.Run("store failure: generic 500 and one ERROR line", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{err: fmt.Errorf("service: attach analysis: %w", errors.New("connection refused"))})
		rec := ah.postString(analysisBody(t, nil))
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
			t.Errorf("response = %d %s, want the generic 500", rec.Code, rec.Body)
		}
		lines := linesWithMsg(logLines(t, ah.logs), "analysis attach failed")
		if len(lines) != 1 || lines[0]["level"] != "ERROR" || !strings.Contains(fmt.Sprint(lines[0][logx.KeyErr]), "connection refused") {
			t.Errorf("analysis attach failed lines = %v, want one ERROR with the cause", lines)
		}
		assertNoAnalysisInLogs(t, ah)
	})
	t.Run("validation error from the service: 422 with index loc", func(t *testing.T) {
		t.Parallel()
		i := 2
		ve := &domain.ValidationError{Fields: []domain.FieldError{{Field: "affected_stocks", Index: &i, Msg: "m", Type: "value_error"}}}
		ah := newAnalysisHarness(t, &fakeAttacher{err: fmt.Errorf("service: attach analysis: %w", ve)})
		if diff := cmp.Diff([]string{"affected_stocks/2:value_error"}, locsAny(t, ah.postString(analysisBody(t, nil)))); diff != "" {
			t.Errorf("locs (-want +got):\n%s", diff)
		}
	})
	t.Run("client gone: 499, no ERROR", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{err: context.Canceled})
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		r := httptest.NewRequestWithContext(ctx, http.MethodPost, analysisPath, strings.NewReader(analysisBody(t, nil)))
		r.Header.Set("Authorization", "Bearer "+ah.token)
		rec := httptest.NewRecorder()
		ah.h.ServeHTTP(rec, r)
		if rec.Code != statusClientClosedRequest || strings.Contains(ah.logs.String(), `"level":"ERROR"`) {
			t.Errorf("status = %d, logs:\n%s", rec.Code, ah.logs)
		}
	})
}

func TestAIAnalysisBodyLimit(t *testing.T) {
	t.Parallel()
	assert413 := func(t *testing.T, ah analysisHarness, rec *httptest.ResponseRecorder) {
		t.Helper()
		if rec.Code != http.StatusRequestEntityTooLarge || rec.Body.String() != `{"detail":"Request Entity Too Large"}` || rec.Header().Get("Connection") != "close" {
			t.Errorf("response = %d %s Connection %q, want 413 and close", rec.Code, rec.Body, rec.Header().Get("Connection"))
		}
		if n := ah.fake.calls(); n != 0 {
			t.Errorf("attacher called %d times", n)
		}
	}
	t.Run("declared Content-Length over 1 MiB: refused before reading", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{})
		assert413(t, ah, ah.post(unreadable{t}, maxBodyBytes+1))
	})
	t.Run("streamed body over 1 MiB", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{})
		assert413(t, ah, ah.post(strings.NewReader(strings.Repeat(" ", maxBodyBytes+1)), -1))
	})
	t.Run("read failure: 500 and ERROR analysis attach read failed", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{})
		rec := ah.post(io.MultiReader(strings.NewReader("{"), iotest.ErrReader(errors.New("connection reset"))), -1)
		if rec.Code != http.StatusInternalServerError {
			t.Errorf("status = %d, want 500", rec.Code)
		}
		if lines := linesWithMsg(logLines(t, ah.logs), "analysis attach read failed"); len(lines) != 1 || lines[0]["level"] != "ERROR" {
			t.Errorf("read failed lines = %v", lines)
		}
	})
	// AC 5: the machine guard runs before the body is read, also before the 413.
	t.Run("without a token the body is never read, even over 1 MiB", func(t *testing.T) {
		t.Parallel()
		ah := newAnalysisHarness(t, &fakeAttacher{})
		for _, cl := range []int64{-1, maxBodyBytes + 1} {
			r := httptest.NewRequest(http.MethodPost, analysisPath, unreadable{t})
			r.ContentLength = cl
			rec := httptest.NewRecorder()
			ah.h.ServeHTTP(rec, r)
			if rec.Code != http.StatusUnauthorized {
				t.Errorf("Content-Length %d: status = %d, want 401", cl, rec.Code)
			}
		}
		if n := ah.fake.calls(); n != 0 {
			t.Errorf("attacher called %d times", n)
		}
	})
}
