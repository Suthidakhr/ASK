package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

var testOrigins = []string{"http://localhost:3000"}

// readyStub is a fake ReadyChecker; the real one is exercised in cmd/ask's
// integration tests against PostgreSQL.
type readyStub struct {
	err   error
	calls atomic.Int32
	// deadline left on the ctx Ready received (0 if it had none)
	remaining atomic.Int64
}

func (s *readyStub) Ready(ctx context.Context) error {
	s.calls.Add(1)
	if d, ok := ctx.Deadline(); ok {
		s.remaining.Store(int64(time.Until(d)))
	}
	return s.err
}

func newTestHandler(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: &marketStub{now: recordingInstant}, LegacyMarket: true,
	}), &buf
}

func TestRoutes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		method     string
		path       string
		wantStatus int
		wantBody   string
		wantAllow  string
	}{
		{"unknown path", http.MethodGet, "/no-such-path", 404, `{"detail":"Not Found"}`, ""},
		{"unknown sub-path of health", http.MethodGet, "/health/extra", 404, `{"detail":"Not Found"}`, ""},
		{"wrong method on health", http.MethodPost, "/health", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on root", http.MethodPost, "/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"delete on health", http.MethodDelete, "/health", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"double slash before a known route", http.MethodGet, "//health", 404, `{"detail":"Not Found"}`, ""},
		{"dot segment before a known route", http.MethodGet, "/./health", 404, `{"detail":"Not Found"}`, ""},
		{"dot-dot segment onto a known route", http.MethodGet, "/a/../health", 404, `{"detail":"Not Found"}`, ""},
		{"unclean path with wrong method", http.MethodPost, "//health", 404, `{"detail":"Not Found"}`, ""},
		{"root", http.MethodGet, "/", 200, `{"service":"ASK API","version":"2.0.0","status":"ok"}`, ""},
		{"health", http.MethodGet, "/health", 200, `{"status":"healthy"}`, ""},
		{"ready", http.MethodGet, "/ready", 200, `{"status":"ready","ai":"disabled"}`, ""},
		{"wrong method on ready", http.MethodPost, "/ready", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on health slash", http.MethodPost, "/health/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on news item", http.MethodPost, "/news/news-001", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on categories", http.MethodDelete, "/news/categories", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on news without slash", http.MethodPost, "/news", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"two segments under news", http.MethodGet, "/news/a/b/c", 404, `{"detail":"Not Found"}`, ""},
		// v1 routed the decoded path /news/a/b/ and never redirected it.
		{"escaped slash in an id with a trailing slash", http.MethodGet, "/news/a%2Fb/", 404, `{"detail":"Not Found"}`, ""},
		// Open-redirect guards: none of these may yield a Location like //evil.com.
		{"wrong method on daily brief", http.MethodPost, "/daily-brief/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on daily brief without slash", http.MethodPost, "/daily-brief", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		// v1 had only /daily-brief/ under that prefix; redirect_slashes found nothing either.
		{"path under daily brief", http.MethodGet, "/daily-brief/x", 404, `{"detail":"Not Found"}`, ""},
		{"path under daily brief with a trailing slash", http.MethodGet, "/daily-brief/x/", 404, `{"detail":"Not Found"}`, ""},
		// D-047: the v1 brief webhook is not part of v2.
		{"dropped brief webhook", http.MethodPost, "/webhooks/daily-brief", 404, `{"detail":"Not Found"}`, ""},
		{"double slash after news", http.MethodGet, "/news//evil.com/", 404, `{"detail":"Not Found"}`, ""},
		{"escaped double slash after news", http.MethodGet, "/news/%2F%2Fevil.com/", 404, `{"detail":"Not Found"}`, ""},
		{"wrong method on trends", http.MethodPost, "/trends/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on trends without slash", http.MethodPost, "/trends", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on a theme", http.MethodDelete, "/trends/theme-fed-energy", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"two segments under trends", http.MethodGet, "/trends/a/b", 404, `{"detail":"Not Found"}`, ""},
		{"escaped slash in a theme id with a trailing slash", http.MethodGet, "/trends/a%2Fb/", 404, `{"detail":"Not Found"}`, ""},
		{"double slash after trends", http.MethodGet, "/trends//evil.com/", 404, `{"detail":"Not Found"}`, ""},
		// D-047: the v1 themes webhook is not part of v2.
		{"dropped themes webhook", http.MethodPost, "/webhooks/themes", 404, `{"detail":"Not Found"}`, ""},
		{"wrong method on market snapshot", http.MethodPost, "/market/snapshot", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on market sectors", http.MethodPut, "/market/sectors", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on market overview", http.MethodPost, "/market/overview", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on market ticker", http.MethodDelete, "/market/ticker", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on market indices", http.MethodPost, "/market/indices", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		{"wrong method on market snapshot with a slash", http.MethodPost, "/market/snapshot/", 405, `{"detail":"Method Not Allowed"}`, "GET, HEAD"},
		// v1 had no /market or /market/ route, and nothing else under /market/.
		{"market prefix", http.MethodGet, "/market", 404, `{"detail":"Not Found"}`, ""},
		{"market prefix with a slash", http.MethodGet, "/market/", 404, `{"detail":"Not Found"}`, ""},
		{"unknown market route", http.MethodGet, "/market/x", 404, `{"detail":"Not Found"}`, ""},
		{"path under market snapshot", http.MethodGet, "/market/snapshot/x", 404, `{"detail":"Not Found"}`, ""},
		// D-047: the v1 market webhooks are not part of v2.
		{"dropped market snapshot webhook", http.MethodPost, "/webhooks/market-snapshot", 404, `{"detail":"Not Found"}`, ""},
		{"dropped sector performance webhook", http.MethodPost, "/webhooks/sector-performance", 404, `{"detail":"Not Found"}`, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := newTestHandler(t)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := rec.Body.String(); got != tc.wantBody {
				t.Errorf("body = %q, want %q", got, tc.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
			if got := rec.Header().Get("Allow"); got != tc.wantAllow {
				t.Errorf("Allow = %q, want %q", got, tc.wantAllow)
			}
		})
	}
}

func TestSlashRedirects(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, method, path, wantLocation string
	}{
		{"health with a trailing slash", http.MethodGet, "/health/", "/health"},
		{"query string is kept", http.MethodGet, "/health/?a=1&b=%E0%B8%81", "/health?a=1&b=%E0%B8%81"},
		{"HEAD follows GET", http.MethodHead, "/health/", "/health"},
		{"news without slash", http.MethodGet, "/news", "/news/"},
		{"news without slash keeps the query", http.MethodGet, "/news?category=%E0%B8%AB&limit=2", "/news/?category=%E0%B8%AB&limit=2"},
		{"news item with a trailing slash", http.MethodGet, "/news/news-001/", "/news/news-001"},
		{"categories with a trailing slash", http.MethodGet, "/news/categories/?x=1", "/news/categories?x=1"},
		{"escaped id stays escaped", http.MethodGet, "/news/%E0%B8%81/", "/news/%E0%B8%81"},
		{"backslashes stay inside the news path", http.MethodGet, "/news/%5C%5Cevil.com/", "/news/%5C%5Cevil.com"},
		{"escaped first segment stays a path", http.MethodGet, "/%6Eews/x/", "/%6Eews/x"},
		{"daily brief without slash", http.MethodGet, "/daily-brief", "/daily-brief/"},
		{"daily brief without slash keeps the query", http.MethodGet, "/daily-brief?x=1&y=%E0%B8%81", "/daily-brief/?x=1&y=%E0%B8%81"},
		{"trends without slash", http.MethodGet, "/trends", "/trends/"},
		{"trends without slash keeps the query", http.MethodGet, "/trends?x=1", "/trends/?x=1"},
		{"theme with a trailing slash", http.MethodGet, "/trends/theme-fed-energy/?x=1", "/trends/theme-fed-energy?x=1"},
		{"escaped theme id stays escaped", http.MethodGet, "/trends/%E0%B8%81/", "/trends/%E0%B8%81"},
		{"market snapshot with a trailing slash", http.MethodGet, "/market/snapshot/", "/market/snapshot"},
		{"market sectors with a trailing slash keeps the query", http.MethodGet, "/market/sectors/?x=1", "/market/sectors?x=1"},
		{"market overview with a trailing slash", http.MethodGet, "/market/overview/", "/market/overview"},
		{"market ticker with a trailing slash", http.MethodGet, "/market/ticker/", "/market/ticker"},
		{"market indices with a trailing slash", http.MethodGet, "/market/indices/", "/market/indices"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := newTestHandler(t)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.path, nil))
			if rec.Code != http.StatusTemporaryRedirect {
				t.Errorf("status = %d, want 307", rec.Code)
			}
			if got := rec.Header().Get("Location"); got != tc.wantLocation {
				t.Errorf("Location = %q, want %q", got, tc.wantLocation)
			}
			if rec.Body.Len() != 0 || rec.Header().Get("Content-Type") != "" {
				t.Errorf("body %q, Content-Type %q; want neither (v1 sends an empty 307)", rec.Body.String(), rec.Header().Get("Content-Type"))
			}
		})
	}
}

