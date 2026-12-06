// Package logx builds the service's JSON logger and carries request and job
// attributes in a context.Context.
package logx

import (
	"context"
	"io"
	"log/slog"
)

// Standard log keys (architecture, Logging section). Use these instead of
// string literals so every line can be searched with the same names.
const (
	KeyRequestID    = "request_id"
	KeyJobID        = "job_id"
	KeyJobKind      = "job_kind"
	KeyLane         = "lane"
	KeyAttempt      = "attempt"
	KeyOutcome      = "outcome"
	KeySchedule     = "schedule"
	KeyNewsID       = "news_id"
	KeySource       = "source"
	KeyMethod       = "method"
	KeyPath         = "path"
	KeyStatus       = "status"
	KeyDurationMS   = "duration_ms"
	KeyErr          = "err"
	KeyModel        = "model"
	KeyInputTokens  = "input_tokens"
	KeyOutputTokens = "output_tokens"
	KeyCostUSD      = "cost_usd"
	KeyStack        = "stack"
	// Lifecycle-only keys for the boot lines (D-130).
	KeyPort     = "port"
	KeyLogLevel = "log_level"
	KeyAddr     = "addr"
	// Boot-only: worker count of a lane, `lane started` (D-303).
	KeyWorkers = "workers"
	// Boot-only: number of registered schedules, `scheduler started|disabled` (D-325).
	KeySchedules = "schedules"
	// Migration-only keys (D-156): `migrate up|status` and the boot migration line.
	KeyMigration = "migration"
	KeyState     = "state"
	KeyApplied   = "applied"
	KeyPending   = "pending"
	KeyDBVersion = "db_version"
	// Machine-route lines only (D-218): the rate-limit key of a refused request.
	KeyClientIP = "client_ip"
	// Lane-timer DEBUG line only (D-282): the instant the lane timer is armed for.
	KeyNextRunAt = "next_run_at"
	// Scheduler lines only (D-325): the slot handled, the slot loaded from
	// schedule_runs and the next slot at boot, and whether missed slots were
	// skipped (catch-up).
	KeySlot     = "slot"
	KeyLastSlot = "last_slot"
	KeyNextSlot = "next_slot"
	KeyCatchUp  = "catch_up"
	// Housekeeping line only (D-339): rows deleted per table by one purge.
	KeyPurgedThemes = "purged_themes"
	KeyPurgedNews   = "purged_news"
	KeyPurgedJobs   = "purged_jobs"
)

type ctxKey struct{}

func New(w io.Writer, level slog.Leveler) *slog.Logger {
	return slog.New(slog.NewJSONHandler(w, &slog.HandlerOptions{
		Level:       level,
		ReplaceAttr: utcTime,
	}))
}

func utcTime(groups []string, a slog.Attr) slog.Attr {
	if len(groups) == 0 && a.Key == slog.TimeKey && a.Value.Kind() == slog.KindTime {
		a.Value = slog.TimeValue(a.Value.Time().UTC())
	}
	return a
}

func NewContext(ctx context.Context, logger *slog.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, logger)
}

func With(ctx context.Context, args ...any) context.Context {
	return NewContext(ctx, From(ctx).With(args...))
}

// From falls back to slog.Default rather than a discard logger, so a context
// that was never seeded (a wiring bug) still shows its lines.
func From(ctx context.Context) *slog.Logger {
	if logger, ok := ctx.Value(ctxKey{}).(*slog.Logger); ok && logger != nil {
		return logger
	}
	return slog.Default()
}

type requestIDKey struct{}

// WithRequestID stores the request id as a value, next to the logger
// attribute, so code that writes it somewhere (jobs.request_id) can read it back.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey{}, id)
}

// RequestID returns the id stored by WithRequestID, or "" when there is none.
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(requestIDKey{}).(string)
	return id
}
