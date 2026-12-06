package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type fakeTicker struct {
	res     domain.TickResult
	err     error
	maxWait time.Duration
	run     func(ctx context.Context) // optional: runs before answering
}

func (f *fakeTicker) Tick(ctx context.Context) (domain.TickResult, error) {
	if f.run != nil {
		f.run(ctx)
	}
	return f.res, f.err
}

func (f *fakeTicker) MaxWait() time.Duration { return f.maxWait }

type fakeStats struct {
	mu        sync.Mutex
	st        domain.Stats
	err       error
	remaining time.Duration // deadline left on the ctx Get received
	hasDL     bool
}

func (f *fakeStats) Get(ctx context.Context) (domain.Stats, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d, ok := ctx.Deadline(); ok {
		f.remaining, f.hasDL = time.Until(d), true
	}
	return f.st, f.err
}

type internalHarness struct {
	h     http.Handler
	buf   *bytes.Buffer
	token string
}

func newInternalHarness(t *testing.T, tick TickRunner, stats StatsReader) internalHarness {
	t.Helper()
	token := throwawayToken(t)
	var buf bytes.Buffer
	h := newHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: &marketStub{now: recordingInstant}, Tick: tick, Stats: stats,
		Machine: MachineAuth{WebhookToken: throwawayToken(t), InternalToken: token},
	}, newFakeNow().Now)
	return internalHarness{h: h, buf: &buf, token: token}
}

func (ih internalHarness) do(ctx context.Context, method, path string) *httptest.ResponseRecorder {
	r := machineRequest(method, path, "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + ih.token}})
	r = r.WithContext(ctx)
	rec := httptest.NewRecorder()
	ih.h.ServeHTTP(rec, r)
	return rec
}

func TestInternalRoutesAuth(t *testing.T) {
	t.Parallel()
	tick := &fakeTicker{res: domain.TickResult{StoppedBy: "idle"}, maxWait: time.Minute}
	stats := &fakeStats{}
	webhook := throwawayToken(t)
	internal := throwawayToken(t)
	var buf bytes.Buffer
	h := newHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, Tick: tick, Stats: stats,
		Machine: MachineAuth{WebhookToken: webhook, InternalToken: internal},
	}, newFakeNow().Now)
	for _, rt := range []struct{ method, path string }{{http.MethodPost, "/internal/tick"}, {http.MethodGet, "/internal/stats"}} {
		for name, auth := range map[string]string{"missing": "", "wrong": "Bearer " + throwawayToken(t), "webhook token": "Bearer " + webhook} {
			r := machineRequest(rt.method, rt.path, "198.51.100.7:1", nil)
			if auth != "" {
				r.Header.Set("Authorization", auth)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if rec.Code != http.StatusUnauthorized || rec.Body.String() != `{"detail":"Unauthorized"}` {
				t.Errorf("%s %s with %s token = %d %s, want 401", rt.method, rt.path, name, rec.Code, rec.Body)
			}
		}
	}
}

func TestInternalRoutesRateLimit(t *testing.T) {
	t.Parallel()
	ih := newInternalHarness(t, &fakeTicker{res: domain.TickResult{StoppedBy: "idle"}, maxWait: time.Minute}, &fakeStats{st: domain.Stats{GeneratedAt: recordingInstant}})
	for i := 1; i <= 11; i++ {
		path, method := "/internal/stats", http.MethodGet
		if i%2 == 0 {
			path, method = "/internal/tick", http.MethodPost
		}
		rec := ih.do(context.Background(), method, path)
		if i <= 10 && rec.Code != http.StatusOK {
			t.Fatalf("call %d = %d, want 200", i, rec.Code)
		}
		if i == 11 && (rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "") {
			t.Errorf("call 11 = %d (Retry-After %q), want 429 with Retry-After", rec.Code, rec.Header().Get("Retry-After"))
		}
	}
}

