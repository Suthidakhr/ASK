---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.1: Jobs schema, enqueue-in-transaction and job results

Status: done

<!-- ASK v2 story. Sprint key: v2-4-1-jobs-schema-enqueue-in-transaction-and-job-results (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want background jobs stored durably and enqueued atomically with the data that causes them,
so that no job is lost or duplicated when the process restarts (transactional outbox).

**Implements:** D-014, D-037 🔁 D-066, D-072, D-044, D-106 · **Requirements:** NFR-R01, AR9, AR10 · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-252…D-265 · **Closes deferred items:** DW-29 (`WithTx` commit/rollback contexts) · **Touches:** DW-64 (migration number; architecture text still lags — not edited here)

## Acceptance Criteria

1. **Schema (D-044, D-252, D-262).** New migration `internal/store/migrations/00007_create_jobs_and_schedule_runs.sql` (00006 is taken by `00006_add_news_items_stock_impacts_check.sql`, D-229) creates `jobs` and `schedule_runs` exactly as in Task 1.1: every architecture column (`lane`, `deferrals`, `sort_at`, `outcome`, `request_id`, …), `uq_jobs_kind_idempotency_key UNIQUE (kind, idempotency_key)`, partial indexes `idx_jobs_lane_run_at ON jobs (lane, run_at) WHERE status = 'queued'` and `idx_jobs_lane_sort_at ON jobs (lane, sort_at DESC) WHERE status = 'queued'`, and the CHECKs listed. A working `Down` drops both tables. The migrate integration test expects 7 migrations; up → down to 0 → up passes.
2. **Enqueue in the caller's transaction (D-014, D-066, D-253).** `(*jobs.Queue).Enqueue(ctx, tx store.Tx, spec jobs.Spec) (inserted bool, err error)` called inside `store.WithTx`: inserts one row with `INSERT … ON CONFLICT (kind, idempotency_key) DO NOTHING`, lane derived from the kind, `status='queued'`, `attempts=0`, `deferrals=0`, `request_id` = the request id carried in `ctx` (NULL when none), and — only when a row was inserted — registers `tx.AfterCommit` that notifies that lane. After COMMIT the lane's notify channel is closed; after a ROLLBACK there is no row and no notify. A duplicate (same kind + key, in the same or a later transaction) returns `(false, nil)`, writes nothing, registers no hook. Two concurrent transactions enqueuing the same kind + key → exactly one row, both return `nil` error.
3. **Payloads and keys (D-254).** `internal/jobs/payloads.go`: payloads are versioned and carry ids only — `{"v":1,"news_id":"<id>"}` for `analyze_article`, `{"v":1,"slot":"<RFC3339 UTC>"}` for the scheduled kinds; key builders produce exactly `slot:<RFC3339 UTC>` (e.g. `slot:2026-06-22T02:30:00Z`), `news:<id>:prompt:<version>`, `date:<YYYY-MM-DD>` (Bangkok date of the slot). Kind → lane: `analyze_article` → `analysis`; `ingest_news`, `daily_brief`, `cluster_themes`, `housekeeping` → `default`; an unknown kind is refused by `Enqueue` (error, the caller's tx rolls back). Max attempts per kind: ingest 3, analyze 5, brief 5, themes 5, housekeeping 3. Unit tests assert the exact strings and bytes.
4. **Job results (D-072, D-106, D-255).** `internal/jobs/result.go` defines `Done(outcome)`, `Retry(err)`, `RetryWith(err, patch)`, `Defer(until, outcome)`, `Permanent(err)`; `(*jobs.Queue).Finish(ctx, job, result)` writes exactly the transition table in Dev Notes ("Result → row transition") to the row, only if the row is still `running`. Attempts exhausted → `dead` (outcome `failed`). Each `Defer` increments `deferrals` first; if the new value `>= JOB_MAX_DEFERRALS` (default 50) the job is `dead` with outcome `deferral_limit` instead of rescheduled — unit test: 49th deferral → `queued`, 50th → `dead`. Deferrals never touch `attempts`.
5. **Backoff (D-256).** Full jitter, base 30 s, cap 30 min: after the n-th failed attempt the delay is uniform in `[0, min(30 min, 30 s × 2^(n−1)))`. A unit test with a seeded `math/rand/v2` source checks the bounds per attempt (1…10 and a large n) and the exact ceilings.
6. **Request id in context (D-258).** `logx.WithRequestID(ctx, id)` / `logx.RequestID(ctx) string`; the request-id middleware sets it next to the logger attribute, so every handler ctx carries it. Unit tests in `logx` and `httpapi`.
7. **`WithTx` hardening (DW-29, D-260).** COMMIT and ROLLBACK run on `context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)`, so a caller cancel after `fn` returned nil cannot report a failure for a transaction the server committed (which would also skip the notify hook). Integration test: ctx cancelled at the end of `fn` → `WithTx` returns nil, the row is committed, hooks ran. All existing `tx_test.go` tests stay green. Nested `WithTx` stays forbidden (doc comment).
8. **Config (D-261).** `JOB_MAX_DEFERRALS`: integer 1–1000, default 50, invalid → boot fails naming the variable; added to `internal/config` (+ `fields()`), `config_test.go`, `backend-go/.env.example`, the README configuration table and the debugging guide §1 "Environment variables" table. It is wired into `main.go` by Story 4.3 (no Queue is constructed in `main.go` by this story).
9. **Scope (D-265).** No claim query, worker loop, timer, budget hook (4.2); no boot recovery, `interrupted` re-queue, handler registry or `main.go` wiring (4.3); no scheduler or `schedule_runs` queries (4.4); no purge (4.5); no `/internal/*` routes or stats (4.6); no `noop` kind (4.7); no Epic 4 guide chapter (4.8); no enqueue from `service.News.Ingest` (6.5). No new dependency, no change under `backend/` or `frontend/`, no route change (so `docs/api.md` is untouched).

## Tasks / Subtasks

- [x] **Task 1 — migration and queries (AC 1, 2, 4)**
  - [x] 1.1 `internal/store/migrations/00007_create_jobs_and_schedule_runs.sql`:
    ```sql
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
    ```
    No `kind` CHECK (Story 4.7 adds `noop`; Go refuses unknown kinds). No `finished_at` index (small table; 4.5 revisits only if its plan needs one).
  - [x] 1.2 `internal/store/queries/jobs.sql` (then `make generate`, commit `internal/store/sqlc/jobs.sql.go` + `models.go`; `sqlc diff` clean). `payload` goes in as text: in exec mode (D-100) pgx sends `[]byte` as bytea — same trick as `UpsertSeedNewsItem`:
    ```sql
    -- name: InsertJob :one
    -- Enqueue (D-014): a duplicate kind + key returns no row instead of an error,
    -- so the caller's transaction stays usable. Any other constraint still errors.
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
    ```
    If sqlc rejects reusing `sqlc.arg(now)` twice, use `now` once and `sqlc.arg(now)` for `updated_at` via a second name — keep both columns equal.
  - [x] 1.3 New `internal/store/jobs.go` (pgx/sqlc types never leave `store`):
    ```go
    // NewJob is one jobs row to insert. Payload is a JSON object. RequestID "" → NULL.
    type NewJob struct {
        Kind, Lane, IdempotencyKey string
        Payload                    []byte
        MaxAttempts                int
        RunAt, SortAt, Now         time.Time
        RequestID                  string
    }
    // JobUpdate is a handler result to write. Outcome "" → NULL; LastError "" → keep
    // the stored value; FinishedAt zero → NULL.
    type JobUpdate struct {
        ID                  int64
        Status              string
        Attempts, Deferrals int
        RunAt               time.Time
        Payload             []byte
        Outcome, LastError  string
        FinishedAt, Now     time.Time
    }
    // Job is a full jobs row; nullable columns are pointers.
    type Job struct {
        ID                                int64
        Kind, Lane, IdempotencyKey, Status string
        Payload                           []byte
        Attempts, MaxAttempts, Deferrals  int
        RunAt, SortAt, CreatedAt, UpdatedAt time.Time
        LockedAt, FinishedAt              *time.Time
        LockedBy, LastError, Outcome, RequestID *string
    }
    func (s *Store) InsertJob(ctx context.Context, t Tx, j NewJob) (id int64, inserted bool, err error) // ErrNoRows → (0, false, nil)
    func (s *Store) FinishJob(ctx context.Context, u JobUpdate) error  // 0 rows → fmt.Errorf("store: finish job %d: not running: %w", id, domain.ErrConflict)
    func (s *Store) GetJob(ctx context.Context, id int64) (Job, error) // ErrNoRows → wraps domain.ErrNotFound
    ```
    `InsertJob` runs on `s.q.WithTx(t.conn())`; `FinishJob`/`GetJob` on `s.q` (pool). `int` → `int32` through one small helper that returns an error when out of range (gosec G115; pattern of `ListNews`). Payload passed as `string(j.Payload)`. Errors wrapped `store: insert job %s/%s: %w` etc.
- [x] **Task 2 — `WithTx` hardening (AC 7, DW-29)** in `internal/store/tx.go`
  - [x] 2.1 Add `const txEndTimeout = 10 * time.Second`. COMMIT: `cctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), txEndTimeout); defer cancel(); raw.Commit(cctx)`. ROLLBACK in the deferred func: same construction (replaces the bare `context.WithoutCancel(ctx)`). `BEGIN` and `fn` keep the caller's ctx. Extend the doc comment: once `fn` returns nil the commit is attempted even if `ctx` was cancelled meanwhile; never call `WithTx` inside `fn` (pool `MaxConns=4`); a panicking hook still skips later hooks (D-150).
  - [x] 2.2 `tx_test.go` (integration): `TestWithTxCommitsAfterCallerCancel` — inside `fn` insert a probe row and register a hook, then `cancel()` the ctx and return nil → `WithTx` returns nil, hook ran once, row count 1. Existing four tests unchanged and green.
- [x] **Task 3 — request id in ctx (AC 6)**
  - [x] 3.1 `internal/logx/logx.go`: `type requestIDKey struct{}`; `func WithRequestID(ctx context.Context, id string) context.Context`; `func RequestID(ctx context.Context) string` ("" when absent). Test in `logx_test.go` (set → read; absent → "").
  - [x] 3.2 `internal/httpapi/middleware.go` `requestID`: `ctx := logx.NewContext(r.Context(), base.With(logx.KeyRequestID, id)); ctx = logx.WithRequestID(ctx, id)`. Extend `TestRequestIDValidation` (or a new test) so the inner handler asserts `logx.RequestID(r.Context())` equals the echoed header, for both an accepted incoming id and a generated one.
- [x] **Task 4 — config (AC 8)**
  - [x] 4.1 `internal/config/config.go`: `envJobMaxDeferrals = "JOB_MAX_DEFERRALS"`, `defaultJobMaxDeferrals = 50`, field `JobMaxDeferrals int \`env:"JOB_MAX_DEFERRALS"\`` (comment: the deferral count that kills a job, D-106), `parseJobMaxDeferrals` (pattern of `parseRetentionDays`: "" → 50; integer 1–1000 else `must be an integer from 1 to 1000, got %q`), add to `fields()`. Tests: default, override, `0`, `1001`, `abc`, and the existing "every field listed in fields()" test passes.
  - [x] 4.2 `.env.example`: a commented `JOB_MAX_DEFERRALS=50` block ("a job deferred this many times (Claude overload or budget, Epic 6) becomes dead with outcome deferral_limit; integer 1-1000; default 50"). README config table row; debugging guide §1 env table row (`JOB_MAX_DEFERRALS` | `50` | an integer from 1 to 1000; the 50th deferral marks the job `dead`, outcome `deferral_limit` (Epic 4)).
- [x] **Task 5 — package `internal/jobs` (AC 2–5)** — new package; package doc comment in `queue.go`: `// Package jobs is the durable job queue: rows in PostgreSQL, enqueued inside the caller's transaction, lanes woken only after COMMIT. It knows nothing about news.`
  - [x] 5.1 `payloads.go`:
    ```go
    type Kind string
    type Lane string
    const (
        KindIngestNews     Kind = "ingest_news"
        KindAnalyzeArticle Kind = "analyze_article"
        KindDailyBrief     Kind = "daily_brief"
        KindClusterThemes  Kind = "cluster_themes"
        KindHousekeeping   Kind = "housekeeping"
        LaneAnalysis Lane = "analysis"
        LaneDefault  Lane = "default"
    )
    func LaneOf(k Kind) (Lane, bool)
    func SlotKey(slot time.Time) string                 // "slot:" + slot.UTC().Format(time.RFC3339)
    func NewsPromptKey(newsID, promptVersion string) string // "news:" + id + ":prompt:" + version
    func DateKey(slot time.Time) string                 // "date:" + slot.In(clock.Bangkok).Format(time.DateOnly)
    type AnalyzeArticlePayload struct { V int `json:"v"`; NewsID string `json:"news_id"` }
    type SlotPayload struct { V int `json:"v"`; Slot time.Time `json:"slot"` } // Slot stored as UTC
    func IngestNews(slot time.Time) Spec                // key SlotKey, RunAt slot, max 3
    func AnalyzeArticle(newsID, promptVersion string, publishedAt time.Time) Spec // key NewsPromptKey, RunAt zero (= now), SortAt publishedAt, max 5
    func DailyBrief(slot time.Time) Spec                // key DateKey, RunAt slot, max 5
    func ClusterThemes(slot time.Time) Spec             // key DateKey, RunAt slot, max 5
    func Housekeeping(slot time.Time) Spec              // key DateKey, RunAt slot, max 3
    func DecodeAnalyzeArticle(j Job) (AnalyzeArticlePayload, error) // error if v != 1 or news_id == ""
    func DecodeSlot(j Job) (SlotPayload, error)                    // error if v != 1 or slot zero
    ```
    `payloadVersion = 1`. No `retry_with_more_tokens` field yet (Epic 6 adds it; `RetryWith` already merges any key). Overlapping FR-N01 slots collapse because both are `ingest_news` with the same `SlotKey` (Story 4.4 relies on it).
  - [x] 5.2 `backoff.go`: `const backoffBase = 30 * time.Second; backoffCap = 30 * time.Minute`; `func backoffCeiling(attempt int) time.Duration` (attempt < 1 treated as 1; double from base without overflow, stop at cap); `func backoff(attempt int, randN func(int64) int64) time.Duration { return time.Duration(randN(int64(backoffCeiling(attempt)))) }`.
  - [x] 5.3 `result.go`:
    ```go
    type Status string // StatusQueued "queued", StatusRunning "running", StatusSucceeded "succeeded", StatusDead "dead"
    const (
        OutcomeFailed        = "failed"         // Permanent, or Retry with attempts exhausted
        OutcomeDeferralLimit = "deferral_limit" // D-106
    )
    type Handler func(ctx context.Context, job Job) Result
    type Result struct { kind resultKind; outcome string; err error; until time.Time; patch map[string]any }
    func Done(outcome string) Result
    func Retry(err error) Result
    func RetryWith(err error, patch map[string]any) Result
    func Defer(until time.Time, outcome string) Result
    func Permanent(err error) Result
    // Transition is the row state a result produces (also what the 4.2 loop logs).
    type Transition struct {
        Status              Status
        Attempts, Deferrals int
        RunAt               time.Time
        Payload             json.RawMessage
        Outcome             string    // "" → NULL
        LastError           string    // "" → keep stored value
        FinishedAt          time.Time // zero → NULL
    }
    func next(job Job, r Result, now time.Time, maxDeferrals int, randN func(int64) int64) (Transition, error)
    ```
    `next` implements the transition table exactly; it returns an error only when a `RetryWith` patch cannot be merged (payload not a JSON object / patch not marshalable). Zero `Result{}` → handled as `Permanent(errors.New("jobs: handler returned no result"))`. `sanitizeError(err) string`: `err == nil` → `"unspecified error"`; `strings.ToValidUTF8(s, "�")`, remove `\x00`, truncate to 1024 bytes on a rune boundary (D-257). `mergePayload(raw, patch)`: unmarshal into `map[string]json.RawMessage`, set each patch key (marshalled), marshal back (keys sorted — fine).
  - [x] 5.4 `lane.go` (Story 4.2 adds the worker loop to this file):
    ```go
    // notifier is a broadcast: Notify closes the current channel and replaces it, so
    // every worker waiting on the old channel wakes. Never send on it (project-context).
    type notifier struct { mu sync.Mutex; ch chan struct{} }
    func newNotifier() *notifier
    func (n *notifier) Notify()
    func (n *notifier) C() <-chan struct{}
    ```
  - [x] 5.5 `queue.go`:
    ```go
    // Store is what Queue needs from the database; *store.Store implements it (D-077 style, consumer-defined).
    type Store interface {
        InsertJob(ctx context.Context, tx store.Tx, j store.NewJob) (id int64, inserted bool, err error)
        FinishJob(ctx context.Context, u store.JobUpdate) error
    }
    type Spec struct {
        Kind        Kind
        Key         string
        Payload     any       // marshalled to a JSON object with "v" >= 1
        RunAt       time.Time // zero → clock now
        SortAt      time.Time // zero → RunAt
        MaxAttempts int
    }
    // Job is a claimed job as handlers see it.
    type Job struct {
        ID                               int64
        Kind                             Kind
        Lane                             Lane
        Key                              string
        Payload                          json.RawMessage
        Attempts, MaxAttempts, Deferrals int
        RunAt                            time.Time
        RequestID                        string
    }
    type Queue struct {
        store        Store
        clock        clock.Clock
        maxDeferrals int
        randN        func(int64) int64 // rand.Int64N (math/rand/v2, goroutine-safe); tests inject a seeded source
        notifiers    map[Lane]*notifier
    }
    func NewQueue(s Store, c clock.Clock, maxDeferrals int) *Queue
    func (q *Queue) Enqueue(ctx context.Context, tx store.Tx, spec Spec) (inserted bool, err error)
    func (q *Queue) Finish(ctx context.Context, job Job, r Result) (Transition, error)
    func (q *Queue) Notify(l Lane)                    // unknown lane: no-op
    func (q *Queue) Notified(l Lane) <-chan struct{}  // the channel the next Notify closes; nil for an unknown lane
    func JobFromRow(r store.Job) (Job, error)        // error on unknown kind/lane; NULL request_id → ""
    func logContext(ctx context.Context, j Job) context.Context // logx.With(job_id, job_kind, lane, attempt = Attempts+1, request_id if set)
    ```
    - `Enqueue` = `q.prepare(ctx, spec) (store.NewJob, Lane, error)` (pure: lane via `LaneOf` — unknown → `fmt.Errorf("jobs: enqueue: unknown kind %q", k)`; `Key == ""` → error; `MaxAttempts < 1` → error; payload marshal + must decode as an object whose `"v"` is an integer ≥ 1; `now := q.clock.Now()` once; RunAt/SortAt defaults; `RequestID: logx.RequestID(ctx)`) → `q.store.InsertJob(ctx, tx, nj)` → if inserted: `tx.AfterCommit(func() { q.Notify(lane); logx.From(ctx).Debug("job enqueued", logx.KeyJobID, id, logx.KeyJobKind, kind, logx.KeyLane, lane) })`. Errors wrapped `jobs: enqueue %s: %w`. No log on duplicate.
    - `Finish`: `tr, err := next(job, r, q.clock.Now(), q.maxDeferrals, q.randN)` → `q.store.FinishJob(ctx, store.JobUpdate{…})` → log (ctx is expected to carry the job attributes from `logContext`; Finish adds only `outcome` and `err`): queued after Retry/RetryWith → WARN `job retry scheduled`; queued after Defer → WARN `job deferred`; dead → ERROR `job dead`; succeeded → no line (the INFO finish line with `duration_ms` is Story 4.2's). Return `tr`.
    - Production `randN` line: if golangci-lint (gosec G404) flags it, add `//nolint:gosec // G404: retry jitter, not a secret`.
- [x] **Task 6 — unit tests (`t.Parallel()`, table-driven, failure modes first) (AC 3–5)**
  - [x] 6.1 `payloads_test.go`: `SlotKey(time.Date(2026,6,22,9,30,0,0,clock.Bangkok))` = `slot:2026-06-22T02:30:00Z`; `NewsPromptKey("abc","3")` = `news:abc:prompt:3`; `DateKey(2026-06-21T17:30:00Z)` = `date:2026-06-22` and `DateKey(2026-06-21T16:59:59Z)` = `date:2026-06-21` (Bangkok midnight edge); `LaneOf` for all five kinds + unknown → false; each builder's Kind/Key/MaxAttempts/RunAt/SortAt and `json.Marshal(spec.Payload)` bytes exactly `{"v":1,"news_id":"n1"}` / `{"v":1,"slot":"2026-06-22T02:30:00Z"}` (slot given in Bangkok time still encodes `Z`); a 30-min slot and a 2-h slot at the same instant give the same `IngestNews` key; decoders reject `v:2`, empty id, zero slot.
  - [x] 6.2 `backoff_test.go`: ceilings 1→30s, 2→1m, 3→2m, 4→4m, 5→8m, 6→16m, 7→30m, 100→30m, 0 and −1 → 30s; with `rand.New(rand.NewPCG(1, 2)).Int64N` 1000 draws per attempt 1…10 all in `[0, ceiling)`; `randN = func(n int64) int64 { return n - 1 }` gives ceiling − 1 ns; `return 0` gives 0.
  - [x] 6.3 `result_test.go` (calls `next`; fixed `now`; job with Attempts/MaxAttempts/Deferrals/RunAt/Payload set): every row of the transition table; Retry max 3: attempts 1 → queued 2, attempts 2 → dead 3 (`failed`, FinishedAt now); Retry on a job already at `attempts == max` (manual re-queue without reset) → dead with attempts still == max (CHECK-safe); Permanent at 0 → dead 1; Defer with Deferrals 48 → queued 49, `run_at = until`, attempts unchanged; Deferrals 49 → dead 50 `deferral_limit`; maxDeferrals 1 → first Defer kills; RetryWith adds `retry_with_more_tokens`, keeps `v` and `news_id`, overrides an existing key, and is kept on a dead job; Done keeps RunAt/Payload/LastError(""); zero Result → dead `failed` with `jobs: handler returned no result`; `sanitizeError`: nil, NUL, invalid UTF-8, 2000-byte Thai string truncated ≤ 1024 bytes and valid UTF-8.
  - [x] 6.4 `lane_test.go`: `C()` before `Notify` is closed after it; the new `C()` is open; 50 goroutines waiting on one `C()` all wake from one `Notify` (WaitGroup, `-race`); `Notify` twice without waiters does not panic.
  - [x] 6.5 `queue_test.go`: `prepare` — unknown kind, empty key, MaxAttempts 0, payload not an object (`[]`, `"x"`), missing `v`, `v:0` → errors; RunAt zero → clock now, SortAt zero → RunAt, explicit SortAt kept; RequestID from `logx.WithRequestID` ctx and "" without. `Finish` with a fake `Store` (records the `JobUpdate`): field mapping for Done/Retry/Defer/Permanent, store error returned wrapped, log lines (capture with `logx.New(&buf, slog.LevelDebug)` in ctx): WARN `job retry scheduled`, WARN `job deferred`, ERROR `job dead` with `outcome` and `err`, nothing for Done. `JobFromRow` unknown kind → error. `Notified` of an unknown lane is nil.
- [x] **Task 7 — integration tests (`//go:build integration`, real Postgres, no `t.Parallel()`, reset first) (AC 1, 2, 4, 7)**
  - [x] 7.1 `internal/store/testhelpers_integration.go`: `func DropAppTablesForTest(ctx context.Context, url string) error` — one `DROP TABLE IF EXISTS schedule_runs, jobs, sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version CASCADE` on its own `pgx.Connect`; and `func (s *Store) MarkJobRunningForTest(ctx context.Context, id int64) error` (`UPDATE jobs SET status='running', locked_at=now(), locked_by='test' WHERE id=$1`; test setup SQL, D-160; stands in for the 4.2 claim). Replace the four literal DROP lists with the helper: `store/testdb_integration_test.go` `resetSchema`, `service/news_integration_test.go`, `httpapi/contract_integration_test.go`, `cmd/ask/main_integration_test.go` (D-263). Without this, the second run fails with `relation "jobs" already exists`.
  - [x] 7.2 `store/migrate_integration_test.go`: 6 → 7 applied/version (three places), `states[6].Name == "00007_create_jobs_and_schedule_runs.sql"`, `jobs` and `schedule_runs` added to the "no application tables after DownTo(0)" list.
  - [x] 7.3 New `store/jobs_integration_test.go`: `pg_indexes.indexdef` of both partial indexes contains `WHERE (status = 'queued'::text)` and the column order; CHECK violations (status `'done'`, lane `'x'`, `attempts = -1`, `attempts > max_attempts`, payload `'[]'`) fail with SQLSTATE 23514; `InsertJob` duplicate → `(0, false, nil)` and the tx stays usable (a second statement in it succeeds); `FinishJob` on a queued row → `errors.Is(err, domain.ErrConflict)`, row unchanged; `GetJob` unknown → `ErrNotFound`; `FinishJob` with `LastError ""` keeps a stored error.
  - [x] 7.4 New `internal/jobs/queue_integration_test.go` (helper: `DropAppTablesForTest` → `store.NewMigrator(url).Up` → `store.Open`; clock `clock.Fixed` 2026-06-22T03:00:00Z; Queue `maxDeferrals` 50, seeded `randN` set in-package):
    - (a) commit: `Enqueue(AnalyzeArticle("n1","3",pub))` in `WithTx` with a ctx from `logx.WithRequestID(ctx,"req-1")` → `GetJob` row: kind, lane `analysis`, key `news:n1:prompt:3`, payload **semantically** `{"v":1,"news_id":"n1"}` (jsonb re-orders keys and adds spaces — unmarshal and compare, never compare bytes), `queued`, 0/5/0, `run_at` = clock, `sort_at` = pub, `request_id` "req-1", `created_at = updated_at` = clock, NULL locked/outcome/last_error/finished_at; the `Notified(LaneAnalysis)` channel obtained **before** `WithTx` is still open at the end of `fn` (check with a `select`/`default` inside `fn`) and closed once `WithTx` has returned; `Notified(LaneDefault)` stays open.
    - (b) rollback: `fn` enqueues then returns an error → no row, channel not closed.
    - (c) duplicate in a later tx with a different payload → `(false, nil)`, one row with the first payload, no notify; duplicate in the same tx → second `false`.
    - (d) same key, different kind → two rows; no request id in ctx → `request_id` NULL.
    - (e) concurrency: two goroutines, each its own `WithTx`, barrier start, same kind + key → exactly one `inserted == true`, both `err == nil`, one row.
    - (f) Finish round trip per result (enqueue → `MarkJobRunningForTest` → `GetJob` → `JobFromRow` → `Finish`) → DB row equals the `Transition` (status, attempts, deferrals, run_at, outcome, last_error, finished_at, payload semantically, `locked_at`/`locked_by` NULL, `updated_at` = clock); Defer at 49 → dead `deferral_limit`; Finish on a job no longer running → error.
  - [x] 7.5 `store/tx_test.go`: the AC 7 test (Task 2.2).
- [x] **Task 8 — docs and tracking**
  - [x] 8.1 `backend-go/README.md`: status paragraph — one sentence: the `jobs` and `schedule_runs` tables and the `internal/jobs` enqueue/result API exist (Story 4.1), but nothing enqueues or runs jobs yet (workers 4.2–4.3, scheduler 4.4); Layout row `internal/jobs/  durable job queue: kinds/lanes/payloads/keys, Enqueue (in the caller's tx, lane notified after COMMIT), results and backoff`; config row (Task 4.2). No new log-table rows are required (no production path logs yet) — add `job enqueued` (DEBUG), `job retry scheduled`, `job deferred` (WARN), `job dead` (ERROR) to the log table marked "(Epic 4, once workers run)".
  - [x] 8.2 `deferred-work-v2.md`: DW-29 resolved by D-260 (one line). DW-64: append "Story 4.1 used 00007 (D-252); architecture text still to be revised." DW-3 untouched (first needed by 4.2).
  - [x] 8.3 Final checks (as Story 3.x): `gofmt -l .` empty; `go vet ./...` (+ `-tags integration`); `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go test -race -count=1 ./...`; `make test-integration` twice in a row (proves the reset helper); `go mod tidy -diff`; `go mod verify`. Compose DB on 55432 only.
  - [x] 8.4 Mutation checks (record in Debug Log): register the hook before the insert or regardless of `inserted` → 7.4(c) fails; notify directly instead of via `AfterCommit` → 7.4(a)/(b) fail; `>` instead of `>=` for the deferral cap → 6.3 fails; remove `AND status = 'running'` → 7.3 fails; drop the `min(…, max)` attempt cap → 6.3 / DB CHECK fails; `ON CONFLICT DO NOTHING` without target → still passes (note it: the explicit target is kept so CHECK errors surface).
  - [x] 8.5 New decisions → `decision-log-v2.md` after D-265. Story record; sprint status → `review`.

### Review Findings

Code review 2026-12-06 (Blind Hunter, Edge Case Hunter, Acceptance Auditor; triage D-272): 0 decision-needed, 5 patch (applied), 2 defer, 9 dismissed.

- [x] [Review][Patch] `sanitizeError` returned "" for an empty error text, which keeps a stale `last_error` [backend-go/internal/jobs/result.go:157]
- [x] [Review][Patch] `JobFromRow` accepted a row whose lane does not match its kind [backend-go/internal/jobs/queue.go:216]
- [x] [Review][Patch] `job dead` omitted `err` for an exhausted `Retry(nil)` although the row stores `unspecified error` (revises D-270) [backend-go/internal/jobs/queue.go:186]
- [x] [Review][Patch] RetryWith test did not prove an unpatched key survives the merge [backend-go/internal/jobs/result_test.go:113]
- [x] [Review][Patch] README job log rows missed `request_id` [backend-go/README.md:136]
- [x] [Review][Defer] Finish robustness for the 4.2 loop: `next` error leaves the job running, caller ctx, no `locked_by` fencing, `maxDeferrals` unchecked [backend-go/internal/jobs/queue.go:157] — deferred, DW-72 (Story 4.2/4.3)
- [x] [Review][Defer] `Defer` with zero/past `until` and `RetryWith` patches on reserved keys are not guarded [backend-go/internal/jobs/result.go:133] — deferred, DW-73 (Epic 6 handlers)

## Dev Notes

### Result → row transition (the single source for `next`, D-072, D-106, D-255)

`a` = job.Attempts, `d` = job.Deferrals, `max` = job.MaxAttempts, `M` = `JOB_MAX_DEFERRALS`, `now` = clock (once per Finish). Every finish also sets `locked_at = NULL`, `locked_by = NULL`, `updated_at = now`.

| Result | Condition | status | attempts | deferrals | run_at | payload | outcome | last_error | finished_at |
|---|---|---|---|---|---|---|---|---|---|
| `Done(o)` | — | succeeded | a | d | unchanged | unchanged | `o` (`""` → NULL) | kept | now |
| `Retry(e)` | a+1 < max | queued | a+1 | d | now + backoff(a+1) | unchanged | NULL | e | NULL |
| `Retry(e)` | a+1 ≥ max | dead | min(a+1, max) | d | unchanged | unchanged | `failed` | e | now |
| `RetryWith(e,p)` | a+1 < max | queued | a+1 | d | now + backoff(a+1) | merged with p | NULL | e | NULL |
| `RetryWith(e,p)` | a+1 ≥ max | dead | min(a+1, max) | d | unchanged | merged with p | `failed` | e | now |
| `Defer(u,o)` | d+1 < M | queued | a | d+1 | u | unchanged | `o` | kept | NULL |
| `Defer(u,o)` | d+1 ≥ M | dead | a | d+1 | unchanged | unchanged | `deferral_limit` | kept | now |
| `Permanent(e)` | — | dead | min(a+1, max) | d | unchanged | unchanged | `failed` | e | now |
| zero `Result{}` | — | as `Permanent("jobs: handler returned no result")` | | | | | | | |

`e` is sanitised (D-257). Outcome NULL on a queued retry so `/internal/stats` "deferred" counts (4.6) never include a job that is merely retrying. `Defer` does not clamp `u`: handlers must pass a future time (project-context: "every deferral sets a concrete future `run_at`"); a bad `u` is bounded by the deferral cap. The `interrupted` re-queue (D-093) is **not** a Result — Story 4.3 writes it separately.

### Current state of the files this story changes (read each before editing)

- **`internal/store/tx.go`** (Story 2.1, D-150, D-233) — sealed `Tx` (`AfterCommit` + unexported `conn()`), `WithTx` pins READ COMMITTED, hooks run synchronously after COMMIT in order, rollback on `context.WithoutCancel(ctx)` without deadline, COMMIT on the caller ctx. **Change:** Task 2 only. **Preserve:** sealing, isolation level, hook order, panic re-raise, error wrapping (`store: begin/commit/rollback`). Because `Tx` is sealed, `jobs` unit tests cannot build a `Tx`: keep the testable logic in `prepare`/`next` and prove the hook in integration tests (D-253).
- **`internal/store/store.go`** — `Store{pool, q}`, `Open`, `Ready`, `Close`. Unchanged.
- **`internal/store/news.go`, `analyses.go`** — the pattern for tx-scoped methods (`s.q.WithTx(t.conn())`), `pgx.ErrNoRows` → `domain.ErrNotFound`, `timestamptz(t)` helper (reuse it), `nonNilStrings`.
- **`internal/store/queries/news.sql`** — `UpsertSeedNewsItem` shows the `::text::jsonb` cast needed in exec mode (D-100); `InsertNews` shows `ON CONFLICT … DO NOTHING RETURNING` → `ErrNoRows` = not inserted.
- **`internal/store/migrations/`** — 00001–00006; README rules: contiguous versions, working Down, names `idx_/uq_/ck_`. `TestEmbeddedMigrationFileNames` checks names only (no change needed).
- **`internal/store/migrate_integration_test.go`** — hard-codes 6 migrations and the table list (Task 7.2).
- **`internal/store/testhelpers_integration.go`** (D-197) — exported test-only writers under the `integration` tag; add the two helpers here.
- **`internal/logx/logx.go`** — keys, `NewContext`, `With`, `From`; the request id is today only a logger attribute, not readable back — hence Task 3.
- **`internal/httpapi/middleware.go`** `requestID` — validates `X-Request-ID` (`^[A-Za-z0-9._-]{1,64}$`) or generates a UUID, echoes it, seeds the ctx logger. **Preserve** everything; add one line.
- **`internal/config/config.go`** — `load(lookup)`, per-variable parse helpers, `fields()` (a test enforces every field is listed), redaction by name marker (`JOB_MAX_DEFERRALS` has none of TOKEN/KEY/PASSWORD/URL → shown in clear, correct).
- **`internal/clock/clock.go`** — `Clock`, `System`, `Fixed` (value type, cannot advance — DW-3; not needed here because `next` takes `now`), `Bangkok`.
- **`cmd/ask/main.go`** — **not changed** by this story (Queue wiring is 4.3). Only its integration test's DROP list changes.

### Why the queue is written this way (Java comparison for the owner)

- **Transactional outbox.** `Enqueue` writes the job row with the same `store.Tx` as the business data, so both commit or neither does — like inserting into an outbox table inside the same `@Transactional` method. `tx.AfterCommit` ≈ `TransactionSynchronizationManager.registerSynchronization(... afterCommit())`: the lane is woken only once the row is visible, so a worker can never wake, find nothing and go back to sleep while the row is still uncommitted (the "stranded job" bug D-037 removed).
- **`ON CONFLICT … DO NOTHING`** ≈ catching `DuplicateKeyException`, except PostgreSQL does not abort the transaction, so the caller's other writes still commit. The unique key `(kind, idempotency_key)` is what makes "enqueue twice" safe (NFR-R01) — no in-memory lock.
- **`Queue` is a struct with methods, built in `main.go`** ≈ a Spring `@Service` bean with constructor injection; Go has no container, and package-level dependency variables are forbidden. Call sites write `s.jobs.Enqueue(ctx, tx, jobs.AnalyzeArticle(…))` (architecture example) — the epic's `jobs.Enqueue(…)` wording names this method.
- **Notifier = close-and-replace channel** ≈ `Condition.signalAll()`: closing a channel wakes every goroutine blocked on it at once; a new channel is installed for the next round. Sending on a channel would wake only one and could block.
- **Results are values, not exceptions.** A handler returns `jobs.Retry(err)` instead of throwing; the queue maps it to the row with one pure function (`next`) you can unit-test without a database — like a Spring Batch `SkipPolicy`/`RetryPolicy`, but explicit.
- **`math/rand/v2` top-level functions are goroutine-safe** (≈ `ThreadLocalRandom.current()`); a `*rand.Rand` is not, so it is used only in single-goroutine tests.
- **Sealed interface** (`store.Tx` has an unexported method) ≈ a Java 17 `sealed interface … permits StoreTx`: only `store` can implement it, so pgx never leaks.

### Architecture guardrails

- Layering: `service`/`scheduler`/`pipeline` → `jobs` → `store`; `jobs` imports `store` (for `Tx`, row types), `clock`, `logx`, `domain` only — never `service` (D-077). `store` never imports `jobs`.
- SQL only in `internal/store/queries/jobs.sql`; regenerate with `make generate`; never edit `internal/store/sqlc/`.
- No `time.Now()` in `jobs`/`store` — `q.clock.Now()` once per call. (The 4.2 claim compares `run_at <= now()` in SQL; tests there must use a clock near real time — note for 4.2.)
- Never increment `attempts` at claim time (4.2); only `next` changes attempts, and deferrals never do.
- No goroutines in this story (only tests start them). No package-level state except constants.
- Errors: wrap with `%w`, lowercase, package prefix (`jobs: …`, `store: …`); `errors.Is/As`.
- Logs: only standard keys (`job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `err`, `request_id`); no new `logx` key. Never log payloads beyond ids.
- Hooks must be tiny and non-blocking: notify + one DEBUG line, nothing else (D-150).

### Testing standards

- stdlib `testing` + go-cmp; table-driven with `t.Run`; unit tests `t.Parallel()`; integration tests `//go:build integration`, `TEST_DATABASE_URL`, reset per test, no `t.Parallel()`, run with `make test-integration` (`-p 1`, D-099). Never mock the DB for the outbox, duplicate and concurrency proofs.
- No `time.Sleep`: use barriers (`sync.WaitGroup` + start channel) and `select` with `default` to check a channel's state.
- jsonb normalises key order and spacing — compare payloads after `json.Unmarshal`.

### Notes for Story 4.2 (do not implement here)

- Take `ch := q.Notified(lane)` **before** the claim query, then wait on `ch`; otherwise a notify between "nothing due" and "wait" is lost.
- Wrap the handler ctx with `logContext(ctx, job)`, convert the claimed row with `JobFromRow`, and pass the result to `Finish`.
- DW-3 (settable clock) is first needed there.

### Previous story intelligence (Epic 3)

- `store.Tx` sealed + `WithTx` READ COMMITTED (D-150, D-233); a lost `ON CONFLICT` returns no row and the tx stays usable (D-226) — same mechanism here.
- Exec mode (D-100): pass jsonb as `text` and cast; pass non-nil slices.
- Test-only helpers live in `testhelpers_integration.go` with the `integration` tag (D-197); production SQL in `queries/` (D-160).
- gosec G115 (int → int32) and G404 (math/rand) are enabled; check ranges explicitly, `nolint` only with a reason.
- Every quoted log line, env var and table row must match the code (review rule from 3.4).

### Git intelligence

Last commits: `2293d86` (Epic 3 code — webhooks, `service.News.Ingest` with `WithTx`, migration 00006), `e3aabc4`/`9f91b57`/`54e4019` (docs). `WithTx` has callers (`service/news.go` Ingest and AttachAnalysis, `store/seed.go`) but none registers a hook yet — `Enqueue` is the first `AfterCommit` user. The 10 s COMMIT/ROLLBACK bound also applies to those callers (behaviour change only when the ctx is cancelled after `fn` succeeded: the work now commits — acceptable, all writes are idempotent).

### Latest technical notes

No new dependency. `math/rand/v2` (stdlib, Go ≥ 1.22): `rand.Int64N`, `rand.New(rand.NewPCG(seed1, seed2))`. sqlc v1.31.1 supports `:execrows` and `sqlc.narg`. `context.WithoutCancel` (Go ≥ 1.21) already used in `tx.go`.

### Project Structure Notes

- New: `internal/store/migrations/00007_create_jobs_and_schedule_runs.sql`, `internal/store/queries/jobs.sql` (+ generated `internal/store/sqlc/jobs.sql.go`), `internal/store/jobs.go`, `internal/store/jobs_integration_test.go`, `internal/jobs/{queue,payloads,result,backoff,lane}.go` with `{queue,payloads,result,backoff,lane}_test.go` and `queue_integration_test.go`.
- Modified: `internal/store/{tx.go,tx_test.go,testhelpers_integration.go,testdb_integration_test.go,migrate_integration_test.go}`, `internal/store/sqlc/models.go` (generated), `internal/logx/{logx.go,logx_test.go}`, `internal/httpapi/{middleware.go,middleware_test.go,contract_integration_test.go}`, `internal/service/news_integration_test.go`, `cmd/ask/main_integration_test.go`, `internal/config/{config.go,config_test.go}`, `backend-go/.env.example`, `backend-go/README.md`, `docs/debugging-guide-go.md` (env table row only), `deferred-work-v2.md`.
- Variances from the architecture text: migration `00007` not `00006` (D-252, DW-64); `Spec.SortAt` added (the schema's `sort_at` rule needs it, D-254); `notifier` lives in `lane.go` already in 4.1 (D-259); `Enqueue` returns `(inserted bool, err error)` (D-253); `lane.go` has no worker loop yet.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.1 (and 4.2–4.8 for scope boundaries); cross-cutting rules in Overview
- `_bmad-output/planning-artifacts/architecture-v2.md` → Data Architecture (`jobs`, `schedule_runs` rows), Pipeline Architecture (jobs table per kind, concurrency model, "Job results and attempt accounting"), Communication Patterns → Jobs, Structure Patterns → Transactions, Pattern Examples, source tree (`internal/jobs/`)
- `_bmad-output/project-context-v2-go.md` → Job queue, Concurrency, Transactions, Logging, Testing rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-014, D-037, D-044, D-066, D-072, D-077, D-099, D-100, D-106, D-150, D-160, D-197, D-226, D-229, D-233, D-252…D-265
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-3, DW-29, DW-57, DW-64
- Previous stories: `v2-3-2-…`, `v2-3-3-…`; store foundation `v2-2-1-postgresql-store-foundation-migrations-runner-and-ready.md`

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode, 2026-12-06)

### Debug Log References

- Tooling: go 1.27.4, sqlc v1.31.1 (matches the Makefile comment), golangci-lint 2.15.0. Compose DB on localhost:55432, database `ask_test`.
- First `make test-integration` failed in `cmd/ask` (`want applied 6 at version 6`): that test also hard-codes the migration count; fixed with `const migrationCount = 7` (D-266). Everything else passed on the first run.
- golangci-lint (with `--build-tags integration`) first reported 3 issues: G404 on the two seeded `rand.New(rand.NewPCG(1, 2))` test sources and revive `context-as-argument` on a test helper. Fixed (nolint with reason on the test sources; helper takes no ctx). Production `rand.Int64N` is not flagged, so it has no nolint (D-268).
- Red check for AC 7: with COMMIT on the caller ctx, `TestWithTxCommitsAfterCallerCancel` fails with `store: commit: timeout: context already done: context canceled`; with the detached ctx it passes.
- Mutation checks (8.4), each applied alone, then the file restored (`sqlc diff` clean afterwards):
  - M1 hook registered regardless of `inserted` → FAIL `TestEnqueueDuplicateIsANoOp`, `TestEnqueueConcurrentDuplicates`.
  - M2 `q.Notify` called directly instead of via `AfterCommit` → FAIL `TestEnqueueRollbackLeavesNoRowAndNoNotify`, `TestEnqueueCommitWritesRowThenNotifies`.
  - M3 `>` instead of `>=` for the deferral cap → FAIL `TestNextTransitions`, `TestFinish`, `TestFinishRoundTrip`.
  - M4 `AND status = 'running'` removed (generated SQL) → FAIL `TestFinishJobOnlyChangesARunningJob`.
  - M5 `min(…, max)` removed in the Retry-dead branch, and separately in Permanent → FAIL `TestNextTransitions` (both).
  - M6 `ON CONFLICT DO NOTHING` without target → all jobs/store tests still pass, as the story predicted. Note: an untargeted clause still raises CHECK violations; the target matters because it would otherwise swallow a PK / future unique-index violation (D-269).
- Final checks: `gofmt -l .` empty; `go build ./...` ok; `go vet ./...` and `go vet -tags integration ./...` ok; `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go mod tidy -diff` clean; `go mod verify` all modules verified; `make test` all ok; `make test-integration` ok twice in a row (proves `DropAppTablesForTest` drops `jobs`/`schedule_runs`).

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous mode, 2026-12-06).
- Migration 00007 creates `jobs` (all architecture columns, `uq_jobs_kind_idempotency_key`, six CHECKs, two partial indexes `WHERE status = 'queued'`) and `schedule_runs`; Down drops both; migrate test expects 7 and runs up → down 0 → up.
- `store`: `InsertJob` (in the caller's Tx, `ON CONFLICT (kind, idempotency_key) DO NOTHING RETURNING id` → `(0, false, nil)` on a duplicate, tx stays usable), `FinishJob` (only a running row; 0 rows → `domain.ErrConflict`; `last_error` kept when none given), `GetJob` (`ErrNotFound`), range-checked int→int32 (`int32Of`).
- `WithTx`: COMMIT/ROLLBACK on `context.WithTimeout(context.WithoutCancel(ctx), 10s)` (closes DW-29); doc comment states commit-after-cancel, no nesting, panicking-hook rule.
- `logx.WithRequestID` / `logx.RequestID`; the request-id middleware stores the id in ctx next to the logger attribute; middleware test asserts it for accepted and generated ids.
- `JOB_MAX_DEFERRALS` (1–1000, default 50) in config, `fields()`, tests, `.env.example`, README and debugging-guide env tables. Not wired into `main.go` (Story 4.3).
- New package `internal/jobs`: kinds/lanes/keys/versioned payloads and Spec builders (`payloads.go`), full-jitter backoff (`backoff.go`), `Result` constructors + pure `next` transition table + `sanitizeError` + `mergePayload` (`result.go`), close-and-replace `notifier` (`lane.go`), `Queue` with `Enqueue` (prepare → InsertJob → `AfterCommit` notify + DEBUG `job enqueued` only when inserted), `Finish` (next → FinishJob → WARN/ERROR lines), `Notify`, `Notified`, `JobFromRow`, `logContext` (`queue.go`).
- Tests: unit (parallel, table-driven) for keys/lanes/builders/decoders, backoff ceilings and seeded draws, every transition-table row, sanitising, notifier broadcast (50 waiters, `-race`), `prepare` validation/defaults, `Finish` mapping and log lines, `JobFromRow`, `logContext`. Integration: CHECKs (23514), partial index definitions, duplicate keeps tx usable, non-key constraint still errors, FinishJob guard, last_error kept, GetJob not found; queue commit/rollback/duplicate/same-key-other-kind/concurrent enqueue and the Finish round trip for every result kind incl. the 50th deferral; `WithTx` commit after caller cancel.
- One shared DROP list: `store.DropAppTablesForTest` replaces the four literal lists (store, service, httpapi contract, cmd/ask); helpers `MarkJobRunningForTest`, `CountJobsForTest` (D-267).
- Docs: README status sentence, Layout rows (`internal/jobs/`, `store/jobs.go`, helpers, 00007), config row, four job log rows marked "(Epic 4, once workers run)"; `deferred-work-v2.md` DW-29 resolved, DW-64 annotated. Decisions D-266…D-271. No new deferred items.
- Scope held (AC 9): no claim/worker/timer/scheduler/purge/routes, no `main.go` change, no new dependency, nothing under `backend/` or `frontend/`, `docs/api.md` untouched.

### File List

New:
- backend-go/internal/store/migrations/00007_create_jobs_and_schedule_runs.sql
- backend-go/internal/store/queries/jobs.sql
- backend-go/internal/store/sqlc/jobs.sql.go (generated)
- backend-go/internal/store/jobs.go
- backend-go/internal/store/jobs_integration_test.go
- backend-go/internal/jobs/queue.go
- backend-go/internal/jobs/payloads.go
- backend-go/internal/jobs/result.go
- backend-go/internal/jobs/backoff.go
- backend-go/internal/jobs/lane.go
- backend-go/internal/jobs/queue_test.go
- backend-go/internal/jobs/payloads_test.go
- backend-go/internal/jobs/result_test.go
- backend-go/internal/jobs/backoff_test.go
- backend-go/internal/jobs/lane_test.go
- backend-go/internal/jobs/queue_integration_test.go

Modified:
- backend-go/internal/store/sqlc/models.go (generated)
- backend-go/internal/store/tx.go
- backend-go/internal/store/tx_test.go
- backend-go/internal/store/testhelpers_integration.go
- backend-go/internal/store/testdb_integration_test.go
- backend-go/internal/store/migrate_integration_test.go
- backend-go/internal/logx/logx.go
- backend-go/internal/logx/logx_test.go
- backend-go/internal/httpapi/middleware.go
- backend-go/internal/httpapi/middleware_test.go
- backend-go/internal/httpapi/contract_integration_test.go
- backend-go/internal/service/news_integration_test.go
- backend-go/cmd/ask/main_integration_test.go
- backend-go/internal/config/config.go
- backend-go/internal/config/config_test.go
- backend-go/.env.example
- backend-go/README.md
- docs/debugging-guide-go.md
- _bmad-output/implementation-artifacts/deferred-work-v2.md
- _bmad-output/planning-artifacts/decision-log-v2.md
- _bmad-output/implementation-artifacts/sprint-status-v2.yaml
- _bmad-output/implementation-artifacts/v2-4-1-jobs-schema-enqueue-in-transaction-and-job-results.md

### Change Log

- 2026-12-06: Story 4.1 implemented (bmad-dev-story, autonomous): jobs/schedule_runs migration, store job queries, `WithTx` hardening (DW-29), request id in ctx, `JOB_MAX_DEFERRALS`, package `internal/jobs` (enqueue in the caller's tx with post-commit notify, results, backoff, notifier), unit + integration tests, shared test DROP helper, docs. Decisions D-266…D-271. Status → review.
- 2026-12-06: Code review (bmad-code-review, autonomous): 5 patches applied, DW-72/DW-73 deferred, triage D-272. Status → done.
