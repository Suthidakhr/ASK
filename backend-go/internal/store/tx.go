package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// Tx is the transaction handed to WithTx's function. The unexported method
// seals it: only this package can implement it, so callers outside store can
// register hooks but never reach pgx.
type Tx interface {
	// AfterCommit registers fn to run once after a successful COMMIT, in
	// registration order. It never runs if the transaction rolls back.
	// Call it only from WithTx's function, on its goroutine: it is not safe for
	// concurrent use, and a hook registered after COMMIT (from a hook, or by a
	// Tx kept after WithTx returned) never runs.
	AfterCommit(fn func())
	conn() pgx.Tx
}

// txEndTimeout bounds COMMIT and ROLLBACK, which run on a ctx detached from the
// caller's cancellation (DW-29, D-260).
const txEndTimeout = 10 * time.Second

type tx struct {
	raw   pgx.Tx
	hooks []func()
}

func (t *tx) AfterCommit(fn func()) { t.hooks = append(t.hooks, fn) }
func (t *tx) conn() pgx.Tx          { return t.raw }

// WithTx runs fn in one transaction. fn returns nil → COMMIT, then the
// AfterCommit hooks run on this goroutine in order. fn returns an error or
// panics → ROLLBACK and no hook runs; a panic is re-raised after the rollback.
// Hooks run after the data is committed, so a hook that panics is not
// recovered here and skips the hooks after it (D-150): keep hooks tiny and
// non-blocking (e.g. a lane notify).
// Once fn returns nil the COMMIT is sent even if ctx was cancelled meanwhile
// (bounded by txEndTimeout): a cancel must not report a failure for a
// transaction the server may have committed, nor skip its hooks (D-260).
// Never call WithTx inside fn: the pool is small (MaxConns=4), so nested
// transactions can deadlock waiting for a connection.
// Java comparison: TransactionSynchronization.afterCommit().
func (s *Store) WithTx(ctx context.Context, fn func(tx Tx) error) (err error) {
	// READ COMMITTED is pinned, not left to the server or role default: the
	// ingest's lost-race re-read must see the winner's committed row (D-226);
	// under REPEATABLE READ it would get a serialization failure instead.
	raw, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return fmt.Errorf("store: begin: %w", err)
	}
	t := &tx{raw: raw}

	committed := false
	defer func() {
		if committed {
			return
		}
		// A detached ctx: the caller's ctx may already be cancelled, and the
		// rollback must still be sent (pgx closes the connection if it fails).
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txEndTimeout)
		defer cancel()
		rbErr := raw.Rollback(rctx)
		if rbErr != nil && !errors.Is(rbErr, pgx.ErrTxClosed) && err != nil {
			err = errors.Join(err, fmt.Errorf("store: rollback: %w", rbErr))
		}
	}()

	if err := fn(t); err != nil {
		return err
	}
	cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txEndTimeout)
	defer cancel()
	if err := raw.Commit(cctx); err != nil {
		return fmt.Errorf("store: commit: %w", err)
	}
	committed = true
	for _, hook := range t.hooks {
		hook()
	}
	return nil
}
