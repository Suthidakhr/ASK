// Package service holds the rules shared by the HTTP handlers and the jobs.
// It sits between httpapi/pipeline and store (Controller → Service → Repository).
package service

import (
	"context"
	"fmt"
	"slices"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// NewsStore is what News needs from the database; *store.Store implements it.
type NewsStore interface {
	ListNews(ctx context.Context, since time.Time, category domain.Category, limit int) ([]domain.NewsItem, error)
	GetNews(ctx context.Context, id string) (domain.NewsItem, error)
}

type News struct {
	store         NewsStore
	clock         clock.Clock
	retentionDays int
}

// NewNews: retentionDays is NEWS_RETENTION_DAYS, the window the feed shows (FR-N05).
func NewNews(s NewsStore, c clock.Clock, retentionDays int) *News {
	return &News{store: s, clock: c, retentionDays: retentionDays}
}

// List returns the feed: articles published within the retention window,
// newest first, at most limit, only of category when it is not empty. The
// caller has validated category and limit.
func (n *News) List(ctx context.Context, category domain.Category, limit int) ([]domain.NewsItem, error) {
	// v1: datetime.now(timezone.utc) - timedelta(days=NEWS_RETENTION_DAYS) — a
	// fixed 24 h per day, not a calendar day.
	since := n.clock.Now().Add(-time.Duration(n.retentionDays) * 24 * time.Hour)
	items, err := n.store.ListNews(ctx, since, category, limit)
	if err != nil {
		return nil, fmt.Errorf("service: list news: %w", err)
	}
	return items, nil
}

// Get returns one article whatever its age (v1 get_by_id had no retention
// filter); an unknown id is an error matching domain.ErrNotFound.
func (n *News) Get(ctx context.Context, id string) (domain.NewsItem, error) {
	item, err := n.store.GetNews(ctx, id)
	if err != nil {
		return domain.NewsItem{}, fmt.Errorf("service: get news: %w", err)
	}
	return item, nil
}

// Categories returns the five categories sorted by code point, as v1's
// sorted(set) did (GET /news/categories); a new slice each call.
func (n *News) Categories() []domain.Category {
	cats := domain.Categories()
	slices.Sort(cats)
	return cats
}
