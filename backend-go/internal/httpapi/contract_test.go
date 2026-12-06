package httpapi

// Structural parity harness (architecture "Parity testing", D-046 → D-073).
// A v2 response is compared with a v1 response recorded under a frozen clock
// (testdata/contract, see its README). Rules:
//
//	(a) identical key sets at every level
//	(b) identical JSON kinds per value — null vs [] fails; numbers compare numerically
//	(c) an RFC 3339 date-time in the fixture is a timestamp: v2 must write the pinned
//	    layout (domain.TimestampLayout) and the same instant
//	(d) a UUIDv4 in the fixture is a server-generated id: v2 must write a UUIDv4;
//	    once a replay has substituted it (subst), v2 must write exactly the id it
//	    generated earlier; every other string (seed ids included) must be equal
//	(e) arrays: same length, compared position by position (order matters)
//	(f) status and every other scalar exactly, including "detail"
//	(g) a 422 with a list "detail" (FastAPI request validation) is compared on loc only;
//	    v2 elements carry string msg/type and no key v1's element lacks
//
// Headers: content-type exactly, location resolved against the request URL, allow
// as a set of methods (v2's implicit HEAD next to GET is ignored). A header absent
// from the fixture must be absent from v2. Deviations from these rules are
// allowed only through caseExceptions, each with its reason.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

const (
	fixtureDir = "../../testdata/contract"
	// The recorder sent every request with Host: localhost:8000 (fixtures README).
	fixtureOrigin = "http://localhost:8000"
)

// recordingInstant is the frozen "now" the v1 fixtures were recorded at.
var recordingInstant = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

var (
	timestampRe = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})$`)
	pinnedRe    = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{6}Z$`)
	uuidV4Re    = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	hhmmRe      = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d$`)
	dayMonYear  = regexp.MustCompile(`^\d{2} (Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{4}$`)
)

// valueCheck replaces the exact comparison of one scalar; the JSON kind is still compared.
type valueCheck struct {
	why   string
	check func(want, got any) error
}

// pathRules is keyed by JSON path with array indices written [*], e.g. "$.items[*].id".
type pathRules map[string]valueCheck

func equalTo(v string) func(_, got any) error {
	return func(_, got any) error {
		if got != v {
			return fmt.Errorf("got %v, want %q", got, v)
		}
		return nil
	}
}

func matching(re *regexp.Regexp) func(_, got any) error {
	return func(_, got any) error {
		if s, ok := got.(string); !ok || !re.MatchString(s) {
			return fmt.Errorf("got %v, want a value matching %s", got, re)
		}
		return nil
	}
}

// caseExceptions lists every known, accepted difference from v1, per fixture case.
var caseExceptions = map[string]pathRules{
	"root": {
		"$.version": {why: "v2 reports its own version (Story 1.2 AC); v1 says 1.0.0", check: equalTo(apiVersion)},
	},
	"market-overview": {
		"$.last_updated":    {why: "D-142: v1 formatted naive server-local time (UTC under freezegun); v2 writes Bangkok HH:MM", check: matching(hhmmRe)},
		"$.ai_summary.date": {why: "D-142: v1 formatted the naive local date; compare by DD Mon YYYY", check: matching(dayMonYear)},
	},
}

type fixture struct {
	Case    string `json:"case"`
	Request struct {
		Method string          `json:"method"`
		Path   string          `json:"path"`
		Body   json.RawMessage `json:"body"`
	} `json:"request"`
	Response struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body"`
	} `json:"response"`
}

func loadFixture(t testing.TB, name string) fixture {
	t.Helper()
	data, err := fs.ReadFile(os.DirFS(fixtureDir), name+".json") // fs paths cannot escape fixtureDir
	if err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	var fx fixture
	if err := dec.Decode(&fx); err != nil {
		t.Fatalf("fixture %s: %v", name, err)
	}
	if fx.Case != name {
		t.Fatalf("fixture file %s.json has case %q", name, fx.Case)
	}
	return fx
}

