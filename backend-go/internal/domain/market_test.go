package domain

import (
	"math"
	"strings"
	"testing"
)

func TestMarketSnapshotValidate(t *testing.T) {
	t.Parallel()
	ok := func() MarketSnapshot {
		return MarketSnapshot{
			Indices: []IndexQuote{{Name: "SET Index", Value: 1384.52, ChangePct: 0.6, Direction: DirectionPositive}},
			Tickers: []TickerQuote{{Symbol: "PTT", Price: 32.5, ChangePct: -0.76, Direction: DirectionNegative}},
		}
	}
	tests := []struct {
		name    string
		mutate  func(*MarketSnapshot)
		wantErr string
	}{
		{"valid", func(*MarketSnapshot) {}, ""},
		{"empty lists", func(s *MarketSnapshot) { s.Indices, s.Tickers = nil, nil }, ""},
		{"neutral with a positive change", func(s *MarketSnapshot) { s.Indices[0].Direction = DirectionNeutral }, ""},
		{"neutral with a negative change", func(s *MarketSnapshot) { s.Tickers[0].Direction = DirectionNeutral }, ""},
		{"positive at zero", func(s *MarketSnapshot) { s.Indices[0].ChangePct = 0 }, ""},
		{"negative at zero", func(s *MarketSnapshot) { s.Tickers[0].ChangePct = 0 }, ""},
		{"index value NaN", func(s *MarketSnapshot) { s.Indices[0].Value = math.NaN() }, `indices[0] "SET Index": value NaN is not finite`},
		{"index value +Inf", func(s *MarketSnapshot) { s.Indices[0].Value = math.Inf(1) }, "value +Inf is not finite"},
		{"index change -Inf", func(s *MarketSnapshot) { s.Indices[0].ChangePct = math.Inf(-1) }, "change_pct -Inf is not finite"},
		{"ticker price NaN", func(s *MarketSnapshot) { s.Tickers[0].Price = math.NaN() }, `tickers[0] "PTT": value NaN is not finite`},
		{"ticker change NaN", func(s *MarketSnapshot) { s.Tickers[0].ChangePct = math.NaN() }, "change_pct NaN is not finite"},
		{"unknown direction", func(s *MarketSnapshot) { s.Indices[0].Direction = "up" }, `direction "up" is not one of`},
		{"empty direction", func(s *MarketSnapshot) { s.Tickers[0].Direction = "" }, `direction "" is not one of`},
		{"positive with a fall", func(s *MarketSnapshot) { s.Indices[0].ChangePct = -0.01 }, "direction positive contradicts change_pct -0.01"},
		{"negative with a rise", func(s *MarketSnapshot) { s.Tickers[0].ChangePct = 0.01 }, "direction negative contradicts change_pct 0.01"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := ok()
			tc.mutate(&s)
			err := s.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}

func TestSectorPerformanceValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		s       SectorPerformance
		wantErr string
	}{
		{"positive", SectorPerformance{SectorName: "พลังงาน", ChangePct: 1.25, Direction: DirectionPositive}, ""},
		{"neutral zero", SectorPerformance{SectorName: "x", ChangePct: 0, Direction: DirectionNeutral}, ""},
		{"neutral small fall", SectorPerformance{SectorName: "x", ChangePct: -0.08, Direction: DirectionNeutral}, ""},
		{"NaN", SectorPerformance{SectorName: "x", ChangePct: math.NaN(), Direction: DirectionNeutral}, `sector performance "x": change_pct NaN is not finite`},
		{"+Inf", SectorPerformance{SectorName: "x", ChangePct: math.Inf(1), Direction: DirectionPositive}, "not finite"},
		{"bad direction", SectorPerformance{SectorName: "x", ChangePct: 1, Direction: "flat"}, `direction "flat"`},
		{"negative with a rise", SectorPerformance{SectorName: "x", ChangePct: 0.4, Direction: DirectionNegative}, "contradicts"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := tc.s.Validate()
			switch {
			case tc.wantErr == "" && err != nil:
				t.Errorf("Validate() = %v, want nil", err)
			case tc.wantErr != "" && (err == nil || !strings.Contains(err.Error(), tc.wantErr)):
				t.Errorf("Validate() = %v, want an error containing %q", err, tc.wantErr)
			}
		})
	}
}
