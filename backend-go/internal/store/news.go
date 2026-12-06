package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// stockImpactJSON is the storage shape of one news_items.stock_impacts element.
// It is the database format, not the API contract (that is httpapi's DTO).
type stockImpactJSON struct {
	Symbol    string  `json:"symbol"`
	Direction string  `json:"direction"`
	Reason    *string `json:"reason"`
}

// ListNews returns the articles published at or after since, newest first, at
// most limit of them, only those of category when it is not empty. One query:
// the analysis is joined in, never fetched per item.
func (s *Store) ListNews(ctx context.Context, since time.Time, category domain.Category, limit int) ([]domain.NewsItem, error) {
	if limit < 0 || limit > math.MaxInt32 {
		return nil, fmt.Errorf("store: list news: limit %d out of range", limit)
	}
	params := sqlc.ListNewsParams{
		Since:    timestamptz(since),
		MaxItems: int32(limit),
	}
	if category != "" {
		params.Category = pgtype.Text{String: string(category), Valid: true}
	}
	rows, err := s.q.ListNews(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("store: list news: %w", err)
	}
	items := make([]domain.NewsItem, 0, len(rows))
	for _, r := range rows {
		item, err := newsItemFromRow(r)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

// GetNews returns one article with its analysis (nil while pending), whatever
// its age, or an error matching domain.ErrNotFound when no article has that id.
func (s *Store) GetNews(ctx context.Context, id string) (domain.NewsItem, error) {
	r, err := s.q.GetNews(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.NewsItem{}, fmt.Errorf("store: get news %q: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return domain.NewsItem{}, fmt.Errorf("store: get news: %w", err)
	}
	// Both queries select the same columns, so the row types convert; a change to
	// one select list without the other stops this from compiling.
	return newsItemFromRow(sqlc.ListNewsRow(r))
}

func newsItemFromRow(r sqlc.ListNewsRow) (domain.NewsItem, error) {
	impacts, err := decodeStockImpacts(r.StockImpacts)
	if err != nil {
		return domain.NewsItem{}, fmt.Errorf("store: news %s: %w", r.ID, err)
	}
	item := domain.NewsItem{
		ID:           r.ID,
		Headline:     r.Headline,
		Summary:      r.Summary,
		SourceURL:    r.SourceUrl,
		Content:      r.Content,
		Category:     domain.Category(r.Category),
		PublishedAt:  r.PublishedAt.Time.UTC(),
		Source:       r.Source,
		StockImpacts: impacts,
		Featured:     r.Featured,
	}
	if r.HasAnalysis {
		item.AIAnalysis = &domain.AIAnalysis{
			Summary:         r.AnalysisSummary.String,
			AffectedSectors: r.AnalysisAffectedSectors,
			AffectedStocks:  r.AnalysisAffectedStocks,
			Sentiment:       domain.Sentiment(r.AnalysisSentiment.String),
			AnalysisAt:      r.AnalysisAt.Time.UTC(),
		}
	}
	return item, nil
}

func decodeStockImpacts(raw []byte) ([]domain.StockImpact, error) {
	var stored []stockImpactJSON
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode stock_impacts: %w", err)
	}
	impacts := make([]domain.StockImpact, 0, len(stored))
	for _, si := range stored {
		impacts = append(impacts, domain.StockImpact{Symbol: si.Symbol, Direction: domain.Direction(si.Direction), Reason: si.Reason})
	}
	return impacts, nil
}

func encodeStockImpacts(impacts []domain.StockImpact) ([]byte, error) {
	stored := make([]stockImpactJSON, 0, len(impacts))
	for _, si := range impacts {
		stored = append(stored, stockImpactJSON{Symbol: si.Symbol, Direction: string(si.Direction), Reason: si.Reason})
	}
	return json.Marshal(stored)
}

func timestamptz(t time.Time) pgtype.Timestamptz {
	return pgtype.Timestamptz{Time: t, Valid: true}
}

// NewsIDBySourceURL returns the id of the article stored under url, or an
// error matching domain.ErrNotFound. It runs inside tx (ingest dedupe).
func (s *Store) NewsIDBySourceURL(ctx context.Context, t Tx, url string) (string, error) {
	id, err := s.q.WithTx(t.conn()).NewsIDBySourceURL(ctx, url)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("store: news by source_url: %w", domain.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("store: news by source_url: %w", err)
	}
	return id, nil
}

// NewsIDByContentHash returns the id of the article whose content_hash is
// hash, or an error matching domain.ErrNotFound. It runs inside tx.
func (s *Store) NewsIDByContentHash(ctx context.Context, t Tx, hash string) (string, error) {
	id, err := s.q.WithTx(t.conn()).NewsIDByContentHash(ctx, hash)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("store: news by content_hash: %w", domain.ErrNotFound)
	}
	if err != nil {
		return "", fmt.Errorf("store: news by content_hash: %w", err)
	}
	return id, nil
}

// InsertNews stores a new article under id inside tx. inserted is false, with
// no error, when another row already holds the id, the source_url or the
// content_hash (a concurrent ingest won); the transaction stays usable.
func (s *Store) InsertNews(ctx context.Context, t Tx, id string, a domain.NewArticle, hash string, createdAt time.Time) (inserted bool, err error) {
	_, err = s.q.WithTx(t.conn()).InsertNews(ctx, sqlc.InsertNewsParams{
		ID:          id,
		Headline:    a.Headline,
		Summary:     a.Summary,
		Source:      a.Source,
		SourceUrl:   a.SourceURL,
		Content:     a.Content,
		ContentHash: hash,
		Category:    string(a.Category),
		PublishedAt: timestamptz(a.PublishedAt),
		Featured:    a.Featured,
		CreatedAt:   timestamptz(createdAt),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("store: insert news %s: %w", id, err)
	}
	return true, nil
}
