package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// Self-tests of the parity comparator: each rule must pass what v1 parity allows
// and fail what it forbids, or a green parity test would prove nothing.
func TestCompareBodiesRules(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		status   int
		want     string // v1 (fixture)
		got      string // v2
		rules    pathRules
		wantFail string // substring of the first mismatch; "" means must pass
	}{
		// (a) key sets
		{name: "identical object", want: `{"a":1,"b":"x"}`, got: `{"b":"x","a":1}`},
		{name: "missing key fails", want: `{"a":1,"b":"x"}`, got: `{"a":1}`, wantFail: `$: key "b" missing`},
		{name: "extra key fails", want: `{"a":1}`, got: `{"a":1,"c":null}`, wantFail: `$: extra key "c"`},
		{name: "nested missing key fails", want: `{"items":[{"id":"news-001","ai_analysis":null}]}`, got: `{"items":[{"id":"news-001"}]}`, wantFail: `$.items[0]: key "ai_analysis" missing`},
		// (b) JSON kinds
		{name: "null vs [] fails", want: `{"stock_impacts":[]}`, got: `{"stock_impacts":null}`, wantFail: "$.stock_impacts: JSON type null, v1 has array"},
		{name: "[] vs null fails", want: `{"ai_analysis":null}`, got: `{"ai_analysis":[]}`, wantFail: "$.ai_analysis: JSON type array, v1 has null"},
		{name: "number vs string fails", want: `{"article_count":2}`, got: `{"article_count":"2"}`, wantFail: "JSON type string, v1 has number"},
		{name: "bool vs string fails", want: `{"featured":false}`, got: `{"featured":"false"}`, wantFail: "JSON type string, v1 has boolean"},
		{name: "38947.0 equals 38947", want: `{"value":38947.0,"change_pct":0.0}`, got: `{"value":38947,"change_pct":0}`},
		{name: "different number fails", want: `{"value":1384.52}`, got: `{"value":1384.5}`, wantFail: "$.value: got 1384.5, v1 1384.52"},
		{name: "top-level array", want: `[]`, got: `[]`},
		{name: "top-level null vs []", want: `[]`, got: `null`, wantFail: "$: JSON type null, v1 has array"},
		// (c) timestamps
		{name: "same instant, different string formats passes", want: `{"published_at":"2026-06-21T16:00:00+07:00"}`, got: `{"published_at":"2026-06-21T09:00:00.000000Z"}`},
		{name: "same instant, v1 Z without fraction passes", want: `{"t":"2026-06-21T21:00:00Z"}`, got: `{"t":"2026-06-21T21:00:00.000000Z"}`},
		{name: "different instant fails", want: `{"published_at":"2026-06-21T16:00:00+07:00"}`, got: `{"published_at":"2026-06-21T16:00:00.000000Z"}`, wantFail: "$.published_at: instant 2026-06-21T16:00:00.000000Z, v1 2026-06-21T16:00:00+07:00"},
		{name: "one microsecond off fails", want: `{"t":"2026-06-22T03:00:00Z"}`, got: `{"t":"2026-06-22T03:00:00.000001Z"}`, wantFail: "instant"},
		{name: "v2 timestamp outside the pinned layout fails", want: `{"t":"2026-06-21T21:00:00Z"}`, got: `{"t":"2026-06-21T21:00:00Z"}`, wantFail: "not in the pinned layout"},
		{name: "v2 offset timestamp fails even at the same instant", want: `{"t":"2026-06-21T16:00:00+07:00"}`, got: `{"t":"2026-06-21T16:00:00+07:00"}`, wantFail: "not in the pinned layout"},
		{name: "date-only string compared exactly", want: `{"brief_date":"2026-06-22"}`, got: `{"brief_date":"2026-06-21"}`, wantFail: `got "2026-06-21", v1 "2026-06-22"`},
		// (d) ids
		{name: "seed id compared exactly", want: `{"id":"news-001"}`, got: `{"id":"news-002"}`, wantFail: `$.id: got "news-002", v1 "news-001"`},
		{name: "generated UUIDv4 compared by format", want: `{"event_id":"8d20ea6f-95b3-4d2c-9fed-8e47a9053cb6"}`, got: `{"event_id":"0b6f3c1e-4a8e-4d5f-9b8f-2f6c1d9e7a10"}`},
		{name: "generated id that is not a UUIDv4 fails", want: `{"event_id":"8d20ea6f-95b3-4d2c-9fed-8e47a9053cb6"}`, got: `{"event_id":"news-006"}`, wantFail: "is not a UUIDv4"},
		{name: "UUID with the wrong version fails", want: `{"id":"8d20ea6f-95b3-4d2c-9fed-8e47a9053cb6"}`, got: `{"id":"8d20ea6f-95b3-1d2c-9fed-8e47a9053cb6"}`, wantFail: "is not a UUIDv4"},
		// (e) order
		{name: "list order compared", want: `{"items":[{"id":"news-005"},{"id":"news-001"}]}`, got: `{"items":[{"id":"news-001"},{"id":"news-005"}]}`, wantFail: `$.items[0].id: got "news-001", v1 "news-005"`},
		{name: "list length compared", want: `{"categories":["a","b"]}`, got: `{"categories":["a"]}`, wantFail: "$.categories: array length 1, v1 2"},
		// (f) other scalars and detail
		{name: "detail compared exactly", status: 404, want: `{"detail":"News not found"}`, got: `{"detail":"News item not found"}`, wantFail: `$.detail: got "News item not found", v1 "News not found"`},
		{name: "Thai text compared exactly", want: `{"category":"พลังงาน"}`, got: `{"category":"พลังงาน"}`},
		// (g) 422 on loc only
		{
			name:   "422 compared on loc only",
			status: 422,
			want:   `{"detail":[{"type":"int_parsing","loc":["query","limit"],"msg":"Input should be a valid integer","input":"abc"}]}`,
			got:    `{"detail":[{"loc":["query","limit"],"msg":"different words","type":"x"}]}`,
		},
		{
			name:     "422 with a different loc fails",
			status:   422,
			want:     `{"detail":[{"type":"literal_error","loc":["query","category"],"msg":"…"}]}`,
			got:      `{"detail":[{"loc":["query","limit"],"msg":"m","type":"t"}]}`,
			wantFail: `$.detail[0].loc[1]: got "limit", v1 "category"`,
		},
		{
			name:     "422 with a different number of errors fails",
			status:   422,
			want:     `{"detail":[{"loc":["body","headline"],"msg":"m","type":"t"}]}`,
			got:      `{"detail":[]}`,
			wantFail: "$.detail: 0 validation errors, v1 1",
		},
		{
			name:     "422 element without msg fails",
			status:   422,
			want:     `{"detail":[{"loc":["body","headline"],"msg":"m","type":"t"}]}`,
			got:      `{"detail":[{"loc":["body","headline"],"type":"t"}]}`,
			wantFail: `$.detail[0]: "msg" must be a string`,
		},
		{
			name:     "422 element with a key v1 lacks fails",
			status:   422,
			want:     `{"detail":[{"type":"missing","loc":["body","headline"],"msg":"Field required","input":{}}]}`,
			got:      `{"detail":[{"loc":["body","headline"],"msg":"m","type":"t","trace":"x"}]}`,
			wantFail: `$.detail[0]: extra key "trace"`,
		},
		{
			name:     "business 422 with a string detail is compared exactly",
			status:   422,
			want:     `{"detail":"too many sectors"}`,
			got:      `{"detail":"other"}`,
			wantFail: `$.detail: got "other"`,
		},
		// exceptions
		{
			name:  "exception replaces the value comparison",
			want:  `{"version":"1.0.0"}`,
			got:   `{"version":"2.0.0"}`,
			rules: caseExceptions["root"],
		},
		{
			name:     "exception still checks its own rule",
			want:     `{"version":"1.0.0"}`,
			got:      `{"version":"1.0.0"}`,
			rules:    caseExceptions["root"],
			wantFail: "exception: v2 reports its own version",
		},
		{
			name:  "format exceptions (market overview)",
			want:  `{"last_updated":"03:00","ai_summary":{"date":"22 Jun 2026"}}`,
			got:   `{"last_updated":"10:00","ai_summary":{"date":"22 Jun 2026"}}`,
			rules: caseExceptions["market-overview"],
		},
		{
			name:     "format exception rejects a wrong format",
			want:     `{"last_updated":"03:00","ai_summary":{"date":"22 Jun 2026"}}`,
			got:      `{"last_updated":"10:00:00","ai_summary":{"date":"2026-06-22"}}`,
			rules:    caseExceptions["market-overview"],
			wantFail: "$.ai_summary.date",
		},
		{
			name:     "exception does not relax the JSON kind",
			want:     `{"last_updated":"03:00"}`,
			got:      `{"last_updated":null}`,
			rules:    caseExceptions["market-overview"],
			wantFail: "JSON type null, v1 has string",
		},
		// bodies
		{name: "no body on both sides", want: `null`, got: ``},
		{name: "body where v1 has none fails", want: `null`, got: `{"detail":"x"}`, wantFail: "v1 sends no body"},
		{name: "empty body where v1 has JSON fails", want: `{"a":1}`, got: ``, wantFail: "body: empty"},
		{name: "invalid JSON fails", want: `{"a":1}`, got: `{"a":1}{}`, wantFail: "body is not JSON"},
		{name: "stray closing bracket fails", want: `{"a":1}`, got: `{"a":1}]`, wantFail: "body is not JSON"},
		{
			name:     "exception that never matches fails",
			want:     `{"version":{"major":1}}`,
			got:      `{"version":{"major":1}}`,
			rules:    caseExceptions["root"],
			wantFail: "$.version: exception never applied",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status := tc.status
			if status == 0 {
				status = http.StatusOK
			}
			got := compareBodies(status, []byte(tc.want), []byte(tc.got), tc.rules, nil)
			if tc.wantFail == "" {
				if len(got) > 0 {
					t.Errorf("want pass, got mismatches:\n  %s", strings.Join(got, "\n  "))
				}
				return
			}
			if len(got) == 0 {
				t.Fatalf("want a mismatch containing %q, comparator passed", tc.wantFail)
			}
			if !strings.Contains(got[0], tc.wantFail) {
				t.Errorf("first mismatch %q, want it to contain %q (all: %v)", got[0], tc.wantFail, got)
			}
		})
	}
}

