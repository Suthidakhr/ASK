package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type newsCall struct {
	category domain.Category
	limit    int
}

type newsStub struct {
	mu     sync.Mutex
	calls  []newsCall
	items  []domain.NewsItem
	err    error
	getIDs []string
	item   domain.NewsItem
	cats   []domain.Category
}

func (s *newsStub) List(_ context.Context, category domain.Category, limit int) ([]domain.NewsItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, newsCall{category, limit})
	return s.items, s.err
}

func (s *newsStub) Get(_ context.Context, id string) (domain.NewsItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.getIDs = append(s.getIDs, id)
	return s.item, s.err
}

func (s *newsStub) Categories() []domain.Category { return s.cats }

func newsHandler(stub *newsStub) (http.Handler, *bytes.Buffer) {
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{Ready: &readyStub{}, News: stub}), &buf
}

func getNews(h http.Handler, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
	return rec
}

// Failure modes first: an empty feed is [] and null, never a missing key or null list (DW-33).
func TestListNewsEmptyFeed(t *testing.T) {
	t.Parallel()
	for _, items := range [][]domain.NewsItem{nil, {}} {
		h, _ := newsHandler(&newsStub{items: items})
		rec := getNews(h, "/news/")
		if rec.Code != http.StatusOK || rec.Body.String() != `{"items":[],"last_updated":null}` {
			t.Errorf("GET /news/ with %#v = %d %s", items, rec.Code, rec.Body.String())
		}
	}
}

