-- name: ListNews :many
-- The feed (GET /news/): one query, analysis joined in, newest first. id breaks
-- published_at ties so the order is deterministic (v1 kept insertion order).
-- With category NULL every category is listed; Postgres plans the unnamed
-- statement with the bound values, so either index is used (D-100 exec mode).
SELECT
    n.id,
    n.headline,
    n.summary,
    n.source_url,
    n.content,
    n.category,
    n.published_at,
    n.source,
    n.stock_impacts,
    n.featured,
    (a.news_id IS NOT NULL)::boolean AS has_analysis,
    a.summary          AS analysis_summary,
    a.affected_sectors AS analysis_affected_sectors,
    a.affected_stocks  AS analysis_affected_stocks,
    a.sentiment        AS analysis_sentiment,
    a.analysis_at      AS analysis_at
FROM news_items n
LEFT JOIN ai_analyses a ON a.news_id = n.id
WHERE n.published_at >= sqlc.arg(since)
  AND (sqlc.narg(category)::text IS NULL OR n.category = sqlc.narg(category)::text)
ORDER BY n.published_at DESC, n.id
LIMIT sqlc.arg(max_items);

-- name: GetNews :one
-- One article by id (GET /news/{id}), analysis joined in. No retention window:
-- v1 get_by_id returned any stored article. Same select list as ListNews, so
-- the store maps both row types with one function.
SELECT
    n.id,
    n.headline,
    n.summary,
    n.source_url,
    n.content,
    n.category,
    n.published_at,
    n.source,
    n.stock_impacts,
    n.featured,
    (a.news_id IS NOT NULL)::boolean AS has_analysis,
    a.summary          AS analysis_summary,
    a.affected_sectors AS analysis_affected_sectors,
    a.affected_stocks  AS analysis_affected_stocks,
    a.sentiment        AS analysis_sentiment,
    a.analysis_at      AS analysis_at
FROM news_items n
LEFT JOIN ai_analyses a ON a.news_id = n.id
WHERE n.id = sqlc.arg(id);

-- name: UpsertSeedNewsItem :exec
-- Dev demo seed only (SEED_DEMO_DATA=true). Re-running refreshes the row,
-- like v1 rebuilding its in-memory seed at every start; created_at is kept.
-- stock_impacts goes in as text: in exec mode (D-100) pgx sends []byte as bytea.
INSERT INTO news_items (
    id, headline, summary, source, source_url, content, content_hash,
    category, published_at, featured, stock_impacts, created_at
) VALUES (
    sqlc.arg(id), sqlc.arg(headline), sqlc.arg(summary), sqlc.arg(source),
    sqlc.arg(source_url), sqlc.arg(content), sqlc.arg(content_hash),
    sqlc.arg(category), sqlc.arg(published_at), sqlc.arg(featured),
    sqlc.arg(stock_impacts)::text::jsonb, sqlc.arg(created_at)
)
ON CONFLICT (id) DO UPDATE SET
    headline      = EXCLUDED.headline,
    summary       = EXCLUDED.summary,
    source        = EXCLUDED.source,
    source_url    = EXCLUDED.source_url,
    content       = EXCLUDED.content,
    content_hash  = EXCLUDED.content_hash,
    category      = EXCLUDED.category,
    published_at  = EXCLUDED.published_at,
    featured      = EXCLUDED.featured,
    stock_impacts = EXCLUDED.stock_impacts;

-- name: NewsIDBySourceURL :one
-- Ingest dedupe step 1 (D-062): the URL is compared exactly, as v1 did.
SELECT id FROM news_items WHERE source_url = sqlc.arg(source_url);

-- name: NewsIDByContentHash :one
-- Ingest dedupe step 2: the normalised content hash (D-049).
SELECT id FROM news_items WHERE content_hash = sqlc.arg(content_hash);

-- name: InsertNews :one
-- Ingest step 3. No conflict target: a row lost to a concurrent ingest on the
-- id, source_url or content_hash returns no row instead of an error, so the
-- transaction stays usable for the re-read (D-226). stock_impacts ('[]') and
-- analysis_tracked (false) take their column defaults.
INSERT INTO news_items (
    id, headline, summary, source, source_url, content, content_hash,
    category, published_at, featured, created_at
) VALUES (
    sqlc.arg(id), sqlc.arg(headline), sqlc.arg(summary), sqlc.arg(source),
    sqlc.arg(source_url), sqlc.arg(content), sqlc.arg(content_hash),
    sqlc.arg(category), sqlc.arg(published_at), sqlc.arg(featured), sqlc.arg(created_at)
)
ON CONFLICT DO NOTHING
RETURNING id;
