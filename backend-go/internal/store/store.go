// Package store owns every PostgreSQL access: the app connection pool,
// transactions with post-commit hooks, migrations and the sqlc queries.
// pgx, sqlc and goose types never leave this package.
package store

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// Pool limits for the Neon free tier (D-022, D-048, D-100).
const (
	maxConns        = 4
	minConns        = 0
	maxConnIdleTime = time.Minute
	connectTimeout  = 10 * time.Second // covers a Neon cold start
)

type Store struct {
	pool *pgxpool.Pool
	q    *sqlc.Queries
}

// Open builds the app pool on the pooled DATABASE_URL. With MinConns=0 it does
// not connect yet; the first query (or Ready) does.
func Open(ctx context.Context, databaseURL string) (*Store, error) {
	cfg, err := poolConfig(databaseURL)
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("store: open pool: %w", err)
	}
	return &Store{pool: pool, q: sqlc.New(pool)}, nil
}

func poolConfig(databaseURL string) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		// The pgx parse error can quote the URL, password included, so it is dropped (DW-2).
		return nil, fmt.Errorf("store: DATABASE_URL: invalid connection string (value not shown)")
	}
	cfg.MaxConns = maxConns
	cfg.MinConns = minConns
	cfg.MaxConnIdleTime = maxConnIdleTime
	cfg.ConnConfig.ConnectTimeout = connectTimeout
	// No server-side prepared statements: safe behind Neon's transaction-mode pooler (D-100).
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	return cfg, nil
}

// Close waits for borrowed connections to be returned, then closes them all.
func (s *Store) Close() {
	s.pool.Close()
}

// Ready runs SELECT 1; the caller sets the deadline.
func (s *Store) Ready(ctx context.Context) error {
	if _, err := s.q.Ping(ctx); err != nil {
		return fmt.Errorf("store: ping: %w", err)
	}
	return nil
}
