-- name: GetLatestDailyBrief :one
-- GET /daily-brief/: the newest brief dated within [oldest, newest] (the service
-- passes Bangkok yesterday and today), so one query answers "today, else
-- yesterday" and a brief dated after today is never served.
SELECT
    brief_date,
    overall_sentiment,
    key_developments,
    opportunities,
    risks,
    generated_at
FROM daily_briefs
WHERE brief_date BETWEEN sqlc.arg(oldest) AND sqlc.arg(newest)
ORDER BY brief_date DESC
LIMIT 1;

-- name: UpsertSeedDailyBrief :exec
-- Dev demo seed only (SEED_DEMO_DATA=true). Re-seeding the same date refreshes
-- the row, like v1 replacing its in-memory brief at every start; a brief written
-- by the brief job (model set) is never overwritten.
INSERT INTO daily_briefs (
    brief_date, overall_sentiment, key_developments, opportunities, risks, generated_at
) VALUES (
    sqlc.arg(brief_date), sqlc.arg(overall_sentiment), sqlc.arg(key_developments),
    sqlc.arg(opportunities), sqlc.arg(risks), sqlc.arg(generated_at)
)
ON CONFLICT (brief_date) DO UPDATE SET
    overall_sentiment = EXCLUDED.overall_sentiment,
    key_developments  = EXCLUDED.key_developments,
    opportunities     = EXCLUDED.opportunities,
    risks             = EXCLUDED.risks,
    generated_at      = EXCLUDED.generated_at
WHERE daily_briefs.model IS NULL;
