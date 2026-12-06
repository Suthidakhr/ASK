//go:build integration

package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/httpapi"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// setDatabaseEnv points both URLs at the test database (D-099).
func setDatabaseEnv(t *testing.T) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test-integration` (see README)")
	}
	t.Setenv("DATABASE_URL", url)
	t.Setenv("DATABASE_URL_DIRECT", url)
	t.Setenv("MIGRATE_ON_START", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("SEED_DEMO_DATA", "")
	t.Setenv("NEWS_RETENTION_DAYS", "")
	t.Setenv("WEBHOOK_TOKEN", "")
	t.Setenv("INTERNAL_TOKEN", "")
	t.Setenv("TRUSTED_PROXY_HEADER", "")
}

// resetDatabase drops the application tables and goose's version table, so a
// test that migrates starts from an empty database (D-099, DW-28). Test-only
// SQL through pgx: cmd/ask has no other way to reach the schema.
func resetDatabase(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `DROP TABLE IF EXISTS sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version CASCADE`); err != nil {
		t.Fatal(err)
	}
}

func logLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		lines = append(lines, e)
	}
	return lines
}

func TestRunFailsWhenPortIsTaken(t *testing.T) {
	// Same all-interfaces address run() binds, so the second bind fails on every OS.
	ln, err := net.Listen("tcp", net.JoinHostPort("", "0"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	port := ln.Addr().(*net.TCPAddr).Port
	setDatabaseEnv(t)
	t.Setenv("PORT", strconv.Itoa(port))

	var out bytes.Buffer
	err = run(context.Background(), nil, &out)
	if err == nil || !strings.Contains(err.Error(), "listen") {
		t.Errorf("run() error = %v, want a listen error", err)
	}
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	if err := ln.Close(); err != nil {
		t.Fatal(err)
	}
	return port
}

type response struct {
	status    int
	requestID string
	body      string
}

func get(url string) (response, error) {
	return do(http.MethodGet, url, "")
}

// do sends one request; auth, when not empty, is the Authorization header.
// Non-GET requests carry the body {}.
func do(method, url, auth string) (response, error) {
	body := ""
	if method != http.MethodGet {
		body = `{}`
	}
	return doBody(method, url, auth, body)
}

// doBody is do with an explicit body; an empty body sends none.
func doBody(method, url, auth, body string) (response, error) {
	var reqBody io.Reader
	if body != "" {
		reqBody = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(context.Background(), method, url, reqBody)
	if err != nil {
		return response{}, err
	}
	if auth != "" {
		req.Header.Set("Authorization", auth)
	}
	resp, err := http.DefaultTransport.RoundTrip(req)
	if err != nil {
		return response{}, err
	}
	defer func() { _ = resp.Body.Close() }()
	var respBody bytes.Buffer
	_, err = respBody.ReadFrom(resp.Body)
	return response{status: resp.StatusCode, requestID: resp.Header.Get("X-Request-ID"), body: respBody.String()}, err
}

// startServer runs run() in the background and waits until /health answers.
func startServer(t *testing.T, port int) (stop func() string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	var out bytes.Buffer
	done := make(chan error, 1)
	go func() { done <- run(ctx, nil, &out) }()

	base := "http://127.0.0.1:" + strconv.Itoa(port)
	deadline := time.Now().Add(10 * time.Second)
	for {
		resp, err := get(base + "/health")
		if err == nil {
			if resp.status != http.StatusOK || resp.requestID == "" {
				t.Errorf("GET /health: status %d, X-Request-ID %q", resp.status, resp.requestID)
			}
			break
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server did not answer within 10s: %v", err)
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("run() returned early: %v\n%s", err, out.String())
		case <-time.After(20 * time.Millisecond):
		}
	}
	return func() string {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Fatalf("run() = %v, want nil after cancel", err)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("run() did not return after cancel")
		}
		return out.String()
	}
}

func countMessages(lines []map[string]any) map[string]int {
	counts := map[string]int{}
	for _, e := range lines {
		msg, _ := e["msg"].(string)
		counts[msg]++
	}
	return counts
}

func TestRunServesUntilCancelled(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("PORT", strconv.Itoa(port))

	stop := startServer(t, port)
	resp, err := get("http://127.0.0.1:" + strconv.Itoa(port) + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusOK || resp.body != `{"status":"ready","ai":"disabled"}` {
		t.Errorf("GET /ready = %d %s, want 200 ready", resp.status, resp.body)
	}
	// SEED_DEMO_DATA unset (the production default): no seed, an honest empty feed.
	resp, err = get("http://127.0.0.1:" + strconv.Itoa(port) + "/news/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusOK || resp.body != `{"items":[],"last_updated":null}` {
		t.Errorf("GET /news/ = %d %s, want 200 and an empty feed", resp.status, resp.body)
	}
	// No brief has been written yet: the honest 404, never a fabricated brief.
	resp, err = get("http://127.0.0.1:" + strconv.Itoa(port) + "/daily-brief/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusNotFound || resp.body != `{"detail":"No daily brief available"}` {
		t.Errorf("GET /daily-brief/ = %d %s, want 404 No daily brief available", resp.status, resp.body)
	}
	// No themes until the themes job (Epic 7, Story 7.2): an honest empty list, not null.
	resp, err = get("http://127.0.0.1:" + strconv.Itoa(port) + "/trends/")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusOK || resp.body != `[]` {
		t.Errorf("GET /trends/ = %d %s, want 200 []", resp.status, resp.body)
	}
	// No market provider (D-052) and no demo seed: no snapshot, no sectors, and
	// the legacy mock endpoints are off (D-112 ⏳ OWNER default).
	for path, want := range map[string]string{
		"/market/snapshot": `{"detail":"No market snapshot available"}`,
		"/market/sectors":  `[]`,
		"/market/overview": `{"detail":"No market overview available"}`,
		"/market/ticker":   `{"detail":"No ticker data available"}`,
		"/market/indices":  `{"detail":"No index data available"}`,
	} {
		resp, err = get("http://127.0.0.1:" + strconv.Itoa(port) + path)
		if err != nil {
			t.Fatal(err)
		}
		wantStatus := http.StatusNotFound
		if path == "/market/sectors" {
			wantStatus = http.StatusOK
		}
		if resp.status != wantStatus || resp.body != want {
			t.Errorf("GET %s = %d %s, want %d %s", path, resp.status, resp.body, wantStatus, want)
		}
	}
	// WEBHOOK_TOKEN unset: the webhook routes do not exist (D-047).
	resp, err = do(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/webhooks/news-ingest", "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusNotFound || resp.body != `{"detail":"Not Found"}` {
		t.Errorf("POST /webhooks/news-ingest without WEBHOOK_TOKEN = %d %s, want 404", resp.status, resp.body)
	}
	out := stop()

	lines := logLines(t, out)
	for _, e := range lines {
		switch e["msg"] {
		case "service configured":
			if e["port"] != float64(port) || e["log_level"] != "info" {
				t.Errorf("unexpected boot line: %v", e)
			}
		case "migrations applied":
			// A fresh database: every embedded migration runs.
			if e["applied"] != float64(6) || e["db_version"] != float64(6) {
				t.Errorf("unexpected migrations line: %v", e)
			}
		case "http request":
			want := float64(http.StatusOK)
			if p := e["path"]; p == "/daily-brief/" || p == "/webhooks/news-ingest" || (strings.HasPrefix(p.(string), "/market/") && p != "/market/sectors") {
				want = http.StatusNotFound
			}
			if e["status"] != want {
				t.Errorf("unexpected access line: %v", e)
			}
		}
	}
	counts := countMessages(lines)
	want := map[string]int{
		"service configured": 1, "migrations applied": 1, "demo data seeded": 0, "http server started": 1, "http request": 11, "shutting down": 1, "server stopped": 1,
		"webhook routes disabled: WEBHOOK_TOKEN not set": 1, "internal routes disabled: INTERNAL_TOKEN not set": 1,
	}
	for msg, n := range want {
		if counts[msg] != n {
			t.Errorf("log has %d %q lines, want %d:\n%s", counts[msg], msg, n, out)
		}
	}
	// Order: migrations run before the server listens.
	var order []string
	for _, e := range lines {
		if m := e["msg"]; m == "migrations applied" || m == "http server started" {
			order = append(order, m.(string))
		}
	}
	if strings.Join(order, ",") != "migrations applied,http server started" {
		t.Errorf("boot order = %v, want migrations before listening", order)
	}
}

// With WEBHOOK_TOKEN set the webhooks exist behind the bearer check: a valid
// article is created, the same delivery again is a duplicate of it, and
// neither the token nor the article reaches the log. The token is a fresh
// random value (no real secret).
func TestRunProtectsWebhooksWithToken(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("PORT", strconv.Itoa(port))
	token := rand.Text() + rand.Text()
	t.Setenv("WEBHOOK_TOKEN", token)

	stop := startServer(t, port)
	url := "http://127.0.0.1:" + strconv.Itoa(port) + "/webhooks/news-ingest"
	const headline = "integration-headline-marker"
	payload := `{"headline":"` + headline + `","source":"S","source_url":"https://x.test/run","published_at":"2026-06-21T16:00:00+07:00","category":"พลังงาน","content":"integration body marker"}`
	for _, auth := range []string{"", "Bearer " + rand.Text()} {
		resp, err := doBody(http.MethodPost, url, auth, payload)
		if err != nil {
			t.Fatal(err)
		}
		if resp.status != http.StatusUnauthorized {
			t.Errorf("POST with %d-byte Authorization = %d %s, want 401", len(auth), resp.status, resp.body)
		}
	}
	var ids []string
	for i, want := range []string{"created", "duplicate"} {
		resp, err := doBody(http.MethodPost, url, "Bearer "+token, payload)
		if err != nil {
			t.Fatal(err)
		}
		var body struct {
			EventID string `json:"event_id"`
			Status  string `json:"status"`
		}
		if resp.status != http.StatusOK || json.Unmarshal([]byte(resp.body), &body) != nil || body.Status != want || body.EventID == "" {
			t.Fatalf("delivery %d = %d %s, want 200 %s", i+1, resp.status, resp.body, want)
		}
		ids = append(ids, body.EventID)
	}
	if ids[0] != ids[1] {
		t.Errorf("event ids %v, want the retry to report the created article", ids)
	}
	analysisURL := "http://127.0.0.1:" + strconv.Itoa(port) + "/webhooks/ai-analysis"
	const summary = "integration-summary-marker"
	analysis := `{"news_id":"` + ids[0] + `","summary":"` + summary + `","affected_sectors":["Energy"],"affected_stocks":["PTT"],"sentiment":"neutral","analysis_at":"2026-06-21T17:00:00+07:00"}`
	for i, want := range []string{`{"status":"attached"}`, `{"status":"updated"}`} {
		resp, err := doBody(http.MethodPost, analysisURL, "Bearer "+token, analysis)
		if err != nil {
			t.Fatal(err)
		}
		if resp.status != http.StatusOK || resp.body != want {
			t.Fatalf("analysis delivery %d = %d %s, want 200 %s", i+1, resp.status, resp.body, want)
		}
	}
	out := stop()
	for _, secret := range []string{token, headline, "integration body marker", summary} {
		if strings.Contains(out, secret) {
			t.Errorf("%q appears in the log:\n%s", secret, out)
		}
	}
	counts := countMessages(logLines(t, out))
	if counts["webhook routes disabled: WEBHOOK_TOKEN not set"] != 0 || counts["internal routes disabled: INTERNAL_TOKEN not set"] != 1 ||
		counts["auth rejected: no bearer token"] != 1 || counts["auth rejected: wrong token"] != 1 ||
		counts["news ingested"] != 1 || counts["news ingest duplicate: source_url"] != 1 ||
		counts["analysis attached"] != 1 || counts["analysis updated"] != 1 {
		t.Errorf("unexpected machine-route lines:\n%s", out)
	}
}

func TestRunSkipsMigrationsWhenDisabled(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("MIGRATE_ON_START", "false")

	out := startServer(t, port)()
	counts := countMessages(logLines(t, out))
	if counts["migrations skipped"] != 1 || counts["migrations applied"] != 0 {
		t.Errorf("want one \"migrations skipped\" and no \"migrations applied\" line:\n%s", out)
	}
}

// The pool URL points at a port nothing listens on: the service still starts
// (the pool connects lazily), /health is 200 and /ready is 503.
func TestReadyIsUnavailableWhenTheDatabaseIsDown(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("DATABASE_URL", "postgres://ask@127.0.0.1:"+strconv.Itoa(freePort(t))+"/ask?sslmode=disable")

	stop := startServer(t, port)
	resp, err := get("http://127.0.0.1:" + strconv.Itoa(port) + "/ready")
	if err != nil {
		t.Fatal(err)
	}
	if resp.status != http.StatusServiceUnavailable || resp.body != `{"status":"unavailable"}` {
		t.Errorf("GET /ready = %d %s, want 503 unavailable", resp.status, resp.body)
	}
	out := stop()
	if countMessages(logLines(t, out))["ready check failed"] != 1 {
		t.Errorf("want one \"ready check failed\" WARN line:\n%s", out)
	}
}

func TestRunMigrateCommands(t *testing.T) {
	setDatabaseEnv(t)
	resetDatabase(t)
	for i, args := range [][]string{{"migrate", "up"}, {"migrate", "up"}, {"migrate", "status"}} {
		var out bytes.Buffer
		if err := run(context.Background(), args, &out); err != nil {
			t.Fatalf("run(%q) = %v\n%s", args, err, out.String())
		}
		lines := logLines(t, out.String())
		counts := countMessages(lines)
		switch args[1] {
		case "up":
			if counts["migrations applied"] != 1 || counts["http server started"] != 0 {
				t.Errorf("run(%q) log:\n%s", args, out.String())
			}
			wantApplied := float64(6) // first run on the empty database, then a no-op
			if i > 0 {
				wantApplied = 0
			}
			for _, e := range lines {
				if e["msg"] == "migrations applied" && (e["applied"] != wantApplied || e["db_version"] != float64(6)) {
					t.Errorf("run #%d %q: %v, want applied %v at version 6", i, args, e, wantApplied)
				}
			}
		case "status":
			if counts["migration status"] != 1 || counts["migration"] != 6 {
				t.Errorf("run(%q) log:\n%s", args, out.String())
			}
		}
	}
}

// AC: /health never touches the database, so it answers 200 even after the
// pool is closed; /ready on the same closed pool answers 503.
func TestHealthAnswersWhenThePoolIsClosed(t *testing.T) {
	setDatabaseEnv(t)
	db, err := store.Open(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	h := httpapi.NewHandler(logx.New(&bytes.Buffer{}, slog.LevelInfo), []string{"http://localhost:3000"}, httpapi.Deps{Ready: db})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("open pool: GET /ready = %d %s, want 200", rec.Code, rec.Body.String())
	}

	db.Close()
	for path, want := range map[string]int{"/health": http.StatusOK, "/ready": http.StatusServiceUnavailable} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil))
		if rec.Code != want {
			t.Errorf("closed pool: GET %s = %d %s, want %d", path, rec.Code, rec.Body.String(), want)
		}
	}
}

// SEED_DEMO_DATA=true: boot writes v1's five demo articles and its daily brief
// after the migrations and before listening; a second boot refreshes them (no duplicates).
func TestRunSeedsDemoData(t *testing.T) {
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("SEED_DEMO_DATA", "true")
	for boot := range 2 {
		port := freePort(t)
		t.Setenv("PORT", strconv.Itoa(port))
		stop := startServer(t, port)
		resp, err := get("http://127.0.0.1:" + strconv.Itoa(port) + "/news/")
		if err != nil {
			t.Fatal(err)
		}
		brief, err := get("http://127.0.0.1:" + strconv.Itoa(port) + "/daily-brief/")
		if err != nil {
			t.Fatal(err)
		}
		trends, err := get("http://127.0.0.1:" + strconv.Itoa(port) + "/trends/")
		if err != nil {
			t.Fatal(err)
		}
		market := map[string]response{}
		for _, path := range []string{"/market/snapshot", "/market/sectors", "/market/overview", "/market/ticker", "/market/indices"} {
			if market[path], err = get("http://127.0.0.1:" + strconv.Itoa(port) + path); err != nil {
				t.Fatal(err)
			}
		}
		out := stop()
		// The seed's market snapshot (v1 MARKET_SNAPSHOT_DATA) and the legacy demo
		// data are served; sector performance is not seeded (v1 parity).
		if r := market["/market/snapshot"]; r.status != http.StatusOK || !strings.HasPrefix(r.body, `{"indices":[{"name":"SET Index","value":1384.52,`) || !strings.Contains(r.body, `"market_open":true,"snapshot_at":"`) {
			t.Errorf("boot %d: GET /market/snapshot = %d %s, want the seeded snapshot", boot, r.status, r.body)
		}
		if r := market["/market/sectors"]; r.status != http.StatusOK || r.body != `[]` {
			t.Errorf("boot %d: GET /market/sectors = %d %s, want 200 []", boot, r.status, r.body)
		}
		for _, path := range []string{"/market/overview", "/market/ticker", "/market/indices"} {
			if r := market[path]; r.status != http.StatusOK {
				t.Errorf("boot %d: GET %s = %d %s, want 200 (legacy demo data on with the seed)", boot, path, r.status, r.body)
			}
		}
		// v1 seeded no themes (D-081), and neither does v2: the list stays empty.
		if trends.status != http.StatusOK || trends.body != `[]` {
			t.Errorf("boot %d: GET /trends/ = %d %s, want 200 []", boot, trends.status, trends.body)
		}
		// The seed's brief is dated by the UTC date of the boot (v1), so it is
		// today's or, from 00:00 to 07:00 Bangkok, yesterday's fallback: always served.
		if brief.status != http.StatusOK || !strings.Contains(brief.body, `"overall_sentiment":"bullish"`) {
			t.Errorf("boot %d: GET /daily-brief/ = %d %s, want the seeded brief", boot, brief.status, brief.body)
		}
		var body struct {
			Items []struct {
				ID         string          `json:"id"`
				AIAnalysis json.RawMessage `json:"ai_analysis"`
			} `json:"items"`
			LastUpdated *string `json:"last_updated"`
		}
		if err := json.Unmarshal([]byte(resp.body), &body); err != nil || resp.status != http.StatusOK {
			t.Fatalf("boot %d: GET /news/ = %d %s (%v)", boot, resp.status, resp.body, err)
		}
		var ids []string
		for _, it := range body.Items {
			ids = append(ids, it.ID)
			if string(it.AIAnalysis) == "null" {
				t.Errorf("boot %d: %s has no analysis", boot, it.ID)
			}
		}
		if strings.Join(ids, ",") != "news-005,news-004,news-003,news-002,news-001" || body.LastUpdated == nil {
			t.Errorf("boot %d: ids %v, last_updated %v", boot, ids, body.LastUpdated)
		}
		var order []string
		for _, e := range logLines(t, out) {
			if m, _ := e["msg"].(string); m == "migrations applied" || m == "demo data seeded" || m == "http server started" {
				order = append(order, m)
			}
		}
		if strings.Join(order, ",") != "migrations applied,demo data seeded,http server started" {
			t.Errorf("boot %d: order %v, want migrate → seed → listen", boot, order)
		}
	}
}
