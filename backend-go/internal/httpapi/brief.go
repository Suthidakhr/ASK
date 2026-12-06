package httpapi

import (
	"context"
	"errors"
	"net/http"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// BriefReader is what the daily-brief route needs; *service.Brief implements it.
type BriefReader interface {
	Current(ctx context.Context) (brief domain.DailyBrief, fallback bool, err error)
}

const noDailyBrief = "No daily brief available"

// GET /daily-brief/ (v1 routers/daily_brief.py get_daily_brief): today's brief
// (Bangkok date), else yesterday's with is_fallback true, else 404.
func handleGetDailyBrief(briefs BriefReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		brief, fallback, err := briefs.Current(r.Context())
		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(w, r, http.StatusNotFound, noDailyBrief)
		case err != nil:
			writeServiceError(w, r, "get daily brief failed", err)
		default:
			writeJSON(w, r, http.StatusOK, dailyBriefDTO(brief, fallback))
		}
	}
}
