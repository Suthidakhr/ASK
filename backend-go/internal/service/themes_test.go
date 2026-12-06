package service

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// fakeThemeStore answers GetTheme/ListThemeArticles from maps and records what
// it was asked; ListActiveThemes returns the configured list as is (the SQL
// filter is proven by the store integration tests).
type fakeThemeStore struct {
	active       []domain.Theme
	themes       map[string]domain.Theme
	articles     map[string][]domain.NewsItem
	err          error
	articlesErr  error
	cutoff       time.Time
	articleCalls int
}

func (f *fakeThemeStore) ListActiveThemes(_ context.Context, cutoff time.Time) ([]domain.Theme, error) {
	f.cutoff = cutoff
	return f.active, f.err
}

func (f *fakeThemeStore) GetTheme(_ context.Context, id string) (domain.Theme, error) {
	if f.err != nil {
		return domain.Theme{}, f.err
	}
	th, ok := f.themes[id]
	if !ok {
		return domain.Theme{}, fmt.Errorf("fake: %w", domain.ErrNotFound)
	}
	return th, nil
}

func (f *fakeThemeStore) ListThemeArticles(_ context.Context, id string) ([]domain.NewsItem, error) {
	f.articleCalls++
	return f.articles[id], f.articlesErr
}

var themesNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

func themeAt(id string, last time.Time) domain.Theme {
	return domain.Theme{ID: id, Name: id, OverallSentiment: domain.SentimentNeutral, ArticleCount: 2, LastArticleAt: last, CreatedAt: last}
}

func TestThemesActivePassesTheCutoff(t *testing.T) {
	t.Parallel()
	want := []domain.Theme{themeAt("a", themesNow)}
	f := &fakeThemeStore{active: want}
	got, err := NewThemes(f, clock.Fixed{T: themesNow}).Active(context.Background())
	if err != nil || len(got) != 1 || got[0].ID != "a" {
		t.Fatalf("Active() = %v, %v", got, err)
	}
	if wantCutoff := time.Date(2026, 6, 20, 3, 0, 0, 0, time.UTC); !f.cutoff.Equal(wantCutoff) {
		t.Errorf("cutoff = %v, want now − 48h = %v", f.cutoff, wantCutoff)
	}
}

func TestThemesActiveWrapsStoreErrors(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	_, err := NewThemes(&fakeThemeStore{err: boom}, clock.Fixed{T: themesNow}).Active(context.Background())
	if !errors.Is(err, boom) {
		t.Errorf("Active() error = %v, want it to wrap %v", err, boom)
	}
}

// AC (FR-T04): exactly 48 h → archived; a superseded theme with a recent
// article → archived; constituents are read only for an active theme.
func TestThemesGetArchiveRule(t *testing.T) {
	t.Parallel()
	superseded := themesNow.Add(-time.Hour)
	recentButSuperseded := themeAt("superseded", themesNow.Add(-time.Minute))
	recentButSuperseded.SupersededAt = &superseded
	tests := []struct {
		name         string
		theme        domain.Theme
		wantArchived bool
	}{
		{"newest article 3 h old: active", themeAt("t", themesNow.Add(-3*time.Hour)), false},
		{"1 ns inside the window: active", themeAt("t", themesNow.Add(-48*time.Hour+time.Nanosecond)), false},
		{"exactly 48 h old: archived", themeAt("t", themesNow.Add(-48*time.Hour)), true},
		{"72 h old: archived", themeAt("t", themesNow.Add(-72*time.Hour)), true},
		{"superseded with an article 1 min old: archived", recentButSuperseded, true},
		{"newest article in the future: active", themeAt("t", themesNow.Add(time.Hour)), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			articles := []domain.NewsItem{{ID: "news-002"}, {ID: "news-001"}}
			f := &fakeThemeStore{
				themes:   map[string]domain.Theme{tc.theme.ID: tc.theme},
				articles: map[string][]domain.NewsItem{tc.theme.ID: articles},
			}
			th, got, err := NewThemes(f, clock.Fixed{T: themesNow}).Get(context.Background(), tc.theme.ID)
			if tc.wantArchived {
				if !errors.Is(err, domain.ErrArchived) || errors.Is(err, domain.ErrNotFound) {
					t.Fatalf("Get() error = %v, want ErrArchived", err)
				}
				if f.articleCalls != 0 {
					t.Errorf("constituents read %d times for an archived theme, want 0", f.articleCalls)
				}
				return
			}
			if err != nil || th.ID != tc.theme.ID || len(got) != 2 || got[0].ID != "news-002" {
				t.Fatalf("Get() = %v, %v, %v; want the theme and its articles in store order", th, got, err)
			}
		})
	}
}

func TestThemesGetErrors(t *testing.T) {
	t.Parallel()
	_, _, err := NewThemes(&fakeThemeStore{}, clock.Fixed{T: themesNow}).Get(context.Background(), "unknown")
	if !errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrArchived) {
		t.Errorf("unknown id: error = %v, want ErrNotFound", err)
	}
	boom := errors.New("boom")
	_, _, err = NewThemes(&fakeThemeStore{err: boom}, clock.Fixed{T: themesNow}).Get(context.Background(), "x")
	if !errors.Is(err, boom) {
		t.Errorf("store error: %v, want it wrapped", err)
	}
	f := &fakeThemeStore{
		themes:      map[string]domain.Theme{"t": themeAt("t", themesNow)},
		articlesErr: boom,
	}
	_, _, err = NewThemes(f, clock.Fixed{T: themesNow}).Get(context.Background(), "t")
	if !errors.Is(err, boom) || errors.Is(err, domain.ErrNotFound) {
		t.Errorf("articles error: %v, want it wrapped", err)
	}
}