func TestHeadHealth(t *testing.T) {
	t.Parallel()
	h, _ := newTestHandler(t)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodHead, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("HEAD /health status = %d, want 200", rec.Code)
	}
}

func TestNewServerTimeouts(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	srv := NewServer(http.NotFoundHandler(), logx.New(&buf, slog.LevelInfo))
	got := []time.Duration{srv.ReadHeaderTimeout, srv.ReadTimeout, srv.WriteTimeout, srv.IdleTimeout}
	want := []time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second, 60 * time.Second}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("timeouts (ReadHeader, Read, Write, Idle) mismatch (-want +got):\n%s", diff)
	}
	if srv.ErrorLog == nil {
		t.Error("ErrorLog is nil; net/http's own messages would bypass the JSON logger")
	}
}

func get(url string) (*http.Response, error) {
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	return http.DefaultTransport.RoundTrip(req)
}

// blockingServer starts Serve with a handler that signals entered and waits for release.
func blockingServer(t *testing.T, timeout time.Duration) (url string, cancel context.CancelFunc, entered, release chan struct{}, done chan error, buf *bytes.Buffer) {
	t.Helper()
	buf = &bytes.Buffer{}
	logger := logx.New(buf, slog.LevelDebug)
	entered, release = make(chan struct{}), make(chan struct{})
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		<-release
		writeJSON(w, r, http.StatusOK, healthResponse{Status: "healthy"})
	})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done = make(chan error, 1)
	go func() { done <- Serve(ctx, NewServer(h, logger), ln, logger, timeout) }()
	return "http://" + ln.Addr().String(), cancel, entered, release, done, buf
}

