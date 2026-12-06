package store

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// snapshotPayload is the market_snapshot.payload jsonb. This file is the only
// code that writes or reads it; snapshot_at is a column of its own.
type snapshotPayload struct {
	Indices    *[]payloadIndex  `json:"indices"`
	Tickers    *[]payloadTicker `json:"tickers"`
	MarketOpen *bool            `json:"market_open"`
}

type payloadIndex struct {
	Name      string           `json:"name"`
	Value     float64          `json:"value"`
	ChangePct float64          `json:"change_pct"`
	Direction domain.Direction `json:"direction"`
}

type payloadTicker struct {
	Symbol    string           `json:"symbol"`
	Price     float64          `json:"price"`
	ChangePct float64          `json:"change_pct"`
	Direction domain.Direction `json:"direction"`
}

// The read side decodes every item key through a pointer so that a missing or
// null key is an error, not a zero served as a price (AC 3: never a made-up
// number). The write side above always writes every key.
type storedSnapshot struct {
	Indices    *[]*storedQuote `json:"indices"`
	Tickers    *[]*storedQuote `json:"tickers"`
	MarketOpen *bool           `json:"market_open"`
}

// storedQuote is an index ({name, value}) or a ticker ({symbol, price}) row;
// quote() checks that the row carries exactly its own pair of keys.
type storedQuote struct {
	Name      *string           `json:"name"`
	Symbol    *string           `json:"symbol"`
	Value     *float64          `json:"value"`
	Price     *float64          `json:"price"`
	ChangePct *float64          `json:"change_pct"`
	Direction *domain.Direction `json:"direction"`
}

func (q *storedQuote) quote(label, value string, isIndex bool) (string, float64, error) {
	if q == nil {
		return "", 0, errors.New("payload: null item")
	}
	nameKey, other := q.Name, q.Symbol
	num, otherNum := q.Value, q.Price
	if !isIndex {
		nameKey, other, num, otherNum = q.Symbol, q.Name, q.Price, q.Value
	}
	if nameKey == nil || num == nil || q.ChangePct == nil || q.Direction == nil || other != nil || otherNum != nil {
		return "", 0, fmt.Errorf("payload: an item needs exactly %s, %s, change_pct and direction", label, value)
	}
	return *nameKey, *num, nil
}

// MarketSnapshot returns the stored snapshot, or an error matching
// domain.ErrNotFound when there is none. A payload that does not decode or
// fails domain validation (non-finite number, unknown direction, direction
// against the sign) is an error, never served.
func (s *Store) MarketSnapshot(ctx context.Context) (domain.MarketSnapshot, error) {
	r, err := s.q.GetMarketSnapshot(ctx)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.MarketSnapshot{}, fmt.Errorf("store: market snapshot: %w", domain.ErrNotFound)
	}
	if err != nil {
		return domain.MarketSnapshot{}, fmt.Errorf("store: market snapshot: %w", err)
	}
	snap, err := decodeSnapshot(r.Payload)
	if err != nil {
		return domain.MarketSnapshot{}, fmt.Errorf("store: market snapshot: %w", err)
	}
	snap.SnapshotAt = r.SnapshotAt.Time.UTC()
	if err := snap.Validate(); err != nil {
		return domain.MarketSnapshot{}, fmt.Errorf("store: %w", err)
	}
	return snap, nil
}

func decodeSnapshot(payload []byte) (domain.MarketSnapshot, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.DisallowUnknownFields()
	var p storedSnapshot
	if err := dec.Decode(&p); err != nil {
		// A number beyond float64 (e.g. 1e400 in jsonb) fails here too.
		return domain.MarketSnapshot{}, fmt.Errorf("payload: %w", err)
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return domain.MarketSnapshot{}, errors.New("payload: trailing data")
	}
	if p.Indices == nil || p.Tickers == nil || p.MarketOpen == nil {
		return domain.MarketSnapshot{}, errors.New("payload: indices, tickers and market_open are required")
	}
	snap := domain.MarketSnapshot{
		Indices:    make([]domain.IndexQuote, 0, len(*p.Indices)),
		Tickers:    make([]domain.TickerQuote, 0, len(*p.Tickers)),
		MarketOpen: *p.MarketOpen,
	}
	for i, q := range *p.Indices {
		name, value, err := q.quote("name", "value", true)
		if err != nil {
			return domain.MarketSnapshot{}, fmt.Errorf("indices[%d]: %w", i, err)
		}
		snap.Indices = append(snap.Indices, domain.IndexQuote{Name: name, Value: value, ChangePct: *q.ChangePct, Direction: *q.Direction})
	}
	for i, q := range *p.Tickers {
		symbol, price, err := q.quote("symbol", "price", false)
		if err != nil {
			return domain.MarketSnapshot{}, fmt.Errorf("tickers[%d]: %w", i, err)
		}
		snap.Tickers = append(snap.Tickers, domain.TickerQuote{Symbol: symbol, Price: price, ChangePct: *q.ChangePct, Direction: *q.Direction})
	}
	return snap, nil
}

