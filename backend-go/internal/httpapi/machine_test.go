package httpapi

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// fakeNow is a settable wall clock for the limiter; tests never sleep.
type fakeNow struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeNow() *fakeNow { return &fakeNow{t: recordingInstant} }

func (f *fakeNow) Now() time.Time {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.t
}

func (f *fakeNow) Advance(d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.t = f.t.Add(d)
}

// throwawayToken is a fresh random token per test: no real secret is ever in the code.
func throwawayToken(t *testing.T) string {
	t.Helper()
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

func newMachineHandler(t *testing.T, m MachineAuth, clk *fakeNow) (http.Handler, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return newHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: &marketStub{now: recordingInstant}, Machine: m,
	}, clk.Now), &buf
}

// guardPassed reports that a request got through the machine guard to the
// route's handler, whatever the handler answered (both webhooks 422 the `{}`
// body before calling their service, so newMachineHandler needs no Ingest or
// Attach).
func guardPassed(code int) bool {
	return code != http.StatusUnauthorized && code != http.StatusNotFound && code != http.StatusTooManyRequests
}

func machineRequest(method, path, remote string, header http.Header) *http.Request {
	r := httptest.NewRequest(method, path, strings.NewReader(`{}`))
	r.RemoteAddr = remote
	for k, vs := range header {
		for _, v := range vs {
			r.Header.Add(k, v)
		}
	}
	return r
}

