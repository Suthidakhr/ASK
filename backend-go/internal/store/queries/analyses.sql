-- name: UpsertSeedAnalysis :exec
-- Dev demo seed only. Stored as source 'webhook' (an analysis not produced by
-- our worker): never re-analysed, never counted in the 5-min metric.
INSERT INTO ai_analyses (
    news_id, summary, affected_sectors, affected_stocks, sentiment,
    analysis_at, source, created_at, updated_at
) VALUES (
    sqlc.arg(news_id), sqlc.arg(summary), sqlc.arg(affected_sectors)::text[],
    sqlc.arg(affected_stocks)::text[], sqlc.arg(sentiment), sqlc.arg(analysis_at),
    'webhook', sqlc.arg(now), sqlc.arg(now)
)
ON CONFLICT (news_id) DO UPDATE SET
    summary              = EXCLUDED.summary,
    affected_sectors     = EXCLUDED.affected_sectors,
    affected_stocks      = EXCLUDED.affected_stocks,
    sentiment            = EXCLUDED.sentiment,
    analysis_at          = EXCLUDED.analysis_at,
    source               = EXCLUDED.source,
    model                = NULL,
    prompt_version       = NULL,
    input_truncated      = false,
    input_original_chars = NULL,
    updated_at           = EXCLUDED.updated_at;
