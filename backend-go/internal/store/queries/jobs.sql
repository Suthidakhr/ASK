-- name: InsertJob :one
-- Enqueue (D-014): a duplicate kind + key returns no row instead of an error,
-- so the caller's transaction stays usable. Any other constraint still errors.
-- payload goes in as text: in exec mode (D-100) pgx sends []byte as bytea.
INSERT INTO jobs (
    kind, lane, payload, idempotency_key, max_attempts,
    run_at, sort_at, request_id, created_at, updated_at
) VALUES (
    sqlc.arg(kind), sqlc.arg(lane), sqlc.arg(payload)::text::jsonb, sqlc.arg(idempotency_key),
    sqlc.arg(max_attempts), sqlc.arg(run_at), sqlc.arg(sort_at), sqlc.narg(request_id),
    sqlc.arg(now), sqlc.arg(now)
)
ON CONFLICT (kind, idempotency_key) DO NOTHING
RETURNING id;

-- name: FinishJob :execrows
-- Writes a handler result (D-072, D-255). Only a running row is changed; the
-- caller treats 0 rows as an error. last_error is kept when no new error is given.
UPDATE jobs SET
    status      = sqlc.arg(status),
    attempts    = sqlc.arg(attempts),
    deferrals   = sqlc.arg(deferrals),
    run_at      = sqlc.arg(run_at),
    payload     = sqlc.arg(payload)::text::jsonb,
    outcome     = sqlc.narg(outcome),
    last_error  = COALESCE(sqlc.narg(last_error), last_error),
    finished_at = sqlc.narg(finished_at),
    locked_at   = NULL,
    locked_by   = NULL,
    updated_at  = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND status = 'running';

-- name: GetJob :one
-- One job row by id (tests now; operator tooling later).
SELECT * FROM jobs WHERE id = sqlc.arg(id);

-- name: ClaimJobByRunAt :one
-- Default-lane claim (D-066): the due job with the oldest run_at. SKIP LOCKED
-- makes a concurrent worker skip a row another worker is claiming instead of
-- waiting for it. now comes from the Go clock (D-262, D-274). attempts is
-- never changed here (D-072). The subquery's alias j keeps sqlc from reading
-- lane/status as ambiguous between the outer and inner jobs.
UPDATE jobs SET
    status     = 'running',
    locked_at  = sqlc.arg(now),
    locked_by  = sqlc.arg(worker),
    updated_at = sqlc.arg(now)