type recorded struct {
	requestURL string
	subst      map[string]string // v1 id → v2 id, as replayed
	status     int
	header     http.Header
	body       []byte
}

// replay sends the fixture's request to h. subst replaces text in the request path
// and body — later fixtures embed the id v1 generated earlier (fixtures README),
// which a replay must swap for the id v2 generated.
func replay(t testing.TB, h http.Handler, fx fixture, subst map[string]string) recorded {
	t.Helper()
	path, body := fx.Request.Path, []byte(fx.Request.Body)
	for from, to := range subst {
		path = strings.ReplaceAll(path, from, to)
		body = bytes.ReplaceAll(body, []byte(from), []byte(to))
	}
	var rdr io.Reader
	if len(body) > 0 && string(body) != "null" {
		rdr = bytes.NewReader(body)
	}
	target := fixtureOrigin + path
	req := httptest.NewRequest(fx.Request.Method, target, rdr)
	if rdr != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return recorded{requestURL: target, subst: subst, status: rec.Code, header: rec.Header(), body: rec.Body.Bytes()}
}

// assertParity replays the fixture and compares; it returns v2's response so a
// caller can read an id v2 generated (the ingest block).
func assertParity(t *testing.T, h http.Handler, name string, subst map[string]string) recorded {
	t.Helper()
	fx := loadFixture(t, name)
	got := replay(t, h, fx, subst)
	if mismatches := compareResponse(fx, got, caseExceptions[name]); len(mismatches) > 0 {
		t.Errorf("%s: v2 differs from v1 (%s %s):\n  %s", name, fx.Request.Method, fx.Request.Path, strings.Join(mismatches, "\n  "))
	}
	return got
}

func compareResponse(fx fixture, got recorded, rules pathRules) []string {
	var out []string
	if got.status != fx.Response.Status {
		out = append(out, fmt.Sprintf("status: got %d, v1 %d", got.status, fx.Response.Status))
	}
	out = append(out, compareHeaders(fx.Response.Headers, got)...)
	return append(out, compareBodies(fx.Response.Status, fx.Response.Body, got.body, rules, got.subst)...)
}

func compareHeaders(want map[string]string, got recorded) []string {
	var out []string
	for _, name := range []string{"content-type", "location", "allow"} {
		w, inFixture := want[name]
		g := got.header.Get(name)
		if n := len(got.header.Values(name)); n > 1 {
			out = append(out, fmt.Sprintf("header %s: sent %d times", name, n))
			continue
		}
		switch {
		case !inFixture && g == "":
			continue
		case !inFixture:
			out = append(out, fmt.Sprintf("header %s: got %q, v1 sends none", name, g))
			continue
		case g == "":
			out = append(out, fmt.Sprintf("header %s: missing, v1 %q", name, w))
			continue
		}
		switch name {
		case "location":
			if resolved := resolveLocation(got.requestURL, g); resolved != w {
				out = append(out, fmt.Sprintf("header location: got %q (→ %q), v1 %q", g, resolved, w))
			}
		case "allow":
			if gs, ws := methodSet(g, w), methodSet(w, w); !slices.Equal(gs, ws) {
				out = append(out, fmt.Sprintf("header allow: got %q, v1 %q", g, w))
			}
		default:
			if g != w {
				out = append(out, fmt.Sprintf("header %s: got %q, v1 %q", name, g, w))
			}
		}
	}
	return out
}

func resolveLocation(requestURL, loc string) string {
	base, err := url.Parse(requestURL)
	if err != nil {
		return loc
	}
	ref, err := url.Parse(loc)
	if err != nil {
		return loc
	}
	return base.ResolveReference(ref).String()
}

// methodSet drops HEAD when the reference (v1) value lacks it: ServeMux GET
// routes also answer HEAD, FastAPI's do not (accepted in Story 1.2).
func methodSet(allow, reference string) []string {
	refHasHead := false
	for m := range strings.SplitSeq(reference, ",") {
		refHasHead = refHasHead || strings.TrimSpace(m) == http.MethodHead
	}
	var set []string
	for m := range strings.SplitSeq(allow, ",") {
		m = strings.TrimSpace(m)
		if m == "" || (m == http.MethodHead && !refHasHead) {
			continue
		}
		set = append(set, m)
	}
	sort.Strings(set) // no Compact: a repeated method is a difference too
	return set
}

