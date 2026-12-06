-- name: DeleteExpiredThemes :execrows
-- Housekeeping (D-044, FR-T04): themes archived more than 7 days ago —
-- superseded before superseded_before, or archived by age (newest article
-- 48 h old) before the cutoff, i.e. last_article_at < last_article_before.
-- An active theme never matches. theme_articles rows go by ON DELETE CASCADE.
DELETE FROM themes
WHERE superseded_at < sqlc.arg(superseded_before)
   OR last_article_at < sqlc.arg(last_article_before);

-- name: DeleteExpiredNews :execrows
-- Housekeeping (D-044): articles published more than 30 days ago; their
-- ai_analyses and theme_articles rows go by ON DELETE CASCADE. Served by
-- idx_news_items_published_at.
DELETE FROM news_items
WHERE published_at < sqlc.arg(published_before);

-- name: DeleteFinishedJobs :execrows
-- Housekeeping (D-044, D-338): jobs finished more than 14 days ago. Only
-- succeeded/dead rows: a queued row may carry an old finished_at after a
-- manual re-queue. 'succeeded'/'dead' are jobs.StatusSucceeded/StatusDead
-- (store does not import jobs).
DELETE FROM jobs
WHERE status IN ('succeeded', 'dead')
  AND finished_at < sqlc.arg(finished_before);
