// Package market is the single home of the market-data provider (D-036).
// No provider is chosen yet — that is an owner decision about cost and data
// licence (D-052 ⏳ OWNER) — so only the interface and a "none" implementation
// exist, and no job or schedule calls them. The read endpoints serve whatever
// is stored (the dev demo seed only).
package market

import (
	"context"
	"errors"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// Provider fetches the data the market widgets show. An implementation must
// return values that pass domain Validate (finite numbers, direction not
// against the sign); the store refuses anything else.
type Provider interface {
	Name() string
	FetchSnapshot(ctx context.Context) (domain.MarketSnapshot, error)
	FetchSectors(ctx context.Context) ([]domain.SectorPerformance, error)
}

// ErrNoProvider is what the none provider answers to every fetch.
var ErrNoProvider = errors.New("market: no provider configured")

// None is the provider used until the owner chooses one: it fetches nothing
// and makes no network call.
func None() Provider { return none{} }

type none struct{}

func (none) Name() string { return "none" }

func (none) FetchSnapshot(context.Context) (domain.MarketSnapshot, error) {
	return domain.MarketSnapshot{}, ErrNoProvider
}

func (none) FetchSectors(context.Context) ([]domain.SectorPerformance, error) {
	return nil, ErrNoProvider
}