func TestCompareHeaders(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		want     map[string]string
		got      http.Header
		wantFail string
	}{
		{name: "content type equal", want: map[string]string{"content-type": "application/json"}, got: http.Header{"Content-Type": {"application/json"}}},
		{name: "content type differs", want: map[string]string{"content-type": "application/json"}, got: http.Header{"Content-Type": {"text/plain; charset=utf-8"}}, wantFail: "header content-type"},
		{name: "content type missing", want: map[string]string{"content-type": "application/json"}, got: http.Header{}, wantFail: "header content-type: missing"},
		{name: "header v1 does not send", want: map[string]string{}, got: http.Header{"Content-Type": {"text/html"}}, wantFail: "v1 sends none"},
		{name: "relative location resolves to v1's absolute one", want: map[string]string{"location": "http://localhost:8000/news/?category=x"}, got: http.Header{"Location": {"/news/?category=x"}}},
		{name: "absolute location", want: map[string]string{"location": "http://localhost:8000/health"}, got: http.Header{"Location": {"http://localhost:8000/health"}}},
		{name: "location lost the query", want: map[string]string{"location": "http://localhost:8000/news/?category=x"}, got: http.Header{"Location": {"/news/"}}, wantFail: "header location"},
		{name: "allow with v2's implicit HEAD", want: map[string]string{"allow": "GET"}, got: http.Header{"Allow": {"GET, HEAD"}}},
		{name: "allow differs", want: map[string]string{"allow": "GET"}, got: http.Header{"Allow": {"POST"}}, wantFail: "header allow"},
		{name: "allow with an extra method", want: map[string]string{"allow": "GET"}, got: http.Header{"Allow": {"GET, POST"}}, wantFail: "header allow"},
		{name: "allow with a repeated method", want: map[string]string{"allow": "GET"}, got: http.Header{"Allow": {"GET, GET"}}, wantFail: "header allow"},
		{name: "header sent twice", want: map[string]string{"content-type": "application/json"}, got: http.Header{"Content-Type": {"application/json", "text/html"}}, wantFail: "sent 2 times"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := compareHeaders(tc.want, recorded{requestURL: fixtureOrigin + "/news", header: tc.got})
			switch {
			case tc.wantFail == "" && len(got) > 0:
				t.Errorf("want pass, got %v", got)
			case tc.wantFail != "" && (len(got) == 0 || !strings.Contains(got[0], tc.wantFail)):
				t.Errorf("want a mismatch containing %q, got %v", tc.wantFail, got)
			}
		})
	}
}