func TestClientIP(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		proxy  string
		remote string
		header http.Header
		want   string
	}{
		{"unset uses RemoteAddr", "", "203.0.113.7:51234", http.Header{"Fly-Client-Ip": {"1.1.1.1"}, "X-Forwarded-For": {"1.1.1.1"}}, "203.0.113.7"},
		{"Fly-Client-IP present", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"198.51.100.4"}}, "198.51.100.4"},
		{"header name in any case", "fly-client-ip", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"198.51.100.4"}}, "198.51.100.4"},
		{"Fly-Client-IP missing", "Fly-Client-IP", "10.0.0.1:443", nil, "10.0.0.1"},
		{"Fly-Client-IP malformed", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"not-an-ip"}}, "10.0.0.1"},
		{"single-value header holding a list is malformed", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"1.1.1.1, 2.2.2.2"}}, "10.0.0.1"},
		{"single-value header with a port is malformed", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"1.1.1.1:80"}}, "10.0.0.1"},
		{"single-value header sent twice: the proxy's last line", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"6.6.6.6", "198.51.100.4"}}, "198.51.100.4"},
		{"XFF right-most entry", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"1.1.1.1, 2.2.2.2"}}, "2.2.2.2"},
		{"XFF spoofed left-most entry ignored", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"9.9.9.9,1.1.1.1, 2.2.2.2"}}, "2.2.2.2"},
		{"XFF split over two lines", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"9.9.9.9", "1.1.1.1, 2.2.2.2"}}, "2.2.2.2"},
		{"XFF single entry", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"2.2.2.2"}}, "2.2.2.2"},
		{"XFF malformed right-most entry: no other entry is tried", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"2.2.2.2, garbage"}}, "10.0.0.1"},
		{"XFF empty right-most entry", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"2.2.2.2, "}}, "10.0.0.1"},
		{"XFF missing", "X-Forwarded-For", "10.0.0.1:443", nil, "10.0.0.1"},
		{"XFF IPv6 entry", "X-Forwarded-For", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"1.1.1.1, 2001:db8::1"}}, "2001:db8::1"},
		{"IPv4-mapped IPv6 is the IPv4 client", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"::ffff:198.51.100.4"}}, "198.51.100.4"},
		{"IPv6 zone dropped", "Fly-Client-IP", "10.0.0.1:443", http.Header{"Fly-Client-Ip": {"fe80::1%eth0"}}, "fe80::1"},
		{"IPv6 RemoteAddr", "", "[2001:db8::2]:443", nil, "2001:db8::2"},
		{"header set but not configured is ignored", "", "10.0.0.1:443", http.Header{"X-Forwarded-For": {"2.2.2.2"}}, "10.0.0.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			g := newMachineGuard(tc.proxy, time.Now)
			r := machineRequest(http.MethodPost, "/webhooks/news-ingest", tc.remote, tc.header)
			if got := clientIP(r, g.proxyHeader).String(); got != tc.want {
				t.Errorf("clientIP = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestIPLimiterBurstRefillAndRetryAfter(t *testing.T) {
	t.Parallel()
	clk := newFakeNow()
	l := newIPLimiter(clk.Now)
	a, b := netip.MustParseAddr("192.0.2.1"), netip.MustParseAddr("192.0.2.2")

	for i := range machineBurst {
		if ok, _ := l.allow(a); !ok {
			t.Fatalf("request %d refused inside the burst", i+1)
		}
	}
	ok, wait := l.allow(a)
	if ok || wait != time.Second || retryAfterSeconds(wait) != "1" {
		t.Fatalf("request 11 = (%v, %v), want refused with a 1 s wait", ok, wait)
	}
	if ok, _ := l.allow(b); !ok {
		t.Error("another IP shares the first IP's bucket")
	}
	clk.Advance(999 * time.Millisecond)
	if ok, wait := l.allow(a); ok || retryAfterSeconds(wait) != "1" {
		t.Errorf("after 999 ms = (%v, %v), want refused, Retry-After 1", ok, wait)
	}
	clk.Advance(time.Millisecond)
	if ok, _ := l.allow(a); !ok {
		t.Error("refill after 1 s refused: a refused request must not consume a token")
	}
	if ok, _ := l.allow(a); ok {
		t.Error("second request after a 1 s refill allowed, want 1 req/s")
	}
}

func TestRetryAfterSecondsRoundsUp(t *testing.T) {
	t.Parallel()
	for wait, want := range map[time.Duration]string{
		time.Nanosecond:                "1",
		time.Second:                    "1",
		time.Second + time.Millisecond: "2",
		2500 * time.Millisecond:        "3",
	} {
		if got := retryAfterSeconds(wait); got != want {
			t.Errorf("retryAfterSeconds(%v) = %s, want %s", wait, got, want)
		}
	}
}

func TestIPLimiterEvictsIdleEntries(t *testing.T) {
	t.Parallel()
	clk := newFakeNow()
	l := newIPLimiter(clk.Now)
	const many = 5000
	for i := range many {
		l.allow(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}))
	}
	if got := l.size(); got != many {
		t.Fatalf("size = %d, want %d", got, many)
	}

	busy := netip.MustParseAddr("192.0.2.9")
	clk.Advance(limiterSweepInterval / 2)
	for range machineBurst {
		l.allow(busy)
	}
	clk.Advance(limiterSweepInterval / 2)
	l.allow(netip.MustParseAddr("192.0.2.10"))
	// The 5000 idle buckets are full again and dropped; the busy one (half
	// refilled) and the new one stay.
	if got := l.size(); got != 2 {
		t.Errorf("size after sweep = %d, want 2", got)
	}
	if ok, _ := l.allow(busy); !ok {
		t.Error("busy IP refused although half its bucket refilled")
	}
}

func TestIPLimiterCapSharesOneBucket(t *testing.T) {
	t.Parallel()
	clk := newFakeNow()
	l := newIPLimiter(clk.Now)
	for i := range maxLimiterEntries {
		l.allow(netip.AddrFrom4([4]byte{10, byte(i >> 16), byte(i >> 8), byte(i)}))
	}
	refused := 0
	for i := range 2 * machineBurst {
		if ok, _ := l.allow(netip.AddrFrom4([4]byte{172, 16, 0, byte(i)})); !ok {
			refused++
		}
	}
	if got := l.size(); got != maxLimiterEntries {
		t.Errorf("size = %d, want the cap %d", got, maxLimiterEntries)
	}
	if refused != machineBurst {
		t.Errorf("refused %d of %d IPs over the cap, want %d (one shared bucket)", refused, 2*machineBurst, machineBurst)
	}
}

