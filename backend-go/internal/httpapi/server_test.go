package httpapi

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

var testOrigins = []string{"http://localhost:3000"}

func newTestHandler(t *testing.T) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins), &buf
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
	h := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		close(entered)
		<-release
		writeJSON(w, http.StatusOK, healthResponse{Status: "healthy"})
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
