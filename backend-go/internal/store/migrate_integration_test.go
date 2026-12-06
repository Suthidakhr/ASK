//go:build integration

package store

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pressly/goose/v3"
	"github.com/pressly/goose/v3/lock"
)

// The runner tests use testdata/migrations with their own version table, so
// they prove the lock and idempotency without touching the real schema.
const probeVersionTable = "goose_test_db_version"

func resetMigrateProbe(t *testing.T) {
	t.Helper()
	s := openTestStore(t)
	exec(t, s, `DROP TABLE IF EXISTS migrate_probe`)
	exec(t, s, `DROP TABLE IF EXISTS `+probeVersionTable)
}

func newProbeMigrator(t *testing.T) *Migrator {
	t.Helper()
	m, err := newMigrator(testURL(t), os.DirFS("testdata/migrations"), goose.WithTableName(probeVersionTable))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = m.Close() })
	return m
}

func TestMigrateUpTwiceIsANoOp(t *testing.T) {
	resetMigrateProbe(t)
	ctx := context.Background()
	m := newProbeMigrator(t)

	applied, version, err := m.Up(ctx)
	if err != nil || applied != 2 || version != 2 {
		t.Fatalf("first Up() = %d, %d, %v; want 2, 2, nil", applied, version, err)
	}
	applied, version, err = m.Up(ctx)
	if err != nil || applied != 0 || version != 2 {
		t.Fatalf("second Up() = %d, %d, %v; want 0, 2, nil", applied, version, err)
	}

	states, version, err := m.Status(ctx)
	if err != nil || version != 2 || len(states) != 2 {
		t.Fatalf("Status() = %v, %d, %v", states, version, err)
	}
	for _, s := range states {
		if !s.Applied || s.AppliedAt.IsZero() {
			t.Errorf("migration %s: applied %v at %v, want applied", s.Name, s.Applied, s.AppliedAt)
		}
	}
	if states[0].Name != "00001_create_migrate_probe.sql" {
		t.Errorf("first migration = %q", states[0].Name)
	}
}

func TestMigrateStatusShowsPending(t *testing.T) {
	resetMigrateProbe(t)
	states, version, err := newProbeMigrator(t).Status(context.Background())
	if err != nil || version != 0 || len(states) != 2 || states[0].Applied || states[1].Applied {
		t.Fatalf("Status() on an empty database = %+v, %d, %v; want 2 pending, version 0", states, version, err)
	}
}

// Two migrators (two connection pools, like two instances booting together)
// run Up at the same time: the advisory lock serialises them, both succeed,
// and every migration is applied exactly once.
func TestConcurrentMigrateUp(t *testing.T) {
	resetMigrateProbe(t)
	ctx := context.Background()
	a, b := newProbeMigrator(t), newProbeMigrator(t)

	var wg sync.WaitGroup
	results := make([]struct {
		applied int
		version int64
		err     error
	}, 2)
	for i, m := range []*Migrator{a, b} {
		wg.Go(func() {
			results[i].applied, results[i].version, results[i].err = m.Up(ctx)
		})
	}
	wg.Wait()

	total := 0
	for i, r := range results {
		if r.err != nil || r.version != 2 {
			t.Errorf("Up() #%d = %d, %d, %v; want version 2, nil", i, r.applied, r.version, r.err)
		}
		total += r.applied
	}
	if total != 2 {
		t.Errorf("migrations applied in total = %d, want 2 (each once)", total)
	}
}

// While another session holds goose's advisory lock, Up waits; it applies the
// migrations only after the lock is released.
func TestMigrateUpWaitsForTheAdvisoryLock(t *testing.T) {
	resetMigrateProbe(t)
	ctx := context.Background()
	s := openTestStore(t)
	conn, err := s.pool.Acquire(ctx) // one session, kept for the lock's lifetime
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}

	m := newProbeMigrator(t) // on the test goroutine: it may call t.Fatal
	done := make(chan error, 1)
	go func() {
		_, _, err := m.Up(ctx)
		done <- err
	}()
	select {
	case err := <-done:
		t.Fatalf("Up() returned %v while the lock was held", err)
	case <-time.After(1500 * time.Millisecond): // > one 1 s retry period
	}

	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock($1)`, lock.DefaultLockID); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Up() after unlock = %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Up() did not finish within 10 s of the unlock")
	}
}

// The real embedded set applies on an empty database, a second Up is a no-op,
// every Down works (down to version 0 leaves no table) and Up works again.
func TestEmbeddedMigrationsUpDownUp(t *testing.T) {
	resetSchema(t)
	ctx := context.Background()
	m, err := NewMigrator(testURL(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()

	applied, version, err := m.Up(ctx)
	if err != nil || applied != 7 || version != 7 {
		t.Fatalf("Up() = %d, %d, %v; want 7, 7, nil", applied, version, err)
	}
	applied, version, err = m.Up(ctx)
	if err != nil || applied != 0 || version != 7 {
		t.Fatalf("second Up() = %d, %d, %v; want 0, 7, nil", applied, version, err)
	}
	states, _, err := m.Status(ctx)
	if err != nil || len(states) != 7 || states[0].Name != "00001_create_news_items.sql" || states[1].Name != "00002_create_ai_analyses.sql" ||
		states[2].Name != "00003_create_daily_briefs.sql" || states[3].Name != "00004_create_themes.sql" ||
		states[4].Name != "00005_create_market_tables.sql" || states[5].Name != "00006_add_news_items_stock_impacts_check.sql" ||
		states[6].Name != "00007_create_jobs_and_schedule_runs.sql" {
		t.Fatalf("Status() = %+v, %v", states, err)
	}

	if _, err := m.provider.DownTo(ctx, 0); err != nil {
		t.Fatalf("DownTo(0) = %v", err)
	}
	s := openTestStore(t)
	var tables int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM pg_tables WHERE schemaname = 'public' AND tablename IN ('news_items', 'ai_analyses', 'daily_briefs', 'themes', 'theme_articles', 'market_snapshot', 'sector_performance', 'jobs', 'schedule_runs')`).Scan(&tables); err != nil {
		t.Fatal(err)
	}
	if tables != 0 {
		t.Errorf("after DownTo(0): %d application tables remain", tables)
	}

	applied, version, err = m.Up(ctx)
	if err != nil || applied != 7 || version != 7 {
		t.Fatalf("Up() after down = %d, %d, %v; want 7, 7, nil", applied, version, err)
	}
}