// subst maps a v1-generated id to the id v2 generated for the same entity: where the
// fixture has that id, v2 must have exactly the substitute, not just any UUIDv4
// (e.g. a duplicate must report the existing article, not a new id).
func compareBodies(status int, want, got []byte, rules pathRules, subst map[string]string) []string {
	wantEmpty := len(want) == 0 || string(want) == "null"
	switch {
	case wantEmpty && len(got) == 0:
		return nil
	case wantEmpty:
		return []string{fmt.Sprintf("body: got %q, v1 sends no body", got)}
	case len(got) == 0:
		return []string{"body: empty, v1 sends a JSON body"}
	}
	w, err := decodeJSON(want)
	if err != nil {
		return []string{"fixture body: " + err.Error()}
	}
	g, err := decodeJSON(got)
	if err != nil {
		return []string{"body is not JSON: " + err.Error()}
	}
	c := &comparer{rules: rules, subst: subst, used: map[string]bool{}}
	if status == http.StatusUnprocessableEntity && isValidationList(w) {
		c.validation(w, g)
	} else {
		c.value("$", "$", w, g)
	}
	// An exception that never matched a scalar (typo, container path, stale after a
	// fixture change) would silently relax nothing while looking like it does.
	for _, p := range sortedRuleKeys(rules) {
		if !c.used[p] && len(c.out) == 0 {
			c.fail(p, "exception never applied (%s)", rules[p].why)
		}
	}
	return c.out
}

func decodeJSON(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var v any
	if err := dec.Decode(&v); err != nil {
		return nil, err
	}
	// dec.More() would miss a stray "]" or "}" after the value; only EOF is clean.
	if _, err := dec.Token(); err != io.EOF {
		return nil, fmt.Errorf("trailing data after the JSON value")
	}
	return v, nil
}

func isValidationList(v any) bool {
	m, ok := v.(map[string]any)
	if !ok {
		return false
	}
	_, isList := m["detail"].([]any)
	return isList
}

type comparer struct {
	rules pathRules
	subst map[string]string
	used  map[string]bool
	out   []string
}

