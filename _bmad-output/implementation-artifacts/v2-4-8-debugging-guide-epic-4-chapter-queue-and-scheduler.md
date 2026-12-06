---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.8: Debugging guide — Epic 4 chapter (queue and scheduler)

Status: done

<!-- ASK v2 story. Sprint key: v2-4-8-debugging-guide-epic-4-chapter-queue-and-scheduler (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want a chapter that explains goroutines, lanes, leases and the job SQL,
so that I can answer "why didn't this job run?" alone.

**Implements:** D-031, D-051 · **Requirements:** AR26 · **Epic:** 4 (last story of the epic, no owner gate — D-113) · **Decisions made while creating this story:** D-381…D-392 · **Deferred items handled here:** DW-57, DW-84 (re-deferred), DW-86, DW-87 (a), DW-89, DW-90 (guide notes), DW-91 · **Also:** D-375 (shutdown lines in either order), ⏳ D-313 (still open — named where D-296 is explained)

> **Read this first — seven things the epic text does not say.**
> 1. **Documentation only** (D-387). No Go code, migration, query, env var or log line changes. Files: `docs/debugging-guide-go.md` (new chapter + cross-reference fixes), `backend-go/README.md` (walkthrough step 6 query text only), BMAD records. `git diff -- backend-go ':!backend-go/README.md'` must be identical before and after.
> 2. **Every command, log line, status, body, SQL result and goroutine dump in the chapter is pasted from a real run** (D-143/D-211/D-248 rule). Anything not run is marked **Not verified** in place. The real runs happen on the **scratch** database `ask_walkthrough` created by README walkthrough step 0 (and a second scratch `ask_guide48_test` for the integration-test example) — **never on `ask`, never on `ask_test`** (D-382, D-369 reasons: the first tick purges, the reproductions lock tables, and integration tests drop tables).
> 3. **The re-queue query is the epic's pinned text plus a guard** (D-383): `UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=$1 AND status='dead'`. The guide and README walkthrough step 6 use the same text (one canonical query, D-371's intent). Closes DW-91 (a).
> 4. **DW-84 (deterministic shutdown-order test) is re-deferred to Story 8.3** with a reason (D-384): it needs a `main` refactor, and this story changes no Go code.
> 5. **"Post-commit hook not firing" (DW-57) is reproduced three ways** (D-385): a hand-written row, a duplicate enqueue, and a rolled-back slot transaction (provoked with `LOCK TABLE schedule_runs`). The fourth cause (an earlier hook panics) is explained from the code and marked **Not verified**.
> 6. **SIGQUIT kills the process** (exit 2) with no shutdown sequence: a job running at that moment stays `running` and the next boot's recovery **counts an attempt** (D-296). The chapter must say so next to the SIGQUIT command, and offer Delve as the non-destructive alternative (D-386).
> 7. **`job_id` is a JSON number**, not a string: `jq 'select(.job_id == 5)'`. §2 of the guide currently shows `select(.job_id == "<id>")`, which never matches — fix it (D-388).

## Acceptance Criteria

