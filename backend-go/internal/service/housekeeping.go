package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// HousekeepingStore is what Housekeeping needs from the database; *store.Store implements it.
type HousekeepingStore interface {
	WithTx(ctx context.Context, fn func(tx store.Tx) error) error
	DeleteExpiredThemes(ctx context.Context, tx store.Tx, supersededBefore, lastArticleBefore time.Time) (int64, error)
	DeleteExpiredNews(ctx context.Context, tx store.Tx, publishedBefore time.Time) (int64, error)
	DeleteFinishedJobs(ctx context.Context, tx store.Tx, finishedBefore time.Time) (int64, error)
}

// Retention windows (architecture "Housekeeping", D-044). A day is 24 h.
const (
	themeRetention = 7 * 24 * time.Hour  // after a theme is superseded or archived
	newsRetention  = 30 * 24 * time.Hour // by published_at
	jobRetention   = 14 * 24 * time.Hour // by finished_at, succeeded/dead only
)

// Housekeeping is the daily purge (FR-T04, D-044, D-335).
type Housekeeping struct {
	store HousekeepingStore
	clock clock.Clock
}

func NewHousekeeping(s HousekeepingStore, c clock.Clock) *Housekeeping {
	return &Housekeeping{store: s, clock: c}
}

// Purge deletes, in one transaction and in this order, the themes archived
// more than 7 days ago, the articles published more than 30 days ago (their
// analyses and theme links go by cascade) and the succeeded/dead jobs finished
// more than 14 days ago. The cutoffs come from one clock reading (D-337), not
// from the slot: a late catch-up run purges by the time it runs. Any error
// rolls everything back and returns zero counts; a second run deletes nothing.
func (h *Housekeeping) Purge(ctx context.Context) (domain.PurgeCounts, error) {
	now := h.clock.Now()
	var c domain.PurgeCounts
	err := h.store.WithTx(ctx, func(tx store.Tx) error {
		var err error
		// "Archived" is the read path's rule (themes.go): superseded, or newest
		// article archiveAfter old. Archived more than themeRetention ago means
		// superseded before now−7d, or newest article before now−7d−48h.
		if c.Themes, err = h.store.DeleteExpiredThemes(ctx, tx, now.Add(-themeRetention), now.Add(-themeRetention-archiveAfter)); err != nil {
			return fmt.Errorf("service: housekeeping: purge themes: %w", err)
		}
		if c.News, err = h.store.DeleteExpiredNews(ctx, tx, now.Add(-newsRetention)); err != nil {
			return fmt.Errorf("service: housekeeping: purge news: %w", err)
		}
		if c.Jobs, err = h.store.DeleteFinishedJobs(ctx, tx, now.Add(-jobRetention)); err != nil {
			return fmt.Errorf("service: housekeeping: purge jobs: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.PurgeCounts{}, err
	}
	return c, nil
}
