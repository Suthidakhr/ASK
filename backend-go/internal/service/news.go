// Package service holds the rules shared by the HTTP handlers and the jobs.
// It sits between httpapi/pipeline and store (Controller → Service → Repository).
package service

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"uuid"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// NewsStore is what News needs from the database; *store.Store implements it.
// The ingest methods run inside the transaction WithTx hands out.
type NewsStore interface {
	ListNews(ctx context.Context, since time.Time, category domain.Category, limit int) ([]domain.NewsItem, error)
	GetNews(ctx context.Context, id string) (domain.NewsItem, error)

	WithTx(ctx context.Context, fn func(tx store.Tx) error) error
	NewsIDBySourceURL(ctx context.Context, tx store.Tx, url string) (string, error)
	NewsIDByContentHash(ctx context.Context, tx store.Tx, hash string) (string, error)
	InsertNews(ctx context.Context, tx store.Tx, id string, a domain.NewArticle, hash string, createdAt time.Time) (bool, error)
	LockNewsForAnalysis(ctx context.Context, tx store.Tx, id string) (hasAnalysis bool, err error)
	UpsertWebhookAnalysis(ctx context.Context, tx store.Tx, newsID string, a domain.AIAnalysis, now time.Time) error
}

type News struct {
	store         NewsStore
	clock         clock.Clock
	retentionDays int
	newID         func() string // a field so same-package tests can fix the id
}

// NewNews: retentionDays is NEWS_RETENTION_DAYS, the window the feed shows (FR-N05).
func NewNews(s NewsStore, c clock.Clock, retentionDays int) *News {
	// v1 used uuid4; New() does not promise a version (D-188 note).
	return &News{store: s, clock: c, retentionDays: retentionDays, newID: func() string { return uuid.NewV4().String() }}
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

// Ingest stores a new article unless one with the same source_url or, failing
// that, the same normalised content hash exists (D-062 order); then it reports
// that article's id as a duplicate and changes nothing (v1 parity). Both the
// news-ingest webhook and the RSS job call it. An invalid article returns a
// *domain.ValidationError before any database call.
func (n *News) Ingest(ctx context.Context, in domain.NewArticle) (domain.IngestResult, error) {
	if ve := in.Validate(); ve != nil {
		return domain.IngestResult{}, ve
	}
	hash := domain.ContentHash(in.Content)
	now := n.clock.Now()
	id := n.newID()

	var res domain.IngestResult
	err := n.store.WithTx(ctx, func(tx store.Tx) error {
		found, err := n.findDuplicate(ctx, tx, in.SourceURL, hash)
		if err != nil || found.ID != "" {
			res = found
			return err
		}
		inserted, err := n.store.InsertNews(ctx, tx, id, in, hash, now)
		if err != nil {
			return err
		}
		if inserted {
			res = domain.IngestResult{ID: id, Status: domain.IngestCreated}
			return nil
		}
		// A concurrent ingest committed the same article after our lookups. Under
		// READ COMMITTED each new statement sees that committed row (D-226).
		found, err = n.findDuplicate(ctx, tx, in.SourceURL, hash)
		if err != nil {
			return err
		}
		if found.ID == "" {
			return fmt.Errorf("insert conflicted but no matching row: %w", domain.ErrConflict)
		}
		res = found
		return nil
	})
	if err != nil {
		return domain.IngestResult{}, fmt.Errorf("service: ingest: %w", err)
	}
	return res, nil
}

// findDuplicate looks up the URL, then the hash; a zero result means neither matched.
func (n *News) findDuplicate(ctx context.Context, tx store.Tx, url, hash string) (domain.IngestResult, error) {
	id, err := n.store.NewsIDBySourceURL(ctx, tx, url)
	if err == nil {
		return domain.IngestResult{ID: id, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.IngestResult{}, err
	}
	id, err = n.store.NewsIDByContentHash(ctx, tx, hash)
	if err == nil {
		return domain.IngestResult{ID: id, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedByContentHash}, nil
	}
	if !errors.Is(err, domain.ErrNotFound) {
		return domain.IngestResult{}, err
	}
	return domain.IngestResult{}, nil
}

// AttachAnalysis stores a as the analysis of article newsID, replacing any
// existing one (POST /webhooks/ai-analysis, D-237); the status says whether
// one existed. a.AnalysisAt is kept as given (D-096). An invalid analysis
// returns a *domain.ValidationError and an unknown article an error matching
// domain.ErrNotFound, both before anything is written. The article row is
// locked first, so concurrent first deliveries give exactly one "attached"
// (D-236, NFR-R01).
func (n *News) AttachAnalysis(ctx context.Context, newsID string, a domain.AIAnalysis) (domain.AttachStatus, error) {
	if ve := a.Validate(); ve != nil {
		return "", ve
	}
	// No stored id contains NUL, and PostgreSQL would refuse the parameter (D-240).
	if strings.IndexByte(newsID, 0) >= 0 {
		return "", fmt.Errorf("service: attach analysis: %w", domain.ErrNotFound)
	}
	now := n.clock.Now()

	var status domain.AttachStatus
	err := n.store.WithTx(ctx, func(tx store.Tx) error {
		had, err := n.store.LockNewsForAnalysis(ctx, tx, newsID)
		if err != nil {
			return err
		}
		if err := n.store.UpsertWebhookAnalysis(ctx, tx, newsID, a, now); err != nil {
			return err
		}
		status = domain.AttachAttached
		if had {
			status = domain.AttachUpdated
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("service: attach analysis: %w", err)
	}
	return status, nil
}
