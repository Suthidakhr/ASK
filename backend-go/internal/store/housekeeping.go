package store

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// The housekeeping purge's three DELETEs (D-044, D-336). Each runs inside the
// caller's transaction t (the service runs all three in one), takes its cutoff
// from the caller (the Go clock, never SQL now() — D-337) and returns the
// number of rows deleted from its own table; rows removed by ON DELETE CASCADE
// are not counted. Comparisons are strict: a row exactly at a cutoff stays.

// DeleteExpiredThemes deletes the themes superseded before supersededBefore or
// whose newest article is older than lastArticleBefore; their theme_articles
// rows go by cascade.
func (s *Store) DeleteExpiredThemes(ctx context.Context, t Tx, supersededBefore, lastArticleBefore time.Time) (int64, error) {
	n, err := s.q.WithTx(t.conn()).DeleteExpiredThemes(ctx, sqlc.DeleteExpiredThemesParams{
		SupersededBefore:  timestamptz(supersededBefore),
		LastArticleBefore: timestamptz(lastArticleBefore),
	})
	if err != nil {
		return 0, fmt.Errorf("store: delete expired themes: %w", err)
	}
	return n, nil
}

// DeleteExpiredNews deletes the articles published before publishedBefore;
// their ai_analyses and theme_articles rows go by cascade.
func (s *Store) DeleteExpiredNews(ctx context.Context, t Tx, publishedBefore time.Time) (int64, error) {
	n, err := s.q.WithTx(t.conn()).DeleteExpiredNews(ctx, timestamptz(publishedBefore))
	if err != nil {
		return 0, fmt.Errorf("store: delete expired news: %w", err)
	}
	return n, nil
}

// DeleteFinishedJobs deletes the succeeded and dead jobs finished before
// finishedBefore. A queued or running row is never deleted, whatever its
// finished_at (D-338).
func (s *Store) DeleteFinishedJobs(ctx context.Context, t Tx, finishedBefore time.Time) (int64, error) {
	n, err := s.q.WithTx(t.conn()).DeleteFinishedJobs(ctx, timestamptz(finishedBefore))
	if err != nil {
		return 0, fmt.Errorf("store: delete finished jobs: %w", err)
	}
	return n, nil
}
