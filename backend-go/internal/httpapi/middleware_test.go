package httpapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"uuid"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimRight(buf.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		entries = append(entries, e)
	}
	return entries
}

func linesWithMsg(entries []map[string]any, msg string) []map[string]any {
	var out []map[string]any
	for _, e := range entries {
		if e["msg"] == msg {
			out = append(out, e)
		}
	}
	return out
}

func newChain(t *testing.T, h http.Handler) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return chain(logx.New(&buf, slog.LevelDebug), testOrigins, h), &buf
}

func TestRequestIDValidation(t *testing.T) {
	t.Parallel()
	valid64 := strings.Repeat("a", 64)
	tests := []struct {
		name     string
		header   string
		wantKept bool
	}{
		{"missing", "", false},
		{"too long", strings.Repeat("a", 65), false},
		{"space", "a b", false},
		{"slash", "a/b", false},
		{"non-ascii", "ünï", false},
		{"newline injection", "abc\nlevel=ERROR", false},
		{"simple", "abc-123_X.y", true},
		{"64 chars", valid64, true},
		{"uuid", "0b6f3c1e-4a8e-4d5f-9b8f-2f6c1d9e7a10", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var handlerID any
			var ctxID string
			h, buf := newChain(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				logx.From(r.Context()).Info("inside handler")
				ctxID = logx.RequestID(r.Context())
				writeJSON(w, r, http.StatusOK, healthResponse{Status: "healthy"})
			}))
			req := httptest.NewRequest(http.MethodGet, "/health", nil)
			if tc.header != "" {
				req.Header.Set("X-Request-ID", tc.header)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)

			got := rec.Header().Get("X-Request-ID")
			if tc.wantKept {
				if got != tc.header {
					t.Errorf("X-Request-ID = %q, want the incoming %q", got, tc.header)
				}
			} else if _, err := uuid.Parse(got); err != nil {
				t.Errorf("X-Request-ID = %q, want a generated UUID: %v", got, err)
			}

			if ctxID != got {
				t.Errorf("logx.RequestID(handler ctx) = %q, want the echoed %q", ctxID, got)
			}

			entries := logLines(t, buf)
			inside := linesWithMsg(entries, "inside handler")
			if len(inside) != 1 {
				t.Fatalf("got %d handler lines, want 1", len(inside))
			}
			handlerID = inside[0][logx.KeyRequestID]
			if handlerID != got {
				t.Errorf("handler line request_id = %v, want %q", handlerID, got)
			}
			access := linesWithMsg(entries, "http request")
			if len(access) != 1 || access[0][logx.KeyRequestID] != got {
				t.Errorf("access lines = %v, want one with request_id %q", access, got)
			}
		})
	}
}

func TestGeneratedRequestIDsDiffer(t *testing.T) {
	t.Parallel()
	h, _ := newTestHandler(t)
	ids := map[string]bool{}
	for range 3 {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
		ids[rec.Header().Get("X-Request-ID")] = true
	}
	if len(ids) != 3 {
		t.Errorf("got %d distinct request ids for 3 requests, want 3", len(ids))
	}
}

func TestAccessLogLine(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		handler    http.HandlerFunc
		wantStatus float64
	}{
		{
			name:       "explicit status",
			handler:    func(w http.ResponseWriter, r *http.Request) { writeError(w, r, http.StatusTeapot, "x") },
			wantStatus: 418,
		},
		{
			name:       "implicit 200 on first write",
			handler:    func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) },
			wantStatus: 200,
		},
		{
			name:       "nothing written",
			handler:    func(http.ResponseWriter, *http.Request) {},
			wantStatus: 200,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, buf := newChain(t, tc.handler)
			req := httptest.NewRequest(http.MethodGet, "/some/path?q=secret", nil)
			req.Header.Set("X-Request-ID", "req-42")
			h.ServeHTTP(httptest.NewRecorder(), req)

			access := linesWithMsg(logLines(t, buf), "http request")
			if len(access) != 1 {
				t.Fatalf("got %d access lines, want 1", len(access))
			}
			e := access[0]
			if e["level"] != "INFO" || e[logx.KeyRequestID] != "req-42" || e[logx.KeyMethod] != "GET" ||
				e[logx.KeyPath] != "/some/path" || e[logx.KeyStatus] != tc.wantStatus {
				t.Errorf("unexpected access line: %v", e)
			}
			if _, ok := e[logx.KeyDurationMS].(float64); !ok {
				t.Errorf("duration_ms = %v, want a number", e[logx.KeyDurationMS])
			}
		})
	}
}