func sortedRuleKeys(r pathRules) []string {
	keys := make([]string, 0, len(r))
	for k := range r {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (c *comparer) fail(path, format string, args ...any) {
	c.out = append(c.out, path+": "+fmt.Sprintf(format, args...))
}

func kind(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case json.Number:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	case map[string]any:
		return "object"
	default:
		return fmt.Sprintf("%T", v)
	}
}

// value compares want (v1) and got (v2) at path; pattern is path with [*] indices.
func (c *comparer) value(path, pattern string, want, got any) {
	if kw, kg := kind(want), kind(got); kw != kg {
		c.fail(path, "JSON type %s, v1 has %s", kg, kw)
		return
	}
	switch w := want.(type) {
	case map[string]any:
		g := got.(map[string]any)
		for _, k := range sortedKeys(w) {
			if _, ok := g[k]; !ok {
				c.fail(path, "key %q missing (v1 has it)", k)
				continue
			}
			c.value(path+"."+k, pattern+"."+k, w[k], g[k])
		}
		for _, k := range sortedKeys(g) {
			if _, ok := w[k]; !ok {
				c.fail(path, "extra key %q (v1 has no such key)", k)
			}
		}
	case []any:
		g := got.([]any)
		if len(g) != len(w) {
			c.fail(path, "array length %d, v1 %d", len(g), len(w))
			return
		}
		for i := range w {
			c.value(fmt.Sprintf("%s[%d]", path, i), pattern+"[*]", w[i], g[i])
		}
	default:
		if rule, ok := c.rules[pattern]; ok {
			c.used[pattern] = true
			if err := rule.check(want, got); err != nil {
				c.fail(path, "%v (exception: %s)", err, rule.why)
			}
			return
		}
		c.scalar(path, want, got)
	}
}

func (c *comparer) scalar(path string, want, got any) {
	switch w := want.(type) {
	case string:
		g := got.(string)
		v2ID, substituted := c.subst[w]
		switch {
		case substituted:
			if g != v2ID {
				c.fail(path, "got %q, want %q (the id v2 generated for v1's %q)", g, v2ID, w)
			}
		case timestampRe.MatchString(w):
			if !pinnedRe.MatchString(g) {
				c.fail(path, "timestamp %q is not in the pinned layout %s", g, domain.TimestampLayout)
				return
			}
			wt, err1 := time.Parse(time.RFC3339, w)
			gt, err2 := time.Parse(time.RFC3339, g)
			if err1 != nil || err2 != nil || !wt.Equal(gt) {
				c.fail(path, "instant %s, v1 %s", g, w)
			}
		case uuidV4Re.MatchString(w):
			if !uuidV4Re.MatchString(g) {
				c.fail(path, "%q is not a UUIDv4 (v1 generated one)", g)
			}
		case g != w:
			c.fail(path, "got %q, v1 %q", g, w)
		}
	case json.Number:
		wf, err1 := strconv.ParseFloat(w.String(), 64)
		gf, err2 := strconv.ParseFloat(got.(json.Number).String(), 64)
		if err1 != nil || err2 != nil || wf != gf {
			c.fail(path, "got %s, v1 %s", got, w)
		}
	case bool:
		if got.(bool) != w {
			c.fail(path, "got %v, v1 %v", got, w)
		}
	}
}

// validation applies rule (g): same number of errors, same loc each; msg and type
// must be present as strings but their wording is not compared.
func (c *comparer) validation(want, got any) {
	g, ok := got.(map[string]any)
	if !ok {
		c.fail("$", "JSON type %s, v1 has object", kind(got))
		return
	}
	for _, k := range sortedKeys(g) {
		if k != "detail" {
			c.fail("$", "extra key %q (v1 has no such key)", k)
		}
	}
	wd := want.(map[string]any)["detail"].([]any)
	gd, ok := g["detail"].([]any)
	if !ok {
		c.fail("$.detail", "JSON type %s, v1 has array", kind(g["detail"]))
		return
	}
	if len(gd) != len(wd) {
		c.fail("$.detail", "%d validation errors, v1 %d", len(gd), len(wd))
		return
	}
	for i := range wd {
		path := fmt.Sprintf("$.detail[%d]", i)
		ge, ok := gd[i].(map[string]any)
		if !ok {
			c.fail(path, "JSON type %s, v1 has object", kind(gd[i]))
			continue
		}
		we, _ := wd[i].(map[string]any)
		for _, k := range sortedKeys(ge) {
			if _, inV1 := we[k]; !inV1 && k != "msg" && k != "type" {
				c.fail(path, "extra key %q (v1 has no such key)", k)
			}
		}
		c.value(path+".loc", "$.detail[*].loc", we["loc"], ge["loc"])
		for _, k := range []string{"msg", "type"} {
			if _, isString := ge[k].(string); !isString {
				c.fail(path, "%q must be a string, got %s", k, kind(ge[k]))
			}
		}
	}
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

// replayedNow are the fixtures whose routes exist and need no database; each
// later story moves its cases from fixtureOwners to here or to replayedWithDB.
// The news-list 422 cases are answered before any query, so they run here too.
var replayedNow = []string{
	"root", "health", "health-trailing-slash", "not-found-path", "method-not-allowed",
	"news-list-limit-0", "news-list-limit-51", "news-list-limit-abc",
	"news-list-category-empty", "news-list-category-invalid",
	"news-no-slash-redirect",
	"daily-brief-no-slash-redirect",
	"trends-no-slash-redirect",
	"market-overview", // legacy demo data: newTestHandler has it on, as SEED_DEMO_DATA=true does
	"market-ticker",
	"market-indices",
}

// replayedWithDB are replayed by TestContractParityWithDatabase
// (contract_integration_test.go, tag integration) against the seeded test
// database with clock.Fixed at the recording instant, in this order. The
// router-level cases run here too, so they are proven on the full stack (D-095).
// ingestBlock must stay last: its article goes through the real webhook, so no
// list case may see it. The fixture
// themes are inserted just before themesCase (no themes job until Epic 7), so
// trends-list-empty must come before it; likewise the fixture sectors just
// before sectorsCase (no market provider, D-052), after market-sectors-empty.
var replayedWithDB = slices.Concat([]string{
	"news-list-default",
	"news-list-category-interest-rates",
	"news-list-category-energy",
	"news-list-category-thai-stocks",
	"news-list-category-technology",
	"news-list-category-global-markets",
	"news-list-limit-1",
	"news-list-limit-0",
	"news-list-limit-51",
	"news-list-limit-abc",
	"news-list-category-empty",
	"news-list-category-invalid",
	"news-categories",
	"news-item-seed",
	"news-item-not-found",
	"news-no-slash-redirect",
	"not-found-path",
	"method-not-allowed",
	"daily-brief",
	"daily-brief-no-slash-redirect",
	"trends-no-slash-redirect",
	"trends-list-empty",
	themesCase,
	"trends-item-active",
	"trends-item-archived",
	"trends-item-unknown",
	"market-snapshot",
	"market-sectors-empty",
	"market-overview",
	"market-ticker",
	"market-indices",
	sectorsCase,
}, ingestBlock)

// ingestBlock is the webhook cases in v1 recording order. Story 3.2: the
// article is created through the real webhook, then read while its analysis
// is pending, then sent again (duplicate by URL), a seed article's content
// under a new URL (duplicate by content, news-001), and two invalid payloads.
// Story 3.3 (D-243): an analysis is attached to that article, the article is
// read with it, the analysis is replaced, then an unknown id (404) and a bad
// sentiment (422). Every case after the first swaps v1's event_id for the one
// v2 generated (rule d). The block sends 9 webhook POSTs from one client IP:
// inside the guard's burst of 10 with the frozen limiter clock, so a tenth
// webhook case needs a second client IP or a clock advance.
var ingestBlock = []string{
	ingestCreatedCase,
	"news-item-pending",
	"webhook-news-ingest-duplicate-url",
	"webhook-news-ingest-duplicate-content",
	"webhook-news-ingest-missing-field",
	"webhook-news-ingest-bad-url",
	"webhook-ai-analysis-attached",
	"news-item-attached",
	"webhook-ai-analysis-updated",
	"webhook-ai-analysis-not-found",
	"webhook-ai-analysis-bad-sentiment",
}

const ingestCreatedCase = "webhook-news-ingest-created"

// ingestBlockIsLast checks that nothing runs after the ingest block, whose
// article would change the list cases.
func ingestBlockIsLast() error {
	if len(replayedWithDB) < len(ingestBlock) || !slices.Equal(replayedWithDB[len(replayedWithDB)-len(ingestBlock):], ingestBlock) {
		return fmt.Errorf("the ingest block %v must be the last DB cases: its article would change the list cases", ingestBlock)
	}
	return nil
}

// themesCase is the first trends case recorded after v1 received the themes
// in themeInputs; the DB run inserts the same rows just before it.
const themesCase = "trends-list"

// themeInputs are the v1 POST /webhooks/themes requests whose bodies are the
// rows the DB run inserts (D-081); v2 has no such webhook (D-047).
var themeInputs = []string{"webhook-themes-active-created", "webhook-themes-archived-created"}

// sectorsCase is the case recorded after v1 received sectorInput; the DB run
// inserts the same rows just before it.
const sectorsCase = "market-sectors"

// sectorInput is the v1 POST /webhooks/sector-performance request whose body
// is the rows the DB run inserts; v2 has no such webhook (D-047).
const sectorInput = "webhook-sector-performance"

// fixtureOwners names, for every other fixture, the story that replays it.
var fixtureOwners = map[string]string{
	// v1-only webhooks (dropped in v2, D-047): their request bodies are the rows
	// the DB run inserts through a test-only store helper (D-081); never replayed.
	"webhook-themes-active-created":   "2.5 (input only: themeInputs)",
	"webhook-themes-archived-created": "2.5 (input only: themeInputs)",
	"webhook-sector-performance":      "2.6 (input only: sectorInput)",
}

func TestContractParity(t *testing.T) {
	t.Parallel()
	for _, name := range replayedNow {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := newTestHandler(t)
			assertParity(t, h, name, nil)
		})
	}
}