// staticHandler answers every request with one fixed response, to show what the
// harness reports for a broken v2 handler.
func staticHandler(status int, header map[string]string, body string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		for k, v := range header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	})
}

func TestHarnessFailsOnBrokenHandlers(t *testing.T) {
	t.Parallel()
	pending := loadFixture(t, "news-item-pending")
	v1Body := string(pending.Response.Body)
	nullList := strings.Replace(v1Body, `"stock_impacts": []`, `"stock_impacts": null`, 1)
	if nullList == v1Body {
		t.Fatal("fixture layout changed: could not build the null-list body")
	}
	var dto NewsItemDTO
	if err := json.Unmarshal(pending.Response.Body, &dto); err != nil {
		t.Fatal(err)
	}
	pinned, err := json.Marshal(dto)
	if err != nil {
		t.Fatal(err)
	}
	jsonCT := map[string]string{"Content-Type": "application/json"}

	tests := []struct {
		name     string
		fixture  string
		handler  http.Handler
		wantFail string
	}{
		{"extra key", "health", staticHandler(200, jsonCT, `{"status":"healthy","uptime":1}`), `$: extra key "uptime"`},
		{"missing key", "root", staticHandler(200, jsonCT, `{"service":"ASK API","status":"ok"}`), `$: key "version" missing`},
		{"wrong status", "health", staticHandler(201, jsonCT, `{"status":"healthy"}`), "status: got 201, v1 200"},
		{"plain-text 404", "not-found-path", staticHandler(404, map[string]string{"Content-Type": "text/plain; charset=utf-8"}, "404 page not found\n"), "header content-type"},
		{"405 without Allow", "method-not-allowed", staticHandler(405, jsonCT, `{"detail":"Method Not Allowed"}`), "header allow: missing"},
		{"301 instead of 307", "health-trailing-slash", staticHandler(301, map[string]string{"Location": "/health"}, ""), "status: got 301, v1 307"},
		{"redirect with an HTML body", "health-trailing-slash", staticHandler(307, map[string]string{"Location": "/health"}, "<a>x</a>"), "v1 sends no body"},
		{"nil slice → null", "news-item-pending", staticHandler(200, jsonCT, nullList), "$.stock_impacts: JSON type null, v1 has array"},
		{"v1's own timestamp format", "news-item-pending", staticHandler(200, jsonCT, v1Body), "$.published_at: timestamp \"2026-06-21T16:00:00+07:00\" is not in the pinned layout"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx := loadFixture(t, tc.fixture)
			got := compareResponse(fx, replay(t, tc.handler, fx, nil), caseExceptions[tc.fixture])
			if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), tc.wantFail) {
				t.Errorf("want a mismatch containing %q, got %v", tc.wantFail, got)
			}
		})
	}

	// The same pending article through the DTO (pinned timestamps, [] lists) passes.
	fx := loadFixture(t, "news-item-pending")
	if got := compareResponse(fx, replay(t, staticHandler(200, jsonCT, string(pinned)), fx, nil), nil); len(got) > 0 {
		t.Errorf("DTO-encoded body should pass, got %v", got)
	}
}