func TestListNewsStoreFailureIs500(t *testing.T) {
	t.Parallel()
	h, logs := newsHandler(&newsStub{err: errors.New("db down")})
	rec := getNews(h, "/news/")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
		t.Errorf("GET /news/ = %d %s, want the generic 500", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"list news failed"`) || !strings.Contains(logs.String(), "db down") {
		t.Errorf("want one ERROR \"list news failed\" line with the cause:\n%s", logs.String())
	}
}

// A pending article (no analysis yet) still lists: ai_analysis null,
// stock_impacts [], featured false (FR-A03, NFR-R02).
func TestListNewsPendingItem(t *testing.T) {
	t.Parallel()
	published := time.Date(2026, 6, 21, 16, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	h, _ := newsHandler(&newsStub{items: []domain.NewsItem{{
		ID: "a", Headline: "h", Summary: "", SourceURL: "https://x.test/a", Content: "c",
		Category: domain.CategoryEnergy, PublishedAt: published, Source: "S",
	}}})
	rec := getNews(h, "/news/")
	want := `{"items":[{"id":"a","headline":"h","summary":"","source_url":"https://x.test/a","content":"c","category":"พลังงาน",` +
		`"published_at":"2026-06-21T09:00:00.000000Z","source":"S","ai_analysis":null,"stock_impacts":[],"featured":false}],` +
		`"last_updated":"2026-06-21T09:00:00.000000Z"}`
	if diff := cmp.Diff(want, rec.Body.String()); rec.Code != http.StatusOK || diff != "" {
		t.Errorf("GET /news/ = %d, body (-want +got):\n%s", rec.Code, diff)
	}
}

func TestListNewsLastUpdatedIsTheFirstItem(t *testing.T) {
	t.Parallel()
	first := time.Date(2026, 6, 22, 2, 0, 0, 0, time.UTC)
	h, _ := newsHandler(&newsStub{items: []domain.NewsItem{
		{ID: "b", Category: domain.CategoryEnergy, PublishedAt: first},
		{ID: "a", Category: domain.CategoryEnergy, PublishedAt: first.Add(-time.Hour)},
	}})
	body := getNews(h, "/news/").Body.String()
	if !strings.HasSuffix(body, `"last_updated":"2026-06-22T02:00:00.000000Z"}`) {
		t.Errorf("last_updated is not the first item's published_at: %s", body)
	}
}

func TestListNewsPassesValidParameters(t *testing.T) {
	t.Parallel()
	tests := []struct {
		target string
		want   newsCall
	}{
		{"/news/", newsCall{"", 20}},
		{"/news/?limit=1", newsCall{"", 1}},
		{"/news/?limit=50", newsCall{"", 50}},
		{"/news/?category=%E0%B8%9E%E0%B8%A5%E0%B8%B1%E0%B8%87%E0%B8%87%E0%B8%B2%E0%B8%99", newsCall{domain.CategoryEnergy, 20}},
		{"/news/?category=%E0%B8%95%E0%B8%A5%E0%B8%B2%E0%B8%94%E0%B9%82%E0%B8%A5%E0%B8%81&limit=3", newsCall{domain.CategoryGlobalMarkets, 3}},
		// Pydantic's lax integer forms (probed on v1's pydantic 2.9.2).
		{"/news/?limit=%2B5", newsCall{"", 5}},
		{"/news/?limit=+5", newsCall{"", 5}}, // '+' is a space in a query: " 5"
		{"/news/?limit=05", newsCall{"", 5}},
		{"/news/?limit=%205%20", newsCall{"", 5}},
		{"/news/?limit=5.0", newsCall{"", 5}},
		{"/news/?limit=5.00", newsCall{"", 5}},
		{"/news/?limit=1_0", newsCall{"", 10}},
		// Starlette: a repeated key uses its last value.
		{"/news/?limit=99&limit=2", newsCall{"", 2}},
		{"/news/?category=invalid&category=%E0%B8%9E%E0%B8%A5%E0%B8%B1%E0%B8%87%E0%B8%87%E0%B8%B2%E0%B8%99", newsCall{domain.CategoryEnergy, 20}},
		// Unknown parameters are ignored.
		{"/news/?page=2", newsCall{"", 20}},
	}
	for _, tc := range tests {
		stub := &newsStub{}
		h, _ := newsHandler(stub)
		rec := getNews(h, tc.target)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d %s", tc.target, rec.Code, rec.Body.String())
			continue
		}
		if diff := cmp.Diff([]newsCall{tc.want}, stub.calls, cmp.AllowUnexported(newsCall{})); diff != "" {
			t.Errorf("GET %s: List calls (-want +got):\n%s", tc.target, diff)
		}
	}
}

func TestListNewsValidationErrors(t *testing.T) {
	t.Parallel()
	tests := []struct {
		target   string
		wantBody string
	}{
		{"/news/?limit=0", `{"detail":[{"loc":["query","limit"],"msg":"Input should be greater than or equal to 1","type":"greater_than_equal"}]}`},
		{"/news/?limit=-3", `{"detail":[{"loc":["query","limit"],"msg":"Input should be greater than or equal to 1","type":"greater_than_equal"}]}`},
		{"/news/?limit=51", `{"detail":[{"loc":["query","limit"],"msg":"Input should be less than or equal to 50","type":"less_than_equal"}]}`},
		{"/news/?limit=99999999999999999999999", `{"detail":[{"loc":["query","limit"],"msg":"Input should be less than or equal to 50","type":"less_than_equal"}]}`},
		{"/news/?limit=abc", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		{"/news/?limit=", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		{"/news/?limit=5.5", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		// Malformed pairs are kept, as Starlette's parse_qsl does, not dropped (url.ParseQuery would answer 200).
		{"/news/?limit=%zz", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		{"/news/?limit=5;x", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		{"/news/?limit", `{"detail":[{"loc":["query","limit"],"msg":"Input should be a valid integer, unable to parse string as an integer","type":"int_parsing"}]}`},
		{"/news/?limit=" + strings.Repeat("1", 4301), `{"detail":[{"loc":["query","limit"],"msg":"Unable to parse input string as an integer, exceeded maximum size","type":"int_parsing_size"}]}`},
		{"/news/?category=", `{"detail":[{"loc":["query","category"],"msg":"Input should be 'ดอกเบี้ยโลก', 'พลังงาน', 'หุ้นไทย', 'เทคโนโลยี' or 'ตลาดโลก'","type":"literal_error"}]}`},
		{"/news/?category=energy", `{"detail":[{"loc":["query","category"],"msg":"Input should be 'ดอกเบี้ยโลก', 'พลังงาน', 'หุ้นไทย', 'เทคโนโลยี' or 'ตลาดโลก'","type":"literal_error"}]}`},
		// Both invalid: one 422 lists both, category first (declaration order in v1).
		{"/news/?limit=0&category=x", `{"detail":[{"loc":["query","category"],"msg":"Input should be 'ดอกเบี้ยโลก', 'พลังงาน', 'หุ้นไทย', 'เทคโนโลยี' or 'ตลาดโลก'","type":"literal_error"},` +
			`{"loc":["query","limit"],"msg":"Input should be greater than or equal to 1","type":"greater_than_equal"}]}`},
	}
	for _, tc := range tests {
		stub := &newsStub{}
		h, _ := newsHandler(stub)
		rec := getNews(h, tc.target)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("GET %s = %d, want 422", tc.target, rec.Code)
		}
		if diff := cmp.Diff(tc.wantBody, rec.Body.String()); diff != "" {
			t.Errorf("GET %s body (-want +got):\n%s", tc.target, diff)
		}
		if len(stub.calls) != 0 {
			t.Errorf("GET %s: List called %d times, want none on a 422", tc.target, len(stub.calls))
		}
	}
}

func TestParseLimit(t *testing.T) {
	t.Parallel()
	for raw, want := range map[string]string{
		"1": "", "50": "", "+5": "", "-0": "greater_than_equal", "\t5\n": "",
		"1__0": "int_parsing", "_1": "int_parsing", "1_": "int_parsing", "5.": "int_parsing",
		".0": "int_parsing", "0x5": "int_parsing", "1e1": "int_parsing", "+-5": "int_parsing",
		" 5 0": "int_parsing", "５": "int_parsing", "-99999999999999999999": "greater_than_equal",
		strings.Repeat("0", 4299) + "5": "", " " + strings.Repeat("0", 4300) + "5": "int_parsing_size",
	} {
		_, fe := parseLimit(raw)
		got := ""
		if fe != nil {
			got = fe.Type
		}
		if got != want {
			t.Errorf("parseLimit(%q) error type = %q, want %q", raw, got, want)
		}
	}
}

func TestStarletteQuery(t *testing.T) {
	t.Parallel()
	got := starletteQuery("a=1&&b&c=x;y&d=%zz&e=%E0%B8%9E+%2B&f=%FF&g=\xe9&a=2")
	want := map[string][]string{
		"a": {"1", "2"}, "b": {""}, "c": {"x;y"}, "d": {"%zz"},
		"e": {"พ +"}, "f": {"\uFFFD"}, "g": {"\u00e9"},
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("starletteQuery (-want +got):\n%s", diff)
	}
}

// Only GET (and the implicit HEAD) is routed; the slash-less /news is Story 2.3b.
func TestListNewsMethods(t *testing.T) {
	t.Parallel()
	h, _ := newsHandler(&newsStub{})
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/news/", nil))
	if rec.Code != http.StatusMethodNotAllowed || rec.Header().Get("Allow") != "GET, HEAD" {
		t.Errorf("POST /news/ = %d Allow %q, want 405 GET, HEAD", rec.Code, rec.Header().Get("Allow"))
	}
}

// DW-33: the category list goes through nonNil, so even an empty catalogue is [].
func TestNewsCategories(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		cats []domain.Category
		want string
	}{
		{nil, `{"categories":[]}`},
		{[]domain.Category{"ดอกเบี้ยโลก", "ตลาดโลก"}, `{"categories":["ดอกเบี้ยโลก","ตลาดโลก"]}`},
	} {
		stub := &newsStub{cats: tc.cats}
		h, _ := newsHandler(stub)
		rec := getNews(h, "/news/categories")
		if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
			t.Errorf("GET /news/categories = %d %s, want 200 %s", rec.Code, rec.Body.String(), tc.want)
		}
		// ServeMux prefers the literal route: "categories" is never looked up as an id.
		if len(stub.getIDs) != 0 || len(stub.calls) != 0 {
			t.Errorf("categories called the store: Get %q, List %v", stub.getIDs, stub.calls)
		}
	}
}

// A pending article by id: ai_analysis null, stock_impacts [] (FR-A03).
func TestGetNewsPendingItem(t *testing.T) {
	t.Parallel()
	published := time.Date(2026, 6, 21, 16, 0, 0, 0, time.FixedZone("ICT", 7*3600))
	stub := &newsStub{item: domain.NewsItem{
		ID: "ก-1", Headline: "h", SourceURL: "https://example.com/a", Content: "c",
		Category: domain.CategoryGlobalRates, PublishedAt: published, Source: "Bangkok Post",
	}}
	h, _ := newsHandler(stub)
	rec := getNews(h, "/news/%E0%B8%81-1")
	want := `{"id":"ก-1","headline":"h","summary":"","source_url":"https://example.com/a","content":"c","category":"ดอกเบี้ยโลก",` +
		`"published_at":"2026-06-21T09:00:00.000000Z","source":"Bangkok Post","ai_analysis":null,"stock_impacts":[],"featured":false}`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("GET /news/{id} = %d %s\nwant 200 %s", rec.Code, rec.Body.String(), want)
	}
	if diff := cmp.Diff([]string{"ก-1"}, stub.getIDs); diff != "" {
		t.Errorf("Get ids (-want +got, path value must be unescaped):\n%s", diff)
	}
}

func TestGetNewsNotFound(t *testing.T) {
	t.Parallel()
	h, logs := newsHandler(&newsStub{err: fmt.Errorf("service: get news: %w", domain.ErrNotFound)})
	rec := getNews(h, "/news/does-not-exist")
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"News not found"}` {
		t.Errorf("GET unknown id = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("a missing article is not a server error:\n%s", logs.String())
	}
}

func TestGetNewsStoreFailureIs500(t *testing.T) {
	t.Parallel()
	h, logs := newsHandler(&newsStub{err: errors.New("db down")})
	rec := getNews(h, "/news/news-001")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
		t.Errorf("GET /news/news-001 = %d %s, want the generic 500", rec.Code, rec.Body.String())
	}
	if !strings.Contains(logs.String(), `"msg":"get news failed"`) || !strings.Contains(logs.String(), "db down") {
		t.Errorf("want one ERROR \"get news failed\" line with the cause:\n%s", logs.String())
	}
}

