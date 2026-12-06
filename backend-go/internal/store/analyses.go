package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// LockNewsForAnalysis locks the article id inside tx until it ends and reports
// whether it already has an analysis; an unknown id is an error matching
// domain.ErrNotFound. Two statements on purpose: the check must start after the
// lock wait to see what a concurrent attach committed meanwhile (D-244).
func (s *Store) LockNewsForAnalysis(ctx context.Context, t Tx, id string) (hasAnalysis bool, err error) {
	q := s.q.WithTx(t.conn())
	if _, err := q.LockNewsForAnalysis(ctx, id); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("store: lock news for analysis: %w", domain.ErrNotFound)
		}
		return false, fmt.Errorf("store: lock news for analysis: %w", err)
	}
	has, err := q.NewsHasAnalysis(ctx, id)
	if err != nil {
		return false, fmt.Errorf("store: news has analysis: %w", err)
	}
	return has, nil
}

// UpsertWebhookAnalysis stores a as the article's analysis inside tx, replacing
// any existing one, also a worker's, with source 'webhook' (D-237). now is the
// created_at of a new row and the updated_at of either; a.AnalysisAt is kept.
func (s *Store) UpsertWebhookAnalysis(ctx context.Context, t Tx, newsID string, a domain.AIAnalysis, now time.Time) error {
	return upsertWebhookAnalysis(ctx, s.q.WithTx(t.conn()), newsID, a, now)
}

func upsertWebhookAnalysis(ctx context.Context, q *sqlc.Queries, newsID string, a domain.AIAnalysis, now time.Time) error {
	err := q.UpsertWebhookAnalysis(ctx, sqlc.UpsertWebhookAnalysisParams{
		NewsID: newsID,
		// pgx sends a nil slice as SQL NULL, which the NOT NULL text[] columns
		// refuse; an empty one is '{}'.
		AffectedSectors: nonNilStrings(a.AffectedSectors),
		AffectedStocks:  nonNilStrings(a.AffectedStocks),
		Summary:         a.Summary,
		Sentiment:       string(a.Sentiment),
		AnalysisAt:      timestamptz(a.AnalysisAt),
		Now:             timestamptz(now),
	})
	if err != nil {
		return fmt.Errorf("store: upsert webhook analysis %s: %w", newsID, err)
	}
	return nil
}

func nonNilStrings(xs []string) []string {
	if xs == nil {
		return []string{}
	}
	return xs
}
