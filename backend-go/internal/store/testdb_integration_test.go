//go:build integration

package store

import (
	"context"
	"os"
	"testing"
)

// testURL returns TEST_DATABASE_URL. Under the integration tag a missing value
// fails the test instead of skipping it, so CI cannot pass without a database.
func testURL(t *testing.T) string {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test-integration` (see README)")
	}
	return url
}

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(context.Background(), testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

// exec runs test-only SQL (setup and resets). Production SQL lives in queries/ (D-160).
func exec(t *testing.T, s *Store, sql string) {
	t.Helper()
	if _, err := s.pool.Exec(context.Background(), sql); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}

// resetSchema drops the application tables and goose's version table, so the
// next Up starts from an empty database (D-099, DW-28).
func resetSchema(t *testing.T) {
	t.Helper()
	exec(t, openTestStore(t), `DROP TABLE IF EXISTS sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version CASCADE`)
}

// migratedStore resets the schema and applies the embedded migrations, so each
// test starts from the real migrations and empty tables (D-181).
func migratedStore(t *testing.T) *Store {
	t.Helper()
	resetSchema(t)
	m, err := NewMigrator(testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	if _, _, err := m.Up(context.Background()); err != nil {
		t.Fatal(err)
	}
	return openTestStore(t)
}