1. **Concepts (epic AC 1).** Given the Epic 4 chapter in `docs/debugging-guide-go.md` §7 (after the Epic 3 chapter), when the owner reads it, then it explains, each with the real log lines that show it:
   - the **worker loop** with a diagram (take the notify channel → drain: [budget hook] → claim with `FOR UPDATE SKIP LOCKED` → run under the kind's timeout → `Finish` → repeat → `SELECT min(run_at)` → arm the timer or `lane idle` → park → `select` on notify / shutdown) and who wakes a lane (Enqueue's after-commit hook, the lane timer, `POST /internal/tick`, boot);
   - the **post-commit notify** and **why waking before COMMIT would strand jobs** (a woken worker cannot see the uncommitted row, finds nothing, reads no `min(run_at)`, parks; the COMMIT then wakes nobody → the job waits until some unrelated notify, a tick or a restart);
   - the **DB-armed timer** (earliest wins, at least now + 1 s, now + 30 s after a DB error, re-derived from the database after every drain — never kept only in memory; zero DB calls while idle);
   - **leases and boot recovery** (`locked_at`/`locked_by`; recovery of every `running` row before the port opens, counting one attempt — D-296, ⏳ D-313; shutdown's `interrupted` re-queue with no attempt — D-093) and the **graceful shutdown** order (scheduler → stop claiming → 20 s grace → `interrupted`; `workers stopped` and `server stopped` in **either** order — D-375);
   - the **scheduler** (Bangkok slots stored and logged in UTC, keys `slot:<RFC3339 UTC>` / `date:<Bangkok date>`, one transaction per slot, catch-up of the most recent missed slot only, `schedule_runs`, AI-gated slots, `SCHEDULER_ENABLED`);
   - Java comparisons to **Quartz JDBC JobStore**, **`TransactionSynchronization.afterCommit()`** and **a consumer thread blocked on a `Condition`** (content in Dev Notes).
2. **SQL section (epic AC 2).** Given the SQL section, when the owner needs it, then it has ready-to-run queries (run through the chapter's `qsql` helper, D-382) to: list queued/running/dead jobs by lane and kind; show one job's full row (`\x`) **and** its history in the logs by `job_id` (and by the `request_id` that enqueued it, when set); find the next `run_at` per lane; re-queue a dead job with the D-383 query (real `UPDATE 1` on a dead row and `UPDATE 0` on a non-dead row, plus "a hand UPDATE wakes no lane: tick"); list `schedule_runs` with the Bangkok conversion; count jobs by outcome over 24 h; plus the extra queries the catalogue needs (running jobs with lease age — DW-91 b; purge preview counts — DW-86/DW-87 a; keys of one kind — duplicate slots).
3. **Failure catalogue (epic AC 3).** Given the failure catalogue, when the owner hits a problem, then it covers, each as **symptom → diagnosis → fix**: a triage "why didn't this job run?"; job stuck `queued` (timer armed? `run_at` in the future? lane notified?); **post-commit hook not firing** (DW-57, D-385); job stuck `running` (lease, crash, `job finish failed`); a recovered job that lost an attempt or died at boot; duplicate slot runs (key mismatch, `schedule slot duplicate`); scheduler not firing (`SCHEDULER_ENABLED`, Bangkok vs UTC, `schedule last_slot in future`, AI-gated skip); `dead` jobs (`failed` vs `deferral_limit`, no handler registered, wrong lane); tick `idle` with `remaining > 0` (DW-89); tick 503/404/`max_seconds`; **my article disappeared** (DW-86); housekeeping dead or slow (DW-87 a); goroutine leak.
4. **Operator endpoints, one test, goroutine dumps (epic AC 3, second half).** The chapter shows how to use `POST /internal/tick` and `GET /internal/stats` (real bodies; meaning of `enqueued`/`processed`/`remaining`/`stopped_by`; `processed` overlaps across concurrent ticks — D-355; `oldest_queued_age_seconds` counts due jobs only — D-358; `last_success_at` is per job kind — DW-90; a real `stopped_by: max_seconds`), how to run **one queue integration test with `-run`** (anchored regex, `-tags integration`, `-count=1`, `-race`, `TEST_DATABASE_URL`, `-list` to find names) with a table "concept → the test that proves it", and how to take a **goroutine dump with SIGQUIT and with Delve** (D-386), including a breakpoint in a job handler (D-391).
5. **Deferred items.** DW-57 resolved by the catalogue entry; DW-84 annotated "re-deferred to Story 8.3 (D-384)"; DW-86, DW-87 (a), DW-89 resolved by catalogue entries; DW-90's two guide notes written (timings stay deferred, marked **Not verified**); DW-91 (a) resolved by D-383, (b) and (c) written; D-375 respected (no promised order between `workers stopped` and `server stopped`). Each resolved DW item is struck through with "Resolved in Story 4.8 by D-…" (house style, e.g. DW-29/DW-82).
6. **Cross-reference fixes elsewhere in the guide (D-388).** Header "How this guide was checked" names the Epic 4 run date; Contents gains the Epic 4 entry; §2 keys table gains the Epic 4 keys (`workers`, `next_run_at`, `slot`, `last_slot`, `next_slot`, `catch_up`, `schedules`, `purged_themes`, `purged_news`, `purged_jobs`) and the `job_id` example uses a number with "(no line has it yet)" removed; §5's "The job queue (Epic 4) will have its own recover wrapper" becomes present tense (`job handler panicked`, link); §6 goroutine-leak paragraph links the new dump section; Epic 2 "Transactions" last paragraph no longer says no code registers a hook (Enqueue does; link); Epic 3's two "(Epic 4)" future-tense remarks about `/internal/*` become present tense; the `<!-- Next chapter … -->` marker moves to Epic 5. Every internal anchor resolves (script check).
7. **Accuracy.** Every quoted log `msg`, key, level, status, body, env var, file path, function name and SQL object matches `backend-go/` (grep). Each pasted output comes from the run described in Dev Notes "Real runs"; the chapter's run note states the date, Go and Delve versions, the scratch DB, port 8765 vs the shown `localhost:8000`, `LOG_LEVEL=debug`, and that tokens were throwaway shell values. No 64-hex token appears anywhere in the guide or the story.
8. **Hygiene.** No Go code change; no `backend/`/`frontend/` change; `ask` row counts (`jobs`, `schedule_runs`, `news_items`) identical before and after the runs; `ask_walkthrough` and `ask_guide48_test` dropped at the end; no binary, `.env`, scratch file or Delve init script left in the repo; the compose database left running (never `down -v`); no server or Delve process left running.

## Tasks / Subtasks

- [x] **Task 0 — snapshots (AC 7, 8)**
  - [x] 0.1 `git diff -- backend-go ':!backend-go/README.md' | shasum` and `git status --short -- backend-go backend frontend | shasum` → record.
  - [x] 0.2 `docker compose exec -T db psql -U ask -d ask -At -c "SELECT (SELECT count(*) FROM jobs), (SELECT count(*) FROM schedule_runs), (SELECT count(*) FROM news_items)"` → record (proves `ask` untouched at the end).
- [x] **Task 1 — real runs (AC 1–4, 7)** — follow Dev Notes "Real runs" R0…R16 in order in **one** non-interactive bash process per run block (precedent D-379: the agent's shell does not persist; tokens are generated inside the process and never written to a file). Capture every output into the session scratchpad (outside the repo). If a real output differs from the "Expected" text below beyond ids/times/random delays, the **real output wins**: paste it, and record the difference as a decision (D-375 precedent).
- [x] **Task 2 — write the chapter (AC 1–4)** — structure exactly as Dev Notes "Chapter outline"; Java comparisons as Dev Notes; real outputs only; mark **Not verified** items in place.
- [x] **Task 3 — the rest of the guide and the README (AC 5, 6; D-383, D-388)**
  - [x] 3.1 Cross-reference fixes listed in AC 6.
  - [x] 3.2 README walkthrough step 6: replace the re-queue line with `wsql "UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=$RETRY AND status='dead'"` and the sentence before it ("re-queue with the documented `UPDATE`" → name the guard, link the guide's SQL section). Re-run walkthrough steps 0–6 with the new text (R15); if the step-6 output differs only in ids/times, keep the README's pasted run-2 output and say in the decision log that step 6 was re-verified on <date>; otherwise paste the new output.
- [x] **Task 4 — records (AC 5)** — decision rows from the next free D-number (dev phase), DW items struck/annotated as AC 5, sprint status → `review`. Engineering-journal entry is left to the orchestrator (precedent 3.4).
- [x] **Task 5 — checks (AC 6–8)**
  - [x] 5.1 Anchor check: every `](#…)` in the guide resolves to a heading's GitHub slug (script, 0 broken; precedent 3.4 "70 internal anchors").
  - [x] 5.2 Grep check: every backticked `msg` in the chapter's log tables and lines exists as a string literal in `backend-go/` (or in `net/http`/runtime output for `SIGQUIT: quit`); every function/file named exists.
  - [x] 5.3 `grep -E '[0-9a-f]{64}' docs/debugging-guide-go.md` → only `content_hash` values from Epic 3 (no token); same for the story file.
  - [x] 5.4 Task 0 snapshots compared (identical); `ask` counts identical; `docker compose exec -T db psql -U ask -l` lists neither scratch DB; `ps` shows no `ask`/`dlv` process from the run.
  - [x] 5.5 `gofmt -l .` empty and `go vet ./...` clean in `backend-go/` (sanity; no Go file changed).

### Review Findings

Code review 2026-12-06 (D-402): Blind Hunter, Edge Case Hunter, Acceptance Auditor + reviewer checks (all SQL in BEGIN … ROLLBACK on scratch `ask_review48`; spot re-runs R4, R5, R8, SIGQUIT, one `-run` test; 157 anchors, 0 broken; no token).

- [x] [Review][Patch] `qsql` snippet defaulted `ASKDB=ask` while the reproductions delete/lock/update — default now `ask_walkthrough` + check note [docs/debugging-guide-go.md "Start a server for this chapter"]
- [x] [Review][Patch] A tick on `ask` runs the housekeeping purge — said in "Looking" mode [docs/debugging-guide-go.md "Start a server for this chapter"]
- [x] [Review][Patch] Q4: `UPDATE 0` pasted; `attempts=0` reason corrected; `deferrals=0` for `deferral_limit` deaths (+ dead-job fix) [docs/debugging-guide-go.md "SQL for the queue", "A job is dead"]
- [x] [Review][Patch] Busy single `default` worker / newest-first analysis order missing from triage and stuck-queued (new case f) [docs/debugging-guide-go.md "Failure catalogue"]
- [x] [Review][Patch] Tick idle with remaining > 0 without any WARN (job became due after parking) [docs/debugging-guide-go.md "Tick says idle but remaining > 0"]
- [x] [Review][Patch] Recovered attempt can come from a failed result write after a clean-looking shutdown [docs/debugging-guide-go.md "A recovered job lost an attempt"]
- [x] [Review][Patch] Walkthrough variables left exported after clean-up — `unset` added [docs/debugging-guide-go.md "Clean up after the reproductions", backend-go/README.md step 10]
- [x] [Review][Patch] LOW wording/accuracy: hook signature; `job started` order; `lane timer armed` only on change; full clock skew; loop-on boot purge; `max_jobs` at least; tick bound + count; `job dead` no `err` for `deferral_limit`; claim-timeout stranded row (Not verified); recovered row already re-claimed; SQL output moments; jq-trimmed keys; Delve command-file session; headless server outside helpers; `max_seconds` restart + 404 curl; §1 `JOB_MAX_DEFERRALS` [docs/debugging-guide-go.md]
- [x] [Review][Defer] Catalogue entries without Symptom/Diagnosis/Fix labels; README `wsql -q` hides UPDATE counts; README layout boot wording; canonical Q4 and `deferrals` [DW-92] — deferred (Story 5.5 / 6.4)

## Dev Notes

### Chapter outline (D-381) — headings exactly at these levels

`### Epic 4 — Job queue and scheduler` (anchor `#epic-4--job-queue-and-scheduler`), placed after the Epic 3 chapter's "Clean up after a test", before the next-chapter marker (which becomes `<!-- Next chapter: Epic 5 — written in the last story of Epic 5 (D-031). -->`). Intro paragraph: what Epic 4 added (durable queue in PostgreSQL, two lanes, scheduler, housekeeping, operator endpoints, dev-only `noop`), when to open this chapter ("a job did not run / ran twice / is stuck / an article vanished"), the run note (AC 7), and a link to the README walkthrough (`../backend-go/README.md#queue-walkthrough-dev-only-story-47`) for the pattern demo — the chapter does **not** repeat the walkthrough's steps.

Then `####` sections, in this order (debugging path: what runs → how it moves → how to look → what breaks):

1. `#### What exists after Epic 4` — package/file table (new since Epic 3): `cmd/ask` (wiring, boot order, shutdown sequence), `internal/jobs` (`queue.go` Enqueue/Finish/Recover, `lane.go` workers/notifier/timer, `drain.go` tick idle detection, `result.go` + `backoff.go` result table and full jitter, `payloads.go` kinds/lanes/timeouts/keys, `registry.go`), `internal/scheduler` (`schedule.go` typed Bangkok schedules, `scheduler.go` due-check/loop), `internal/pipeline` (`housekeeping.go`, `noop.go` dev-only), `internal/service` (`tick.go`, `stats.go`, `housekeeping.go`), `internal/httpapi/internal.go`, `internal/store` (`jobs.go`, `schedule_runs.go`, `housekeeping.go`, `stats.go`; `queries/jobs.sql`, `schedule_runs.sql`, `housekeeping.sql`; migration `00007_create_jobs_and_schedule_runs.sql`), `internal/config` (the five Epic 4 variables — link §1 table). Plus a short "kinds" table from `payloads.go`: kind → lane → timeout → max attempts → key format (housekeeping 2 min/3/`date:`; noop 2 min/row-set/dev-only; the Epic 5–7 kinds listed as "registered later").
2. `#### Start a server for this chapter` — two modes: (a) your dev server (`make run`, `localhost:8000`, `ASKDB=ask`); (b) **reproductions** (everything that writes, locks, kills or purges): README walkthrough step 0 verbatim on `ask_walkthrough`, port 8765, plus `export WEBHOOK_TOKEN="$(openssl rand -hex 32)"` before `start` when the step needs the webhook. Define the SQL helper used by the whole chapter (D-382):
   ```bash
   ASKDB=ask   # your dev database; the reproductions below use ASKDB=ask_walkthrough
   qsql() { docker compose exec -T db psql -U ask -d "$ASKDB" -X -P pager=off "$@"; }
   ```
   (no `-q`, so `UPDATE n` counts show; `-v name=value` works with a here-document, not with `-c` — Epic 2 note). For Neon: the same SQL through `psql "$DATABASE_URL_DIRECT"` — **Not verified** (no Neon database exists until Epic 8).
3. `#### The worker loop` — the diagram (Dev Notes "Worker loop diagram"), the goroutines per lane (`<lane>-<n>` names, default 1, analysis `ANALYSIS_CONCURRENCY`), claim order per lane (default `run_at, id`; analysis `sort_at DESC, id`), per-kind timeout created **after** the claim, panic → `job handler panicked` + Retry, a row the queue cannot run → `job dead` without `job started`; real log lines of one job's life (R2); breakpoint targets (`jobs.(*Runner).runJob`, `jobs.(*Queue).Finish`, a handler such as `pipeline.HandleNoop`) with one real Delve stop (R11). Java comparison (consumer thread on a `Condition`, `ExecutorService` shutdown).
4. `#### Post-commit notify: why a lane wakes only after COMMIT` — the "strand" sequence as a small timeline (worker woken inside the transaction → claim sees nothing → `min(run_at)` NULL → `lane idle` → COMMIT → nobody wakes); `Enqueue` registers `tx.AfterCommit(Notify + DEBUG "job enqueued")` only when a row was inserted (a duplicate registers none, D-253); real line order `job enqueued` → `schedule slot enqueued` → `job started` (R2). Java: `TransactionSynchronization.afterCommit()`. The tests that prove it (`TestLaneRunsJobAfterCommit`, `TestLaneNeverRunsRolledBackJob`, `TestLaneNotifiedOnlyAfterCommit`).
5. `#### The DB-armed timer` — rules (earliest wins, ≥ now + 1 s, now + 30 s after `job claim failed`/`lane timer lookup failed`, cleared nowhere — a spurious wake just re-reads the DB), why the claim uses the Go clock and hand SQL uses the DB's `now()` (skew check from walkthrough step 0, D-274), real `lane timer armed` line next to the next-`run_at` SQL showing the same instant, and the attempt-2 `job started` with no request in between (R7). Java/Quartz comparison.
6. `#### Leases, boot recovery and shutdown` — `locked_at`/`locked_by` (`default-1` is reused by every process — DW-91 b: it cannot tell a live lease from a stale one); rule for a stale lease ("`running` while no server runs; or, with a server up, `running` for longer than the kind's timeout + 5 s"); boot recovery before `http server started` with `job recovered` / `job dead` (real, from R9), D-296 counts the lost run (⏳ D-313: if the owner reverts it, the attempt is not counted); graceful shutdown order and real lines (R14), `interrupted` (link walkthrough step 8), D-375 either-order sentence, `lane shutdown grace expired`. Java/Quartz comparison (`requestsRecovery`).
7. `#### The scheduler` — slots evaluated in `Asia/Bangkok`, stored/logged in UTC (housekeeping 03:30 Bangkok = `20:30:00Z` the previous UTC day), keys, `schedule loaded` (`last_slot` null = never ran → catch-up at the first due-check), the minute loop (`scheduler started`, one due-check at once then one per minute, non-due minutes make no DB call and log nothing), one transaction per due slot (job + `schedule_runs`), catch-up = most recent missed slot only (`catch_up: true`), `schedule slot duplicate`, AI-gated `schedule slot skipped` (DEBUG; none registered yet), `SCHEDULER_ENABLED=false` = tick only. Real lines from R1, R6, R14. Quartz comparison (misfire `FIRE_ONCE_NOW`).
8. `#### The log lines` — do not copy the README table: link `../backend-go/README.md#logs` and give a short Epic 4 table grouped by situation (boot, one job, retry/dead, timer, shutdown, scheduler, operator) with level and keys; note `job enqueued`, `lane timer armed`, `lane idle`, `schedule slot skipped` are **DEBUG** (run with `LOG_LEVEL=debug` when debugging the queue); `attempt` in logs = run number (`attempts + 1`), except `job recovered`/recovery `job dead` where it is the attempt lost.
9. `#### Following one job` — `jq -c 'select(.job_id == 5)'` (number!), a tsv timeline of one job (time, level, msg, attempt, outcome, err), all jobs that died, and job → request: when `jobs.request_id` is set (a job enqueued by a request — e.g. a tick's due-check), `jq -c --arg r <id> 'select(.request_id == $r)'` shows the request that created it. Real output (R3).
10. `#### Operator endpoints: /internal/tick and /internal/stats` — raw curl for both (shown with `localhost:8000`, `--max-time 270` on tick), real bodies, field meanings (AC 4), `stopped_by` values (`idle`, `max_jobs`, `max_seconds`) with the real `max_seconds` body (R13), 404 when `INTERNAL_TOKEN` is unset (boot line), 503 `tick refused: shutting down` (R13b if captured, else from code + **Not verified**), and a `jq` one-liner over stats. Link `../docs/api.md#operator-endpoints-internal` (check the real slug).
11. `#### SQL for the queue` — the queries of AC 2 (Dev Notes "SQL to run"), each with its real output from R5–R12.
12. `#### Running one queue integration test` — commands and real output (R12), the concept → test table (Dev Notes), `dlv test` form.
13. `#### Goroutine dumps: SIGQUIT and Delve` — Dev Notes "Goroutine dumps"; the inventory table from the real dump; leak check method.
14. `#### Failure catalogue` — opens with `##### Triage: why didn't this job run?` (a numbered checklist: is the row there? status? `run_at` vs now? lane woken? worker alive? handler registered? → each step names the SQL/log query); then one `#####` per item of AC 3 (Dev Notes "Failure catalogue").
15. `#### Clean up after the reproductions` — stop the server, `docker compose exec -T db dropdb -U ask --force ask_walkthrough` (DW-91 c: `--force` or stop an old server first, else "being accessed by other users"), `rm -r "$WT"`.

### Worker loop diagram (from `internal/jobs/lane.go`, render as a code block)

```
work(ctx, abort, "default-1")                                     one goroutine per worker
  ┌─▶ ch := q.Notified(lane)          take the channel BEFORE looking for work (no lost wake-up)
  │   drain:
  │     while ctx alive:
  │       [Budget.Reserve]             analysis lane only, Epic 6 (nil today)
  │       ClaimJob  UPDATE jobs SET status='running', locked_at, locked_by
  │                 WHERE id = (SELECT … WHERE status='queued' AND lane=$1 AND run_at <= $now
  │                             ORDER BY … LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING *
  │          error → WARN "job claim failed", arm timer now+30 s, stop draining
  │          none  → leave the loop
  │       runJob: JobFromRow → timeout per kind → INFO "job started" → handler (panic → Retry)
  │               → Queue.Finish (result table) → INFO "job finished"
  │     NextJobRunAt  SELECT min(run_at) … WHERE status='queued' AND lane=$1
  │          a time → DEBUG "lane timer armed" (earliest wins, ≥ now+1 s)   NULL → DEBUG "lane idle"
  │   park(ch)                         counted for /internal/tick's idle detection
  │   select { <-ctx.Done(): return    ← shutdown: stop claiming
  └── <-ch }                           ← zero DB calls while waiting here
Who closes ch (Notify, a broadcast to every worker of the lane):
  Enqueue's AfterCommit hook · the lane timer (time.AfterFunc) · POST /internal/tick (NotifyAll) · boot (main)
```

### Java / Spring comparisons (write these, adapted, in the sections named)

- **Worker loop ≈ a consumer thread on a `Condition`:** `lock.lock(); try { while (!hasDueJob()) cond.awaitNanos(nanosUntilNextRunAt); } finally { lock.unlock(); }`. `Notify` closing the channel ≈ `cond.signalAll()`; taking the channel before draining ≈ checking the predicate while holding the lock, so a signal between "found nothing" and "wait" is not lost. Differences: `select` waits on notify, timer **and** shutdown at once; the predicate lives in PostgreSQL, so the "lock" is the row lock of `FOR UPDATE SKIP LOCKED`, not a JVM monitor.
- **Post-commit notify ≈ `TransactionSynchronization.afterCommit()`** (registered via `TransactionSynchronizationManager.registerSynchronization`): runs only after a successful COMMIT, never on rollback. Waking in `beforeCommit()` or inside the `@Transactional` method is the strand bug (the consumer reads before the row is visible under READ COMMITTED).
- **DB-armed timer and claim vs Quartz JDBC JobStore:** Quartz's scheduler thread acquires the next triggers from `QRTZ_TRIGGERS`, serialised across nodes by a row lock on `QRTZ_LOCKS` (`SELECT … FOR UPDATE`), then sleeps until the next fire time — and wakes every `idleWaitTime` (30 s default) even when nothing is scheduled. Here: `SKIP LOCKED` lets workers claim **different** rows concurrently instead of queueing on one lock row, and an idle lane makes **zero** DB calls (Neon free tier, D-037). Boot recovery ≈ Quartz `requestsRecovery` / `QRTZ_FIRED_TRIGGERS` recovery at start-up; catch-up of the most recent missed slot ≈ `MISFIRE_INSTRUCTION_FIRE_ONCE_NOW`; `schedule_runs` ≈ the trigger's `PREV_FIRE_TIME`.
- **Shutdown ≈ `ExecutorService.shutdown()` → `awaitTermination(20 s)` → `shutdownNow()`**, with a cancelled `ctx` as Go's cooperative `Thread.interrupt()`; `Scheduler.Stop()` ≈ `shutdown()` rejecting later submissions (`RejectedExecutionException` → 503 on a tick).
- **SIGQUIT ≈ `jstack` that also kills the JVM**; Delve `goroutines` ≈ IntelliJ's Threads view / a thread dump without stopping the process.

### Real runs (Task 1) — what to run and capture

Environment: `backend-go/`, compose `postgres:18` on 55432, Go 1.27.4, Delve 1.27.2 (`$(go env GOPATH)/bin/dlv`). Everything below is a **scratch** run; paste real output; ids/times will differ from these expectations.

- **R0 — setup.** README walkthrough step 0 **verbatim** (scratch DB `ask_walkthrough`, `$WT`, built binary, `PORT=8765 LOG_LEVEL=debug MIGRATE_ON_START=true SEED_DEMO_DATA=true SCHEDULER_ENABLED=false`, `INTERNAL_TOKEN` from `openssl rand -hex 32`), **but before `start`** also `export WEBHOOK_TOKEN="$(openssl rand -hex 32)"` (needed by R2's old article) and define the chapter's helpers `ASKDB=ask_walkthrough` + `qsql` (outline item 2). Clock-skew line as step 0 prints it.
- **R1 — boot lines.** `jq -c . "$WT/ask.log"`: `service configured`, `migrations applied` (`applied` 7, `db_version` 7), `demo data seeded`, `lane started` ×2 (`workers` 1 and 2), `schedule loaded` (`schedule` housekeeping, `job_kind` housekeeping, `last_slot` null, `next_slot` …`T20:30:00Z`), `internal`/`webhook routes disabled` lines absent (both tokens set), `http server started`, `scheduler disabled` (`schedules` 1), `lane idle` (DEBUG) ×3 (one per worker start drain).
- **R2 — one job's life + DW-86.** Before the first tick: `POST /webhooks/news-ingest` an article with `published_at` = now − 40 days (`date -u -v-40d +%Y-%m-%dT%H:%M:%SZ` on macOS), URL under `https://example.test/dbg48/`, `X-Request-ID: dbg48-old`; `GET /news/<id>` → 200. Then `tick` with `-H 'X-Request-ID: dbg48-tick-1'` (raw curl, not the helper, so the request id is known) → expected `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}`. Capture the full JSON lines (`jq -c 'select(.request_id == "dbg48-tick-1" or .job_id == 1)'`): `job enqueued` (DEBUG, `job_id` 1, `request_id` dbg48-tick-1 — verify it is present), `schedule slot enqueued` (`slot`, `catch_up` false), `job started`, `housekeeping purged` (`purged_news` 1 — the old article), `job finished` (`purged`, `duration_ms`), the tick's `http request`. Then `GET /news/<id>` → 404 `{"detail":"News not found"}`. Also `SELECT request_id FROM jobs WHERE id = 1` (expect `dbg48-tick-1`, from `logx.RequestID`).
- **R3 — following one job.** On the R2 log: `jq -c 'select(.job_id == 1)'`; the tsv timeline; and show that `select(.job_id == "1")` returns nothing (one line of proof for D-388).
- **R4 — hook not firing (a): a hand-written row.** `noop handrow '{"v":1,"mode":"done"}' 3` (walkthrough helper); wait 5 s; `stats` → `default.queued` 1, `oldest_due_s` ≥ 5; logs since the INSERT: **no** `job enqueued`, no `job started`; Q1/Q3 SQL show it `queued` and due. Then `tick` → `processed` 1, runs.
- **R5 — hook not firing (c): a rolled-back slot transaction.** `stopsrv TERM`; `qsql -c "DELETE FROM jobs WHERE kind='housekeeping'"`, `qsql -c "DELETE FROM schedule_runs"`; `start` (→ `schedule loaded` `last_slot` null). In the background: `qsql -c "BEGIN; LOCK TABLE schedule_runs IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(10); COMMIT;" &`; `sleep 1`; `tick` → expected 200 `{"enqueued":0,…}` after ≈ 5 s, WARN `schedule enqueue failed` (`schedule`, `slot`, `err` — paste the real text, expected a context-deadline/statement-cancel error after `slotWriteTimeout` 5 s); `qsql -c "SELECT count(*) FROM jobs WHERE kind='housekeeping'"` → 0 (rolled back: the INSERT went with it), no `job enqueued`. After the lock ends: `tick` → `enqueued` 1 (retried, as "last unchanged" promises). Also capture `pg_stat_activity` during the wait (blocked `UpsertScheduleRun`, `wait_event` Lock) — optional but useful for the catalogue.
- **R6 — hook not firing (b) / duplicate slot.** `stopsrv TERM; qsql -c "DELETE FROM schedule_runs"; start; tick` → `schedule slot duplicate` (INFO, no `job enqueued`), body `{"enqueued":0,"processed":0,…}`; `schedule_runs` row back (Q5). Q9 shows one housekeeping row per `date:` key.
- **R7 — DB-armed timer.** `noop timer '{"v":1,"mode":"retry"}' 3`; `tick`; immediately Q3 (next `run_at` per lane) and the `lane timer armed` line (`next_run_at` equal to Q3's `next_run_at` to the microsecond, or note the rounding); wait past it with no request; `job started` attempt 2 (`jq` shows no `http request` between the tick and it). Leave the job to finish its retries (it ends `dead` at attempt 3 — used by R10).
- **R8 — DW-89: tick `idle` with `remaining > 0`.** `noop locked '{"v":1,"mode":"done"}' 3`, then in the background `qsql -c "BEGIN; LOCK TABLE jobs IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(7); COMMIT;" &`, `sleep 0.5`, `tick`. Expected (paste what really happens): WARN `job claim failed` per woken worker (default **and** analysis lanes — the tick notifies both), `lane timer armed` ≈ now + 30 s, tick answers after the lock ends `{"enqueued":0,"processed":0,"remaining":1,"stopped_by":"idle"}`; ≈ 30 s after the failure the timer fires and the job runs (`job started` with no request). If the count also times out (lock > ≈ 10 s) the tick is a 500 `tick failed` — keep the sleep below that; record the timing used.
- **R9 — stale lease, SIGQUIT and boot recovery.** `noop quit '{"v":1,"mode":"done","sleep_ms":30000}' 3`; `tick 3`; Q7 (running with lease age: `default-1`, a few seconds); `kill -QUIT "$(cat "$WT/ask.pid")"`; `wait "$(cat "$WT/ask.pid")"; echo "exit $?"` (expected 2; if `wait` cannot see the process, record how the exit status was obtained); the dump is in `$WT/ask.log` after the JSON lines (`grep -n 'SIGQUIT' "$WT/ask.log"`). Q7 again → still `running` (no server runs: stale by the rule). `start` → `job recovered` (WARN, `attempt` 1) **before** `http server started`; the job reruns and ends `succeeded`, `attempts` 1 (D-296). Keep the raw dump in the scratchpad for R11/the inventory.
- **R10 — SQL section.** Run every query of "SQL to run" (Q1–Q9) against `ask_walkthrough` via `qsql` and capture. For Q4: re-queue the R7 dead job → `UPDATE 1`; tick → it runs (it is a `retry` noop, so it fails again — fine, or first fix the payload as walkthrough step 6 does: `jsonb_set(payload,'{mode}','"done"')` — choose one and say so); run Q4 on a `succeeded` row id → `UPDATE 0`.
- **R11 — Delve (D-386, D-391).** (a) Non-destructive dump of the running scratch server: `dlv attach "$(cat "$WT/ask.pid")"` driven by `--init` script or headless + `dlv connect --init`: `goroutines -with user`, `goroutine <id of default-1's work> bt`, then detach leaving the server running (`quit -c`; verify the server still answers `/health`). If macOS refuses the attach (developer-tools authorisation, `could not attach to pid`), paste the real error, mark attach **Not verified**, and use (b). (b) `stopsrv TERM`; `dlv exec "$WT/ask" --headless --listen=127.0.0.1:2345 --api-version=2 --accept-multiclient` (env vars from R0 still exported) + `dlv connect --init <scratch script>` with `break pipeline.HandleNoop`, `continue`; from another process `noop dlv '{"v":1,"mode":"done"}' 3` + `tick 5`; at the stop: `print job.ID`, `print job.Attempts`, `stack`, `goroutines -with user`, `continue`; then quit and kill. Save the init scripts in the scratchpad only. Take the inventory (Dev Notes "Goroutine dumps") from (a) or (b) at idle.
- **R12 — one integration test.** `docker compose exec -T db createdb -U ask ask_guide48_test`; with `TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_guide48_test?sslmode=disable'`: `go test -tags integration -list '.*' ./internal/jobs` (verify it runs without a DB; if it needs one, say so); `go test -race -count=1 -tags integration ./internal/jobs -run '^TestLaneTimerPicksUpRetry$' -v`; `go test -race -count=1 -tags integration ./internal/scheduler -run '^TestLaneNotifiedOnlyAfterCommit$' -v`; a pattern that matches nothing (`-run '^TestNoSuch$'` → `[no tests to run]`); optionally `dlv test ./internal/jobs --build-flags='-tags=integration' -- -test.run '^TestLaneTimerPicksUpRetry$' -test.v` with one breakpoint. Drop `ask_guide48_test` afterwards. The chapter shows these commands with the README's `ask_test` URL and states the substitution (D-382).
- **R13 — operator endpoints.** Raw curl `POST /internal/tick` and `GET /internal/stats` (full stats body, pretty with `jq .`). `max_seconds`: `stopsrv TERM; export TICK_MAX_SECONDS=2; start; noop slow '{"v":1,"mode":"done","sleep_ms":5000}' 3; tick` → expected `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"max_seconds"}` (the job is `running`, not queued, so `remaining` 0 — confirm), then `unset TICK_MAX_SECONDS` (restart). **R13b (optional):** a tick waiting on a `sleep_ms: 30000` noop when `stopsrv TERM` is sent → 503 `{"detail":"Service Unavailable"}` + INFO `tick refused: shutting down`.
- **R14 — scheduler loop and shutdown.** `stopsrv TERM; export SCHEDULER_ENABLED=true; start` → `scheduler started` (`schedules` 1), boot due-check (nothing due → no line). Bangkok conversion SQL: `SELECT timestamptz '<next_slot from schedule loaded>' AT TIME ZONE 'Asia/Bangkok'` → …`03:30:00`. `schedule last_slot in future`: `stopsrv TERM; qsql -c "UPDATE schedule_runs SET last_slot = last_slot + interval '2 days'"; start` → WARN; then restore (`- interval '2 days'`) and restart. Final `stopsrv TERM` with the loop on and nothing running → `shutting down`, `scheduler stopped`, then `workers stopped` / `server stopped` (either order — paste the real order, say it varies, D-375).
- **R15 — README step 6 re-verification (Task 3.2).** On a fresh `ask_walkthrough` (step 0 again after R16-style drop), run walkthrough steps 0–6 verbatim with the new step-6 line; compare.
- **R16 — clean-up.** Stop the server; `dropdb -U ask --force ask_walkthrough` (and `ask_guide48_test` if left); `rm -r "$WT"`; Task 0.2 counts again on `ask`.

### SQL to run (Q1–Q9; final text in the chapter is what was really run)

```sql
-- Q1 queued / running / dead by lane and kind
SELECT lane, kind, status, count(*) AS jobs, min(run_at) AS oldest_run_at, max(updated_at) AS last_change
FROM jobs WHERE status IN ('queued', 'running', 'dead')
GROUP BY lane, kind, status ORDER BY lane, kind, status;
-- … and the rows themselves
SELECT id, lane, kind, status, attempts AS att, max_attempts AS max, outcome, run_at, locked_by, left(last_error, 60) AS last_error
FROM jobs WHERE status <> 'succeeded' ORDER BY lane, status, run_at LIMIT 50;

-- Q2 one job's full row (qsql -v id=5 <<'SQL' … SQL), then its log lines with jq 'select(.job_id == 5)'
\x on
SELECT * FROM jobs WHERE id = :id;

-- Q3 next run_at per lane (what the lane timer is armed to)
SELECT lane, min(run_at) AS next_run_at, date_trunc('second', min(run_at) - now()) AS due_in,
       count(*) FILTER (WHERE run_at <= now()) AS due_now
FROM jobs WHERE status = 'queued' GROUP BY lane ORDER BY lane;

-- Q4 re-queue a dead job (D-383: epics-v2/architecture text + status guard + updated_at); then wake the lane (tick)
UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=:id AND status='dead';

-- Q5 schedule_runs, with the slot in Bangkok time
SELECT schedule_name, last_slot, last_slot AT TIME ZONE 'Asia/Bangkok' AS last_slot_bangkok, last_enqueued_at
FROM schedule_runs ORDER BY schedule_name;

-- Q6 jobs by outcome over the last 24 h
SELECT kind, status, coalesce(outcome, '-') AS outcome, count(*) AS jobs
FROM jobs WHERE updated_at >= now() - interval '24 hours'
GROUP BY kind, status, outcome ORDER BY kind, status, outcome;

-- Q7 running jobs and their lease age (stale rule: no server running, or older than the kind's timeout + 5 s)
SELECT id, kind, lane, locked_by, locked_at, date_trunc('second', now() - locked_at) AS running_for, attempts, max_attempts
FROM jobs WHERE status = 'running' ORDER BY locked_at;

-- Q8 what the next housekeeping run would delete (DB now(), approximate: the purge uses the Go clock)
SELECT (SELECT count(*) FROM themes WHERE superseded_at < now() - interval '7 days'
                                       OR last_article_at < now() - interval '9 days') AS themes,
       (SELECT count(*) FROM news_items WHERE published_at < now() - interval '30 days') AS news,
       (SELECT count(*) FROM jobs WHERE status IN ('succeeded', 'dead')
                                    AND finished_at < now() - interval '14 days') AS jobs;

-- Q9 keys of one kind (duplicate slot runs: two rows for one slot = two different keys)
SELECT id, kind, idempotency_key, status, created_at FROM jobs WHERE kind = 'housekeeping' ORDER BY created_at DESC LIMIT 10;
```

Q8's predicates mirror `queries/housekeeping.sql` and D-336 (themes: `superseded_at < now−7d OR last_article_at < now−7d−48h`; news by `published_at`, not `created_at`; jobs only `succeeded`/`dead`). Q4 is a **hand UPDATE: no after-commit hook runs**, so the lane is not woken — tick (or wait for an unrelated notify/restart). A re-queued row keeps `outcome`, `finished_at` and `last_error` until its next result (D-371; harmless: housekeeping filters by status).

### Failure catalogue (one `#####` each; symptom → diagnosis → fix; source in brackets)

1. **Triage: why didn't this job run?** — row exists? (Q1/Q2) → `queued` with `run_at` in the future → timer (entry 2); due but not running → lane not woken (entries 2–3); `running` → entry 4; `dead` → entry 7; no row → enqueue never committed (entry 3c) or purged (entry 11).
2. **Job stuck `queued`** — (a) `run_at` in the future (retry backoff 30 s · 2^(n−1), cap 30 min; `job retry scheduled`) — wait or re-queue; (b) due, but nothing woke the lane (hand INSERT/UPDATE, R4) — tick; (c) timer armed? `lane timer armed` (DEBUG) vs Q3; (d) DB/host clock skew for hand rows (walkthrough step 0 check, D-274); (e) a DB error re-arms 30 s later (`job claim failed`/`lane timer lookup failed`). [R4, R7, R8]
3. **Post-commit hook not firing** (DW-57) — (a) row written outside `Enqueue` (R4); (b) duplicate enqueue registers no hook by design (R6); (c) transaction rolled back → no job, no hook, `schedule enqueue failed`, retried next due-check (R5); (d) an earlier hook panicked → later hooks skipped and the panic reaches the caller although the data committed (`internal/store/tx.go` doc) — **Not verified**. Signature at debug level: `job enqueued` present or absent after `schedule slot enqueued`.
4. **Job stuck `running`** — Q7 + the stale-lease rule; server down → start it (recovery counts an attempt, D-296/⏳ D-313); server up and older than timeout + 5 s → look for `job finish failed` / `job interrupt failed` (ERROR; row stays `running` until the next boot — **Not verified** by a run) or a handler ignoring its ctx (goroutine dump, entry 13); `locked_by` is reused across processes (DW-91 b). [R9]
5. **A recovered job lost an attempt, or died at boot** — `job recovered` / recovery `job dead` (`err` = `jobs: the process stopped while this job was running (boot recovery)`); cause = ungraceful stop (crash, OOM, `kill -9`, **SIGQUIT**); contrast `interrupted` (graceful, no attempt). Fix: Q4 re-queue. [R9, walkthrough steps 7–8]
6. **Duplicate slot runs (key mismatch)** — Q9: one row per key is guaranteed by `uq_jobs_kind_idempotency_key`; two runs for one slot means two **different** keys (a builder producing a non-UTC `slot:` or a non-Bangkok `date:` — the key builders are unit-tested in `payloads_test.go`), or two schedules of one kind on different grids; `schedule slot duplicate` is the **correct** outcome of a lost `schedule_runs` row (R6).
7. **Scheduler not firing** — `scheduler disabled` (`SCHEDULER_ENABLED=false`: tick only); Bangkok vs UTC (`next_slot` is UTC; R14 conversion); `schedule last_slot in future` (R14); AI-gated `schedule slot skipped` (DEBUG; none registered until Epic 7); `schedule enqueue failed` each minute (entry 3c).
8. **`dead` jobs** — outcome `failed` (attempts exhausted / `Permanent` / no handler registered — e.g. `noop` with `SEED_DEMO_DATA=false` / unknown kind / wrong lane / unmergeable `RetryWith` patch) vs `deferral_limit` (the `JOB_MAX_DEFERRALS`-th deferral; no `Defer` producer until Epic 6 — **Not verified** by a run, unit test `TestNextTransitions` "50th deferral is dead"; `SELECT … WHERE outcome = 'deferral_limit'` run for real, 0 rows). Fix the cause, then Q4.
9. **Tick says `idle` but `remaining > 0`** (DW-89) — a worker hit a DB error, armed the 30 s re-look and parked; look for `job claim failed`; the job runs within ≈ 30 s. [R8]
10. **Tick 404 / 503 / `max_seconds` / slow** — 404 = `INTERNAL_TOKEN` unset (boot line); 503 = shutting down; `max_seconds` = jobs still running (R13); a tick blocks at most `TICK_MAX_SECONDS` + slot-write time; `processed` overlaps across concurrent ticks (D-355); DB-stall worst cases (DW-90 a/b) — **Not verified**.
11. **My article disappeared** (DW-86) — `published_at` older than 30 days (not `created_at`), purged by `housekeeping` (a fresh DB purges at the first boot/tick via catch-up); `housekeeping purged` `purged_news`; Q8 previews; date test data relative to now. [R2]
12. **Housekeeping dead or slow** (DW-87 a) — `job finished` `duration_ms` vs the 2-min timeout; Q8 counts; batching only if ever seen near the timeout.
13. **Goroutine leak** — inventory before/after a workload (Delve); a growing count of a function in `goroutines -with user` = leak; links §6.
14. **Database down at boot** — `jobs: boot recovery: …` (`service failed`, exit 1) — one line + link to the Epic 2 entry (already updated by Story 4.3).

### Goroutine dumps (D-386)

- **SIGQUIT:** `kill -QUIT <pid>` (or Ctrl-\ in the server's terminal). The Go runtime prints `SIGQUIT: quit`, then every goroutine's stack to **stderr**, and exits with status **2** (§5 already states this for a scratch program). With the walkthrough's `start` (stdout and stderr appended to `$WT/ask.log`) the dump follows the JSON lines; with `make run | tee -i` stderr is not in the file. **No shutdown sequence runs**: a job that was running stays `running` and costs an attempt at the next boot (D-296). Read it like a thread dump: `goroutine N [select, 2 minutes]:` = state and how long; the first frame under it from `github.com/Suthidakhr/ASK/backend-go/…` is ours.
- **Delve:** `dlv attach <pid>` pauses the process (HTTP and workers stop while paused); `goroutines -with user` lists only goroutines whose top user frame is our code; `goroutine <n> bt` (or `goroutine <n>` then `stack`) shows one; `quit -c` detaches and lets the process continue. Fallback: `dlv exec <binary> --headless …` + `dlv connect`. Link §3 for the basics.
- **Inventory table** (fill from the real dump; expected at idle with `ANALYSIS_CONCURRENCY=2`, scheduler off): 3 × `jobs.(*Runner).work` (`default-1`, `analysis-1`, `analysis-2`) in `select`; 2 × `jobs.(*Runner).Run` waiting on `ctx.Done()`; 2 × the `wg.Wait` closer goroutine inside `Run`; `main.serve` waiting in its `select`; the HTTP goroutine (`httpapi.Serve` → `net/http.(*Server).Serve` → accept, `IO wait`); `signal.NotifyContext`'s watcher; pgxpool's background health check; with the scheduler on, `scheduler.(*Scheduler).Run` in `select`; during a job, the handler's frames under `jobs.(*Runner).runJob` (e.g. `pipeline.HandleNoop` in `select` on its timer). The lane timer is **not** a goroutine until it fires (`time.AfterFunc`). **Leak check:** the same inventory after 20 ticks/jobs; anything that grows is a leak.

### Running one queue integration test — concept → test table (verify each name exists before writing)

| Concept | Test (package) |
|---|---|
| committed enqueue wakes a waiting worker | `TestLaneRunsJobAfterCommit` (`internal/jobs`) |
| rolled-back enqueue never runs | `TestLaneNeverRunsRolledBackJob` (`internal/jobs`), `TestEnqueueRollbackLeavesNoRowAndNoNotify` |
| lane notified only after COMMIT (scheduler) | `TestLaneNotifiedOnlyAfterCommit` (`internal/scheduler`) |
| DB-armed timer picks up a retry / a future job | `TestLaneTimerPicksUpRetry`, `TestLaneTimerRunsFutureJob` |
| two workers never run one job (SKIP LOCKED) | `TestLaneNoJobRunsTwice`, `TestClaimJobSkipsLockedRow` (`internal/store`) |
| idle lane makes zero DB calls | `TestLaneIdleMakesNoDBCalls` |
| boot recovery, crash-loop bound | `TestBootRecoveryThenLaneRunsJob`, `TestRecoverRunningJobsBoundsACrashLoop` (`internal/store`) |
| shutdown re-queues `interrupted` | `TestShutdownRequeuesInterruptedJob`, `TestShutdownInterruptWriteFailureIsRecoveredAtBoot` |
| restart within a slot enqueues nothing / job + row commit together | `TestRestartWithinTheSameSlotDoesNotEnqueueTwice`, `TestSlotJobAndScheduleRunCommitTogether` (`internal/scheduler`) |
| whole process: recovery, tick, stats, noop guard | `TestRunRecoversRunningJobsAndStopsWorkers`, `TestRunTickAndStats`, `TestRunNoopIsDevOnly` (`cmd/ask`) |

Notes for the section: integration tests need `-tags integration` and `TEST_DATABASE_URL` and **reset the tables of that database** (never point it at data you keep); run one package at a time (`-p 1`, D-099) when running several; anchor the regex (`'^TestLaneTimerPicksUpRetry$'`) because `-run TestLane` also matches every other `TestLane…` test (unit and integration) in the package; `-count=1` because the DB is not part of the test cache key.

### Facts from the code the chapter relies on (do not restate from memory — these were read on 2026-12-06)

- `internal/jobs/lane.go`: `ShutdownGrace` 20 s, `minRearm` 1 s, `errorRearm` 30 s, `finishTimeout` 5 s, `claimTimeout` 5 s; worker names `fmt.Sprintf("%s-%d", lane, i)` from 1; `drain` logs `job claim failed` and returns without re-arm when shutting down; `NextJobRunAt` NULL → DEBUG `lane idle`; `laneTimer.arm` earliest-wins with stale-deadline rule (D-293).
- `internal/jobs/queue.go`: `Enqueue` registers `tx.AfterCommit` only on insert (Notify + DEBUG `job enqueued` with `job_id`, `job_kind`, `lane`); `Recover` logs WARN `job recovered` / ERROR `job dead` with `attempt` = attempts after recovery; `logContext` adds `attempt` = attempts + 1 and `request_id` when the row has one.
- `internal/jobs/payloads.go` timeouts: ingest 5 min, analyze 90 s, brief 3 min, themes 3 min, housekeeping 2 min, noop 2 min.
- `internal/scheduler/scheduler.go`: `slotWriteTimeout` 5 s (+ `WithTx`'s 10 s COMMIT/ROLLBACK, `txEndTimeout`), `loopInterval` 1 min; non-due → no DB call, no log; `writeSlot` = `Enqueue` + `UpsertScheduleRun` in one `WithTx`; failure → WARN `schedule enqueue failed`, `last` unchanged.
- `cmd/ask/main.go` boot order and shutdown steps (1)–(4) with their comments; `scheduler stopped` logged only when `SCHEDULER_ENABLED`; `signal.NotifyContext` handles only SIGINT/SIGTERM (so SIGQUIT is the runtime's default: dump + exit 2).
- `internal/store/queries/jobs.sql`: claim/next-run/recover/requeue/stats SQL as quoted in the diagram; `QueueStats` `oldest_due_run_at` over due rows only.
- Migration 00007: CHECKs `ck_jobs_status`, `ck_jobs_lane`, `ck_jobs_payload_object`, `ck_jobs_max_attempts`, `ck_jobs_attempts` (`attempts <= max_attempts` — why Q4 resets attempts, and why a re-queue with `attempts = max_attempts` would immediately die after one more failure), `ck_jobs_deferrals`; partial indexes `idx_jobs_lane_run_at`, `idx_jobs_lane_sort_at`; `schedule_runs(schedule_name, last_slot, last_enqueued_at)`.
- README *Logs* table (lines ≈ 436–509) is the authoritative message list; the chapter links it.

### Previous story intelligence

- **3.4 / 2.8 (guide stories):** the format to copy — run note at the top of the chapter, real outputs with "(trimmed)" when cut, **Not verified** in place, `#####` catalogue entries with **Symptom/Diagnosis/Fix** bullets, a clean-up section; review found doc errors by grepping every quoted string against the code and re-running SQL in a rolled-back transaction (D-251) — expect the same review.
- **4.7:** the walkthrough helpers and environment (D-369, D-376, D-379); real shutdown order varies (D-375); `att` = attempts used vs log `attempt` = run number; `start` refuses a busy port; DW-91 came from its review.
- **4.6:** D-350/D-351/D-355/D-358/D-361 semantics of tick/stats (idle detection without polling, `processed` delta, concurrent ticks, due-only age, idle after a DB error).
- **4.4/4.5:** keys, catch-up, `schedule last_slot in future` (D-342), first boot purges (D-340), date test data relative to now (D-346).
- **4.3:** D-296/D-297 recovery before listen, counts an attempt; D-294/D-322 shutdown order; ⏳ D-313 open.
- **Git:** last commits `54e4019`, `e3aabc4` (Epic 3 chapter), `2293d86`; Epic 4 (Stories 4.1–4.7) is in the working tree, **not committed** — build on it, do not commit.

### Verification method for the reviewer

1. Acceptance audit: AC 1–8 against the chapter, epics-v2 Story 4.8 and the DW list.
2. Accuracy pass: grep every backticked `msg`, key, env var, file and function name of the chapter in `backend-go/`; run every SQL statement of the chapter against a fresh scratch DB (walkthrough step 0 on `ask_walkthrough_r48`) — writes inside `BEGIN … ROLLBACK`; recompute one Bangkok conversion; check `select(.job_id == N)` on a real log.
3. Spot re-runs: R4 (hand row not woken), R5 (rolled-back slot), R8 (idle with remaining 1), the SIGQUIT exit code, one `-run` test.
4. Hygiene: Task 0 snapshots identical; no token; anchors resolve; `ask`/`ask_test` untouched; scratch DBs dropped.

### Latest technical notes

- No library or version change. Go 1.27.4 and Delve 1.27.2 confirmed locally (`go version`, `dlv version`, 2026-12-06); no web research needed.
- macOS `date -u -v-40d +%Y-%m-%dT%H:%M:%SZ` gives "40 days ago" in UTC (BSD `date`; GNU would be `-d '40 days ago'`).
- `wait <pid>` only works for a child of the current shell — the walkthrough's `start` backgrounds the binary from the same shell, so it is one.
- `dropdb --force` (PostgreSQL ≥ 13) terminates other connections first (DW-91 c).

### Project Structure Notes

- Modified: `docs/debugging-guide-go.md`, `backend-go/README.md` (step 6 only), `_bmad-output/planning-artifacts/decision-log-v2.md`, `_bmad-output/implementation-artifacts/deferred-work-v2.md`, `_bmad-output/implementation-artifacts/sprint-status-v2.yaml`, this story file.
- No new files in the repo. Scratch scripts, logs, Delve init files and the binary live in the session scratchpad / `$WT`.
- Variance: the re-queue query deviates from the pinned epics-v2/architecture text (D-383) — recorded in DW-77's planning-text lag list.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Story 4.8 (and 4.1–4.7 for behaviour)
- `_bmad-output/planning-artifacts/architecture-v2.md` → "Debugging & Code-Tracing Guide Requirement" (items 1–5), Pipeline Architecture (queue, boot, graceful shutdown)
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-031, D-051, D-143, D-211, D-248, D-251, D-253, D-255, D-256, D-274…D-282, D-293…D-303, D-312, D-313, D-317…D-325, D-336, D-340, D-342, D-349…D-364, D-365…D-380, D-381…D-392
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-57, DW-77, DW-84, DW-86, DW-87, DW-89, DW-90, DW-91
- Story files `v2-2-8-…`, `v2-3-4-…` (guide format and verification), `v2-4-1-…` … `v2-4-7-…`
- Code: `backend-go/cmd/ask/main.go`, `internal/jobs/{lane,queue,drain,result,backoff,payloads,registry}.go`, `internal/scheduler/{schedule,scheduler}.go`, `internal/pipeline/{housekeeping,noop}.go`, `internal/service/{tick,stats,housekeeping}.go`, `internal/httpapi/internal.go`, `internal/store/{tx,jobs,schedule_runs,stats,housekeeping}.go`, `internal/store/queries/{jobs,schedule_runs,housekeeping}.sql`, `internal/store/migrations/00007_create_jobs_and_schedule_runs.sql`, `backend-go/README.md` (*Logs*, *Queue walkthrough*)

## Dev Agent Record

### Agent Model Used

Claude Opus (bmad-dev-story, autonomous mode under ask-orchestrator), 2026-12-06.

### Debug Log References

- All runs on 2026-12-06 on scratch databases only: `ask_walkthrough` (README step 0 verbatim, port 8765, `LOG_LEVEL=debug`, one bash process per block, fresh `openssl rand -hex 32` tokens per block, never written to a file) and `ask_guide48_test` (R12). Raw outputs and logs kept in the session scratchpad outside the repo; no 64-hex token in any captured output that was pasted.
- R0–R16 run; plus one extra leak-check run (D-397) on a fresh `ask_walkthrough`, dropped afterwards.
- Deviations from the "Expected" text, documented as observed (D-394–D-396): R5 `err` includes `store: rollback: conn closed` (the transaction still rolled back, count 0); job-id gaps (3 rolled back, 5 a duplicate); after SIGQUIT the log is not pure JSON → `jq -cR 'fromjson? // empty | …'`; `scheduler stopped` can precede `shutting down`; R11 `quit -c` fails outside headless multiclient → detached with `exit` + `n` (server verified alive by `/health` 200 and a later graceful SIGTERM).
- macOS has no `timeout(1)`: a shell watchdog function was used in the run scripts (not in the guide).
- Cleanup: both scratch DBs dropped with `--force`, work dirs removed, no `ask`/`dlv`/`debugserver` process left, port 8765 free; `ask` counts `0|0|6` before and after.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous, 2026-12-06).
- Epic 4 chapter written in `docs/debugging-guide-go.md` (§7, after Epic 3): 15 `####` sections in the D-381 order, failure catalogue with triage + 13 entries (14 `#####`), concept → test table (every name verified), Java comparisons, real outputs only; Not verified items marked in place (list in D-401).
- AC 6 cross-reference fixes applied: header run note, Contents entry, §2 keys table (Epic 4 keys), `job_id` number example, §5 recover wrapper (present tense + link), §6 leak link, Epic 2 Transactions paragraph (`Enqueue` registers the hook; D-260), Epic 3 `INTERNAL_TOKEN` remarks (present tense + links); next-chapter marker → Epic 5.
- README walkthrough step 6: guarded re-queue query (D-383) and its explanation; steps 0–6 re-verified verbatim (D-399).
- Checks: anchor script 0 broken (guide 147 internal + 4 cross-file; README 2 + 1); 40 distinct `msg` values in the chapter all found as string literals in `backend-go/`; function/constant/file names verified; 64-hex scan: guide only Epic 3 `content_hash`, story and README none; Task 0 snapshots identical (diff excl. README, status, untracked contents, diffstat apart from README); `gofmt -l .` empty; `go vet ./...` (also `-tags integration`) clean.
- Tests: `make test` ok (also uncached `go test -race -count=1 ./...` ok); `make test-integration` ok (all packages); `golangci-lint run --build-tags integration` 0 issues.
- Records: decisions D-393–D-401; deferred-work DW-57, DW-86, DW-89, DW-91 struck; DW-87 (a) resolved, (b) open; DW-90 guide notes written, timings deferred to 8.3; DW-84 re-deferral confirmed; DW-77 annotated with the D-383 lag. ⏳ D-313 still open (owner).

### File List

- `docs/debugging-guide-go.md` (modified: Epic 4 chapter + cross-reference fixes)
- `backend-go/README.md` (modified: walkthrough step 6; step 10 `unset` line added in code review, D-402)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified: D-393–D-401)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified: 4.8 → review)
- `_bmad-output/implementation-artifacts/v2-4-8-debugging-guide-epic-4-chapter-queue-and-scheduler.md` (this file)

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); decisions D-381…D-392; status ready-for-dev |
| 2026-12-06 | dev-story: Epic 4 chapter written from real runs on scratch DBs, cross-references fixed, README step 6 hardened and re-verified, records updated; status → review |
| 2026-12-06 | code-review (D-402): 3 layers + SQL/spot re-runs; 8 patch groups applied to the guide (and README step 10 `unset`), DW-92 deferred; status → done; v2-epic-4 → done |
