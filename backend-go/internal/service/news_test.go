package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// fakeNewsStore serves the read tests; the embedded interface stands in for
// the ingest methods, which these tests never call.
type fakeNewsStore struct {
	NewsStore
	since    time.Time
	category domain.Category
	limit    int
	items    []domain.NewsItem
	err      error
	gotID    string
	item     domain.NewsItem
}

func (f *fakeNewsStore) ListNews(_ context.Context, since time.Time, category domain.Category, limit int) ([]domain.NewsItem, error) {
	f.since, f.category, f.limit = since, category, limit
	return f.items, f.err
}

func (f *fakeNewsStore) GetNews(_ context.Context, id string) (domain.NewsItem, error) {
	f.gotID = id
	return f.item, f.err
}

func TestListComputesTheRetentionCutoffFromTheClock(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	for _, days := range []int{1, 7, 30} {
		fs := &fakeNewsStore{items: []domain.NewsItem{{ID: "news-001"}}}
		items, err := NewNews(fs, clock.Fixed{T: now}, days).List(context.Background(), domain.CategoryEnergy, 3)
		if err != nil || len(items) != 1 {
			t.Fatalf("List() = %v, %v", items, err)
		}
		if want := now.Add(-time.Duration(days) * 24 * time.Hour); !fs.since.Equal(want) {
			t.Errorf("days=%d: since = %v, want %v", days, fs.since, want)
		}
		if fs.category != domain.CategoryEnergy || fs.limit != 3 {
			t.Errorf("store got category %q limit %d", fs.category, fs.limit)
		}
	}
}

func TestListWrapsStoreErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := NewNews(&fakeNewsStore{err: boom}, clock.Fixed{T: time.Now()}, 7).List(context.Background(), "", 20)
	if !errors.Is(err, boom) {
		t.Errorf("List() error = %v, want it to wrap the store error", err)
	}
}

// Get never applies the retention window, so the clock is not consulted; the
// store's not-found error still matches domain.ErrNotFound after wrapping.
func TestGetPassesTheIDAndKeepsNotFound(t *testing.T) {
	t.Parallel()
	fs := &fakeNewsStore{item: domain.NewsItem{ID: "news-001"}}
	item, err := NewNews(fs, nil, 7).Get(context.Background(), "news-001")
	if err != nil || item.ID != "news-001" || fs.gotID != "news-001" {
		t.Fatalf("Get() = %+v, %v (store got %q)", item, err, fs.gotID)
	}
	_, err = NewNews(&fakeNewsStore{err: fmt.Errorf("store: %w", domain.ErrNotFound)}, nil, 7).Get(context.Background(), "x")
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("Get() error = %v, want it to match domain.ErrNotFound", err)
	}
}

func TestCategoriesSortedByCodePoint(t *testing.T) {
	t.Parallel()
	n := NewNews(nil, nil, 7)
	got := n.Categories()
	// v1 fixture news-categories, in recorded order.
	want := []domain.Category{"ดอกเบี้ยโลก", "ตลาดโลก", "พลังงาน", "หุ้นไทย", "เทคโนโลยี"}
	if !slices.Equal(got, want) {
		t.Fatalf("Categories() = %q, want %q", got, want)
	}
	got[0] = "mutated"
	if n.Categories()[0] != want[0] || domain.Categories()[0] != domain.CategoryGlobalRates {
		t.Error("Categories() must return a fresh slice and leave the catalogue order alone")
	}
}
