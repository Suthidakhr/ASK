package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// MarketStore is what Market needs from the database; *store.Store implements it.
type MarketStore interface {
	MarketSnapshot(ctx context.Context) (domain.MarketSnapshot, error)
	ListSectorPerformance(ctx context.Context) ([]domain.SectorPerformance, error)
}

// Market serves what is stored for the market widgets. Nothing fetches market
// data: the provider is a stub until the owner chooses one (D-052).
type Market struct {
	store MarketStore
	clock clock.Clock
}

func NewMarket(s MarketStore, c clock.Clock) *Market {
	return &Market{store: s, clock: c}
}

// Snapshot returns the stored snapshot, or an error matching domain.ErrNotFound.
func (m *Market) Snapshot(ctx context.Context) (domain.MarketSnapshot, error) {
	snap, err := m.store.MarketSnapshot(ctx)
	if err != nil {
		return domain.MarketSnapshot{}, fmt.Errorf("service: market snapshot: %w", err)
	}
	return snap, nil
}

// Sectors returns the stored sector performance in its stored order.
func (m *Market) Sectors(ctx context.Context) ([]domain.SectorPerformance, error) {
	sectors, err := m.store.ListSectorPerformance(ctx)
	if err != nil {
		return nil, fmt.Errorf("service: list sectors: %w", err)
	}
	return sectors, nil
}

// BangkokNow is the current time in Asia/Bangkok, for the legacy overview's
// clock fields (v1 formatted naive local time; v2 pins Bangkok, D-142).
func (m *Market) BangkokNow() time.Time {
	return m.clock.Now().In(clock.Bangkok)
}
