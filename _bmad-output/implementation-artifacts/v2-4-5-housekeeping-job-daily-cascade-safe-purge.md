---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.5: Housekeeping job — daily cascade-safe purge

Status: done

<!-- ASK v2 story. Sprint key: v2-4-5-housekeeping-job-daily-cascade-safe-purge (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want old data purged daily without breaking foreign keys,
so that the database stays far below Neon's 1 GB and archived themes disappear (FR-T04).

**Implements:** D-044, D-082 · **Requirements:** FR-T04 (purge), AR12, NFR-R01 (idempotent job) · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-335…D-344 · **Closes deferred items:** DW-49 (d) (no `theme_articles(news_id)` index, D-341), DW-83 (b) (WARN on a future `last_slot`, D-342) · **New deferred item:** DW-85 (D-338)

> **Read this first — four things the epic text does not say.**
> 1. **This is the first production schedule and the first production handler.** `main` registers both in the same change (D-316): `jobs.KindHousekeeping` → `pipeline.Housekeeping.Handle`, and the schedule `housekeeping` = `DailyAt 03:30` Bangkok → `jobs.Housekeeping`. Because a schedule without a `schedule_runs` row "never ran" (D-318), **the first boot after this story runs the purge at once** (today's or yesterday's 03:30 slot), and so does every fresh test database that boots `cmd/ask` with the scheduler on. Existing `cmd/ask` tests that assert `schedules 0` / `schedule loaded 0` change (Task 7).
> 2. **"Age" is a different column per table, and every cutoff comes from the Go clock** (D-336, D-337): themes by `superseded_at` / `last_article_at`, articles by `published_at`, jobs by `finished_at` **and** `status`. SQL `now()` is never used (same rule as the claim, D-274).
> 3. **Every foreign key the purge crosses already cascades** — verified in the migrations: `ai_analyses.news_id → news_items ON DELETE CASCADE` (00002), `theme_articles.theme_id → themes ON DELETE CASCADE` and `theme_articles.news_id → news_items ON DELETE CASCADE` (00004). Nothing else references `news_items`, `themes` or `jobs` (`sector_performance.top_article_id` has no FK, DW-50; `jobs` payloads carry ids without FKs). **No migration in this story**; a guard test pins exactly these three cascading FKs so a future FK that does not cascade fails CI instead of failing the 03:30 purge (D-343).
> 4. **`ai_calls` does not exist yet.** Its 90-day purge is Story 6.3a's (D-082). The code of this story must not mention `ai_calls` at all — no comment, no TODO, no empty count field. The hand-over lives only in this file ("Notes for later stories").

## Acceptance Criteria

1. **Store: three purge statements (D-335, D-336).** New `internal/store/queries/housekeeping.sql` with three `:execrows` queries, generated into `internal/store/sqlc/housekeeping.sql.go`, and `internal/store/housekeeping.go` with:
   - `(*Store).DeleteExpiredThemes(ctx, t Tx, supersededBefore, lastArticleBefore time.Time) (int64, error)` — `DELETE FROM themes WHERE superseded_at < $superseded_before OR last_article_at < $last_article_before` (the `theme_articles` rows go with them by cascade).
   - `(*Store).DeleteExpiredNews(ctx, t Tx, publishedBefore time.Time) (int64, error)` — `DELETE FROM news_items WHERE published_at < $published_before` (cascades remove `ai_analyses` and any remaining `theme_articles`).
   - `(*Store).DeleteFinishedJobs(ctx, t Tx, finishedBefore time.Time) (int64, error)` — `DELETE FROM jobs WHERE status IN ('succeeded', 'dead') AND finished_at < $finished_before`. A `queued` or `running` row is **never** deleted, whatever its `finished_at` (a dead job re-queued by hand keeps its old `finished_at`).
   Each runs inside the caller's transaction (`s.q.WithTx(t.conn())`), returns the number of rows deleted, and wraps errors as `store: delete expired themes: …` / `store: delete expired news: …` / `store: delete finished jobs: …`. Comparisons are strict (`<`): a row exactly at a cutoff stays.
2. **Service: one transaction, fixed order, Go-clock cutoffs (D-335, D-336, D-337).** New `internal/service/housekeeping.go`: consumer-defined `HousekeepingStore` (`WithTx` + the three methods), `type Housekeeping struct`, `NewHousekeeping(s HousekeepingStore, c clock.Clock) *Housekeeping`, and `(*Housekeeping).Purge(ctx) (domain.PurgeCounts, error)` which takes `now := clock.Now()` **once** and, inside **one** `store.WithTx`, deletes in this order: (1) themes with `supersededBefore = now − 7 d` and `lastArticleBefore = now − 7 d − 48 h` (archived = superseded, or newest article ≥ 48 h old, FR-T04 — the same `archiveAfter` the read path uses); (2) articles with `publishedBefore = now − 30 d`; (3) jobs with `finishedBefore = now − 14 d`. A day is a fixed 24 h. Any error rolls the whole transaction back, stops the remaining statements and is returned wrapped (`service: housekeeping: …`) with zero counts; counts are returned only after COMMIT. New `domain.PurgeCounts{Themes, News, Jobs int64}` in `internal/domain/types.go`.
3. **Handler (D-339).** New package `internal/pipeline`, file `housekeeping.go`: consumer-defined `Purger` interface (`Purge(ctx) (domain.PurgeCounts, error)`), `type Housekeeping struct`, `NewHousekeeping(p Purger) *Housekeeping`, `(*Housekeeping).Handle(ctx, job jobs.Job) jobs.Result` (a `jobs.Handler` as a method value). Success → one INFO `housekeeping purged` with `purged_themes`, `purged_news`, `purged_jobs` (new keys `logx.KeyPurgedThemes`, `KeyPurgedNews`, `KeyPurgedJobs`) through `logx.From(ctx)` (the job keys come from the lane) and `jobs.Done("purged")`. Any error → `jobs.Retry(err)` and no `housekeeping purged` line (the lane logs `job retry scheduled` / `job dead`). The handler does not read the payload (the purge is relative to `now`, not to the slot).
4. **Wiring in `main` (D-340).** In `serve`, before the runners start: `reg.Register(jobs.KindHousekeeping, pipeline.NewHousekeeping(service.NewHousekeeping(db, clk)).Handle)`; before `sched.Load`: `sched.Register(scheduler.Entry{Name: "housekeeping", When: <scheduler.NewDailyAt(scheduler.TimeOfDay{Hour: 3, Minute: 30})>, Job: jobs.Housekeeping})` (not AI-gated). Both errors fail the boot. The job is on the default lane, key `date:<Bangkok date of the slot>`, max attempts 3, timeout 2 min — all already defined by `jobs.Housekeeping` / `payloads.go` (Stories 4.1, 4.2); nothing in `internal/jobs` changes. The stale comments in `main.go` ("None exists yet: housekeeping (4.5)…", "Schedules: none yet — … housekeeping (4.5)…") are updated.
5. **Epic AC integration test (D-343).** `internal/service/housekeeping_integration_test.go` (tag `integration`, real PostgreSQL, real migrations): with old articles that have analyses and belong to themes, plus an active theme with recent articles (fixture in Dev Notes), `Purge` succeeds, returns `{Themes: 2, News: 2, Jobs: 2}`, the old rows (themes, articles, their analyses and links, finished jobs) are gone, and **the active theme and its constituents (articles, analyses, links) remain**, as do the queued/running jobs and the recently superseded theme (minus the link to the purged article). A second `Purge` returns zero counts (idempotent). A purge whose third statement fails leaves themes and articles untouched (one transaction).
6. **Cascade guard (D-343).** A store integration test reads `pg_constraint` and asserts the foreign keys that reference `news_items`, `themes` or `jobs` are exactly `ai_analyses_news_id_fkey`, `theme_articles_news_id_fkey`, `theme_articles_theme_id_fkey`, all with `ON DELETE CASCADE` (`confdeltype = 'c'`).
7. **Scheduler: future `last_slot` is visible (D-342, DW-83 b).** `(*Scheduler).Load` logs one WARN `schedule last_slot in future` (`schedule`, `last_slot`, `next_slot`) for an entry whose loaded `last_slot` is after `now`. Behaviour is unchanged (the schedule stays silent until a slot passes `last_slot`); only the log line is new.
8. **Tests.** Unit (`t.Parallel()`, `-race`): service order/cutoffs/rollback with a fake store; handler Done/Retry and the log line; the scheduler WARN. Integration: store predicate boundaries, the cascade guard, the AC test (5), and `cmd/ask` end-to-end — a fresh database boots, the `housekeeping` slot is enqueued and the job finishes `succeeded` with outcome `purged`. Full list: Tasks 2–7.
9. **Docs.** `backend-go/README.md`: status sentence, layout rows (`internal/pipeline/`, service/store housekeeping), two log rows (`housekeeping purged`, `schedule last_slot in future`). `deferred-work-v2.md`: DW-49 (d) and DW-83 (b) closed with pointers, DW-85 added. No env var, so `.env.example` and the debugging guide are untouched (the Epic 4 chapter is Story 4.8).
10. **Scope (D-344).** No `ai_calls` purge or mention in code (6.3a); no `daily_briefs`/market purge (not in the architecture's list); no retention env vars; no migration or index; no `/internal/tick`/`/internal/stats` (4.6); no `noop` (4.7); no Epic 4 guide chapter (4.8); no change to `internal/jobs`; no new dependency; no route change; nothing under `backend/` or `frontend/`; `docs/api.md` untouched.

## Tasks / Subtasks

- [x] **Task 1 — store: purge queries (AC 1; D-336)**
  - [x] 1.1 `internal/store/queries/housekeeping.sql`:
    ```sql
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
    ```
  - [x] 1.2 `make generate` → `internal/store/sqlc/housekeeping.sql.go`; `sqlc diff` clean. (Checked at create-story on a scratch copy: sqlc v1.31.1 accepts the three queries as written and generates `DeleteExpiredThemes(ctx, DeleteExpiredThemesParams{SupersededBefore, LastArticleBefore pgtype.Timestamptz})`, `DeleteExpiredNews(ctx, publishedBefore pgtype.Timestamptz)`, `DeleteFinishedJobs(ctx, finishedBefore pgtype.Timestamptz)`, each `(int64, error)` — no cast needed.)
  - [x] 1.3 `internal/store/housekeeping.go`: the three methods of AC 1, each `s.q.WithTx(t.conn()).<Query>(ctx, timestamptz(cutoff)…)`, wrapping as AC 1. No logging (log once where handled).

- [x] **Task 2 — store integration tests (AC 1, 6; D-343)** — `internal/store/housekeeping_integration_test.go` (tag `integration`, `migratedStore(t)`, `addArticle`, `insertTheme`/`testTheme`, `countRows`, `exec` for job rows; run each method inside `s.WithTx`):
  - [x] 2.1 `TestPurgeForeignKeysAllCascade` (AC 6): `SELECT conname, confdeltype FROM pg_constraint WHERE contype = 'f' AND confrelid IN ('news_items'::regclass, 'themes'::regclass, 'jobs'::regclass) ORDER BY conname` → exactly the three names of AC 6, each `'c'`.
  - [x] 2.2 `TestDeleteExpiredThemes`: with `frozenNow`, `supersededBefore = frozenNow − 7 d`, `lastArticleBefore = frozenNow − 9 d`: superseded 1 µs before the cutoff → deleted; superseded **exactly** at the cutoff → kept; not superseded, `last_article_at` 1 µs before `lastArticleBefore` → deleted; exactly at it → kept; active (not superseded, `last_article_at = frozenNow − 1 h`) → kept; returned count = 2; the deleted themes' `theme_articles` rows are gone and their articles are **not** deleted.
  - [x] 2.3 `TestDeleteExpiredNews`: published 1 µs before the cutoff (with a webhook analysis via `UpsertWebhookAnalysis` and a link in a kept theme) → deleted with its analysis and link, the theme kept; exactly at the cutoff → kept; count = 1.
  - [x] 2.4 `TestDeleteFinishedJobs`: rows inserted by SQL (all CHECKs satisfied: lane = `default` for `housekeeping`, `attempts <= max_attempts`, payload `'{"v":1}'`, explicit `run_at`, `sort_at`, `created_at`, `updated_at`): succeeded and dead finished 1 µs before the cutoff → deleted; succeeded exactly at it → kept; **queued with `finished_at` 20 d old** (manual re-queue) → kept; running (no `finished_at`) → kept; queued old `run_at` → kept; count = 2.
  - [x] 2.5 Use whole-second / microsecond-exact instants (timestamptz keeps µs; project-context "Time").

- [x] **Task 3 — domain + service (AC 2; D-335, D-336, D-337)**
  - [x] 3.1 `internal/domain/types.go`: `PurgeCounts struct { Themes, News, Jobs int64 }` — rows deleted by one purge (cascaded `ai_analyses`/`theme_articles` rows are not counted).
  - [x] 3.2 `internal/service/housekeeping.go`:
    ```go
    // HousekeepingStore is what Housekeeping needs from the database; *store.Store implements it.
    type HousekeepingStore interface {
        WithTx(ctx context.Context, fn func(tx store.Tx) error) error
        DeleteExpiredThemes(ctx context.Context, tx store.Tx, supersededBefore, lastArticleBefore time.Time) (int64, error)
        DeleteExpiredNews(ctx context.Context, tx store.Tx, publishedBefore time.Time) (int64, error)
        DeleteFinishedJobs(ctx context.Context, tx store.Tx, finishedBefore time.Time) (int64, error)
    }

    // Retention windows (architecture "Housekeeping", D-044). A day is 24 h.
    const (
        themeRetention = 7 * 24 * time.Hour  // after a theme is superseded or archived
        newsRetention  = 30 * 24 * time.Hour // by published_at
        jobRetention   = 14 * 24 * time.Hour // by finished_at, succeeded/dead only
    )
    ```
    `Purge`: `now := h.clock.Now()`; cutoffs as AC 2 (`now.Add(-themeRetention)`, `now.Add(-themeRetention - archiveAfter)` — reuse `archiveAfter` from `themes.go`, `now.Add(-newsRetention)`, `now.Add(-jobRetention)`); one `h.store.WithTx(ctx, func(tx store.Tx) error { … three calls in order, return on first error … })`; wrap `service: housekeeping: purge themes|news|jobs: %w` inside, and the `WithTx` error as returned (it already carries BEGIN/COMMIT context). On error return `domain.PurgeCounts{}`.
  - [x] 3.3 `internal/service/housekeeping_test.go` (unit, `t.Parallel()`), fake store recording calls like `fakeAttachStore` (`begin`, `themes`, `news`, `jobs`, `commit`/`rollback`; `fn(nil)` because `store.Tx` is sealed): failure modes first — (a) error from each of the three statements → `Purge` error wraps it (`errors.Is`), later statements not called, `rollback` recorded, counts zero; (b) `WithTx` failing before `fn` (BEGIN) → error, no statement called; then (c) success with `clock.Fixed{2026-06-22T03:00:00Z}`: call order `begin, themes, news, jobs, commit`, cutoffs exactly `2026-06-15T03:00:00Z` / `2026-06-13T03:00:00Z` / `2026-05-23T03:00:00Z` / `2026-06-08T03:00:00Z`, counts passed through.

- [x] **Task 4 — service integration test: the epic AC (AC 5; D-343)** — `internal/service/housekeeping_integration_test.go` (reuse `ingestDB(t)` for the schema reset + pool + raw `pgx.Conn` for setup SQL; `clock.Fixed{T: 2026-06-22T03:00:00Z}`):
  - [x] 4.1 Seed the fixture in Dev Notes "AC test fixture" (articles via SQL or `store.InsertNews` in a tx; analyses via `UpsertWebhookAnalysis`; themes via `store.InsertThemeForTest`; jobs via SQL).
  - [x] 4.2 `TestHousekeepingPurgeKeepsActiveThemes`: `Purge` → `{2, 2, 2}`; then assert by id: remaining `news_items` = {`new-1`, `new-2`, `edge-30d`}; remaining `ai_analyses` = the same three; remaining `themes` = {`t-active`, `t-superseded-recent`}; remaining `theme_articles` = {(`t-active`,`new-1`), (`t-active`,`new-2`), (`t-superseded-recent`,`new-1`)}; remaining jobs = the three kept rows. Second `Purge` → `{0, 0, 0}`.
  - [x] 4.3 `TestHousekeepingPurgeIsOneTransaction`: same fixture; a test wrapper `type failingJobs struct{ *store.Store }` whose `DeleteFinishedJobs` returns `errors.New("injected")` → `Purge` error matches it; `themes`, `theme_articles`, `news_items`, `ai_analyses`, `jobs` row counts are unchanged (the two earlier DELETEs rolled back).

- [x] **Task 5 — pipeline handler (AC 3; D-339)**
  - [x] 5.1 `internal/logx/logx.go`: after the scheduler keys, a comment line `// Housekeeping line only (D-339): rows deleted per table by one purge.` and `KeyPurgedThemes = "purged_themes"`, `KeyPurgedNews = "purged_news"`, `KeyPurgedJobs = "purged_jobs"`.
  - [x] 5.2 `internal/pipeline/housekeeping.go` — package doc: `// Package pipeline holds one job handler per kind (architecture "pipeline/"): each turns a claimed job into a service call and a jobs.Result.` Code:
    ```go
    // Purger is service.Housekeeping.Purge.
    type Purger interface {
        Purge(ctx context.Context) (domain.PurgeCounts, error)
    }

    const outcomePurged = "purged"

    type Housekeeping struct{ purger Purger }

    func NewHousekeeping(p Purger) *Housekeeping { return &Housekeeping{purger: p} }

    // Handle is the housekeeping jobs.Handler (pass h.Handle to the registry).
    // A failed purge rolled back as a whole, so a retry starts clean.
    func (h *Housekeeping) Handle(ctx context.Context, _ jobs.Job) jobs.Result {
        c, err := h.purger.Purge(ctx)
        if err != nil {
            return jobs.Retry(err)
        }
        logx.From(ctx).Info("housekeeping purged",
            logx.KeyPurgedThemes, c.Themes, logx.KeyPurgedNews, c.News, logx.KeyPurgedJobs, c.Jobs)
        return jobs.Done(outcomePurged)
    }
    ```
    Imports: `jobs`, `domain`, `logx` only (no `store`, no `service` — the interface is consumer-defined, D-077).
  - [x] 5.3 `internal/pipeline/housekeeping_test.go` (unit, `t.Parallel()`, fake `Purger`): error first — `Purge` error → `reflect.DeepEqual(got, jobs.Retry(wantErr))` (same error value; `Result` has unexported fields, so compare with `reflect.DeepEqual`, not `==`) and no `housekeeping purged` line; success → `reflect.DeepEqual(got, jobs.Done("purged"))` and exactly one INFO `housekeeping purged` with `purged_themes`/`purged_news`/`purged_jobs` = the fake's counts (capture with `logx.NewContext(ctx, logx.New(&buf, slog.LevelDebug))`, as `jobs/queue_test.go` does); the ctx the fake receives is the handler's ctx (deadline propagated).

- [x] **Task 6 — scheduler WARN on a future `last_slot` (AC 7; D-342)**
  - [x] 6.1 `internal/scheduler/scheduler.go` `Load`: after `e.last = last[e.Name]` and the INFO `schedule loaded` line, `if e.last.After(now) { logger.Warn("schedule last_slot in future", logx.KeySchedule, e.Name, logx.KeyLastSlot, e.last.Format(time.RFC3339), logx.KeyNextSlot, e.When.Next(now).Format(time.RFC3339)) }`. Comment the *why*: a clock that ran ahead, a restored DB or a hand-edited row silences the schedule until wall time passes `last_slot` (DW-83 b); the log makes it visible, the behaviour is unchanged.
  - [x] 6.2 `scheduler_test.go`: `TestLoadWarnsOnFutureLastSlot` — fake row `last_slot` = now + 1 day → one WARN with the three keys; a following `DueCheck` at `now` enqueues nothing (unchanged behaviour); a row in the past → no WARN.

- [x] **Task 7 — wiring in `main` and `cmd/ask` tests (AC 4, 8; D-340)**
  - [x] 7.1 `cmd/ask/main.go`: import `internal/pipeline`. Replace the registry comment with the handlers that exist now and those still to come ("housekeeping (Story 4.5); still to come: noop (4.7, dev only), ingest_news (5.3), analyze_article (6.4), daily_brief and cluster_themes (7.1, 7.2)"), then
    ```go
    reg := jobs.NewRegistry()
    housekeeping := pipeline.NewHousekeeping(service.NewHousekeeping(db, clk))
    if err := reg.Register(jobs.KindHousekeeping, housekeeping.Handle); err != nil {
        return err
    }
    ```
    and after `scheduler.New` (comment updated the same way; 03:30 is the architecture's quiet slot, its own short Neon wake, D-044):
    ```go
    housekeepingAt, err := scheduler.NewDailyAt(scheduler.TimeOfDay{Hour: 3, Minute: 30})
    if err != nil {
        return err
    }
    if err := sched.Register(scheduler.Entry{Name: "housekeeping", When: housekeepingAt, Job: jobs.Housekeeping}); err != nil {
        return err
    }
    ```
    Keep the value from the constructor (not a pointer — DW-81). The `sched.Load` comment "no query while nothing is registered" becomes "one query: the registered schedules' last slots". Update `serve`'s doc comment only if it lists components that changed. Nothing else in `serve` moves.
  - [x] 7.2 `cmd/ask/main_integration_test.go`:
    - `TestRunServesUntilCancelled`: `"schedule loaded": 1`; `scheduler started` has `schedules` **1** (comment: the housekeeping schedule, D-340). Do not assert job lines here (the purge may still be running at stop; the grace handles it).
    - `TestRunWithSchedulerDisabled`: `schedules` **1**; `"schedule loaded": 1` (Load still runs, D-321); after stop, `CountJobsForTest` = 0 (no loop → no slot enqueued).
    - New `TestRunSchedulesHousekeeping`: fresh DB, default env (scheduler on), start the server, poll `GetJob(ctx, 1)` with a 5 s deadline until `status == "succeeded"`; assert `kind == "housekeeping"`, `outcome == "purged"`, `idempotency_key` = `jobs.DateKey(slot)` where `slot` is the `DailyAt 03:30` `MostRecentSlot` computed just before **or** just after the boot (accept either, so a run across 03:30 Bangkok cannot flake), `ListScheduleRuns` has one `housekeeping` row with `last_slot` = that slot; logs: `schedule loaded` (`schedule` = `job_kind` = `housekeeping`, `last_slot` null), `schedule slot enqueued` (`job_kind` housekeeping), one INFO `housekeeping purged` with `purged_themes`/`purged_news`/`purged_jobs` = 0, and a `job finished` line with `outcome` `purged`.
    - `TestRunRecoversRunningJobsAndStopsWorkers`: unchanged assertions must still hold (the housekeeping job gets id 2 and succeeds; `job dead` stays 1). Fix only if it fails, and say why in the Debug Log.

- [x] **Task 8 — docs and tracking (AC 9)**
  - [x] 8.1 `backend-go/README.md`: status sentence — replace "with no schedule registered yet — each arrives with its handler (housekeeping 4.5, ingest 5.3, brief/themes 7.x)" by "with one schedule so far: `housekeeping`, daily at 03:30 Bangkok (Story 4.5) — it deletes, in one transaction, themes superseded or archived more than 7 days ago, articles published more than 30 days ago (with their analyses and theme links, by cascade) and jobs finished more than 14 days ago; the other schedules arrive with their handlers (ingest 5.3, brief/themes 7.x)". Layout: new row `internal/pipeline/  one job handler per kind: housekeeping.go (purge → Done("purged") / Retry)`; `internal/service/` row adds `housekeeping.go = retention cutoffs from the clock, the three deletes in one transaction`; `internal/store/` row adds `housekeeping.go (the three purge DELETEs inside the purge's Tx)`. Log rows: `housekeeping purged` | INFO | the daily purge committed (rows deleted per table; cascaded analyses/links not counted) | `job_id`, `job_kind`, `lane`, `attempt`, `purged_themes`, `purged_news`, `purged_jobs`; `schedule last_slot in future` | WARN | boot: a schedule's stored last slot is later than now (clock ran ahead, restored DB, hand-edited row) — it stays silent until wall time passes it | `schedule`, `last_slot`, `next_slot`. Every quoted message and key must match the code.
  - [x] 8.2 `deferred-work-v2.md`: create-story already annotated DW-49 (d) as closed by D-341 and added DW-85 (D-338). The dev appends to DW-83: "**(b) closed in Story 4.5 by D-342** (WARN `schedule last_slot in future` in `Load`); (a), (c), (d) stay with 5.3/7.1/7.2", and adds any new deferral found while implementing.
  - [x] 8.3 Debug Log: commands and results (gofmt, vet incl. `-tags integration`, golangci-lint with `--build-tags integration`, `sqlc diff`, `go mod tidy -diff`, `make test`, `make test-integration` twice in a row), mutation checks (Dev Notes list), and the real-binary check (Dev Notes).

### Review Findings

Code review 2026-12-06 (D-348): 3 layers (Blind Hunter, Edge Case Hunter, Acceptance Auditor) + reviewer checks. 0 decision-needed, 2 patch (applied), 1 defer, 15 dismissed.

- [x] [Review][Patch] README status sentence said the demo seed "is never purged", contradicting the `SEED_DEMO_DATA` row ("while the process restarts at least every 30 days") [backend-go/README.md:5]
- [x] [Review][Patch] README `housekeeping purged` row lacked "(+ `request_id` when enqueued by a request)" that `logContext` adds [backend-go/README.md:159]
- [x] [Review][Defer] Unbatched one-transaction purge under the 2-min timeout at a large backlog; kept themes' `article_count` not recomputed after the news cascade [backend-go/internal/service/housekeeping.go] — deferred as DW-87 (no volume yet; `article_count` owned by Story 7.2)

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`cmd/ask/main.go`** (Stories 4.3–4.4) — `serve`: … `jobs.NewRegistry()` with **no** registration and a comment listing future handlers; two runners with `reg.Handle`; `scheduler.New(db, q, clk, false)` with **no** `Register` and a comment listing future schedules; `sched.Load(bootCtx)` ("no query while nothing is registered"); listen; runners; notify; scheduler loop if `cfg.SchedulerEnabled`; shutdown (1) stop scheduler (2) stop claiming … **Change:** one `reg.Register`, one `sched.Register`, the comments. **Preserve:** boot order (recovery before listen, `lane started` before `http server started`, scheduler started after the runners, `scheduler stopped` before `workers stopped`), `defer db.Close()` last, `clk := clock.System{}` shared by queue, services and scheduler.
- **`internal/scheduler/scheduler.go`** (Story 4.4) — `Load` reads `ListScheduleRuns` once when ≥ 1 entry, sets `e.last`, logs INFO `schedule loaded` (`schedule`, `job_kind` = `e.Job(now).Kind`, `last_slot` or null, `next_slot`). **Add** the WARN only. `Register` refuses non-snake_case/duplicate names, nil/invalid `When`, nil `Job`, late registration — `"housekeeping"` passes.
- **`internal/jobs/payloads.go`** (Stories 4.1–4.2) — `KindHousekeeping = "housekeeping"`, lane default, `maxAttemptsHousekeeping = 3`, `timeoutHousekeeping = 2 * time.Minute`, `Housekeeping(slot)` = key `DateKey(slot)` (Bangkok date), payload `{"v":1,"slot":"<UTC>"}`, `RunAt = slot`. **Unchanged.**
- **`internal/jobs/registry.go`, `lane.go`, `result.go`** — `Registry.Register(kind, h)`; `Handler func(ctx, Job) Result`; the lane creates the handler ctx after the claim with the kind's timeout (`WithTimeout(WithoutCancel(logContext(parent, job)), 2 min)`), logs `job started` / `job finished` (`outcome`, `duration_ms`), turns a panic into `Retry`. `Done(outcome)` → `succeeded`, `finished_at = now`; `Retry(err)` → attempt +1, backoff (30 s base, 30 min cap), `dead` at `max_attempts` (3). **Unchanged.**
- **`internal/service/themes.go`** — `archiveAfter = 48 * time.Hour` and `archived(th, now)` = superseded or `last_article_at <= now − 48 h`. **Reuse** `archiveAfter` (same package) so the purge's "archived" is the read path's "archived".
- **`internal/store/migrations/00002`, `00004`, `00007`** — the three cascading FKs and the `jobs` columns (`status` CHECK `queued|running|succeeded|dead`, `finished_at` NULL, no `finished_at` index — D-262). **Unchanged.** `migrationCount` stays 7.
- **`internal/store/testhelpers_integration.go`** — `InsertThemeForTest`, `DropAppTablesForTest`, `CountJobsForTest`, … Probably no change; if a job-row writer is needed outside `store` (Task 4), prefer the raw `pgx.Conn` that `ingestDB` already returns (setup SQL in tests, D-160).

### How the purge runs after this story

```
03:30 Bangkok (20:30Z) — scheduler minute loop, in memory: slot due?
   └─ one tx: INSERT jobs (housekeeping, key date:<BKK date>) + UPSERT schedule_runs ─▶ COMMIT ─▶ notify default lane
default lane worker: claim (SKIP LOCKED) ─▶ ctx with 2 min timeout ─▶ pipeline.Housekeeping.Handle
   └─ service.Housekeeping.Purge: now := clock.Now()
        one tx (READ COMMITTED):
          DELETE themes   (superseded_at < now−7d OR last_article_at < now−9d)   → cascade theme_articles
          DELETE news     (published_at < now−30d)                               → cascade ai_analyses, theme_articles
          DELETE jobs     (status IN (succeeded, dead) AND finished_at < now−14d)
        COMMIT ─▶ counts
   ├─ ok    → INFO housekeeping purged {purged_themes, purged_news, purged_jobs} → Done("purged") → job succeeded
   └─ error → whole tx rolled back → Retry(err) → backoff → after 3 attempts: dead (ERROR job dead); tomorrow's slot runs anyway
```

- **Why this order.** Themes first: an archived theme's links go with the theme, so the article DELETE only meets links of themes that stay (a recently superseded theme can hold an old article). The order is not needed for FK correctness — every FK cascades — but it is the architecture's order and makes each count mean one thing.
- **Why one transaction.** A half-done purge cannot be observed; a retry starts from the same state; all three DELETEs are idempotent (a second run deletes nothing). A crash after COMMIT but before the result write → boot recovery re-queues the job (attempt +1, D-296) → the re-run deletes nothing and succeeds.
- **Concurrency.** The default lane has 1 worker, so ingest/brief/themes never run during the purge. The analysis lane can: an `analyze_article` for an article being deleted waits on the row lock, then fails its FK insert → `Retry` → next attempt finds the article gone → `Done(stale)` (D-064). Such articles are > 30 days old and already outside the analysis retention window, so this is theoretical. A webhook attach to an article being purged waits, then answers 404. No lock is held longer than the transaction (milliseconds at this scale).
- **Cost (Neon).** One short wake a day at 03:30, already in the architecture's compute budget ("03:30 housekeeping ≈ 6 min"). Storage after steady state: ≈ 3 000 articles (100/day × 30 d), ≤ ≈ 72 themes, ≈ 2 000 job rows — megabytes, far below 1 GB.

### Age column and predicate per table (D-336)

| Table | "Age" | Deleted when (strict `<`) | Kept for sure |
|---|---|---|---|
| `themes` | archived moment = `superseded_at`, or `last_article_at + 48 h` (FR-T04, `service.archived`) | `superseded_at < now − 7 d` **or** `last_article_at < now − 9 d` (= archived by age more than 7 d ago) | active themes (`superseded_at IS NULL AND last_article_at > now − 48 h`) — they can never match either side |
| `theme_articles` | — | by cascade, with its theme or its article | links of kept themes to kept articles |
| `news_items` | `published_at` (the column the feed, the freshness filter, the analysis stale rule and the themes window use; indexed) | `published_at < now − 30 d` | an active theme's constituents (themes cluster articles from the 48 h before the slot) |
| `ai_analyses` | — | by cascade, with its article | — |
| `jobs` | `finished_at`, **and** `status IN ('succeeded','dead')` | both | every `queued` / `running` row, whatever its timestamps (deferred and `interrupted` jobs are `queued`) |

- `published_at` vs `created_at` for articles: `created_at` is when *we* stored it. A manual webhook backfill of an article published 40 days ago is therefore deleted at the next 03:30 — consistent with "the feed shows recent news" and the storage goal; `GET /news/{id}` (no retention window, D-184) then answers 404 for it.
- `NULL` never matches: a not-superseded theme is judged only by `last_article_at`; a `succeeded`/`dead` row with a NULL `finished_at` (impossible via `FinishJob`/`RecoverRunningJobs`; only by hand) is never purged — safe direction.
- `NEWS_RETENTION_DAYS` (default 7, range 1–3650) still governs only what the feed returns (architecture). Above 30 it has no effect beyond 30 days, because the rows are gone — noted in DW-85, not changed here.

### The clock (D-337)

Cutoffs are computed in Go from the injected `clock.Clock` (`clock.System` in `main`), once per run, and passed as parameters — never SQL `now()`. Every timestamp the predicates compare against was written from the Go clock too (`finished_at`, `superseded_at` — D-262, D-274), so DB/host skew cannot shift a boundary, and tests pin exact cutoffs with `clock.Fixed`. The cutoffs use the run's `now`, not the slot: a catch-up run at 10:00 after downtime purges by 10:00, which is what retention means.

### Job rows and idempotency (D-338)

Deleting a finished job frees its `(kind, idempotency_key)`. That is safe only if nothing will produce the same key again. Producer by producer:

- **`date:` keys (housekeeping, daily_brief, cluster_themes) and `slot:` keys (ingest_news).** Only the scheduler produces them (minute loop and, from Story 4.6, `/internal/tick` — both through `DueCheck`), and only for `MostRecentSlot(now)` when it is after the in-memory `last_slot`. A key purged after 14 days belongs to a slot ≥ 14 days old, which `MostRecentSlot` can no longer return. `schedule_runs` is **not** purged (one row per schedule), so even a restart knows the last slot. Even a lost `schedule_runs` row only re-enqueues the current slot. In addition, Story 7.1's stale rule makes an old brief/themes slot `Done(stale)`.
- **`news:<id>:prompt:<v>` (analyze_article).** Produced (a) in the ingest transaction of a **new** article (a new UUID; a duplicate article creates nothing) and (b) by the D-064 boot backfill for articles with `published_at ≥ now − NEWS_RETENTION_DAYS` and **no analysis**. A purged analysis job finished > 14 d ago, and its article was normally published before that (the RSS ingest refuses items > 15 min in the future), so with `NEWS_RETENTION_DAYS ≤ 14` (default 7) the backfill cannot re-create the key. **Exceptions → DW-85:** (1) with `NEWS_RETENTION_DAYS > 14`, an article whose analysis job ended `dead` (or `stale`) more than 14 days ago and still has no analysis is re-enqueued at the next boot with AI enabled — up to 5 more paid attempts per such article, once per purge cycle; (2) the same for a webhook article dated in the future (the webhook does not apply the RSS freshness filter). Bounded and rare; the fix belongs to the backfill (Story 6.5/6.x: cap the backfill window at 14 days, or skip articles that already have a finished analysis job), not to the purge.
- **Running/queued rows are never deleted**, so an in-flight job can never lose its own key.

### AC test fixture (`now` = `2026-06-22T03:00:00Z`, Mon 10:00 Bangkok)

Cutoffs: themes superseded before `2026-06-15T03:00:00Z`, themes last article before `2026-06-13T03:00:00Z`, news published before `2026-05-23T03:00:00Z`, jobs finished before `2026-06-08T03:00:00Z`.

| Row | Values | After purge |
|---|---|---|
| article `old-1` | published `2026-05-22T03:00:00Z` (31 d), webhook analysis | deleted (+ analysis) |
| article `old-2` | published `2026-05-22T03:00:00Z`, webhook analysis | deleted (+ analysis) |
| article `edge-30d` | published **exactly** `2026-05-23T03:00:00Z`, webhook analysis | kept |
| article `new-1` | published `now − 2 h`, webhook analysis | kept |
| article `new-2` | published `now − 1 h`, webhook analysis | kept |
| theme `t-active` | not superseded, `last_article_at = now − 1 h`, links `new-1`, `new-2` | **kept with both links** |
| theme `t-superseded-old` | superseded `now − 8 d`, `last_article_at = now − 8 d`, link `old-1` | deleted (matches only the superseded rule) |
| theme `t-aged-out` | not superseded, `last_article_at = now − 10 d`, link `old-1` | deleted (matches only the age rule) |
| theme `t-superseded-recent` | superseded `now − 1 d`, `last_article_at = now − 2 h`, links `old-2`, `new-1` | kept; link to `old-2` removed by the article cascade |
| job A | `housekeeping`, `succeeded`, `finished_at = now − 15 d` | deleted |
| job B | `ingest_news`, `dead`, `finished_at = now − 15 d` | deleted |
| job C | `daily_brief`, `succeeded`, `finished_at = now − 13 d` | kept |
| job D | `ingest_news`, **`queued`**, `finished_at = now − 20 d` (re-queued by hand) | kept |
| job E | `analyze_article` (lane `analysis`), `running`, `finished_at` NULL, `created_at = now − 20 d` | kept |

Expected counts `{Themes: 2, News: 2, Jobs: 2}`. Exact-boundary rows for themes and jobs are in the store tests (Task 2), to keep this table readable. Theme `created_at` must be set (NOT NULL, no default); `run_date` any date. Each `idempotency_key` distinct.

### Java / Spring comparison for the owner

- The whole job ≈ a Spring `@Scheduled(cron = "0 30 3 * * *", zone = "Asia/Bangkok")` method annotated `@Transactional` that runs three JPQL bulk deletes (`DELETE FROM Theme t WHERE …`). Two differences: the schedule survives restarts and runs once per day even with two triggers (Quartz-JDBC-like, Story 4.4), and the deletes run as plain SQL in one `WithTx` (≈ `TransactionTemplate.execute`).
- **Cascades are the database's, not the ORM's.** JPA `cascade = REMOVE` / `orphanRemoval` only fire when entities are deleted one by one through the `EntityManager`; a JPQL bulk delete skips them and would hit an FK violation. Here `ON DELETE CASCADE` in the schema does the work, so one `DELETE FROM news_items WHERE …` also removes analyses and links, whatever code issues it. The guard test (AC 6) is the equivalent of a schema-validation test that fails the build when someone adds an FK without a delete rule.
- `jobs.Retry(err)` ≈ Spring Retry's `@Retryable(maxAttempts = 3, backoff = @Backoff(...))`, except the retry state lives in the `jobs` row, so it survives a restart.
- `domain.PurgeCounts` ≈ a small DTO / Java record returned by the service; the handler turns it into a log line, like a `JobExecutionListener` logging `StepExecution.getWriteCount()`.

### Architecture guardrails

- Layering (project-context "Layering"): `pipeline` → `service` → `store`; `pipeline` here imports only `jobs`, `domain`, `logx` (its `Purger` is consumer-defined, D-077). `service` imports `store` (for `store.Tx`), `clock`, `domain`. `store` never imports `jobs` (status literals in SQL with a comment, as `RecoverRunningJobs`). Only `service` opens the transaction.
- SQL only in `queries/housekeeping.sql`; never edit `internal/store/sqlc/`; `make generate`.
- No `time.Now()` in `service`/`store`/`pipeline`; `now` once per `Purge`.
- Log once where handled: the handler logs success; errors are logged by the lane (`job retry scheduled` / `job dead`), not by service or store.
- Levels: INFO for the purge line (one per job run), WARN for the scheduler line.
- No new dependency, no goroutine, no package-level variable (the retention windows are constants).

### Testing standards

- stdlib `testing` + go-cmp (or `reflect.DeepEqual` for `jobs.Result`); unit tests `t.Parallel()` with their own fakes; integration tests `//go:build integration`, `TEST_DATABASE_URL`, schema reset per test (`migratedStore` / `ingestDB` / `resetDatabase`), **no `t.Parallel()`**, run with `make test-integration` (`-p 1`, D-099). Never mock the DB in integration tests — the `failingJobs` wrapper embeds the real `*store.Store` and overrides one method only.
- Failure-mode tests first (project-context): service errors and rollback before the success case; handler `Retry` before `Done`.
- No fixed sleeps: the `cmd/ask` test polls the job row with a deadline (existing pattern in `TestRunRecoversRunningJobsAndStopsWorkers`).
- **Mutation checks to run and record** (apply, run the named test, restore): M1 `superseded_at <` → `<=` → `TestDeleteExpiredThemes` (exact-cutoff row); M2 drop `status IN (…)` from `DeleteFinishedJobs` → `TestDeleteFinishedJobs` / AC test (job D deleted); M3 `OR` → `AND` in `DeleteExpiredThemes` → `t-aged-out`/`t-superseded-old` kept; M4 `lastArticleBefore = now − 7 d` (drop `archiveAfter`) → unit cutoff test + store edge row; M5 `published_at` → `created_at` → AC test (old rows kept: `created_at` is the real insert time); M6 call the three deletes outside `WithTx` → `TestHousekeepingPurgeIsOneTransaction`; M7 `Retry` → `Permanent` in the handler → `TestHousekeepingHandle…`; M8 remove `sched.Register` in `main` → `TestRunSchedulesHousekeeping`; M9 remove the WARN → `TestLoadWarnsOnFutureLastSlot`.
- **Real-binary check (D-343):** run the binary against a **scratch** database — the compose `ask_test` (reset by every integration run anyway) or a database created for the check — **never the owner's `ask`**, because the purge deletes rows by age. Expect at boot: `schedule loaded` (housekeeping, `last_slot` null) → `scheduler started` (`schedules` 1) → `schedule slot enqueued` → `job started` → `housekeeping purged` → `job finished` (`purged`); a second boot within the same Bangkok day: `schedule loaded` with `last_slot` set and no new job. Record the lines in the Debug Log.

### Previous story intelligence (Stories 4.1–4.4)

- Handed forward and applied: 4.4 "register `Entry{Name: "housekeeping", When: DailyAt{03:30}, Job: jobs.Housekeeping}` **and** its handler in the same change; `schedule loaded` will then appear at boot and the first boot enqueues today's 03:30 slot (D-318)" (Task 7); 4.3 "register handlers in `main` before the runners start; an unregistered kind dies" (D-299); 4.1/4.2 "kind, lane, key builder, max attempts and timeout for housekeeping already exist" (no `jobs` change); DW-83 targets 4.5 for the future-`last_slot` WARN (Task 6); DW-49 (d) asks 4.5 to decide the `theme_articles(news_id)` index (D-341).
- Patterns to keep: sqlc may refuse or mistype SQL — cast/alias and record it (D-286); a new log key needs a decision (D-282, D-303, D-325 → D-339); `contextcheck` flags `context.Background()` outside `main`/tests — use `WithoutCancel` where a detached ctx is needed (none expected here); every quoted log line/key in the README must match the code (review rule since 3.4); `make test-integration` twice in a row; mutation checks recorded in the Debug Log; `cmd/ask` tests use `countMessages` and line indexes — extend them instead of a new harness.
- 4.4 review: the scheduler's slot write is ≈ 15 s worst case (D-334) — unchanged here; the housekeeping job runs on the lane, not in the scheduler, so it adds nothing to the scheduler's shutdown bound. A purge running at SIGTERM gets the 20 s grace; if cut, it rolls back and is re-queued `interrupted` (no attempt used, D-093).

### Git intelligence

Last commits: `2293d86` (Epic 3 code), `54e4019` / `e3aabc4` (docs). Stories 4.1–4.4 are complete in the working tree but **not committed** (`internal/jobs/*`, `internal/scheduler/*`, `internal/store/{jobs,schedule_runs}.go`, `queries/{jobs,schedule_runs}.sql`, migration 00007, generated sqlc files, config/clock/logx/main edits). Build on the working tree as it is; do not commit.

### Latest technical notes

- No new dependency. Go 1.27; pgx v5.13.0; sqlc v1.31.1 (`:execrows` → `(int64, error)` from `CommandTag.RowsAffected()`).
- PostgreSQL 18: `ON DELETE CASCADE` runs as part of the same statement (internal triggers), inside the same transaction — rolled back with it. `confdeltype` in `pg_constraint`: `a` no action, `r` restrict, `c` cascade, `n` set null, `d` set default.
- `DELETE … WHERE published_at < $1` uses `idx_news_items_published_at` (a DESC b-tree serves range scans in either direction). The cascade into `theme_articles` by `news_id` has no index (PK is `(theme_id, news_id)`) → a scan of that small table per deleted article (D-341).
- `slog` encodes `int64` values as JSON numbers; `logLines` in tests decodes them as `float64`.

### Project Structure Notes

- New: `internal/pipeline/{housekeeping.go,housekeeping_test.go}` (new package, as in the architecture source tree), `internal/service/{housekeeping.go,housekeeping_test.go,housekeeping_integration_test.go}`, `internal/store/{housekeeping.go,housekeeping_integration_test.go}`, `internal/store/queries/housekeeping.sql`, `internal/store/sqlc/housekeeping.sql.go` (generated).
- Modified: `cmd/ask/{main.go,main_integration_test.go}`, `internal/domain/types.go`, `internal/logx/logx.go`, `internal/scheduler/{scheduler.go,scheduler_test.go}`, `backend-go/README.md`, `_bmad-output/implementation-artifacts/deferred-work-v2.md`.
- Variances from the architecture source tree: the store purge test is `store/housekeeping_integration_test.go`, not a section of `store_integration_test.go`; the epic-AC test lives at service level (it exercises the transaction the service owns). The architecture's list "… then `ai_calls` older than 90 days" is Story 6.3a's (D-082).

### Notes for later stories (do not implement here)

- **6.3a (`ai_calls`):** add `DeleteOldAICalls(ctx, tx, createdBefore)` (`created_at < now − 90 d`, index on `created_at` exists by the architecture) as a **fourth** statement after the jobs DELETE in `Purge`'s transaction, a `PurgeCounts.AICalls` field, a `purged_ai_calls` key on the `housekeeping purged` line, extend the AC test and the README row. **Do not give `ai_calls.job_id` a foreign key to `jobs`** (or give it `ON DELETE SET NULL`): jobs are purged after 14 days, `ai_calls` are kept 90 days — a plain FK would make the jobs DELETE fail, and a cascading one would delete the cost ledger early. The cascade guard test (AC 6) lists FKs into `jobs` precisely so this choice is made consciously; update its expected set if an FK is added.
- **6.5 / 6.x (boot backfill, D-064):** see DW-85 — cap the backfill window at 14 days or skip articles that already have a finished `analyze_article` job, if `NEWS_RETENTION_DAYS > 14` is ever used.
- **4.6 stats:** `schedules.housekeeping.{last_slot,last_success_at}` now has a real row to show; `last_success_at` = the newest `succeeded` housekeeping job's `finished_at` (kept 14 days by this purge — enough for a daily job).
- **4.8 guide:** add the purge to the failure catalogue: "old rows not deleted" (job dead? `housekeeping purged` counts; which column defines age — table above), "FK violation in housekeeping" (a new FK without cascade; the guard test), and the SQL to preview a purge (`SELECT count(*) …` with the same predicates).
- **7.2 themes:** `superseded_at` must be written from the Go clock in the same transaction as the new set (DW-49 b); the purge relies on `superseded_at` and `last_article_at` being server-computed (DW-49 c).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.5 (and 4.4 for the scheduler, 4.6 stats, 4.8 guide; Story 6.3a for the `ai_calls` purge); Requirements AR12; FR Coverage FR-T04 (purge)
- `_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md` → FR-T04 (themes older than 48 h archived)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Data Architecture schema table (FK `ON DELETE CASCADE` on `ai_analyses`, `theme_articles`), "Housekeeping [D-044]", Neon compute budget (03:30 row), jobs table per kind (`housekeeping`: default lane, daily 03:30, `date:<Bangkok date>`, 3 attempts), Timeouts, `Done(outcome)` outcomes (`purged`), source tree (`queries/housekeeping.sql`, `service/housekeeping.go`, `pipeline/housekeeping.go`)
- `_bmad-output/project-context-v2-go.md` → Pipeline rules ("Housekeeping is one transaction, in this order…"), Data access, Job queue, Layering, Time, Config and logging, Testing Rules (required test: "the housekeeping purge with themes and analyses present succeeds and leaves active themes intact")
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-014, D-039, D-044, D-064, D-077, D-082, D-093, D-099, D-262, D-274, D-286, D-296, D-299, D-316, D-318, D-321, D-325, D-334, D-335…D-344
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-49, DW-50, DW-81, DW-83, DW-85
- Previous stories: `v2-4-1-…` (builders, keys, results), `v2-4-2-…` (timeouts, lane logs), `v2-4-3-…` (registry, shutdown), `v2-4-4-…` (scheduler, Notes for later stories)

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode)

### Debug Log References

All commands run from `backend-go/` on 2026-12-06 against the compose DB (localhost:55432).

- `gofmt -l .` → empty. `go build ./...` → ok. `go vet -tags integration ./...` → ok. `go mod tidy -diff` → no diff.
- `golangci-lint run --build-tags integration` (v2.15.0) → `0 issues.`
- `sqlc generate` (v1.31.1) produced `internal/store/sqlc/housekeeping.sql.go` exactly as the story predicted (`DeleteExpiredThemesParams{SupersededBefore, LastArticleBefore}`, `(int64, error)`); `sqlc diff` → clean (re-checked after the mutation runs).
- `make test` → 12 packages ok.
- `make test-integration` → the **first** of three runs failed in `cmd/ask`: `TestRunProtectsWebhooksWithToken: analysis delivery 1 = 404 {"detail":"News item not found"}`. Reproduced in a loop (1 failure in 6 runs). Cause: the test posts an article with a fixed `published_at` of `2026-06-21` (> 30 days before today), and the boot purge (D-340), running concurrently on the default lane, deleted it before the analysis webhook. That is the purge working as specified; the test data was wrong. Fix: publish the test article at now − 1 h (D-346). After the fix: 25 consecutive `cmd/ask` runs clean, then `make test-integration` **3 runs in a row, all 12 packages ok**.
- `TestRunRecoversRunningJobsAndStopsWorkers`: unchanged, passes (the housekeeping job is id 2 on the default lane and succeeds; `job dead` stays 1).
- **Mutation checks** (apply → run the named test → restore; `sqlc generate` around SQL mutations):
  - M1 `superseded_at <` → `<=` → KILLED (`TestDeleteExpiredThemes`)
  - M2 drop `status IN (…)` → KILLED (`TestDeleteFinishedJobs`, `TestHousekeepingPurgeKeepsActiveThemes`)
  - M3 `OR` → `AND` → KILLED (`TestDeleteExpiredThemes`, `TestHousekeepingPurgeKeepsActiveThemes`)
  - M4 `lastArticleBefore = now − 7 d` → KILLED (`TestPurgeOrderCutoffsAndCounts`; the store tests take cutoffs as parameters, D-347)
  - M5 `published_at` → `created_at` → KILLED (`TestHousekeepingPurgeKeepsActiveThemes`)
  - M6 each DELETE in its own `WithTx` (the store methods need a Tx, so "outside WithTx" cannot compile, D-347) → KILLED (`TestHousekeepingPurgeIsOneTransaction`)
  - M7 `Retry` → `Permanent` → KILLED (`TestHousekeepingHandleRetriesOnError`)
  - M8 remove `sched.Register` in `main` → KILLED (`TestRunSchedulesHousekeeping`, job 1 never appears)
  - M9 remove the WARN → KILLED (`TestLoadWarnsOnFutureLastSlot`)
- **Real-binary check** (built binary, scratch database `ask_hk_scratch` created for the check and dropped afterwards — never `ask`; `SEED_DEMO_DATA=true`, `MIGRATE_ON_START=true`, `PORT=8791`; before boot 1 a 40-day-old article with an analysis and a 60-day-old succeeded job were planted):
  - Boot 1: `demo data seeded` → `schedule loaded` (`schedule` housekeeping, `job_kind` housekeeping, `last_slot` null, `next_slot` 2026-12-06T20:30:00Z) → `scheduler started` (`schedules` 1) → `schedule slot enqueued` (`slot` 2026-12-05T20:30:00Z, `catch_up` false) → `job started` (job 2) → `housekeeping purged` (`purged_themes` 0, `purged_news` 1, `purged_jobs` 1) → `job finished` (`outcome` purged, `duration_ms` 2); SIGTERM → `scheduler stopped` → `workers stopped` → `server stopped`, exit 0.
  - Boot 2 (same Bangkok day): `schedule loaded` with `last_slot` 2026-12-05T20:30:00Z, no new job; SIGTERM exit 0.
  - After: `news_items` = news-001…news-005 (seed kept, planted article gone), 5 analyses, jobs = only job 2 (`date:2026-12-06`, succeeded/purged), `schedule_runs` = one housekeeping row.
  - Boot 3 after `UPDATE schedule_runs SET last_slot = '2026-12-07T20:30:00Z'`: WARN `schedule last_slot in future` (`last_slot` 2026-12-07T20:30:00Z, `next_slot` 2026-12-06T20:30:00Z), no job; exit 0.
- **Data-safety check (orchestrator request, D-345):** `store.SeedDemo` dates every row from the boot clock and runs before the scheduler, so the first-boot purge cannot delete the demo data. The owner's `ask` DB was inspected read-only (`SELECT count/min/max`): 6 articles published 2026-12-05T19:42Z…2026-12-06T01:00Z, 0 themes, 0 jobs → nothing would be purged. The binary was never run against `ask`.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous, 2026-12-06).
- Implemented the purge as specified: three `:execrows` DELETEs in `queries/housekeeping.sql` (store methods inside the caller's Tx), `service.Housekeeping.Purge` (one clock reading, one transaction, order themes → news → jobs, cutoffs now−7d / now−7d−48h / now−30d / now−14d, zero counts on any error), `domain.PurgeCounts`, new package `internal/pipeline` with the `Housekeeping.Handle` job handler (INFO `housekeeping purged` + `Done("purged")`, `Retry(err)` on error), three new log keys, and the scheduler WARN `schedule last_slot in future` (behaviour unchanged).
- `main` registers the handler before the runners and the `housekeeping` schedule (`DailyAt 03:30` Bangkok → `jobs.Housekeeping`) before `Load`; comments updated. Nothing in `internal/jobs` changed.
- Tests: store integration (cascade guard, three predicate-boundary tests), service unit (failure modes first, then order/cutoffs/counts), service integration (the epic AC fixture, idempotent second run, one-transaction proof with a real-store wrapper), handler unit, scheduler unit, `cmd/ask` end-to-end (`TestRunSchedulesHousekeeping`) and updated schedule counts in the two existing boot tests.
- One existing test changed beyond the story's list: `TestRunProtectsWebhooksWithToken` now dates its article relative to now (D-346) — the boot purge deleted its fixed-date article intermittently.
- Docs: README status sentence, `SEED_DEMO_DATA` row (why the seed is never purged), two log rows, layout rows. `deferred-work-v2.md`: DW-83 (b) closed, DW-86 added (Story 4.8 guide: "my article disappeared"). Decisions D-345…D-347. `.env.example` and the debugging guide untouched (no env var; Epic 4 chapter is 4.8).

### File List

New:
- `backend-go/internal/store/queries/housekeeping.sql`
- `backend-go/internal/store/sqlc/housekeeping.sql.go` (generated)
- `backend-go/internal/store/housekeeping.go`
- `backend-go/internal/store/housekeeping_integration_test.go`
- `backend-go/internal/service/housekeeping.go`
- `backend-go/internal/service/housekeeping_test.go`
- `backend-go/internal/service/housekeeping_integration_test.go`
- `backend-go/internal/pipeline/housekeeping.go`
- `backend-go/internal/pipeline/housekeeping_test.go`

Modified:
- `backend-go/cmd/ask/main.go`
- `backend-go/cmd/ask/main_integration_test.go`
- `backend-go/internal/domain/types.go`
- `backend-go/internal/logx/logx.go`
- `backend-go/internal/scheduler/scheduler.go`
- `backend-go/internal/scheduler/scheduler_test.go`
- `backend-go/README.md`
- `_bmad-output/implementation-artifacts/deferred-work-v2.md`
- `_bmad-output/planning-artifacts/decision-log-v2.md`
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml`
- `_bmad-output/implementation-artifacts/v2-4-5-housekeeping-job-daily-cascade-safe-purge.md`

### Change Log

- 2026-12-06: Story created (bmad-create-story, autonomous): status ready-for-dev; decisions D-335…D-344.
- 2026-12-06: Implemented (bmad-dev-story, autonomous): daily housekeeping purge (store/service/pipeline), wiring in `main`, scheduler future-`last_slot` WARN, tests and docs; fixed a fixed-date webhook test the boot purge made flaky (D-346); data-safety check of the demo seed (D-345); status review.
- 2026-12-06: Code review (bmad-code-review, autonomous): 2 README patches, DW-87 deferred, D-348; status done.
