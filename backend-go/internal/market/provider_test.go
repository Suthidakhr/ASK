package market

import (
	"context"
	"errors"
	"testing"
)

func TestNoneFetchesNothing(t *testing.T) {
	t.Parallel()
	p := None()
	if p.Name() != "none" {
		t.Errorf("Name() = %q, want none", p.Name())
	}
	if _, err := p.FetchSnapshot(context.Background()); !errors.Is(err, ErrNoProvider) {
		t.Errorf("FetchSnapshot() error = %v, want ErrNoProvider", err)
	}
	if got, err := p.FetchSectors(context.Background()); got != nil || !errors.Is(err, ErrNoProvider) {
		t.Errorf("FetchSectors() = %v, %v; want nil, ErrNoProvider", got, err)
	}
}
