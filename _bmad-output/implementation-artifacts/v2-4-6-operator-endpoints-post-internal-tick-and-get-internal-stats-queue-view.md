---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.6: Operator endpoints — `POST /internal/tick` and `GET /internal/stats` (queue view)

Status: done

<!-- ASK v2 story. Sprint key: v2-4-6-operator-endpoints-post-internal-tick-and-get-internal-stats-queue-view (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want to trigger the scheduler and see queue health from one call,
so that I can operate and diagnose the pipeline without SQL for the common cases.

**Implements:** D-051, D-019 🔁, D-045 (tick limits), D-068, D-091, D-098 · **Requirements:** AR19, AR3 (`/internal/stats`), NFR-P03 (mechanism: the metric's home) · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-349…D-360 · **Closes deferred items:** DW-82 (D-356) · **Touches:** DW-7 (first long-running handler, D-356), DW-80 (no new connection holder, D-358), DW-84 (re-targeted to 4.8, D-360) · **New deferred item:** DW-88 (build version, D-358)

> **Read this first — five things the epic text does not say.**
> 1. **"Both lanes idle" is a property of the workers, not of the database.** The tick must not poll `jobs` while it waits (Neon rule: idle polling is a bug). The lanes already know when every worker is parked on the current notify channel with nothing due; this story makes that knowledge observable through a small hook in `internal/jobs` (D-350): a per-lane *parked* count kept next to the existing notifier, a queue-wide *finished* counter, and a queue-wide *activity* broadcast. The tick takes one baseline, wakes the lanes, and waits on the broadcast — **zero DB calls of its own while waiting**; the only DB work is what the drain itself does, plus one `count(*)` for `remaining` at the end.
> 2. **A notify must make the lane "busy" synchronously.** Otherwise the tick could look at the lanes a microsecond after `Notify`, before any worker goroutine has woken, see "all parked", and return `idle` having processed nothing. `Notify` therefore resets the lane's parked count to 0 under the notifier mutex it already holds (D-350). A worker re-parks only after a full drain pass that found nothing due.
> 3. **The 30 s `WriteTimeout` is proven without a 30 s test** (D-354): the test builds the real `NewServer`, lowers `WriteTimeout` on the returned `*http.Server` to 300 ms, and runs a tick that takes 1 s through the full handler chain. Without `SetWriteDeadline` the client gets EOF; with it, the pinned JSON. `TestNewServerTimeouts` keeps pinning 30 s for production.
> 4. **Shutdown (DW-82) is closed in two places**: the scheduler gets a ctx-aware lock and a `Stop()` that refuses later due-checks (no slot enqueued after the lanes stop), and each lane marks itself *stopped* the moment `stopClaiming()` cancels its ctx, so a waiting tick returns 503 within the shutdown sequence instead of hanging until the HTTP drain is force-closed (D-356).
> 5. **`articles` and `claude` are placeholders** with `0` / `null` (D-358). Do not compute "ingested in 24 h" now even though `news_items` exists — Story 5.3 owns it (its AC), 6.5 owns the 5-min metric, 6.3a/6.3b own `ai` and the spend. The JSON **key set** is complete today and asserted by a test.

## Acceptance Criteria

1. **Config (D-352).** `TICK_MAX_JOBS` integer 1–1000, default 20; `TICK_MAX_SECONDS` integer 1–600, default 240. Invalid → boot fails naming the variable (`config: TICK_MAX_JOBS: must be an integer from 1 to 1000, got "x"`). New `Config.TickMaxJobs int`, `Config.TickMaxSeconds int` (env tags), appended last in `fields()` (in that order), documented in `.env.example`, `backend-go/README.md` and the debugging guide's environment table.
2. **Lane idle hook in `internal/jobs` (D-350, D-351).**
   - The lane `notifier` gains `workers`, `parked int` and `stopped bool` (same mutex). `NewRunner` adds `cfg.Workers` to its lane's `workers` (registration is synchronous, in `main` before listen). A worker parks after each drain with the channel it took **before** the drain: `park(ch)` counts it only if `ch` is still the lane's current channel (no notify since). `Notify` closes, replaces and sets `parked = 0`. `Runner.Run` marks the lane `stopped` the moment its ctx is done (before the grace). A lane is **idle** iff `!stopped && parked == workers`; a lane with `workers == 0` (no runner) counts as idle.
   - `Queue` gains `finished atomic.Int64` (incremented once per **successful** `Finish` write — any result: `succeeded`, retry, deferral, `dead`, including a row dead without a handler; **not** an `interrupted` re-queue and not a failed write) and an `activity *notifier` broadcast (closed and replaced after: every successful `Finish`, every counted `park`, every lane `stopped`).
   - New exported API (file `internal/jobs/drain.go`): `(*Queue).Finished() int64`; `(*Queue).NotifyAll()` (both lanes); `type DrainStop string` with `DrainIdle = "idle"`, `DrainMaxJobs = "max_jobs"`; `(*Queue).WaitIdle(ctx, since int64, maxJobs int) (DrainStop, error)` — loop: take `activity.C()`, then check in this order: any lane stopped → `fmt.Errorf("jobs: wait idle: %w", domain.ErrShuttingDown)`; all lanes idle → `DrainIdle`; `Finished() − since >= maxJobs` → `DrainMaxJobs`; else wait on the channel or `ctx.Done()` (→ `ctx.Err()`, unwrapped so the caller can tell a deadline from a cancel). **No DB call, no timer, no goroutine** in `WaitIdle`.
   - Nothing else in the worker loop changes: claim order, timer, grace, interrupted, budget hook, log lines.
3. **Scheduler lock and stop (D-356, closes DW-82).** `Scheduler.mu sync.Mutex` becomes `lock chan struct{}` (capacity 1, created in `New`). `DueCheck` acquires with `select { case s.lock <- struct{}{}: case <-ctx.Done(): return 0, ctx.Err() }`; `Register`, `Len`, `Load`, `Schedules`, `Stop` acquire unconditionally. New `(*Scheduler).Stop()`: takes the lock (so it waits for an in-flight due-check's slot write), sets `stopped = true`, releases. `DueCheck` after `Stop` → `0, fmt.Errorf("scheduler: due-check: %w", domain.ErrShuttingDown)` with **no DB call and no log line**. New `(*Scheduler).Schedules() []domain.ScheduleRef` (`{Name, Kind}` in registration order; `Kind = string(e.Job(s.clock.Now()).Kind)`, builders are pure). The minute loop is unchanged (its ctx-cancel now also releases a loop waiting for the lock).
4. **`main` wiring and shutdown (D-349, D-356).** `serve` builds `service.NewTicker(sched, q, db, clk, service.TickLimits{MaxJobs: cfg.TickMaxJobs, MaxWait: time.Duration(cfg.TickMaxSeconds) * time.Second})` and `service.NewStats(db, clk, sched.Schedules())` **after `sched.Load`** and passes them as `Deps.Tick` / `Deps.Stats`. Because `httpapi.NewHandler` must then be built after `Load`, move the `deps`/`srv` construction below `sched.Load` (boot order otherwise unchanged; nothing listens before `net.Listen`). Shutdown step (1) becomes `stopScheduler(); <-schedDone; sched.Stop()` — `Stop` runs whether the loop was enabled or not; the `scheduler stopped` INFO stays conditional on `cfg.SchedulerEnabled` as today. Step (2) `stopClaiming()` unchanged (the runners now mark their lanes stopped).
5. **`POST /internal/tick` (D-349, D-351, D-353, D-355, D-357).** Registered as `POST /internal/tick` in the existing `INTERNAL_TOKEN` machine group (`registerMachine`, rate limit then bearer). Handler (`internal/httpapi/internal.go`):
   - First statement: `start := now()` (the routes' wall-clock func) and `http.NewResponseController(w).SetWriteDeadline(start.Add(tick.MaxWait() + tickWriteMargin))` with `tickWriteMargin = 15 * time.Second` (D-091). An error (e.g. `http.ErrNotSupported` from a recorder) → one WARN `tick write deadline not extended` (`err`) and continue.
   - Calls `Tick.Tick(r.Context())`; on success 200 with **exactly** `{"enqueued":n,"processed":m,"remaining":k,"stopped_by":"idle"|"max_jobs"|"max_seconds"}` (key order as written; integers).
   - Errors: `errors.Is(err, domain.ErrShuttingDown)` → 503 `{"detail":"Service Unavailable"}` + one INFO `tick refused: shutting down`; client gone → `writeIfCancelled` (INFO `request cancelled`, 499); anything else → `writeServiceError(w, r, "tick failed", err)` (ERROR + 500).
   - `GET /internal/tick` → 405 `Allow: POST` (router behaviour, like the webhooks, DW-58 b).
6. **Tick service (D-349, D-351, D-353, D-355).** `internal/service/tick.go`, `Ticker.Tick(ctx) (domain.TickResult, error)`, in this order: (1) `since := lanes.Finished()`; (2) `wctx, cancel := context.WithTimeout(ctx, limits.MaxWait)`; (3) `enqueued, err := due.DueCheck(wctx)` — `ErrShuttingDown` → return it; per-schedule errors are **not** fatal (already logged WARN by the scheduler, retried next due-check); a `wctx` deadline here means the whole budget went to the due-check → skip to (6) with `max_seconds`; parent `ctx` cancelled → return `ctx.Err()`; (4) `lanes.NotifyAll()`; (5) `stop, err := lanes.WaitIdle(wctx, since, limits.MaxJobs)` — `context.DeadlineExceeded` while `ctx.Err() == nil` → `max_seconds`; `ErrShuttingDown` or parent cancel → return the error; (6) `processed := Finished() − since`; `remaining` = `store.CountDueQueuedJobs(rctx, clock.Now())` on `rctx = WithTimeout(ctx, 5 s)` (not `wctx`, which may be expired); error → returned (handler → 500). Concurrent ticks are allowed: due-checks serialise on the scheduler lock, the waits are independent observers, each reports what finished during its own call.
7. **`GET /internal/stats` (D-358).** Same machine group. `internal/service/stats.go`, `Stats.Get(ctx) (domain.Stats, error)` with `now := clock.Now()` once; the handler bounds the call with `statsTimeout = 5 * time.Second` and answers 200 with exactly the architecture's pinned body (D-098):
   ```json
   {"version":"2.0.0","ai":"disabled","generated_at":"<ts>",
    "queue":{"lanes":{"analysis":{"queued":0,"running":0,"dead":0,"deferred":0},
                      "default":{"queued":0,"running":0,"dead":0,"deferred":0}},
             "oldest_queued_age_seconds":null,
             "deferred_by_outcome":{"deferred_budget":0,"deferred_overloaded":0}},
    "schedules":{"housekeeping":{"last_slot":"<ts>"|null,"last_success_at":"<ts>"|null}},
    "articles":{"ingested_24h":0,"analysed_24h":0,"analysed_within_5m_pct_24h":null,"analysed_within_5m_pct_7d":null},
    "claude":{"budget_usd":null,"spent_today_usd":0,"reserved_usd":0,"analysis_spent_today_usd":0,"analysis_share":0}}
   ```
   - `version` = `apiVersion` (`"2.0.0"`, same constant as `GET /`); `ai` = `"disabled"` (same as `/ready`, until 6.3a); `generated_at` = `domain.Timestamp(now)`.
   - **Queue figures: one SQL query** `QueueStats` (one row, `count(*) FILTER …` per lane and status, the two deferral outcomes, and `min(run_at)` of due queued rows). `queued` counts every queued row (deferred ones included); `deferred` = queued rows whose `outcome` is `deferred_budget` or `deferred_overloaded` (a subset of `queued`); `dead` = every dead row still kept (housekeeping removes them after 14 days); `oldest_queued_age_seconds` = `floor(now − min(run_at))` in whole seconds over queued rows with `run_at <= now` (how long the oldest **due** job has waited; future retries and budget deferrals are not "waiting"), `null` when none is due.
   - **Schedules: two queries** — the existing `ListScheduleRuns` (`last_slot`) and new `LastSucceededByKind` (`max(finished_at)` of `succeeded` jobs `GROUP BY kind`). Keys = every **registered** schedule (`sched.Schedules()` passed at construction), each present with `null`s when it has no row; rows of unregistered names are ignored; `last_success_at` = the newest succeeded job of the schedule's kind. Go only maps the aggregated rows (≤ one per kind / schedule) — no query per schedule, no loop over job rows.
   - `articles`, `claude`: present with the zero/null values shown (placeholders, no query).
   - Errors: client gone → 499; else `writeServiceError(…, "stats failed", err)`.
8. **Auth and registration.** With `INTERNAL_TOKEN` unset neither route is registered (404 `{"detail":"Not Found"}` for both, the existing INFO `internal routes disabled: INTERNAL_TOKEN not set` once); with it set, missing/wrong token → 401, over the per-IP limit → 429 + `Retry-After` (shared with the webhooks); the webhook token never opens `/internal/*` (existing test extended).
9. **Tests** (Tasks 2–9): jobs unit (parking/notify/idle, no false idle after `NotifyAll`, max_jobs, deadline, stopped, finished counter), scheduler unit (lock honours ctx, `Stop` waits and refuses, `Schedules`), config unit, store integration (three new queries with boundaries), service unit (tick order and stop reasons, stats assembly), httpapi unit (auth/404/405/status codes/exact bodies/key sets) **and the real-server write-deadline test** (D-354), `cmd/ask` integration (tick + stats end to end, and a tick refused after shutdown starts is not needed end-to-end — unit-covered).
10. **Docs.** `docs/api.md` v2 section: an "Operator endpoints" subsection with auth, limits, both example responses, status codes and field meanings; the machine-route table row for `/internal/*` lists the two routes; `/ready` row unchanged (already documented, DW-25). README: env rows, layout rows, log rows. `deferred-work-v2.md`: DW-82 closed, notes on DW-7 / DW-80 / DW-84, DW-88 added.
11. **Scope (D-359).** No Epic 4 guide chapter (4.8; only the two env rows in section 1), no `noop` kind (4.7), no articles/claude figures (5.3, 6.3a, 6.3b, 6.5), no AI flag, no build-version ldflags (DW-88), no new dependency, no migration, no index, nothing under `backend/` or `frontend/`, no change to any frontend route or parity fixture.

## Tasks / Subtasks

- [x] **Task 1 — config (AC 1; D-352)**
  - [x] 1.1 `internal/config/config.go`: `envTickMaxJobs = "TICK_MAX_JOBS"`, `envTickMaxSeconds = "TICK_MAX_SECONDS"`, defaults `defaultTickMaxJobs = 20`, `defaultTickMaxSeconds = 240` (comment: D-045, D-091 — the HTTP caller needs a timeout ≥ seconds + 15); fields `TickMaxJobs int \`env:"TICK_MAX_JOBS"\``, `TickMaxSeconds int \`env:"TICK_MAX_SECONDS"\``; `parseTickMaxJobs` (1–1000), `parseTickMaxSeconds` (1–600) in the style of `parseJobMaxDeferrals`; append both to `fields()` last.
  - [x] 1.2 `config_test.go`: defaults; bounds (0, 1, 1000/600, 1001/601, `abc`, `-1`) with the exact error text; the existing env-tag/`fields()` parity test covers the rest.
  - [x] 1.3 `.env.example`: a commented block after `SCHEDULER_ENABLED` — `# POST /internal/tick waits until both lanes are idle, TICK_MAX_JOBS results were written, or TICK_MAX_SECONDS passed (D-045). Callers need an HTTP timeout >= TICK_MAX_SECONDS + 15 s.` then `# TICK_MAX_JOBS=20`, `# TICK_MAX_SECONDS=240`.

- [x] **Task 2 — domain (AC 2, 3, 6, 7)** — `internal/domain/errors.go`: `ErrShuttingDown = errors.New("shutting down")` in the sentinel block (comment: returned by the scheduler and the lanes once shutdown began; httpapi → 503). `internal/domain/types.go`:
  ```go
  // ScheduleRef names a registered schedule and the job kind it enqueues.
  type ScheduleRef struct{ Name, Kind string }

  // TickResult is POST /internal/tick's body (D-098).
  type TickResult struct {
      Enqueued, Processed, Remaining int
      StoppedBy string // "idle" | "max_jobs" | "max_seconds"
  }

  type LaneCounts struct{ Queued, Running, Dead, Deferred int64 }

  // QueueStats is one QueueStats query (D-358). OldestDueRunAt is nil when no queued job is due.
  type QueueStats struct {
      Analysis, Default                  LaneCounts
      DeferredBudget, DeferredOverloaded int64
      OldestDueRunAt                     *time.Time
  }

  type ScheduleStatus struct {
      Name                    string
      LastSlot, LastSuccessAt *time.Time
  }

  // Stats is GET /internal/stats before formatting (D-098, D-358).
  type Stats struct {
      GeneratedAt            time.Time
      Queue                  QueueStats
      OldestQueuedAgeSeconds *int64
      Schedules              []ScheduleStatus // registration order
  }
  ```

- [x] **Task 3 — jobs: the idle hook (AC 2; D-350, D-351)**
  - [x] 3.1 `lane.go` `notifier`: add `workers, parked int; stopped bool`. `Notify` adds `n.parked = 0`. New unexported methods (all under `n.mu`): `register(k int)` (`workers += k`); `park(ch <-chan struct{}) bool` (`if ch != n.ch { return false }; n.parked++; return true` — compare as `<-chan struct{}`); `stop() bool` (sets `stopped`, reports whether it changed); `idle() (idle, stopped bool)` (`stopped`, `workers == 0 || parked == workers`). Comment the why of `parked = 0` in `Notify` (item 2 of "Read this first").
  - [x] 3.2 `queue.go`: `Queue` gets `finished atomic.Int64` and `activity *notifier` (`newNotifier()` in `NewQueue`). In `Finish`, after `FinishJob` succeeded: `q.finished.Add(1); q.activity.Notify()` (before the log switch). `interrupt` unchanged.
  - [x] 3.3 `lane.go` `NewRunner`: after validation, `q.notifiers[lane].register(cfg.Workers)`. `work`: after `r.drain(...)` and **before** the `select`: `if r.q.notifiers[r.lane].park(ch) { r.q.activity.Notify() }` (wrap as `r.q.park(lane, ch)`). `Run`: right after `<-ctx.Done()`: `r.q.laneStopped(r.lane)` (= `stop()` and, if it changed, `activity.Notify()`), then the grace as today.
  - [x] 3.4 New `internal/jobs/drain.go`: `Finished`, `NotifyAll` (`Notify(LaneDefault)`, `Notify(LaneAnalysis)`), `DrainStop` + constants, `WaitIdle` exactly as AC 2 (iterate the two known lanes in a fixed order). Doc comment with the Java comparison (≈ `CountDownLatch`-free `Condition.await()` on a broadcast, re-checking the predicate after every signal; ≈ Spring Batch `JobExplorer` polling, minus the polling).
  - [x] 3.5 Tests (`lane_test.go` / new `drain_test.go`, unit, `-race`, `fakeLaneStore`, no sleeps — wait on observable conditions with a deadline):
    - `TestNotifierParkCountsOnlyTheCurrentChannel` (park with a stale channel → false; `Notify` → parked 0; idle/stopped table).
    - `TestWaitIdleNeverIdleRightAfterNotifyAll` — runner with 2 workers on an empty fake store; wait until idle; `NotifyAll()`; the very next `idle()` check reports not idle (deterministic: `parked` was zeroed under the lock).
    - `TestWaitIdleReturnsIdleAfterDrain` — 3 due jobs on the fake, handler `Done`; `since := Finished()`; `NotifyAll`; `WaitIdle(ctx, since, 20)` → `DrainIdle`; `Finished() − since == 3`.
    - `TestWaitIdleStopsAtMaxJobs` — 5 jobs, handler blocks until released one by one; `maxJobs = 2` → `DrainMaxJobs` after the 2nd finish while jobs remain.
    - `TestWaitIdleHonoursCtx` — a handler that blocks; ctx with a 50 ms deadline → `context.DeadlineExceeded` (unwrapped, `errors.Is` and `==`); cancel → `context.Canceled`.
    - `TestWaitIdleReportsShutdown` — a waiter blocked in `WaitIdle`, then cancel the runner ctx → `errors.Is(err, domain.ErrShuttingDown)` promptly (before the grace ends: use a handler that blocks and a 5 s grace; assert return within 1 s).
    - `TestFinishedCountsWrittenResultsOnly` — `Finish` success +1 (Done, Retry, Defer, Permanent each), store error +0, `interrupt` +0, a refused row (unknown kind, dead without handler) +1.
    - `TestLaneWithoutRunnerCountsAsIdle` — a queue with no runner: `WaitIdle` → `DrainIdle` at once.
    - Existing lane tests must pass unchanged (`TestLaneIdleMakesNoDBCalls` proves the park adds no DB call).

- [x] **Task 4 — scheduler: ctx-aware lock, `Stop`, `Schedules` (AC 3; D-356)**
  - [x] 4.1 `scheduler.go`: replace `mu sync.Mutex` by `lock chan struct{}` + `stopped bool` (guarded by `lock`); small helpers `acquire()` / `release()` for the unconditional paths; `DueCheck` uses the `select` of AC 3 then checks `s.stopped` **before** `loaded`. Update the struct comment: a buffered channel of size 1 is a mutex that a waiter can abandon (Java: `ReentrantLock.lockInterruptibly()` / `tryLock(timeout)`); D-329's "held across the slot write" stays true.
  - [x] 4.2 `Stop()` and `Schedules()` as AC 3.
  - [x] 4.3 `scheduler_test.go`: `TestDueCheckGivesUpWaitingForTheLock` — a fake `WithTx` that blocks until released holds the lock in one `DueCheck`; a second `DueCheck` with a 50 ms ctx returns `context.DeadlineExceeded`, 0, and made no store call; release → the first completes. `TestStopWaitsForAnInFlightDueCheckThenRefuses` — `Stop()` blocks while the write is held, returns after release; a later `DueCheck` → `ErrShuttingDown`, zero store calls (counting fake), no log line. `TestSchedulesListsRegisteredEntries` — names and kinds in registration order. Existing tests unchanged.

- [x] **Task 5 — store: three queries (AC 6, 7; D-358)**
  - [x] 5.1 Append to `internal/store/queries/jobs.sql`:
    ```sql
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
    ```
    `make generate`; if sqlc mistypes a `FILTER` aggregate or the cast, alias/cast and record it (D-286 precedent). `sqlc diff` clean.
  - [x] 5.2 `internal/store/jobs.go` (or a new `internal/store/stats.go`, preferred — architecture tree names `stats.go`): `CountDueQueuedJobs(ctx, now) (int64, error)`, `QueueStats(ctx, now) (domain.QueueStats, error)` (NULL → nil pointer, `.UTC()`), `LastSucceededByKind(ctx) (map[string]time.Time, error)`; errors wrapped `store: count due jobs: …`, `store: queue stats: …`, `store: last success by kind: …`. No logging.
  - [x] 5.3 `internal/store/stats_integration_test.go` (tag `integration`, `migratedStore(t)`, rows inserted by SQL with explicit timestamps, `frozenNow`): `CountDueQueuedJobs` — queued `run_at = now` counted, `now + 1 µs` not, running/dead/succeeded not, both lanes counted. `QueueStats` — a fixture with every (lane × status) combination plus one queued `deferred_budget`, one queued `deferred_overloaded`, one queued `interrupted`, one dead `deferral_limit` → exact counts (`interrupted` and `deferral_limit` are **not** deferred); `OldestDueRunAt` = the oldest due queued row (a future queued row and an older **running** row ignored); empty table → zeros and nil. `LastSucceededByKind` — two kinds, max per kind, dead/queued ignored, empty → empty map.

- [x] **Task 6 — service (AC 6, 7; D-349, D-351, D-353, D-355, D-358)**
  - [x] 6.1 `internal/service/tick.go`: consumer interfaces `DueChecker{ DueCheck(ctx) (int, error) }` (`*scheduler.Scheduler`), `Lanes{ Finished() int64; NotifyAll(); WaitIdle(ctx, since int64, maxJobs int) (jobs.DrainStop, error) }` (`*jobs.Queue`), `DueJobCounter{ CountDueQueuedJobs(ctx, now time.Time) (int64, error) }`; `TickLimits{MaxJobs int; MaxWait time.Duration}`; `NewTicker(d DueChecker, l Lanes, s DueJobCounter, c clock.Clock, lim TickLimits) *Ticker`; `(*Ticker).MaxWait() time.Duration`; `Tick` exactly as AC 6; `const remainingTimeout = 5 * time.Second`; `max_seconds` string as a const next to `jobs.DrainIdle`/`DrainMaxJobs` (`stopMaxSeconds = "max_seconds"`).
  - [x] 6.2 `internal/service/stats.go`: `StatsStore{ QueueStats; ListScheduleRuns; LastSucceededByKind }` (3 methods), `NewStats(s StatsStore, c clock.Clock, schedules []domain.ScheduleRef) *Stats` (copy the slice), `Get` — `now` once; the three queries in sequence on `ctx`; age `int64(now.Sub(*oldest) / time.Second)` floored, clamped at 0 (a row `run_at == now` is age 0); schedules in the given order with `LastSlot` from the matching `schedule_runs` row and `LastSuccessAt` from the kind map; first error returned wrapped `service: stats: …`.
  - [x] 6.3 `tick_test.go` (unit, `t.Parallel()`, fakes recording call order, failure modes first): `ErrShuttingDown` from `DueCheck` → returned, no notify/wait/count; per-schedule error from `DueCheck` (non-ctx) → still waits, result carries `enqueued`; `WaitIdle` → `ErrShuttingDown` → returned; parent cancelled during wait → `context.Canceled` returned; count error → returned; then success: call order `Finished, DueCheck, NotifyAll, WaitIdle, Finished, CountDueQueuedJobs`; `processed` = second `Finished` − first; `stopped_by` mapping `idle`/`max_jobs`; `MaxWait = 20 ms` and a `WaitIdle` fake that blocks on ctx → `max_seconds` (and the count still runs on a live ctx); `DueCheck` receives a ctx whose deadline ≤ start + MaxWait; `now` for the count comes from the clock.
  - [x] 6.4 `stats_test.go`: errors from each query → wrapped, returned; success with `clock.Fixed{2026-06-22T03:00:00Z}`: age floor (`run_at` 90.9 s ago → 90), nil oldest → nil age, schedule without a row → both nil, row of an unregistered name ignored, order = registration order.

- [x] **Task 7 — httpapi (AC 5, 7, 8; D-354, D-357, D-358)**
  - [x] 7.1 `server.go` `Deps`: `Tick TickRunner` and `Stats StatsReader` (interfaces declared in `internal.go`: `TickRunner{ Tick(ctx) (domain.TickResult, error); MaxWait() time.Duration }`, `StatsReader{ Get(ctx) (domain.Stats, error) }`). Replace the comment "The operator routes … join this group in Epic 4." by the two routes: `{"POST /internal/tick", handleTick(deps.Tick, now)}`, `{"GET /internal/stats", handleStats(deps.Stats)}`.
  - [x] 7.2 `dto.go` — a section "Operator bodies (D-098), not part of the v1 contract": `tickResponse{Enqueued int \`json:"enqueued"\`; Processed …"processed"; Remaining …"remaining"; StoppedBy string \`json:"stopped_by"\`}`; `statsResponse` with nested structs in the pinned key order: `Version`, `AI`, `GeneratedAt domain.Timestamp`, `Queue statsQueue{Lanes statsLanes{Analysis, Default laneCountsDTO}; OldestQueuedAgeSeconds *int64; DeferredByOutcome deferredDTO{DeferredBudget, DeferredOverloaded int64}}`, `Schedules map[string]scheduleDTO{LastSlot, LastSuccessAt *domain.Timestamp}` (a map: keys are data, D-098 `"<schedule name>"`; `encoding/json` sorts them), `Articles articlesDTO{IngestedLast24h int64 \`json:"ingested_24h"\`; Analysed24h int64; AnalysedWithin5mPct24h, …7d *float64}`, `Claude claudeDTO{BudgetUSD *float64; SpentTodayUSD, ReservedUSD, AnalysisSpentTodayUSD, AnalysisShare float64}`. No `omitempty`; never a nil map (`make` it).
  - [x] 7.3 `internal.go`: `const tickWriteMargin = 15 * time.Second`, `const statsTimeout = 5 * time.Second`; `handleTick`, `handleStats` as AC 5/7; mappers `toTickResponse`, `toStatsResponse` (placeholders here, with a comment naming the stories that fill them: 5.3 `ingested_24h`; 6.5 `analysed_*`; 6.3a/6.3b `ai`, `claude`).
  - [x] 7.4 `internal_test.go` (unit, `t.Parallel()`, `newMachineHandler`-style helper with fake `TickRunner`/`StatsReader`):
    - absent without `INTERNAL_TOKEN`: `POST /internal/tick` and `GET /internal/stats` → 404 Not Found; extend `TestMachineRoutesAbsentWithoutToken` to the two paths;
    - auth: missing/wrong → 401; webhook token → 401 (extend `TestInternalTokenIsNotTheWebhookToken`); 11 rapid calls from one IP → the 11th 429 + `Retry-After`;
    - `GET /internal/tick` → 405 `Allow: POST`; `POST /internal/stats` → 405 `Allow: GET, HEAD`;
    - tick 200: body **byte-exact** `{"enqueued":1,"processed":2,"remaining":0,"stopped_by":"idle"}`; each `stopped_by` value passes through;
    - tick errors: `ErrShuttingDown` (wrapped) → 503 `{"detail":"Service Unavailable"}` + one INFO `tick refused: shutting down`; other error → 500 + ERROR `tick failed`; cancelled request ctx → 499 + INFO `request cancelled`;
    - with a recorder, `SetWriteDeadline` fails → one WARN `tick write deadline not extended` and the response is still 200;
    - stats: **key-set test** — decode into `map[string]any` and compare the recursive key set against the pinned list (top, `queue`, `queue.lanes.{analysis,default}`, `deferred_by_outcome`, `articles`, `claude`, and `schedules.<name>`), JSON types (integers are whole numbers, `null`s where pinned), placeholders `0`/`null` exactly, `version` `"2.0.0"`, `ai` `"disabled"`, `generated_at` in the pinned layout; a stats call whose ctx deadline is ≤ 5 s; error → 500 `stats failed`; empty schedules → `"schedules":{}` (never `null`).
  - [x] 7.5 **`TestTickOutlivesTheServerWriteTimeout` (D-354)** in `internal_test.go`: build `h := NewHandler(logger, testOrigins, deps)` (the full chain) with a fake `TickRunner` whose `Tick` sleeps on a timer of 1 s (or waits on a channel the test closes after 1 s) and `MaxWait() = 1 s`; `srv := NewServer(h, logger); srv.WriteTimeout = 300 * time.Millisecond`; serve on `127.0.0.1:0` via `Serve(ctx, srv, ln, …)`; POST with the token through a client with a 10 s timeout → 200 and the exact JSON. A second sub-test with the same server and a fake **stats** handler path that takes 1 s is **not** needed (stats keeps the 30 s rule). Record mutation M1 (remove `SetWriteDeadline`) → this test fails with EOF / connection reset. Comment: production `WriteTimeout` stays 30 s (`TestNewServerTimeouts`); the test lowers it to keep the run under 2 s while exercising the same mechanism.

- [x] **Task 8 — `main` wiring (AC 4; D-349, D-356)**
  - [x] 8.1 `cmd/ask/main.go`: move `deps` + `srv` construction after `sched.Load` (comment: the operator services need the loaded scheduler); add `Tick: service.NewTicker(sched, q, db, clk, service.TickLimits{…})`, `Stats: service.NewStats(db, clk, sched.Schedules())`; shutdown step (1): `stopScheduler(); <-schedDone; sched.Stop()` with the comment "(1) … then refuse every later due-check, including one from POST /internal/tick still in flight in the HTTP drain (DW-82): no slot is enqueued after the lanes stop"; step (2) comment adds "each lane marks itself stopped, so a waiting tick answers 503 at once". Update `serve`'s doc comment for the moved `httpapi` step.
  - [x] 8.2 `main_integration_test.go` — new `TestRunTickAndStats` (fresh DB, `INTERNAL_TOKEN` = throwaway 32+ chars, `SCHEDULER_ENABLED=false`, default limits): (a) `GET /internal/stats` → 200, `schedules.housekeeping` = `{null, null}`, all lane counts 0, `oldest_queued_age_seconds` null; (b) `POST /internal/tick` → 200 `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}` (the housekeeping catch-up slot, D-318, runs to `succeeded` within the call); (c) second tick → `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}`; (d) stats → `schedules.housekeeping.last_slot` = the slot, `last_success_at` non-null, lanes all 0; (e) no token → 401 on both. Logs: one `schedule slot enqueued`, one `housekeeping purged`, no `job claim failed`. Extend `TestRunServesUntilCancelled` only if the moved construction changes a line order it asserts (it must not: `internal routes disabled` stays before `http server started`).
  - [x] 8.3 Do **not** add an end-to-end shutdown-during-tick test (timing-dependent); AC 2/3 unit tests cover both halves.

- [x] **Task 9 — docs and tracking (AC 10)**
  - [x] 9.1 `docs/api.md` v2 section: machine-route table row → `POST /internal/tick`, `GET /internal/stats` | `INTERNAL_TOKEN`; new subsection `### Operator endpoints (/internal/*)` with: what tick does (due-check incl. catch-up → wake both lanes → wait until idle / `TICK_MAX_JOBS` / `TICK_MAX_SECONDS`), synchronous, caller timeout ≥ `TICK_MAX_SECONDS` + 15 s, `curl -X POST -H "Authorization: Bearer $INTERNAL_TOKEN" http://localhost:8000/internal/tick` with an example body and the meaning of each field (D-098 definitions; `processed` counts any result written during the call, including jobs started before it; concurrent ticks allowed); 503 during shutdown; stats example (AC 7 body with realistic numbers), field meanings (deferred ⊆ queued, oldest = due jobs only, `last_success_at` = newest succeeded job of the schedule's kind, kept 14 days), placeholders and the stories that fill them; both routes 404 without `INTERNAL_TOKEN`, 401/429 as the other machine routes. `GET /ready` row stays as is.
  - [x] 9.2 `backend-go/README.md`: status sentence (operator endpoints exist); env rows `TICK_MAX_JOBS`, `TICK_MAX_SECONDS`; layout: `service/` adds `tick.go`, `stats.go`; `store/` adds `stats.go`; `jobs/` adds `drain.go`; `httpapi/` adds `internal.go`; log rows: `tick refused: shutting down` (INFO), `tick failed` (ERROR, `err`), `stats failed` (ERROR, `err`), `tick write deadline not extended` (WARN, `err`). Every quoted message/key must match the code.
  - [x] 9.3 `docs/debugging-guide-go.md` section 1 env table: two rows (the chapter itself is Story 4.8).
  - [x] 9.4 `deferred-work-v2.md`: create-story already closed DW-82 and annotated DW-7/DW-80/DW-84 and added DW-88; the dev adds anything new found while implementing.
  - [x] 9.5 Debug Log: gofmt, `go vet` (+ `-tags integration`), golangci-lint `--build-tags integration`, `sqlc diff`, `go mod tidy -diff`, `make test`, `make test-integration` twice, mutation checks, real-binary check.

### Review Findings

Code review 2026-12-06 (bmad-code-review, autonomous; triage D-364): 0 decision-needed, 3 patch (applied), 1 defer, 11 dismissed.

- [x] [Review][Patch] `WaitIdle` could answer `idle` from a non-atomic two-lane read (a handler of the lane read last enqueues into the lane already read idle, finishes, parks) — re-check the activity channel before returning `DrainIdle` [backend-go/internal/jobs/drain.go:60]
- [x] [Review][Patch] `docs/api.md` said `processed` counts results "while the call waited"; the baseline is taken before the due-check [docs/api.md:122]
- [x] [Review][Patch] README `TICK_MAX_JOBS` / `TICK_MAX_SECONDS` rows did not say an invalid value fails the boot [backend-go/README.md:95]
- [x] [Review][Defer] Worst-case timings in a ≥ 15 s DB stall (response past the + 15 s write deadline, accepted by D-353; shutdown 503 past the 20 s HTTP drain) [backend-go/internal/service/tick.go:75, backend-go/cmd/ask/main.go] — deferred as DW-90

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`internal/jobs/lane.go`** (4.2–4.3): `notifier{mu, ch}` with `Notify`/`C`; `Runner.Run` spawns workers, `<-ctx.Done()`, grace timer, `cancelAbort`; `work` = `ch := q.Notified(lane)` → `drain` → `select{ctx.Done, ch}`; `drain` claims until none, then `NextJobRunAt` → arm timer. **Change:** notifier fields, `register`/`park`/`stop`/`idle`, `Notify` zeroes `parked`, `NewRunner` registers, `work` parks before the select, `Run` marks stopped. **Preserve:** every log line, the timer semantics (D-276), drain-before-first-wait (D-277), detached claim (D-298), grace/interrupted (D-295), "zero DB calls while idle" (`TestLaneIdleMakesNoDBCalls`).
- **`internal/jobs/queue.go`**: `Queue{store, clock, maxDeferrals, randN, notifiers}`; `Finish` writes then logs; `Notify`/`Notified`. **Change:** `finished`, `activity`, the increment + broadcast after a successful write. **Preserve:** `Finish`'s return values and logs, `Enqueue`'s post-commit notify.
- **`internal/scheduler/scheduler.go`** (4.4–4.5): `mu sync.Mutex` guards `entries`, `loaded`; `DueCheck` holds it across `writeSlot` (D-329); `Run` = minute loop. **Change:** lock type, `stopped`, `Stop`, `Schedules`. **Preserve:** due/catch-up logic, detached bounded slot write (D-317), AI-gated memory-only skip (D-319), all log lines.
- **`internal/httpapi/server.go`**: `routes` registers the webhook group and an **empty** internal group (`disabledMsg` already logged when the token is unset). `NewServer` pins the four timeouts. **Change:** `Deps` + two routes in the internal group. **Preserve:** everything else (parity routes, router 404/405).
- **`internal/httpapi/middleware.go`**: `statusWriter.Unwrap()` already lets `http.ResponseController` reach the real writer (DW-8) — `SetWriteDeadline` works through the access-log and recover wrappers and through `rs/cors` (which passes the writer through). The real-server test (Task 7.5) is what proves the whole chain.
- **`internal/httpapi/machine.go`**: `registerMachine`/`machineGuard` unchanged.
- **`cmd/ask/main.go`**: see Task 8; preserve boot order (recovery before listen, `lane started` before `http server started`, scheduler loop after runners, `scheduler stopped` before `workers stopped`), `defer db.Close()` last.
- **`internal/config/config.go`**: pattern of `parseJobMaxDeferrals`; `fields()` order test.

### How a tick runs after this story

```
POST /internal/tick ─ guard (rate limit, bearer) ─ handleTick
  start := now(); SetWriteDeadline(start + TICK_MAX_SECONDS + 15 s)          (D-091)
  Ticker.Tick(ctx):
    since := q.Finished()                                                     (no DB)
    wctx := WithTimeout(ctx, TICK_MAX_SECONDS)
    sched.DueCheck(wctx)   ─ waits for the scheduler lock (ctx-aware), in-memory
                             due-check; one tx per due slot → post-commit Notify
    q.NotifyAll()          ─ parked := 0 on both lanes (synchronously)
    q.WaitIdle(wctx, since, TICK_MAX_JOBS)
         loop: ch := activity.C(); stopped? → 503 · all parked? → idle ·
               finished−since ≥ max? → max_jobs · else wait(ch | wctx.Done)
         (workers: claim → run → Finish (finished++, activity) → … → nothing due →
          NextJobRunAt → arm timer → park (activity))
    remaining := COUNT(*) queued AND run_at <= now                            (1 query)
  200 {"enqueued":…,"processed":…,"remaining":…,"stopped_by":…}
```
DB calls made **by the tick itself**: the slot writes of due schedules and one `count(*)`. Everything else is the lanes' normal drain.

### Why `parked == workers` means "idle" (D-350)

A worker parks only after a drain pass that found nothing due **and** only if no notify happened since it took its channel (otherwise `ch` is closed, the select returns at once, and it drains again — so it must not count). `Notify` (enqueue post-commit, lane timer, `NotifyAll`) zeroes the count under the same mutex that swaps the channel, so "every worker parked on the current channel" can only hold after every worker has drained since the latest notify. A job whose `run_at` is in the future (retry backoff, deferral) does not prevent idle — it is not due, and `remaining` (due rows) agrees. A worker blocked in a handler is not parked, so the lane is busy. The lane timer's `minRearm` case (a row being claimed by another worker) cannot make a false idle: that other worker is not parked.

### Concurrency and shutdown (D-355, D-356)

- Two ticks at once: both run; due-checks serialise on the scheduler lock (the second finds nothing due or the next slot); both wait on the same broadcast and return when the lanes are idle. `processed` of each = all results written during its own call (they overlap). No 409, no new state.
- SIGTERM while a tick waits: step (1) stops the loop and calls `sched.Stop()` (waits ≤ ≈ 15 s for an in-flight slot write, then refuses due-checks); step (2) `stopClaiming()` → each `Runner.Run` marks its lane stopped → the waiting tick returns `ErrShuttingDown` → 503. A tick arriving later (the listener is closed by `Shutdown`, so only one already accepted) → `DueCheck` → `ErrShuttingDown` → 503 without touching the DB. The HTTP drain (20 s) therefore normally finishes before `srv.Close` (DW-7 note).
- Write-deadline worst case: if `wctx` expires during a slot write, the write still finishes (detached ≤ ≈ 15 s, D-334) and the count adds ≤ 5 s → in a pathological DB stall the response can miss the 15 s margin; the work is durable and the next tick reports it. Accepted (D-353).

### Stats queries (D-358)

| Figure | Source | Note |
|---|---|---|
| `queue.lanes.*`, `deferred_by_outcome.*`, `oldest_queued_age_seconds` | `QueueStats` (1 row) | literals `'analysis'`, `'default'`, `'deferred_budget'`, `'deferred_overloaded'` in SQL (store does not import jobs) |
| `schedules.<name>.last_slot` | `ListScheduleRuns` (existing) | DB, not scheduler memory: an AI-gated skipped slot was never persisted (D-319) and must not look enqueued |
| `schedules.<name>.last_success_at` | `LastSucceededByKind` | by kind; two schedules of one kind show the same value (ingest in 5.3) |
| `version`, `ai`, `generated_at`, `articles`, `claude` | constants / clock | no query |

Three round trips per stats call, sequential on one pooled connection (DW-80 unaffected). Each call wakes Neon — operator-only, never polled (do not point a health check at it).

### Java / Spring comparison for the owner

- `/internal/stats` ≈ a Spring Boot Actuator custom endpoint (`@Endpoint(id="stats")` + `@ReadOperation`) returning a fixed JSON shape; `/internal/tick` ≈ a `@WriteOperation` that triggers Quartz `scheduler.triggerJob(...)` and then blocks until the thread pools are quiescent. Actuator would sit behind Spring Security; here the machine guard (bearer + per-IP limit) plays that role.
- `WaitIdle` ≈ a thread calling `condition.await()` on a `ReentrantLock` and re-checking its predicate after each `signalAll()` — the predicate here is "every worker parked, or N results, or deadline". The parked count is like `ThreadPoolExecutor.getActiveCount() == 0 && queue.isEmpty()`, but exact (no race) because a notify and the count reset happen under one lock.
- `SetWriteDeadline` ≈ raising Tomcat's `connectionTimeout`/async timeout for one controller method only (`DeferredResult` timeout) instead of for the whole connector.
- The scheduler's `chan struct{}` lock ≈ `ReentrantLock.lockInterruptibly()`; `Stop()` ≈ `ExecutorService.shutdown()` that also rejects later submissions (`RejectedExecutionException` → 503).

### Architecture guardrails

- Layering: `httpapi` → `service` (interfaces `TickRunner`, `StatsReader`); `service` → `jobs` (types `DrainStop`), `store`, `domain`, `clock`; `service` does **not** import `scheduler` (consumer-defined `DueChecker`; `ScheduleRef` lives in `domain`); `scheduler` → `jobs`, `store`, `domain`; `jobs` → `domain` (for `ErrShuttingDown` only), never `service`/`scheduler`. `httpapi` never imports `store` or `jobs`: `stopped_by` arrives as a string in `domain.TickResult`.
- SQL only in `queries/`; never edit `sqlc/`; Go clock for every `now` (no SQL `now()`).
- No new goroutine: `WaitIdle` runs on the request goroutine; no timer in `jobs` (the deadline is a ctx).
- Log once where handled (handlers log; service/store/jobs return errors). Levels: INFO refused, WARN deadline-not-extended, ERROR 500s.
- `writeJSON`/`writeError`/`writeServiceError`/`writeIfCancelled` only; no `omitempty`; non-nil map for `schedules`.
- Interfaces 1–3 methods (`Lanes` has 3, `StatsStore` 3).

### Testing standards

- stdlib `testing`, go-cmp; unit tests `t.Parallel()`, `-race`; integration tests `//go:build integration`, no `t.Parallel()`, `make test-integration` (`-p 1`). No fixed sleeps — wait for observable conditions with a deadline (the 1 s handler delay in Task 7.5 is the condition under test, not a wait for async work).
- Failure modes first (shutdown, errors, cancel) in service and handler tests.
- **Mutation checks to run and record:** M1 remove `SetWriteDeadline` → `TestTickOutlivesTheServerWriteTimeout`; M2 drop `parked = 0` in `Notify` → `TestWaitIdleNeverIdleRightAfterNotifyAll`; M3 `park` counts without the channel check → `TestNotifierParkCountsOnlyTheCurrentChannel`; M4 increment `finished` before `FinishJob` (counts failed writes) → `TestFinishedCountsWrittenResultsOnly`; M5 `DueCheck` with `s.lock <- struct{}{}` unconditionally → `TestDueCheckGivesUpWaitingForTheLock`; M6 remove the `stopped` check in `DueCheck` → `TestStopWaitsForAnInFlightDueCheckThenRefuses`; M7 remove `laneStopped` in `Run` → `TestWaitIdleReportsShutdown`; M8 `oldest` over all queued rows (drop `run_at <= now`) → `QueueStats` integration test; M9 `deferred` without the `status='queued'` predicate → integration test (dead `deferral_limit` row); M10 remaining on `wctx` → service test (`max_seconds` path still counts); M11 omit one placeholder key → key-set test.
- **Real-binary check:** compose DB (scratch or `ask_test`), `INTERNAL_TOKEN` set, `SCHEDULER_ENABLED=false`: `curl -s -X POST -H "Authorization: Bearer …" localhost:8000/internal/tick` twice and `GET /internal/stats`; record the bodies and the log lines; then SIGTERM during a tick on a DB stalled with `SELECT pg_sleep` is **not** required.

### Previous story intelligence (4.1–4.5)

- 4.1 D-253: `Enqueue` returns `inserted` precisely so the tick can report `enqueued` — `DueCheck` already sums it. 4.4 D-317/D-321: `DueCheck` is exported for this story; the scheduler is always `Load`ed even with `SCHEDULER_ENABLED=false`. 4.4 review DW-82 targets this story (closed here). 4.5 note: "`schedules.housekeeping` now has a real row; `last_success_at` = newest succeeded housekeeping job's `finished_at`" — applied.
- Patterns: a new log message needs a decision (D-282/D-303/D-325 → D-357); README log rows must match the code; `contextcheck` lint flags `context.Background()` outside main/tests (use `WithoutCancel` if ever needed — not expected); `cmd/ask` tests use `countMessages`/line indexes and poll with deadlines; `make test-integration` twice; mutation checks in the Debug Log; the boot purge now runs in every fresh `cmd/ask` DB (D-340) — `TestRunTickAndStats` relies on it as the job to process.
- `TestRunProtectsWebhooksWithToken` taught (D-346): never use fixed dates older than 30 days in `cmd/ask` tests.

### Git intelligence

Last commits `2293d86` (Epic 3 code), `54e4019`/`e3aabc4` (docs). Stories 4.1–4.5 are complete in the working tree and **not committed**. Build on the working tree; do not commit.

### Latest technical notes

- Go 1.27: `http.ResponseController` (since 1.20) `SetWriteDeadline(t)` — a zero `t` clears the deadline; it returns `http.ErrNotSupported` if no writer in the `Unwrap` chain supports it (`httptest.ResponseRecorder` does not). The server sets the per-request write deadline when it reads the request; `SetWriteDeadline` from the handler replaces it. When a write deadline has passed, the handler's writes fail silently and the client sees the connection closed (no status line) — that is the failure the test proves absent.
- `sync/atomic.Int64` (typed atomics, Go 1.19+). Comparing `<-chan struct{}` values with `==` compares channel identity.
- PostgreSQL 18 `count(*) FILTER (WHERE …)` and `min(…) FILTER (…)`; sqlc v1.31.1 types `count(*)` as `int64`; `min(timestamptz)` may need the explicit `::timestamptz` cast to be typed `pgtype.Timestamptz` (precedent `NextJobRunAt`).
- `encoding/json` sorts map keys (`schedules`) and keeps struct field order (everything else).

### Project Structure Notes

- New: `internal/jobs/drain.go`, `internal/jobs/drain_test.go`, `internal/service/{tick.go,tick_test.go,stats.go,stats_test.go}`, `internal/store/stats.go`, `internal/store/stats_integration_test.go`, `internal/httpapi/{internal.go,internal_test.go}`.
- Modified: `internal/jobs/{lane.go,queue.go,lane_test.go}`, `internal/scheduler/{scheduler.go,scheduler_test.go}`, `internal/store/queries/jobs.sql`, `internal/store/sqlc/jobs.sql.go` (generated), `internal/domain/{errors.go,types.go}`, `internal/httpapi/{server.go,dto.go,machine_test.go}`, `internal/config/{config.go,config_test.go}`, `cmd/ask/{main.go,main_integration_test.go}`, `.env.example`, `README.md`, `docs/api.md`, `docs/debugging-guide-go.md` (env rows only), `deferred-work-v2.md`.
- Variance from the architecture tree: the tick orchestration is `service/tick.go` (architecture lists only `service/stats.go` and `httpapi/internal.go`; the scheduler's `Tick()` is `DueCheck`, D-317).

### Notes for later stories (do not implement here)

- **4.7 walkthrough:** use `SCHEDULER_ENABLED=false` + `/internal/tick` + `/internal/stats`; a `noop` retry with backoff leaves `stopped_by: idle` and `remaining: 0` (not due yet) — the walkthrough should say so and show the job in `queue.lanes.default.queued`.
- **4.8 guide:** explain `stopped_by`, `processed` overlap across concurrent ticks, 503 during shutdown, `oldest_queued_age_seconds` = due jobs only; DW-84 (shutdown order test) is re-targeted there.
- **5.3:** fill `articles.ingested_24h` (one query, `news_items.created_at >= now − 24 h`); register the ingest schedule(s) — they appear in `schedules` automatically via `sched.Schedules()`.
- **6.3a/6.3b:** `ai` in stats and `/ready`; `claude.*` from `ai_calls` + the budget service; Epic 6's `Defer` outcomes must be exactly `deferred_budget` / `deferred_overloaded` (the stats SQL matches these literals) — add the constants to `jobs/result.go` then.
- **6.5:** `articles.analysed_24h`, `analysed_within_5m_pct_*` per D-108.
- **8.x:** `.github/workflows/tick.yml` (Render only) needs `curl --max-time 270` (≥ 240 + 15) and the `INTERNAL_TOKEN` secret; build version via ldflags (DW-88).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4 Story 4.6 (and 4.4, 4.7, 4.8; 5.3, 6.3a/b, 6.5 for the stats fields)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Authentication & Security (machine endpoints, request hardening D-091), API & Communication Patterns (endpoint inventory, *Pinned machine response bodies* D-098), Pipeline Architecture (concurrency model, boot, graceful shutdown), Monitoring & logging (D-051), source tree (`service/stats.go`, `httpapi/internal.go`)
- `_bmad-output/project-context-v2-go.md` → Routing (machine routes, server timeouts, pinned bodies), Goroutines and concurrency, Layering, Data access, Neon rules, Testing Rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-019, D-045, D-047, D-050, D-051, D-068, D-091, D-094, D-098, D-108, D-253, D-276, D-277, D-294, D-295, D-298, D-317, D-319, D-321, D-322, D-329, D-334, D-349…D-360
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-7, DW-8, DW-25, DW-58, DW-60, DW-76, DW-80, DW-82, DW-84, DW-88
- Previous stories: `v2-3-1-…` (machine-route chain), `v2-4-1-…` … `v2-4-5-…`

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous, 2026-12-06)

### Debug Log References

All in `backend-go/`, 2026-12-06, final tree:
- `gofmt -l .` → empty; `go build ./...` ok; `go vet ./...` and `go vet -tags integration ./...` ok; `golangci-lint run --build-tags integration` → `0 issues.`
- `sqlc generate` + `sqlc diff` (v1.31.1) → clean; the three new queries typed `int64` / `pgtype.Timestamptz` with no extra cast; `go mod tidy -diff` → clean.
- `make test` → 12/12 packages ok. `make test-integration` ×3 → 12/12 packages ok each run.
- `go test -race -count=10 -tags integration -p 1 ./internal/jobs/... ./internal/service/... ./internal/httpapi/... ./cmd/ask/...` → all ok (jobs 40 s, service 11 s, httpapi 22 s, cmd/ask 9 s); re-run with `./internal/scheduler/...` after the final test edits.
- Mutation checks (each mutant applied, target test run, file restored; `sqlc generate` around SQL mutants; D-363): M1 remove `SetWriteDeadline` → `TestTickOutlivesTheServerWriteTimeout` FAIL (client error after 1 s); M2 drop `parked = 0` → `TestWaitIdleNeverIdleRightAfterNotifyAll` FAIL; M3 park without the channel check → `TestNotifierParkCountsOnlyTheCurrentChannel` FAIL; M4 count before `FinishJob` → `TestFinishedCountsWrittenResultsOnly` FAIL ("Finished() = 2, want 1"); M5 unconditional lock → `TestDueCheckGivesUpWaitingForTheLock` FAIL (first version of the test hung — made bounded); M6 no `stopped` check → `TestStopWaitsForAnInFlightDueCheckThenRefuses` FAIL ("(1, nil), want (0, ErrShuttingDown)", 3 store calls); M7 no `laneStopped` → `TestWaitIdleReportsShutdown` FAIL; M8 oldest over all queued → `TestQueueStats` FAIL; M9 deferred without `status='queued'` → **survived the story's fixture** (a dead `deferral_limit` row never matches the deferral outcomes); fixture gained a running `deferred_budget` row (claim keeps `outcome`) → FAIL; M10 `remaining` ctx from `wctx` → `TestTickMaxSeconds` FAIL; M11 drop `analysis_share` → `TestStatsKeySetAndPlaceholders` FAIL.
- Real binary on a scratch database `ask_scratch_46` (compose, dropped afterwards; `INTERNAL_TOKEN` from `openssl rand -hex 32` in the shell only, `SCHEDULER_ENABLED=false`, port 18046): stats/tick without or with a wrong token → 401 `{"detail":"Unauthorized"}`; stats before → 200, pinned key set, all zero, `schedules.housekeeping` `{null,null}`; tick 1 → `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}`; tick 2 → `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}`; stats after → `last_slot` `2026-12-05T20:30:00.000000Z` (03:30 Bangkok), `last_success_at` set, lanes 0; `GET /internal/tick` → 405 `Allow: POST`. Log: `auth rejected: no bearer token`, `auth rejected: wrong token`, one `schedule slot enqueued`, `job started`, `housekeeping purged`, `job finished`; SIGTERM → `shutting down`, `workers stopped`, `server stopped`; the token appears 0 times in the log.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous, 2026-12-06).
- Implemented as specified: config `TICK_MAX_JOBS`/`TICK_MAX_SECONDS`; `domain.ErrShuttingDown` and the operator types; the lane idle hook (`notifier` workers/parked/stopped, `Notify` zeroes `parked`, `Queue.finished` + `activity`, `jobs/drain.go` with `Finished`/`NotifyAll`/`WaitIdle` — no DB call, timer or goroutine); scheduler `chan struct{}` lock, `Stop`, `Schedules`; three store queries in `store/stats.go`; `service.Ticker` and `service.Stats`; `httpapi/internal.go` with both routes in the INTERNAL_TOKEN group; `main` builds deps after `sched.Load` and calls `sched.Stop()` in shutdown step (1).
- Tests: jobs (8 new), scheduler (3), config (bounds table), store integration (3), service (tick 9, stats 3), httpapi (auth, 429, 405, exact bodies, key set, errors, real-server write deadline), `cmd/ask` `TestRunTickAndStats`; `TestMachineRoutesAbsentWithoutToken` and `TestInternalTokenIsNotTheWebhookToken` extended. The story's `TestLaneIdleMakesNoDBCalls` is named `TestRunnerIdleMakesNoCalls` in the code; it passes unchanged.
- Decisions D-361 (a worker parks after a DB-error drain too → `idle` with `remaining > 0`), D-362 (parent ctx checked before `wctx` after the due-check), D-363 (mutation realisations, M9 fixture fix). New deferred item DW-89 (explain `idle` + `remaining > 0` in the 4.8 guide).
- Docs: `docs/api.md` operator subsection + machine-route row; README status, curl lines, env rows, log rows, layout; debugging guide env rows; `.env.example` block.

### File List

- backend-go/.env.example
- backend-go/README.md
- backend-go/cmd/ask/main.go
- backend-go/cmd/ask/main_integration_test.go
- backend-go/internal/config/config.go
- backend-go/internal/config/config_test.go
- backend-go/internal/domain/errors.go
- backend-go/internal/domain/types.go
- backend-go/internal/jobs/drain.go (new)
- backend-go/internal/jobs/drain_test.go (new)
- backend-go/internal/jobs/lane.go
- backend-go/internal/jobs/queue.go
- backend-go/internal/scheduler/scheduler.go
- backend-go/internal/scheduler/scheduler_test.go
- backend-go/internal/store/queries/jobs.sql
- backend-go/internal/store/sqlc/jobs.sql.go (generated)
- backend-go/internal/store/stats.go (new)
- backend-go/internal/store/stats_integration_test.go (new)
- backend-go/internal/service/tick.go (new)
- backend-go/internal/service/tick_test.go (new)
- backend-go/internal/service/stats.go (new)
- backend-go/internal/service/stats_test.go (new)
- backend-go/internal/httpapi/internal.go (new)
- backend-go/internal/httpapi/internal_test.go (new)
- backend-go/internal/httpapi/server.go
- backend-go/internal/httpapi/dto.go
- backend-go/internal/httpapi/machine_test.go
- docs/api.md
- docs/debugging-guide-go.md
- _bmad-output/planning-artifacts/decision-log-v2.md
- _bmad-output/implementation-artifacts/deferred-work-v2.md
- _bmad-output/implementation-artifacts/sprint-status-v2.yaml
- _bmad-output/implementation-artifacts/v2-4-6-operator-endpoints-post-internal-tick-and-get-internal-stats-queue-view.md

### Change Log

- 2026-12-06: Story created (bmad-create-story, autonomous): status ready-for-dev; decisions D-349…D-360.
- 2026-12-06: Implemented (bmad-dev-story, autonomous): operator endpoints, lane idle hook, scheduler Stop/ctx-aware lock, stats queries, docs; decisions D-361…D-363, DW-89; status review.
- 2026-12-06: Code review (bmad-code-review, autonomous): 3 patches applied (WaitIdle idle re-check, api.md `processed` wording, README env rows), DW-90 deferred, D-364; status done.