// Every recorded fixture is either replayed or owned by a later story, so a new
// fixture cannot be forgotten and a finished story cannot leave its cases unowned.
func TestContractFixtureInventory(t *testing.T) {
	t.Parallel()
	files, err := fs.Glob(os.DirFS(fixtureDir), "*.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no fixtures found")
	}
	onDisk := map[string]bool{}
	for _, f := range files {
		name := strings.TrimSuffix(f, ".json")
		onDisk[name] = true
		_, owned := fixtureOwners[name]
		replayed := slices.Contains(replayedNow, name) || slices.Contains(replayedWithDB, name)
		switch {
		case owned && replayed:
			t.Errorf("%s is both replayed now and owned by Story %s", name, fixtureOwners[name])
		case !owned && !replayed:
			t.Errorf("fixture %s is neither replayed nor assigned to a story", name)
		}
	}
	for name := range fixtureOwners {
		if !onDisk[name] {
			t.Errorf("fixtureOwners lists %s, which has no fixture file", name)
		}
	}
	// Also checked by the integration test itself; here so a reorder fails plain `go test`.
	if err := ingestBlockIsLast(); err != nil {
		t.Error(err)
	}
	if err := themesOrder(); err != nil {
		t.Error(err)
	}
	if err := sectorsOrder(); err != nil {
		t.Error(err)
	}
	if !onDisk[sectorInput] {
		t.Errorf("sectorInput %s has no fixture file", sectorInput)
	}
	for _, name := range themeInputs {
		if !onDisk[name] {
			t.Errorf("themeInputs lists %s, which has no fixture file", name)
		}
	}
	for _, name := range slices.Concat(replayedNow, replayedWithDB) {
		if !onDisk[name] {
			t.Errorf("replayedNow/replayedWithDB lists %s, which has no fixture file", name)
		}
	}
	for name := range caseExceptions {
		if !onDisk[name] {
			t.Errorf("caseExceptions lists %s, which has no fixture file", name)
		}
	}
}

