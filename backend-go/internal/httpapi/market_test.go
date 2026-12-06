package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// marketStub answers like service.Market; BangkokNow converts its fixed now.
type marketStub struct {
	snap    domain.MarketSnapshot
	sectors []domain.SectorPerformance
	err     error
	now     time.Time
}

func (s *marketStub) Snapshot(context.Context) (domain.MarketSnapshot, error) { return s.snap, s.err }

func (s *marketStub) Sectors(context.Context) ([]domain.SectorPerformance, error) {
	return s.sectors, s.err
}

func (s *marketStub) BangkokNow() time.Time { return s.now.In(clock.Bangkok) }

func marketHandler(stub *marketStub, legacy bool) (http.Handler, *bytes.Buffer) {
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{
		Ready: &readyStub{}, News: &newsStub{}, Brief: &briefStub{}, Themes: &themesStub{},
		Market: stub, LegacyMarket: legacy,
	}), &buf
}

// Failure modes first: no snapshot is the honest 404 (not an ERROR), and no
// sectors is [] (never null) for a nil and an empty list (DW-33).
func TestMarketSnapshotNotFound(t *testing.T) {
	t.Parallel()
	h, logs := marketHandler(&marketStub{err: fmt.Errorf("service: market snapshot: %w", domain.ErrNotFound)}, false)
	rec := getNews(h, "/market/snapshot")
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"No market snapshot available"}` {
		t.Errorf("GET /market/snapshot = %d %s, want 404 No market snapshot available", rec.Code, rec.Body.String())
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("a missing snapshot must not log an ERROR:\n%s", logs.String())
	}
}

func TestMarketSectorsEmpty(t *testing.T) {
	t.Parallel()
	for _, list := range [][]domain.SectorPerformance{nil, {}} {
		h, _ := marketHandler(&marketStub{sectors: list}, false)
		rec := getNews(h, "/market/sectors")
		if rec.Code != http.StatusOK || rec.Body.String() != `[]` {
			t.Errorf("GET /market/sectors with %#v = %d %s, want 200 []", list, rec.Code, rec.Body.String())
		}
	}
}

func TestMarketStoreFailureIs500(t *testing.T) {
	t.Parallel()
	for path, msg := range map[string]string{"/market/snapshot": "get market snapshot failed", "/market/sectors": "list sectors failed"} {
		h, logs := marketHandler(&marketStub{err: errors.New("db down")}, true)
		rec := getNews(h, path)
		if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
			t.Errorf("GET %s = %d %s, want the generic 500", path, rec.Code, rec.Body.String())
		}
		if got := linesWithMsg(logLines(t, logs), msg); len(got) != 1 || got[0]["level"] != "ERROR" || got[0]["err"] != "db down" {
			t.Errorf("GET %s: want one ERROR %q with the cause, got %v", path, msg, got)
		}
	}
}

// A snapshot with nil lists still encodes them as [] (DW-33); numbers keep
// their value, the time is the pinned UTC layout.
func TestMarketSnapshotBody(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 6, 22, 9, 55, 0, 1_500, time.FixedZone("ICT", 7*3600))
	tests := []struct {
		name string
		snap domain.MarketSnapshot
		want string
	}{
		{"nil lists", domain.MarketSnapshot{SnapshotAt: at},
			`{"indices":[],"tickers":[],"market_open":false,"snapshot_at":"2026-06-22T02:55:00.000001Z"}`},
		{"values", domain.MarketSnapshot{
			Indices:    []domain.IndexQuote{{Name: "SET Index", Value: 1384.52, ChangePct: 0.6, Direction: domain.DirectionPositive}},
			Tickers:    []domain.TickerQuote{{Symbol: "PTT", Price: 32.5, ChangePct: -0.76, Direction: domain.DirectionNegative}},
			MarketOpen: true, SnapshotAt: at,
		}, `{"indices":[{"name":"SET Index","value":1384.52,"change_pct":0.6,"direction":"positive"}],` +
			`"tickers":[{"symbol":"PTT","price":32.5,"change_pct":-0.76,"direction":"negative"}],` +
			`"market_open":true,"snapshot_at":"2026-06-22T02:55:00.000001Z"}`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h, _ := marketHandler(&marketStub{snap: tc.snap}, false)
			rec := getNews(h, "/market/snapshot")
			if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
				t.Errorf("GET /market/snapshot = %d\n got %s\nwant %s", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
}

func TestMarketSectorsBody(t *testing.T) {
	t.Parallel()
	top := "news-002"
	at := time.Date(2026, 6, 22, 2, 45, 0, 0, time.UTC)
	h, _ := marketHandler(&marketStub{sectors: []domain.SectorPerformance{
		{SectorName: "พลังงาน", ChangePct: 1.25, Direction: domain.DirectionPositive, TopArticleID: &top, UpdatedAt: at},
		{SectorName: "ธนาคาร", ChangePct: -0.4, Direction: domain.DirectionNegative, UpdatedAt: at},
	}}, false)
	rec := getNews(h, "/market/sectors")
	want := `[{"sector_name":"พลังงาน","change_pct":1.25,"direction":"positive","top_article_id":"news-002","updated_at":"2026-06-22T02:45:00.000000Z"},` +
		`{"sector_name":"ธนาคาร","change_pct":-0.4,"direction":"negative","top_article_id":null,"updated_at":"2026-06-22T02:45:00.000000Z"}]`
	if rec.Code != http.StatusOK || rec.Body.String() != want {
		t.Errorf("GET /market/sectors = %d\n got %s\nwant %s", rec.Code, rec.Body.String(), want)
	}
}

// D-112 ⏳ OWNER default: without the demo seed the legacy mock endpoints are
// 404, while the stored snapshot and sectors are still served.
func TestLegacyMarketOffIs404(t *testing.T) {
	t.Parallel()
	h, logs := marketHandler(&marketStub{now: recordingInstant, snap: domain.MarketSnapshot{SnapshotAt: recordingInstant}}, false)
	for path, want := range map[string]string{
		"/market/overview": `{"detail":"No market overview available"}`,
		"/market/ticker":   `{"detail":"No ticker data available"}`,
		"/market/indices":  `{"detail":"No index data available"}`,
	} {
		rec := getNews(h, path)
		if rec.Code != http.StatusNotFound || rec.Body.String() != want || rec.Header().Get("Content-Type") != "application/json" {
			t.Errorf("GET %s = %d %s, want 404 %s", path, rec.Code, rec.Body.String(), want)
		}
	}
	for _, path := range []string{"/market/snapshot", "/market/sectors"} {
		if rec := getNews(h, path); rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d with the legacy data off, want 200", path, rec.Code)
		}
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("unexpected ERROR:\n%s", logs.String())
	}
}

// DW-34(a): the overview's clock fields are Bangkok time from the clock — the
// recording instant 03:00Z is 10:00 in Bangkok — and every other value is v1's.
func TestLegacyOverviewClockFields(t *testing.T) {
	t.Parallel()
	tests := []struct {
		now              time.Time
		wantHM, wantDate string
	}{
		{recordingInstant, "10:00", "22 Jun 2026"},
		{time.Date(2026, 12, 31, 17, 5, 0, 0, time.UTC), "00:05", "01 Jan 2027"},
	}
	for _, tc := range tests {
		h, _ := marketHandler(&marketStub{now: tc.now}, true)
		rec := getNews(h, "/market/overview")
		var got struct {
			LastUpdated string `json:"last_updated"`
			NewsCount   int    `json:"news_count"`
			AISummary   struct {
				Date string `json:"date"`
			} `json:"ai_summary"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Code != http.StatusOK {
			t.Fatalf("GET /market/overview = %d %s (%v)", rec.Code, rec.Body.String(), err)
		}
		if got.LastUpdated != tc.wantHM || got.AISummary.Date != tc.wantDate || got.NewsCount != 5 {
			t.Errorf("at %s: last_updated %q, date %q, news_count %d; want %q, %q, 5", tc.now, got.LastUpdated, got.AISummary.Date, got.NewsCount, tc.wantHM, tc.wantDate)
		}
	}
	// A request never changes the embedded data another request sees.
	h, _ := marketHandler(&marketStub{now: recordingInstant}, true)
	if a, b := getNews(h, "/market/overview").Body.String(), getNews(h, "/market/overview").Body.String(); a != b {
		t.Errorf("two overview responses at one instant differ:\n%s\n%s", a, b)
	}
}

