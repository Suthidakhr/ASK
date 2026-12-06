package service

import (
	"context"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// BriefStore is what Brief needs from the database; *store.Store implements it.
type BriefStore interface {
	LatestDailyBrief(ctx context.Context, oldest, newest domain.Date) (domain.DailyBrief, error)
}

type Brief struct {
	store BriefStore
	clock clock.Clock
}

func NewBrief(s BriefStore, c clock.Clock) *Brief {
	return &Brief{store: s, clock: c}
}

// Current returns today's brief, today being the Bangkok calendar date (D-054),
// with fallback false; else yesterday's (Bangkok) with fallback true; else an
// error matching domain.ErrNotFound. Only yesterday is a fallback: after two
// days without a brief there is none (D-054 ⏳ OWNER, readiness M-4).
func (b *Brief) Current(ctx context.Context) (brief domain.DailyBrief, fallback bool, err error) {
	today := bangkokDate(b.clock.Now())
	brief, err = b.store.LatestDailyBrief(ctx, today.AddDays(-1), today)
	if err != nil {
		return domain.DailyBrief{}, false, fmt.Errorf("service: daily brief: %w", err)
	}
	return brief, brief.BriefDate != today, nil
}

// bangkokDate is the calendar date in Asia/Bangkok at instant t; the brief's
// "today" (v1 daily_brief.py used UTC+7 too).
func bangkokDate(t time.Time) domain.Date {
	return domain.DateOf(t.In(clock.Bangkok))
}