func TestMachineRoutesAbsentWithoutToken(t *testing.T) {
	t.Parallel()
	h, buf := newMachineHandler(t, MachineAuth{}, newFakeNow())
	for _, rt := range []struct{ method, path string }{
		{http.MethodPost, "/webhooks/news-ingest"}, {http.MethodPost, "/webhooks/ai-analysis"},
		{http.MethodPost, "/internal/tick"}, {http.MethodGet, "/internal/stats"},
	} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, machineRequest(rt.method, rt.path, "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + throwawayToken(t)}}))
		if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"Not Found"}` {
			t.Errorf("%s %s = %d %s, want 404 Not Found", rt.method, rt.path, rec.Code, rec.Body)
		}
	}
	entries := logLines(t, buf)
	for _, msg := range []string{"webhook routes disabled: WEBHOOK_TOKEN not set", "internal routes disabled: INTERNAL_TOKEN not set"} {
		lines := linesWithMsg(entries, msg)
		if len(lines) != 1 || lines[0]["level"] != "INFO" {
			t.Errorf("%q lines = %v, want exactly one INFO line", msg, lines)
		}
	}
}

func TestMachineRouteLoggingWhenEnabled(t *testing.T) {
	t.Parallel()
	_, buf := newMachineHandler(t, MachineAuth{WebhookToken: throwawayToken(t), InternalToken: throwawayToken(t)}, newFakeNow())
	if s := buf.String(); strings.Contains(s, "routes disabled") {
		t.Errorf("tokens set, but a disabled line was logged: %s", s)
	}
}

func TestWebhookBearerAuth(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	wrong := throwawayToken(t)
	const passed = 0 // any status from the handler itself
	tests := []struct {
		name       string
		auth       []string
		wantStatus int
		wantMsg    string
	}{
		{"missing header", nil, 401, "auth rejected: no bearer token"},
		{"empty header", []string{""}, 401, "auth rejected: no bearer token"},
		{"Bearer prefix missing", []string{token}, 401, "auth rejected: no bearer token"},
		{"other scheme", []string{"Basic " + token}, 401, "auth rejected: no bearer token"},
		{"Bearer without a token", []string{"Bearer "}, 401, "auth rejected: no bearer token"},
		{"two Authorization headers", []string{"Bearer " + token, "Bearer " + token}, 401, "auth rejected: no bearer token"},
		{"wrong token", []string{"Bearer " + wrong}, 401, "auth rejected: wrong token"},
		{"token prefix", []string{"Bearer " + token[:len(token)-1]}, 401, "auth rejected: wrong token"},
		{"token with extra text", []string{"Bearer " + token + "x"}, 401, "auth rejected: wrong token"},
		{"two spaces after the scheme", []string{"Bearer  " + token}, 401, "auth rejected: wrong token"},
		{"token in another case", []string{"Bearer " + strings.ToUpper(token)}, 401, "auth rejected: wrong token"},
		{"right token", []string{"Bearer " + token}, passed, ""},
		{"scheme in lower case", []string{"bearer " + token}, passed, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, buf := newMachineHandler(t, MachineAuth{WebhookToken: token}, newFakeNow())
			for _, path := range []string{"/webhooks/news-ingest", "/webhooks/ai-analysis"} {
				buf.Reset()
				rec := httptest.NewRecorder()
				h.ServeHTTP(rec, machineRequest(http.MethodPost, path, "192.0.2.1:1", http.Header{"Authorization": tc.auth}))
				switch {
				case tc.wantStatus == passed && !guardPassed(rec.Code):
					t.Errorf("POST %s status = %d, want the request through the guard", path, rec.Code)
				case tc.wantStatus != passed && rec.Code != tc.wantStatus:
					t.Errorf("POST %s status = %d, want %d", path, rec.Code, tc.wantStatus)
				}
				if tc.wantStatus == http.StatusUnauthorized && rec.Body.String() != `{"detail":"Unauthorized"}` {
					t.Errorf("body = %s, want Unauthorized", rec.Body)
				}
				if got := rec.Header().Get("WWW-Authenticate"); (tc.wantStatus == 401) != (got == "Bearer") {
					t.Errorf("WWW-Authenticate = %q on status %d", got, rec.Code)
				}
				logs := buf.String()
				if strings.Contains(logs, token) || strings.Contains(logs, wrong) || strings.Contains(logs, strings.ToUpper(token)) || strings.Contains(logs, token[:16]) {
					t.Errorf("a token appears in the logs:\n%s", logs)
				}
				if tc.wantMsg != "" {
					lines := linesWithMsg(logLines(t, buf), tc.wantMsg)
					if len(lines) != 1 || lines[0][logx.KeyClientIP] != "192.0.2.1" || lines[0]["level"] != "INFO" {
						t.Errorf("%q lines = %v, want one INFO line with client_ip", tc.wantMsg, lines)
					}
				}
			}
		})
	}
}

func TestInternalTokenIsNotTheWebhookToken(t *testing.T) {
	t.Parallel()
	internal, webhook := throwawayToken(t), throwawayToken(t)
	h, _ := newMachineHandler(t, MachineAuth{WebhookToken: webhook, InternalToken: internal}, newFakeNow())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, machineRequest(http.MethodPost, "/webhooks/news-ingest", "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + internal}}))
	if rec.Code != http.StatusUnauthorized {
		t.Errorf("webhook with INTERNAL_TOKEN = %d, want 401", rec.Code)
	}
	for _, rt := range []struct{ method, path string }{{http.MethodPost, "/internal/tick"}, {http.MethodGet, "/internal/stats"}} {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, machineRequest(rt.method, rt.path, "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + webhook}}))
		if rec.Code != http.StatusUnauthorized {
			t.Errorf("%s %s with WEBHOOK_TOKEN = %d, want 401", rt.method, rt.path, rec.Code)
		}
	}
}

// The guard's own chain for a group, exercised with a stand-in route.
func TestMachineGroupProtectsAnyRoute(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	mux := http.NewServeMux()
	var buf bytes.Buffer
	registerMachine(mux, logx.New(&buf, slog.LevelDebug), newMachineGuard("", newFakeNow().Now), machineGroup{
		token:       token,
		disabledMsg: "unused",
		routes: []machineRoute{{"GET /internal/probe", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNoContent)
		})}},
	})
	for auth, want := range map[string]int{"": 401, "Bearer " + token: 204} {
		rec := httptest.NewRecorder()
		r := machineRequest(http.MethodGet, "/internal/probe", "192.0.2.1:1", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		mux.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Errorf("status = %d, want %d", rec.Code, want)
		}
	}
}

func TestDroppedWebhooksAre404(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	for _, m := range []MachineAuth{{}, {WebhookToken: token, InternalToken: throwawayToken(t)}} {
		h, _ := newMachineHandler(t, m, newFakeNow())
		for _, path := range []string{"/webhooks/daily-brief", "/webhooks/themes", "/webhooks/market-snapshot", "/webhooks/sector-performance"} {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, machineRequest(http.MethodPost, path, "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + token}}))
			if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"Not Found"}` {
				t.Errorf("POST %s (token set: %v) = %d %s, want 404", path, m.WebhookToken != "", rec.Code, rec.Body)
			}
		}
	}
}