WHERE id = (
    SELECT j.id FROM jobs j
    WHERE j.status = 'queued' AND j.lane = sqlc.arg(lane) AND j.run_at <= sqlc.arg(now)
    ORDER BY j.run_at, j.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: ClaimJobBySortAt :one
-- Analysis-lane claim (D-066): among due jobs, the newest article first
-- (sort_at = published_at). Same locking and clock rules as ClaimJobByRunAt.
UPDATE jobs SET
    status     = 'running',
    locked_at  = sqlc.arg(now),
    locked_by  = sqlc.arg(worker),
    updated_at = sqlc.arg(now)
WHERE id = (
    SELECT j.id FROM jobs j
    WHERE j.status = 'queued' AND j.lane = sqlc.arg(lane) AND j.run_at <= sqlc.arg(now)
    ORDER BY j.sort_at DESC, j.id
    LIMIT 1
    FOR UPDATE SKIP LOCKED
)
RETURNING *;

-- name: NextJobRunAt :one
-- The lane timer's target (D-037, D-275): the earliest run_at of the lane's
-- queued jobs; NULL when there are none. Served by idx_jobs_lane_run_at.
SELECT min(run_at)::timestamptz AS next_run_at
FROM jobs
WHERE status = 'queued' AND lane = sqlc.arg(lane);

-- name: RecoverRunningJobs :many
-- Boot recovery (D-092, D-296): the single instance's previous process is
-- gone, so every running row is re-queued whatever its lease age. The lost
-- run counts one attempt, so a job that crashes the process dies after
-- max_attempts boots instead of crash-looping. run_at is kept (already due).
-- Must run before any worker of this process claims (D-297). Every SET
-- expression sees the old row, so attempts + 1 means the same in each CASE.
-- 'dead'/'failed' are jobs.StatusDead/OutcomeFailed (store does not import jobs).
UPDATE jobs SET
    status      = CASE WHEN attempts + 1 >= max_attempts THEN 'dead' ELSE 'queued' END,
    attempts    = LEAST(attempts + 1, max_attempts),
    outcome     = CASE WHEN attempts + 1 >= max_attempts THEN 'failed' ELSE NULL END,
    last_error  = 'jobs: the process stopped while this job was running (boot recovery)',
    finished_at = CASE WHEN attempts + 1 >= max_attempts THEN sqlc.arg(now)::timestamptz ELSE NULL END,
    locked_at   = NULL,
    locked_by   = NULL,
    updated_at  = sqlc.arg(now)
WHERE status = 'running'
RETURNING *;

-- name: RequeueInterruptedJob :execrows
-- Shutdown (D-093, D-295): a job cancelled by shutdown, not by its own
-- timeout, runs again at once without using an attempt. Only a running row
-- changes; the caller treats 0 rows as an error. 'interrupted' is
-- jobs.OutcomeInterrupted.
UPDATE jobs SET
    status     = 'queued',
    run_at     = sqlc.arg(now),
    outcome    = 'interrupted',
    locked_at  = NULL,
    locked_by  = NULL,
    updated_at = sqlc.arg(now)
WHERE id = sqlc.arg(id) AND status = 'running';

-- name: CountDueQueuedJobs :one
-- POST /internal/tick "remaining" (D-098): queued jobs due at now, both lanes.
-- now comes from the Go clock (D-274).
SELECT count(*) FROM jobs
WHERE status = 'queued' AND run_at <= sqlc.arg(now);

-- name: QueueStats :one
-- GET /internal/stats queue block in one row (D-098, D-358). 'deferred_budget'
-- and 'deferred_overloaded' are the Defer outcomes of Epic 6 (architecture
-- "Job results"); deferred is a subset of queued. Succeeded rows are skipped.
SELECT
    count(*) FILTER (WHERE lane = 'analysis' AND status = 'queued')  AS analysis_queued,
    count(*) FILTER (WHERE lane = 'analysis' AND status = 'running') AS analysis_running,
    count(*) FILTER (WHERE lane = 'analysis' AND status = 'dead')    AS analysis_dead,
    count(*) FILTER (WHERE lane = 'analysis' AND status = 'queued'
                     AND outcome IN ('deferred_budget', 'deferred_overloaded')) AS analysis_deferred,
    count(*) FILTER (WHERE lane = 'default' AND status = 'queued')   AS default_queued,
    count(*) FILTER (WHERE lane = 'default' AND status = 'running')  AS default_running,
    count(*) FILTER (WHERE lane = 'default' AND status = 'dead')     AS default_dead,
    count(*) FILTER (WHERE lane = 'default' AND status = 'queued'
                     AND outcome IN ('deferred_budget', 'deferred_overloaded')) AS default_deferred,
    count(*) FILTER (WHERE status = 'queued' AND outcome = 'deferred_budget')     AS deferred_budget,
    count(*) FILTER (WHERE status = 'queued' AND outcome = 'deferred_overloaded') AS deferred_overloaded,
    (min(run_at) FILTER (WHERE status = 'queued' AND run_at <= sqlc.arg(now)))::timestamptz AS oldest_due_run_at
FROM jobs
WHERE status <> 'succeeded';

-- name: LastSucceededByKind :many
-- GET /internal/stats schedules.*.last_success_at (D-358): one row per kind
-- that ever succeeded (rows are kept 14 days, D-044).
SELECT kind, max(finished_at)::timestamptz AS last_success_at
FROM jobs
WHERE status = 'succeeded'
GROUP BY kind;
