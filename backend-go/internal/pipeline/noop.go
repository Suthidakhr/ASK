package pipeline

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
)

// The dev-only noop kind exists for the operator walkthrough (Story 4.7,
// D-086): it shows schedule → job → retry → dead → re-queue without any
// source or AI. It is registered only with SEED_DEMO_DATA=true (D-366), so in
// production a hand-inserted noop row dies unrun ("no handler registered").

const outcomeNoop = "noop"

var (
	errNoopRetry     = errors.New("pipeline: noop: retry requested by the payload")
	errNoopPermanent = errors.New("pipeline: noop: permanent failure requested by the payload")
)

// HandleNoop returns the result the payload asks for, after an optional sleep
// that keeps the job running (the crash step needs a running job, D-370). It
// logs nothing: the lane logs every result with the job keys.
func HandleNoop(ctx context.Context, job jobs.Job) jobs.Result {
	p, err := jobs.DecodeNoop(job)
	if err != nil {
		return jobs.Permanent(err) // retrying a bad payload cannot help
	}
	if p.SleepMS > 0 {
		t := time.NewTimer(time.Duration(p.SleepMS) * time.Millisecond)
		defer t.Stop()
		select {
		case <-t.C:
		case <-ctx.Done():
			// Own timeout: costs an attempt. Shutdown: the lane re-queues it as interrupted (D-295).
			return jobs.Retry(fmt.Errorf("pipeline: noop: sleep: %w", ctx.Err()))
		}
	}
	switch p.Mode {
	case jobs.NoopModeRetry:
		return jobs.Retry(errNoopRetry)
	case jobs.NoopModePermanent:
		return jobs.Permanent(errNoopPermanent)
	default: // jobs.NoopModeDone; DecodeNoop refused every other mode
		return jobs.Done(outcomeNoop)
	}
}

// RegisterNoop registers HandleNoop only when enabled (cmd/ask passes
// cfg.SeedDemoData, the dev switch — D-086/D-366). Disabled, it registers
// nothing and returns nil.
func RegisterNoop(reg *jobs.Registry, enabled bool) error {
	if !enabled {
		return nil
	}
	return reg.Register(jobs.KindNoop, HandleNoop)
}