func TestReplaySubstitutesGeneratedIDs(t *testing.T) {
	t.Parallel()
	const v1ID, v2ID = "8d20ea6f-95b3-4d2c-9fed-8e47a9053cb6", "0b6f3c1e-4a8e-4d5f-9b8f-2f6c1d9e7a10"
	var gotPath, gotBody string
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(r.Body)
		gotBody = buf.String()
		w.WriteHeader(http.StatusOK)
	})
	replay(t, h, loadFixture(t, "news-item-pending"), map[string]string{v1ID: v2ID})
	if gotPath != "/news/"+v2ID {
		t.Errorf("path = %q, want the v2 id", gotPath)
	}
	replay(t, h, loadFixture(t, "webhook-ai-analysis-attached"), map[string]string{v1ID: v2ID})
	if !strings.Contains(gotBody, v2ID) || strings.Contains(gotBody, v1ID) {
		t.Errorf("body = %q, want the v1 id replaced", gotBody)
	}
}

// Once a replay substitutes v1's generated id, v2 must answer with exactly the
// substitute: any other UUIDv4 (a new article instead of the duplicate, another
// article's id) is a real difference the format-only rule would let through.
func TestCompareSubstitutedIDsExactly(t *testing.T) {
	t.Parallel()
	const v1ID, v2ID, other = "8d20ea6f-95b3-4d2c-9fed-8e47a9053cb6", "0b6f3c1e-4a8e-4d5f-9b8f-2f6c1d9e7a10", "11111111-2222-4333-8444-555555555555"
	subst := map[string]string{v1ID: v2ID}
	jsonCT := map[string]string{"Content-Type": "application/json"}
	pending := loadFixture(t, "news-item-pending")
	pendingBody := func(id string) string {
		var dto NewsItemDTO
		if err := json.Unmarshal(pending.Response.Body, &dto); err != nil {
			t.Fatal(err)
		}
		dto.ID = id
		b, err := json.Marshal(dto)
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	tests := []struct {
		name, fixture, body, wantFail string
	}{
		{"duplicate reports the existing id", "webhook-news-ingest-duplicate-url", `{"event_id":"` + v2ID + `","status":"duplicate"}`, ""},
		{"duplicate with a fresh id fails", "webhook-news-ingest-duplicate-url", `{"event_id":"` + other + `","status":"duplicate"}`, `$.event_id: got "` + other + `"`},
		{"read-back of the created article", "news-item-pending", pendingBody(v2ID), ""},
		{"read-back with another article's id fails", "news-item-pending", pendingBody(other), `$.id: got "` + other + `"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx := loadFixture(t, tc.fixture)
			got := compareResponse(fx, replay(t, staticHandler(200, jsonCT, tc.body), fx, subst), nil)
			switch {
			case tc.wantFail == "" && len(got) > 0:
				t.Errorf("want pass, got %v", got)
			case tc.wantFail != "" && (len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), tc.wantFail)):
				t.Errorf("want a mismatch containing %q, got %v", tc.wantFail, got)
			}
		})
	}
}

// Each recorded v1 body, decoded strictly into its DTO and encoded again, must
// pass the comparator: proof that the DTOs have exactly v1's keys and kinds and
// that domain.Timestamp/Date round-trip v1's values (to the pinned layout).
func TestDTOsRoundTripV1Fixtures(t *testing.T) {
	t.Parallel()
	tests := []struct {
		fixture string
		target  func() any
	}{
		{"news-list-default", func() any { return &NewsListResponse{} }},
		{"news-list-limit-1", func() any { return &NewsListResponse{} }},
		{"news-list-category-energy", func() any { return &NewsListResponse{} }},
		{"news-categories", func() any { return &CategoriesResponse{} }},
		{"news-item-seed", func() any { return &NewsItemDTO{} }},
		{"news-item-pending", func() any { return &NewsItemDTO{} }},
		{"news-item-attached", func() any { return &NewsItemDTO{} }},
		{"daily-brief", func() any { return &DailyBriefDTO{} }},
		{"trends-list-empty", func() any { return &[]MarketThemeSummaryDTO{} }},
		{"trends-list", func() any { return &[]MarketThemeSummaryDTO{} }},
		{"trends-item-active", func() any { return &MarketThemeDTO{} }},
		{"market-snapshot", func() any { return &MarketSnapshotDTO{} }},
		{"market-sectors-empty", func() any { return &[]SectorPerformanceDTO{} }},
		{"market-sectors", func() any { return &[]SectorPerformanceDTO{} }},
		{"webhook-news-ingest-created", func() any { return &WebhookIngestResponse{} }},
		{"webhook-news-ingest-duplicate-content", func() any { return &WebhookIngestResponse{} }},
		{"webhook-ai-analysis-attached", func() any { return &AIAnalysisResponse{} }},
		{"webhook-ai-analysis-updated", func() any { return &AIAnalysisResponse{} }},
	}
	for _, tc := range tests {
		t.Run(tc.fixture, func(t *testing.T) {
			t.Parallel()
			fx := loadFixture(t, tc.fixture)
			dec := json.NewDecoder(bytes.NewReader(fx.Response.Body))
			dec.DisallowUnknownFields()
			v := tc.target()
			if err := dec.Decode(v); err != nil {
				t.Fatalf("decode into %T: %v", v, err)
			}
			encoded, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if got := compareBodies(fx.Response.Status, fx.Response.Body, encoded, caseExceptions[tc.fixture], nil); len(got) > 0 {
				t.Errorf("%T differs from v1:\n  %s", v, strings.Join(got, "\n  "))
			}
		})
	}
}
