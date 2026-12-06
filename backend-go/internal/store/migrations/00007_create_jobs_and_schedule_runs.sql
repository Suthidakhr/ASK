-- +goose Up
-- jobs: the durable job queue (architecture schema table, D-044, D-066, D-072).
-- One row per unit of background work; UNIQUE(kind, idempotency_key) makes a
-- duplicate enqueue a no-op (NFR-R01, D-014). Timestamps come from the Go
-- clock, so they have no database default (D-262).
CREATE TABLE jobs (
    id              bigserial   PRIMARY KEY,
    kind            text        NOT NULL,
    lane            text        NOT NULL,
    payload         jsonb       NOT NULL,
    idempotency_key text        NOT NULL,
    status          text        NOT NULL DEFAULT 'queued',
    attempts        integer     NOT NULL DEFAULT 0,
    max_attempts    integer     NOT NULL,
    deferrals       integer     NOT NULL DEFAULT 0,
    run_at          timestamptz NOT NULL,
    sort_at         timestamptz NOT NULL,
    locked_at       timestamptz NULL,
    locked_by       text        NULL,
    last_error      text        NULL,
    outcome         text        NULL,
    request_id      text        NULL,
    created_at      timestamptz NOT NULL,
    updated_at      timestamptz NOT NULL,
    finished_at     timestamptz NULL,
    CONSTRAINT uq_jobs_kind_idempotency_key UNIQUE (kind, idempotency_key),
    CONSTRAINT ck_jobs_status CHECK (status IN ('queued', 'running', 'succeeded', 'dead')),
    CONSTRAINT ck_jobs_lane CHECK (lane IN ('analysis', 'default')),
    CONSTRAINT ck_jobs_payload_object CHECK (jsonb_typeof(payload) = 'object'),
    CONSTRAINT ck_jobs_max_attempts CHECK (max_attempts >= 1),
    CONSTRAINT ck_jobs_attempts CHECK (attempts >= 0 AND attempts <= max_attempts),
    CONSTRAINT ck_jobs_deferrals CHECK (deferrals >= 0)
);

-- Claim order per lane (D-066): default lane by run_at, analysis lane newest article first.
CREATE INDEX idx_jobs_lane_run_at ON jobs (lane, run_at) WHERE status = 'queued';
CREATE INDEX idx_jobs_lane_sort_at ON jobs (lane, sort_at DESC) WHERE status = 'queued';

-- schedule_runs: the last enqueued slot per schedule, for catch-up after a
-- sleep or redeploy (D-012). A row exists only once a slot was enqueued.
CREATE TABLE schedule_runs (
    schedule_name    text        PRIMARY KEY,
    last_slot        timestamptz NOT NULL,
    last_enqueued_at timestamptz NOT NULL
);

-- +goose Down
DROP TABLE schedule_runs;
DROP TABLE jobs;