// Ids no stored article can have are answered without a query (PostgreSQL would
// reject invalid UTF-8 or NUL with an error → 500); an escaped slash is v1's
// router 404 (Starlette routed the decoded path).
func TestGetNewsUnstorableIDs(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ path, want string }{
		{"/news/%FF", `{"detail":"News not found"}`},
		{"/news/a%00b", `{"detail":"News not found"}`},
		{"/news/a%2Fb", `{"detail":"Not Found"}`},
		{"/news/a/b", `{"detail":"Not Found"}`},
	} {
		stub := &newsStub{err: errors.New("must not be called")}
		h, _ := newsHandler(stub)
		rec := getNews(h, tc.path)
		if rec.Code != http.StatusNotFound || rec.Body.String() != tc.want {
			t.Errorf("GET %s = %d %s, want 404 %s", tc.path, rec.Code, rec.Body.String(), tc.want)
		}
		if len(stub.getIDs) != 0 {
			t.Errorf("GET %s queried the store with %q", tc.path, stub.getIDs)
		}
	}
}

// DW-40: a client that went away is not a server failure. The handler logs one
// INFO "request cancelled", writes no body, and the access line shows 499.
func TestCancelledRequestIs499(t *testing.T) {
	t.Parallel()
	for _, path := range []string{"/news/", "/news/news-001", "/ready", "/daily-brief/", "/trends/", "/trends/theme-fed-energy", "/market/snapshot", "/market/sectors"} {
		t.Run(path, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			h := NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
				Ready:  &readyStub{err: context.Canceled},
				News:   &newsStub{err: fmt.Errorf("store: list news: %w", context.Canceled)},
				Brief:  &briefStub{err: fmt.Errorf("store: daily brief: %w", context.Canceled)},
				Themes: &themesStub{err: fmt.Errorf("store: get theme: %w", context.Canceled)},
				Market: &marketStub{err: fmt.Errorf("store: market snapshot: %w", context.Canceled)},
			})
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, path, nil).WithContext(ctx))
			if rec.Code != statusClientClosedRequest || rec.Body.Len() != 0 {
				t.Errorf("status %d body %q, want 499 and no body", rec.Code, rec.Body.String())
			}
			entries := logLines(t, &buf)
			if got := linesWithMsg(entries, "request cancelled"); len(got) != 1 || got[0]["level"] != "INFO" || got[0]["err"] == nil {
				t.Errorf("want one INFO \"request cancelled\" line with err, got %v", got)
			}
			if access := linesWithMsg(entries, "http request"); len(access) != 1 || access[0]["status"] != float64(statusClientClosedRequest) {
				t.Errorf("access line %v, want status 499", access)
			}
			for _, e := range entries {
				if e["level"] == "ERROR" || e["level"] == "WARN" {
					t.Errorf("unexpected %s line: %v", e["level"], e)
				}
			}
		})
	}
}

// A failure while the client is still connected stays a 500, even if the cause
// is a context error of the handler's own (e.g. a deadline on a derived ctx).
func TestOwnDeadlineIsStill500(t *testing.T) {
	t.Parallel()
	h, logs := newsHandler(&newsStub{err: context.DeadlineExceeded})
	rec := getNews(h, "/news/news-001")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(logs.String(), `"msg":"get news failed"`) {
		t.Errorf("status %d, log:\n%s", rec.Code, logs.String())
	}
}
