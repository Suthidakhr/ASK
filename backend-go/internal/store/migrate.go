package store

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

//go:embed migrations
var embeddedMigrations embed.FS

// The session lock is retried every second for up to 5 minutes (goose's
// default is every 5 s): a second instance or test waits about 1 s, not 5 s.
const (
	lockRetrySeconds = 1
	lockRetries      = 300
)

// Migrator applies the embedded migrations over the direct (unpooled) URL.
// Each Up/Status call holds a Postgres session advisory lock on one
// connection, so only one process migrates at a time (D-010, D-048).
type Migrator struct {
	db       *sql.DB
	provider *goose.Provider
}

// MigrationState is one migration as seen by Status.
type MigrationState struct {
	Name      string // file name, e.g. 00001_create_news_items.sql
	Applied   bool
	AppliedAt time.Time // zero when pending
}

func NewMigrator(directURL string) (*Migrator, error) {
	fsys, err := fs.Sub(embeddedMigrations, "migrations")
	if err != nil {
		return nil, fmt.Errorf("store: migrations: %w", err)
	}
	return newMigrator(directURL, fsys)
}

func newMigrator(directURL string, fsys fs.FS, opts ...goose.ProviderOption) (*Migrator, error) {
	connCfg, err := pgx.ParseConfig(directURL)
	if err != nil {
		// The pgx parse error can quote the URL, password included, so it is dropped (DW-2).
		return nil, fmt.Errorf("store: DATABASE_URL_DIRECT: invalid connection string (value not shown)")
	}
	connCfg.ConnectTimeout = connectTimeout
	db := stdlib.OpenDB(*connCfg)

	locker, err := lock.NewPostgresSessionLocker(lock.WithLockTimeout(lockRetrySeconds, lockRetries))
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrations: lock: %w", err)
	}
	opts = append([]goose.ProviderOption{
		goose.WithSessionLocker(locker),
		goose.WithDisableGlobalRegistry(true),
	}, opts...)
	// An empty set is an error (goose.ErrNoMigrations): since Story 2.3a the
	// embedded folder always holds migrations, so an empty one is a broken build.
	provider, err := goose.NewProvider(goose.DialectPostgres, db, fsys, opts...)
	if err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("store: migrations: %w", err)
	}
	return &Migrator{db: db, provider: provider}, nil
}

// Up applies every pending migration and returns how many ran and the
// database version afterwards. Running it again is a no-op (applied = 0).
func (m *Migrator) Up(ctx context.Context) (applied int, version int64, err error) {
	results, err := m.provider.Up(ctx)
	if err != nil {
		// goose returns nil results on failure; the ones applied before it are in PartialError.
		var partial *goose.PartialError
		if errors.As(err, &partial) {
			return len(partial.Applied), 0, fmt.Errorf("store: migrate up: %w", err)
		}
		return 0, 0, fmt.Errorf("store: migrate up: %w", err)
	}
	version, err = m.provider.GetDBVersion(ctx)
	if err != nil {
		return len(results), 0, fmt.Errorf("store: migrate version: %w", err)
	}
	return len(results), version, nil
}

// Status lists every embedded migration in version order and the database version.
func (m *Migrator) Status(ctx context.Context) ([]MigrationState, int64, error) {
	statuses, err := m.provider.Status(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("store: migrate status: %w", err)
	}
	states := make([]MigrationState, 0, len(statuses))
	for _, s := range statuses {
		states = append(states, MigrationState{
			Name:      s.Source.Path,
			Applied:   s.State == goose.StateApplied,
			AppliedAt: s.AppliedAt,
		})
	}
	version, err := m.provider.GetDBVersion(ctx)
	if err != nil {
		return nil, 0, fmt.Errorf("store: migrate version: %w", err)
	}
	return states, version, nil
}

func (m *Migrator) Close() error {
	return m.db.Close()
}
