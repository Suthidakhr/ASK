package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// ThemeStore is what Themes needs from the database; *store.Store implements it.
type ThemeStore interface {
	ListActiveThemes(ctx context.Context, cutoff time.Time) ([]domain.Theme, error)
	GetTheme(ctx context.Context, id string) (domain.Theme, error)
	ListThemeArticles(ctx context.Context, themeID string) ([]domain.NewsItem, error)
}

// archiveAfter is FR-T04's window: a theme whose newest article is this old or
// older is archived (v1 theme_store.py ARCHIVE_HOURS = 48).
const archiveAfter = 48 * time.Hour

type Themes struct {
	store ThemeStore
	clock clock.Clock
}

func NewThemes(s ThemeStore, c clock.Clock) *Themes {
	return &Themes{store: s, clock: c}
}

// Active returns the active themes, newest article first: not superseded and
// last_article_at after now − 48 h (D-039, FR-T02).
func (t *Themes) Active(ctx context.Context) ([]domain.Theme, error) {
	themes, err := t.store.ListActiveThemes(ctx, t.clock.Now().Add(-archiveAfter))
	if err != nil {
		return nil, fmt.Errorf("service: list themes: %w", err)
	}
	return themes, nil
}

// Get returns an active theme with its constituents, newest first. An unknown id
// is an error matching domain.ErrNotFound; a superseded theme, or one whose
// newest article is 48 h old or more, matches domain.ErrArchived (FR-T04, 410).
// Constituents are read only for an active theme.
func (t *Themes) Get(ctx context.Context, id string) (domain.Theme, []domain.NewsItem, error) {
	now := t.clock.Now()
	th, err := t.store.GetTheme(ctx, id)
	if err != nil {
		return domain.Theme{}, nil, fmt.Errorf("service: get theme: %w", err)
	}
	if archived(th, now) {
		return domain.Theme{}, nil, fmt.Errorf("service: theme %q: %w", id, domain.ErrArchived)
	}
	articles, err := t.store.ListThemeArticles(ctx, id)
	if err != nil {
		return domain.Theme{}, nil, fmt.Errorf("service: get theme articles: %w", err)
	}
	return th, articles, nil
}

// archived is the complement of the active-set query (queries/themes.sql
// ListActiveThemes): superseded, or last_article_at ≤ now − 48 h — exactly
// 48 h is archived, as in v1.
func archived(th domain.Theme, now time.Time) bool {
	return th.SupersededAt != nil || !th.LastArticleAt.After(now.Add(-archiveAfter))
}
