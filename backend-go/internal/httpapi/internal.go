package httpapi

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// TickRunner is POST /internal/tick's service; *service.Ticker implements it.
type TickRunner interface {
	Tick(ctx context.Context) (domain.TickResult, error)
	MaxWait() time.Duration
}

// StatsReader is GET /internal/stats's service; *service.Stats implements it.
type StatsReader interface {
	Get(ctx context.Context) (domain.Stats, error)
}

const (
	// tickWriteMargin is added to TICK_MAX_SECONDS for the tick's own write
	// deadline: the final count and the response still fit (D-091).
	tickWriteMargin = 15 * time.Second
	// statsTimeout bounds the three stats queries.
	statsTimeout = 5 * time.Second
)

// handleTick is POST /internal/tick: synchronous, so it alone extends the
// server's 30 s WriteTimeout to TICK_MAX_SECONDS + 15 s (D-091).
// Java comparison: a DeferredResult timeout raised for one controller method
// instead of the connector's connectionTimeout.
func handleTick(tick TickRunner, now func() time.Time) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		start := now()
		if err := http.NewResponseController(w).SetWriteDeadline(start.Add(tick.MaxWait() + tickWriteMargin)); err != nil {
			logx.From(r.Context()).Warn("tick write deadline not extended", logx.KeyErr, err)
		}
		res, err := tick.Tick(r.Context())
		if err != nil {
			if errors.Is(err, domain.ErrShuttingDown) {
				logx.From(r.Context()).Info("tick refused: shutting down")
				writeError(w, r, http.StatusServiceUnavailable, "Service Unavailable")
				return
			}
			writeServiceError(w, r, "tick failed", err)
			return
		}
		writeJSON(w, r, http.StatusOK, toTickResponse(res))
	}
}

// handleStats is GET /internal/stats (D-098, D-358). Each call wakes the
// database: operator-only, never point a health check at it.
func handleStats(stats StatsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), statsTimeout)
		defer cancel()
		st, err := stats.Get(ctx)
		if err != nil {
			writeServiceError(w, r, "stats failed", err)
			return
		}
		writeJSON(w, r, http.StatusOK, toStatsResponse(st))
	}
}

func toTickResponse(t domain.TickResult) tickResponse {
	return tickResponse{Enqueued: t.Enqueued, Processed: t.Processed, Remaining: t.Remaining, StoppedBy: t.StoppedBy}
}

// toStatsResponse formats the stats. articles and claude are placeholders with
// the pinned key set: 5.3 fills ingested_24h, 6.5 the analysed_* figures,
// 6.3a/6.3b the ai flag and claude.* (D-358).
func toStatsResponse(s domain.Stats) statsResponse {
	schedules := make(map[string]scheduleDTO, len(s.Schedules))
	for _, st := range s.Schedules {
		schedules[st.Name] = scheduleDTO{LastSlot: optTimestamp(st.LastSlot), LastSuccessAt: optTimestamp(st.LastSuccessAt)}
	}
	q := s.Queue
	return statsResponse{
		Version:     apiVersion,
		AI:          "disabled",
		GeneratedAt: domain.NewTimestamp(s.GeneratedAt),
		Queue: statsQueue{
			Lanes: statsLanes{
				Analysis: laneCountsDTO(q.Analysis),
				Default:  laneCountsDTO(q.Default),
			},
			OldestQueuedAgeSeconds: s.OldestQueuedAgeSeconds,
			DeferredByOutcome:      deferredDTO{DeferredBudget: q.DeferredBudget, DeferredOverloaded: q.DeferredOverloaded},
		},
		Schedules: schedules,
		Articles:  articlesDTO{},
		Claude:    claudeDTO{},
	}
}

func optTimestamp(t *time.Time) *domain.Timestamp {
	if t == nil {
		return nil
	}
	ts := domain.NewTimestamp(*t)
	return &ts
}