func TestInternalRoutesWrongMethod(t *testing.T) {
	t.Parallel()
	ih := newInternalHarness(t, &fakeTicker{maxWait: time.Minute}, &fakeStats{})
	tests := []struct{ method, path, allow string }{
		{http.MethodGet, "/internal/tick", "POST"},
		{http.MethodPost, "/internal/stats", "GET, HEAD"},
	}
	for _, tc := range tests {
		rec := ih.do(context.Background(), tc.method, tc.path)
		if rec.Code != http.StatusMethodNotAllowed || rec.Body.String() != `{"detail":"Method Not Allowed"}` || rec.Header().Get("Allow") != tc.allow {
			t.Errorf("%s %s = %d %s Allow %q, want 405 Allow %q", tc.method, tc.path, rec.Code, rec.Body, rec.Header().Get("Allow"), tc.allow)
		}
	}
}

func TestTickResponse(t *testing.T) {
	t.Parallel()
	ih := newInternalHarness(t, &fakeTicker{res: domain.TickResult{Enqueued: 1, Processed: 2, Remaining: 0, StoppedBy: "idle"}, maxWait: time.Minute}, &fakeStats{})
	rec := ih.do(context.Background(), http.MethodPost, "/internal/tick")
	if rec.Code != http.StatusOK || rec.Body.String() != `{"enqueued":1,"processed":2,"remaining":0,"stopped_by":"idle"}` {
		t.Errorf("POST /internal/tick = %d %s", rec.Code, rec.Body)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
		t.Errorf("Content-Type = %q", ct)
	}
	// httptest.ResponseRecorder cannot set a write deadline: one WARN, still 200.
	if w := linesWithMsg(logLines(t, ih.buf), "tick write deadline not extended"); len(w) != 1 || w[0]["level"] != "WARN" || w[0][logx.KeyErr] == nil {
		t.Errorf("deadline lines = %v, want one WARN with err", w)
	}
	for _, stop := range []string{"idle", "max_jobs", "max_seconds"} {
		ih := newInternalHarness(t, &fakeTicker{res: domain.TickResult{StoppedBy: stop}, maxWait: time.Minute}, &fakeStats{})
		rec := ih.do(context.Background(), http.MethodPost, "/internal/tick")
		want := fmt.Sprintf(`{"enqueued":0,"processed":0,"remaining":0,"stopped_by":%q}`, stop)
		if rec.Body.String() != want {
			t.Errorf("stopped_by %s: body %s, want %s", stop, rec.Body, want)
		}
	}
}

func TestTickErrors(t *testing.T) {
	t.Parallel()
	t.Run("shutting down", func(t *testing.T) {
		t.Parallel()
		ih := newInternalHarness(t, &fakeTicker{err: fmt.Errorf("jobs: wait idle: %w", domain.ErrShuttingDown), maxWait: time.Minute}, &fakeStats{})
		rec := ih.do(context.Background(), http.MethodPost, "/internal/tick")
		if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != `{"detail":"Service Unavailable"}` {
			t.Errorf("= %d %s, want 503 Service Unavailable", rec.Code, rec.Body)
		}
		entries := logLines(t, ih.buf)
		if l := linesWithMsg(entries, "tick refused: shutting down"); len(l) != 1 || l[0]["level"] != "INFO" {
			t.Errorf("refused lines = %v, want one INFO", l)
		}
		if l := linesWithMsg(entries, "tick failed"); len(l) != 0 {
			t.Errorf("tick failed logged for a shutdown: %v", l)
		}
	})
	t.Run("service error", func(t *testing.T) {
		t.Parallel()
		ih := newInternalHarness(t, &fakeTicker{err: errors.New("service: tick: boom"), maxWait: time.Minute}, &fakeStats{})
		rec := ih.do(context.Background(), http.MethodPost, "/internal/tick")
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != internalErrorBody {
			t.Errorf("= %d %s, want 500", rec.Code, rec.Body)
		}
		if l := linesWithMsg(logLines(t, ih.buf), "tick failed"); len(l) != 1 || l[0]["level"] != "ERROR" || l[0][logx.KeyErr] != "service: tick: boom" {
			t.Errorf("tick failed lines = %v, want one ERROR with err", l)
		}
	})
	t.Run("client gone", func(t *testing.T) {
		t.Parallel()
		ctx, cancel := context.WithCancel(context.Background())
		ih := newInternalHarness(t, &fakeTicker{err: context.Canceled, maxWait: time.Minute, run: func(context.Context) { cancel() }}, &fakeStats{})
		rec := ih.do(ctx, http.MethodPost, "/internal/tick")
		if rec.Code != statusClientClosedRequest {
			t.Errorf("= %d, want 499", rec.Code)
		}
		if l := linesWithMsg(logLines(t, ih.buf), "request cancelled"); len(l) != 1 || l[0]["level"] != "INFO" {
			t.Errorf("request cancelled lines = %v, want one INFO", l)
		}
	})
}