func TestRecoverPanic(t *testing.T) {
	t.Parallel()
	calls := 0
	h, buf := newChain(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if calls == 1 {
			panic("boom")
		}
		writeJSON(w, r, http.StatusOK, healthResponse{Status: "healthy"})
	}))

	req := httptest.NewRequest(http.MethodGet, "/health", nil)
	req.Header.Set("X-Request-ID", "req-panic")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status = %d, want 500", rec.Code)
	}
	if got := rec.Body.String(); got != `{"detail":"Internal Server Error"}` {
		t.Errorf("body = %q", got)
	}
	entries := logLines(t, buf)
	panics := linesWithMsg(entries, "panic recovered")
	if len(panics) != 1 {
		t.Fatalf("got %d panic lines, want 1", len(panics))
	}
	p := panics[0]
	stack, _ := p[logx.KeyStack].(string)
	if p["level"] != "ERROR" || p[logx.KeyRequestID] != "req-panic" || p[logx.KeyErr] != "boom" || !strings.Contains(stack, "goroutine") {
		t.Errorf("unexpected panic line: %v", p)
	}
	access := linesWithMsg(entries, "http request")
	if len(access) != 1 || access[0][logx.KeyStatus] != float64(500) {
		t.Errorf("access line after panic = %v, want one line with status 500", access)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/health", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("request after panic: status = %d, want 200", rec.Code)
	}
}

