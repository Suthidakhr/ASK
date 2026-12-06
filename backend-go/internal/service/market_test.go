package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

type fakeMarketStore struct {
	snap    domain.MarketSnapshot
	sectors []domain.SectorPerformance
	err     error
}

func (f *fakeMarketStore) MarketSnapshot(context.Context) (domain.MarketSnapshot, error) {
	return f.snap, f.err
}

func (f *fakeMarketStore) ListSectorPerformance(context.Context) ([]domain.SectorPerformance, error) {
	return f.sectors, f.err
}

func TestMarketPassesStoredDataThrough(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 6, 22, 2, 55, 0, 0, time.UTC)
	f := &fakeMarketStore{
		snap:    domain.MarketSnapshot{MarketOpen: true, SnapshotAt: at},
		sectors: []domain.SectorPerformance{{SectorName: "b"}, {SectorName: "a"}},
	}
	m := NewMarket(f, clock.Fixed{T: at})
	snap, err := m.Snapshot(context.Background())
	if err != nil || !snap.MarketOpen || !snap.SnapshotAt.Equal(at) {
		t.Errorf("Snapshot() = %+v, %v", snap, err)
	}
	sectors, err := m.Sectors(context.Background())
	if err != nil || len(sectors) != 2 || sectors[0].SectorName != "b" {
		t.Errorf("Sectors() = %+v, %v (stored order kept)", sectors, err)
	}
}

func TestMarketKeepsErrNotFound(t *testing.T) {
	t.Parallel()
	m := NewMarket(&fakeMarketStore{err: fmt.Errorf("store: %w", domain.ErrNotFound)}, clock.Fixed{})
	if _, err := m.Snapshot(context.Background()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Snapshot() error = %v, want ErrNotFound", err)
	}
	if _, err := m.Sectors(context.Background()); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Sectors() error = %v, want it wrapped", err)
	}
}

// DW-34(a): the legacy overview's clock is Bangkok time, whatever the host zone.
func TestMarketBangkokNow(t *testing.T) {
	t.Parallel()
	tests := []struct {
		now              time.Time
		wantHM, wantDate string
	}{
		{time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC), "10:00", "22 Jun 2026"},
		{time.Date(2026, 12, 31, 17, 30, 0, 0, time.UTC), "00:30", "01 Jan 2027"},
		{time.Date(2026, 6, 22, 16, 59, 0, 0, time.UTC), "23:59", "22 Jun 2026"},
	}
	for _, tc := range tests {
		got := NewMarket(nil, clock.Fixed{T: tc.now}).BangkokNow()
		if hm, d := got.Format("15:04"), got.Format("02 Jan 2006"); hm != tc.wantHM || d != tc.wantDate {
			t.Errorf("BangkokNow() at %s = %s, %s; want %s, %s", tc.now, hm, d, tc.wantHM, tc.wantDate)
		}
	}
}
