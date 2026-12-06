//go:build integration

package store

// Test-only writers for other packages' integration tests (build tag
// integration: never compiled into the binary). They stand in for write paths
// that do not exist yet, so the read paths can be tested with exact rows.

import (
	"context"
	"fmt"
	"math"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// TestTheme is one themes row with its constituents, stored as given: the
// server-computed fields (article_count, last_article_at, created_at) are taken
// from the caller, as v1's POST /webhooks/themes took them (D-081). The themes
// job (Epic 7, Story 7.2) computes them instead.
type TestTheme struct {
	Theme   domain.Theme // SupersededAt nil = not superseded
	RunDate domain.Date
	NewsIDs []string
}

// InsertThemeForTest writes the theme and its theme_articles rows in one
// transaction. Every news id must exist (foreign key).
func (s *Store) InsertThemeForTest(ctx context.Context, tt TestTheme) error {
	th := tt.Theme
	if th.ArticleCount < 0 || th.ArticleCount > math.MaxInt32 {
		return fmt.Errorf("store: insert theme %s: article count %d out of range", th.ID, th.ArticleCount)
	}
	count := int32(th.ArticleCount)
	return s.WithTx(ctx, func(t Tx) error {
		q := s.q.WithTx(t.conn())
		err := q.InsertTheme(ctx, sqlc.InsertThemeParams{
			ThemeID:          th.ID,
			Name:             th.Name,
			Description:      th.Description,
			OverallSentiment: string(th.OverallSentiment),
			ArticleCount:     count,
			LastArticleAt:    timestamptz(th.LastArticleAt),
			CreatedAt:        timestamptz(th.CreatedAt),
			SupersededAt:     nullTimestamptz(th.SupersededAt),
			RunDate:          pgDate(tt.RunDate),
		})
		if err != nil {
			return fmt.Errorf("store: insert theme %s: %w", th.ID, err)
		}
		for _, id := range tt.NewsIDs {
			if err := q.InsertThemeArticle(ctx, sqlc.InsertThemeArticleParams{ThemeID: th.ID, NewsID: id}); err != nil {
				return fmt.Errorf("store: insert theme %s article %s: %w", th.ID, id, err)
			}
		}
		return nil
	})
}

// InsertSectorsForTest writes the sector rows in one transaction, position =
// index in the list — what v1's POST /webhooks/sector-performance stored
// (replace-all, list order kept) and a future provider (D-052) will write.
// Each row is validated like the read path does; the CHECKs apply too.
func (s *Store) InsertSectorsForTest(ctx context.Context, sectors []domain.SectorPerformance) error {
	params := make([]sqlc.InsertSectorPerformanceParams, 0, len(sectors))
	for i, sp := range sectors {
		p, err := sectorParams(sp, i)
		if err != nil {
			return fmt.Errorf("store: insert sector: %w", err)
		}
		params = append(params, p)
	}
	return s.WithTx(ctx, func(t Tx) error {
		q := s.q.WithTx(t.conn())
		for _, p := range params {
			if err := q.InsertSectorPerformance(ctx, p); err != nil {
				return fmt.Errorf("store: insert sector %q: %w", p.SectorName, err)
			}
		}
		return nil
	})
}

// sectorParams maps one sector to its insert parameters at a list position.
func sectorParams(sp domain.SectorPerformance, position int) (sqlc.InsertSectorPerformanceParams, error) {
	if err := sp.Validate(); err != nil {
		return sqlc.InsertSectorPerformanceParams{}, err
	}
	if position < 0 || position > math.MaxInt32 {
		return sqlc.InsertSectorPerformanceParams{}, fmt.Errorf("sector %q: position %d out of range", sp.SectorName, position)
	}
	var top pgtype.Text
	if sp.TopArticleID != nil {
		top = pgtype.Text{String: *sp.TopArticleID, Valid: true}
	}
	return sqlc.InsertSectorPerformanceParams{
		SectorName:   sp.SectorName,
		ChangePct:    sp.ChangePct,
		Direction:    string(sp.Direction),
		TopArticleID: top,
		UpdatedAt:    timestamptz(sp.UpdatedAt),
		Position:     int32(position),
	}, nil
}

// nullTimestamptz maps an optional time to a nullable column.
func nullTimestamptz(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return timestamptz(*t)
}
