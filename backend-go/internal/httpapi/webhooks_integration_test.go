//go:build integration

package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

func postIngest(t *testing.T, h http.Handler, body string) (int, WebhookIngestResponse) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, ingestPath, strings.NewReader(body)))
	var res WebhookIngestResponse
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("body %s: %v", rec.Body, err)
		}
	}
	return rec.Code, res
}

// NFR-R01 on the full stack: the same payload delivered twice is one row, and
// the retry reports the same event_id. The new article is then served like
// any pending one, in UTC, among the seed articles in published_at order.
func TestNewsIngestIdempotentWithDatabase(t *testing.T) {
	h, logs := seededHandler(t)
	// 06:30 in Bangkok = 23:30Z on 21 June: between news-003 (23:00Z) and news-004 (00:00Z).
	body := ingestBody(t, func(m map[string]any) { m["published_at"] = "2026-06-22T06:30:00+07:00" })

	code, first := postIngest(t, h, body)
	if code != http.StatusOK || first.Status != "created" || !uuidV4Re.MatchString(first.EventID) {
		t.Fatalf("first delivery = %d %+v, want 200 created with a UUIDv4", code, first)
	}
	code, again := postIngest(t, h, body)
	if code != http.StatusOK || again != (WebhookIngestResponse{EventID: first.EventID, Status: "duplicate"}) {
		t.Errorf("retry = %d %+v, want 200 duplicate %s", code, again, first.EventID)
	}

	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var rows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM news_items WHERE source_url = $1`, ingestFields()["source_url"]).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("rows for the url = %d, want 1", rows)
	}

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news/", nil))
	var list NewsListResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	var order []string
	for _, it := range list.Items {
		order = append(order, it.ID)
	}
	want := "news-005,news-004," + first.EventID + ",news-003,news-002,news-001"
	if got := strings.Join(order, ","); got != want {
		t.Errorf("GET /news/ order = %s, want %s", got, want)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news/"+first.EventID, nil))
	for _, part := range []string{`"published_at":"2026-06-21T23:30:00.000000Z"`, `"ai_analysis":null`, `"stock_impacts":[]`, `"featured":false`} {
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), part) {
			t.Errorf("GET /news/{id} = %d %s, want it to contain %s", rec.Code, rec.Body, part)
		}
	}

	entries := logLines(t, logs)
	if len(linesWithMsg(entries, "news ingested")) != 1 || len(linesWithMsg(entries, "news ingest duplicate: source_url")) != 1 {
		t.Errorf("want one created and one duplicate line:\n%s", logs)
	}
	if strings.Contains(logs.String(), ingestHeadline) {
		t.Errorf("the headline appears in the log:\n%s", logs)
	}
}

func postAnalysis(t *testing.T, h http.Handler, body string) (int, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, analysisPath, strings.NewReader(body)))
	return rec.Code, rec.Body.String()
}

// analysisJSON returns the raw ai_analysis of article id from GET /news/{id}
// and from GET /news/ (which must agree).
func analysisJSON(t *testing.T, h http.Handler, id string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news/"+id, nil))
	var item struct {
		AIAnalysis json.RawMessage `json:"ai_analysis"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &item) != nil {
		t.Fatalf("GET /news/%s = %d %s", id, rec.Code, rec.Body)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/news/", nil))
	var list struct {
		Items []struct {
			ID         string          `json:"id"`
			AIAnalysis json.RawMessage `json:"ai_analysis"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, it := range list.Items {
		if it.ID == id {
			found = true
			if string(it.AIAnalysis) != string(item.AIAnalysis) {
				t.Errorf("GET /news/ ai_analysis %s, GET /news/{id} %s", it.AIAnalysis, item.AIAnalysis)
			}
		}
	}
	if !found {
		t.Errorf("GET /news/ does not list %s", id)
	}
	return string(item.AIAnalysis)
}

// Read after attach and after update (closes DW-21(b)) on the full stack, a
// first attach to an already analysed seed article, and NFR-R01.
func TestAIAnalysisAttachWithDatabase(t *testing.T) {
	h, logs := seededHandler(t)
	code, created := postIngest(t, h, ingestBody(t, func(m map[string]any) { m["published_at"] = "2026-06-22T06:30:00+07:00" }))
	if code != http.StatusOK || created.Status != "created" {
		t.Fatalf("ingest = %d %+v", code, created)
	}
	id := created.EventID
	if got := analysisJSON(t, h, id); got != "null" {
		t.Fatalf("pending article ai_analysis = %s, want null", got)
	}

	body := analysisBody(t, func(m map[string]any) {
		m["news_id"] = id
		m["affected_stocks"] = []any{"SCB", "KBANK"}
	})
	if code, resp := postAnalysis(t, h, body); code != http.StatusOK || resp != `{"status":"attached"}` {
		t.Fatalf("attach = %d %s, want 200 attached", code, resp)
	}
	want := `{"summary":"` + analysisSummary + `","affected_sectors":["Banking","Finance"],"affected_stocks":["SCB","KBANK"],` +
		`"sentiment":"bullish","analysis_at":"2026-06-21T09:05:00.000000Z"}`
	if got := analysisJSON(t, h, id); got != want {
		t.Errorf("after attached:\n got %s\nwant %s", got, want)
	}

	body = analysisBody(t, func(m map[string]any) {
		m["news_id"] = id
		m["summary"] = "revised"
		m["affected_sectors"] = []any{}
		m["sentiment"] = "bearish"
		m["analysis_at"] = "2026-06-22T01:00:00Z"
	})
	if code, resp := postAnalysis(t, h, body); code != http.StatusOK || resp != `{"status":"updated"}` {
		t.Fatalf("update = %d %s, want 200 updated", code, resp)
	}
	want = `{"summary":"revised","affected_sectors":[],"affected_stocks":["KBANK","SCB"],` +
		`"sentiment":"bearish","analysis_at":"2026-06-22T01:00:00.000000Z"}`
	if got := analysisJSON(t, h, id); got != want {
		t.Errorf("after updated:\n got %s\nwant %s", got, want)
	}

	// NFR-R01: the same delivery again is one row with the same values.
	if code, resp := postAnalysis(t, h, body); code != http.StatusOK || resp != `{"status":"updated"}` {
		t.Errorf("redelivery = %d %s, want 200 updated", code, resp)
	}
	if got := analysisJSON(t, h, id); got != want {
		t.Errorf("after redelivery:\n got %s\nwant %s", got, want)
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	var rows int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_analyses WHERE news_id = $1`, id).Scan(&rows); err != nil {
		t.Fatal(err)
	}
	if rows != 1 {
		t.Errorf("analysis rows = %d, want 1", rows)
	}

	// Seed articles come with an analysis, so the first attach is "updated" (v1).
	if code, resp := postAnalysis(t, h, analysisBody(t, nil)); code != http.StatusOK || resp != `{"status":"updated"}` {
		t.Errorf("attach to news-001 = %d %s, want 200 updated", code, resp)
	}

	entries := logLines(t, logs)
	if len(linesWithMsg(entries, "analysis attached")) != 1 || len(linesWithMsg(entries, "analysis updated")) != 3 {
		t.Errorf("want one attached and three updated lines:\n%s", logs)
	}
	if strings.Contains(logs.String(), analysisSummary) {
		t.Errorf("the summary appears in the log:\n%s", logs)
	}
}