func TestServeDrainsInFlightRequestOnShutdown(t *testing.T) {
	t.Parallel()
	url, cancel, entered, release, done, buf := blockingServer(t, 5*time.Second)
	defer cancel()

	type result struct {
		status int
		err    error
	}
	resp := make(chan result, 1)
	go func() {
		r, err := get(url + "/health")
		if err != nil {
			resp <- result{err: err}
			return
		}
		_ = r.Body.Close()
		resp <- result{status: r.StatusCode}
	}()

	<-entered
	cancel()
	close(release)

	got := <-resp
	if got.err != nil || got.status != http.StatusOK {
		t.Errorf("in-flight request: status %d, err %v; want 200", got.status, got.err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("Serve() = %v, want nil", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after shutdown")
	}
	var msgs []string
	for _, e := range logLines(t, buf) {
		msgs = append(msgs, e["msg"].(string))
	}
	if diff := cmp.Diff([]string{"shutting down", "server stopped"}, msgs); diff != "" {
		t.Errorf("log lines mismatch (-want +got):\n%s", diff)
	}
}

func TestServeShutdownTimeout(t *testing.T) {
	t.Parallel()
	url, cancel, entered, release, done, _ := blockingServer(t, 50*time.Millisecond)
	defer cancel()
	defer close(release)

	go func() {
		r, err := get(url + "/slow")
		if err == nil {
			_ = r.Body.Close()
		}
	}()
	<-entered
	cancel()

	select {
	case err := <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("Serve() = %v, want an error wrapping context.DeadlineExceeded", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Serve did not return after the shutdown timeout")
	}
}

func TestReadyAnswers503AndWarnsWhenTheDatabaseFails(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	stub := &readyStub{err: errors.New("store: ping: dial tcp 127.0.0.1:55432: connect: connection refused")}
	h := NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{Ready: stub, News: &newsStub{}})

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/ready", nil))

	if rec.Code != http.StatusServiceUnavailable {
		t.Errorf("status = %d, want 503", rec.Code)
	}
	if got, want := rec.Body.String(), `{"status":"unavailable"}`; got != want {
		t.Errorf("body = %q, want %q", got, want)
	}
	var warn map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		if e["msg"] == "ready check failed" {
			warn = e
		}
	}
	if warn == nil {
		t.Fatalf("no \"ready check failed\" line in log:\n%s", buf.String())
	}
	if warn["level"] != "WARN" || warn["request_id"] == nil || !strings.Contains(fmt.Sprint(warn["err"]), "connection refused") {
		t.Errorf("unexpected WARN line: %v", warn)
	}
}

func TestReadyGivesTheCheckAThreeSecondDeadline(t *testing.T) {
	t.Parallel()
	stub := &readyStub{}
	h := NewHandler(logx.New(&bytes.Buffer{}, slog.LevelDebug), testOrigins, Deps{Ready: stub, News: &newsStub{}})
	h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/ready", nil))

	got := time.Duration(stub.remaining.Load())
	if got <= 2*time.Second || got > 3*time.Second {
		t.Errorf("Ready ctx deadline in %v, want about 3s", got)
	}
}

func TestHealthNeverCallsTheDatabase(t *testing.T) {
	t.Parallel()
	stub := &readyStub{err: errors.New("pool closed")}
	h := NewHandler(logx.New(&bytes.Buffer{}, slog.LevelDebug), testOrigins, Deps{Ready: stub, News: &newsStub{}})

	for _, method := range []string{http.MethodGet, http.MethodHead} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(method, "/health", nil))
		if rec.Code != http.StatusOK {
			t.Errorf("%s /health status = %d, want 200", method, rec.Code)
		}
	}
	if n := stub.calls.Load(); n != 0 {
		t.Errorf("/health called Ready %d times, want 0 (D-068)", n)
	}
}