// themesOrder checks that the empty-list case runs before the fixture themes are
// inserted (at themesCase) and every other trends case after.
func themesOrder() error {
	at := slices.Index(replayedWithDB, themesCase)
	if at < 0 {
		return fmt.Errorf("%s is not a DB case", themesCase)
	}
	for i, name := range replayedWithDB {
		if !strings.HasPrefix(name, "trends-") || name == "trends-no-slash-redirect" {
			continue
		}
		empty := name == "trends-list-empty"
		if empty && i > at {
			return fmt.Errorf("%s must run before %s, where the fixture themes are inserted", name, themesCase)
		}
		if !empty && i < at {
			return fmt.Errorf("%s must run at or after %s: it needs the fixture themes", name, themesCase)
		}
	}
	return nil
}

// sectorsOrder checks that the empty sector list is replayed before the fixture
// sectors are inserted (at sectorsCase), as v1 recorded it.
func sectorsOrder() error {
	empty, at := slices.Index(replayedWithDB, "market-sectors-empty"), slices.Index(replayedWithDB, sectorsCase)
	if empty < 0 || at < 0 || empty > at {
		return fmt.Errorf("market-sectors-empty (at %d) must be a DB case before %s (at %d), where the fixture sectors are inserted", empty, sectorsCase, at)
	}
	return nil
}