// The embedded files hold v1's values in v1's key order: each response equals
// the recorded fixture body token by token, so even FastAPI's key order is
// kept. Only the overview's last_updated differs: v1 recorded UTC "03:00",
// v2 writes Bangkok "10:00" at the same instant (D-142).
func TestLegacyBodiesMatchV1Order(t *testing.T) {
	t.Parallel()
	h, _ := marketHandler(&marketStub{now: recordingInstant}, true)
	for _, name := range []string{"market-overview", "market-ticker", "market-indices"} {
		fx := loadFixture(t, name)
		rec := getNews(h, fx.Request.Path)
		want := bytes.Replace(fx.Response.Body, []byte(`"last_updated": "03:00"`), []byte(`"last_updated": "10:00"`), 1)
		if name == "market-overview" && bytes.Equal(want, fx.Response.Body) {
			t.Fatal("market-overview fixture: last_updated \"03:00\" not found")
		}
		// v1 writes 2.0 / 143.0, Go 2 / 143: tokens compare numbers by value.
		if g, w := reencode(t, rec.Body.Bytes()), reencode(t, want); g != w {
			t.Errorf("%s: body differs from v1\n got %s\nwant %s", name, g, w)
		}
	}
}

// reencode keeps key order (json.Decoder tokens) but normalises number spelling.
func reencode(t *testing.T, b []byte) string {
	t.Helper()
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	var out strings.Builder
	for {
		tok, err := dec.Token()
		if err != nil {
			break
		}
		switch v := tok.(type) {
		case json.Delim:
			out.WriteString(v.String())
		case json.Number:
			f, _ := v.Float64()
			fmt.Fprintf(&out, "%v,", f)
		default:
			fmt.Fprintf(&out, "%q,", v)
		}
	}
	return out.String()
}
