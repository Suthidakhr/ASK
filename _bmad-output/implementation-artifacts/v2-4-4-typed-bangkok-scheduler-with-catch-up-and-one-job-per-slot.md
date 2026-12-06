---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.4: Typed Bangkok scheduler with catch-up and one job per slot

Status: done

<!-- ASK v2 story. Sprint key: v2-4-4-typed-bangkok-scheduler-with-catch-up-and-one-job-per-slot (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want schedules defined in Bangkok time that survive sleep and redeploys without duplicates,
so that the FR-N01 and FR-D04 cadences hold without a cron service.

**Implements:** D-012, D-064 (AI-gated schedules), D-109 · **Requirements:** FR-N01 (mechanism), FR-D04 (mechanism), FR-T01 (mechanism: the themes schedule), NFR-R01 (one job per slot), AR11 · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-314…D-327 · **Closes deferred items:** DW-3 (settable clock, D-324) · **Updates:** DW-76 (shutdown worst case + scheduler stop, D-322)

> **Read this first — three things the epic text does not say.**
> 1. **`main` registers no schedule in this story** (D-316). Every production schedule is registered in the same story as its handler: `housekeeping` (4.5), `ingest_news` (5.3), `daily_brief` / `cluster_themes` (7.1 / 7.2, AI-gated). A schedule registered now would enqueue jobs that die at once with "no handler registered" (Story 4.3 registry). So after this story the scheduler runs in production with **zero** schedules and makes **no** DB call; everything is proven by unit and integration tests with test schedules.
> 2. **The scheduler unit tests use a new settable test clock, `clock.Settable`** (D-324, closes DW-3), not `clock.Fixed`: the scheduler keeps `last_slot` in memory, so one scheduler must see time move minute by minute. `clock.Fixed` stays the clock of the pure schedule tests.
> 3. **A schedule with no `schedule_runs` row counts as "never ran"**: its most recent slot is enqueued at the first due-check (D-318). That is the same catch-up rule as after downtime (≈ Quartz `MISFIRE_INSTRUCTION_FIRE_ONCE_NOW`).

## Acceptance Criteria

1. **Typed schedules (D-012, D-314).** New package `internal/scheduler`, file `schedule.go`, defines a **sealed** interface
   ```go
   type Schedule interface {
       MostRecentSlot(now time.Time) time.Time // latest slot s with s <= now (inclusive), in UTC
       Next(after time.Time) time.Time         // earliest slot s with s > after (strict), in UTC
       validate() error                        // unexported: only this package's typed schedules exist
   }
   ```
   and three implementations, built only through constructors that validate: `NewDailyAt(at TimeOfDay) (DailyAt, error)`, `NewEvery(interval time.Duration) (Every, error)`, `NewIntervalInWindow(interval time.Duration, start, end TimeOfDay, days ...time.Weekday) (IntervalInWindow, error)`; `TimeOfDay{Hour, Minute int}` (0–23, 0–59). All slots are evaluated on the **Asia/Bangkok** calendar (`clock.Bangkok`, embedded tzdata) at whole minutes and returned as **UTC** instants, whatever the location of the input. Semantics:
   - `DailyAt`: one slot per Bangkok day at `at`.
   - `Every`: slots at Bangkok midnight + k × interval; interval must be a whole number of minutes ≥ 1 min that divides 24 h (so the grid is the same every day: 2 h → 00:00, 02:00, …, 22:00).
   - `IntervalInWindow`: on each Bangkok day whose weekday is in `days`, slots at `start`, `start + interval`, … up to and **including** `end` when it falls on the grid (09:00–18:30 every 30 min → 09:00 … 18:30 = 20 slots; 45 min in 09:00–10:00 → 09:00, 09:45). `start <= end` on the same day (no window crossing midnight); `days` non-empty; interval whole minutes ≥ 1 min.
   - Invalid input → constructor error (`scheduler: …`); a zero-value `Every{}` / `IntervalInWindow{}` fails `validate()`.
2. **Schedule tests (table-driven, parallel).** `schedule_test.go` covers, with exact instants (Dev Notes "Test instants"): window edges (08:59:59 → previous trading day's 18:30; 09:00:00 → 09:00; 18:30:00 → 18:30; 18:31 → 18:30), weekends (Sat/Sun/Mon-before-open → Fri 18:30; `Next(Fri 18:30)` → Mon 09:00), a window whose length is not a multiple of the interval, Bangkok midnight for `Every`, `DailyAt` before/at/after its time, a `DailyAt 03:30` slot whose UTC date is the day **before** its Bangkok date (`jobs.DateKey` → the Bangkok date), DST-free Bangkok (consecutive `DailyAt` slots exactly 24 h apart and offset +07:00 across the 2026 US/EU DST change dates), input in another location gives the same UTC result, the invariant `MostRecentSlot(now) <= now < Next(now) == Next(MostRecentSlot(now))` for all three types over one week in 7-minute steps, constructor validation, and **a 30-min window slot and a 2-h `Every` slot at the same instant produce the same key** (`jobs.IngestNews(a).Key == jobs.IngestNews(b).Key == "slot:2026-06-22T03:00:00Z"`).
3. **Registration (D-315).** `scheduler.New(s Store, q Enqueuer, c clock.Clock, aiEnabled bool) (*Scheduler, error)` (nil store/enqueuer/clock → error). `(*Scheduler).Register(e Entry) error` with `Entry{Name string; When Schedule; Job func(slot time.Time) jobs.Spec; AIGated bool}`; refuses an empty or non-snake_case name (`^[a-z][a-z0-9_]*$`), a duplicate name, a nil `When`, a `When` that fails `validate()`, a nil `Job`, and any call after `Load`. `Job` is one of the `jobs` builders (`jobs.IngestNews`, `jobs.DailyBrief`, `jobs.ClusterThemes`, `jobs.Housekeeping`), so keys stay `slot:<RFC3339 UTC>` / `date:<YYYY-MM-DD Bangkok>` (Story 4.1).
4. **Boot load (D-012, D-316, D-323).** `(*Scheduler).Load(ctx) error` reads `schedule_runs` with **one** query (`store.ListScheduleRuns`) and sets each entry's in-memory `last` to its `last_slot` (zero when there is no row; rows of unregistered names are ignored). With **no entry registered, `Load` makes no DB call**. One INFO `schedule loaded` per entry (`schedule`, `job_kind`, `last_slot` = RFC3339 UTC or JSON `null`, `next_slot`). A DB error is returned wrapped `scheduler: load schedule_runs: …` and fails the boot (like boot recovery, D-297).
5. **In-memory due-check, one transaction per due slot (D-012, D-317).** `(*Scheduler).DueCheck(ctx) (enqueued int, err error)` — the exported entry point Story 4.6's `POST /internal/tick` will call:
   - computes `now` once from the clock; for each entry, `slot := When.MostRecentSlot(now)`; the entry is **due iff `slot.After(last)`**. A non-due entry causes **no DB call** (no query, no transaction).
   - for a due entry (not AI-gated-while-disabled), it checks `ctx.Err()` (stop → no new write) and opens **one** transaction on a detached, bounded ctx (`context.WithTimeout(context.WithoutCancel(ctx), slotWriteTimeout = 5 s)`) that calls `Enqueuer.Enqueue(ctx, tx, e.Job(slot))` and `Store.UpsertScheduleRun(ctx, tx, e.Name, slot, now)`; the lane is notified **after commit** by `jobs.Queue.Enqueue`'s own post-commit hook (no notify in the scheduler). Success → in-memory `last = slot`; INFO `schedule slot enqueued` when the job was inserted, INFO `schedule slot duplicate` when the kind + key already existed (overlap or a lost `schedule_runs` row) — the slot counts as handled either way.
   - an error (enqueue, upsert, begin/commit) → the transaction rolls back (no job, no row), WARN `schedule enqueue failed` (`schedule`, `slot`, `err`), in-memory `last` unchanged (retried at the next due-check), and the **other entries still run**.
   - returns `enqueued` = number of **newly inserted** jobs, and `errors.Join` of the per-entry errors (each wrapped `scheduler: <name> slot <RFC3339>: …`) plus `ctx.Err()` if it stopped early. Calls are serialised by a mutex (the minute loop and `/internal/tick` may overlap). `DueCheck` before `Load` → error `scheduler: due-check before load`, no DB call.
6. **Catch-up = the most recent missed slot only (D-012, D-318).** After any gap (downtime, host sleep, a missing `schedule_runs` row) exactly **one** job per schedule is enqueued: the most recent slot `<= now`; earlier missed slots are skipped. Its `RunAt` is the slot (in the past → claimable at once). The `schedule slot enqueued` line carries `catch_up: true` when at least one slot between `last` and `slot` was skipped (`!last.IsZero() && When.Next(last).Before(slot)`), else `false`.
7. **AI-gated schedules (D-064, D-109, D-319).** An entry with `AIGated: true` on a scheduler built with `aiEnabled = false`: when due, its in-memory `last` advances to the slot and one DEBUG `schedule slot skipped` (`schedule`, `slot`) is logged — **no job, no `schedule_runs` write, no DB call of any kind**. With `aiEnabled = true` it behaves like any other entry. `aiEnabled` is fixed at construction (AI enablement is decided at boot only, D-064); `main` passes `false` until Story 6.3a provides the flag.
8. **Minute loop (D-320).** `(*Scheduler).Run(ctx)`: returns at once if `ctx` is already cancelled; otherwise runs one `DueCheck` immediately (boot catch-up), then one per `time.Ticker` tick of **1 minute**, and returns when `ctx` is cancelled (after any in-flight `DueCheck` returns). It only logs through `DueCheck`; errors are not returned (already logged).
9. **`SCHEDULER_ENABLED` (D-321).** New config variable: `true`/`false` (any letter case), default `true`, invalid → boot fails (`config: SCHEDULER_ENABLED: must be true or false, got "<raw>"`); field `SchedulerEnabled bool` with tag `env:"SCHEDULER_ENABLED"`, appended **last** in `fields()`. In `serve`, the scheduler is always built and `Load`ed (Story 4.6's tick needs the loaded state); with `true` the loop starts after the workers (INFO `scheduler started`, `schedules` = entry count); with `false` no loop runs (INFO `scheduler disabled`, `schedules`) — manual operation via `/internal/tick` (Story 4.6).
10. **Shutdown: scheduler first (D-322, extends D-294).** The loop runs under its own ctx derived like the workers' (`context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))`). On SIGTERM/SIGINT (or an HTTP serve error) `serve` runs, at the `(1)` hook left by Story 4.3 and **before** `stopClaiming()`: cancel the scheduler ctx, wait for `Run` to return, INFO `scheduler stopped`. With `SCHEDULER_ENABLED=false` step (1) is a no-op (no line). A signal during boot starts the loop already cancelled (it returns without a due-check).
11. **Store (D-323).** New `internal/store/queries/schedule_runs.sql` (`ListScheduleRuns`, `UpsertScheduleRun`), generated `internal/store/sqlc/schedule_runs.sql.go`, and `internal/store/schedule_runs.go`: `type ScheduleRun struct{ Name string; LastSlot, LastEnqueuedAt time.Time }` (UTC), `(*Store).ListScheduleRuns(ctx) ([]ScheduleRun, error)`, `(*Store).UpsertScheduleRun(ctx, t Tx, name string, slot, now time.Time) error`. No migration (the table exists since 00007).
12. **Tests.** Unit (stdlib `testing`, `t.Parallel()`, `-race`): with `clock.Settable` and a **counting fake** store/enqueuer, they prove no DB call for non-due minutes, catch-up after a **5-hour gap enqueues exactly one slot**, overlap collapse, AI-gated skip with zero DB calls, error isolation/retry, `DueCheck` before `Load`, `Load` with no entries, the loop's start/stop. Integration (`//go:build integration`, real PostgreSQL): **restart within the same slot does not enqueue twice**, job + `schedule_runs` commit or roll back together, a missing `schedule_runs` row collapses on the job key, the lane is notified only after commit; `cmd/ask`: start/stop/disabled lines and `scheduler stopped` before `workers stopped`. (Full list: Tasks 6–8.)
13. **Scope (D-327).** No production schedule or handler (4.5, 5.3, 7.1, 7.2); no `/internal/tick` or `/internal/stats` (4.6); no `noop` (4.7); no Epic 4 guide chapter (4.8); no AI flag or `CLAUDE_*` config (6.3a); no `DAILY_BRIEF_AT`/`THEMES_AT`/ingest interval variables (5.3, 7.1, 7.2); no cron library or other new dependency; no migration; no route change; nothing under `backend/` or `frontend/`; `docs/api.md` untouched.

## Tasks / Subtasks

- [x] **Task 1 — settable test clock (AC 12; D-324, closes DW-3)**
  - [x] 1.1 `internal/clock/clock.go`: add
    ```go
    // Settable is a clock tests move by hand (Set, Advance). Safe for concurrent
    // use: the code under test may read it from another goroutine. Production
    // code uses System; pure functions use Fixed.
    type Settable struct {
        mu sync.Mutex
        t  time.Time
    }
    func NewSettable(t time.Time) *Settable
    func (s *Settable) Now() time.Time
    func (s *Settable) Set(t time.Time)
    func (s *Settable) Advance(d time.Duration)
    ```
    `clock_test.go`: `var _ clock.Clock = (*clock.Settable)(nil)`; `Now` returns the start; `Advance(90*time.Second)` and `Set` move it; a concurrent `Advance`/`Now` test under `-race` (two goroutines, WaitGroup).
- [x] **Task 2 — store: `schedule_runs` queries (AC 11; D-323)**
  - [x] 2.1 New `internal/store/queries/schedule_runs.sql`, then `make generate` (commit `internal/store/sqlc/schedule_runs.sql.go`; `sqlc diff` clean; `models.go` already has `ScheduleRun`):
    ```sql
    -- name: ListScheduleRuns :many
    -- Scheduler boot load (D-012): the last enqueued slot of every schedule that
    -- ever enqueued. A handful of rows; the scheduler ignores unknown names.
    SELECT schedule_name, last_slot, last_enqueued_at
    FROM schedule_runs
    ORDER BY schedule_name;

    -- name: UpsertScheduleRun :exec
    -- Written in the same transaction as the slot's job (D-012, D-317): the row
    -- and the job commit or roll back together. One instance, one scheduler
    -- mutex: the new slot is always later, so a plain overwrite is enough.
    INSERT INTO schedule_runs (schedule_name, last_slot, last_enqueued_at)
    VALUES (sqlc.arg(schedule_name), sqlc.arg(last_slot), sqlc.arg(now))
    ON CONFLICT (schedule_name) DO UPDATE SET
        last_slot        = EXCLUDED.last_slot,
        last_enqueued_at = EXCLUDED.last_enqueued_at;
    ```
  - [x] 2.2 New `internal/store/schedule_runs.go`: `ScheduleRun` (UTC times), `ListScheduleRuns(ctx)` (non-nil empty slice when no rows; errors wrapped `store: list schedule runs: …`), `UpsertScheduleRun(ctx, t Tx, name, slot, now)` through `s.q.WithTx(t.conn())` with the existing `timestamptz` helper (errors wrapped `store: upsert schedule run %s: …`).
  - [x] 2.3 New `internal/store/schedule_runs_integration_test.go` (reuse `migratedStore`): empty table → `[]` (non-nil); upsert inside `WithTx` → listed with the exact UTC instants; second upsert of the same name → one row, both columns overwritten; an upsert in a rolled-back transaction leaves no row; two names come back ordered by name.
- [x] **Task 3 — `internal/scheduler/schedule.go` (AC 1; D-314)**
  - [x] 3.1 Package doc: `// Package scheduler turns typed Asia/Bangkok schedules into job rows: an in-memory due-check every minute, one transaction per due slot. It knows nothing about news (architecture boundaries).`
  - [x] 3.2 `TimeOfDay{Hour, Minute int}` with `validate() error` (`scheduler: time of day %02d:%02d out of range`) and an unexported `offset() time.Duration`.
  - [x] 3.3 `DailyAt`, `Every`, `IntervalInWindow` with **unexported** fields; constructors return the value type + error; each has `MostRecentSlot`, `Next`, `validate`. Algorithm (Bangkok has no DST, so every Bangkok day is exactly 24 h; still build days with `time.Date(y, m, d, 0, 0, 0, 0, clock.Bangkok)` so the code is correct by construction):
    - `bkkDay(t) time.Time` = Bangkok midnight of `t`'s Bangkok date; `addDays(day, n)` = `day.AddDate(0, 0, n)`.
    - `DailyAt.MostRecentSlot(now)`: `s := bkkDay(now).Add(at)`; if `s.After(now)` → `s = addDays(bkkDay(now), -1).Add(at)`; return `s.UTC()`. `Next(after)`: `s := bkkDay(after).Add(at)`; if `!s.After(after)` → next day; `.UTC()`.
    - `Every.MostRecentSlot(now)`: `d := bkkDay(now)`; `d.Add(now.Sub(d) / iv * iv).UTC()`. `Next(after)`: `MostRecentSlot(after).Add(iv)` (valid because iv divides 24 h).
    - `IntervalInWindow`: per day `first = day+start`, `last = day + start + ((end-start)/iv)*iv`. `MostRecentSlot(now)`: for i := 0..7 over `addDays(bkkDay(now), -i)` whose weekday is in `days`: i = 0 and `now < first` → continue; i = 0 and `now >= last` → `last`; i = 0 → `first + (now-first)/iv*iv`; i > 0 → `last`. `Next(after)`: for i := 0..7 over `addDays(bkkDay(after), +i)`: i = 0 and `after < first` → `first`; i = 0 and `after >= last` → continue; i = 0 → `first + ((after-first)/iv + 1)*iv`; i > 0 → `first`. After 8 days without a result → `panic("scheduler: unreachable: validated window has no slot in 8 days")` (cannot happen: `days` is non-empty).
    - Weekday from the **Bangkok** date (`day.Weekday()` of the Bangkok midnight), never the UTC date.
    - Validation errors: interval `< time.Minute` or not `% time.Minute == 0` → `scheduler: interval %s must be a whole number of minutes >= 1m`; `Every` with `24*time.Hour % iv != 0` → `scheduler: every %s must divide 24h`; window `start > end` → `scheduler: window start %s after end %s`; no days → `scheduler: window has no weekday`; a weekday outside 0–6 → error. Zero values: `Every{}` (iv 0) and `IntervalInWindow{}` (no days) fail `validate`; `DailyAt{}` = 00:00 daily is valid.
  - [x] 3.4 `schedule_test.go` — Task 6.1.
- [x] **Task 4 — `internal/scheduler/scheduler.go` (AC 3–8; D-315, D-317–D-320)**
  - [x] 4.1 Consumer-defined interfaces (D-077 style, 1–3 methods):
    ```go
    // Store is what the scheduler needs from the database; *store.Store implements it.
    type Store interface {
        ListScheduleRuns(ctx context.Context) ([]store.ScheduleRun, error)
        WithTx(ctx context.Context, fn func(tx store.Tx) error) error
        UpsertScheduleRun(ctx context.Context, tx store.Tx, name string, slot, now time.Time) error
    }

    // Enqueuer is (*jobs.Queue).Enqueue: insert the job in tx, notify its lane after COMMIT.
    type Enqueuer interface {
        Enqueue(ctx context.Context, tx store.Tx, spec jobs.Spec) (inserted bool, err error)
    }
    ```
  - [x] 4.2 Types: `Entry{Name string; When Schedule; Job func(slot time.Time) jobs.Spec; AIGated bool}`; `Scheduler{store Store; queue Enqueuer; clock clock.Clock; aiEnabled bool; tick time.Duration /* time.Minute; tests shorten it */; mu sync.Mutex; entries []entry; loaded bool}`; `entry{Entry; last time.Time}`. Constants `slotWriteTimeout = 5 * time.Second`, `loopInterval = time.Minute`.
  - [x] 4.3 `New`, `Register` (AC 3; all checks under `mu`), `Load` (AC 4), `DueCheck` (AC 5–7), `Run` (AC 8). Skeleton of the due path (names may differ, behaviour may not):
    ```go
    func (s *Scheduler) DueCheck(ctx context.Context) (int, error) {
        s.mu.Lock()
        defer s.mu.Unlock()
        if !s.loaded {
            return 0, errors.New("scheduler: due-check before load")
        }
        now := s.clock.Now()
        enqueued := 0
        var errs []error
        for i := range s.entries {
            e := &s.entries[i]
            slot := e.When.MostRecentSlot(now)
            if !slot.After(e.last) {
                continue // not due: memory only, no DB call
            }
            logger := logx.From(ctx).With(logx.KeySchedule, e.Name, logx.KeySlot, slot.Format(time.RFC3339))
            if e.AIGated && !s.aiEnabled {
                e.last = slot // D-109: no job, no schedule_runs write, no DB wake
                logger.Debug("schedule slot skipped")
                continue
            }
            if err := ctx.Err(); err != nil {
                errs = append(errs, err) // stopping: start no new write
                break
            }
            catchUp := !e.last.IsZero() && e.When.Next(e.last).Before(slot)
            spec := e.Job(slot)
            inserted, err := s.writeSlot(ctx, e.Name, slot, now, spec)
            if err != nil {
                logger.Warn("schedule enqueue failed", logx.KeyErr, err.Error())
                errs = append(errs, fmt.Errorf("scheduler: %s slot %s: %w", e.Name, slot.Format(time.RFC3339), err))
                continue // last unchanged: retried at the next due-check
            }
            e.last = slot
            if inserted {
                enqueued++
                logger.Info("schedule slot enqueued", logx.KeyJobKind, string(spec.Kind), logx.KeyCatchUp, catchUp)
            } else {
                logger.Info("schedule slot duplicate", logx.KeyJobKind, string(spec.Kind))
            }
        }
        return enqueued, errors.Join(errs...)
    }

    // writeSlot is the one transaction per due slot (transactional outbox, D-014):
    // the job and the schedule_runs row commit together or not at all. Detached
    // and bounded like the lane's claim (D-298): a stop does not cut a write the
    // server may already have committed.
    func (s *Scheduler) writeSlot(ctx context.Context, name string, slot, now time.Time, spec jobs.Spec) (bool, error) {
        wctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), slotWriteTimeout)
        defer cancel()
        var inserted bool
        err := s.store.WithTx(wctx, func(tx store.Tx) error {
            var err error
            if inserted, err = s.queue.Enqueue(wctx, tx, spec); err != nil {
                return err
            }
            return s.store.UpsertScheduleRun(wctx, tx, name, slot, now)
        })
        return inserted, err
    }
    ```
    `Run`:
    ```go
    func (s *Scheduler) Run(ctx context.Context) {
        if ctx.Err() != nil {
            return
        }
        t := time.NewTicker(s.tick)
        defer t.Stop()
        _, _ = s.DueCheck(ctx) // boot catch-up; failures are logged by DueCheck
        for {
            select {
            case <-ctx.Done():
                return
            case <-t.C:
                _, _ = s.DueCheck(ctx)
            }
        }
    }
    ```
    `Load` logs `schedule loaded` with `last_slot` as `nil` (→ JSON `null`) when `last.IsZero()`, else RFC3339 UTC; `next_slot` = `When.Next(now)`; `job_kind` = `string(e.Job(now).Kind)`.
  - [x] 4.4 `internal/logx/logx.go`: new keys with comments, next to `KeyNextRunAt`: `KeySlot = "slot"`, `KeyLastSlot = "last_slot"`, `KeyNextSlot = "next_slot"`, `KeyCatchUp = "catch_up"` (scheduler lines, D-325); next to `KeyWorkers`: `KeySchedules = "schedules"` (boot-only: number of registered schedules). Do not edit project-context (DW-77 records the lag).
- [x] **Task 5 — config and `main` (AC 9, 10; D-316, D-321, D-322)**
  - [x] 5.1 `internal/config/config.go`: `envSchedulerEnabled = "SCHEDULER_ENABLED"`; `parseBool(get(envSchedulerEnabled), true)`; field `SchedulerEnabled bool` (comment: "SchedulerEnabled runs the minute loop; false = manual operation through /internal/tick only (Story 4.6)"); `fields()` row appended **last**. `config_test.go`: default `true`; `false`, `FALSE`, `true` accepted; `yes`, `1` → error naming the variable and quoting the raw value; the fields/tag consistency test stays green.
  - [x] 5.2 `cmd/ask/main.go` `serve` (update the doc comment's order: … registry + lane runners → **scheduler (load)** → listen → start the workers → **start the scheduler loop** → serve HTTP → shutdown: **stop the scheduler**, stop claiming, …):
    ```go
    // Scheduler (D-012). Schedules: none yet — each one is registered in the
    // story that adds its handler, because a job of an unregistered kind dies
    // at once (D-316): housekeeping (4.5), ingest_news (5.3), daily_brief and
    // cluster_themes (7.1, 7.2; AI-gated). aiEnabled is false until Story 6.3a.
    sched, err := scheduler.New(db, q, clk, false)
    if err != nil {
        return err
    }
    if err := sched.Load(bootCtx); err != nil { // no query while nothing is registered
        return err
    }
    ```
    placed after the runners are built and before `net.Listen`. After the workers start and both lanes are notified:
    ```go
    schedCtx, stopScheduler := context.WithCancel(logx.NewContext(context.WithoutCancel(ctx), logger))
    defer stopScheduler()
    schedDone := make(chan struct{})
    if cfg.SchedulerEnabled {
        if ctx.Err() != nil {
            stopScheduler() // signal during boot: Run returns without a due-check
        }
        logger.Info("scheduler started", logx.KeySchedules, sched.Len())
        go func() {
            defer close(schedDone)
            sched.Run(schedCtx)
        }()
    } else {
        close(schedDone)
        logger.Info("scheduler disabled", logx.KeySchedules, sched.Len())
    }
    ```
    (`(*Scheduler).Len() int` = registered entries, under `mu`.) Replace the `(1)` comment of the shutdown sequence with:
    ```go
    // (1) Stop the scheduler and wait for it, before the workers stop claiming
    //     (D-322): no slot is enqueued after the lanes stop. An in-flight slot
    //     write finishes (≤ slotWriteTimeout).
    stopScheduler()
    <-schedDone
    if cfg.SchedulerEnabled {
        logger.Info("scheduler stopped")
    }
    ```
    Keep every existing line and its order (Story 4.3 AC 2/3/5); the scheduler is the only addition.
- [x] **Task 6 — unit tests (AC 2, 12)**
  - [x] 6.1 `internal/scheduler/schedule_test.go` (package `scheduler`, table-driven, `t.Parallel()`; helper `bkk(y, mo, d, h, mi, s int) time.Time` = `time.Date(…, clock.Bangkok)`; every expected value also written as a UTC literal in the table so the Bangkok↔UTC mapping is visible):
    - `TestDailyAt` (07:00): Mon 2026-06-22 06:59:59 BKK → `2026-06-21T00:00:00Z`; 07:00:00 → `2026-06-22T00:00:00Z`; 23:59 → `2026-06-22T00:00:00Z`; `Next(07:00 Mon)` → `2026-06-23T00:00:00Z`; `Next(06:59 Mon)` → `2026-06-22T00:00:00Z`.
    - `TestDailyAtBangkokDateDiffersFromUTCDate` (03:30): now Mon 2026-06-22 10:00 BKK → slot `2026-06-21T20:30:00Z`; `jobs.DateKey(slot)` = `date:2026-06-22`; `jobs.Housekeeping(slot).Key` = `date:2026-06-22`.
    - `TestEvery` (2 h): Mon 00:00:00 BKK → `2026-06-21T17:00:00Z`; 00:59 → same; 01:00 → same; 02:00 → `2026-06-21T19:00:00Z`; 23:59 → `2026-06-22T15:00:00Z`; `Next(22:00 Mon)` → `2026-06-22T17:00:00Z` (Tue 00:00 BKK); `Next(22:30 Mon)` → same.
    - `TestIntervalInWindow` (30 min, 09:00–18:30, Mon–Fri): Mon 08:59:59 → Fri `2026-06-19T11:30:00Z`; Mon 09:00:00 → `2026-06-22T02:00:00Z`; 09:29:59 → same; 18:30:00 → `2026-06-22T11:30:00Z`; 18:31 → same; 23:00 → same; Sat 2026-06-20 12:00 → `2026-06-19T11:30:00Z`; Sun 2026-06-21 23:59 → same; `Next(Fri 18:30)` → `2026-06-22T02:00:00Z`; `Next(Mon 08:00)` → `2026-06-22T02:00:00Z`; `Next(Mon 09:00)` → `2026-06-22T02:30:00Z`; `Next(Mon 18:30)` → `2026-06-23T02:00:00Z`.
    - `TestIntervalInWindowEndNotOnGrid` (45 min, 09:00–10:00, Mon only): Mon 10:00 → `2026-06-22T02:45:00Z`; `Next(Mon 09:45)` → Mon 2026-06-29 09:00 BKK `2026-06-29T02:00:00Z`.
    - `TestOverlappingSlotsShareTheKey`: window (30 min 09:00–18:30 Mon–Fri) and `Every(2h)` at Mon 10:00 BKK → both `MostRecentSlot` = `2026-06-22T03:00:00Z`; `jobs.IngestNews(a).Key == jobs.IngestNews(b).Key == "slot:2026-06-22T03:00:00Z"`.
    - `TestBangkokHasNoDST`: `DailyAt(07:00)`; starting `2026-03-01T00:00:00Z`, follow `Next` 300 times (past 2026-03-08, 03-29, 10-25, 11-01): each step exactly 24 h, each slot's `In(clock.Bangkok)` hour 7, minute 0, zone offset +25200 s.
    - `TestSlotsAreUTCWhateverTheInputLocation`: the same instant given in `America/New_York` (load with `time.LoadLocation`, tzdata is embedded) and in UTC → equal results, `Location() == time.UTC`, for all three types.
    - `TestSlotInvariants`: for each of the three schedules above, `now` from Mon 2026-06-15 00:00 BKK to +7 days in 7-minute steps plus every slot instant itself: `m := MostRecentSlot(now)`, `n := Next(now)` → `!m.After(now)`, `n.After(now)`, `Next(m).Equal(n)`, `m.Second() == 0`.
    - `TestScheduleValidation`: `NewEvery` 0, 90 s, 7 h, 25 h → error; 30 min, 2 h, 24 h → ok; `TimeOfDay{24,0}`, `{12,60}`, `{-1,0}` → error; window start > end, no days, `time.Weekday(7)`, interval 0 → error; start == end (one slot a day) → ok; `Every{}.validate()` and `IntervalInWindow{}.validate()` → error; `DailyAt{}.validate()` → nil.
  - [x] 6.2 `internal/scheduler/scheduler_test.go` (package `scheduler`, `t.Parallel()`, each test its own fake + `clock.NewSettable`; logs via `logx.New(&buf, slog.LevelDebug)` in ctx, parsed per line). One fake type implementing `Store` **and** `Enqueuer`:
    ```go
    // fakeDB is an in-memory schedule_runs + jobs with commit/rollback, counting
    // every call (the "counting fake": a call = a DB access in production).
    type fakeDB struct {
        mu          sync.Mutex
        calls       int                  // ListScheduleRuns + WithTx + Enqueue + UpsertScheduleRun
        runs        map[string]time.Time // committed schedule_runs (name → last_slot)
        enqueuedAt  map[string]time.Time // committed schedule_runs.last_enqueued_at
        jobs        []jobs.Spec          // committed jobs, in order
        failEnqueue map[string]bool      // spec.Key → error
        failUpsert  map[string]bool      // schedule name → error
        failList    bool
        // staged state of the open WithTx; committed when fn returns nil
    }
    ```
    `WithTx(ctx, fn)` counts, stages, calls `fn(nil)` (the fake never uses the `store.Tx`), commits staged jobs/rows only if `fn` returned nil. `Enqueue` returns `inserted=false` for a `Kind`+`Key` already committed or staged. A helper `window30()` / `every2h()` / `daily(h, m)` builds the schedules; `newTestScheduler(t, db, clk, ai bool, entries ...Entry)` registers and returns it **without** `Load`.
    Tests (failure modes first, as project-context asks):
    - `TestNewRefusesNilDependencies`; `TestRegisterValidation`: empty name, `Ingest News`, `1st`, duplicate, nil `When`, `Every{}`, nil `Job`, register after `Load` → error each.
    - `TestDueCheckBeforeLoadFails`: error `scheduler: due-check before load`, `calls == 0`.
    - `TestLoadWithNoEntriesMakesNoDBCall`: `Load` → nil, `calls == 0`; `DueCheck` → `(0, nil)`, `calls == 0`.
    - `TestLoadErrorFailsAndNamesTheTable`: `failList` → error containing `scheduler: load schedule_runs`.
    - `TestFirstRunEnqueuesTheMostRecentSlot`: no row; clock Mon 10:05 BKK; window30 entry `ingest_news_market` with `jobs.IngestNews` → `DueCheck` = `(1, nil)`; committed `jobs` = `[jobs.IngestNews(2026-06-22T03:00:00Z)]` (`cmp.Diff`); `runs["ingest_news_market"]` = `03:00Z`, `enqueuedAt` = `03:05Z`; log INFO `schedule slot enqueued` with `schedule`, `slot` `2026-06-22T03:00:00Z`, `job_kind` `ingest_news`, `catch_up` false.
    - `TestNonDueMinutesMakeNoDBCall`: its own setup identical to the previous test (first `DueCheck` at 10:05 enqueues 10:00; record `calls`), then advance 1 min at a time from 10:06 to 10:29 (24 checks) → each `(0, nil)`, `calls` unchanged, no log line; at 10:30 → `(1, nil)`, exactly one more `WithTx`.
    - `TestRestartWithinTheSameSlotEnqueuesNothing` (unit view of the integration test): row `last_slot = 03:00Z`; clock 10:20 BKK; `Load` + `DueCheck` → `(0, nil)`, `calls == 1` (the list only).
    - `TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot`: row `last_slot = 2026-06-22T03:00:00Z` (10:00 BKK); clock 15:10 BKK → `(1, nil)`, exactly one job, key `slot:2026-06-22T08:00:00Z`, `catch_up` true; `DueCheck` again at 15:11 → `(0, nil)`, no call.
    - `TestCatchUpOverAWeekend`: row Fri `2026-06-19T11:30:00Z`; clock Mon 10:05 BKK → one job `slot:2026-06-22T03:00:00Z`.
    - `TestOverlappingSchedulesCollapseIntoOneJob`: window30 (`ingest_news_market`) + every2h (`ingest_news_off_hours`), both `jobs.IngestNews`, clock Mon 10:00:30 BKK → `(1, nil)`; one job; **two** rows, both `03:00Z`; one INFO `schedule slot enqueued` + one INFO `schedule slot duplicate`.
    - `TestAIGatedSlotPassesInMemoryWhenAIDisabled`: `aiEnabled=false`, entry `daily_brief` (`daily(7,0)`, `jobs.DailyBrief`, `AIGated: true`), row absent; `Load` (calls = 1); clock Mon 07:05 → `(0, nil)`, `calls` still 1, no job, no row, one DEBUG `schedule slot skipped` with `slot` `2026-06-22T00:00:00Z`; 07:06 → no line, no call; Tue 07:00 → one more DEBUG line, still no call.
    - `TestAIGatedSlotIsEnqueuedWhenAIEnabled`: same entry, `aiEnabled=true`, row `last_slot` = three days earlier → one job, key `date:2026-06-22`, `catch_up` true (only the latest missed slot).
    - `TestEnqueueErrorIsIsolatedAndRetried`: entries A (`failEnqueue` on its key) and B, both due → `(1, err)`; `err` mentions A's name; B's job committed, A has no job and no row; WARN `schedule enqueue failed` with `schedule` A and `err`; clear the failure, advance 1 min → A enqueued (its `last` was not moved).
    - `TestUpsertErrorRollsBackTheJob`: `failUpsert` → `(0, err)`, no job committed (rollback), no row.
    - `TestCancelledContextStartsNoWrite`: due entry, cancelled ctx → `errors.Is(err, context.Canceled)`, zero `WithTx` calls, `last` unchanged.
    - `TestClockGoingBackwardsIsNotDue`: row `03:00Z`, clock 09:40 BKK → `(0, nil)`, `calls == 1`.
    - `TestConcurrentDueChecksEnqueueOnce`: 8 goroutines call `DueCheck` at the same instant → total enqueued 1, one job (mutex; run under `-race`).
    - `TestRunCatchesUpAtStartAndStopsOnCancel`: `s.tick = 10*time.Millisecond`; `Load`; start `Run` in a goroutine → wait (deadline 5 s, poll) for one job; `clk.Advance(30*time.Minute)` → wait for the second job; cancel → `Run` returns within 1 s.
    - `TestRunWithCancelledContextDoesNothing`: cancelled ctx → `Run` returns at once, `calls` = calls after `Load` (no due-check).
- [x] **Task 7 — integration tests (AC 12)**
  - [x] 7.1 New `internal/scheduler/scheduler_integration_test.go` (`//go:build integration`, package `scheduler`; helper `schedDB(t)` = `store.DropAppTablesForTest` + migrate up + `store.Open` on `TEST_DATABASE_URL`, `jobs.NewQueue(db, clock, 50)`; `countingStore` wrapping `*store.Store` that counts the three `Store` calls and can fail `UpsertScheduleRun`; no `t.Parallel()`):
    - **(epic AC) `TestRestartWithinTheSameSlotDoesNotEnqueueTwice`**: clock Mon 10:05 BKK; scheduler A (window30 + `jobs.IngestNews`) `Load` + `DueCheck` → 1; `CountJobsForTest` = 1; `ListScheduleRuns` = `[{ingest_news_market, 03:00Z, 03:05Z}]`. "Restart": new queue + scheduler B on a `countingStore`, clock 10:20 BKK, `Load` + `DueCheck` → `(0, nil)`; jobs still 1; row unchanged (`last_enqueued_at` still `03:05Z`); B's counter = 1 (the boot list only).
    - `TestSlotJobAndScheduleRunCommitTogether`: `countingStore` fails `UpsertScheduleRun` → `DueCheck` returns the error; `CountJobsForTest` = 0 and no `schedule_runs` row (the job insert was rolled back with it). Then clear the failure → next `DueCheck` enqueues 1.
    - `TestMissingScheduleRunCollapsesOnTheJobKey`: enqueue the slot's job, `DELETE FROM schedule_runs` through a test helper (or a fresh scheduler whose entry has another name with the same `Job`) → `DueCheck` = `(0, nil)`, jobs still 1, the row now exists (the slot counted as handled; INFO `schedule slot duplicate`).
    - `TestLaneNotifiedOnlyAfterCommit`: take `ch := q.Notified(jobs.LaneDefault)` → `DueCheck` (success) → `ch` closed; with the upsert failure → a fresh `Notified` channel stays open (check with a `select` + 200 ms timeout).
    - If a helper is needed to delete `schedule_runs` rows, add `(*Store).DeleteScheduleRunsForTest(ctx)` to `internal/store/testhelpers_integration.go` (integration tag), next to `CountJobsForTest`.
  - [x] 7.2 `cmd/ask/main_integration_test.go`:
    - `setDatabaseEnv` clears `SCHEDULER_ENABLED`.
    - `TestRunServesUntilCancelled`: expected counts gain `"scheduler started": 1`, `"scheduler stopped": 1`, `"scheduler disabled": 0`; `scheduler started` has `schedules` 0 and comes after both `lane started` lines; **`scheduler stopped` comes before `workers stopped`** (line order).
    - New `TestRunWithSchedulerDisabled`: `SCHEDULER_ENABLED=false` → one `scheduler disabled` (`schedules` 0), no `scheduler started`/`scheduler stopped`, `workers stopped` still logged.
- [x] **Task 8 — docs and tracking**
  - [x] 8.1 `backend-go/README.md`: status sentence — "`internal/scheduler` has the typed Bangkok schedules and the minute due-check with catch-up (Story 4.4); `main.go` runs it (`SCHEDULER_ENABLED`) with no schedule registered yet — each arrives with its handler (housekeeping 4.5, ingest 5.3, brief/themes 7.x)". Layout: new row `internal/scheduler/  typed Asia/Bangkok schedules (DailyAt, Every, IntervalInWindow); in-memory due-check every minute; one transaction per due slot (job + schedule_runs); catch-up of the most recent missed slot; AI-gated schedules`; `cmd/ask/main.go` row gains "→ scheduler (load) … → scheduler loop … shutdown: stop the scheduler first". Config table: `SCHEDULER_ENABLED` row. Log table rows: `schedule loaded` (INFO; `schedule`, `job_kind`, `last_slot`, `next_slot`), `scheduler started` / `scheduler disabled` (INFO; `schedules`), `schedule slot enqueued` (INFO; `schedule`, `slot`, `job_kind`, `catch_up`), `schedule slot duplicate` (INFO; `schedule`, `slot`, `job_kind`), `schedule slot skipped` (DEBUG; `schedule`, `slot` — AI-gated schedule while AI is disabled), `schedule enqueue failed` (WARN; `schedule`, `slot`, `err` — retried at the next minute), `scheduler stopped` (INFO; —). Every quoted message and key must match the code exactly.
  - [x] 8.2 `backend-go/.env.example`: `# SCHEDULER_ENABLED=true` with a comment ("Run the in-process scheduler's minute loop: true or false, default true. false = no schedule fires; operate manually through POST /internal/tick (Story 4.6)."). `docs/debugging-guide-go.md` §1 environment table: the same row (`true` / `false` any letter case; Epic 4). No other guide change (Epic 4 chapter = Story 4.8).
  - [x] 8.3 `_bmad-output/implementation-artifacts/deferred-work-v2.md`: DW-3 — append "**Story 4.4:** resolved by D-324 (`clock.Settable`, goroutine-safe `Set`/`Advance`, used by the scheduler unit tests)." DW-76 — append "**Story 4.4:** the scheduler stops first and may finish one in-flight slot write (≤ 5 s `slotWriteTimeout`) before the workers stop claiming, so the bound becomes ≈ 35 s; the 30 s stop-timeout target should read ≥ 40 s (D-322)."
  - [x] 8.4 Final checks (as 4.3): `gofmt -l .` empty; `go vet ./...` and `go vet -tags integration ./...`; `golangci-lint run --build-tags integration` 0 issues; `sqlc diff` clean; `go test -race -count=1 ./...`; `make test-integration` twice in a row; `go mod tidy -diff` clean (no new dependency); `go mod verify`; the scheduler unit tests `-race -count=20` once.
  - [x] 8.5 Mutation checks (record in the Debug Log; restore after each): `slot.After(e.last)` → `!slot.Before(e.last)` → `TestNonDueMinutesMakeNoDBCall` / `TestRestartWithinTheSameSlotEnqueuesNothing` fail; enqueue every missed slot (loop `Next` from `last`) → `TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot` fails; drop the AI-gated branch → `TestAIGatedSlotPassesInMemoryWhenAIDisabled` fails; `UpsertScheduleRun` outside the transaction (own `WithTx`) → `TestSlotJobAndScheduleRunCommitTogether` fails; window `>= last` → `> last` (end exclusive) → `TestIntervalInWindow` 18:30 cases fail; weekday from `now.UTC()` instead of the Bangkok day → `TestIntervalInWindow` Mon 08:59 case fails; move `stopScheduler()` after `stopClaiming()` in `main` → the `cmd/ask` order assertion fails.
  - [x] 8.6 New decisions during dev → `decision-log-v2.md` after the last D-number. Story record; sprint status → `review`.

### Review Findings

Code review 2026-12-06 (Blind Hunter, Edge Case Hunter, Acceptance Auditor; triage D-334).

- [x] [Review][Patch] Slot-write bound is ≈ 15 s, not ≤ 5 s — COMMIT/ROLLBACK run on `WithTx`'s own detached 10 s ctx; comments and DW-76 corrected [backend-go/cmd/ask/main.go:246, backend-go/internal/scheduler/scheduler.go:212]
- [x] [Review][Patch] Keep a brute-force minute oracle for `MostRecentSlot`/`Next` (random windows, single weekdays, year end, foreign location) — `TestSlotsMatchMinuteOracle` [backend-go/internal/scheduler/schedule_test.go]
- [x] [Review][Patch] No test proved the slot write is detached from a stop and bounded (AC 5) — `TestSlotWriteIsDetachedAndBounded` [backend-go/internal/scheduler/scheduler_test.go]
- [x] [Review][Patch] No test for "rows of unregistered names are ignored" (AC 4) — row added to `TestRestartWithinTheSameSlotEnqueuesNothing` [backend-go/internal/scheduler/scheduler_test.go]
- [x] [Review][Defer] `/internal/tick` waits on the mutex without ctx; a tick in flight during shutdown can enqueue after the lanes stop [backend-go/internal/scheduler/scheduler.go:165] — deferred, DW-82 (Story 4.6)
- [x] [Review][Defer] Persisted `last_slot` from a redefined schedule or in the future; unconditional upsert under overlapping instances; builder spec not checked at `Register` [backend-go/internal/scheduler/scheduler.go:123] — deferred, DW-83 (4.5 / 5.3 / 7.x)
- [x] [Review][Defer] `cmd/ask` order test does not kill a `stopScheduler`/`stopClaiming` swap (code correct) [backend-go/cmd/ask/main_integration_test.go:346] — deferred, DW-84

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`cmd/ask/main.go`** (Story 4.3) — `serve`: `clock.System{}`, INFO `service configured`, migrate, `store.Open` + `defer db.Close()`, `bootCtx`, `jobs.NewQueue` + `q.Recover(bootCtx, db)` (boot fails on error), demo seed, services, `httpapi.Deps`, `NewServer`, `jobs.NewRegistry()` (empty), two runners (INFO `lane started` ×2), `net.Listen` + INFO `http server started`, `workCtx`/`stopClaiming` (`WithCancel(logx.NewContext(WithoutCancel(ctx), logger))`, stopped at once if a signal came during boot), runner goroutines under `workers` WaitGroup, notify both lanes, `httpapi.Serve` in a goroutine, then the shutdown sequence whose step `(1)` is a comment reserved for this story, `stopClaiming()`, `workers.Wait()`, INFO `workers stopped`, wait for HTTP. **Change:** build + `Load` the scheduler before `net.Listen`; start the loop after the lanes are notified; fill the `(1)` hook. **Preserve:** every existing line and the order asserted by `TestRunServesUntilCancelled`, `TestRunSeedsDemoData`, `TestRunRecoversRunningJobsAndStopsWorkers` (recovery before listen; `lane started` before `http server started`), the second-signal force quit, `defer db.Close()` last.
- **`internal/jobs/payloads.go`** (Story 4.1) — `SlotKey` (`slot:<RFC3339 UTC>`), `DateKey` (`date:<Bangkok YYYY-MM-DD>`), builders `IngestNews(slot)`, `DailyBrief(slot)`, `ClusterThemes(slot)`, `Housekeeping(slot)` (RunAt = slot UTC, payload `{"v":1,"slot":…}`, max attempts per kind). **Unchanged** — the scheduler only calls the builders. Overlapping FR-N01 slots collapse because both schedules use `IngestNews` with the same `SlotKey` (4.1 note).
- **`internal/jobs/queue.go`** — `(*Queue).Enqueue(ctx, tx, spec) (inserted bool, err error)`: duplicate kind + key → `(false, nil)` and **no** hook; insert → `tx.AfterCommit(Notify(lane) + DEBUG job enqueued)`. **Unchanged** — this hook is the scheduler's "notify after commit".
- **`internal/store/tx.go`** — `Tx` is sealed (`conn()` unexported): no type outside `store` can implement it, so the unit fake passes `nil` as the `store.Tx` to `fn` and its fake `Enqueue`/`UpsertScheduleRun` never touch it. `WithTx` begins on the caller's ctx, COMMIT/ROLLBACK on a detached 10 s ctx, hooks after COMMIT. **Unchanged.**
- **`internal/store/migrations/00007_create_jobs_and_schedule_runs.sql`** — `schedule_runs(schedule_name text PK, last_slot timestamptz NOT NULL, last_enqueued_at timestamptz NOT NULL)`; "a row exists only once a slot was enqueued". **Unchanged** (no migration in this story; `migrationCount` stays 7).
- **`internal/clock/clock.go`** — `Clock` interface, `System`, `Fixed` (value type, cannot move — DW-3), `Bangkok` (`time/tzdata` blank-imported; a test enforces the import). **Add** `Settable` only.
- **`internal/config/config.go`** — `parseBool(raw, def)` (case-insensitive `true`/`false`), `fields()` test-enforced, order rule (new variables last, D-271). **Add** one variable.
- **`internal/logx/logx.go`** — key constants (`KeySchedule = "schedule"` already exists). **Add** five keys.

### How a slot becomes a job after this story

```
 every minute (time.Ticker)            POST /internal/tick (Story 4.6)
        │                                        │
        └──────────────▶ DueCheck(ctx) ◀─────────┘   (mutex: one at a time)
                           now := clock.Now()
                           for each entry:
                             slot := When.MostRecentSlot(now)      ── memory only
                             slot <= last ?  → skip (no DB call)
                             AI-gated && AI off → last = slot, DEBUG (no DB call)
                             else one transaction (detached ctx, ≤ 5 s):
                               INSERT jobs … ON CONFLICT (kind, key) DO NOTHING
                               UPSERT schedule_runs (name, last_slot = slot)
                             COMMIT ─▶ post-commit hook ─▶ lane.Notify() ─▶ worker claims
                             ok → last = slot   │ error → WARN, last unchanged (next minute retries)
```

- **Why one transaction (outbox, D-014).** If the job committed without the `schedule_runs` row, a restart would see an old `last_slot` and try the slot again — harmless (the job key collapses it) but a wasted write. If the row committed without the job, the slot would be lost for good. Together, neither can happen.
- **Why `last_slot` in memory.** The minute loop must not touch Neon when nothing is due (no idle polling, D-037). With memory, 1 440 due-checks a day cost zero queries; only the ≈ 30–40 real slots a day write.
- **Why only the most recent missed slot.** After 5 h of sleep, ten 30-min ingest runs would fetch the same feeds ten times; one run gets everything still fresh. A brief/themes job is per day anyway (`date:` key) and the stale rule (7.1) bounds an old one.
- **Why a duplicate still writes `schedule_runs`.** At 10:00 on a weekday both the 30-min and the 2-h ingest schedules are due; the second insert is a no-op (same `slot:` key) but its own row must advance, or it would retry every minute.
- **What `catch_up: true` tells the owner.** At least one slot of that schedule was skipped since the last enqueue (host slept, process was down, DB was unreachable): "why did ingest run only once after the outage?" is answered in the log.
- **DB down while a slot is due.** Each minute the due entry tries one transaction, logs WARN, and keeps its `last`; the first success enqueues the then most recent slot. Bounded: one attempt per due schedule per minute, only while a slot is pending.

### Schedule semantics (one table for the dev and the owner)

| Type | Slots (Bangkok) | `MostRecentSlot(now)` | `Next(after)` |
|---|---|---|---|
| `DailyAt{07:00}` | 07:00 every day | today 07:00 if `now >= 07:00`, else yesterday 07:00 | today 07:00 if `after < 07:00`, else tomorrow 07:00 |
| `Every{2h}` | 00:00, 02:00, …, 22:00 every day | `midnight + floor((now − midnight)/2h)·2h` | that + 2 h (crosses midnight to 00:00) |
| `IntervalInWindow{30m, 09:00, 18:30, Mon–Fri}` | 09:00, 09:30, …, 18:30 on weekdays (end inclusive) | inside the window: the grid point `<= now`; after 18:30: 18:30; before 09:00 or on a non-trading day: the last slot of the previous trading day | the next grid point; after 18:30: next trading day 09:00 |

- **Inclusive / strict.** `MostRecentSlot` is inclusive (`now` exactly 09:00:00 → 09:00), so a due-check at the slot instant enqueues it; `Next` is strict (`Next(09:00)` = 09:30). Seconds and nanoseconds of `now` never matter.
- **"Every 2 h otherwise" (FR-N01) is `Every{2h}` running at all hours** — during market hours its slots coincide with window slots and collapse by key (architecture "Overlapping FR-N01 slots share kind + key"). A window-excluding `Every` would add code for one saved no-op transaction every 2 h, while the DB is awake anyway (D-314).
- **Bangkok vs UTC.** The weekday and the date are the **Bangkok** ones. Mon 08:00 BKK is Mon 01:00Z; Mon 06:00 BKK is **Sun 23:00Z** — a weekday from the UTC date would be wrong. `DailyAt 03:30` on 2026-06-22 is `2026-06-21T20:30:00Z`: its `date:` key is `2026-06-22` (the Bangkok date, `jobs.DateKey`). Bangkok has no DST since 1920, so every day is 24 h.

### Test instants (Mon 2026-06-22 is the contract-fixture day; 10:00 BKK = `2026-06-22T03:00:00Z`)

| Bangkok | UTC | Weekday (BKK) |
|---|---|---|
| Fri 2026-06-19 18:30 | 2026-06-19T11:30:00Z | Friday |
| Sat 2026-06-20 12:00 | 2026-06-20T05:00:00Z | Saturday |
| Mon 2026-06-22 00:00 | 2026-06-21T17:00:00Z | Monday (UTC date is Sunday) |
| Mon 2026-06-22 03:30 | 2026-06-21T20:30:00Z | Monday |
| Mon 2026-06-22 07:00 | 2026-06-22T00:00:00Z | Monday |
| Mon 2026-06-22 09:00 | 2026-06-22T02:00:00Z | Monday |
| Mon 2026-06-22 10:00 | 2026-06-22T03:00:00Z | Monday |
| Mon 2026-06-22 15:00 | 2026-06-22T08:00:00Z | Monday |
| Mon 2026-06-22 18:30 | 2026-06-22T11:30:00Z | Monday |
| Tue 2026-06-23 00:00 | 2026-06-22T17:00:00Z | Tuesday |

2026 DST change dates elsewhere (none in Bangkok): US 03-08 and 11-01, EU 03-29 and 10-25.

### Java / Spring comparison for the owner

- `@Scheduled(cron = "0 0,30 9-18 * * MON-FRI", zone = "Asia/Bangkok")` runs only while the JVM is up and **forgets** a missed run; there is no "most recent missed slot". This scheduler is closer to **Quartz with a JDBC JobStore**: `schedule_runs.last_slot` plays the role of the trigger's previous fire time in `QRTZ_TRIGGERS`, and our catch-up rule is Quartz's misfire policy **`MISFIRE_INSTRUCTION_FIRE_ONCE_NOW`** (fire once for all the misfires, then continue on schedule) — not `DO_NOTHING` (skip) and not "fire every missed run".
- The typed schedules replace cron strings: `IntervalInWindow` is one value instead of two cron expressions (`0 0,30 9-17 * * MON-FRI` + `0 30 18 * * MON-FRI`), and each type can answer `MostRecentSlot` — cron libraries only compute the next fire time. That is why there is no cron library (D-012; robfig/cron's last release is 2020).
- "One job per slot" is the `UNIQUE(kind, idempotency_key)` constraint, the same idea as ShedLock's lock row or Quartz's `@DisallowConcurrentExecution` — but enforced by the database, so it holds across restarts.
- `Scheduler.Run` ≈ a `ScheduledExecutorService.scheduleAtFixedRate(dueCheck, 0, 1, MINUTES)`; the `ctx` cancel at shutdown ≈ `shutdown()` + `awaitTermination` (the in-flight due-check completes). In Spring `SmartLifecycle` terms the scheduler has the highest phase: it stops before the workers (Story 4.3 note).
- `Settable` clock ≈ Spring's `Clock.fixed(...)` that you can re-fix, or `MutableClock` from threeten-extra.

### Architecture guardrails

- Layering: `scheduler` imports `jobs` (Spec, builders, `Enqueue` through the `Enqueuer` interface), `store` (`Tx`, `ScheduleRun` only), `clock`, `logx`. It never imports `service`, `httpapi`, `pipeline` or anything about news. `main` is the only caller of `scheduler.New`; Story 4.6 passes `*Scheduler` (or a 1-method interface over `DueCheck`) into `httpapi` — `httpapi` must not import `store`.
- SQL only in `queries/schedule_runs.sql`; never edit `internal/store/sqlc/` by hand; `make generate`.
- No `time.Now()` in `scheduler`/`store` production code: `now` comes from the injected clock, once per `DueCheck`. The `time.Ticker` measures a real duration (like the lane timer) — it never decides what is due.
- Goroutines: only `main` starts the loop goroutine and waits for it (`schedDone`); `Run` starts none. `ctx` is the first parameter and never stored in the struct.
- Shared state (`entries[].last`, `loaded`) under `mu`; every test runs under `-race`.
- Log once where handled: `DueCheck` logs per entry; `Run` and `main` do not log `DueCheck` errors again. Standard keys + the five new ones (D-325). No secrets, no payload bodies.
- No new dependency (no cron library, no `errgroup`).

### Testing standards

- stdlib `testing` + go-cmp; unit tests `t.Parallel()`, each with its own `fakeDB`, clock and scheduler; integration tests `//go:build integration`, `TEST_DATABASE_URL`, schema reset per test, no `t.Parallel()`, `make test-integration` (`-p 1`, D-099). Never mock the DB in integration tests; `countingStore` delegates to the real `*store.Store`.
- The unit `fakeDB` is the epic's "counting fake": every call counts as one DB access in production. It implements the transaction (staged → commit only if `fn` returns nil) so rollback is testable.
- The only real-time waits are `TestRunCatchesUpAtStartAndStopsOnCancel` (10 ms ticker; wait for a condition with a 5 s deadline — never a fixed sleep) and the 200 ms "stays open" check of `TestLaneNotifiedOnlyAfterCommit`.
- Integration tests use `clock.NewSettable` too (the queue's clock can stay `clock.System`; the scheduler's clock decides the slots). The job's `run_at` is the slot (from the builder), so assert it equals the slot instant.

### Previous story intelligence (Stories 4.1–4.3)

- Handed forward and applied: 4.3 "insert stop-the-scheduler at the `(1)` comment, before `stopClaiming()`; run the loop under its own ctx derived like `workCtx`" (Task 5.2); "register a schedule only together with its handler" (D-316); 4.1 "overlapping FR-N01 slots collapse because both are `ingest_news` with the same `SlotKey` (Story 4.4 relies on it)" (AC 2); 4.2 "DW-3 stays open for 4.4" (Task 1).
- Patterns to keep: detached bounded ctx for writes that may already have committed (D-298 → `slotWriteTimeout`); a new log key needs a decision (D-282, D-303 → D-325); sqlc may refuse ambiguous SQL — alias/cast and record it (D-286); `contextcheck` lint flags `context.Background()` outside `main`/tests — use `WithoutCancel` (D-289); every quoted log line/key in the README must match the code (review rule since 3.4); `make test-integration` twice in a row; mutation checks recorded in the Debug Log.
- `cmd/ask` tests assert boot-line **order** and counts (`countMessages`, line index); add the scheduler lines there instead of a new harness.

### Git intelligence

Last commits: `2293d86` (Epic 3 code), `54e4019` / `e3aabc4` (docs). Stories 4.1–4.3 are complete in the working tree but **not committed** (`internal/jobs/*`, `internal/store/jobs.go`, `queries/jobs.sql`, migration 00007, `sqlc/jobs.sql.go`, config/logx/main edits). Build on the working tree as it is; do not commit.

### Latest technical notes

- No new dependency. Go 1.27 (`go.mod`). `time.Ticker`: since Go 1.23 an unreferenced ticker is collected and `Stop` needs no drain; still `defer t.Stop()`. `time.Time.AddDate(0, 0, n)` normalises across month/year ends (2026-12-31 + 1 day = 2027-01-01). `time.Duration` division of two durations is an integer count (`now.Sub(d) / iv`), truncating toward zero — all operands here are non-negative.
- `time/tzdata` is already embedded by `clock`; `time.LoadLocation("America/New_York")` in the test works without system zoneinfo.
- PostgreSQL `INSERT … ON CONFLICT (schedule_name) DO UPDATE SET … = EXCLUDED.…` is atomic per row; `timestamptz` comes back from pgx as UTC-normalised `time.Time` — still call `.UTC()` when converting (`store.ScheduleRun`).

### Project Structure Notes

- New: `internal/scheduler/{schedule.go,schedule_test.go,scheduler.go,scheduler_test.go,scheduler_integration_test.go}`, `internal/store/{schedule_runs.go,schedule_runs_integration_test.go}`, `internal/store/queries/schedule_runs.sql`, `internal/store/sqlc/schedule_runs.sql.go` (generated).
- Modified: `cmd/ask/{main.go,main_integration_test.go}`, `internal/clock/{clock.go,clock_test.go}`, `internal/config/{config.go,config_test.go}`, `internal/logx/logx.go`, possibly `internal/store/testhelpers_integration.go` (one test helper), `backend-go/README.md`, `backend-go/.env.example`, `docs/debugging-guide-go.md` (§1 table only), `_bmad-output/implementation-artifacts/deferred-work-v2.md`.
- Matches the architecture source tree (`scheduler/schedule.go` "IntervalInWindow, Every, DailyAt; Next()", `scheduler/scheduler.go` "minute loop, in-memory last_slot, catch-up, Tick()"). Variance: the tick entry point is named `DueCheck` (it is not only for the tick: the loop calls it too) — D-317. Variance: unit tests use `clock.Settable` besides `clock.Fixed` (D-324). Variance: no production schedule is registered (D-316).

### Notes for later stories (do not implement here)

- **4.5 housekeeping:** register `Entry{Name: "housekeeping", When: DailyAt{03:30}, Job: jobs.Housekeeping}` **and** its handler in the same change; `schedule loaded` will then appear at boot and the first boot enqueues today's 03:30 slot (D-318).
- **4.6 tick/stats:** call `sched.DueCheck(r.Context())` → `enqueued`; decide the HTTP answer when `err != nil` (per-entry errors are already logged). `schedules.<name>.last_slot` can come from `ListScheduleRuns`; `last_success_at` from `jobs`. Pass the scheduler as a small interface (`DueCheck(ctx) (int, error)`) so `httpapi` does not import `store`.
- **5.3 ingest:** two entries (e.g. `ingest_news_market` = `IntervalInWindow{30m, 09:00, 18:30, Mon–Fri}`, `ingest_news_off_hours` = `Every{2h}`), both `jobs.IngestNews`; not registered when the source list is empty (D-083). Env-configurable cadence: parse into `TimeOfDay`/`time.Duration` in `config` and build with the `New*` constructors (they validate).
- **6.3a:** pass the real AI-enabled flag to `scheduler.New` instead of `false`.
- **7.1 / 7.2:** `daily_brief` / `cluster_themes` entries with `AIGated: true`, `DailyAt` from `DAILY_BRIEF_AT` / `THEMES_AT` (parse "HH:MM" in `config`).
- **4.8 guide:** "scheduler not firing" = `SCHEDULER_ENABLED`, `schedule loaded`'s `next_slot` (Bangkok vs UTC), `schedule enqueue failed`; "duplicate slot runs" = key mismatch (`slot:` vs `date:`).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.4 (and 4.3 shutdown, 4.5, 4.6 tick, 4.8 failure catalogue for scope; 5.3 and 7.1/7.2 for the schedules this mechanism will carry); FR Coverage Map rows FR-N01, FR-D04
- `_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md` → FR-N01 (every 30 min in market hours 09:00–18:00 Bangkok, ≥ every 2 h outside), FR-D04 (fixed configurable daily time, default 07:00 Bangkok)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Pipeline Architecture: diagram, "jobs table per kind" (schedules, keys, max attempts), "Scheduler [D-012]", "Graceful shutdown"; Data Architecture `schedule_runs`; Communication Patterns (keys, State: "scheduler `last_slot` cache"); source tree `scheduler/`; Architectural Boundaries ("`scheduler` knows schedules and `jobs.Enqueue`; nothing about news"); Requirements mapping FR-N01; dev setup `SCHEDULER_ENABLED=false`
- `_bmad-output/project-context-v2-go.md` → Goroutines and concurrency, Time (Bangkok only for slots), Job queue (graceful shutdown), Scheduler [D-012], Config and logging, Testing Rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-012, D-014, D-037, D-064, D-077, D-083, D-099, D-109, D-253, D-254, D-271, D-282, D-286, D-289, D-294, D-297, D-298, D-299, D-303, D-304, D-314…D-327
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-3, DW-76, DW-77, DW-78
- Previous stories: `v2-4-1-…` (keys, builders, `Enqueue`), `v2-4-2-…` (lane notify/timer), `v2-4-3-…` (shutdown hook, registry, Notes for Story 4.4)

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode)

### Debug Log References

- `gofmt -l .` → empty. `go build ./...` → ok. `go vet ./...` and `go vet -tags integration ./...` → ok. `golangci-lint run --build-tags integration` (v2.15.0) → `0 issues.` (one staticcheck QF1001 in the new `cmd/ask` order check fixed; two revive `context-as-argument` in test helpers fixed, D-331).
- `sqlc generate` + `sqlc diff` (v1.31.1) → clean; `go mod tidy -diff` → clean; `go mod verify` → `all modules verified`.
- `make test` (`go test -race ./...`) → all packages ok. `make test-integration` run 3× in a row → all packages ok each time. `go test -race -count=10 -tags integration -p 1 ./internal/scheduler/... ./cmd/ask/...` → ok (5.97 s, 7.02 s). `go test -race -count=20 ./internal/scheduler/` → ok.
- Mutation checks (each applied, the named test run, file restored; all **killed**): M1 `!slot.After(e.last)` → `slot.Before(e.last)` → `TestRestartWithinTheSameSlotEnqueuesNothing`, `TestNonDueMinutesMakeNoDBCall` fail; M2 enqueue every missed slot → `TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot` fails; M3 AI-gated branch never taken → `TestAIGatedSlotPassesInMemoryWhenAIDisabled` fails; M4 `UpsertScheduleRun` in its own `WithTx` → `TestSlotJobAndScheduleRunCommitTogether` (integration) fails; M5 window end exclusive in `Next` → `TestIntervalInWindow/Next/Mon_18:30…`, `…/Fri_18:30…` fail (the same flip in `MostRecentSlot` is an equivalent mutant, D-333); M6 weekday from `day.UTC()` → `TestIntervalInWindow/MostRecentSlot/Mon_08:59:59…`, `…/Sat_12:00…` fail; M7 stop the scheduler after `workers stopped` in `main` → `TestRunServesUntilCancelled` fails.
- Real binary against the compose dev database `ask` (`PORT=8765 SEED_DEMO_DATA=false LOG_LEVEL=debug`, binary built to the session scratchpad):
  - `SCHEDULER_ENABLED=true`: `lane started` ×2 → `http server started` → `scheduler started` (`schedules` 0); no `schedule loaded` / slot lines; SIGTERM → `scheduler stopped` → `workers stopped` → `server stopped`. Over 90 s the app's three pool backends in `pg_stat_activity` kept `state_change` = the boot instant (07:13:43) through 07:15:03, across the boot due-check and the 07:14:43 tick: **zero queries from the minute loop** (D-332; the `pg_stat_database` counter is dominated by the compose healthcheck — 48 vs a 43 baseline in 75 s).
  - `SCHEDULER_ENABLED=false`: `scheduler disabled` (`schedules` 0), `/ready` 200, SIGTERM → `workers stopped` (no `scheduler stopped`).
  - `SCHEDULER_ENABLED=yes`: exit 1, `config: SCHEDULER_ENABLED: must be true or false, got "yes"`.
  - `schedule_runs` and `jobs` in `ask` stayed at 0 rows: nothing created, nothing deleted.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous, 2026-12-06).
- `clock.Settable` (mutex-guarded `Now`/`Set`/`Advance`) closes DW-3; tests include a two-goroutine `-race` test.
- `internal/scheduler/schedule.go`: sealed `Schedule` with `DailyAt`, `Every`, `IntervalInWindow` exactly per the Dev Notes algorithm (Bangkok days, UTC results, end-inclusive window, Bangkok weekday); table tests cover every listed instant, DST-free Bangkok across 2026 US/EU change dates, location independence, the week-long invariant and validation (plus exact error texts).
- `internal/scheduler/scheduler.go`: `New`/`Register`/`Load`/`DueCheck`/`Run`/`Len` per AC 3–8; one transaction per due slot (job + `schedule_runs`), detached 5 s write ctx, catch-up of the most recent slot with `catch_up`, AI-gated in-memory skip, error isolation, mutex-serialised due-checks (held across the write on purpose, D-329); `Load` refuses a second call (D-328).
- Store: `queries/schedule_runs.sql` → generated `sqlc/schedule_runs.sql.go`; `store.ScheduleRun`, `ListScheduleRuns` (non-nil empty), `UpsertScheduleRun` in the caller's tx; test helper `DeleteScheduleRunsForTest`.
- Config `SCHEDULER_ENABLED` (default true, last in `fields()`); `main` builds + loads the scheduler before listening (no query: nothing registered, D-316), starts the loop after the workers, and stops it first at shutdown (D-322). Five new log keys (D-325).
- Docs: README (status, config, 8 log rows, layout), `.env.example`, debugging-guide §1 env row only; DW-3 closed, DW-76 updated, DW-81 added; decisions D-328…D-333.

### File List

- `backend-go/internal/clock/clock.go` (modified)
- `backend-go/internal/clock/clock_test.go` (modified)
- `backend-go/internal/store/queries/schedule_runs.sql` (new)
- `backend-go/internal/store/sqlc/schedule_runs.sql.go` (new, generated)
- `backend-go/internal/store/schedule_runs.go` (new)
- `backend-go/internal/store/schedule_runs_integration_test.go` (new)
- `backend-go/internal/store/testhelpers_integration.go` (modified: `DeleteScheduleRunsForTest`)
- `backend-go/internal/scheduler/schedule.go` (new)
- `backend-go/internal/scheduler/schedule_test.go` (new)
- `backend-go/internal/scheduler/scheduler.go` (new)
- `backend-go/internal/scheduler/scheduler_test.go` (new)
- `backend-go/internal/scheduler/scheduler_integration_test.go` (new)
- `backend-go/internal/logx/logx.go` (modified: five keys)
- `backend-go/internal/config/config.go` (modified)
- `backend-go/internal/config/config_test.go` (modified)
- `backend-go/cmd/ask/main.go` (modified)
- `backend-go/cmd/ask/main_integration_test.go` (modified)
- `backend-go/README.md` (modified)
- `backend-go/.env.example` (modified)
- `docs/debugging-guide-go.md` (modified: §1 environment table row)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified: D-328…D-333)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified: status → review)
- `_bmad-output/implementation-artifacts/v2-4-4-typed-bangkok-scheduler-with-catch-up-and-one-job-per-slot.md` (this record)
- Code review: `internal/scheduler/{scheduler.go,schedule_test.go,scheduler_test.go}`, `cmd/ask/main.go` (comment), `deferred-work-v2.md` (DW-76 note, DW-82…DW-84), `decision-log-v2.md` (D-334), `sprint-status-v2.yaml` (done)

### Change Log

- 2026-12-06: Story created (bmad-create-story, autonomous): status ready-for-dev; decisions D-314…D-327.
- 2026-12-06: Implemented (bmad-dev-story, autonomous): settable clock, typed Bangkok schedules, scheduler with in-memory due-check / one transaction per slot / catch-up / AI-gated skip, `schedule_runs` store, `SCHEDULER_ENABLED`, wiring and shutdown order in `main`; unit, integration and mutation checks; docs and tracking. Decisions D-328…D-333; DW-3 closed, DW-76 updated, DW-81 added. Status → review.
- 2026-12-06: Code review (bmad-code-review, autonomous): 4 patches (slot-write bound ≈ 15 s in comments + DW-76, minute-oracle schedule test, detached-write test, unregistered-row check), 3 deferred (DW-82…DW-84), 11 dismissed; D-334. Status → done.
