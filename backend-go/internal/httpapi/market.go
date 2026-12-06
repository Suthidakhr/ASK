package httpapi

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// MarketReader is what the market routes need; *service.Market implements it.
type MarketReader interface {
	Snapshot(ctx context.Context) (domain.MarketSnapshot, error)
	Sectors(ctx context.Context) ([]domain.SectorPerformance, error)
	BangkokNow() time.Time
}

const (
	noMarketSnapshot = "No market snapshot available"
	noMarketOverview = "No market overview available"
	noTickerData     = "No ticker data available"
	noIndexData      = "No index data available"
)

// GET /market/snapshot (v1 routers/market.py get_market_snapshot): the stored
// snapshot, or 404 while there is none.
func handleMarketSnapshot(market MarketReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		snap, err := market.Snapshot(r.Context())
		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(w, r, http.StatusNotFound, noMarketSnapshot)
		case err != nil:
			writeServiceError(w, r, "get market snapshot failed", err)
		default:
			writeJSON(w, r, http.StatusOK, marketSnapshotDTO(snap))
		}
	}
}

// GET /market/sectors (v1 get_sectors): the stored sectors in order; [] when none.
func handleMarketSectors(market MarketReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		sectors, err := market.Sectors(r.Context())
		if err != nil {
			writeServiceError(w, r, "list sectors failed", err)
			return
		}
		writeJSON(w, r, http.StatusOK, sectorPerformanceDTOs(sectors))
	}
}

// The legacy endpoints (/market/overview, /ticker, /indices) answer v1's static
// mock_data.py values, embedded verbatim. They are demo data, so they are served
// only when the demo seed is on; otherwise 404, and the frontend's /stocks page
// hides its overview block (D-112 ⏳ OWNER default, D-025).
//
//go:embed legacy/*.json
var legacyFiles embed.FS

// The structs mirror v1's response models (schemas.py MarketOverview and its
// parts) in v1's key order; decoding with DisallowUnknownFields proves the
// embedded files have exactly that shape.
type legacyIndex struct {
	Name      string  `json:"name"`
	Symbol    string  `json:"symbol"`
	Price     float64 `json:"price"`
	Change    float64 `json:"change"`
	ChangePct float64 `json:"change_pct"`
	Market    string  `json:"market"`
}

type legacySector struct {
	Name      string  `json:"name"`
	ChangePct float64 `json:"change_pct"`
	Level     string  `json:"level"`
}

type legacyTrend struct {
	Rank        int    `json:"rank"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Sentiment   string `json:"sentiment"`
}

// Date is filled per request (the embedded file has no date).
type legacyAISummary struct {
	Date         string   `json:"date"`
	Overview     string   `json:"overview"`
	KeyPoints    []string `json:"key_points"`
	WatchSectors []string `json:"watch_sectors"`
	AvoidSectors []string `json:"avoid_sectors"`
	SetRangeLow  float64  `json:"set_range_low"`
	SetRangeHigh float64  `json:"set_range_high"`
}

// LastUpdated is filled per request (the embedded file has none). NewsCount is
// v1's len(NEWS_DATA), a constant 5, not a count of stored articles.
type legacyOverview struct {
	Indices     []legacyIndex   `json:"indices"`
	Sectors     []legacySector  `json:"sectors"`
	Trends      []legacyTrend   `json:"trends"`
	AISummary   legacyAISummary `json:"ai_summary"`
	LastUpdated string          `json:"last_updated"`
	NewsCount   int             `json:"news_count"`
}

type legacyTicker struct {
	Symbol    string  `json:"symbol"`
	Price     float64 `json:"price"`
	Change    float64 `json:"change"`
	ChangePct float64 `json:"change_pct"`
}

type legacyTickerResponse struct {
	Ticker []legacyTicker `json:"ticker"`
}

type legacyData struct {
	overview legacyOverview
	ticker   legacyTickerResponse
	indices  []legacyIndex
}

// mustLoadLegacy decodes the embedded files once, when the handler is built.
// They are compiled into the binary, so a failure is a build defect that every
// test run catches (like regexp.MustCompile), not a runtime condition.
func mustLoadLegacy() legacyData {
	var d legacyData
	for name, v := range map[string]any{"overview": &d.overview, "ticker": &d.ticker, "indices": &d.indices} {
		if err := decodeLegacy(name, v); err != nil {
			panic(err)
		}
	}
	return d
}

func decodeLegacy(name string, v any) error {
	b, err := legacyFiles.ReadFile("legacy/" + name + ".json")
	if err != nil {
		return fmt.Errorf("httpapi: legacy %s: %w", name, err)
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fmt.Errorf("httpapi: legacy %s: %w", name, err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return fmt.Errorf("httpapi: legacy %s: trailing data", name)
	}
	return nil
}

// GET /market/overview (v1 get_market_overview). v1 wrote naive server-local
// time; v2 writes Bangkok time, the users' clock (D-142, D-202).
func handleMarketOverview(market MarketReader, legacy *legacyData) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if legacy == nil {
			writeError(w, r, http.StatusNotFound, noMarketOverview)
			return
		}
		now := market.BangkokNow()
		o := legacy.overview // a copy; the shared slices are only read
		o.LastUpdated = now.Format("15:04")
		o.AISummary.Date = now.Format("02 Jan 2006")
		writeJSON(w, r, http.StatusOK, o)
	}
}

// GET /market/ticker (v1 get_ticker).
func handleMarketTicker(legacy *legacyData) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if legacy == nil {
			writeError(w, r, http.StatusNotFound, noTickerData)
			return
		}
		writeJSON(w, r, http.StatusOK, legacy.ticker)
	}
}

// GET /market/indices (v1 get_indices).
func handleMarketIndices(legacy *legacyData) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if legacy == nil {
			writeError(w, r, http.StatusNotFound, noIndexData)
			return
		}
		writeJSON(w, r, http.StatusOK, legacy.indices)
	}
}
