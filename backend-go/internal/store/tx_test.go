//go:build integration

package store

import (
	"context"
	"errors"
	"slices"
	"testing"
)

// resetProbe creates (once) and empties the table these tests write to.
func resetProbe(t *testing.T, s *Store) {
	t.Helper()
	exec(t, s, `CREATE TABLE IF NOT EXISTS tx_probe (id int PRIMARY KEY)`)
	exec(t, s, `TRUNCATE tx_probe`)
}

func insertProbe(ctx context.Context, tx Tx, id int) error {
	_, err := tx.conn().Exec(ctx, `INSERT INTO tx_probe (id) VALUES ($1)`, id)
	return err
}

func probeCount(ctx context.Context, t *testing.T, s *Store) int {
	t.Helper()
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM tx_probe`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestWithTxCommitsThenRunsHooksInOrder(t *testing.T) {
	s := openTestStore(t)
	resetProbe(t, s)
	ctx := context.Background()

	var calls []string
	err := s.WithTx(ctx, func(tx Tx) error {
		tx.AfterCommit(func() {
			// The row is visible from another connection: the hook runs after COMMIT.
			if n := probeCount(ctx, t, s); n != 1 {
				t.Errorf("hook 1 saw %d rows, want 1 (committed)", n)
			}
			calls = append(calls, "first")
		})
		if err := insertProbe(ctx, tx, 1); err != nil {
			return err
		}
		tx.AfterCommit(func() { calls = append(calls, "second") })
		if len(calls) != 0 {
			t.Error("a hook ran before COMMIT")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx() = %v", err)
	}
	if !slices.Equal(calls, []string{"first", "second"}) {
		t.Errorf("hooks ran as %v, want [first second] once each", calls)
	}
	if n := probeCount(ctx, t, s); n != 1 {
		t.Errorf("rows after commit = %d, want 1", n)
	}
}

func TestWithTxRollsBackOnError(t *testing.T) {
	s := openTestStore(t)
	resetProbe(t, s)
	ctx := context.Background()
	errBoom := errors.New("boom")

	hookRan := false
	err := s.WithTx(ctx, func(tx Tx) error {
		tx.AfterCommit(func() { hookRan = true })
		if err := insertProbe(ctx, tx, 1); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Errorf("WithTx() = %v, want errBoom", err)
	}
	if hookRan {
		t.Error("hook ran after a rollback")
	}
	if n := probeCount(ctx, t, s); n != 0 {
		t.Errorf("rows after rollback = %d, want 0", n)
	}
}

func TestWithTxRollsBackOnPanic(t *testing.T) {
	s := openTestStore(t)
	resetProbe(t, s)
	ctx := context.Background()

	hookRan := false
	func() {
		defer func() {
			if r := recover(); r != "kaboom" {
				t.Errorf("recovered %v, want the original panic value", r)
			}
		}()
		_ = s.WithTx(ctx, func(tx Tx) error {
			tx.AfterCommit(func() { hookRan = true })
			if err := insertProbe(ctx, tx, 1); err != nil {
				return err
			}
			panic("kaboom")
		})
	}()
	if hookRan {
		t.Error("hook ran after a panic")
	}
	if n := probeCount(ctx, t, s); n != 0 {
		t.Errorf("rows after panic = %d, want 0", n)
	}
	// The connection went back to the pool usable (no transaction left open).
	if err := s.Ready(ctx); err != nil {
		t.Errorf("Ready() after panic = %v", err)
	}
}

func TestWithTxCommitFailureRunsNoHook(t *testing.T) {
	s := openTestStore(t)
	resetProbe(t, s)
	ctx := context.Background()

	hookRan := false
	err := s.WithTx(ctx, func(tx Tx) error {
		tx.AfterCommit(func() { hookRan = true })
		// A failed statement aborts the transaction; COMMIT then rolls back.
		if err := insertProbe(ctx, tx, 1); err != nil {
			return err
		}
		_ = insertProbe(ctx, tx, 1) // duplicate key: error swallowed on purpose
		return nil
	})
	if err == nil {
		t.Fatal("WithTx() = nil, want the commit error of an aborted transaction")
	}
	if hookRan {
		t.Error("hook ran although COMMIT failed")
	}
	if n := probeCount(ctx, t, s); n != 0 {
		t.Errorf("rows = %d, want 0", n)
	}
}

// DW-29, D-260: a caller cancel after fn returned nil must not turn into a
// commit failure (the server may have committed) nor skip the hooks.
func TestWithTxCommitsAfterCallerCancel(t *testing.T) {
	s := openTestStore(t)
	resetProbe(t, s)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	hookRuns := 0
	err := s.WithTx(ctx, func(tx Tx) error {
		if err := insertProbe(ctx, tx, 1); err != nil {
			return err
		}
		tx.AfterCommit(func() { hookRuns++ })
		cancel()
		return nil
	})
	if err != nil {
		t.Fatalf("WithTx() = %v, want nil (fn succeeded before the cancel)", err)
	}
	if hookRuns != 1 {
		t.Errorf("hook ran %d times, want 1", hookRuns)
	}
	if n := probeCount(context.Background(), t, s); n != 1 {
		t.Errorf("rows = %d, want 1 (committed)", n)
	}
}
