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

// ListActiveThemes returns the themes that are not superseded and whose newest
// article is after cutoff, newest first. The caller computes cutoff (now − 48 h,
// service.Themes); the store only applies it.
func (s *Store) ListActiveThemes(ctx context.Context, cutoff time.Time) ([]domain.Theme, error) {
	rows, err := s.q.ListActiveThemes(ctx, timestamptz(cutoff))
	if err != nil {
		return nil, fmt.Errorf("store: list active themes: %w", err)
	}
	themes := make([]domain.Theme, 0, len(rows))
	for _, r := range rows {
		// Both queries select the same columns, so the row types convert.
		themes = append(themes, themeFromRow(sqlc.GetThemeRow(r)))
	}
	return themes, nil
}

// GetTheme returns one theme, active or archived, or an error matching
// domain.ErrNotFound when no theme has that id.
func (s *Store) GetTheme(ctx context.Context, id string) (domain.Theme, error) {
	r, err := s.q.GetTheme(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.Theme{}, fmt.Errorf("store: get theme %q: %w", id, domain.ErrNotFound)
	}
	if err != nil {
		return domain.Theme{}, fmt.Errorf("store: get theme: %w", err)
	}
	return themeFromRow(r), nil
}

// ListThemeArticles returns the constituent articles of one theme with their
// analyses, newest first (an unknown theme has none). One query.
func (s *Store) ListThemeArticles(ctx context.Context, themeID string) ([]domain.NewsItem, error) {
	rows, err := s.q.ListThemeArticles(ctx, themeID)
	if err != nil {
		return nil, fmt.Errorf("store: list theme articles: %w", err)
	}
	items := make([]domain.NewsItem, 0, len(rows))
	for _, r := range rows {
		// Same select list as ListNews (queries/themes.sql), so the row types convert.
		item, err := newsItemFromRow(sqlc.ListNewsRow(r))
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, nil
}

func themeFromRow(r sqlc.GetThemeRow) domain.Theme {
	th := domain.Theme{
		ID:               r.ThemeID,
		Name:             r.Name,
		Description:      r.Description,
		OverallSentiment: domain.Sentiment(r.OverallSentiment),
		ArticleCount:     int(r.ArticleCount),
		LastArticleAt:    r.LastArticleAt.Time.UTC(),
		CreatedAt:        r.CreatedAt.Time.UTC(),
	}
	if r.SupersededAt.Valid {
		at := r.SupersededAt.Time.UTC()
		th.SupersededAt = &at
	}
	return th
}