// encodeSnapshot validates first: encoding/json refuses NaN/Inf, but the
// direction rules must hold on the write path too.
func encodeSnapshot(snap domain.MarketSnapshot) (string, error) {
	if err := snap.Validate(); err != nil {
		return "", err
	}
	indices := make([]payloadIndex, 0, len(snap.Indices))
	for _, i := range snap.Indices {
		indices = append(indices, payloadIndex(i))
	}
	tickers := make([]payloadTicker, 0, len(snap.Tickers))
	for _, t := range snap.Tickers {
		tickers = append(tickers, payloadTicker(t))
	}
	open := snap.MarketOpen
	b, err := json.Marshal(snapshotPayload{Indices: &indices, Tickers: &tickers, MarketOpen: &open})
	if err != nil {
		return "", fmt.Errorf("payload: %w", err)
	}
	return string(b), nil
}

// ListSectorPerformance returns every stored sector in position order ([] when
// there are none). A row that fails domain validation is an error (the CHECKs
// make it unreachable, but the read path does not rely on them alone).
func (s *Store) ListSectorPerformance(ctx context.Context) ([]domain.SectorPerformance, error) {
	rows, err := s.q.ListSectorPerformance(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: list sector performance: %w", err)
	}
	out := make([]domain.SectorPerformance, 0, len(rows))
	for _, r := range rows {
		sp := domain.SectorPerformance{
			SectorName: r.SectorName,
			ChangePct:  r.ChangePct,
			Direction:  domain.Direction(r.Direction),
			UpdatedAt:  r.UpdatedAt.Time.UTC(),
		}
		if r.TopArticleID.Valid {
			id := r.TopArticleID.String
			sp.TopArticleID = &id
		}
		if err := sp.Validate(); err != nil {
			return nil, fmt.Errorf("store: %w", err)
		}
		out = append(out, sp)
	}
	return out, nil
}

// seedSnapshot writes v1's MARKET_SNAPSHOT_DATA (mock_data.py), verbatim, with
// snapshot_at = now − 5 min as v1 computed it at import (D-201).
func seedSnapshot(ctx context.Context, q *sqlc.Queries, now time.Time) error {
	payload, err := encodeSnapshot(demoSnapshot())
	if err != nil {
		return err
	}
	return q.UpsertSeedMarketSnapshot(ctx, sqlc.UpsertSeedMarketSnapshotParams{
		Payload:    payload,
		SnapshotAt: timestamptz(now.Add(-5 * time.Minute)),
	})
}

func demoSnapshot() domain.MarketSnapshot {
	const pos, neg = domain.DirectionPositive, domain.DirectionNegative
	return domain.MarketSnapshot{
		Indices: []domain.IndexQuote{
			{Name: "SET Index", Value: 1384.52, ChangePct: 0.60, Direction: pos},
			{Name: "S&P 500", Value: 5541.20, ChangePct: 0.44, Direction: pos},
			{Name: "Hang Seng", Value: 18472.30, ChangePct: 1.72, Direction: pos},
			{Name: "Nikkei 225", Value: 38947.00, ChangePct: -0.32, Direction: neg},
			{Name: "Gold Spot", Value: 2389.80, ChangePct: -0.51, Direction: neg},
			{Name: "USD/THB", Value: 36.42, ChangePct: -0.22, Direction: neg},
		},
		Tickers: []domain.TickerQuote{
			{Symbol: "SET", Price: 1384.52, ChangePct: 0.60, Direction: pos},
			{Symbol: "PTT", Price: 32.50, ChangePct: -0.76, Direction: neg},
			{Symbol: "AOT", Price: 64.75, ChangePct: 1.97, Direction: pos},
			{Symbol: "SCB", Price: 108.50, ChangePct: 1.88, Direction: pos},
			{Symbol: "CPALL", Price: 55.25, ChangePct: -0.90, Direction: neg},
			{Symbol: "MINT", Price: 29.75, ChangePct: 2.59, Direction: pos},
			{Symbol: "KBANK", Price: 143.00, ChangePct: 1.06, Direction: pos},
			{Symbol: "S&P500", Price: 5541.20, ChangePct: 0.44, Direction: pos},
			{Symbol: "GOLD", Price: 2389.80, ChangePct: -0.51, Direction: neg},
			{Symbol: "USD/THB", Price: 36.42, ChangePct: -0.22, Direction: neg},
		},
		MarketOpen: true,
	}
}
