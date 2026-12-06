---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.2: Lane worker loop with SKIP LOCKED claim and DB-armed timer

Status: done

<!-- ASK v2 story. Sprint key: v2-4-2-lane-worker-loop-with-skip-locked-claim-and-db-armed-timer (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want worker goroutines that wake only on a post-commit notify or a timer derived from the database,
so that due jobs run promptly and the idle service never polls Neon.

**Implements:** D-066, D-037 🔁, D-038 🔁 D-072, D-042 🔁, D-077 · **Requirements:** FR-A02 (mechanism), NFR-P03 (mechanism), AR10 · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-273…D-285 · **Closes deferred items:** DW-72 (a) and (b) · **Leaves open:** DW-72 (c) (no trigger yet), DW-72 (d) (Story 4.3), DW-73 (Epic 6), DW-3 (not needed here, D-284), DW-57 (Story 4.8)

## Acceptance Criteria

1. **Claim and next-run queries (D-274, D-275).** `internal/store/queries/jobs.sql` gains `ClaimJobByRunAt`, `ClaimJobBySortAt` and `NextJobRunAt` exactly as in Task 1.1. `(*store.Store).ClaimJob(ctx, store.ClaimParams{Lane, Worker, Order, Now})` sets `status='running'`, `locked_at = Now`, `locked_by = Worker`, `updated_at = Now` on **one** due job (`status='queued' AND lane = $lane AND run_at <= Now`) chosen with `FOR UPDATE SKIP LOCKED` — `ClaimByRunAt`: `run_at ASC, id ASC`; `ClaimBySortAtDesc`: `sort_at DESC, id ASC` — and returns it as `store.Job` with `claimed = true`; nothing due → `(store.Job{}, false, nil)`. `attempts` is never changed by a claim. `(*store.Store).NextJobRunAt(ctx, lane)` returns `min(run_at)` over the lane's `queued` rows, `ok = false` when there are none. A row locked by another transaction is **skipped, not waited for** (integration test with a held lock).
2. **Worker loop (D-066, D-273, D-277).** `(*jobs.Queue).NewRunner(s jobs.LaneStore, jobs.RunnerConfig{Lane, Workers, Handler, Budget}) (*jobs.Runner, error)` and `(*jobs.Runner).Run(ctx)`: `Run` starts `Workers` goroutines and returns only after `ctx` is cancelled **and** every worker has returned (no goroutine leak). Each worker: takes `ch := q.Notified(lane)` **before** looking for work → drains (budget hook → claim → run → finish, repeated until nothing is claimed) → reads `NextJobRunAt` and arms the lane timer (or leaves it unarmed) → waits on `ch` or `ctx.Done()`. A worker starts with a drain pass before its first wait. The analysis lane claims with `ClaimBySortAtDesc`, the default lane with `ClaimByRunAt`. `locked_by` = `"<lane>-<n>"` (`analysis-1`, `analysis-2`, `default-1`).
3. **DB-armed lane timer (D-037, D-276).** One `time.AfterFunc` timer per Runner; when it fires it calls `q.Notify(lane)` (broadcast — every worker of the lane wakes). Arming is earliest-wins: a new target replaces the pending one only if it is earlier, or if none is pending; `ok = false` from `NextJobRunAt` leaves a pending timer alone. A `min(run_at)` that is already `<= now` (a due row another worker is claiming) arms at `now + 1 s`, never at once. A claim or lookup DB error arms at `now + 30 s` and logs WARN. `Run` stops the timer before returning. No other DB call is made while waiting.
4. **Running a claimed job (D-278, D-281, D-282, DW-72 b).** After the claim (never before), the row goes through `JobFromRow`; the handler ctx is `context.WithTimeout(context.WithoutCancel(logContext(parent, job)), timeoutOf(job.Kind))` with analysis 90 s, ingest 5 min, brief/themes 3 min, housekeeping 2 min; INFO `job started` is logged before the handler and INFO `job finished` (with `outcome`, `duration_ms`) after the result is written. A handler panic is recovered: ERROR `job handler panicked` (`err`, `stack`), result `Retry(fmt.Errorf("jobs: handler panic: %v", p))`. `Finish` runs on `context.WithTimeout(context.WithoutCancel(jobCtx), 5*time.Second)`; if it fails, ERROR `job finish failed` and the job stays `running` until the next boot reset (D-092). A row `JobFromRow` refuses (unknown kind, lane mismatch) is finished as `Permanent(err)` without calling the handler. Cancelling `Run`'s ctx stops waiting and claiming; it does **not** cancel a handler that is already running (Story 4.3 adds the 20 s grace and `interrupted`).
5. **Budget hook (D-077, D-280).** `jobs.Budget` (consumer-defined, `jobs` never imports `service`): `Reserve(ctx) (rctx context.Context, release func(), ok bool)` is called before **every** claim; `ok = false` → the worker calls `Refused(ctx)` once, then arms the timer from `NextJobRunAt` and waits — no claim. `ok = true` and nothing claimed (or the claim failed, or the row was refused by `JobFromRow`) → the loop calls `release()`; a claimed job's handler runs under a ctx derived from `rctx` (Epic 6 settles the reservation there), and the loop does not call `release`. `RunnerConfig.Budget == nil` → no hook (every lane until Epic 6).
6. **`Finish` never leaves a job running because of a bad result (DW-72 a, D-279).** When `next` fails (a `RetryWith` patch that cannot be merged), `Finish` writes `Permanent` instead (`dead`, outcome `failed`, `last_error` = the sanitised merge error, payload unchanged) and returns no error. `TestFinishBadPatchWritesNothing` is replaced by a test of this.
7. **Integration proofs (`//go:build integration`, epic AC).** (a) a job enqueued in a committed transaction is run by an already-waiting worker; (b) a job enqueued in a rolled-back transaction is never run; (c) a `Retry` with a future `run_at` is picked up by the DB-armed timer with no enqueue/notify in between, not before its `run_at`; (d) a job enqueued with a future `RunAt` runs at that time; (e) with 4 workers and 30 jobs each job runs exactly once and ends `succeeded`; (f) with nothing due, a lane makes **zero** DB calls over a 500 ms interval after its start drain and after finishing a job (counting store wrapper); (g) store-level: claim order per `ClaimOrder`, not-due/other-lane/non-queued rows excluded, SKIP LOCKED with a held row lock, two concurrent claims of one job → exactly one wins, `NextJobRunAt` semantics.
8. **Scope (D-285).** No boot recovery, shutdown grace, `interrupted` re-queue, handler registry by kind, `ANALYSIS_CONCURRENCY`/`JOB_LEASE` config or `main.go` wiring (4.3); no `NewQueue` `maxDeferrals` validation (DW-72 d → 4.3); no scheduler (4.4); no purge (4.5); no `/internal/*` (4.6); no `noop` kind (4.7); no debugging-guide chapter (4.8 — DW-57 stays open); no real `Budget` implementation (Epic 6); no `locked_by` fencing in `FinishJob` (DW-72 c stays open). No new dependency, no migration, no route change, nothing under `backend/` or `frontend/`, `docs/api.md` untouched.

## Tasks / Subtasks

- [x] **Task 1 — store: claim and next-run (AC 1)**
  - [x] 1.1 Append to `internal/store/queries/jobs.sql`, then `make generate` (commit `internal/store/sqlc/jobs.sql.go`; `sqlc diff` clean):
    ```sql
    -- name: ClaimJobByRunAt :one
    -- Default-lane claim (D-066): the due job with the oldest run_at. SKIP LOCKED
    -- makes a concurrent worker skip a row another worker is claiming instead of
    -- waiting for it. now comes from the Go clock (D-262, D-274). attempts is
    -- never changed here (D-072).
    UPDATE jobs SET
        status     = 'running',
        locked_at  = sqlc.arg(now),
        locked_by  = sqlc.arg(worker),
        updated_at = sqlc.arg(now)
    WHERE id = (
        SELECT id FROM jobs
        WHERE status = 'queued' AND lane = sqlc.arg(lane) AND run_at <= sqlc.arg(now)
        ORDER BY run_at, id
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
        SELECT id FROM jobs
        WHERE status = 'queued' AND lane = sqlc.arg(lane) AND run_at <= sqlc.arg(now)
        ORDER BY sort_at DESC, id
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
    ```
    `RETURNING *` on `jobs` should generate methods returning the existing `sqlc.Job` model; if sqlc emits `ClaimJobByRunAtRow`-style structs instead, map them the same way (do not hand-edit generated code). `next_run_at` should come out as `pgtype.Timestamptz` (`Valid = false` for NULL).
  - [x] 1.2 `internal/store/jobs.go`:
    ```go
    // ClaimOrder is the order a lane claims due jobs in (D-066).
    type ClaimOrder int

    const (
        ClaimByRunAt      ClaimOrder = iota + 1 // default lane: oldest run_at first
        ClaimBySortAtDesc                       // analysis lane: newest sort_at first
    )

    // ClaimParams selects one due job. Now is the claim time from the caller's clock.
    type ClaimParams struct {
        Lane, Worker string
        Order        ClaimOrder
        Now          time.Time
    }

    func (s *Store) ClaimJob(ctx context.Context, p ClaimParams) (job Job, claimed bool, err error)
    func (s *Store) NextJobRunAt(ctx context.Context, lane string) (at time.Time, ok bool, err error)
    ```
    `ClaimJob`: switch on `p.Order` (unknown → `fmt.Errorf("store: claim job on lane %s: unknown order %d", …)`), `pgx.ErrNoRows` → `(Job{}, false, nil)`, other errors wrapped `store: claim job on lane %s: %w`. Both run on `s.q` (pool, autocommit — one statement, no `WithTx`). `NextJobRunAt`: `Valid == false` → `(time.Time{}, false, nil)`; times returned `.UTC()`; errors wrapped `store: next run of lane %s: %w`. Extract the row mapping in `GetJob` into `func jobFromRow(r sqlc.Job) Job` and use it in `GetJob` and `ClaimJob` (no behaviour change to `GetJob`).
  - [x] 1.3 `internal/store/testhelpers_integration.go` (integration tag, D-197): `func (s *Store) LockJobForTest(ctx context.Context, id int64) (unlock func(), err error)` — `s.pool.Begin`, `SELECT id FROM jobs WHERE id = $1 FOR UPDATE`; `unlock` rolls back on `context.Background()` (it holds one pool connection until then).
- [x] **Task 2 — `Finish` falls back to Permanent (AC 6, DW-72 a)** in `internal/jobs/queue.go`
  - [x] 2.1 In `Finish`: `tr, err := next(job, r, now, …)`; if `err != nil`: `r = Permanent(err)` and `tr, _ = next(job, r, now, …)` (Permanent cannot fail; keep it simple and covered by the test). The rest (FinishJob, logs) is unchanged, so the line is ERROR `job dead` with `outcome=failed` and the merge error in `err`. Update the `Finish` doc comment.
  - [x] 2.2 `queue_test.go`: replace `TestFinishBadPatchWritesNothing` with `TestFinishBadPatchIsPermanent` — payload `[]` + `RetryWith(errBoom, {"k":1})` and, as a second case, a valid payload + patch value `make(chan int)` → one `JobUpdate` with status `dead`, outcome `failed`, `LastError` containing `retry patch`, payload unchanged, `Finish` error nil.
- [x] **Task 3 — timeouts per kind (AC 4)** in `internal/jobs/payloads.go`, next to the max-attempt constants:
  ```go
  // Handler timeouts per kind (architecture "Timeouts"); the context is created after the claim (D-066).
  const (
      timeoutIngest       = 5 * time.Minute
      timeoutAnalyze      = 90 * time.Second
      timeoutBrief        = 3 * time.Minute
      timeoutThemes       = 3 * time.Minute
      timeoutHousekeeping = 2 * time.Minute
  )
  func timeoutOf(k Kind) (time.Duration, bool) // ok false for an unknown kind
  ```
  `payloads_test.go`: the five values and unknown → `false`.
- [x] **Task 4 — the lane runner (AC 2–5)** in `internal/jobs/lane.go` (keeps `notifier`; Story 4.1 reserved this file for the loop, D-259)
  - [x] 4.1 Types:
    ```go
    // LaneStore is what a lane's workers read from the database (consumer-defined,
    // D-077 style); *store.Store implements it. Results are written through Queue.Finish.
    type LaneStore interface {
        ClaimJob(ctx context.Context, p store.ClaimParams) (store.Job, bool, error)
        NextJobRunAt(ctx context.Context, lane string) (time.Time, bool, error)
    }

    // Budget is called before every claim (D-077, D-280). Epic 6's AIBudget
    // implements it for the analysis lane; nil means no hook.
    type Budget interface {
        // Reserve reserves room for one job. ok=false refuses. On ok, the claimed
        // job's handler runs under a ctx derived from rctx (Epic 6 carries the
        // reservation in it); release is called by the lane only when no handler ran.
        Reserve(ctx context.Context) (rctx context.Context, release func(), ok bool)
        // Refused is called once per refusal, before the worker waits again
        // (Epic 6: the lane-wide budget deferral).
        Refused(ctx context.Context)
    }

    type RunnerConfig struct {
        Lane    Lane
        Workers int     // >= 1
        Handler Handler // required; Story 4.3 passes a registry-by-kind handler
        Budget  Budget  // nil: no hook
    }

    // Runner runs one lane's workers. Build it with Queue.NewRunner.
    type Runner struct {
        q       *Queue
        store   LaneStore
        lane    Lane
        order   store.ClaimOrder
        workers int
        handler Handler
        budget  Budget
        timer   *laneTimer
    }

    func (q *Queue) NewRunner(s LaneStore, cfg RunnerConfig) (*Runner, error)
    func (r *Runner) Run(ctx context.Context)
    ```
    `NewRunner` errors (`jobs: new runner: …`): unknown lane (not `LaneAnalysis`/`LaneDefault`), `Workers < 1`, nil `Handler`, nil store. Order: `LaneAnalysis` → `store.ClaimBySortAtDesc`, `LaneDefault` → `store.ClaimByRunAt`.
  - [x] 4.2 Timer (unexported, same file):
    ```go
    const (
        minRearm   = 1 * time.Second  // a due row another worker is claiming: look again shortly, never spin (D-276)
        errorRearm = 30 * time.Second // a DB error: look again later instead of stranding due jobs (D-276)
    )

    // laneTimer is the lane's DB-armed timer (D-037): when it fires it broadcasts
    // the lane notify, so every worker of the lane wakes (a timer channel would
    // wake only one).
    type laneTimer struct {
        mu       sync.Mutex
        t        *time.Timer // time.AfterFunc(…, fire); created stopped
        deadline time.Time   // zero: not armed
    }
    func newLaneTimer(fire func()) *laneTimer
    func (lt *laneTimer) arm(at, now time.Time) (armedAt time.Time, changed bool)
    func (lt *laneTimer) stop()
    ```
    `newLaneTimer`: `lt.t = time.AfterFunc(time.Hour, lt.fired); lt.t.Stop()` where `fired` locks, clears `deadline`, unlocks, then calls `fire()` (never call `fire` while holding `mu`). `arm`: `if !at.After(now) { at = now.Add(minRearm) }`; if `deadline` is zero or `at.Before(deadline)` → `deadline = at; t.Reset(at.Sub(now))`, return `(at, true)`; else `(deadline, false)`. `stop`: `t.Stop()`, clear `deadline`. Go ≥ 1.23 timer semantics: no drain needed (project-context).
  - [x] 4.3 Loop (pseudocode the code must follow; names may differ):
    ```go
    func (r *Runner) Run(ctx context.Context) {
        var wg sync.WaitGroup
        for i := 1; i <= r.workers; i++ {
            worker := fmt.Sprintf("%s-%d", r.lane, i)
            wg.Add(1)
            go func() { defer wg.Done(); r.work(ctx, worker) }()
        }
        wg.Wait()
        r.timer.stop()
    }

    func (r *Runner) work(ctx context.Context, worker string) {
        for {
            ch := r.q.Notified(r.lane) // before looking for work: a notify from here on is not lost
            r.drain(ctx, worker)
            select {
            case <-ctx.Done():
                return
            case <-ch:
            }
        }
    }

    // drain claims and runs due jobs until none is due, then arms the timer from the DB.
    func (r *Runner) drain(ctx context.Context, worker string) {
        for ctx.Err() == nil {
            parent, release := ctx, func() {}
            if r.budget != nil {
                rctx, rel, ok := r.budget.Reserve(ctx)
                if !ok { r.budget.Refused(ctx); break }
                parent, release = rctx, rel
            }
            row, claimed, err := r.store.ClaimJob(ctx, store.ClaimParams{Lane: string(r.lane), Worker: worker, Order: r.order, Now: r.q.clock.Now()})
            if err != nil {
                release()
                if ctx.Err() != nil { return }            // shutdown, not a DB problem
                WARN "job claim failed" (lane, err); r.armAt(ctx, r.q.clock.Now().Add(errorRearm)); return
            }
            if !claimed { release(); break }
            r.runJob(ctx, parent, row, release)            // release is called inside only if the handler did not run
        }
        if ctx.Err() != nil { return }
        at, ok, err := r.store.NextJobRunAt(ctx, string(r.lane))
        switch {
        case err != nil && ctx.Err() == nil: WARN "lane timer lookup failed" (lane, err); r.armAt(ctx, now+errorRearm)
        case err != nil:                     return
        case !ok:                            DEBUG "lane idle" (lane)
        default:                             r.armAt(ctx, at) // DEBUG "lane timer armed" (lane, next_run_at) when changed
        }
    }
    ```
    `r.timer` is built in `NewRunner` with `fire = func() { q.Notify(lane) }`.
  - [x] 4.4 `runJob(ctx, parent context.Context, row store.Job, release func())`:
    1. `job, err := JobFromRow(row)`; on error: `release()`; build `job` from the raw row (`ID`, `Kind(row.Kind)`, `Lane: r.lane`, `Key`, `Payload`, `Attempts`, `MaxAttempts`, `Deferrals`, `RunAt`, `RequestID` if set) and finish it with `Permanent(err)` through step 5 (no handler, no `job started` line).
    2. `jctx := logContext(parent, job)`; `start := r.q.clock.Now()`; INFO `job started`.
    3. `timeout, _ := timeoutOf(job.Kind)`; `hctx, cancel := context.WithTimeout(context.WithoutCancel(jctx), timeout)`; `res := r.call(hctx, job)`; `cancel()`.
    4. `call` recovers panics — the deferred func calls `recover()` directly (same rule as `httpapi.reportPanic`): ERROR `job handler panicked` with `logx.KeyErr: fmt.Sprint(p)`, `logx.KeyStack: string(debug.Stack())`; result `Retry(fmt.Errorf("jobs: handler panic: %v", p))`.
    5. `fctx, fcancel := context.WithTimeout(context.WithoutCancel(jctx), finishTimeout)` (`const finishTimeout = 5 * time.Second`, same bound as D-093's write); `tr, err := r.q.Finish(fctx, job, res)`; `fcancel()`. Error → ERROR `job finish failed` (`err`), return (the row stays `running`; boot reset, D-092). Success → INFO `job finished` with `logx.KeyOutcome: logOutcome(tr)` and `logx.KeyDurationMS: r.q.clock.Now().Sub(start).Milliseconds()`.
    6. `logOutcome(tr)`: `tr.Outcome` if not empty; else `"retry"` when `tr.Status == StatusQueued`, `"succeeded"` when `StatusSucceeded` (D-282).
  - [x] 4.5 `internal/logx/logx.go`: add `KeyNextRunAt = "next_run_at"` with a comment (lane timer DEBUG line only, D-282). The project-context key list lags until its next revision (same situation as DW-64); D-282 is the record — do not edit project-context in this story.
- [x] **Task 5 — unit tests (`t.Parallel()`, table-driven where branching, no `time.Sleep` to wait for work; wait on channels with a 2–5 s deadline) (AC 2–6)**
  - [x] 5.1 Test double in `lane_test.go`: `fakeLaneStore` implementing **both** `Store` and `LaneStore` (mutex-guarded): `jobs []store.Job`; `ClaimJob` picks a due queued row of the lane by the requested order, marks it running, records the call; `NextJobRunAt` = min `run_at` of queued rows; `FinishJob` records the `JobUpdate` and applies status/run_at/attempts to the row; optional `claimErr`, `nextErr`, `finishErr`, and an `onClaim func(n int)` hook; counters for each method. Use `clock.Fixed` for the Queue (claim `Now` is the fixed time; timer delays are real durations computed from it, so make `run_at = fixedNow + 20ms` when a timer must fire).
  - [x] 5.2 `TestNewRunnerRejects`: unknown lane, `Workers 0`, nil handler, nil store → errors.
  - [x] 5.3 `TestLaneTimerArm` (table): first arm sets deadline; later target ignored; earlier target replaces; `at <= now` → `now + 1s`; `stop` clears; firing clears `deadline` and closes the channel from `q.Notified(lane)` taken before (wait with deadline).
  - [x] 5.4 `TestRunnerRunsDueJobsAndStops`: two due jobs → handler called for both, two `JobUpdate`s `succeeded`; cancel ctx → `Run` returns (wait on a `done` channel with deadline). Analysis lane claims with `ClaimBySortAtDesc`, default with `ClaimByRunAt` (assert the recorded `Order`), `Worker` = `analysis-1` / `default-1`.
  - [x] 5.5 `TestRunnerNotifyBetweenClaimAndWaitIsNotLost`: `onClaim` for the first (empty) claim adds a due job to the fake **and** calls `q.Notify(lane)` (an enqueue racing the drain) → the job still runs.
  - [x] 5.6 `TestRunnerHandlerContext`: handler sees `ctx.Deadline()` ≈ `timeoutOf(kind)` from now (within 1 s); the handler ctx is **not** done after `Run`'s ctx is cancelled while the handler blocks (cancel, then unblock the handler) and the result is still written; `logx.From(ctx)` in the handler carries `job_id`, `job_kind`, `lane`, `attempt`.
  - [x] 5.7 `TestRunnerPanicIsRetry`: handler panics → `JobUpdate` status `queued`, attempts +1, `LastError` contains `handler panic`; log lines (logger from `logx.New(&buf, slog.LevelDebug)` in Run's ctx; reuse `logLines`): ERROR `job handler panicked` with `stack`, WARN `job retry scheduled`, INFO `job finished` with `outcome` `retry`.
  - [x] 5.8 `TestRunnerLogsStartAndFinish`: `Done("ingested")` → INFO `job started` (job attrs, no `outcome`) then INFO `job finished` with `outcome` `ingested` and a `duration_ms` key.
  - [x] 5.9 `TestRunnerRefusedRow`: a row with kind `noop` → no handler call, one `JobUpdate` `dead`/`failed`, ERROR `job dead`; with a fake Budget, `release` called once.
  - [x] 5.10 `TestRunnerBudget` (fake Budget counting calls): refused → `Refused` called once per drain, **zero** `ClaimJob` calls, one `NextJobRunAt`; ok + nothing due → `release` once; ok + job → handler ctx carries a value put in `rctx` (`context.WithValue` with a private key) and `release` not called by the lane.
  - [x] 5.11 `TestRunnerDBErrors`: `claimErr` → WARN `job claim failed`, timer armed at `now + 30s` (read `r.timer.deadline` under its mutex), exactly one `ClaimJob` call (no spin); `nextErr` → WARN `lane timer lookup failed`, same arming; `finishErr` → ERROR `job finish failed`, no `job finished` line.
  - [x] 5.12 `TestRunnerIdleMakesNoCalls` (unit counterpart of 7f): after the start drain (wait until the fake's `NextJobRunAt` counter equals `Workers`), the counters do not change over 200 ms.
  - [x] 5.13 `queue_test.go`: Task 2.2. `payloads_test.go`: Task 3. Add `var _ LaneStore = (*store.Store)(nil)` and `var _ Store = (*store.Store)(nil)` in a test file (compile-time checks; no package-level vars in production code).
- [x] **Task 6 — integration tests (`//go:build integration`, real Postgres, reset per test, no `t.Parallel()`) (AC 1, 7)**
  - [x] 6.1 `internal/store/jobs_integration_test.go` (reuse `migratedStore`, `insertTestJob`, `testNewJob`; fixed `now` values passed in `ClaimParams`):
    - `TestClaimJobOrder`: default-lane rows with run_at t-3m, t-1m, t-2m → claims return them oldest first; analysis rows with sort_at s1 < s3 < s2 → newest sort_at first; equal keys → lower id first.
    - `TestClaimJobSkipsNotDueOtherLaneAndNonQueued`: run_at > now, other lane, `running` (via `MarkJobRunningForTest`) → `(false, nil)`.
    - `TestClaimJobWritesLease`: row after claim: `running`, `locked_at = now`, `locked_by = worker`, `updated_at = now`, attempts/deferrals/run_at/payload unchanged.
    - `TestClaimJobSkipsLockedRow`: `unlock := LockJobForTest(id)`; `ClaimJob` with a 2 s ctx returns `(false, nil)` promptly (it would block until the deadline without `SKIP LOCKED`); after `unlock()` it claims the row.
    - `TestClaimJobConcurrent`: one due job, 8 goroutines with a start barrier → exactly one `claimed == true`, all `err == nil`.
    - `TestNextJobRunAt`: empty → `ok false`; min over queued rows of the lane only (a `running` row and a row of the other lane with earlier run_at are ignored); returned time in UTC equals the inserted instant.
  - [x] 6.2 New `internal/jobs/lane_integration_test.go`. Helper `laneDB(t)` like `queueDB` but with `clock.System{}` (the timer and the claim must see time move; DW-3 not needed, D-284) and `q.randN = func(n int64) int64 { return min(n-1, int64(300*time.Millisecond)) }` (goroutine-safe, deterministic). `countingStore` wraps `*store.Store`, implements `Store` and `LaneStore`, and counts every call with `atomic.Int64` (total + per method). Start the Runner in a goroutine with a cancellable ctx and `t.Cleanup` that cancels and waits for `Run` to return. Wait for conditions with a deadline helper (poll a channel/counter every 10 ms up to 5 s) — never a bare sleep to wait for work.
    - (a) `TestLaneRunsJobAfterCommit`: start the lane, wait until its start drain finished (`NextJobRunAt` count == workers), enqueue `AnalyzeArticle` in `WithTx` → handler called with that job id; row `succeeded`, `locked_by`/`locked_at` NULL.
    - (b) `TestLaneNeverRunsRolledBackJob`: enqueue in a tx whose `fn` returns an error; then enqueue a second job committed; wait for the second to run; the handler never saw the first key and `CountJobsForTest == 1`.
    - (c) `TestLaneTimerPicksUpRetry`: handler returns `Retry(errBoom)` on attempt 1, `Done("ok")` on attempt 2; record the time of each call and the row's `run_at` after attempt 1 → the second call happens with no enqueue in between, at or after that `run_at` (≈ 300 ms later), row `succeeded`, attempts 1.
    - (d) `TestLaneTimerRunsFutureJob`: `Spec.RunAt = now + 300ms` → not run before `run_at`, run after it, without any further enqueue.
    - (e) `TestLaneNoJobRunsTwice`: default lane `Workers: 4` (the store does not care which lane a test uses), 30 `IngestNews` jobs with distinct slots in the past (so every `run_at` is already due) → each id handled exactly once (mutex map), all rows `succeeded`.
    - (f) `TestLaneIdleMakesNoDBCalls`: start, wait for the start drain, snapshot the total, wait 500 ms (the only fixed interval: it asserts an absence), total unchanged; then enqueue one job, wait until it is `succeeded` and the lane is idle again (counter stable), snapshot, 500 ms, unchanged.
- [x] **Task 7 — docs and tracking**
  - [x] 7.1 `backend-go/README.md`: status sentence — "… `internal/jobs` also has the lane workers (claim with `SKIP LOCKED`, DB-armed timer, Story 4.2), but `main.go` does not start them yet (Story 4.3) and nothing enqueues jobs (scheduler: 4.4)". Layout row for `internal/jobs/` gains "lane workers (wait → claim → run → finish; DB-armed timer)". Log table: add rows (marked "(Epic 4, once workers run)") for `job started` (INFO; `job_id`, `job_kind`, `lane`, `attempt`, + `request_id`), `job finished` (INFO; same + `outcome`, `duration_ms`), `job handler panicked` (ERROR; job keys + `err`, `stack`), `job finish failed` (ERROR; job keys + `err`), `job claim failed` (WARN; `lane`, `err`), `lane timer lookup failed` (WARN; `lane`, `err`), `lane timer armed` (DEBUG; `lane`, `next_run_at`), `lane idle` (DEBUG; `lane`). Remove "(set by the worker, Story 4.2)" wording from the existing rows only if it now reads wrong — `attempt` is set by the worker, so it stays true. Every quoted message and key must match the code exactly.
  - [x] 7.2 `_bmad-output/implementation-artifacts/deferred-work-v2.md`: DW-72 — append "(a) resolved by D-279 (Finish writes Permanent), (b) resolved by D-278 (detached 5 s ctx), (c) still open — no lease reaper or second instance exists, (d) Story 4.3." DW-3 — append "Story 4.2: not needed (integration tests use `clock.System`, D-284); still open for 4.4."
  - [x] 7.3 Final checks (as Story 4.1): `gofmt -l .` empty; `go vet ./...` and `go vet -tags integration ./...`; `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go test -race -count=1 ./...`; `make test-integration` twice in a row; `go mod tidy -diff`; `go mod verify`. Run the lane unit tests `-count=20 -race` once to catch flakiness.
  - [x] 7.4 Mutation checks (record in Debug Log; restore after each): remove `SKIP LOCKED` → `TestClaimJobSkipsLockedRow` fails; take `Notified` **after** the drain → `TestRunnerNotifyBetweenClaimAndWaitIsNotLost` fails (or flakes; note which); make the timer fire wake only via a raw `time.Timer` channel read by one worker (or skip `q.Notify` in `fire`) → (c)/(d) fail; arm last-writer-wins instead of earliest-wins → `TestLaneTimerArm` fails; increment `attempts` in the claim → `TestClaimJobWritesLease` fails; derive the handler ctx from `ctx` instead of `WithoutCancel` → `TestRunnerHandlerContext` fails; remove the `recover` → `TestRunnerPanicIsRetry` crashes; remove the 1 s floor → `TestLaneTimerArm` fails.
  - [x] 7.5 New decisions → `decision-log-v2.md` after D-285. Story record; sprint status → `review`.

### Review Findings

Code review 2026-12-06 (Blind Hunter, Edge Case Hunter, Acceptance Auditor; triage D-293): 0 decision-needed, 7 patch (applied), 2 defer, 12 dismissed.

- [x] [Review][Patch] A stale past timer deadline (wall-clock step forward or host suspend; `AfterFunc` counts monotonic time) blocked a later real target from being armed, so jobs could run late [backend-go/internal/jobs/lane.go:362]
- [x] [Review][Patch] A kind known to `LaneOf` but missing from `timeoutOf` would get a 0 s (already expired) handler ctx; it is now finished `Permanent` like a refused row [backend-go/internal/jobs/lane.go:243]
- [x] [Review][Patch] A `Budget` returning ok with a nil `rctx` or nil `release` panicked the worker outside the handler's recover [backend-go/internal/jobs/lane.go:181]
- [x] [Review][Patch] `Budget` contract undocumented: `Refused` must leave no due job in the lane (else every worker polls at the 1 s floor), and the handler keeps only `rctx`'s values, not its deadline [backend-go/internal/jobs/lane.go:52]
- [x] [Review][Patch] `Run` doc claimed no goroutine outlives it; a timer callback already firing may still call `Notify` (harmless) — wording corrected [backend-go/internal/jobs/lane.go:131]
- [x] [Review][Patch] Idle tests (unit 200 ms, integration first 500 ms window) could not see a pending 1 s re-arm; both now also assert the lane timer is unarmed; lookup-error subtest now asserts no spin (1 claim, 1 next-run read) [backend-go/internal/jobs/lane_test.go:730, :763; lane_integration_test.go TestLaneIdleMakesNoDBCalls]
- [x] [Review][Patch] README `lane timer armed` row described only the next-`run_at` case, not the first arm or the 30 s error re-arm [backend-go/README.md:145]
- [x] [Review][Defer] Budget refusal semantics for Epic 6: `Refused` runs once per woken worker (must be idempotent), a handler that panics before settling leaks its reservation, `Reserve`/`Refused` panics are not recovered, and no test covers a refusal with due rows [backend-go/internal/jobs/lane.go:175] — deferred, DW-74 (Epic 6)
- [x] [Review][Defer] Rows left `running` without a handler: a claim that commits on the server while the client sees an error (shutdown or connection drop), and a job that kills the process re-run forever because the boot reset does not consume attempts [backend-go/internal/jobs/lane.go:188] — deferred, DW-75 (Story 4.3)

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`internal/jobs/lane.go`** (Story 4.1, D-259) — only the `notifier` (close-and-replace broadcast under a mutex). **Add** the Runner, timer and loop here. **Preserve** the notifier exactly (its 50-waiter test must stay green).
- **`internal/jobs/queue.go`** — `Store` interface (`InsertJob`, `FinishJob`), `Spec`, `Job`, `Queue{store, clock, maxDeferrals, randN, notifiers}`, `NewQueue`, `Enqueue` (post-commit notify only on insert), `prepare`, `encodePayload`, `Finish` (next → FinishJob → WARN/ERROR lines; no line for Done), `Notify`, `Notified` (nil for unknown lane), `JobFromRow` (refuses unknown kind and lane ≠ `LaneOf(kind)`), `logContext` (`job_id`, `job_kind`, `lane`, `attempt` = Attempts+1, `request_id` if set). **Change:** only `Finish`'s `next`-error branch (Task 2) and the new `NewRunner` method (may live in `lane.go`). **Preserve** everything else — `Store` stays two methods; the lane gets its own `LaneStore` (1–3-method rule).
- **`internal/jobs/result.go`** — `next` transition table, `sanitizeError`, `mergePayload`, `Handler`, `Result` constructors. **Unchanged.**
- **`internal/jobs/payloads.go`** — kinds, lanes, `LaneOf`, keys, builders, max-attempt constants. **Add** `timeoutOf` (Task 3).
- **`internal/jobs/queue_test.go`** — `fakeStore` (records `FinishJob`), `newTestQueue` (fixed clock `testNow`, `randN = highestDraw`), `logLines(t, buf)`. Reuse `logLines`; do not grow `fakeStore` — the lane tests get `fakeLaneStore`.
- **`internal/jobs/queue_integration_test.go`** — `queueDB` (fixed clock, seeded `*rand.Rand`, single-goroutine only), `enqueue`, `countJobs`, `samePayload`. The lane tests need `clock.System` and a goroutine-safe `randN`, hence the separate `laneDB` helper. Never reuse `queueDB`'s seeded source from worker goroutines (`*rand.Rand` is not goroutine-safe — `-race` would flag it).
- **`internal/store/jobs.go`** — `NewJob`, `JobUpdate`, `Job`, `InsertJob` (tx), `FinishJob` (pool; guarded `status='running'`, 0 rows → `domain.ErrConflict`), `GetJob`, `int32Of`, `nullText`, `textPtr`, `timePtr`. **Add** `ClaimOrder`, `ClaimParams`, `ClaimJob`, `NextJobRunAt`, `jobFromRow`.
- **`internal/store/queries/jobs.sql`** — `InsertJob`, `FinishJob`, `GetJob`. **Append** the three queries; reusing `sqlc.arg(now)` in one statement already works (InsertJob does it).
- **`internal/store/testhelpers_integration.go`** — `DropAppTablesForTest` (no new table → list unchanged), `MarkJobRunningForTest`, `CountJobsForTest`. **Add** `LockJobForTest`.
- **`internal/clock/clock.go`** — `Clock`, `System`, `Fixed` (value type; DW-3). Unchanged.
- **`internal/logx/logx.go`** — key constants, `New`, `NewContext`, `With`, `From`, `WithRequestID`, `RequestID`. **Add** `KeyNextRunAt`.
- **`cmd/ask/main.go`** — **not changed** (wiring is Story 4.3).

### How the loop works (read this before coding)

```
 Run(ctx) ── starts Workers goroutines ──┐
                                         ▼
   ┌──────────────── work(worker) ───────────────────────────────────────────┐
   │ ch := q.Notified(lane)          ← take the channel FIRST                 │
   │ drain:                                                                   │
   │   loop: [Budget.Reserve] → ClaimJob(now) ─ row ─▶ runJob → Finish ─┐     │
   │                     │ refused → Refused      none ─▶ release, exit  │     │
   │                     └──────────────────────────◀────────────────────┘     │
   │   NextJobRunAt(lane) → timer.arm(min run_at)   (or leave unarmed)        │
   │ select { <-ch | <-ctx.Done() }  ← blocked here: zero DB calls            │
   └──────────────────────────────────────────────────────────────────────────┘
   wake sources: Enqueue's AfterCommit → q.Notify(lane)   (Story 4.1)
                 lane timer fires     → q.Notify(lane)    (this story)
                 /internal/tick, boot → q.Notify(lane)    (4.6, 4.3)
```

- **Why `Notified` before the drain.** If the worker drained, found nothing, and only then took the channel, an enqueue that committed in between would close the *old* channel and the worker would sleep on the *new* one — a stranded job (exactly D-037's bug). Taking it first means any notify during the drain makes the `select` return at once and the worker drains again (one cheap extra round).
- **Why the timer broadcasts.** A `time.Timer`'s channel delivers one value, so one worker would wake and the others would sleep while a batch of jobs (e.g. 100 budget-deferred analyses released after midnight) becomes due. `time.AfterFunc` calling `q.Notify` wakes all of them.
- **Why earliest-wins.** Workers arm concurrently from reads made at slightly different moments. With last-writer-wins, a worker holding an older, later `min(run_at)` could overwrite an earlier deadline just armed by another worker → a job runs late. Earliest-wins can only produce a spurious wake (one claim + one min read, while the service is awake anyway); after every fire the drain re-reads the DB and re-arms, so nothing is lost. `ok = false` does not clear a pending timer for the same reason.
- **Why the 1 s floor.** `min(run_at) <= now` but nothing claimable means a row is locked by a claim in progress (READ COMMITTED still sees it as `queued`) or by someone in `psql`. Arming at 0 would spin claim/min against Neon; 1 s bounds that, and the worker that holds the row is already working the lane.
- **Why 30 s after a DB error.** Without a re-arm, a DB blip at the end of a drain leaves due jobs untouched until the next enqueue or tick (FR-A02 risk). 30 s is the backoff base; it polls only while errors last.
- **Why `now` comes from the Go clock.** The timer delay is `min(run_at) − clock.Now()`; if the claim used SQL `now()` instead, a DB clock a few ms behind the host would fire the timer, claim nothing, see `min(run_at) <= now` and re-arm — clock skew turned into wasted wakes. Same clock on both sides avoids it, follows D-262 ("timestamps from the Go clock") and lets store tests pass exact instants.
- **Shutdown in this story.** `Run`'s ctx is the "stop claiming" signal: waiting and claiming stop; a handler already running finishes under its own timeout (`WithoutCancel`), and its result is written. Story 4.3 adds a second, later cancellation (20 s grace) for handlers and the `interrupted` re-queue (D-093). Keep the handler ctx derivation in one place (`runJob`) so 4.3 can change it there.
- **At-least-once.** If `Finish` fails, the row stays `running`; Story 4.3's boot reset (D-092) re-queues it. Do not retry the write in-process.

### Java / Spring comparison for the owner

- `Runner.Run` ≈ a fixed `ThreadPoolExecutor` of N consumer threads, each looping `lock.lock(); while (!due) condition.await(timeout); …` — except Go's `select` waits on three things at once (notify channel, shutdown, and — through the broadcast — the timer) without a lock.
- `ClaimJob` ≈ Quartz JDBC JobStore's "acquire next triggers" with `SELECT … FOR UPDATE`, but `SKIP LOCKED` lets concurrent workers take *different* rows instead of queueing on the same one (no `@Version` optimistic retry needed).
- `Budget` ≈ a Spring interface declared by the consumer module (like a port in hexagonal architecture): `jobs` owns the interface, `service` (Epic 6) implements it, so there is no package cycle — Go forbids import cycles at compile time.
- `context.WithoutCancel` ≈ copying the MDC to a new task that is not interrupted when the parent request is — logging context kept, cancellation dropped.
- `recover()` in a deferred func ≈ `try { handler.run() } catch (Throwable t)` around each job — but only for the current goroutine, which is why it must sit in the worker, not in `Run`.

### Architecture guardrails

- Layering unchanged: `jobs` imports `store`, `clock`, `logx`, `domain` only; never `service`/`pipeline` (D-077). `store` never imports `jobs` (hence `store.ClaimOrder` instead of `jobs.Lane` in the store API).
- SQL only in `queries/jobs.sql`; never edit `internal/store/sqlc/`.
- No `time.Now()` in `jobs`/`store`: claim time, timer arithmetic and `duration_ms` all use `q.clock.Now()`.
- Never increment `attempts` at claim (D-072); only `next` changes attempts.
- Only the lane workers (and `time.AfterFunc`'s callback) start goroutines here; every worker is owned by `Run`'s `WaitGroup` and exits on ctx cancel (project-context, Goroutines). No `time.After` in the loop; one timer per Runner with `Reset`/`Stop`.
- Log once where handled: the worker loop logs claim/lookup/finish failures; `store` only wraps and returns.
- Logs: standard keys only, plus `next_run_at` (D-282). Never log payloads.
- Context first parameter everywhere; never stored in a struct (`Runner` holds no ctx).

### Testing standards

- stdlib `testing` + go-cmp; unit tests `t.Parallel()` (each test builds its own Queue/fake/Runner — no shared state); integration tests `//go:build integration`, `TEST_DATABASE_URL`, reset per test, no `t.Parallel()`, `make test-integration` (`-p 1`, D-099). Never mock the DB in integration tests; the counting wrapper delegates to the real store.
- Wait for observable conditions with a deadline (channel or polled counter). The only fixed waits are the "nothing happens" intervals (200 ms unit, 500 ms integration) in the idle tests — they assert an absence and are allowed by the epic's "over a test interval".
- Every test that starts `Run` must cancel it and wait for it to return in `t.Cleanup` (a leaked worker would touch the next test's DB).
- jsonb normalises payloads — compare after `json.Unmarshal` (`samePayload`).

### Previous story intelligence (Story 4.1)

- Notes handed forward and applied here: take `Notified` before the claim (AC 2); wrap with `logContext`, convert with `JobFromRow`, pass the result to `Finish` (Task 4.4); DW-3 judged not needed (D-284).
- Review findings carried in: DW-72 (a, b) closed here, (c) and (d) placed (AC 8); DW-73 stays with Epic 6 (handlers).
- Patterns: sealed `store.Tx` (no fake Tx outside `store` — the lane needs none); `ErrNoRows` → "nothing" with nil error (like `InsertJob`); range-checked int conversions (`int32Of`, gosec G115); `math/rand/v2` top-level functions are goroutine-safe, a `*rand.Rand` is not (D-268); every quoted log line/key in the README must match the code (review rule since 3.4); `make test-integration` must pass twice in a row.
- 4.1's dev found an extra hard-coded migration count in `cmd/ask` (D-266). This story adds no migration, so no count changes.

### Git intelligence

Last commits: `2293d86` (Epic 3 code), `54e4019`/`e3aabc4` (docs). Story 4.1 is complete in the working tree but **not committed** yet (owner reviews and commits): `internal/jobs/*`, `internal/store/jobs.go`, `queries/jobs.sql`, migration 00007. Build on the working tree as it is; do not commit.

### Latest technical notes

- No new dependency. Go 1.27 (`go.mod`): Go ≥ 1.23 timers are unbuffered/GC-safe and `Reset`/`Stop` need no channel drain; `time.AfterFunc` returns a `*time.Timer` whose `Reset` re-schedules the func. `context.WithoutCancel` (≥ 1.21) is already used in `store/tx.go`. Loop-variable capture is per-iteration (≥ 1.22).
- PostgreSQL: `SELECT … ORDER BY … LIMIT 1 FOR UPDATE SKIP LOCKED` inside `UPDATE … WHERE id = (…)` is the standard queue claim; under READ COMMITTED a row being claimed by another transaction is skipped, and `min(run_at)` still counts it as `queued` until that transaction commits (the reason for the 1 s floor).
- sqlc v1.31.1, pgx v5 exec mode (D-100): no jsonb parameter in the new queries, so no `::text::jsonb` cast is needed.

### Project Structure Notes

- New: `internal/jobs/lane_integration_test.go`.
- Modified: `internal/jobs/{lane.go,lane_test.go,queue.go,queue_test.go,payloads.go,payloads_test.go}`, `internal/store/{jobs.go,jobs_integration_test.go,testhelpers_integration.go}`, `internal/store/queries/jobs.sql`, `internal/store/sqlc/jobs.sql.go` (generated), `internal/logx/logx.go`, `backend-go/README.md`, `_bmad-output/implementation-artifacts/deferred-work-v2.md`.
- Variances from the architecture text: `now`/`locked_at` from the Go clock instead of SQL `now()` (D-274); `LIMIT 1 FOR UPDATE SKIP LOCKED` order of clauses (equivalent in PostgreSQL); worker starts with a drain (D-277); the "reserve budget" step is a generic `Budget` hook on any Runner (D-280).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.2 (and 4.3–4.8 for scope)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Pipeline Architecture: "Concurrency model — one model, workers pull", "Job results and attempt accounting", Timeouts, Lease, Delivery semantics, Graceful shutdown, Required integration tests; Communication Patterns → Jobs; Process Patterns → Context, Errors; source tree (`jobs/lane.go`); Neon budget row (`jobs/lane.go` idle counting test)
- `_bmad-output/project-context-v2-go.md` → Goroutines and concurrency, context.Context, Job queue, Logging, Testing Rules, Anti-patterns (no periodic DB query; timer re-derived from the DB)
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-037, D-038, D-042, D-066, D-072, D-077, D-092, D-093, D-099, D-100, D-127, D-150, D-197, D-259, D-262, D-264, D-268, D-272, D-273…D-285
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-3, DW-57, DW-72, DW-73
- Previous story: `v2-4-1-jobs-schema-enqueue-in-transaction-and-job-results.md` (transition table, "Notes for Story 4.2", Review Findings)

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode, 2026-12-06)

### Debug Log References

- `sqlc generate` refused the Task 1.1 claim text: `column reference "lane" is ambiguous` (outer `UPDATE jobs` vs inner `jobs`). Aliased the subquery table (`jobs j`) — same SQL semantics, D-286.
- golangci-lint `contextcheck` flagged `context.Background()` in `LockJobForTest`; switched to `context.WithoutCancel(ctx)` (D-289).
- Verification (backend-go): `gofmt -l .` empty; `go build ./...` ok; `go vet ./...` and `go vet -tags integration ./...` ok; `golangci-lint run --build-tags integration` 0 issues (and without the tag: 0 issues); `sqlc diff` clean (v1.31.1); `go mod tidy -diff` clean; `go mod verify` all modules verified; `make test` all ok; `make test-integration` run 3× in a row, all ok (jobs 4.5–4.7 s, store 6.7–7.1 s); `go test -race -count=20 -tags integration ./internal/jobs/...` ok (65.9 s); `go test -race -count=20 ./internal/jobs/` ok.
- Mutation checks (each applied, run, restored; restore verified by diff / `sqlc diff`):
  1. `SKIP LOCKED` removed → `TestClaimJobSkipsLockedRow` FAILS (claim blocks until the 2 s deadline: `context deadline exceeded`).
  2. `Notified` taken after the drain → `TestRunnerNotifyBetweenClaimAndWaitIsNotLost` FAILS deterministically (job not run within 500 ms; D-290).
  3. Timer fire does not call `q.Notify` → `TestLaneTimerPicksUpRetry` and `TestLaneTimerRunsFutureJob` FAIL (second call / future job never runs, 5 s).
  4. Arm last-writer-wins → `TestLaneTimerArm` FAILS (later target replaces the deadline).
  5. `attempts = attempts + 1` in the claim → `TestClaimJobWritesLease` FAILS.
  6. Handler ctx derived from `jctx` without `WithoutCancel` → `TestRunnerHandlerContext` FAILS (`context canceled`).
  7. `recover` removed → `TestRunnerPanicIsRetry` crashes the test binary (`panic: kaboom`).
  8. 1 s floor removed → `TestLaneTimerArm` FAILS (at-now / past targets armed as given).

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous mode, 2026-12-06).
- Store: `ClaimJobByRunAt`, `ClaimJobBySortAt`, `NextJobRunAt` queries; `ClaimOrder`, `ClaimParams`, `(*Store).ClaimJob`, `(*Store).NextJobRunAt`; `GetJob` mapping extracted to `jobFromRow` (no behaviour change); `LockJobForTest` helper.
- `Queue.Finish` writes `Permanent(merge error)` when a `RetryWith` patch cannot be merged (DW-72 a, D-279); `TestFinishBadPatchWritesNothing` replaced by `TestFinishBadPatchIsPermanent` (two cases).
- `timeoutOf` per kind in `payloads.go` (+ `TestTimeoutOf`).
- `lane.go`: `LaneStore`, `Budget`, `RunnerConfig`, `Runner`, `Queue.NewRunner`, `Runner.Run` (N workers under a WaitGroup; timer stopped on return), worker loop (Notified → drain → wait), budget hook, claim, `runJob` (JobFromRow refusal → Permanent without handler; handler ctx `WithTimeout(WithoutCancel(logContext(parent, job)), timeoutOf)`; panic → Retry; Finish on a detached 5 s ctx — DW-72 b), `laneTimer` (AfterFunc → lane broadcast, earliest-wins, 1 s floor, 30 s re-arm after DB errors). The notifier is unchanged.
- `logx.KeyNextRunAt` added (D-282). README status sentence, layout row and eight log rows updated; `job dead` row names the new Permanent sources (D-292).
- Unit tests: `fakeLaneStore` (Store + LaneStore), `TestNewRunnerRejects`, `TestLaneTimerArm`, `TestRunnerRunsDueJobsAndStops`, `TestRunnerNotifyBetweenClaimAndWaitIsNotLost`, `TestRunnerHandlerContext`, `TestRunnerPanicIsRetry`, `TestRunnerLogsStartAndFinish`, `TestRunnerRefusedRow`, `TestRunnerBudget`, `TestRunnerDBErrors`, `TestRunnerIdleMakesNoCalls`, compile-time interface checks.
- Integration tests: store — claim order (both orders, id tie-break), unknown order, not-due/other-lane/non-queued excluded, lease written (attempts unchanged), SKIP LOCKED with a held lock, 8 concurrent claims → one winner, `NextJobRunAt`; lane (real Postgres, `clock.System`, counting store) — (a) commit → run, (b) rollback → never run, (c) retry picked up by the DB-armed timer not before `run_at`, (d) future `RunAt`, (e) 4 workers × 30 jobs exactly once, (f) zero DB calls over 500 ms idle after the start drain and after a job.
- Interpretations recorded: refused row logs no `job finished` (D-287); Budget release asserted per reservation (D-288); 500 ms wait in the notify-race test (D-290); idle-after-job stability condition (D-291).
- Not done (scope, AC 8): no `main.go` wiring, boot reset, shutdown grace, debugging-guide chapter (4.3/4.8). The engineering journal entry is left to the orchestrator.

### File List

- `backend-go/internal/store/queries/jobs.sql` (modified — three queries appended)
- `backend-go/internal/store/sqlc/jobs.sql.go` (regenerated)
- `backend-go/internal/store/jobs.go` (modified)
- `backend-go/internal/store/jobs_integration_test.go` (modified)
- `backend-go/internal/store/testhelpers_integration.go` (modified)
- `backend-go/internal/jobs/lane.go` (modified)
- `backend-go/internal/jobs/lane_test.go` (modified)
- `backend-go/internal/jobs/lane_integration_test.go` (new)
- `backend-go/internal/jobs/queue.go` (modified)
- `backend-go/internal/jobs/queue_test.go` (modified)
- `backend-go/internal/jobs/payloads.go` (modified)
- `backend-go/internal/jobs/payloads_test.go` (modified)
- `backend-go/internal/logx/logx.go` (modified)
- `backend-go/README.md` (modified)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-3, DW-72)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-286…D-292)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — status)
- `_bmad-output/implementation-artifacts/v2-4-2-lane-worker-loop-with-skip-locked-claim-and-db-armed-timer.md` (this record)

### Change Log

- 2026-12-06: Code review (D-293): 7 patches applied (stale timer deadline, missing-timeout guard, nil Budget values, Budget/Run doc contract, idle tests assert an unarmed timer, README row); DW-74, DW-75 deferred. Status → done.
- 2026-12-06: Story 4.2 implemented — SKIP LOCKED claim and next-run queries, lane Runner with DB-armed timer and budget hook, Finish falls back to Permanent, per-kind timeouts, unit + integration tests, README and tracking updates. Status → review.