func TestWebhookWrongMethodIs405(t *testing.T) {
	t.Parallel()
	h, _ := newMachineHandler(t, MachineAuth{WebhookToken: throwawayToken(t)}, newFakeNow())
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, machineRequest(http.MethodGet, "/webhooks/news-ingest", "192.0.2.1:1", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "POST" {
		t.Errorf("GET = %d Allow %q, want 405 Allow POST", rec.Code, rec.Header().Get("Allow"))
	}
}

func TestWebhookRateLimit(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	clk := newFakeNow()
	h, buf := newMachineHandler(t, MachineAuth{WebhookToken: token}, clk)
	post := func(auth string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, machineRequest(http.MethodPost, "/webhooks/news-ingest", "192.0.2.1:1", http.Header{"Authorization": {auth}}))
		return rec
	}
	// Unauthenticated attempts count too: the limit runs before the token check.
	for i := range machineBurst {
		if rec := post("Bearer wrong"); rec.Code != http.StatusUnauthorized {
			t.Fatalf("request %d = %d, want 401", i+1, rec.Code)
		}
	}
	rec := post("Bearer " + token)
	if rec.Code != http.StatusTooManyRequests || rec.Body.String() != `{"detail":"Too Many Requests"}` || rec.Header().Get("Retry-After") != "1" {
		t.Errorf("request 11 = %d %s Retry-After %q, want 429 Too Many Requests, Retry-After 1", rec.Code, rec.Body, rec.Header().Get("Retry-After"))
	}
	if rec.Header().Get("Content-Type") != "application/json" {
		t.Errorf("429 Content-Type = %q", rec.Header().Get("Content-Type"))
	}
	lines := linesWithMsg(logLines(t, buf), "rate limited")
	if len(lines) != 1 || lines[0][logx.KeyClientIP] != "192.0.2.1" {
		t.Errorf("rate limited lines = %v, want one with client_ip", lines)
	}
	access := linesWithMsg(logLines(t, buf), "http request")
	if last := access[len(access)-1]; last[logx.KeyStatus] != float64(429) {
		t.Errorf("access line status = %v, want 429", last[logx.KeyStatus])
	}

	// The other webhook shares the IP's bucket.
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, machineRequest(http.MethodPost, "/webhooks/ai-analysis", "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + token}}))
	if rec.Code != http.StatusTooManyRequests {
		t.Errorf("other webhook from the same IP = %d, want 429", rec.Code)
	}

	clk.Advance(time.Second)
	if rec := post("Bearer " + token); !guardPassed(rec.Code) {
		t.Errorf("after 1 s = %d, want the request through", rec.Code)
	}
}

func TestPublicRoutesAreNeverRateLimited(t *testing.T) {
	t.Parallel()
	clk := newFakeNow()
	h, _ := newMachineHandler(t, MachineAuth{WebhookToken: throwawayToken(t)}, clk)
	for _, path := range []string{"/health", "/", "/news/", "/news/categories", "/daily-brief/", "/trends/", "/market/sectors", "/ready", "/no-such-path"} {
		for i := range 5 * machineBurst {
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, machineRequest(http.MethodGet, path, "192.0.2.1:1", nil))
			if rec.Code == http.StatusTooManyRequests {
				t.Fatalf("GET %s request %d = 429", path, i+1)
			}
		}
	}
}

