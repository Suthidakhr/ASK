-- name: UpsertWebhookAnalysis :exec
-- POST /webhooks/ai-analysis and the dev demo seed (D-237). Stored as source
-- 'webhook' (an analysis not produced by our worker): it replaces any existing
-- analysis, also a worker one, and is never re-analysed. created_at is kept on
-- update; analysis_at is the caller's (D-096).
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

-- name: LockNewsForAnalysis :one
-- Attach step 1 (D-236, D-244): locks the article row until the transaction
-- ends; a concurrent attach for the same article waits here. No row: unknown
-- article. The analysis check must be the NEXT statement: under READ COMMITTED
-- a statement keeps the snapshot it started with, so an EXISTS in this one
-- would miss the analysis the other attach committed while we waited.
SELECT id FROM news_items WHERE id = sqlc.arg(id) FOR UPDATE;

-- name: NewsHasAnalysis :one
-- Attach step 2: run after LockNewsForAnalysis, so it sees a concurrent
-- attach's committed analysis (D-244).
SELECT EXISTS (SELECT 1 FROM ai_analyses WHERE news_id = sqlc.arg(news_id)) AS has_analysis;
