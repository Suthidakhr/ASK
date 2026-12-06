// Package pipeline holds one job handler per kind (architecture "pipeline/"): each turns a claimed job into a service call and a jobs.Result.
package pipeline

import (
	"context"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// Purger is service.Housekeeping.Purge.
type Purger interface {
	Purge(ctx context.Context) (domain.PurgeCounts, error)
}

const outcomePurged = "purged"

// Housekeeping handles the daily housekeeping job (D-339).
type Housekeeping struct{ purger Purger }

func NewHousekeeping(p Purger) *Housekeeping { return &Housekeeping{purger: p} }

// Handle is the housekeeping jobs.Handler (pass h.Handle to the registry).
// A failed purge rolled back as a whole, so a retry starts clean. The payload
// is not read: the purge is relative to now, not to the slot (D-337).
func (h *Housekeeping) Handle(ctx context.Context, _ jobs.Job) jobs.Result {
	c, err := h.purger.Purge(ctx)
	if err != nil {
		return jobs.Retry(err) // the lane logs it: job retry scheduled / job dead
	}
	logx.From(ctx).Info("housekeeping purged",
		logx.KeyPurgedThemes, c.Themes, logx.KeyPurgedNews, c.News, logx.KeyPurgedJobs, c.Jobs)
	return jobs.Done(outcomePurged)
}
