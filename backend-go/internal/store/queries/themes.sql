-- name: ListActiveThemes :many
-- GET /trends/: the active set (FR-T02, FR-T04, D-039) — not superseded and
-- newest article after the cutoff (the service passes now − 48 h), newest first.
-- theme_id breaks last_article_at ties so the order is deterministic.
SELECT
    theme_id,
    name,
    description,
    overall_sentiment,
    article_count,
    last_article_at,
    created_at,
    superseded_at
FROM themes
WHERE superseded_at IS NULL
  AND last_article_at > sqlc.arg(cutoff)
ORDER BY last_article_at DESC, theme_id;

-- name: GetTheme :one
-- GET /trends/{id}: one theme, active or not; the service decides 410.
SELECT
    theme_id,
    name,
    description,
    overall_sentiment,
    article_count,
    last_article_at,
    created_at,
    superseded_at
FROM themes
WHERE theme_id = sqlc.arg(theme_id);

-- name: ListThemeArticles :many
-- The constituents of one theme (GET /trends/{id}), analysis joined in, newest
-- first; id breaks published_at ties. Same select list as ListNews, so the
-- store maps the rows with the same function.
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
FROM theme_articles ta
JOIN news_items n ON n.id = ta.news_id
LEFT JOIN ai_analyses a ON a.news_id = n.id
WHERE ta.theme_id = sqlc.arg(theme_id)
ORDER BY n.published_at DESC, n.id;

-- name: InsertTheme :exec
-- Writes one theme row as given. Until the themes job (Epic 7, Story 7.2) computes the
-- server-side fields, only the integration-test helper calls it (D-081).
INSERT INTO themes (
    theme_id, name, description, overall_sentiment, article_count,
    last_article_at, created_at, superseded_at, run_date, model, prompt_version
) VALUES (
    sqlc.arg(theme_id), sqlc.arg(name), sqlc.arg(description), sqlc.arg(overall_sentiment),
    sqlc.arg(article_count), sqlc.arg(last_article_at), sqlc.arg(created_at),
    sqlc.narg(superseded_at), sqlc.arg(run_date), sqlc.narg(model), sqlc.narg(prompt_version)
);

-- name: InsertThemeArticle :exec
-- Links one constituent article to a theme (see InsertTheme).
INSERT INTO theme_articles (theme_id, news_id) VALUES (sqlc.arg(theme_id), sqlc.arg(news_id));
