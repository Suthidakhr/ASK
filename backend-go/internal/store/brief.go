package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store/sqlc"
)

// LatestDailyBrief returns the newest brief dated from oldest to newest
// (inclusive), or an error matching domain.ErrNotFound when there is none.
func (s *Store) LatestDailyBrief(ctx context.Context, oldest, newest domain.Date) (domain.DailyBrief, error) {
	r, err := s.q.GetLatestDailyBrief(ctx, sqlc.GetLatestDailyBriefParams{Oldest: pgDate(oldest), Newest: pgDate(newest)})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.DailyBrief{}, fmt.Errorf("store: daily brief %s..%s: %w", oldest, newest, domain.ErrNotFound)
	}
	if err != nil {
		return domain.DailyBrief{}, fmt.Errorf("store: daily brief: %w", err)
	}
	briefDate, err := dateFromPG(r.BriefDate)
	if err != nil {
		return domain.DailyBrief{}, fmt.Errorf("store: daily brief: %w", err)
	}
	return domain.DailyBrief{
		BriefDate:        briefDate,
		OverallSentiment: domain.Sentiment(r.OverallSentiment),
		KeyDevelopments:  r.KeyDevelopments,
		Opportunities:    r.Opportunities,
		Risks:            r.Risks,
		GeneratedAt:      r.GeneratedAt.Time.UTC(),
	}, nil
}

// A date column carries no zone: it is built from and read into year, month
// and day, never converted (pgx represents it as midnight UTC).
func pgDate(d domain.Date) pgtype.Date {
	return pgtype.Date{Time: time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), Valid: true}
}

func dateFromPG(d pgtype.Date) (domain.Date, error) {
	if !d.Valid || d.InfinityModifier != pgtype.Finite {
		return domain.Date{}, errors.New("date is NULL or infinite")
	}
	return domain.NewDate(d.Time.Year(), d.Time.Month(), d.Time.Day())
}