// keyPaths lists every key of a decoded JSON object as a dotted path.
func keyPaths(prefix string, v any, out *[]string) {
	m, ok := v.(map[string]any)
	if !ok {
		return
	}
	for k, child := range m {
		p := k
		if prefix != "" {
			p = prefix + "." + k
		}
		*out = append(*out, p)
		keyPaths(p, child, out)
	}
}

func TestStatsKeySetAndPlaceholders(t *testing.T) {
	t.Parallel()
	age := int64(90)
	slot := recordingInstant.Add(-30 * time.Minute)
	stats := &fakeStats{st: domain.Stats{
		GeneratedAt: recordingInstant,
		Queue: domain.QueueStats{
			Analysis:       domain.LaneCounts{Queued: 4, Running: 1, Dead: 2, Deferred: 2},
			Default:        domain.LaneCounts{Queued: 2, Running: 1, Dead: 1},
			DeferredBudget: 1, DeferredOverloaded: 1,
		},
		OldestQueuedAgeSeconds: &age,
		Schedules:              []domain.ScheduleStatus{{Name: "housekeeping", LastSlot: &slot}},
	}}
	ih := newInternalHarness(t, &fakeTicker{maxWait: time.Minute}, stats)
	rec := ih.do(context.Background(), http.MethodGet, "/internal/stats")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /internal/stats = %d %s", rec.Code, rec.Body)
	}
	wantBody := `{"version":"2.0.0","ai":"disabled","generated_at":"2026-06-22T03:00:00.000000Z",` +
		`"queue":{"lanes":{"analysis":{"queued":4,"running":1,"dead":2,"deferred":2},"default":{"queued":2,"running":1,"dead":1,"deferred":0}},` +
		`"oldest_queued_age_seconds":90,"deferred_by_outcome":{"deferred_budget":1,"deferred_overloaded":1}},` +
		`"schedules":{"housekeeping":{"last_slot":"2026-06-22T02:30:00.000000Z","last_success_at":null}},` +
		`"articles":{"ingested_24h":0,"analysed_24h":0,"analysed_within_5m_pct_24h":null,"analysed_within_5m_pct_7d":null},` +
		`"claude":{"budget_usd":null,"spent_today_usd":0,"reserved_usd":0,"analysis_spent_today_usd":0,"analysis_share":0}}`
	if rec.Body.String() != wantBody {
		t.Errorf("body:\n%s\nwant:\n%s", rec.Body, wantBody)
	}

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	var paths []string
	keyPaths("", got, &paths)
	sort.Strings(paths)
	want := []string{
		"ai", "articles", "articles.analysed_24h", "articles.analysed_within_5m_pct_24h", "articles.analysed_within_5m_pct_7d", "articles.ingested_24h",
		"claude", "claude.analysis_share", "claude.analysis_spent_today_usd", "claude.budget_usd", "claude.reserved_usd", "claude.spent_today_usd",
		"generated_at",
		"queue", "queue.deferred_by_outcome", "queue.deferred_by_outcome.deferred_budget", "queue.deferred_by_outcome.deferred_overloaded",
		"queue.lanes",
		"queue.lanes.analysis", "queue.lanes.analysis.dead", "queue.lanes.analysis.deferred", "queue.lanes.analysis.queued", "queue.lanes.analysis.running",
		"queue.lanes.default", "queue.lanes.default.dead", "queue.lanes.default.deferred", "queue.lanes.default.queued", "queue.lanes.default.running",
		"queue.oldest_queued_age_seconds",
		"schedules", "schedules.housekeeping", "schedules.housekeeping.last_slot", "schedules.housekeeping.last_success_at",
		"version",
	}
	if diff := cmp.Diff(want, paths); diff != "" {
		t.Errorf("key set (-want +got):\n%s", diff)
	}
	if !stats.hasDL || stats.remaining > statsTimeout {
		t.Errorf("stats ctx deadline left %v (set %v), want ≤ %v", stats.remaining, stats.hasDL, statsTimeout)
	}
}