func TestRateLimitBehindProxy(t *testing.T) {
	t.Parallel()
	clk := newFakeNow()
	token := throwawayToken(t)
	h, _ := newMachineHandler(t, MachineAuth{WebhookToken: token, TrustedProxyHeader: "X-Forwarded-For"}, clk)
	post := func(xff string) int {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, machineRequest(http.MethodPost, "/webhooks/news-ingest", "10.0.0.1:443", http.Header{
			"Authorization":   {"Bearer " + token},
			"X-Forwarded-For": {xff},
		}))
		return rec.Code
	}
	// Every request comes from the same proxy address; the clients behind it
	// get separate buckets, and a forged left-most entry does not buy a new one.
	for i := range machineBurst {
		if code := post(fmt.Sprintf("9.9.9.%d, 1.1.1.1", i)); !guardPassed(code) {
			t.Fatalf("client 1 request %d = %d, want it through", i+1, code)
		}
	}
	if code := post("9.9.9.99, 1.1.1.1"); code != http.StatusTooManyRequests {
		t.Errorf("client 1 with a new forged left-most entry = %d, want 429", code)
	}
	if code := post("2.2.2.2"); !guardPassed(code) {
		t.Errorf("client 2 behind the same proxy = %d, want its own bucket (through)", code)
	}
}

// Concurrent requests from one IP (run with -race): exactly the burst gets
// through, however the goroutines interleave.
func TestWebhookRateLimitConcurrent(t *testing.T) {
	t.Parallel()
	token := throwawayToken(t)
	h, _ := newMachineHandler(t, MachineAuth{WebhookToken: token}, newFakeNow())
	const n = 100
	codes := make(chan int, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, machineRequest(http.MethodPost, "/webhooks/news-ingest", "192.0.2.1:1", http.Header{"Authorization": {"Bearer " + token}}))
			codes <- rec.Code
		}()
	}
	wg.Wait()
	close(codes)
	got := map[int]int{}
	passed := 0
	for c := range codes {
		got[c]++
		if guardPassed(c) {
			passed++
		}
	}
	if passed != machineBurst || got[http.StatusTooManyRequests] != n-machineBurst {
		t.Errorf("status counts = %v, want %d through the guard and %d × 429", got, machineBurst, n-machineBurst)
	}
}
