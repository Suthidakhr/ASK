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

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/httpapi"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/scheduler"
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
	t.Setenv("JOB_MAX_DEFERRALS", "")
	t.Setenv("ANALYSIS_CONCURRENCY", "")
	t.Setenv("SCHEDULER_ENABLED", "")
}

// migrationCount is the number of embedded migrations (bump it with each new one).
const migrationCount = 7

// resetDatabase drops the application tables and goose's version table, so a
// test that migrates starts from an empty database (D-099, DW-28). Test-only
// SQL through pgx: cmd/ask has no other way to reach the schema.
func resetDatabase(t *testing.T) {
	t.Helper()
	if err := store.DropAppTablesForTest(context.Background(), os.Getenv("TEST_DATABASE_URL")); err != nil {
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
			if e["applied"] != float64(migrationCount) || e["db_version"] != float64(migrationCount) {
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
		"lane started": 2, "workers stopped": 1, "job recovered": 0,
		"scheduler started": 1, "scheduler stopped": 1, "scheduler disabled": 0, "schedule loaded": 1,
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
	// Both lanes are built before the server listens: default 1 worker,
	// analysis ANALYSIS_CONCURRENCY (default 2).
	var lanes []string
	listening := false
	for _, e := range lines {
		switch e["msg"] {
		case "http server started":
			listening = true
		case "lane started":
			if listening {
				t.Errorf("lane started after http server started: %v", e)
			}
			lanes = append(lanes, e["lane"].(string)+"="+strconv.FormatFloat(e["workers"].(float64), 'f', -1, 64))
		}
	}
	if strings.Join(lanes, ",") != "default=1,analysis=2" {
		t.Errorf("lane started lines = %v, want default=1,analysis=2", lanes)
	}
	// The scheduler loop starts after both lanes, with the housekeeping
	// schedule registered (D-340), and stops before the workers (D-322). The
	// job lines are not asserted here: the purge may still run at stop.
	index := map[string]int{}
	for i, e := range lines {
		m, _ := e["msg"].(string)
		switch m {
		case "lane started", "scheduler started", "scheduler stopped", "workers stopped":
			index[m] = i // the last occurrence
		}
		if m == "scheduler started" && e["schedules"] != float64(1) {
			t.Errorf("scheduler started = %v, want schedules 1 (housekeeping)", e)
		}
	}
	if index["lane started"] >= index["scheduler started"] || index["scheduler stopped"] >= index["workers stopped"] {
		t.Errorf("line order %v: want lane started < scheduler started and scheduler stopped < workers stopped", index)
	}
}

// SCHEDULER_ENABLED=false: the scheduler is built and loaded but no loop
// runs (manual operation through /internal/tick, Story 4.6); the workers
// still start and stop.
func TestRunWithSchedulerDisabled(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("SCHEDULER_ENABLED", "false")

	out := startServer(t, port)()
	lines := logLines(t, out)
	counts := countMessages(lines)
	// Load still runs (D-321): the housekeeping schedule is loaded, never due.
	for msg, n := range map[string]int{"scheduler disabled": 1, "scheduler started": 0, "scheduler stopped": 0, "workers stopped": 1, "schedule loaded": 1} {
		if counts[msg] != n {
			t.Errorf("log has %d %q lines, want %d:\n%s", counts[msg], msg, n, out)
		}
	}
	for _, e := range lines {
		if e["msg"] == "scheduler disabled" && (e["schedules"] != float64(1) || e["level"] != "INFO") {
			t.Errorf("scheduler disabled = %v, want INFO schedules 1", e)
		}
	}
	// No loop → no slot enqueued.
	db, err := store.Open(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if n, err := db.CountJobsForTest(context.Background()); err != nil || n != 0 {
		t.Errorf("jobs = %d, %v; want 0 with the scheduler disabled", n, err)
	}
}

// D-340: a fresh database boots, the housekeeping slot (today's or
// yesterday's 03:30 Bangkok — it never ran, D-318) is enqueued at once, and
// the job succeeds with outcome purged and zero counts (nothing to delete).
func TestRunSchedulesHousekeeping(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("PORT", strconv.Itoa(port))
	at, err := scheduler.NewDailyAt(scheduler.TimeOfDay{Hour: 3, Minute: 30})
	if err != nil {
		t.Fatal(err)
	}
	slotBefore := at.MostRecentSlot(time.Now())
	stop := startServer(t, port)
	ctx := context.Background()
	db, err := store.Open(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	defer db.Close()
	var row store.Job
	deadline := time.Now().Add(5 * time.Second)
	for {
		row, err = db.GetJob(ctx, 1) // fresh table: id 1
		if err == nil && row.Status == "succeeded" {
			break
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("job 1 not succeeded within 5s: %+v, %v", row, err)
		}
		time.Sleep(20 * time.Millisecond) // polling interval of the deadline loop
	}
	runs, err := db.ListScheduleRuns(ctx)
	if err != nil {
		stop()
		t.Fatal(err)
	}
	out := stop()
	// Accept the slot before or after the boot, so a run across 03:30 Bangkok cannot flake.
	slotAfter := at.MostRecentSlot(time.Now())
	slot := slotBefore
	if row.IdempotencyKey == jobs.DateKey(slotAfter) {
		slot = slotAfter
	}
	if row.Kind != "housekeeping" || row.Outcome == nil || *row.Outcome != "purged" || row.IdempotencyKey != jobs.DateKey(slot) {
		t.Errorf("job = %+v (outcome %v), want housekeeping/purged with key %s", row, row.Outcome, jobs.DateKey(slot))
	}
	if len(runs) != 1 || runs[0].Name != "housekeeping" || !runs[0].LastSlot.Equal(slot) {
		t.Errorf("schedule_runs = %+v, want one housekeeping row with last_slot %s", runs, slot)
	}
	lines := logLines(t, out)
	counts := countMessages(lines)
	for msg, n := range map[string]int{"schedule loaded": 1, "schedule slot enqueued": 1, "housekeeping purged": 1, "job dead": 0} {
		if counts[msg] != n {
			t.Errorf("log has %d %q lines, want %d:\n%s", counts[msg], msg, n, out)
		}
	}
	finished := false
	for _, e := range lines {
		switch e["msg"] {
		case "schedule loaded":
			if e["schedule"] != "housekeeping" || e["job_kind"] != "housekeeping" || e["last_slot"] != nil {
				t.Errorf("schedule loaded = %v, want housekeeping with last_slot null", e)
			}
		case "schedule slot enqueued":
			if e["job_kind"] != "housekeeping" {
				t.Errorf("schedule slot enqueued = %v", e)
			}
		case "housekeeping purged":
			if e["level"] != "INFO" || e["purged_themes"] != float64(0) || e["purged_news"] != float64(0) || e["purged_jobs"] != float64(0) || e["job_kind"] != "housekeeping" {
				t.Errorf("housekeeping purged = %v, want INFO with zero counts and the job keys", e)
			}
		case "job finished":
			if e["job_kind"] == "housekeeping" && e["outcome"] == "purged" {
				finished = true
			}
		}
	}
	if !finished {
		t.Errorf("no job finished line with outcome purged:\n%s", out)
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
	// Published an hour ago, not on a fixed date: the boot's housekeeping purge
	// (D-340) runs concurrently and deletes articles published > 30 days ago.
	published := time.Now().Add(-time.Hour).In(time.FixedZone("ICT", 7*3600)).Format(time.RFC3339)
	payload := `{"headline":"` + headline + `","source":"S","source_url":"https://x.test/run","published_at":"` + published + `","category":"พลังงาน","content":"integration body marker"}`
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
	// Boot recovery needs the jobs table, whatever test ran before.
	resetDatabase(t)
	if err := run(context.Background(), []string{"migrate", "up"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("MIGRATE_ON_START", "false")

	out := startServer(t, port)()
	counts := countMessages(logLines(t, out))
	if counts["migrations skipped"] != 1 || counts["migrations applied"] != 0 {
		t.Errorf("want one \"migrations skipped\" and no \"migrations applied\" line:\n%s", out)
	}
}

// The pool URL points at a port nothing listens on: boot recovery cannot run,
// so the service does not start (D-297; /ready → 503 on a pool that goes away
// later stays covered by TestHealthAnswersWhenThePoolIsClosed).
func TestRunFailsWhenTheDatabaseIsDown(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("DATABASE_URL", "postgres://ask@127.0.0.1:"+strconv.Itoa(freePort(t))+"/ask?sslmode=disable")

	var out bytes.Buffer
	err := run(context.Background(), nil, &out)
	if err == nil || !strings.Contains(err.Error(), "jobs: boot recovery") {
		t.Errorf("run() = %v, want a jobs: boot recovery error", err)
	}
	if countMessages(logLines(t, out.String()))["http server started"] != 0 {
		t.Errorf("the server started although boot recovery failed:\n%s", out.String())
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
			wantApplied := float64(migrationCount) // first run on the empty database, then a no-op
			if i > 0 {
				wantApplied = 0
			}
			for _, e := range lines {
				if e["msg"] == "migrations applied" && (e["applied"] != wantApplied || e["db_version"] != float64(migrationCount)) {
					t.Errorf("run #%d %q: %v, want applied %v at version %d", i, args, e, wantApplied, migrationCount)
				}
			}
		case "status":
			if counts["migration status"] != 1 || counts["migration"] != migrationCount {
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

// A job left running by a dead process is recovered at boot before the server
// listens (attempt counted), then claimed by a worker; with no handler
// registered it ends dead. SIGTERM then stops the workers and the server.
func TestRunRecoversRunningJobsAndStopsWorkers(t *testing.T) {
	setDatabaseEnv(t)
	resetDatabase(t)
	ctx := context.Background()
	if err := run(ctx, []string{"migrate", "up"}, io.Discard); err != nil {
		t.Fatal(err)
	}
	url := os.Getenv("TEST_DATABASE_URL")
	setup, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	q, err := jobs.NewQueue(setup, clock.System{}, 50)
	if err != nil {
		t.Fatal(err)
	}
	if err := setup.WithTx(ctx, func(tx store.Tx) error {
		_, err := q.Enqueue(ctx, tx, jobs.IngestNews(time.Now().Add(-time.Minute)))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := setup.MarkJobRunningForTest(ctx, 1); err != nil { // fresh table: id 1
		t.Fatal(err)
	}
	setup.Close()

	port := freePort(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("ANALYSIS_CONCURRENCY", "3")
	stop := startServer(t, port)
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var row store.Job
	deadline := time.Now().Add(5 * time.Second)
	for {
		row, err = db.GetJob(ctx, 1)
		if err == nil && row.Status == "dead" {
			break
		}
		if time.Now().After(deadline) {
			stop()
			t.Fatalf("job 1 not dead within 5s: %+v, %v", row, err)
		}
		time.Sleep(20 * time.Millisecond) // polling interval of the deadline loop
	}
	out := stop()

	// Recovered (attempts 0 → 1, queued), claimed, Permanent from the registry
	// (1 + 1 = 2 < max 3): dead by the registry, not by the recovery.
	if row.Attempts != 2 || row.Outcome == nil || *row.Outcome != "failed" || row.LastError == nil ||
		!strings.Contains(*row.LastError, `no handler registered for kind "ingest_news"`) {
		t.Errorf("row = %+v, want dead/failed, attempts 2, no handler registered", row)
	}
	lines := logLines(t, out)
	counts := countMessages(lines)
	for msg, n := range map[string]int{"job recovered": 1, "job dead": 1, "workers stopped": 1, "server stopped": 1, "lane started": 2} {
		if counts[msg] != n {
			t.Errorf("log has %d %q lines, want %d:\n%s", counts[msg], msg, n, out)
		}
	}
	listening, analysisWorkers := false, 0.0
	for _, e := range lines {
		switch e["msg"] {
		case "http server started":
			listening = true
		case "job recovered":
			if listening || e["job_id"] != float64(1) || e["level"] != "WARN" {
				t.Errorf("job recovered = %v (after listening: %v), want job 1 before the server listens", e, listening)
			}
		case "lane started":
			if e["lane"] == "analysis" {
				analysisWorkers, _ = e["workers"].(float64)
			}
		case "job dead":
			if e["level"] != "ERROR" || e["job_id"] != float64(1) {
				t.Errorf("job dead = %v", e)
			}
		}
	}
	if analysisWorkers != 3 {
		t.Errorf("analysis lane workers = %v, want 3 (ANALYSIS_CONCURRENCY)", analysisWorkers)
	}
}

// Story 4.6: the operator endpoints end to end with the scheduler loop off.
// The first tick runs the housekeeping catch-up slot (D-318, D-340) to
// succeeded within the call; the second finds nothing due.
func TestRunTickAndStats(t *testing.T) {
	port := freePort(t)
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("SCHEDULER_ENABLED", "false")
	token := rand.Text() + rand.Text() // a throwaway value, no real secret
	t.Setenv("INTERNAL_TOKEN", token)
	at, err := scheduler.NewDailyAt(scheduler.TimeOfDay{Hour: 3, Minute: 30})
	if err != nil {
		t.Fatal(err)
	}
	slotBefore := at.MostRecentSlot(time.Now())

	stop := startServer(t, port)
	base := "http://127.0.0.1:" + strconv.Itoa(port)
	auth := "Bearer " + token
	type laneCounts struct{ Queued, Running, Dead, Deferred int64 }
	type statsBody struct {
		Queue struct {
			Lanes struct {
				Analysis laneCounts `json:"analysis"`
				Default  laneCounts `json:"default"`
			} `json:"lanes"`
			OldestQueuedAgeSeconds *int64 `json:"oldest_queued_age_seconds"`
		} `json:"queue"`
		Schedules map[string]struct {
			LastSlot      *string `json:"last_slot"`
			LastSuccessAt *string `json:"last_success_at"`
		} `json:"schedules"`
	}
	getStats := func(step string) statsBody {
		t.Helper()
		resp, err := do(http.MethodGet, base+"/internal/stats", auth)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		var b statsBody
		if resp.status != http.StatusOK || json.Unmarshal([]byte(resp.body), &b) != nil {
			stop()
			t.Fatalf("%s: GET /internal/stats = %d %s", step, resp.status, resp.body)
		}
		if b.Queue.Lanes.Analysis != (laneCounts{}) || b.Queue.Lanes.Default != (laneCounts{}) || b.Queue.OldestQueuedAgeSeconds != nil {
			t.Errorf("%s: queue = %+v, want all zero and a null age", step, b.Queue)
		}
		return b
	}
	tick := func(step, want string) {
		t.Helper()
		resp, err := do(http.MethodPost, base+"/internal/tick", auth)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		if resp.status != http.StatusOK || resp.body != want {
			t.Errorf("%s: POST /internal/tick = %d %s, want 200 %s", step, resp.status, resp.body, want)
		}
	}

	before := getStats("(a)")
	if hk, ok := before.Schedules["housekeeping"]; !ok || hk.LastSlot != nil || hk.LastSuccessAt != nil || len(before.Schedules) != 1 {
		t.Errorf("(a) schedules = %+v, want housekeeping with both null", before.Schedules)
	}
	tick("(b)", `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}`)
	tick("(c)", `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}`)
	after := getStats("(d)")
	for _, rt := range []struct{ method, path string }{{http.MethodPost, "/internal/tick"}, {http.MethodGet, "/internal/stats"}} {
		resp, err := do(rt.method, base+rt.path, "")
		if err != nil {
			stop()
			t.Fatal(err)
		}
		if resp.status != http.StatusUnauthorized {
			t.Errorf("(e) %s %s without a token = %d, want 401", rt.method, rt.path, resp.status)
		}
	}
	out := stop()

	// Accept the slot before or after the boot, so a run across 03:30 Bangkok cannot flake.
	slotAfter := at.MostRecentSlot(time.Now())
	hk := after.Schedules["housekeeping"]
	slots := []string{domain.NewTimestamp(slotBefore).String(), domain.NewTimestamp(slotAfter).String()}
	if hk.LastSlot == nil || (*hk.LastSlot != slots[0] && *hk.LastSlot != slots[1]) || hk.LastSuccessAt == nil {
		t.Errorf("(d) housekeeping = last_slot %v, last_success_at %v; want one of %v and a time", hk.LastSlot, hk.LastSuccessAt, slots)
	}
	if strings.Contains(out, token) {
		t.Error("INTERNAL_TOKEN appears in the log")
	}
	counts := countMessages(logLines(t, out))
	for msg, n := range map[string]int{"schedule slot enqueued": 1, "housekeeping purged": 1, "job claim failed": 0, "internal routes disabled: INTERNAL_TOKEN not set": 0, "tick write deadline not extended": 0} {
		if counts[msg] != n {
			t.Errorf("log has %d %q lines, want %d:\n%s", counts[msg], msg, n, out)
		}
	}
}

// insertNoop writes a noop row the way the walkthrough's SQL does (Story 4.7):
// Enqueue cannot be used, it refuses the dev-only kind (D-366), which is the point.
func insertNoop(ctx context.Context, t *testing.T, db *store.Store, key, payload string, maxAttempts int) int64 {
	t.Helper()
	now := time.Now()
	var id int64
	var inserted bool
	if err := db.WithTx(ctx, func(tx store.Tx) error {
		var err error
		id, inserted, err = db.InsertJob(ctx, tx, store.NewJob{
			Kind: "noop", Lane: "default", IdempotencyKey: key, Payload: []byte(payload),
			MaxAttempts: maxAttempts, RunAt: now, SortAt: now, Now: now,
		})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !inserted {
		t.Fatalf("insertNoop(%q): not inserted, want a new row", key)
	}
	return id
}

// noopServer starts the server with the scheduler loop off and a throwaway
// token, and returns a tick function, a store on the test database and stop.
func noopServer(t *testing.T) (tick func(want string), db *store.Store, stop func() string) {
	t.Helper()
	port := freePort(t)
	t.Setenv("PORT", strconv.Itoa(port))
	t.Setenv("SCHEDULER_ENABLED", "false")
	token := rand.Text() + rand.Text() // a throwaway value, no real secret
	t.Setenv("INTERNAL_TOKEN", token)
	stop = startServer(t, port)
	db, err := store.Open(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		stop()
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	tick = func(want string) {
		t.Helper()
		resp, err := do(http.MethodPost, "http://127.0.0.1:"+strconv.Itoa(port)+"/internal/tick", "Bearer "+token)
		if err != nil {
			stop()
			t.Fatal(err)
		}
		if resp.status != http.StatusOK || resp.body != want {
			t.Errorf("POST /internal/tick = %d %s, want 200 %s", resp.status, resp.body, want)
		}
	}
	return tick, db, stop
}

// Story 4.7 (D-366 b): without SEED_DEMO_DATA the noop handler is not
// registered, so a hand-inserted noop row is claimed and dies unrun.
func TestRunNoopIsDevOnly(t *testing.T) {
	setDatabaseEnv(t) // SEED_DEMO_DATA empty = false
	resetDatabase(t)
	ctx := context.Background()
	tick, db, stop := noopServer(t)
	id := insertNoop(ctx, t, db, "walkthrough:guard", `{"v":1,"mode":"done"}`, 3)
	tick(`{"enqueued":1,"processed":2,"remaining":0,"stopped_by":"idle"}`) // housekeeping catch-up + the noop row
	row, err := db.GetJob(ctx, id)
	out := stop()
	if err != nil {
		t.Fatal(err)
	}
	if row.Status != "dead" || row.Attempts != 1 || row.Outcome == nil || *row.Outcome != "failed" || row.LastError == nil ||
		!strings.Contains(*row.LastError, `no handler registered for kind "noop"`) {
		t.Errorf("noop row = %+v, want dead/failed, attempts 1, no handler registered\n%s", row, out)
	}
}

// Story 4.7: with SEED_DEMO_DATA=true the handler runs; done succeeds and
// permanent dies on its first attempt, in one tick.
func TestRunNoopModes(t *testing.T) {
	setDatabaseEnv(t)
	resetDatabase(t)
	t.Setenv("SEED_DEMO_DATA", "true")
	ctx := context.Background()
	tick, db, stop := noopServer(t)
	done := insertNoop(ctx, t, db, "walkthrough:done", `{"v":1,"mode":"done"}`, 3)
	perm := insertNoop(ctx, t, db, "walkthrough:permanent", `{"v":1,"mode":"permanent"}`, 3)
	tick(`{"enqueued":1,"processed":3,"remaining":0,"stopped_by":"idle"}`)
	doneRow, err1 := db.GetJob(ctx, done)
	permRow, err2 := db.GetJob(ctx, perm)
	out := stop()
	if err1 != nil || err2 != nil {
		t.Fatal(err1, err2)
	}
	if doneRow.Status != "succeeded" || doneRow.Attempts != 0 || doneRow.Outcome == nil || *doneRow.Outcome != "noop" {
		t.Errorf("done row = %+v, want succeeded, attempts 0, outcome noop\n%s", doneRow, out)
	}
	if permRow.Status != "dead" || permRow.Attempts != 1 || permRow.Outcome == nil || *permRow.Outcome != "failed" ||
		permRow.LastError == nil || *permRow.LastError != "pipeline: noop: permanent failure requested by the payload" {
		t.Errorf("permanent row = %+v, want dead/failed, attempts 1, the permanent error\n%s", permRow, out)
	}
}
