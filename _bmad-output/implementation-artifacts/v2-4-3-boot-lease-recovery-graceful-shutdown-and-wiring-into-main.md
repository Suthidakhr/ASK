---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.3: Boot lease recovery, graceful shutdown and wiring into main

Status: done

<!-- ASK v2 story. Sprint key: v2-4-3-boot-lease-recovery-graceful-shutdown-and-wiring-into-main (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want the queue to recover cleanly after a crash or redeploy and stop cleanly on SIGTERM,
so that jobs left `running` by a dead process are retried and deploys do not corrupt state.

**Implements:** D-038 🔁 D-072, D-066, D-092 🔁 D-296, D-093 · **Requirements:** AR10 (boot lease recovery, dead-letter), FR-A02 (mechanism: no job stranded), NFR-R01, NFR-R03 (one failing job must not block the others — a crash-looping job takes the whole service down; corrected in code review, D-312) · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-294…D-305 · **Closes deferred items:** DW-72 (d), DW-75 (a, b) · **Re-defers:** DW-72 (c) (D-302) · **Opens:** DW-76 (Epic 8 host stop timeout), DW-77 (planning text lags D-296/D-300)

> **Read this first — one deliberate change to the epic text.** The epic AC says a job found `running` at boot goes back to `queued` "attempts unchanged". This story counts **one attempt** for such a row and marks it `dead` when that reaches `max_attempts` (D-296, revises D-092's attempt rule; D-092's "every running row, whatever its lease age" is kept). Reason: a job that crashes the process (OOM, fatal error, panic in a goroutine the handler started) would otherwise crash-loop the service forever — taking the frontend API down on every boot and repeating a paid Claude call each time (DW-75 b). A graceful shutdown still costs nothing (D-093 `interrupted`, AC 4). Everything below already follows D-296.

## Acceptance Criteria

1. **Boot recovery (D-092 🔁 D-296, AR10).** `(*jobs.Queue).Recover(ctx, s jobs.RecoveryStore) (recovered int, err error)` runs **one** statement (`store.RecoverRunningJobs`) that changes **every** `running` row, whatever its `locked_at` age (a lease taken 1 ms ago is recovered too — single instance, the previous process is gone): `attempts = LEAST(attempts + 1, max_attempts)`; if `attempts + 1 >= max_attempts` → `status='dead'`, `outcome='failed'`, `finished_at=now`; else `status='queued'`, `outcome=NULL`, `finished_at=NULL`; always `last_error='jobs: the process stopped while this job was running (boot recovery)'`, `locked_at=NULL`, `locked_by=NULL`, `updated_at=now`; `run_at`, `deferrals`, `payload` unchanged. `now` comes from the queue's clock. Rows in any other status are untouched. Per recovered row: WARN `job recovered` (`job_id`, `job_kind`, `lane`, `attempt` = the row's new `attempts`, + `request_id` if set); per row killed: ERROR `job dead` (same keys + `outcome`=`failed`, `err`=the recovery `last_error`). A DB error is returned wrapped `jobs: boot recovery: …` and **boot fails** (D-297).
2. **Recovery happens before any worker exists (D-297, D-302).** In `serve`, `Recover` runs after `store.Open` and before the demo seed, the listener and the workers; no `Runner.Run` is started until it has returned. After the runners are started, `main` calls `q.Notify(jobs.LaneDefault)` and `q.Notify(jobs.LaneAnalysis)` (redundant with each worker's start drain, D-277, and harmless; kept so the boot sequence reads as the architecture states it).
3. **Wiring in `main.go` (D-066, D-299, D-300, D-301).** `serve` builds `jobs.NewQueue(db, clk, cfg.JobMaxDeferrals)` (now returns an error for `maxDeferrals < 1` or a nil store — DW-72 d), one `jobs.NewRegistry()` shared by both lanes, and two runners: default lane `Workers: 1`, analysis lane `Workers: cfg.AnalysisConcurrency` (`ANALYSIS_CONCURRENCY`, integer 1–4, default 2, invalid → boot fails naming the variable), each with `Handler: registry.Handle`, `Budget: nil`, `Grace: jobs.ShutdownGrace`. One INFO `lane started` per lane (`lane`, `workers`). **No handler is registered in this story** — none exists yet (housekeeping 4.5, `noop` dev-only 4.7, `ingest_news` 5.3, `analyze_article` 6.4, `daily_brief`/`cluster_themes` 7.1/7.2); a comment at the `NewRegistry` call lists them. No `JOB_LEASE` variable is added (D-300).
4. **Handler registry (D-299).** `jobs.Registry`: `Register(k Kind, h Handler) error` refuses a kind `LaneOf` does not know, a nil handler and a second registration of the same kind; `Handle(ctx, job) Result` calls the registered handler, and for an unregistered kind returns `Permanent(fmt.Errorf("jobs: no handler registered for kind %q", job.Kind))` — the ERROR is the existing `job dead` line written by `Finish` (log once where handled; no second ERROR line).
5. **Shutdown sequence (D-294, architecture "Graceful shutdown").** On SIGTERM/SIGINT (root ctx cancelled), in this order:
   1. *(hook — Story 4.4 inserts "stop the scheduler and wait for it" here; a comment marks the spot)*
   2. workers stop claiming: `main` cancels the workers' ctx (`stopClaiming()`); a worker waiting returns at once, a worker between jobs claims nothing more;
   3. handlers still running get up to `jobs.ShutdownGrace` = **20 s** (measured from step 2) to finish; a result returned within the grace is written normally (`Finish`);
   4. when the grace expires the lane logs WARN `lane shutdown grace expired` (`lane`) and cancels the handlers still running;
   5. a job whose handler was cancelled by step 4 and did not return `Done` is re-queued (AC 6);
   6. `main` waits for every worker to return (`Runner.Run` returned) and for the HTTP server to finish draining (it drains **concurrently** from the same signal, up to `httpapi.ShutdownTimeout` 20 s), logs INFO `workers stopped`, then
   7. the pool closes (the existing `defer db.Close()`), so every write above has its connection.
   Worst case ≈ 20 s grace + 5 s write ≈ 25 s. The workers' ctx is `context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))` — derived from the root for values, cancelled only by step 2, so step 1 can run first (D-294). If `httpapi.Serve` returns an error before any signal, the same sequence (steps 1–7) runs and that error is returned.
6. **Interrupted re-queue (D-093, D-295).** A handler is "interrupted" when the lane's abort (step 4) fired **before the handler returned** and its result is not `Done` (a `Done` returned under cancellation is written as `Done` — the work committed). The row is written with `store.RequeueInterruptedJob(ctx, id, now)`: `status='queued'`, `run_at=now` (queue clock), `outcome='interrupted'`, `locked_at=NULL`, `locked_by=NULL`, `updated_at=now`; `attempts`, `deferrals`, `payload`, `last_error`, `finished_at` (NULL) unchanged; guarded by `status='running'` (0 rows → error matching `domain.ErrConflict`). The write runs on `context.WithTimeout(context.WithoutCancel(jobCtx), 5*time.Second)`. Success → WARN `job interrupted` (job keys + `outcome`=`interrupted`) then INFO `job finished` (`outcome`=`interrupted`, `duration_ms`). Failure → ERROR `job interrupt failed` (job keys + `err`), no `job finished` line; the row stays `running` and the next boot's `Recover` re-queues it (AC 1 — counting the attempt, D-296).
7. **A claim in flight is not cut by shutdown (DW-75 a, D-298).** `ClaimJob` runs on `context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)` with `claimTimeout = 5 s`: cancelling the workers' ctx no longer aborts an UPDATE the server may already have committed. A row returned by such a claim runs under the grace like any other running job (AC 5/6). The drain still checks `ctx.Err()` before every claim, so no claim **starts** after step 2. A claim error is logged WARN `job claim failed` as today; when the workers' ctx is already cancelled the worker then returns without re-arming.
8. **Config (D-300).** `ANALYSIS_CONCURRENCY`: integer 1–4, default 2, error `config: ANALYSIS_CONCURRENCY: must be an integer from 1 to 4, got "<raw>"`; field `AnalysisConcurrency int` with tag `env:"ANALYSIS_CONCURRENCY"`, appended **last** in `fields()` (D-271 order rule); added to `config_test.go`, `backend-go/.env.example`, the README configuration table and the debugging guide §1 environment table; `cmd/ask` integration `setDatabaseEnv` clears it.
9. **Unit tests** (stdlib `testing`, `t.Parallel()`, no sleeps to wait for work — Task 6) and **integration tests** (`//go:build integration`, real PostgreSQL, Task 7) pass, including the two the epic requires: (i) SIGTERM with a running job → after the grace the row is `queued`, `run_at` = the interrupt time, `attempts` unchanged, `outcome='interrupted'`; (ii) the interrupted write fails → the row stays `running` → `Recover` (next boot) re-queues it and a new lane runs it.
10. **Scope (D-304).** No scheduler (4.4 — only the hook comment), no purge/housekeeping handler (4.5), no `/internal/*` routes or stats (4.6), no `noop` kind (4.7), no Epic 4 guide chapter (4.8, DW-57 stays open), no real `Budget` (Epic 6, DW-74), no enqueue from `service.News.Ingest` (6.5), no lease reaper and no `locked_by` fencing (DW-72 c, D-302), no `JOB_LEASE` variable (D-300). No new dependency, no migration, no route change, nothing under `backend/` or `frontend/`, `docs/api.md` untouched.

## Tasks / Subtasks

- [x] **Task 1 — store: recovery and interrupted re-queue (AC 1, 6)**
  - [x] 1.1 Append to `internal/store/queries/jobs.sql`, then `make generate` (commit `internal/store/sqlc/jobs.sql.go`; `sqlc diff` clean). PostgreSQL evaluates every `SET` expression against the **old** row, so `attempts + 1` means the same thing in each `CASE`:
    ```sql
    -- name: RecoverRunningJobs :many
    -- Boot recovery (D-092, D-296): the single instance's previous process is
    -- gone, so every running row is re-queued whatever its lease age. The lost
    -- run counts one attempt, so a job that crashes the process dies after
    -- max_attempts boots instead of crash-looping. run_at is kept (already due).
    -- Must run before any worker of this process claims (D-297).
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
    -- changes; the caller treats 0 rows as an error.
    UPDATE jobs SET
        status     = 'queued',
        run_at     = sqlc.arg(now),
        outcome    = 'interrupted',
        locked_at  = NULL,
        locked_by  = NULL,
        updated_at = sqlc.arg(now)
    WHERE id = sqlc.arg(id) AND status = 'running';
    ```
    If sqlc types the `CASE … sqlc.arg(now)` branch oddly, keep the explicit `::timestamptz` cast (as `NextJobRunAt` does); never hand-edit generated code (D-286 precedent: adjust the SQL, record the reason).
  - [x] 1.2 `internal/store/jobs.go`:
    ```go
    // RecoverRunningJobs re-queues (or, at max_attempts, kills) every running
    // job — boot recovery, D-092/D-296 — and returns the changed rows by id.
    func (s *Store) RecoverRunningJobs(ctx context.Context, now time.Time) ([]Job, error)

    // RequeueInterruptedJob puts a running job back to queued with run_at = now
    // and outcome interrupted, attempts unchanged (D-093). A job that is not
    // running is an error matching domain.ErrConflict.
    func (s *Store) RequeueInterruptedJob(ctx context.Context, id int64, now time.Time) error
    ```
    Map rows with `jobFromRow`; sort the result by `ID` (`slices.SortFunc`) — `UPDATE … RETURNING` has no order and the boot log should be deterministic. Errors wrapped `store: recover running jobs: %w` / `store: requeue interrupted job %d: %w`; 0 rows → `fmt.Errorf("store: requeue interrupted job %d: not running: %w", id, domain.ErrConflict)` (same shape as `FinishJob`). Both on `s.q` (pool, autocommit).
- [x] **Task 2 — `jobs`: queue API (AC 1, 3, 6; DW-72 d)** in `internal/jobs/queue.go` and `result.go`
  - [x] 2.1 `Store` gains its third method (1–3-method rule still holds):
    ```go
    type Store interface {
        InsertJob(ctx context.Context, tx store.Tx, j store.NewJob) (id int64, inserted bool, err error)
        FinishJob(ctx context.Context, u store.JobUpdate) error
        RequeueInterruptedJob(ctx context.Context, id int64, now time.Time) error
    }

    // RecoveryStore is what boot recovery needs (consumer-defined); *store.Store implements it.
    type RecoveryStore interface {
        RecoverRunningJobs(ctx context.Context, now time.Time) ([]store.Job, error)
    }
    ```
  - [x] 2.2 `func NewQueue(s Store, c clock.Clock, maxDeferrals int) (*Queue, error)`: nil `s` → `jobs: new queue: nil store`; `maxDeferrals < 1` → `jobs: new queue: max deferrals %d, want >= 1` (every `Defer` would otherwise kill the job; config already bounds 1–1000). Update the three test call sites (`queue_test.go` `newTestQueue`, `queue_integration_test.go` `queueDB`, `lane_integration_test.go` `laneDB`) to check the error.
  - [x] 2.3 `result.go`: `OutcomeInterrupted = "interrupted"` next to `OutcomeFailed`; unexported `func (r Result) isDone() bool { return r.kind == resultDone }`.
  - [x] 2.4 `func (q *Queue) Recover(ctx context.Context, s RecoveryStore) (int, error)` — exactly AC 1. Build each line's logger with `logx.From(ctx).With(logx.KeyJobID, row.ID, logx.KeyJobKind, row.Kind, logx.KeyLane, row.Lane, logx.KeyAttempt, row.Attempts)` (+ `logx.KeyRequestID` when `row.RequestID != nil`); do **not** use `logContext` here (it would log `attempts + 1`, the *next* attempt; here `attempt` names the attempt that was lost). `row.Status == string(StatusDead)` → ERROR `job dead` with `logx.KeyOutcome, OutcomeFailed, logx.KeyErr, *row.LastError`; else WARN `job recovered`. It does not notify (AC 2: `main` notifies after the runners start).
  - [x] 2.5 `func (q *Queue) interrupt(ctx context.Context, job Job) error` (unexported; only the lane calls it): `q.store.RequeueInterruptedJob(ctx, job.ID, q.clock.Now())`; error → `fmt.Errorf("jobs: interrupt job %d: %w", job.ID, err)`; success → WARN `job interrupted` with `logx.KeyOutcome, OutcomeInterrupted` (ctx carries the job keys from `logContext`).
- [x] **Task 3 — `jobs`: registry (AC 4)** — new `internal/jobs/registry.go`:
  ```go
  // Registry maps each job kind to its handler (≈ a Spring Map<String, Handler>
  // of beans, filled by hand in main.go). Register everything before any
  // Runner starts: Register is not safe for concurrent use with Handle.
  type Registry struct{ handlers map[Kind]Handler }

  func NewRegistry() *Registry
  func (g *Registry) Register(k Kind, h Handler) error // unknown kind / nil h / duplicate → error ("jobs: register %s: …")
  func (g *Registry) Handle(ctx context.Context, job Job) Result
  ```
  `Handle` is passed as a method value (`Handler: reg.Handle`) to both runners; `JobFromRow` already guarantees the job's lane matches its kind.
- [x] **Task 4 — lane: grace, abort, interrupted, detached claim (AC 5–7)** in `internal/jobs/lane.go`
  - [x] 4.1 Constants and config:
    ```go
    // ShutdownGrace is how long handlers still running when the lane stops
    // claiming get to finish before they are cancelled (architecture
    // "Graceful shutdown"); main passes it to every Runner.
    const ShutdownGrace = 20 * time.Second

    // claimTimeout bounds a claim that shutdown no longer cancels (DW-75 a, D-298).
    const claimTimeout = 5 * time.Second
    ```
    `RunnerConfig` gains `Grace time.Duration // 0 → ShutdownGrace; < 0 → NewRunner error`; `Runner` gains `grace time.Duration`. Update the `RunnerConfig.Handler` comment ("Story 4.3 passes a registry-by-kind handler" → "main passes Registry.Handle").
  - [x] 4.2 `Run` (keep the WaitGroup ownership; the one helper goroutine is owned by `Run`, which waits on `stopped` before returning):
    ```go
    func (r *Runner) Run(ctx context.Context) {
        // abort cancels the handlers still running when the grace runs out. It
        // keeps ctx's values (logger) but not its cancellation.
        abort, cancelAbort := context.WithCancel(context.WithoutCancel(ctx))
        defer cancelAbort()
        var wg sync.WaitGroup
        for i := 1; i <= r.workers; i++ {
            worker := fmt.Sprintf("%s-%d", r.lane, i)
            wg.Add(1)
            go func() { defer wg.Done(); r.work(ctx, abort, worker) }()
        }
        stopped := make(chan struct{})
        go func() { wg.Wait(); close(stopped) }()

        <-ctx.Done() // stop claiming (workers return once their current job is written)
        grace := time.NewTimer(r.grace)
        defer grace.Stop()
        select {
        case <-stopped:
        case <-grace.C:
            logx.From(ctx).Warn("lane shutdown grace expired", logx.KeyLane, string(r.lane))
            cancelAbort()
            <-stopped
        }
        r.timer.stop()
    }
    ```
    Pass `abort` as a parameter `work(ctx, abort, worker)` → `drain(ctx, abort, worker)` → `runJob(ctx, abort, parent, row, release)` (never store a ctx in the struct). A handler that ignores cancellation keeps `Run` waiting: accepted (it is a handler bug; a second signal force-quits — `main` already restores default handling after the first; the host's stop timeout is the last bound, DW-76). Rewrite the `Run` doc comment: ctx cancel = stop claiming; running handlers get the grace, then are cancelled and re-queued as `interrupted`.
  - [x] 4.3 `drain`: the claim becomes
    ```go
    cctx, ccancel := context.WithTimeout(context.WithoutCancel(ctx), claimTimeout)
    row, claimed, err := r.store.ClaimJob(cctx, store.ClaimParams{…unchanged…})
    ccancel()
    if err != nil {
        release()
        logger.Warn("job claim failed", logx.KeyLane, string(r.lane), logx.KeyErr, err.Error())
        if ctx.Err() != nil {
            return // shutting down: no re-arm
        }
        r.armAt(ctx, r.q.clock.Now().Add(errorRearm))
        return
    }
    ```
    Everything else in `drain` (budget hook, `for ctx.Err() == nil`, `NextJobRunAt` on `ctx`) is unchanged.
  - [x] 4.4 `runJob`: replace the handler block with
    ```go
    hctx, cancel := context.WithTimeout(context.WithoutCancel(jctx), timeout)
    // Shutdown after the grace cancels the handler too (D-295); AfterFunc
    // starts no goroutine until abort is done.
    stopAbort := context.AfterFunc(abort, cancel)
    res := r.call(hctx, job)
    aborted := !stopAbort() // false from stop: the abort already fired, before the handler returned
    cancel()
    if aborted && !res.isDone() {
        r.interrupt(jctx, job, start)
        return
    }
    r.finish(jctx, job, res, start)
    ```
    and add
    ```go
    // interrupt re-queues a job cancelled by shutdown (D-093) on a ctx detached
    // from shutdown and bounded like finish. A failed write leaves the row
    // running until the next boot's Recover (D-296).
    func (r *Runner) interrupt(jctx context.Context, job Job, start time.Time) {
        ictx, icancel := context.WithTimeout(context.WithoutCancel(jctx), finishTimeout)
        err := r.q.interrupt(ictx, job)
        icancel()
        if err != nil {
            logx.From(jctx).Error("job interrupt failed", logx.KeyErr, err.Error())
            return
        }
        logx.From(jctx).Info("job finished", logx.KeyOutcome, OutcomeInterrupted, logx.KeyDurationMS, r.q.clock.Now().Sub(start).Milliseconds())
    }
    ```
    The refused-row path (`JobFromRow` / `timeoutOf` errors) is unchanged — no handler, so nothing to interrupt. A panic after the abort is a `Retry` from `call`, so it is also re-queued as `interrupted`.
- [x] **Task 5 — config, logx, main (AC 2, 3, 5, 8)**
  - [x] 5.1 `internal/config/config.go`: `envAnalysisConcurrency = "ANALYSIS_CONCURRENCY"`, `defaultAnalysisConcurrency = 2`, `parseAnalysisConcurrency(raw)` (same shape as `parseJobMaxDeferrals`, bounds 1–4), field + `fields()` row appended last. `config_test.go`: default 2; `1`, `4` accepted; `0`, `5`, `-1`, `abc`, `2.5` → error naming the variable and quoting the raw value; the fields/tag consistency test stays green.
  - [x] 5.2 `internal/logx/logx.go`: `KeyWorkers = "workers"` with a comment ("boot-only: worker count of a lane, `lane started`, D-303"), next to `KeyPort`. Do not edit project-context (DW-77 records the lag, as D-282 did).
  - [x] 5.3 `cmd/ask/main.go` `serve` — new order (update the doc comment): config → logger → migrate → `store.Open` → **queue + `Recover`** → demo seed → services → **registry + runners** → listen → **start runners → notify both lanes** → serve → **shutdown sequence**. Skeleton (names may differ; the order may not):
    ```go
    bootCtx := logx.NewContext(ctx, logger)
    q, err := jobs.NewQueue(db, clk, cfg.JobMaxDeferrals)
    if err != nil {
        return err
    }
    // D-092/D-296: before any worker of this process can claim (D-297).
    if _, err := q.Recover(bootCtx, db); err != nil {
        return err
    }
    // … demo seed, services, deps, srv as today …

    // Handlers by kind. None exists yet: housekeeping (4.5), noop (4.7, dev
    // only), ingest_news (5.3), analyze_article (6.4), daily_brief and
    // cluster_themes (7.1, 7.2). Until then a claimed job is dead with
    // "no handler registered" (nothing enqueues before Story 4.4).
    reg := jobs.NewRegistry()
    var runners []*jobs.Runner
    for _, rc := range []jobs.RunnerConfig{
        {Lane: jobs.LaneDefault, Workers: 1, Handler: reg.Handle, Grace: jobs.ShutdownGrace},
        {Lane: jobs.LaneAnalysis, Workers: cfg.AnalysisConcurrency, Handler: reg.Handle, Grace: jobs.ShutdownGrace},
    } {
        r, err := q.NewRunner(db, rc)
        if err != nil {
            return err
        }
        runners = append(runners, r)
        logger.Info("lane started", logx.KeyLane, string(rc.Lane), logx.KeyWorkers, rc.Workers)
    }

    ln, err := net.Listen(…) // unchanged; on error return before any worker starts
    …
    // Workers: values from ctx, cancellation only from the shutdown sequence (D-294).
    workCtx, stopClaiming := context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))
    defer stopClaiming()
    var workers sync.WaitGroup
    for _, r := range runners {
        workers.Add(1)
        go func() { defer workers.Done(); r.Run(workCtx) }()
    }
    q.Notify(jobs.LaneDefault)
    q.Notify(jobs.LaneAnalysis)

    httpDone := make(chan error, 1)
    go func() { httpDone <- httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout) }()
    var httpErr error
    httpReturned := false
    select {
    case <-ctx.Done(): // SIGTERM/SIGINT: the HTTP server starts draining on its own
    case httpErr = <-httpDone:
        httpReturned = true
    }

    // Shutdown sequence (architecture "Graceful shutdown", D-294). Order matters.
    // (1) Story 4.4: stop the scheduler here and wait for it, before the workers stop claiming.
    // (2) Workers stop claiming; each lane gives running handlers ShutdownGrace,
    //     then cancels them and re-queues their jobs as interrupted (D-093).
    stopClaiming()
    workers.Wait()
    logger.Info("workers stopped")
    // (3) The HTTP server has been draining concurrently (≤ ShutdownTimeout).
    if !httpReturned {
        httpErr = <-httpDone
    }
    return httpErr // (4) the deferred db.Close() runs last
    ```
    The "service configured" line, the seed, deps and the listener stay as they are. `main.go` may start goroutines (project-context); each one is waited for before `serve` returns.
- [x] **Task 6 — unit tests (`t.Parallel()`; wait on channels/conditions with the existing `waitFor` 5 s deadline; real short graces of 50–200 ms are the only timed intervals) (AC 1, 4–8)**
  - [x] 6.1 Fakes: `fakeLaneStore` gains `requeues []int64`, `requeueErr error`, `claimCtxErrs []error` (records `ctx.Err()` seen by each `ClaimJob`) and `RequeueInterruptedJob` (records; when no error, sets the row `queued`, `RunAt=now`, clears `LockedBy`); `fakeStore` (queue_test) gains `RequeueInterruptedJob` recording `(id, now)` and returning `requeueErr`. Compile-time checks: add `_ RecoveryStore = (*store.Store)(nil)`.
  - [x] 6.2 `TestNewQueueRejects`: nil store; `maxDeferrals` 0 and −1 → errors; 1 → ok.
  - [x] 6.3 `TestRegistry` (table): unknown kind (`"noop"`, `""`), nil handler, duplicate → `Register` errors; registered kind → its handler's result; unregistered known kind (`ingest_news`) → a `Permanent` whose error text is `jobs: no handler registered for kind "ingest_news"`; through `Finish` (fake store) → one `JobUpdate` `dead`/`failed` and one ERROR `job dead` line, no other ERROR line.
  - [x] 6.4 `TestQueueRecover`: fake `RecoveryStore` returning one queued row (attempts 1, `request_id` set) and one dead row → WARN `job recovered` with `job_id`, `job_kind`, `lane`, `attempt`=1, `request_id`; ERROR `job dead` with `outcome`=`failed` and the recovery `err`; returns 2; the `now` passed is the fixed clock's; a store error → `jobs: boot recovery:` wrapping it (`errors.Is`), no log line.
  - [x] 6.5 `TestQueueInterrupt`: store receives `(job.ID, testNow)`; WARN `job interrupted` with `outcome`=`interrupted`; store error wrapped `jobs: interrupt job`.
  - [x] 6.6 `TestNewRunnerRejects`: add `Grace: -1` → error; `Grace: 0` → `r.grace == ShutdownGrace`.
  - [x] 6.7 `TestRunnerShutdownInterruptsAfterGrace`: handler closes `started`, blocks on `<-ctx.Done()`, returns `Retry(ctx.Err())`; `Grace: 100ms`; cancel Run's ctx at `t0` → the handler's ctx is done no earlier than `t0+100ms`; `Run` returns; exactly one requeue for the job id, **no** `FinishJob`; logs in order: WARN `lane shutdown grace expired` (`lane`), WARN `job interrupted` (job keys, `outcome`), INFO `job finished` (`outcome`=`interrupted`, has `duration_ms`).
  - [x] 6.8 `TestRunnerShutdownJobFinishesWithinGrace`: `Grace: 5s`; handler blocks until the test cancels Run's ctx, then returns `Done("ok")` after ~20 ms with `ctx.Err() == nil` → one `FinishJob` `succeeded`, no requeue, no `grace expired` line, `Run` returns well under the grace (< 2 s).
  - [x] 6.9 `TestRunnerShutdownKeepsDoneAfterAbort`: `Grace: 50ms`; handler waits for `ctx.Done()` then returns `Done("late")` → `FinishJob` `succeeded` with outcome `late`, no requeue.
  - [x] 6.10 `TestRunnerShutdownPanicAfterAbortIsInterrupted`: handler waits for `ctx.Done()` then panics → requeue (not a `Retry` `FinishJob`), ERROR `job handler panicked` still logged.
  - [x] 6.11 `TestRunnerInterruptWriteFails`: `requeueErr` set → ERROR `job interrupt failed` with `err`; no `job finished` line; `Run` returns.
  - [x] 6.12 `TestRunnerStopsClaimingOnCancel`: two due jobs; the first handler cancels Run's ctx and returns `Done` → exactly one `ClaimJob` call, one `FinishJob`, the second row still `queued`.
  - [x] 6.13 `TestRunnerClaimSurvivesShutdown` (DW-75 a): `onClaim(1)` cancels Run's ctx (the claim is "in flight") and the fake returns a due row → `claimCtxErrs[0] == nil`, the handler runs and its `Done` is written (within the default grace).
  - [x] 6.14 Existing lane tests stay green unchanged (they build `RunnerConfig` without `Grace` → 20 s; `TestRunnerHandlerContext` still proves the handler ctx is not done right after Run's ctx is cancelled). If any needs a change, record why in the Debug Log.
- [x] **Task 7 — integration tests (`//go:build integration`, real Postgres, reset per test, no `t.Parallel()`, `make test-integration`) (AC 1, 2, 5, 6, 9)**
  - [x] 7.1 `internal/store/jobs_integration_test.go`:
    - `TestRecoverRunningJobs`: rows — A running, attempts 0/max 3, `locked_at` **now** (fresh lease) → queued, attempts 1, outcome NULL, `finished_at` NULL; B running, attempts 2/max 3 → dead, attempts 3, outcome `failed`, `finished_at = now`; C queued, D succeeded, E dead → untouched (compare full rows before/after); for A and B: `locked_at`/`locked_by` NULL, `last_error` = the recovery text, `run_at`/`deferrals`/`payload` unchanged, `updated_at = now`. Returned slice = [A, B] in id order. Second call → empty slice, no error.
    - `TestRecoverRunningJobsBoundsACrashLoop`: one job max 3; three rounds of `MarkJobRunningForTest` + `RecoverRunningJobs` → queued (1), queued (2), dead (3) `failed`.
    - `TestRequeueInterruptedJob`: running row with attempts 1, deferrals 2, a `last_error` → queued, `run_at = now`, outcome `interrupted`, attempts/deferrals/payload/`last_error` unchanged, `locked_*` NULL, `finished_at` NULL; calling again → `errors.Is(err, domain.ErrConflict)`; a queued row → `ErrConflict`.
  - [x] 7.2 New `internal/jobs/shutdown_integration_test.go` (reuse `laneDB`, `countingStore`, `enqueue`, `waitStatus`, `waitFor`; give `countingStore` a `RequeueInterruptedJob` that delegates and a `failRequeue bool` that returns an error instead):
    - **(AC 9 i) `TestShutdownRequeuesInterruptedJob`**: default lane, `Grace: 200ms`; handler signals `started`, blocks on `<-ctx.Done()`, returns `Retry(ctx.Err())`; enqueue `IngestNews(slot)` with `slot` 1 min in the past (due at once); wait `started`; record `t0`; cancel Run's ctx; wait for `Run` to return (deadline 5 s) → row `queued`, attempts 0, outcome `interrupted`, `run_at` within `[t0+200ms−50ms, now]` (clock.System, truncate to µs), `locked_by` NULL, `finished_at` NULL. Then start a **new** Runner with a `Done` handler → the job runs and ends `succeeded` (the re-queue is claimable at once).
    - **(AC 9 ii) `TestShutdownInterruptWriteFailureIsRecoveredAtBoot`**: same, with `failRequeue = true` → after `Run` returns the row is still `running` with `locked_by = "default-1"`; then `q.Recover(ctx, db)` returns 1 → row `queued`, attempts 1, `last_error` = the recovery text, a WARN `job recovered` line carrying its `job_id`; a new Runner with a `Done` handler runs it to `succeeded`.
    - `TestBootRecoveryThenLaneRunsJob` (architecture "boot with a stale running job recovers it"): enqueue, `MarkJobRunningForTest` (fresh `locked_at`), `Recover`, start a lane → `succeeded`, attempts 1.
  - [x] 7.3 `cmd/ask/main_integration_test.go`:
    - `setDatabaseEnv` clears `ANALYSIS_CONCURRENCY`.
    - **Replace** `TestReadyIsUnavailableWhenTheDatabaseIsDown` with `TestRunFailsWhenTheDatabaseIsDown` (D-297): same env (pool URL on a free port, direct URL valid) → `run()` returns an error containing `jobs: boot recovery`; the log has no `http server started` line. (`/ready` → 503 on an unreachable pool stays covered by `TestHealthAnswersWhenThePoolIsClosed`.)
    - `TestRunSkipsMigrationsWhenDisabled`: first `resetDatabase` + `run(ctx, []string{"migrate","up"}, …)`, so the boot recovery finds the `jobs` table whatever ran before (today it relies on test order).
    - `TestRunServesUntilCancelled`: expected counts gain `"lane started": 2`, `"workers stopped": 1`, `"job recovered": 0`; both `lane started` lines appear before `http server started`; `workers` is 1 for `default` and 2 for `analysis`.
    - New `TestRunRecoversRunningJobsAndStopsWorkers`: `resetDatabase`; `run(migrate up)`; open a store on `TEST_DATABASE_URL`, enqueue one `jobs.IngestNews(slot)` through `jobs.NewQueue` + `WithTx` (fresh table → id 1), `MarkJobRunningForTest(1)`, close that store; set `ANALYSIS_CONCURRENCY=3`; `startServer` → poll `GetJob(1)` (second store) until `dead`; stop. Assert the path recovered (attempts 0 → 1, queued) → claimed → registry `Permanent` (attempts `min(1+1, 3)` = 2): the final row is `dead`, outcome `failed`, attempts 2, `last_error` contains `no handler registered for kind "ingest_news"` (IngestNews' max attempts is 3, so the recovery itself does not kill it); the log has one WARN `job recovered` with `job_id` 1 **before** `http server started`, `lane started` for `analysis` with `workers` 3, one ERROR `job dead`, one `workers stopped`, and `server stopped`.
- [x] **Task 8 — docs and tracking**
  - [x] 8.1 `backend-go/README.md`: status sentence — `main.go` now runs both lanes (boot recovery, 20 s graceful shutdown) with an empty handler registry; nothing enqueues jobs yet (scheduler 4.4). Layout row for `cmd/ask/main.go`: add "→ job queue (boot recovery) → … → workers (2 lanes) → shutdown: stop claiming, 20 s grace, re-queue interrupted, close pool". Layout row for `internal/jobs/`: add "registry by kind; boot recovery; shutdown grace". Config table: `ANALYSIS_CONCURRENCY` row; `JOB_MAX_DEFERRALS` row loses "(… wired into `main.go` by Story 4.3)". Log table — add rows (no "(once workers run)" marker on new rows; remove that marker from existing job rows — workers run now): `lane started` (INFO; `lane`, `workers`), `job recovered` (WARN; `job_id`, `job_kind`, `lane`, `attempt` = the attempt lost, + `request_id`), `lane shutdown grace expired` (WARN; `lane`), `job interrupted` (WARN; job keys, `outcome`), `job interrupt failed` (ERROR; job keys, `err`), `workers stopped` (INFO; —). Update `job dead` (also: boot recovery at `max_attempts`; a kind with no registered handler), `job finished` (outcome `interrupted`), `job finish failed` ("until boot recovery re-queues it, counting the attempt"). Every quoted message and key must match the code exactly (review rule since 3.4).
  - [x] 8.2 `backend-go/.env.example`: `# ANALYSIS_CONCURRENCY=2` with a one-line comment (1–4; analysis-lane workers = Claude calls in parallel, + 1 default-lane worker). `docs/debugging-guide-go.md` §1 environment table: the same row. No other guide change (Epic 4 chapter = 4.8).
  - [x] 8.3 `_bmad-output/implementation-artifacts/deferred-work-v2.md`: DW-72 — append "**Story 4.3:** (d) resolved by D-301 (`NewQueue` validates); (c) re-deferred by D-302 (recovery happens-before workers; still one instance, no reaper)." DW-75 — append "**Story 4.3:** (a) resolved by D-298 (detached 5 s claim ctx; a connection drop after commit still waits for the next boot); (b) resolved by D-296 (boot recovery counts the attempt; dead at `max_attempts`)." Add **DW-76** (Epic 8: the host's stop timeout must be ≥ 30 s — Fly's default `kill_timeout` is 5 s — or in-flight jobs are killed before the `interrupted` write and their next boot recovery costs an attempt; target Story 8.3 deploy config) and **DW-77** (planning text lags: epics-v2 Story 4.3 AC "attempts unchanged", architecture "Boot" bullet and project-context "Boot sequence" vs D-296; project-context/architecture `JOB_LEASE` "= 10 min" vs D-300; project-context log-key list lacks `next_run_at` and `workers`; target the next architecture / project-context revision, like DW-64).
  - [x] 8.4 Final checks (as 4.2): `gofmt -l .` empty; `go vet ./...` and `go vet -tags integration ./...`; `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go test -race -count=1 ./...`; `make test-integration` twice in a row; `go mod tidy -diff`; `go mod verify`; the new lane unit tests `-race -count=20` once.
  - [x] 8.5 Mutation checks (record in the Debug Log; restore after each): derive the handler ctx without the `AfterFunc(abort, …)` → `TestRunnerShutdownInterruptsAfterGrace` fails (Run hangs → its deadline); drop the `!res.isDone()` condition → `TestRunnerShutdownKeepsDoneAfterAbort` fails; claim on `ctx` instead of the detached ctx → `TestRunnerClaimSurvivesShutdown` fails; `attempts + 1` → `attempts` in `RecoverRunningJobs` → `TestRecoverRunningJobsBoundsACrashLoop` fails; add `AND locked_at < now - interval '10 minutes'` to the recovery `WHERE` → `TestRecoverRunningJobs` (fresh lease) fails; call `Recover` after the runners start in `main` → note what (if anything) fails and why (the guarantee is the order in `serve`, D-297).
  - [x] 8.6 New decisions → `decision-log-v2.md` after D-305. Story record; sprint status → `review`.

### Review Findings

Code review 2026-12-06 (Blind Hunter, Edge Case Hunter, Acceptance Auditor; triage D-312, owner item D-313).

- [x] [Review][Patch] Claim returning after the grace still called the handler (AfterFunc cancels on its own goroutine) — re-queue as interrupted without a handler [backend-go/internal/jobs/lane.go runJob]
- [x] [Review][Patch] Stop arriving during `Budget.Reserve` could start a claim on the detached ctx — re-check ctx, release [backend-go/internal/jobs/lane.go drain]
- [x] [Review][Patch] Signal during boot: runners' start drain still claimed — start them already stopped [backend-go/cmd/ask/main.go serve]
- [x] [Review][Patch] `TestRunnerShutdownJobFinishesWithinGrace` did not return ~20 ms after stop (Task 6.8) [backend-go/internal/jobs/lane_test.go]
- [x] [Review][Patch] Config test did not pin the quoted raw value (AC 8) [backend-go/internal/config/config_test.go]
- [x] [Review][Patch] README rows `service failed`, `job claim failed`, `lane started` out of date [backend-go/README.md]
- [x] [Review][Patch] Debugging guide still said the server starts with the DB down (D-297) [docs/debugging-guide-go.md]
- [x] [Review][Patch] D-153 not marked revised by D-297; D-285 `JOB_LEASE`; NFR-R02 mis-cited for D-296 [decision-log-v2.md, this story header]
- [x] [Review][Patch] DW-76 worst case is ≈ 30 s (grace + detached claim + write), not 25 s → stop timeout ≥ 35 s [deferred-work-v2.md]
- [x] [Review][Defer] Single instance not enforced: overlapping deploys can run a job twice [jobs.sql, main.go] — deferred, DW-78 (Story 8.3)
- [x] [Review][Defer] Exit 1 on a signal during boot; exit 0 after failed shutdown writes [main.go] — deferred, DW-79
- [x] [Review][Defer] Pool MaxConns 4 vs 1 + ANALYSIS_CONCURRENCY workers + HTTP [store.go] — deferred, DW-80
- [x] [Review][Defer] Interrupted job keeps its budget reservation [lane.go] — deferred, DW-74 (e) (Epic 6)

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`cmd/ask/main.go`** — `main` uses `signal.NotifyContext` (SIGINT, SIGTERM) and `context.AfterFunc(ctx, stop)` so a **second** signal force-quits. `serve`: `clock.System{}`, INFO `service configured`, migrate or INFO `migrations skipped`, `store.Open` (lazy pool, D-153) + `defer db.Close()`, optional seed, services, `httpapi.Deps`, `httpapi.NewServer`, `net.Listen`, INFO `http server started`, then `return httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout)`. **Change:** the queue/recovery/registry/runner wiring and the shutdown sequence (Task 5.3). **Preserve:** argument parsing, the migrate commands, the boot log lines and their order (`migrations applied` → `demo data seeded` → `http server started`, asserted by `TestRunSeedsDemoData`), `defer db.Close()` as the last step, the second-signal force quit.
- **`internal/httpapi/server.go` `Serve`** — starts `srv.Serve(ln)` in a goroutine, waits for `ctx.Done()` (or a serve error), logs INFO `shutting down`, `srv.Shutdown` with a fresh `WithoutCancel` + `ShutdownTimeout` (20 s) ctx, force-closes on timeout, logs INFO `server stopped`. **Unchanged** — `main` now runs it in a goroutine so the worker shutdown can proceed in parallel.
- **`internal/jobs/lane.go`** (4.2) — notifier, `LaneStore`, `Budget`, `RunnerConfig`, `Runner`, `NewRunner`, `Run` (WaitGroup, timer stop), `work` (`Notified` before `drain`), `drain` (budget → claim → `runJob`; then `NextJobRunAt` → `armAt`), `runJob` (refused row → `Permanent`; handler ctx `WithTimeout(WithoutCancel(jctx), timeoutOf)`; `call` with `recover`; `finish` on a detached 5 s ctx), `logOutcome`, `laneTimer`. **Change:** Task 4 only. **Preserve:** the notifier, the `Notified`-before-drain order, the earliest-wins timer with 1 s floor / 30 s error re-arm and stale-deadline rule (D-293), the budget hook contract, the refused-row path, `finish` and its log lines.
- **`internal/jobs/queue.go`** — `Store` (2 methods), `Spec`, `Job`, `Queue`, `NewQueue` (no error today), `Enqueue`, `prepare`, `encodePayload`, `Finish`, `Notify`/`Notified`, `JobFromRow`, `logContext`. **Change:** `Store` +1 method, `RecoveryStore`, `NewQueue` error, `Recover`, `interrupt`. **Preserve:** everything else.
- **`internal/jobs/result.go`** — transition table (`next`), `Result` constructors, `OutcomeFailed`, `OutcomeDeferralLimit`. **Add** `OutcomeInterrupted`, `isDone`. The `interrupted` re-queue is deliberately **not** a `Result` (4.1 note): it bypasses `next` and never touches attempts.
- **`internal/store/jobs.go`, `queries/jobs.sql`** — `InsertJob`, `FinishJob` (guarded `status='running'`, 0 rows → `ErrConflict`), `GetJob`, `jobFromRow`, `ClaimJob`, `NextJobRunAt`. **Add** two methods + two queries.
- **`internal/config/config.go`** — `load(lookup)`, per-variable parsers, `fields()` (test-enforced), redaction by name marker (`ANALYSIS_CONCURRENCY` has none → shown in clear, correct). **Add** one variable.
- **`internal/logx/logx.go`** — key constants. **Add** `KeyWorkers`.
- **`cmd/ask/main_integration_test.go`** — `setDatabaseEnv`, `migrationCount = 7`, `resetDatabase`, `startServer` (stop waits 5 s for `run` to return — idle workers return at once, so this holds), `countMessages`, the boot-order assertions. Changes in Task 7.3.

### How shutdown works after this story

```
 SIGTERM ─▶ root ctx cancelled
             ├─▶ httpapi.Serve: stop accepting, drain requests (≤ 20 s)  ─────────────┐ (concurrent)
             └─▶ main: (1) [4.4: stop scheduler, wait]                                │
                       (2) stopClaiming()  ─▶ every Runner:                           │
                              workers waiting → return at once                        │
                              worker between jobs → claims nothing more               │
                              worker in a handler → handler keeps running             │
                       (3) Runner waits ≤ ShutdownGrace (20 s) for its workers        │
                       (4) grace expired → WARN, abort → handler ctx cancelled        │
                       (5) handler returns non-Done → RequeueInterruptedJob (≤ 5 s)   │
                           (write fails → row stays running → next boot Recover)      │
                       (6) workers.Wait(); INFO "workers stopped"; wait HTTP ◀────────┘
                       (7) return → deferred db.Close()
```

- **Why the HTTP drain and the worker grace run in parallel.** Sequential would be ≤ 45 s; hosts give 30 s or less (DW-76). Both only need the pool, which closes after both.
- **Why the workers' ctx is not the root ctx.** With the root ctx, SIGTERM would stop the scheduler (4.4) and the workers at the same instant; 4.4's AC needs "scheduler stopped **before** workers stop claiming". `WithoutCancel(root)` keeps the logger/values; `stopClaiming()` is the single place that stops them. Story 4.4 adds its stop call above it, nothing else.
- **Why `AfterFunc` and not a goroutine per job.** `context.AfterFunc(abort, cancel)` registers a callback that runs only if `abort` is cancelled; `stop()` unregisters it and tells us whether it already ran — exactly "did shutdown cancel this handler before it returned?". No extra goroutine to own.
- **Why `Done` wins over `interrupted`.** If the handler finished its work (committed) as the abort fired, re-running it costs another Claude call for nothing; every other result after an abort is most likely caused by the cancellation, so it is re-queued without an attempt (D-093's "not the job's fault").
- **A claim that returns after the grace expired** (AC 7) runs its handler with an already-cancelled `abort`: `AfterFunc` then cancels the handler at once and the job is re-queued as `interrupted` without having done anything — correct, and bounded by `claimTimeout`.
- **Own timeout vs shutdown.** The kind's timeout cancels `hctx` but never fires `abort`, so a timed-out handler's `Retry` is written normally (an attempt). Only if the abort also fires before that handler returns is it re-queued as interrupted (rare; accepted — no attempt lost either way that matters).

### Boot recovery after this story

- Single statement, before any worker exists. If it ran after workers started, it could reset a row a new worker just claimed → the same job runs twice concurrently. This ordering is the reason `locked_by` fencing (DW-72 c) is still not needed (D-302).
- Counting the attempt (D-296): a row found `running` means the previous process did **not** shut down gracefully (crash, OOM, SIGKILL, a failed `interrupted`/`Finish` write). D-038 already counts an attempt when "the job body runs and fails"; a crash mid-run is that. The cost: an innocent job loses one attempt per ungraceful stop that hits it while it runs (max attempts 3–5; a dead job is re-queued with the SQL in Story 4.8). The gain: a poison job ends `dead` after `max_attempts` boots instead of crash-looping the API and Claude spend forever.
- DB unreachable at boot → `serve` returns the error → exit 1 (D-297). This replaces D-153's "boot does not touch the pool" (that boot had nothing to do on the DB; now it has a correctness step). The host restarts the process; `/ready` still reports 503 if the DB goes away later.

### Java / Spring comparison for the owner

- `Runner.Run` + grace + abort ≈ `ExecutorService.shutdown()` → `awaitTermination(20, SECONDS)` → `shutdownNow()` (interrupt the running tasks). The cancelled `ctx` is Go's `Thread.interrupt()`: cooperative — a handler must check `ctx.Done()` / pass `ctx` to I/O, exactly as a Java task must check `isInterrupted()`.
- The shutdown sequence in `serve` ≈ Spring's `SmartLifecycle` phases: the scheduler (4.4) has the higher phase and stops first, the workers next, the HTTP server drains in parallel (Spring Boot's `server.shutdown=graceful`), and the `DataSource` closes last (`@PreDestroy` / `destroyMethod="close"` on the pool bean).
- `Queue.Recover` at boot ≈ Quartz's `JobStoreSupport.recoverJobs()` on scheduler start ("recover misfired and in-progress jobs"), without the cluster check-in table because there is exactly one instance (D-092).
- `jobs.Registry` ≈ a `Map<String, JobHandler>` assembled from beans; Go has no component scan, so `main.go` registers each handler by hand — the list is the documentation.
- `context.WithoutCancel(ctx)` ≈ copying the MDC to a task that must not be interrupted with its parent (used for the claim, the result write and the interrupted write).

### Architecture guardrails

- Layering unchanged: `jobs` imports `store`, `clock`, `logx`, `domain` only; `store` never imports `jobs` (hence the `'interrupted'`/`'failed'` literals live in SQL with comments, and `jobs.OutcomeInterrupted` names the same string for logs/tests).
- SQL only in `queries/jobs.sql`; never edit `internal/store/sqlc/`.
- No `time.Now()` in `jobs`/`store` production code: recovery `now`, interrupt `run_at`, `duration_ms` come from `q.clock`. `time.NewTimer(r.grace)` measures a real duration (like the lane timer) — not a timestamp.
- Never increment `attempts` at claim (D-072); attempts change only in `next` and, now, in boot recovery (D-296). The interrupted write never changes them.
- Goroutines: `Run` owns its workers and one `wg.Wait` helper; `main` owns the runner goroutines (WaitGroup) and the HTTP goroutine (`httpDone`); nothing outlives `serve`. Context first parameter everywhere; never stored in a struct.
- Log once where handled: the lane logs claim/finish/interrupt failures; `Queue.Recover` logs per row; `main` logs nothing for a recovery error (it is returned → `service failed`). Standard keys only, plus `workers` (D-303).
- No new dependency (`golang.org/x/sync/errgroup` is forbidden — WaitGroup + channels).

### Testing standards

- stdlib `testing` + go-cmp; unit tests `t.Parallel()`, each with its own Queue/fake/Runner; integration tests `//go:build integration`, `TEST_DATABASE_URL`, reset per test, no `t.Parallel()`, `make test-integration` (`-p 1`, D-099). Never mock the DB in integration tests; `countingStore` delegates to the real store.
- Wait for conditions with `waitFor` (5 s deadline). The only timed intervals are the graces under test (50–200 ms) and the existing idle "absence" windows. Assert time bounds generously (`≥ grace − 10 ms`, `< grace + 2 s`) to stay stable under `-race`.
- Every test that starts `Run` cancels it and waits for it in `t.Cleanup` (existing `startLane`); tests that need the result of `Run` returning wait on `lr.done` themselves.
- DW-3 (settable clock) is not needed: graces are real durations; recovery/interrupt times use `clock.Fixed` in unit tests and `clock.System` in integration tests.

### Previous story intelligence (Stories 4.1, 4.2)

- Handed forward and applied: 4.2 kept the handler ctx derivation in one place (`runJob`) "so 4.3 can change it there" — Task 4.4 does; `Run`'s ctx is already the stop-claiming signal (D-278); "if `Finish` fails the row stays running; Story 4.3's boot reset re-queues it" — now with an attempt (D-296); 4.1's note: "the `interrupted` re-queue is not a Result — Story 4.3 writes it separately" — Task 1/2.5.
- Review findings carried in: DW-72 (c) re-deferred (D-302), (d) closed (D-301); DW-75 (a) closed (D-298), (b) closed (D-296); DW-74 stays with Epic 6.
- Patterns: sqlc may refuse ambiguous SQL — alias or cast and record it (D-286); `contextcheck` lint flags `context.Background()` outside `main`/tests — use `WithoutCancel` (D-289); every quoted log line/key in the README matches the code; `make test-integration` twice in a row; a new key needs a decision (D-282 → D-303).
- 4.1's dev found a hard-coded migration count in `cmd/ask` (D-266); this story adds no migration, so `migrationCount` stays 7.

### Git intelligence

Last commits: `2293d86` (Epic 3 code), `54e4019`/`e3aabc4` (docs). Stories 4.1 and 4.2 are complete in the working tree but **not committed** (owner reviews and commits): `internal/jobs/*`, `internal/store/jobs.go`, `queries/jobs.sql`, migration 00007, `sqlc/jobs.sql.go`, config/logx/httpapi edits. Build on the working tree as it is; do not commit.

### Latest technical notes

- No new dependency. Go 1.27 (`go.mod`). `context.AfterFunc(ctx, f) (stop func() bool)` and `context.WithoutCancel` are Go ≥ 1.21; `stop()` returns false if `f` has already been started. `signal.NotifyContext` is already used. Timers (Go ≥ 1.23): `Stop`/`Reset` need no drain. `sync.WaitGroup.Go` exists since Go 1.25, but keep `Add`/`Done` for consistency with 4.2.
- PostgreSQL: in `UPDATE … SET a = …, b = …` every right-hand side sees the **old** row, so `attempts + 1` in several `CASE`s is consistent; `UPDATE … RETURNING` has no guaranteed order (sort in Go).
- pgx: cancelling a query's ctx sends a cancel request and closes the connection, but an autocommit UPDATE may already be committed — the reason for the detached claim ctx (D-298).

### Project Structure Notes

- New: `internal/jobs/registry.go`, `internal/jobs/registry_test.go`, `internal/jobs/shutdown_integration_test.go`.
- Modified: `cmd/ask/main.go`, `cmd/ask/main_integration_test.go`, `internal/jobs/{lane.go,lane_test.go,lane_integration_test.go,queue.go,queue_test.go,queue_integration_test.go,result.go}`, `internal/store/{jobs.go,jobs_integration_test.go}`, `internal/store/queries/jobs.sql`, `internal/store/sqlc/jobs.sql.go` (generated), `internal/config/{config.go,config_test.go}`, `internal/logx/logx.go`, `backend-go/README.md`, `backend-go/.env.example`, `docs/debugging-guide-go.md` (§1 table only), `_bmad-output/implementation-artifacts/deferred-work-v2.md`.
- Variances from the planning text (each logged): boot recovery counts an attempt and kills at `max_attempts` (D-296 vs epic AC / D-092 wording, DW-77); boot fails when recovery cannot reach the DB (D-297 vs D-153); no `JOB_LEASE` variable (D-300); the HTTP drain runs in parallel with the worker grace (D-294 — the architecture lists the steps, not their overlap); workers' ctx is cancelled by `main` right after the root ctx, not by the root itself (D-294, for 4.4).

### Notes for Story 4.4 (do not implement here)

- Insert "stop the scheduler loop and wait for it" at the `(1)` comment in `serve`, before `stopClaiming()`. Run the scheduler loop under its own ctx derived like `workCtx` (values from root, cancelled by that call).
- Until 4.5/5.3 register their handlers, any job the scheduler enqueues of an unregistered kind ends `dead` ("no handler registered") — register a schedule only together with its handler (D-083 already holds back `ingest_news`).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.3 (and 4.4 shutdown extension, 4.6, 4.7, 4.8 for scope)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Pipeline Architecture: "Concurrency model" (Boot bullet), "Job results and attempt accounting", Timeouts, Lease, Delivery semantics, Graceful shutdown, Required integration tests; Integration Points (goroutines, one root context); source tree (`cmd/ask/main.go` wiring, `jobs/queue.go` recovery); Scaling (one instance)
- `_bmad-output/project-context-v2-go.md` → Goroutines and concurrency, context.Context, State and DI, Job queue (boot sequence, graceful shutdown), Config and logging, Testing Rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-038, D-066, D-072, D-077, D-092, D-093, D-098, D-099, D-100, D-153, D-266, D-271, D-277, D-278, D-279, D-282, D-285, D-286, D-289, D-293, D-294…D-305
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-3, DW-57, DW-64, DW-72, DW-74, DW-75
- Previous stories: `v2-4-1-jobs-schema-enqueue-in-transaction-and-job-results.md` (transition table, `interrupted` note), `v2-4-2-lane-worker-loop-with-skip-locked-claim-and-db-armed-timer.md` (loop, contexts, Review Findings)

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode, 2026-12-06)

### Debug Log References

- sqlc typed `RecoverRunningJobs(ctx, now pgtype.Timestamptz)` and `RequeueInterruptedJobParams{Now, ID}` with the SQL exactly as in Task 1.1 (the `::timestamptz` cast in the `CASE` kept); no SQL adjustment needed. `sqlc diff` clean.
- Task 6.13: recording `ctx.Err()` on entry to the fake `ClaimJob` cannot detect the mutation "claim on Run's ctx" (the `onClaim` hook cancels after entry). The fake now checks ctx after the hook and, like pgx, returns `ctx.Err()` (D-306).
- Task 6.14: existing lane tests unchanged and green; `TestRunnerDBErrors` "claim error" still sees exactly one `job claim failed` line (the WARN is now also logged on shutdown, AC 7).
- Mutation checks (8.5), each restored afterwards (`cmp` with a backup; `sqlc generate` + `sqlc diff` clean after the SQL ones):
  1. no `AfterFunc(abort, cancel)` → `TestRunnerShutdownInterruptsAfterGrace` FAIL ("Run did not return", 10 s).
  2. `if aborted {` (no `!res.isDone()`) → `TestRunnerShutdownKeepsDoneAfterAbort` FAIL (updates = [], requeues = [1]).
  3. claim on `ctx` instead of `cctx` → `TestRunnerClaimSurvivesShutdown` FAIL (claim ctx errs = [context canceled]; handler did not run).
  4. `attempts + 1` → `attempts` in `RecoverRunningJobs` → `TestRecoverRunningJobsBoundsACrashLoop` FAIL ("boot 1: status queued attempts 0, want queued 1").
  5. `AND locked_at < now - interval '10 minutes'` in the recovery `WHERE` → `TestRecoverRunningJobs` FAIL ("returned [], want jobs 1 and 2").
  6. `Recover` moved after the runners start and notify in `main` → `TestRunRecoversRunningJobsAndStopsWorkers` FAIL (`job recovered` logged after `http server started`) and `TestRunFailsWhenTheDatabaseIsDown` FAIL (server listened before recovery failed), 3/3 runs. The actual double-run race (recovery resetting a row a new worker just claimed) is not observed by a test — the guarantee is the order in `serve` (D-297), which these two tests pin.
- Real binary (`go build -o <scratch>/ask ./cmd/ask`, compose DB `ask`, `PORT=8765 SEED_DEMO_DATA=false MIGRATE_ON_START=true`, other values from `.env.example`, no tokens):
  - boot 1: `migrations applied` (applied 1 → 00007 on `ask`, D-311) → `lane started` default/1 → `lane started` analysis/2 → `http server started`; SIGTERM → `shutting down` → `workers stopped` → `server stopped`; exit code 0.
  - hand-inserted `running` `ingest_news` row (id 1, `locked_by='default-1'`, `request_id='story43-manual'`), restart: WARN `job recovered` (job_id 1, attempt 1, request_id) **before** `lane started`/`http server started`; then `job started` (attempt 2) → ERROR `job dead` (`no handler registered for kind "ingest_news"`) → `job finished` (failed); row `dead`, attempts 2, outcome `failed`; SIGTERM → same shutdown sequence, exit 0. The row was deleted afterwards (`DELETE 1`; `jobs` empty).
  - pool URL on a closed port: ERROR `service failed` `jobs: boot recovery: store: recover running jobs: … connection refused`, exit code 1, no listener (D-297).

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous mode, 2026-12-06).
- Store: `RecoverRunningJobs` (one UPDATE over every `running` row, attempt counted, dead at `max_attempts`, rows sorted by id) and `RequeueInterruptedJob` (guarded by `status='running'`, 0 rows → `ErrConflict`).
- jobs: `Store` +`RequeueInterruptedJob`; `RecoveryStore`; `NewQueue` returns an error (nil store, `maxDeferrals < 1`); `Queue.Recover` (WARN `job recovered` / ERROR `job dead` per row, error wrapped `jobs: boot recovery:`); unexported `Queue.interrupt` (WARN `job interrupted`); `OutcomeInterrupted`, `Result.isDone`; new `Registry` (`Register`/`Handle`, unregistered kind → `Permanent`).
- Lane: `ShutdownGrace` 20 s, `RunnerConfig.Grace` (0 → default, < 0 → error), `Run` waits the grace after ctx cancel then cancels `abort` (WARN `lane shutdown grace expired`); `runJob` links the handler ctx to `abort` with `context.AfterFunc` and re-queues a non-`Done` result after the abort as `interrupted` (`Runner.interrupt`, ERROR `job interrupt failed` on write failure); claim on a detached 5 s ctx.
- Config `ANALYSIS_CONCURRENCY` (1–4, default 2); `logx.KeyWorkers`; `main.go` wiring (queue + `Recover` before seed/listen/workers, registry + two runners, `lane started`, notify both lanes, HTTP served in a goroutine, shutdown: hook comment for 4.4 → `stopClaiming()` → `workers.Wait()` → `workers stopped` → wait for the HTTP drain → deferred `db.Close()`).
- Tests: unit (registry, `NewQueue`, `Recover`, `interrupt`, `NewRunner` grace, 7 lane shutdown tests, config bounds) and integration (store recovery ×2 + requeue; jobs shutdown ×3 incl. AC 9 i/ii; cmd/ask: DB-down boot fails, recovery + workers end to end, lane/worker counts and boot order).
- Verification (backend-go): `gofmt -l .` empty; `go build ./...`; `go vet ./...` and `go vet -tags integration ./...` clean; `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go mod tidy -diff` clean; `go mod verify` all verified; `make test` ok; `make test-integration` 3× in a row ok; `go test -race -count=10 -tags integration -p 1 ./internal/jobs/... ./cmd/ask/...` ok (D-310); new unit tests `-race -count=20` ok.
- Decisions D-306…D-311; DW-72 (d) and DW-75 (a, b) closed, DW-72 (c) re-deferred, DW-76 and DW-77 opened.

### File List

- `backend-go/cmd/ask/main.go` (modified)
- `backend-go/cmd/ask/main_integration_test.go` (modified)
- `backend-go/internal/jobs/lane.go` (modified)
- `backend-go/internal/jobs/lane_test.go` (modified)
- `backend-go/internal/jobs/lane_integration_test.go` (modified)
- `backend-go/internal/jobs/queue.go` (modified)
- `backend-go/internal/jobs/queue_test.go` (modified)
- `backend-go/internal/jobs/queue_integration_test.go` (modified)
- `backend-go/internal/jobs/result.go` (modified)
- `backend-go/internal/jobs/registry.go` (new)
- `backend-go/internal/jobs/registry_test.go` (new)
- `backend-go/internal/jobs/shutdown_integration_test.go` (new)
- `backend-go/internal/store/jobs.go` (modified)
- `backend-go/internal/store/jobs_integration_test.go` (modified)
- `backend-go/internal/store/queries/jobs.sql` (modified)
- `backend-go/internal/store/sqlc/jobs.sql.go` (generated)
- `backend-go/internal/config/config.go` (modified)
- `backend-go/internal/config/config_test.go` (modified)
- `backend-go/internal/logx/logx.go` (modified)
- `backend-go/README.md` (modified)
- `backend-go/.env.example` (modified)
- `docs/debugging-guide-go.md` (modified — §1 environment table row only)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified)
- `_bmad-output/implementation-artifacts/v2-4-3-boot-lease-recovery-graceful-shutdown-and-wiring-into-main.md` (this story)

### Change Log

- 2026-12-06: Code review — 9 patches applied (D-312), 4 deferred (DW-78…80, DW-74 e), D-296 flagged for owner confirmation (D-313). Status → done.
- 2026-12-06: Story 4.3 implemented — boot recovery (attempt counted, D-296), graceful shutdown with 20 s grace and `interrupted` re-queue, detached claim, handler registry, `ANALYSIS_CONCURRENCY`, wiring in `main.go`; tests, docs and tracking updated. Status → review.
