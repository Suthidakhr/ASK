package domain

import (
	"fmt"
	"math"
	"time"
)

// IndexQuote and TickerQuote are the rows of the market snapshot widget
// (v1 schemas.py IndexItem, TickerItem).
type IndexQuote struct {
	Name      string
	Value     float64
	ChangePct float64
	Direction Direction
}

type TickerQuote struct {
	Symbol    string
	Price     float64
	ChangePct float64
	Direction Direction
}

type MarketSnapshot struct {
	Indices    []IndexQuote
	Tickers    []TickerQuote
	MarketOpen bool
	SnapshotAt time.Time
}

type SectorPerformance struct {
	SectorName   string
	ChangePct    float64
	Direction    Direction
	TopArticleID *string
	UpdatedAt    time.Time
}

// Validate refuses a snapshot the widgets must not show: a non-finite number
// (v1 _finite), a direction outside the union, or a direction that contradicts
// the sign of change_pct (project-context: green = positive, red = negative).
func (s MarketSnapshot) Validate() error {
	for i, q := range s.Indices {
		if err := checkQuote(q.Direction, q.ChangePct, q.Value); err != nil {
			return fmt.Errorf("market snapshot: indices[%d] %q: %w", i, q.Name, err)
		}
	}
	for i, q := range s.Tickers {
		if err := checkQuote(q.Direction, q.ChangePct, q.Price); err != nil {
			return fmt.Errorf("market snapshot: tickers[%d] %q: %w", i, q.Symbol, err)
		}
	}
	return nil
}

// Validate applies the snapshot's rules to one sector row; the database has
// the same rules as CHECK constraints (00005_create_market_tables.sql).
func (s SectorPerformance) Validate() error {
	if err := checkQuote(s.Direction, s.ChangePct, 0); err != nil {
		return fmt.Errorf("sector performance %q: %w", s.SectorName, err)
	}
	return nil
}

// checkQuote: neutral may carry any change (a small move shown grey);
// positive must not be below zero and negative not above it.
func checkQuote(d Direction, changePct, value float64) error {
	switch {
	case !finite(value):
		return fmt.Errorf("value %v is not finite", value)
	case !finite(changePct):
		return fmt.Errorf("change_pct %v is not finite", changePct)
	case !d.Valid():
		return fmt.Errorf("direction %q is not one of positive, negative, neutral", d)
	case d == DirectionPositive && changePct < 0, d == DirectionNegative && changePct > 0:
		return fmt.Errorf("direction %s contradicts change_pct %v", d, changePct)
	}
	return nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }
