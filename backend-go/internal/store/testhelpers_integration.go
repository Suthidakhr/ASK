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

	"github.com/jackc/pgx/v5"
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

// appTables is every table the migrations create, plus goose's version table.
// Add each new table here (one list for every package's reset, D-263): a table
// left behind makes the next run fail with "relation … already exists".
const appTables = `schedule_runs, jobs, sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version`

// DropAppTablesForTest drops the application tables and goose's version table
// on its own connection, so the next Up starts from an empty database (D-099).
func DropAppTablesForTest(ctx context.Context, url string) error {
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		return fmt.Errorf("store: drop app tables: %w", err)
	}
	defer func() { _ = conn.Close(ctx) }()
	if _, err := conn.Exec(ctx, `DROP TABLE IF EXISTS `+appTables+` CASCADE`); err != nil {
		return fmt.Errorf("store: drop app tables: %w", err)
	}
	return nil
}

// MarkJobRunningForTest stands in for the Story 4.2 claim: it moves a queued
// job to running so Finish can be tested (test setup SQL, D-160).
func (s *Store) MarkJobRunningForTest(ctx context.Context, id int64) error {
	tag, err := s.pool.Exec(ctx, `UPDATE jobs SET status = 'running', locked_at = now(), locked_by = 'test' WHERE id = $1`, id)
	if err != nil {
		return fmt.Errorf("store: mark job %d running: %w", id, err)
	}
	if tag.RowsAffected() != 1 {
		return fmt.Errorf("store: mark job %d running: %w", id, domain.ErrNotFound)
	}
	return nil
}

// LockJobForTest holds a row lock on job id (SELECT … FOR UPDATE in an open
// transaction), as a concurrent claim would, until unlock is called. It holds
// one pool connection until then.
func (s *Store) LockJobForTest(ctx context.Context, id int64) (unlock func(), err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("store: lock job %d: %w", id, err)
	}
	// The rollback must run even if ctx is cancelled by then (same rule as WithTx).
	rbCtx := context.WithoutCancel(ctx)
	var got int64
	if err := tx.QueryRow(ctx, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE`, id).Scan(&got); err != nil {
		_ = tx.Rollback(rbCtx)
		return nil, fmt.Errorf("store: lock job %d: %w", id, err)
	}
	return func() { _ = tx.Rollback(rbCtx) }, nil
}

// CountJobsForTest returns the number of jobs rows (test assertions).
func (s *Store) CountJobsForTest(ctx context.Context) (int, error) {
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM jobs`).Scan(&n); err != nil {
		return 0, fmt.Errorf("store: count jobs: %w", err)
	}
	return n, nil
}

// DeleteScheduleRunsForTest empties schedule_runs (a lost row, as after a
// manual cleanup), so the job key alone must stop a duplicate slot.
func (s *Store) DeleteScheduleRunsForTest(ctx context.Context) error {
	if _, err := s.pool.Exec(ctx, `DELETE FROM schedule_runs`); err != nil {
		return fmt.Errorf("store: delete schedule runs: %w", err)
	}
	return nil
}
