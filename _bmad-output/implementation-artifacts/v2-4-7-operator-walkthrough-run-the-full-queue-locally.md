---
baseline_commit: 54e4019da17fb0b99e5b0e7c9a093e97a684cb37
---

# Story 4.7: Operator walkthrough — run the full queue locally

Status: done

<!-- ASK v2 story. Sprint key: v2-4-7-operator-walkthrough-run-the-full-queue-locally (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want a scripted local walkthrough that exercises schedule → job → retry → dead → re-queue,
so that I see each reliability pattern working before any external source or AI is connected.

**Implements:** D-012, D-066, D-072, D-086 (+ shows D-092/D-296, D-093, D-255, D-256, D-274, D-318, D-340 at work) · **Requirements:** AR10, AR11 · **Epic:** 4 (no owner gate — D-113) · **Decisions made while creating this story:** D-365…D-374 · **Touches:** DW-77 (architecture kinds table lacks `noop`, D-373) · **Open owner item that changes one expected output:** D-313 (boot recovery counts an attempt — step 7)

> **Read this first — six things the epic text does not say.**
> 1. **There is no HTTP enqueue route, and none is added** (D-365). The owner creates a `noop` job with a **documented SQL `INSERT`** into `jobs` on a scratch database, then calls `POST /internal/tick`, which wakes both lanes. A hand-written row does **not** wake a lane (no `AfterCommit`), and the walkthrough shows that on purpose (step 3).
> 2. **The guard has two layers** (D-366): (a) `jobs.Queue.Enqueue` refuses kind `noop` in every environment — no Go code can create one; (b) the handler is registered only through `pipeline.RegisterNoop(reg, cfg.SeedDemoData)`. In production (`SEED_DEMO_DATA=false`) a hand-inserted `noop` row is claimed and dies with `jobs: no handler registered for kind "noop"` — its handler never runs. Both layers are unit-tested and the second one also end to end in `cmd/ask`.
> 3. **Production backoff is not touched** (D-368). The real first-retry delay is uniform in **[0, 30 s)** (full jitter, base 30 s, exponent from attempt 1 — D-256), which is already short enough to watch. The `noop` payload has no "retry after N seconds" field. The walkthrough's retry job uses `max_attempts = 2`, so it shows exactly one timer-driven retry and then goes `dead`, all within 30 s.
> 4. **The walkthrough runs on a dedicated scratch database `ask_walkthrough`**, never on `ask` (the owner's dev data: the first tick runs the housekeeping purge, D-340) and never on `ask_test` (integration tests drop its tables). It runs the **built binary with explicit environment variables**, never `make run` (which sources `.env` and would point `DATABASE_URL` back at `ask`) and never `go run` (`kill -9` on `go run` kills the wrapper, not the server, so the crash step would prove nothing) (D-369).
> 5. **"A restart recovering a stale lease" is a real crash** (D-370): a `noop` with `sleep_ms` is running when the server gets `kill -9`; the row stays `running` with nobody holding it; the next boot logs `job recovered` and — because of D-296 — the lost run **counts one attempt** (`attempts 0 → 1`). If the owner reverts D-296 (open item D-313), step 7's expected `attempts` becomes `0`. An optional step shows the contrast: SIGTERM during the same job re-queues it as `interrupted` with **no** attempt used (D-093).
> 6. **The dev must run the walkthrough end to end against the real binary** and paste the real outputs into the new README section (AC 7). Expected outputs in this story are what the code must produce; ids, times and the random retry delay will differ.

## Acceptance Criteria

1. **Kind `noop` in `internal/jobs` (D-367).** `KindNoop Kind = "noop"` (comment: dev-only, Story 4.7, D-086); `LaneOf(KindNoop) = LaneDefault`; `timeoutOf(KindNoop) = 2 min` (`timeoutNoop`). No max-attempts constant and no `Spec` builder (the hand-written row sets `max_attempts`). Payload in `payloads.go`: `NoopPayload{V int "v"; Mode string "mode"; SleepMS int "sleep_ms"}`, mode constants `NoopModeDone = "done"`, `NoopModeRetry = "retry"`, `NoopModePermanent = "permanent"`, and `DecodeNoop(j Job) (NoopPayload, error)` that refuses (error text style of `DecodeSlot`: `jobs: decode noop payload of job <id>: …`): JSON that does not decode (incl. a non-integer `sleep_ms`), `v != 1` (`unsupported version %d`), a mode other than the three (`unknown mode %q, want done, retry or permanent`), `sleep_ms` outside 0–60000 (`sleep_ms %d out of range 0-60000`). Unknown extra keys are ignored (as everywhere).
2. **Enqueue refuses `noop` (D-366 a).** `Queue.prepare` returns `jobs: enqueue noop: dev-only kind, created only by hand-written SQL (Story 4.7)` for `spec.Kind == KindNoop`, after the unknown-kind check; nothing is written. `Registry.Register(KindNoop, h)` is accepted (the kind is known to `LaneOf`).
3. **Handler `pipeline.HandleNoop` (D-367)** — `internal/pipeline/noop.go`, a plain `jobs.Handler` func (no struct, no dependencies):
   - `DecodeNoop` error → `jobs.Permanent(err)` (retrying a bad payload cannot help).
   - `sleep_ms > 0` → wait on a `time.NewTimer` **or** `ctx.Done()`; ctx done first → `jobs.Retry(fmt.Errorf("pipeline: noop: sleep: %w", ctx.Err()))` (its own 2-min timeout costs an attempt; a shutdown abort makes the lane re-queue it as `interrupted`, D-295). Never `time.Sleep`.
   - then by mode: `done` → `jobs.Done("noop")`; `retry` → `jobs.Retry(errNoopRetry)` with `errNoopRetry = errors.New("pipeline: noop: retry requested by the payload")`; `permanent` → `jobs.Permanent(errNoopPermanent)` with `errNoopPermanent = errors.New("pipeline: noop: permanent failure requested by the payload")`.
   - No log line of its own: the lane already logs `job started` / `job finished` / `job retry scheduled` / `job dead` with every job key (log once where handled). **No new log message, no new log key.**
4. **Registration guard (D-366 b).** `pipeline.RegisterNoop(reg *jobs.Registry, enabled bool) error`: `enabled == false` → returns `nil` and registers nothing; `true` → `reg.Register(jobs.KindNoop, HandleNoop)` (a second call → the registry's duplicate error). `cmd/ask/main.go` calls it right after the housekeeping registration with `cfg.SeedDemoData` — the **only** call site — with a comment naming D-086/D-366; the registry comment's "still to come" list drops `noop`.
5. **Tests prove `noop` cannot run in production.** Unit: `RegisterNoop(reg, false)` → `reg.Handle(ctx, Job{Kind: KindNoop, …})` equals `jobs.Permanent(fmt.Errorf("jobs: no handler registered for kind %q", "noop"))`; `RegisterNoop(reg, true)` → a `done` job returns `jobs.Done("noop")`; `prepare` refuses `KindNoop`. Integration (`cmd/ask`): with `SEED_DEMO_DATA` unset, a `noop` row inserted through `store.InsertJob` (same columns as the walkthrough SQL) and a tick ends `dead`, `attempts 1`, outcome `failed`, `last_error` containing `no handler registered for kind "noop"`; with `SEED_DEMO_DATA=true`, a `done` row ends `succeeded` (outcome `noop`, attempts 0) and a `permanent` row ends `dead` (attempts 1, `last_error` = the permanent error text), in one tick answering `{"enqueued":1,"processed":3,"remaining":0,"stopped_by":"idle"}` (housekeeping catch-up + the two rows).
6. **The walkthrough** (Dev Notes, "The walkthrough") covers, with exact commands and expected outputs: pre-flight (scratch DB, clock-skew check, build, env, start); **schedule → job** (first tick enqueues and runs the housekeeping catch-up slot; a second tick enqueues nothing); **a job created and run** (`done`; first shown sitting `queued` because SQL does not wake the lane); **a retry with a later `run_at` picked up by the DB-armed timer** (no tick or request between attempt 1 and attempt 2); **a job going `dead`** (retries exhausted, and `permanent`); **re-queue with the documented `UPDATE`** (`UPDATE jobs SET status='queued', run_at=now(), attempts=0 WHERE id=…`, byte-identical to Story 4.8's query); **a restart recovering a stale lease** (`kill -9` during a running `noop`, D-296 attempt counted); optional SIGTERM contrast (`interrupted`, no attempt); optional guard check (`SEED_DEMO_DATA=false` → the `noop` row dies unrun); final stats, stop and clean-up.
7. **The dev runs it for real** against the built binary on `ask_walkthrough` (compose server, port 8765), every step, and puts the walkthrough into `backend-go/README.md` as a new subsection `### Queue walkthrough (dev only, Story 4.7)` under `## Commands` (after `### Local database`), with the **real** outputs captured in that run (ids/times as they came out). The story's Dev Agent Record lists the run (date, DB, port, the tick bodies, the key log lines, the retry delay drawn, the recovered job's attempts). The token never appears in any pasted output.
8. **Docs.** README: status paragraph (one sentence: dev-only `noop` kind with `SEED_DEMO_DATA=true`, link to the walkthrough), `SEED_DEMO_DATA` env row (also registers `noop`), Layout rows (`internal/pipeline/` lists `noop.go`; `internal/jobs/` mentions the dev-only kind). `.env.example` `SEED_DEMO_DATA` comment: also registers the dev-only `noop` job kind (Story 4.7). `docs/debugging-guide-go.md`: the `SEED_DEMO_DATA` env row and the "`SEED_DEMO_DATA` accidentally true" failure entry say it also registers `noop` (a production `noop` row would then run). `deferred-work-v2.md`: DW-77 gets a note that the architecture's kinds table does not list `noop`. No `docs/api.md` change (no route changes).
9. **Scope (D-373).** No new route, env var, log message or log key, migration, query, index or dependency; no change to the backoff, the result table, the lane loop, the scheduler or `/internal/*`; no Epic 4 guide chapter (Story 4.8, which should link to the README walkthrough); no shell script that automates the walkthrough; nothing under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 0 — free the name `noop` in existing tests (regression trap)** — seven tests use the string `"noop"` as *the* example of an unknown kind; once `noop` is a real kind they break or, worse, pass for the wrong reason. Replace it with `"no_such_kind"` (keep each test's intent and message) in: `internal/jobs/payloads_test.go:69` (`timeoutOf` table — then add a real `KindNoop` row), `internal/jobs/queue_test.go:68` (`TestPrepareRejects` "unknown kind") and `:314` (`TestJobFromRow` unknown kind), `internal/jobs/registry_test.go:22`, `internal/jobs/lane_test.go:675,692` (refused row; the `job_kind` assertion too), `internal/jobs/drain_test.go:236`, `internal/jobs/queue_integration_test.go:128` (`TestEnqueueUnknownKindRollsBack`). Do this first and run `make test` + the jobs integration tests before adding the kind.
- [x] **Task 1 — `internal/jobs`: kind, lane, timeout, payload (AC 1; D-367)**
  - [x] 1.1 `payloads.go`: `KindNoop` in the kind block (comment `// dev-only (Story 4.7, D-086): registered only with SEED_DEMO_DATA=true`); `LaneOf` default-lane case; `timeoutNoop = 2 * time.Minute` in the timeouts block and in `timeoutOf`.
  - [x] 1.2 `NoopPayload`, the three mode constants, `maxNoopSleepMS = 60_000`, `DecodeNoop` (pattern of `DecodeSlot`: `json.Unmarshal` → version → mode → range).
  - [x] 1.3 `payloads_test.go`: `LaneOf`/`timeoutOf` rows for `noop`; table test for `DecodeNoop` (three valid modes; `sleep_ms` 0 and 60000 accepted; -1, 60001, `1.5`, `"10"` refused; `v` 2 refused; missing/empty/unknown mode refused; not JSON refused; extra key ignored). Use `errors`-free assertions on the returned value and a non-nil error (do not compare error strings except where the existing tests do the same for decode errors — follow the file's style).
- [x] **Task 2 — `internal/jobs`: Enqueue refuses `noop` (AC 2; D-366 a)**
  - [x] 2.1 `queue.go` `prepare`: after the `LaneOf` check, `if spec.Kind == KindNoop { return …, fmt.Errorf("jobs: enqueue %s: dev-only kind, created only by hand-written SQL (Story 4.7)", spec.Kind) }`. Doc comment of `Enqueue` gains one sentence.
  - [x] 2.2 `queue_test.go` `TestPrepareRejects`: a `noop` row (valid key, payload, attempts) → error; `registry_test.go`: `Register(KindNoop, h)` succeeds.
- [x] **Task 3 — `internal/pipeline/noop.go` (AC 3, 4; D-366 b, D-367)**
  - [x] 3.1 `HandleNoop(ctx, job) jobs.Result` and `RegisterNoop(reg *jobs.Registry, enabled bool) error` as in AC 3–4; package-level `errNoopRetry`, `errNoopPermanent`, `const outcomeNoop = "noop"`. Doc comments say why (walkthrough, dev-only, D-086).
  - [x] 3.2 `noop_test.go` (unit, `t.Parallel()`): table over modes → `reflect.DeepEqual` with `jobs.Done("noop")` / `jobs.Retry(errNoopRetry)` / `jobs.Permanent(errNoopPermanent)` (precedent: `housekeeping_test.go`); bad payload → `jobs.Permanent(<the DecodeNoop error>)` (build the expected value by calling `jobs.DecodeNoop` on the same job); `sleep_ms: 1` with a live ctx → `Done`; `sleep_ms: 60000` with a ctx cancelled **before** the call → returns at once (bounded: the test fails if the call takes > 1 s) with `jobs.Retry(fmt.Errorf("pipeline: noop: sleep: %w", context.Canceled))`; `RegisterNoop` false/true/twice as AC 5.
- [x] **Task 4 — `cmd/ask` wiring (AC 4)**
  - [x] 4.1 `main.go`: `if err := pipeline.RegisterNoop(reg, cfg.SeedDemoData); err != nil { return err }` after the housekeeping registration; update the registry comment (registered: housekeeping, noop when `SEED_DEMO_DATA=true`; still to come: ingest_news, analyze_article, daily_brief, cluster_themes). The `serve` doc comment needs no change.
- [x] **Task 5 — `cmd/ask` integration tests (AC 5)**
  - [x] 5.1 Helper `insertNoop(t, ctx, db *store.Store, key, payload string, maxAttempts int) int64` using `db.WithTx` + `db.InsertJob(ctx, tx, store.NewJob{Kind: "noop", Lane: "default", IdempotencyKey: key, Payload: []byte(payload), MaxAttempts: n, RunAt: now, SortAt: now, Now: now})` with `now := time.Now()` (the same columns the walkthrough SQL writes; `Enqueue` cannot be used — it refuses `noop`, which is the point).
  - [x] 5.2 `TestRunNoopIsDevOnly`: `setDatabaseEnv`, `resetDatabase`, `SCHEDULER_ENABLED=false`, `INTERNAL_TOKEN` (`rand.Text()+rand.Text()`), `SEED_DEMO_DATA` left empty; start server; insert `{"v":1,"mode":"done"}`; tick (expect 200, `processed` 2: housekeeping + noop); `GetJob` → `dead`, attempts 1, outcome `failed`, `last_error` contains `no handler registered for kind "noop"`.
  - [x] 5.3 `TestRunNoopModes`: same with `SEED_DEMO_DATA=true`; insert a `done` and a `permanent` row; one tick → exactly `{"enqueued":1,"processed":3,"remaining":0,"stopped_by":"idle"}`; rows as AC 5. Reuse `startServer`, `do`, `freePort`, `countMessages`. Never fixed old dates (D-346); no `t.Parallel()`.
- [x] **Task 6 — run the walkthrough for real (AC 6, 7; D-369)** — follow Dev Notes "The walkthrough" step by step in `backend-go/`, on `ask_walkthrough`, port 8765, with `LOG_LEVEL=debug`. Capture each command's real output. If anything differs from the expected output beyond ids/times/the random delay, stop and fix the code or the story text (record the decision). Drop `ask_walkthrough` at the end (step 10; precedent: 4.6 dropped `ask_scratch_46`). Never touch `ask` or `ask_test` data, never `docker compose down -v`.
- [x] **Task 7 — docs (AC 7, 8)**
  - [x] 7.1 README: new `### Queue walkthrough (dev only, Story 4.7)` with the steps, commands and the **real** outputs from Task 6 (trim long log output to the lines the step is about); status sentence; `SEED_DEMO_DATA` row; Layout rows.
  - [x] 7.2 `.env.example` `SEED_DEMO_DATA` comment; `docs/debugging-guide-go.md` env row + "accidentally true" entry; `deferred-work-v2.md` DW-77 note.
- [x] **Task 8 — checks**
  - [x] 8.1 `gofmt -l .` empty; `go vet ./...` and `go vet -tags integration ./...`; `golangci-lint run --build-tags integration` → 0 issues; `make test`; `make test-integration` twice.
  - [x] 8.2 Mutation checks (apply, run the named test, restore byte-for-byte, record in Debug Log): M1 `RegisterNoop` ignores `enabled` → `TestRegisterNoopOnlyWhenEnabled` and `TestRunNoopIsDevOnly` fail; M2 drop the `KindNoop` refusal in `prepare` → `TestPrepareRejects` fails; M3 `main` passes `true` instead of `cfg.SeedDemoData` → `TestRunNoopIsDevOnly` fails; M4 replace the timer/ctx `select` with `time.Sleep` → the cancelled-ctx test fails within its 1 s bound; M5 `DecodeNoop` accepts any mode (and the handler maps unknown to `done`) → the decode table fails.

### Review Findings

- [x] [Review][Patch] README step 2 said a repeated `idempotency_key` "inserts nothing and returns no id"; the plain `INSERT` has no `ON CONFLICT`, so it fails with `duplicate key value violates unique constraint "uq_jobs_kind_idempotency_key"` and `noop` returns an empty id (verified on a scratch DB) — text corrected [backend-go/README.md:150]
- [x] [Review][Patch] README `start()` could spin forever when the binary exits at boot, and could "succeed" against a stale server still on port 8765 — now refuses if the port already answers and returns 1 when the process dies (verified: second start refused, bad `DATABASE_URL` → `ask exited`, rc 1) [backend-go/README.md:93]
- [x] [Review][Patch] README never explained `att` (attempts used) vs the log's `attempt` (run number) and cited an `http request` line that `logs` filters out — one note each [backend-go/README.md:107,225]
- [x] [Review][Patch] `insertNoop` ignored `inserted`, so a duplicate key would silently return id 0 — now fails the test [backend-go/cmd/ask/main_integration_test.go:918]
- [x] [Review][Patch] Story Dev Notes steps 8/10 still showed the pre-D-375/D-376 log order — annotated, README is authoritative [this file, "The walkthrough"]
- [x] [Review][Defer] Operator SQL hardening for the 4.8 chapter: the re-queue `UPDATE … WHERE id=$1` (epic text, byte-identical) has no `AND status='dead'` guard; `locked_by` (`default-1`) is reused across processes, so it cannot tell a stale lease from a live one; step 0 `dropdb` fails while an old walkthrough server is still connected [backend-go/README.md:250] — deferred, DW-91

## Dev Notes

### Current state of the files this story changes (read each before editing)

- `internal/jobs/payloads.go` — kinds (`ingest_news`, `analyze_article`, `daily_brief`, `cluster_themes`, `housekeeping`), `LaneOf`, `timeoutOf` (a kind in `LaneOf` but not `timeoutOf` is finished `Permanent` without running, D-293 — so **add both**), keys, payload structs, `Decode*`. Preserve every existing key string and timeout.
- `internal/jobs/queue.go` — `prepare` is pure (unit-tested without a tx, D-253): unknown kind → empty key → max attempts → payload. Add the `noop` refusal right after the unknown-kind check. `JobFromRow` refuses a row whose `lane` is not `LaneOf(kind)` (D-272) — that is why the walkthrough SQL must write `lane = 'default'`.
- `internal/jobs/registry.go` — `Register` refuses kinds unknown to `LaneOf`; `Handle` of an unregistered kind → `Permanent("jobs: no handler registered for kind %q")`, logged once as `job dead` by `Finish`. Unchanged.
- `internal/pipeline/housekeeping.go` — the pattern for a handler file and its unit test (`reflect.DeepEqual` on `jobs.Result`, `handlerCtx`, `logLines`). Unchanged.
- `cmd/ask/main.go` — `serve`: `reg := jobs.NewRegistry()`, housekeeping registered, then runners, scheduler (`housekeeping` 03:30), deps, listen, workers, scheduler loop if `SCHEDULER_ENABLED`, shutdown sequence. Only the registration block changes.
- `cmd/ask/main_integration_test.go` — `setDatabaseEnv` clears every variable incl. `SEED_DEMO_DATA` (empty = false); `TestRunTickAndStats` is the closest model (scheduler off, token, `do`, tick bodies compared as exact strings).
- `backend-go/README.md`, `.env.example`, `docs/debugging-guide-go.md` — "every quoted log line and key matches the code" rule (D-292); no new log rows are needed because no new message exists.

### What happens to a `noop` row (the code path the walkthrough exercises)

```
psql INSERT (status queued, attempts 0)          ← no AfterCommit: no lane is woken
POST /internal/tick → DueCheck → NotifyAll        ← the only wake for a hand-written row
default-lane worker: ClaimJobByRunAt (run_at <= Go now, SKIP LOCKED) → status running, locked_by "default-1"
JobFromRow (kind known, lane matches) → timeoutOf(noop) = 2 min → "job started" (attempt = attempts+1)
reg.Handle → HandleNoop (SEED_DEMO_DATA=true) | Permanent "no handler registered" (false)
Queue.Finish → result table (D-255): Done → succeeded | Retry → queued, run_at = now + U[0, 30 s·2^(n−1)) | dead at max_attempts
worker drains again → nothing due → SELECT min(run_at) → lane timer armed (DEBUG "lane timer armed", next_run_at) → park
tick sees both lanes parked → {"processed":…,"remaining": due-now count,"stopped_by":"idle"}
timer fires (no request) → Notify → claim → attempt 2 …
```

### Decisions (details in `decision-log-v2.md`)

- **D-365 SQL `INSERT` + tick, not a route or a CLI subcommand.** Epic AC says "the documented SQL"; a route would be a new machine route to guard and test (and "no new public routes" is the brief); an `ask enqueue-noop` subcommand would run `Enqueue` in a *different process* whose post-commit notify wakes nothing in the server — the owner would still need the tick, so it adds code for no observable difference. The SQL also teaches the `jobs` columns the 4.8 chapter queries. It is the one deliberate exception to "create jobs only with `jobs.Enqueue`" (project-context), and only for a dev-only kind that `Enqueue` refuses anyway.
- **D-366 guard in two layers** (see "Read this first" 2). The epic's "(registration guarded and unit-tested)" is layer (b); layer (a) makes "cannot be enqueued" literally true for the application (no code path), at the cost of four lines. SQL can insert any row anywhere — what production guarantees is that such a row is **never run** (it dies at its first claim with a clear error).
- **D-367 payload and handler.** `{"v":1,"mode":"done"|"retry"|"permanent","sleep_ms":0–60000}` (`sleep_ms` optional, default 0). `sleep_ms` is the minimum addition the lease step needs: a job must be `running` when the process is killed. 2-min timeout > 60 s max sleep, so only a shutdown abort or a cancelled ctx can interrupt the sleep. Outcome on success: `noop`.
- **D-368 retry delay = production backoff.** First retry `[0, 30 s)`, second `[0, 60 s)`. Alternatives refused: a payload `retry_after_s` would need a new `Result` kind or a `Defer` (wrong semantics: no attempt used, counted as a deferral in stats) — changing the queue to make a demo convenient. `max_attempts = 2` keeps the retry step ≤ 30 s and ends in `dead`.
- **D-369 scratch database and real binary** (see "Read this first" 4).
- **D-370 crash via `kill -9` during `sleep_ms`**, not a hand `UPDATE … SET status='running'`: only a real kill shows that the lease is really orphaned and that recovery happens before the server listens.
- **D-371 re-queue = the 4.8 query verbatim**, preceded by a separate "fix the cause" `UPDATE` of the payload (`jsonb_set(payload, '{mode}', '"done"')`), so the re-queued job succeeds — the realistic order (fix, then re-queue). The re-queue leaves `outcome 'failed'`, `finished_at` and `last_error` on the queued row until the next result (harmless: stats count deferrals by outcome only; housekeeping deletes by `status IN ('succeeded','dead')`, D-336; `Done` keeps `last_error`, D-255).
- **D-372 home of the walkthrough: README** (durable, next to the commands it uses) with real outputs; the story keeps the spec; **no `walkthrough.sh`** — the point is that the owner runs and watches each step; a script would be untested code that hides the steps.
- **D-373 scope** (AC 9).

### The walkthrough

All commands run in `backend-go/`, in **one dedicated terminal** (they set shell variables and functions). Needs `docker compose`, `jq`, `curl`, `openssl`. About 5 minutes.

**Step 0 — pre-flight.**

```bash
docker compose up -d --wait db
# A scratch database only for this walkthrough. Never use ask (your dev data: the first tick runs
# the housekeeping purge) or ask_test (integration tests drop its tables).
docker compose exec -T db dropdb -U ask --if-exists ask_walkthrough
docker compose exec -T db createdb -U ask ask_walkthrough
wsql() { docker compose exec -T db psql -U ask -d ask_walkthrough -X -q -P pager=off -c "$1"; }
wval() { docker compose exec -T db psql -U ask -d ask_walkthrough -X -q -t -A -c "$1"; }

# The claim compares run_at with the server's (Go) clock (D-274); the SQL below writes run_at with the
# database's now(). They must agree within ~1 s, or a fresh row is "not due yet" and waits for the timer.
wval "SELECT to_char(now() AT TIME ZONE 'UTC','HH24:MI:SS')"; date -u +%H:%M:%S

WT=$(mktemp -d)                      # binary, log and pid file
go build -o "$WT/ask" ./cmd/ask      # the real binary: `go run` would make step 7's kill -9 hit the wrapper
export DATABASE_URL='postgres://ask:ask@localhost:55432/ask_walkthrough?sslmode=disable'
export DATABASE_URL_DIRECT="$DATABASE_URL"
export PORT=8765 LOG_LEVEL=debug MIGRATE_ON_START=true SEED_DEMO_DATA=true SCHEDULER_ENABLED=false
export INTERNAL_TOKEN="$(openssl rand -hex 32)"   # throwaway, lives only in this shell
unset WEBHOOK_TOKEN
start() { "$WT/ask" >>"$WT/ask.log" 2>&1 & echo $! >"$WT/ask.pid"
          until curl -sf localhost:8765/health >/dev/null; do sleep 0.2; done; }
stopsrv() { kill -"${1:-TERM}" "$(cat "$WT/ask.pid")"; while kill -0 "$(cat "$WT/ask.pid")" 2>/dev/null; do sleep 0.5; done; }
tick()  { curl -s -X POST --max-time "${1:-270}" -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8765/internal/tick; local rc=$?; echo; return $rc; }
stats() { curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8765/internal/stats \
          | jq -c '{default: .queue.lanes.default, oldest_due_s: .queue.oldest_queued_age_seconds, housekeeping: .schedules.housekeeping}'; }
logs()  { jq -c 'select(.msg|test("^(job|lane timer|schedule|scheduler|housekeeping|workers|shutting|server stopped|http server|request cancelled)"))
          | {t: .time[11:23], level, msg, job_id, attempt, outcome, err, next_run_at}' "$WT/ask.log" | tail -n "${1:-12}"; }
jobrows() { wsql "SELECT id, kind, status, attempts AS att, max_attempts AS max, outcome,
                round(extract(epoch FROM run_at - now()))::int AS due_in_s, locked_by, left(last_error, 70) AS last_error
                FROM jobs ORDER BY id"; }
start; logs
```

(`jobrows`, not `jobs`: `jobs` is a shell builtin.) Expected (log): `migrations applied` (7), `demo data seeded`, `lane started` ×2, `schedule loaded` (`housekeeping`, `last_slot` null), `http server started` (`:8765`), `scheduler disabled` (`schedules` 1). (The `logs` filter shows only the schedule/job lines; use `jq -c . "$WT/ask.log"` for everything.)

**Step 1 — schedule → job (D-012, D-318).** The scheduler loop is off; the tick runs its due-check. A schedule that never ran enqueues its most recent slot (catch-up), here housekeeping's 03:30 Bangkok slot.

```bash
tick; tick; jobrows; stats
```

Expected: first `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}`, second `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}` (one job per slot: key `date:<Bangkok date>`). `jobrows`: id 1 `housekeeping succeeded`, outcome `purged`. `stats`: `housekeeping.last_slot` = the 03:30 Bangkok slot in UTC (`…T20:30:00.000000Z` of the previous UTC day), `last_success_at` set. Log: `schedule slot enqueued` (`catch_up` false on a fresh DB), `job started`, `housekeeping purged`, `job finished` (`purged`).

**Step 2 — the documented SQL `INSERT` (the job shape every walkthrough row uses).**

```sql
INSERT INTO jobs (kind, lane, payload, idempotency_key, max_attempts, run_at, sort_at, created_at, updated_at)
VALUES ('noop', 'default', '{"v":1,"mode":"done"}', 'walkthrough:done', 3, now(), now(), now(), now())
RETURNING id;
```

`lane` must be `default` (a row on the wrong lane is refused and dies, D-272); `idempotency_key` must be new (`UNIQUE (kind, idempotency_key)`: a repeat inserts nothing and returns no id); `created_at`/`updated_at`/`sort_at` have no defaults (D-262). Payload: `{"v":1,"mode":"done"|"retry"|"permanent","sleep_ms":0-60000}`.

```bash
noop() { wval "INSERT INTO jobs (kind, lane, payload, idempotency_key, max_attempts, run_at, sort_at, created_at, updated_at)
               VALUES ('noop', 'default', '$2', 'walkthrough:$1', $3, now(), now(), now(), now()) RETURNING id"; }
```

**Step 3 — a job created and run.**

```bash
DONE=$(noop done '{"v":1,"mode":"done"}' 3); echo "id $DONE"; sleep 3; jobrows; stats   # still queued: nothing woke the lane
tick; jobrows; logs 4
```

Expected: before the tick the row is `queued`, att 0, and `stats` shows `default.queued` 1 with `oldest_due_s` ≥ 3 — **a row written outside `Enqueue` wakes no worker** (this is why `Enqueue` uses `AfterCommit`, D-014/D-037). Tick → `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`; row `succeeded`, att 0, outcome `noop`; log `job started` (attempt 1) → `job finished` (outcome `noop`).

**Step 4 — a retry picked up by the DB-armed timer, then dead (D-066, D-256, D-255).**

```bash
RETRY=$(noop retry '{"v":1,"mode":"retry"}' 2); echo "id $RETRY"
tick; jobrows; stats; logs 5
```

Expected right after the tick: `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}` — `remaining` is 0 and `idle` because the retry is **not due yet** (Story 4.6 note); row `queued`, att 1, `due_in_s` between 0 and 30, `last_error` `pipeline: noop: retry requested by the payload`; `stats` `default.queued` 1, `oldest_due_s` null; log `job retry scheduled` (WARN, attempt 1) and `lane timer armed` (DEBUG, `next_run_at` = the row's `run_at`).
Now make **no** request and wait until `due_in_s` has passed (≤ 30 s), then:

```bash
jobrows; logs 4
```

Expected: row `dead`, att 2, outcome `failed`; log `job started` (attempt 2) with **no `http request` line before it since the tick** — the lane timer woke the worker from the `min(run_at)` it read in the database — then `job dead` (ERROR, outcome `failed`, err `pipeline: noop: retry requested by the payload`). If the random delay was below ~1 s the timer floor still applies (armed at now + 1 s, D-276); re-run the step with a new key if you want a longer wait to watch.

**Step 5 — a job that fails permanently.**

```bash
PERM=$(noop permanent '{"v":1,"mode":"permanent"}' 3); tick; jobrows; stats
```

Expected: `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`; row `dead`, att 1 (not 3: `Permanent` does not retry), outcome `failed`, `last_error` `pipeline: noop: permanent failure requested by the payload`; `stats` `default.dead` 2.

**Step 6 — re-queue a dead job with the documented `UPDATE` (Story 4.8 query, D-371).** First "fix the cause" (here: change what the payload asks for), then re-queue:

```bash
wsql "UPDATE jobs SET payload = jsonb_set(payload, '{mode}', '\"done\"') WHERE id = $RETRY"
wsql "UPDATE jobs SET status='queued', run_at=now(), attempts=0 WHERE id=$RETRY"
jobrows; tick; jobrows
```

Expected: after the UPDATE the row is `queued`, att 0, still showing outcome `failed` and the old `last_error` (the re-queue does not clear them); like step 3 it does not run until the tick. Tick → `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`; row `succeeded`, att 0, outcome `noop` (`last_error` kept, D-255).

**Step 7 — a restart recovers a stale lease (D-092 → D-296).**

```bash
SLOW=$(noop crash '{"v":1,"mode":"done","sleep_ms":30000}' 3); echo "id $SLOW"
tick 3; echo "curl exit $?"            # wake the lane; stop waiting after 3 s (the job sleeps 30 s)
jobrows                                # running, locked_by default-1
stopsrv KILL                           # kill -9: no shutdown sequence, no interrupted write
jobrows                                # still running — a lease nobody holds
start; logs 6; jobrows
```

Expected: `curl exit 28` (timeout) and a log `request cancelled` / `http request` 499 for the tick; row `running`, `locked_by` `default-1`; after `kill -9` the row is **unchanged** (`running`). After `start`: `job recovered` (WARN, `job_id` = `$SLOW`, attempt 1) **before** `http server started`; then `job started` (attempt 2) at once (the boot drain, D-277); row `queued` → `running`, att **1**, `last_error` `jobs: the process stopped while this job was running (boot recovery)`. About 30 s later: `job finished` (outcome `noop`), row `succeeded`, att 1. The lost run cost one attempt (D-296; ⏳ D-313 — if the owner reverts it, att stays 0). A row whose lost run reaches `max_attempts` would be `dead` instead (try `max_attempts` 1).

**Step 8 (optional) — contrast: graceful SIGTERM (D-093).**

```bash
SOFT=$(noop sigterm '{"v":1,"mode":"done","sleep_ms":30000}' 3)
tick 3; stopsrv TERM; logs 8; jobrows
start; sleep 32; jobrows
```

Expected (superseded by the real run — D-375/D-376: `server stopped` comes right after `shutting down`, the two final lines have no fixed order, the `logs` filter must also match `lane shutdown`, README uses `logs 9`; the README is authoritative): `shutting down`; ~20 s later `lane shutdown grace expired` (WARN), `job interrupted` (WARN), `job finished` (outcome `interrupted`), `workers stopped`, `server stopped`; row `queued`, att **0** (no attempt used), outcome `interrupted`. After `start` (no `job recovered` line — nothing was left `running`) it runs at once and ends `succeeded`, att 0.

**Step 9 (optional) — the production guard.**

```bash
stopsrv TERM; export SEED_DEMO_DATA=false; start
GUARD=$(noop guard '{"v":1,"mode":"done"}' 3); tick; jobrows
```

Expected: `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`; row `dead`, att 1, `last_error` `jobs: no handler registered for kind "noop"` — the handler never ran.

**Step 10 — final stats, stop, clean up.**

```bash
stats; stopsrv TERM; tail -n 3 "$WT/ask.log" | jq -c '{msg}'
docker compose exec -T db dropdb -U ask ask_walkthrough   # optional: only the scratch database
rm -r "$WT"
```

Expected: `workers stopped`, `server stopped` as the last lines (in either order — D-375; see the README).

### Testing standards

- stdlib `testing` + `reflect.DeepEqual`/go-cmp; unit tests `t.Parallel()`, `-race`; integration tests `//go:build integration`, no `t.Parallel()`, `make test-integration` (`-p 1`, D-099). No fixed `time.Sleep` to wait for async work (the handler's own sleep is the behaviour under test and is ctx-bounded). Failure modes first (bad payload, cancelled ctx, production guard).
- The retry-by-timer and boot-recovery mechanics are already proven by `internal/jobs` integration tests (D-284, D-305); do not duplicate them with the real 0–30 s backoff in `cmd/ask` (slow and random). The walkthrough is the owner-facing proof; the tests prove the guard and the handler.

### Architecture guardrails

- `pipeline` → `jobs` only (no `service`, no `store`): the handler has no dependencies. `jobs` keeps knowing nothing about news; `noop` is a generic test kind.
- Payloads and decoders live in `jobs/payloads.go` (project-context "Payloads"). Kind/lane/timeout tables stay in one place.
- Handler contract: return a `Result`, never panic on bad input, never retry in a loop, respect ctx.
- No change to `Queue.Finish`, the result table, backoff, the lane loop, recovery, shutdown, scheduler or httpapi.

### Java / Spring comparison for the owner

- `noop` ≈ a `@Profile("dev")` test bean registered into the handler map only in the dev profile; `SEED_DEMO_DATA` plays the profile. In production the map has no entry, so the dispatcher's "no handler" branch dead-letters the message — like a JMS message with no listener going to the DLQ.
- The hand `INSERT` ≈ inserting a row straight into Quartz's `QRTZ_TRIGGERS` table: Quartz would not notice until its next poll; here there is no poll at all (zero idle DB calls), so the operator "pokes" the scheduler with `/internal/tick` — ≈ `scheduler.triggerJob()` from JMX.
- `kill -9` ≈ `kill -9` on a JVM holding a Quartz JDBC JobStore lock: the row stays "acquired" until a node's recovery (`requestsRecovery`) runs at start-up; here recovery runs at boot before the HTTP port opens.

### Previous story intelligence (4.1–4.6)

- 4.1 D-253/D-262/D-272: `Enqueue` validation is in the pure `prepare`; no `kind` CHECK in the DB (kinds grow — this is the kind D-262 had in mind); a row on the wrong lane is refused by `JobFromRow`.
- 4.2 D-276/D-277/D-282: timer earliest-wins with a 1 s floor; every worker drains at start; DEBUG `lane timer armed` carries `next_run_at` — the walkthrough needs `LOG_LEVEL=debug` to show it. Worker names are `<lane>-<n>` from 1 (`default-1`).
- 4.3 D-296/D-297/D-305: recovery before listen, counts an attempt, kills at `max_attempts`; ⏳ D-313 still open. D-311: a real-binary run on `ask` once applied a migration there — the reason this story uses a scratch DB.
- 4.5 D-340/D-345/D-346: the first tick/boot on a fresh DB runs the purge; never date test data more than 30 days back.
- 4.6 D-351/D-358/D-361 and its "Notes for later stories": `processed` counts results written during the call; `remaining` counts due jobs only, so a pending retry gives `remaining: 0` + `idle` — the walkthrough says so; real-binary checks used a scratch DB that was dropped afterwards (`ask_scratch_46`), port 18046 — this story uses 8765 (D-332 precedent).
- Patterns: README must quote log messages exactly; a mutation list in the Debug Log; `make test-integration` twice; no attribution lines anywhere.

### Git intelligence

Last commits: `54e4019` (Epic 3 story files, decisions, journal), `e3aabc4` (Epic 3 guide chapter), `2293d86` (Epic 3 code). Stories 4.1–4.6 are complete in the working tree and **not committed**; build on the working tree, do not commit.

### Latest technical notes

- Go 1.23+ timers: an unreferenced or stopped `time.Timer` is collected and `Stop` never needs a channel drain; `defer t.Stop()` is enough in the `select` pattern.
- `docker compose exec -T` (no TTY) is required when the command's output is captured into a shell variable (`$(wval …)`).
- `curl --max-time 3` exits 28 on timeout; the server sees the client go and logs the tick as 499 `request cancelled` — the jobs it woke keep running (workers do not depend on the request).
- No library or version changes in this story.

### Project Structure Notes

- New: `internal/pipeline/noop.go`, `internal/pipeline/noop_test.go`.
- Modified: `internal/jobs/{payloads.go,payloads_test.go,queue.go,queue_test.go,registry_test.go}`, `cmd/ask/{main.go,main_integration_test.go}`, `backend-go/README.md`, `backend-go/.env.example`, `docs/debugging-guide-go.md`, `_bmad-output/implementation-artifacts/deferred-work-v2.md`.
- Variance: the architecture's kinds table has no `noop` row (dev-only kind added by D-086 in the epics) — recorded under DW-77.

### Notes for later stories (do not implement here)

- **4.8 guide chapter:** link the README walkthrough; its SQL section's re-queue query must stay byte-identical to step 6's; failure catalogue entries "job stuck `queued` after a hand INSERT/UPDATE → nothing notified the lane, tick it" and "noop dead with no handler registered → `SEED_DEMO_DATA` is false"; explain D-296 vs D-093 with steps 7–8.
- **Epic 6:** the walkthrough can be extended with a deferral (`Defer`) once real outcomes `deferred_budget`/`deferred_overloaded` exist — not with `noop`.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 4, Stories 4.1–4.8 (4.7 AC)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Pipeline Architecture (jobs table per kind, concurrency model, job results and attempt accounting, boot, graceful shutdown), dev setup (`SCHEDULER_ENABLED=false` + tick)
- `_bmad-output/project-context-v2-go.md` → Jobs/queue rules, Layering, Logging keys and levels, Testing Rules, Local dev
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-012, D-014, D-037, D-066, D-072, D-086, D-092, D-093, D-253, D-255, D-256, D-262, D-272, D-274, D-276, D-277, D-282, D-293, D-295, D-296, D-297, D-311, D-313, D-318, D-332, D-336, D-340, D-346, D-351, D-358, D-365…D-374
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-77
- Code: `backend-go/internal/jobs/{payloads.go,queue.go,registry.go,lane.go,result.go,backoff.go}`, `backend-go/internal/pipeline/housekeeping.go`, `backend-go/internal/service/tick.go`, `backend-go/cmd/ask/main.go`, `backend-go/internal/store/migrations/00007_create_jobs_and_schedule_runs.sql`

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode, 2026-12-06)

### Debug Log References

- **Task 0:** the seven `"noop"`-as-unknown-kind test strings → `"no_such_kind"` (payloads, queue ×2, registry, lane ×2, drain, queue-integration); `make test` and `go test -tags integration ./internal/jobs/` green before the kind was added.
- **Walkthrough run (Task 6), 2026-12-06, DB `ask_walkthrough` on the compose server (localhost:55432), port 8765, built binary, `LOG_LEVEL=debug`, `SCHEDULER_ENABLED=false`, token from `openssl rand -hex 32` inside the running shell only.** Two full runs (11:16–11:18Z and 11:19–11:21Z UTC); README pastes run 2. DB vs host clock: 11:19:11 / 11:19:11 (no skew).
  - Step 0: `migrations applied`, `demo data seeded`, `lane started` ×2, `schedule loaded`, `http server started`, `scheduler disabled` — as expected.
  - Step 1: ticks `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}` then `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}`; job 1 housekeeping `succeeded`/`purged`; `last_slot` `2026-12-05T20:30:00.000000Z`; `schedule slot enqueued` with `catch_up:false` — as expected.
  - Step 3: row `queued` att 0 before the tick, `oldest_due_s` 3; tick `{"enqueued":0,"processed":1,…}`; `succeeded`/`noop` att 0 — as expected.
  - Step 4: tick `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`; `queued` att 1, `due_in_s` 27, `oldest_due_s` null; `job retry scheduled` WARN; `lane timer armed` `next_run_at` 11:19:43.461227Z. **Retry delay drawn: 26.98 s (run 2), 15.47 s (run 1).** Attempt 2 started 9 ms after `next_run_at`, last `http request` before it was the stats call 27 s earlier; `job dead` ERROR, row `dead` att 2 — as expected.
  - Step 5: `dead` att 1, permanent error text, stats `dead` 2 — as expected.
  - Step 6: after the re-queue `queued` att 0 with `outcome failed` and old `last_error`; tick → `succeeded` att 0, `last_error` kept — as expected.
  - Step 7: `curl exit 28`; old process logged `request cancelled` + `http request` 499; row `running`/`default-1` before and after `kill -9`; restart: `job recovered` (WARN, job 5, attempt 1) before `http server started` (and before `demo data seeded`); `job started` attempt 2 at once; row `running` att 1 with the boot-recovery `last_error`; 30 s later `succeeded` att 1 — **recovered job's attempts: 1** (D-296; ⏳ D-313).
  - Step 8: `shutting down`, **`server stopped` immediately**, 20 s later `lane shutdown grace expired`, `job interrupted`, `job finished` (`interrupted`), `workers stopped`; row `queued` att 0 `interrupted`; after restart no `job recovered`, `succeeded` att 0. **Differs from the story text** (which put `server stopped` last) — D-375.
  - Step 9: `SEED_DEMO_DATA=false` → row `dead` att 1 `jobs: no handler registered for kind "noop"` — as expected.
  - Step 10: last three lines `shutting down`, `server stopped`, `workers stopped` (run 1: `workers stopped` before `server stopped`) — order not fixed, D-375. `ask_walkthrough` dropped (list check: 0); scratch dir removed; no 64-hex string in the captured output or log.
- **Mutation checks (Task 8.2)**, each applied, run, restored byte-for-byte (`cmp`):
  - M1 `RegisterNoop` ignores `enabled` → `TestRegisterNoopOnlyWhenEnabled` FAIL, `TestRunNoopIsDevOnly` FAIL.
  - M2 `prepare` noop refusal disabled → `TestPrepareRejects/dev-only_noop_kind` FAIL.
  - M3 `main` passes `true` → `TestRunNoopIsDevOnly` FAIL.
  - M4 timer/ctx `select` replaced by `time.Sleep` → `TestHandleNoopCancelledSleepRetries` FAIL at 1.00 s (first version of the test failed only after 60 s; reworked with a goroutine + 1 s bound, D-377).
  - M5 `DecodeNoop` accepts any mode (handler maps it to `done`) → `TestDecodeNoop/{missing,empty,unknown}_mode` FAIL.
- Lint: `revive context-as-argument` on the story's `insertNoop(t, ctx, …)` signature → ctx first (D-378).

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created (bmad-create-story, autonomous, 2026-12-06).
- `jobs.KindNoop` (default lane, 2 min timeout), `NoopPayload`/`DecodeNoop` with the three modes and the 0–60000 `sleep_ms` range; `Queue.prepare` refuses `noop` after the unknown-kind check (D-366 a).
- `pipeline.HandleNoop` (bad payload → `Permanent`; ctx-aware timer sleep → `Retry("pipeline: noop: sleep: …")`; `Done("noop")` / `Retry(errNoopRetry)` / `Permanent(errNoopPermanent)`; no log line) and `pipeline.RegisterNoop(reg, enabled)`; `main` calls it once with `cfg.SeedDemoData` (D-366 b). No new route, env var, log message/key, migration, query or dependency.
- Tests: `TestDecodeNoop` (15 cases), `LaneOf`/`timeoutOf` rows, `TestPrepareRejects` noop row, registry accepts `noop`, `noop_test.go` (modes, bad payloads, cancelled sleep bounded at 1 s, register off/on/twice), `cmd/ask` `TestRunNoopIsDevOnly` and `TestRunNoopModes` (exact tick body `{"enqueued":1,"processed":3,"remaining":0,"stopped_by":"idle"}`).
- Walkthrough run twice end to end on the real binary; README `### Queue walkthrough (dev only, Story 4.7)` holds the commands and run 2's real outputs. Real behaviour that differs from the story text: shutdown log order (D-375); `logs` filter extended (D-376).
- Docs: README status sentence, `SEED_DEMO_DATA` row, Layout rows; `.env.example` comment; debugging guide env row and "accidentally true" entry; DW-77 note (architecture kinds table lacks `noop`).
- Checks: `gofmt -l` empty; `go build ./...`; `go vet ./...` and `-tags integration`; `golangci-lint run --build-tags integration` 0 issues; `make test` green; `make test-integration` green 3 times.

### File List

- backend-go/internal/jobs/payloads.go
- backend-go/internal/jobs/payloads_test.go
- backend-go/internal/jobs/queue.go
- backend-go/internal/jobs/queue_test.go
- backend-go/internal/jobs/registry_test.go
- backend-go/internal/jobs/lane_test.go
- backend-go/internal/jobs/drain_test.go
- backend-go/internal/jobs/queue_integration_test.go
- backend-go/internal/pipeline/noop.go (new)
- backend-go/internal/pipeline/noop_test.go (new)
- backend-go/cmd/ask/main.go
- backend-go/cmd/ask/main_integration_test.go
- backend-go/README.md
- backend-go/.env.example
- docs/debugging-guide-go.md
- _bmad-output/implementation-artifacts/deferred-work-v2.md
- _bmad-output/planning-artifacts/decision-log-v2.md
- _bmad-output/implementation-artifacts/sprint-status-v2.yaml
- _bmad-output/implementation-artifacts/v2-4-7-operator-walkthrough-run-the-full-queue-locally.md

### Change Log

- 2026-12-06: Story created (bmad-create-story, autonomous): status ready-for-dev; decisions D-365…D-374.
- 2026-12-06: Implemented (bmad-dev-story, autonomous): dev-only `noop` kind, enqueue refusal, handler + guarded registration, tests, walkthrough run twice on the real binary and documented in the README with real outputs; decisions D-375…D-379; status review.
- 2026-12-06: Code review (bmad-code-review, autonomous): 5 patches applied, 1 deferred (DW-91), triage D-380; status done.