func TestRecoverAfterHeadersWrittenAbortsResponse(t *testing.T) {
	t.Parallel()
	h, buf := newChain(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"partial":`))
		panic("late")
	}))
	rec := httptest.NewRecorder()
	func() {
		defer func() {
			if r := recover(); !errors.Is(asError(r), http.ErrAbortHandler) {
				t.Errorf("recovered %v, want http.ErrAbortHandler so net/http aborts the connection", r)
			}
		}()
		h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if rec.Body.String() != `{"partial":` {
		t.Errorf("body = %q, want no 500 body appended to the partial one", rec.Body.String())
	}
	entries := logLines(t, buf)
	if n := len(linesWithMsg(entries, "panic recovered")); n != 1 {
		t.Errorf("got %d panic lines, want 1", n)
	}
	access := linesWithMsg(entries, "http request")
	if len(access) != 1 || access[0][logx.KeyStatus] != float64(http.StatusAccepted) {
		t.Errorf("access lines = %v, want one with the sent status 202", access)
	}
}

func TestRecoverDropsStaleBodyHeaders(t *testing.T) {
	t.Parallel()
	h, _ := newChain(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Length", "1000")
		w.Header().Set("Content-Encoding", "gzip")
		panic("before write")
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/x", nil))
	if rec.Code != http.StatusInternalServerError || rec.Header().Get("Content-Length") != "" || rec.Header().Get("Content-Encoding") != "" {
		t.Errorf("got %d with headers %v, want 500 without the handler's Content-Length/Content-Encoding", rec.Code, rec.Header())
	}
}

func TestRecoverRepanicsAbortHandler(t *testing.T) {
	t.Parallel()
	h, buf := newChain(t, http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic(http.ErrAbortHandler)
	}))
	func() {
		defer func() {
			if r := recover(); !errors.Is(asError(r), http.ErrAbortHandler) {
				t.Errorf("recovered %v, want http.ErrAbortHandler to propagate", r)
			}
		}()
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/x", nil))
	}()
	if n := len(linesWithMsg(logLines(t, buf), "http request")); n != 1 {
		t.Errorf("got %d access lines for an aborted request, want 1", n)
	}
}

func asError(v any) error {
	err, _ := v.(error)
	return err
}

func TestBodyLimit(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		size    int
		wantErr bool
	}{
		{"over 1 MiB", 1<<20 + 1, true},
		{"exactly 1 MiB", 1 << 20, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var readErr error
			h, _ := newChain(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				_, readErr = io.ReadAll(r.Body)
				writeJSON(w, r, http.StatusOK, healthResponse{Status: "ok"})
			}))
			body := bytes.NewReader(make([]byte, tc.size))
			h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/x", body))

			var maxErr *http.MaxBytesError
			if got := errors.As(readErr, &maxErr); got != tc.wantErr {
				t.Errorf("MaxBytesError = %v, want %v (err: %v)", got, tc.wantErr, readErr)
			}
		})
	}
}

func TestCORS(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		method      string
		origin      string
		preflight   bool
		wantAllowed bool
	}{
		{"preflight from allowed origin", http.MethodOptions, "http://localhost:3000", true, true},
		{"preflight from disallowed origin", http.MethodOptions, "http://evil.example", true, false},
		{"simple GET from allowed origin", http.MethodGet, "http://localhost:3000", false, true},
		{"simple GET from disallowed origin", http.MethodGet, "http://evil.example", false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := newTestHandler(t)
			req := httptest.NewRequest(tc.method, "/health", nil)
			req.Header.Set("Origin", tc.origin)
			if tc.preflight {
				req.Header.Set("Access-Control-Request-Method", http.MethodGet)
				req.Header.Set("Access-Control-Request-Headers", "x-custom")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			hdr := rec.Header()

			if !tc.wantAllowed {
				for name := range hdr {
					if strings.HasPrefix(name, "Access-Control-Allow-") {
						t.Errorf("disallowed origin got %s: %q", name, hdr.Get(name))
					}
				}
				return
			}
			if got := hdr.Get("Access-Control-Allow-Origin"); got != tc.origin {
				t.Errorf("Access-Control-Allow-Origin = %q, want %q", got, tc.origin)
			}
			if got := hdr.Get("Access-Control-Allow-Credentials"); got != "true" {
				t.Errorf("Access-Control-Allow-Credentials = %q, want true", got)
			}
			if tc.preflight {
				if got := hdr.Get("Access-Control-Allow-Methods"); got != http.MethodGet {
					t.Errorf("Access-Control-Allow-Methods = %q, want GET", got)
				}
				if got := hdr.Get("Access-Control-Allow-Headers"); got != "x-custom" {
					t.Errorf("Access-Control-Allow-Headers = %q, want x-custom", got)
				}
			}
		})
	}
}

func TestCORSPreflightAllowsEveryMethod(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"DELETE", "GET", "HEAD", "OPTIONS", "PATCH", "POST", "PUT"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			h, _ := newTestHandler(t)
			req := httptest.NewRequest(http.MethodOptions, "/health", nil)
			req.Header.Set("Origin", "http://localhost:3000")
			req.Header.Set("Access-Control-Request-Method", method)
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
				t.Errorf("preflight for %s: Access-Control-Allow-Origin = %q", method, got)
			}
			if got := rec.Header().Get("Access-Control-Allow-Methods"); got != method {
				t.Errorf("preflight for %s: Access-Control-Allow-Methods = %q", method, got)
			}
		})
	}
}

func TestCORSPreflightRejectsUnknownMethod(t *testing.T) {
	t.Parallel()
	h, _ := newTestHandler(t)
	req := httptest.NewRequest(http.MethodOptions, "/health", nil)
	req.Header.Set("Origin", "http://localhost:3000")
	req.Header.Set("Access-Control-Request-Method", "PROPFIND")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Errorf("preflight for PROPFIND: Access-Control-Allow-Origin = %q, want none", got)
	}
}

func TestStatusWriterIgnoresInformationalHeaders(t *testing.T) {
	t.Parallel()
	sw := &statusWriter{ResponseWriter: httptest.NewRecorder()}
	sw.WriteHeader(http.StatusEarlyHints)
	if sw.wroteHeader {
		t.Fatal("103 Early Hints marked the final status as written")
	}
	sw.WriteHeader(http.StatusCreated)
	if got := sw.statusCode(); got != http.StatusCreated {
		t.Errorf("statusCode() = %d, want 201", got)
	}
}

func TestStatusWriterUnwraps(t *testing.T) {
	t.Parallel()
	rec := httptest.NewRecorder()
	sw := &statusWriter{ResponseWriter: rec}
	if sw.Unwrap() != rec {
		t.Error("Unwrap() did not return the wrapped writer; http.ResponseController would lose access to it")
	}
}