func TestStatsEmptySchedulesAndNullAge(t *testing.T) {
	t.Parallel()
	ih := newInternalHarness(t, &fakeTicker{maxWait: time.Minute}, &fakeStats{st: domain.Stats{GeneratedAt: recordingInstant}})
	rec := ih.do(context.Background(), http.MethodGet, "/internal/stats")
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"schedules":{}`) || !strings.Contains(body, `"oldest_queued_age_seconds":null`) {
		t.Errorf("GET /internal/stats = %d %s, want schedules {} and a null age", rec.Code, body)
	}
}

func TestStatsErrors(t *testing.T) {
	t.Parallel()
	ih := newInternalHarness(t, &fakeTicker{maxWait: time.Minute}, &fakeStats{err: errors.New("service: stats: boom")})
	rec := ih.do(context.Background(), http.MethodGet, "/internal/stats")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != internalErrorBody {
		t.Errorf("= %d %s, want 500", rec.Code, rec.Body)
	}
	if l := linesWithMsg(logLines(t, ih.buf), "stats failed"); len(l) != 1 || l[0]["level"] != "ERROR" {
		t.Errorf("stats failed lines = %v, want one ERROR", l)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	ih = newInternalHarness(t, &fakeTicker{maxWait: time.Minute}, &fakeStats{err: context.Canceled})
	if rec := ih.do(ctx, http.MethodGet, "/internal/stats"); rec.Code != statusClientClosedRequest {
		t.Errorf("client gone = %d, want 499", rec.Code)
	}
}

// TestTickOutlivesTheServerWriteTimeout proves D-091/D-354 through the real
// chain and a real server: the tick's own write deadline replaces the
// server's WriteTimeout. Production keeps 30 s (TestNewServerTimeouts); this
// test lowers it to 300 ms so a 1 s tick exercises the same mechanism.
func TestTickOutlivesTheServerWriteTimeout(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	tick := &fakeTicker{
		res:     domain.TickResult{Enqueued: 1, Processed: 1, StoppedBy: "idle"},
		maxWait: time.Second,
		run: func(ctx context.Context) {
			timer := time.NewTimer(time.Second) // the condition under test: a tick longer than WriteTimeout
			defer timer.Stop()
			select {
			case <-timer.C:
			case <-ctx.Done():
			}
		},
	}
	logger := logx.New(io.Discard, slog.LevelDebug)
	h := NewHandler(logger, testOrigins, Deps{Ready: &readyStub{}, Tick: tick, Stats: &fakeStats{}, Machine: MachineAuth{InternalToken: token}})
	srv := NewServer(h, logger)
	srv.WriteTimeout = 300 * time.Millisecond
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Serve(ctx, srv, ln, logger, 5*time.Second) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("Serve() = %v, want nil after cancel", err)
		}
	})

	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://"+ln.Addr().String()+"/internal/tick", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("POST /internal/tick: %v (the server's WriteTimeout cut the response)", err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(resp.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if resp.StatusCode != http.StatusOK || string(body) != `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}` {
		t.Errorf("POST /internal/tick = %d %s", resp.StatusCode, body)
	}
}
