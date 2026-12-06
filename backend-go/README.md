# backend-go — ASK v2 API and workers

The Go rewrite of the ASK backend. It will serve the same HTTP contract as the v1 Python backend (`../backend/`, kept unchanged) to the unchanged Next.js frontend, store data in PostgreSQL and run the news pipeline in-process.

The module is being built story by story (see `../_bmad-output/planning-artifacts/epics-v2.md`). Right now it contains typed configuration, an injectable clock, JSON logging, an HTTP server that answers `GET /` and `GET /health` (and the `GET /health/` 307) like v1, the PostgreSQL foundation: a connection pool, transactions with post-commit hooks, embedded goose migrations and `GET /ready`, the v1 contract types (domain types, pinned timestamp format, DTOs) and the structural parity harness that compares v2 answers with recorded v1 responses, and the news endpoints on PostgreSQL — `GET /news/` (feed), `GET /news/{id}` (one article), `GET /news/categories`, and the v1 307 redirects `GET /news` → `/news/`, `GET /news/{id}/` → `/news/{id}` (tables `news_items`, `ai_analyses`; v1's five demo articles with `SEED_DEMO_DATA=true`), and the daily brief `GET /daily-brief/` — today's brief by the Bangkok calendar date, else yesterday's with `is_fallback: true`, else 404 — with its `GET /daily-brief` 307 (table `daily_briefs`; v1's demo brief with `SEED_DEMO_DATA=true`; no brief is generated yet — that is Epic 7), and the trends endpoints `GET /trends/` (active themes: not superseded, newest article less than 48 h old, newest first) and `GET /trends/{id}` (the theme with its articles newest first; 404 unknown, **410** superseded or archived), with the 307s `GET /trends` → `/trends/` and `GET /trends/{id}/` → `/trends/{id}` (tables `themes`, `theme_articles`; no themes exist until the themes job, Epic 7 Story 7.2, so the list is `[]` — the demo seed writes none, as in v1), and the market endpoints: `GET /market/snapshot` (the stored snapshot or 404 `No market snapshot available`; v1's demo snapshot with `SEED_DEMO_DATA=true`) and `GET /market/sectors` (stored sectors in order, `[]` when none — nothing writes them yet), plus v1's static legacy mock data `GET /market/overview`, `/ticker`, `/indices`, served **only with `SEED_DEMO_DATA=true`** and 404 otherwise (D-112) (tables `market_snapshot`, `sector_performance`; no market-data provider exists — `internal/market` is an interface stub until the owner chooses one, D-052). Machine routes are protected (Story 3.1): with `WEBHOOK_TOKEN` set, `POST /webhooks/news-ingest` and `POST /webhooks/ai-analysis` require `Authorization: Bearer <WEBHOOK_TOKEN>` (401 otherwise) and are rate-limited per client IP (1 request/s, burst 10, 429 with `Retry-After`). Without the token they are not registered (404); v1's other four webhooks are never registered (404). `POST /webhooks/news-ingest` stores an article (Story 3.2): v1's payload and response, duplicates found by `source_url` and then by the normalised content hash (markup, case and spacing ignored) and answered with the existing id, every invalid field in one 422, 413 over 1 MiB (differences from v1 in `../docs/api.md`, "v2 backend"). No analysis is queued yet (AI arrives in Epic 6). `POST /webhooks/ai-analysis` attaches or replaces an article's analysis by hand (Story 3.3): v1's payload and response (`attached` / `updated`), 404 `News item not found` for an unknown article, at most 3 sectors and 5 stocks (more is a 422 — a change from v1), list-element errors with their index, 413 over 1 MiB, `analysis_at` kept as sent; the analysis is stored with `source='webhook'`, so the future AI worker never re-analyses that article, and no Claude call is made (details in `../docs/api.md`, "v2 backend"). The job queue's tables `jobs` and `schedule_runs` and the `internal/jobs` enqueue/result API exist (Story 4.1); `internal/jobs` also has the lane workers (claim with `SKIP LOCKED`, DB-armed timer, Story 4.2). `main.go` runs both lanes (Story 4.3: boot recovery of jobs left `running`, 20 s graceful shutdown that re-queues interrupted jobs) with a handler registry by kind (so far: `housekeeping`, Story 4.5). `internal/scheduler` has the typed Bangkok schedules and the minute due-check with catch-up (Story 4.4); `main.go` runs it (`SCHEDULER_ENABLED`) with one schedule so far: `housekeeping`, daily at 03:30 Bangkok (Story 4.5) — it deletes, in one transaction, themes superseded or archived more than 7 days ago, articles published more than 30 days ago (with their analyses and theme links, by cascade) and jobs finished more than 14 days ago; the other schedules arrive with their handlers (ingest 5.3, brief/themes 7.x). A schedule that never ran is caught up at boot, so the first start on a database runs the purge at once (the demo seed is dated relative to the start and written before the scheduler starts, so a boot never purges it; a process left running more than 30 days without a restart purges it like any other article). With `INTERNAL_TOKEN` set, the operator endpoints exist (Story 4.6): `POST /internal/tick` runs the scheduler's due-check, wakes both lanes and waits — without polling the database — until they are idle, `TICK_MAX_JOBS` results were written or `TICK_MAX_SECONDS` passed, then answers `{"enqueued","processed","remaining","stopped_by"}`; `GET /internal/stats` answers the queue per lane, the oldest due job's age and each schedule's last slot and last success (`articles` and `claude` are placeholders until Epics 5–6). Details in `../docs/api.md`, "Operator endpoints". With `SEED_DEMO_DATA=true` the dev-only job kind `noop` is also registered (Story 4.7): it lets you watch schedule → job → retry → dead → re-queue and a crash recovery by hand, in the [queue walkthrough](#queue-walkthrough-dev-only-story-47).

```bash
docker compose up -d db     # local PostgreSQL 18 on localhost:55432 (dev db "ask", test db "ask_test")
cp .env.example .env        # once
make run                    # migrates, then serves on :8000 (the v1 port)
```

Stop it with Ctrl-C (SIGINT) or SIGTERM, which waits up to 20 s for requests still in progress, then closes the database pool.

```bash
curl -i localhost:8000/health                            # {"status":"healthy"} — never touches the database
curl -i localhost:8000/ready                             # {"status":"ready","ai":"disabled"}, or 503 {"status":"unavailable"}
curl -i -H 'X-Request-ID: my-id-1' localhost:8000/      # the id is echoed and appears in the log line
curl -s localhost:8000/daily-brief/                      # the brief (needs SEED_DEMO_DATA=true until Epic 7), or 404 {"detail":"No daily brief available"}
curl -s localhost:8000/trends/                           # [] until the themes job (Epic 7, Story 7.2) writes themes
curl -s localhost:8000/market/snapshot                   # the demo snapshot (SEED_DEMO_DATA=true), or 404 {"detail":"No market snapshot available"}
curl -s localhost:8000/market/overview                   # v1's legacy demo data with SEED_DEMO_DATA=true, else 404 {"detail":"No market overview available"}
# needs WEBHOOK_TOKEN in .env (a throwaway local value: openssl rand -hex 32); a second identical call answers "duplicate" with the same event_id
curl -s -H "Authorization: Bearer $WEBHOOK_TOKEN" -H 'Content-Type: application/json' localhost:8000/webhooks/news-ingest \
  -d '{"headline":"Test","source":"Me","source_url":"https://example.com/1","published_at":"2026-12-06T09:00:00+07:00","category":"พลังงาน","content":"<p>Some text</p>"}'
# needs INTERNAL_TOKEN in .env (another throwaway value); with SCHEDULER_ENABLED=false this is how slots run
curl -s -X POST --max-time 270 -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8000/internal/tick   # {"enqueued":…,"processed":…,"remaining":…,"stopped_by":"idle"}
curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8000/internal/stats
```

## Prerequisites

- Go 1.27 (`go version`)
- Docker with Compose (`docker compose version`) for the local PostgreSQL
- golangci-lint v2.15.0 (only for `make lint`)
- sqlc v1.31.1 (only for `make generate`: `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`)

## Commands

| Command | What it does |
|---|---|
| `make run` | Loads `.env` if it exists, then runs `go run ./cmd/ask` (migrate if `MIGRATE_ON_START`, seed the demo articles if `SEED_DEMO_DATA`, then serve) |
| `make test` | Runs every unit test with the race detector: `go test -race ./...` (no database needed) |
| `make test-integration` | Unit **and** integration tests against PostgreSQL: `go test -race -count=1 -tags integration -p 1 ./...` with `TEST_DATABASE_URL` (default: the compose test database `ask_test`). Needs `docker compose up -d db` |
| `make lint` | Runs `golangci-lint run` with the pinned linter set in `.golangci.yml` (to lint the integration tests too, run `golangci-lint run --build-tags integration` directly; `make lint` takes no arguments) |
| `make generate` | Runs `sqlc generate`: `internal/store/queries/*.sql` → `internal/store/sqlc/` (commit the result) |
| `make migrate` | Loads `.env`, then `go run ./cmd/ask migrate up`: applies pending migrations over `DATABASE_URL_DIRECT` and exits |
| `make migrate-status` | Loads `.env`, then `go run ./cmd/ask migrate status`: one `migration` line per embedded migration (`applied`/`pending`) and a `migration status` line with `db_version` and `pending` |
| `make fixtures` | Re-records the v1 contract fixtures in `testdata/contract/` from the unmodified v1 app under a frozen clock (needs `python3.13` and PyPI access; not run in CI). See `testdata/contract/README.md` |

Run one package or one test: `go test ./internal/config -run TestLoadDefaultsAndOverrides -v`. An integration test: `TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_test?sslmode=disable' go test -tags integration ./internal/store -run TestWithTx -v -count=1`.

### Local database

`docker-compose.yml` runs `postgres:18` with host port **55432** (not 5432, so it never collides with a PostgreSQL already installed on the machine). On the first start of its volume it creates two databases: `ask` (dev, used by `.env`) and `ask_test` (integration tests; each test resets the tables it uses, so never point `TEST_DATABASE_URL` at data you want to keep). The user and password `ask`/`ask` are local-only throwaway values.

| Command | Effect |
|---|---|
| `docker compose up -d db` | start (waits for nothing; `docker compose ps` shows `healthy` after a few seconds) |
| `docker compose stop db` | stop, keep the container and data |
| `docker compose down` | remove the container; the data stays in the `ask-pgdata` volume |
| `docker compose down -v` | remove the container **and** the volume (all local data; `ask_test` is re-created on the next start) |
| `docker compose exec db psql -U ask -d ask` | open `psql` on the dev database |

### Queue walkthrough (dev only, Story 4.7)

A walkthrough you run by hand to watch the job queue's reliability patterns before any news source or AI is connected: **schedule → job → retry → dead → re-queue**, plus a crash and its recovery. It uses the dev-only job kind `noop`, which exists only with `SEED_DEMO_DATA=true` (D-086, D-366): `jobs.Enqueue` refuses it in every environment, and without the dev switch its handler is not registered, so a hand-inserted `noop` row dies with `jobs: no handler registered for kind "noop"` instead of running (step 9). There is no HTTP route that creates jobs; you create them with the SQL `INSERT` below and wake the workers with `POST /internal/tick` (D-365).

Run every command in `backend-go/`, in **one** terminal (the commands define shell variables and functions). You need `docker compose`, `jq`, `curl` and `openssl`. It takes about 5 minutes. The outputs below are the **real** outputs of a run on 2026-12-06 (ids, times and the random retry delay will differ in yours). Log output is trimmed to the lines each step is about.

The walkthrough runs on its own scratch database `ask_walkthrough`, never on `ask` (your dev data: the first tick runs the housekeeping purge) and never on `ask_test` (integration tests drop its tables). It runs the **built binary** with explicit environment variables, never `make run` (which reads `.env` and would point `DATABASE_URL` back at `ask`) and never `go run` (`kill -9` would kill the `go run` wrapper, not the server) (D-369).

**Step 0 — pre-flight.** Create the scratch database, check the clock, build, start.

```bash
docker compose up -d --wait db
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
start() { if curl -sf localhost:8765/health >/dev/null; then echo "port 8765 already answers: stop that server first"; return 1; fi
          "$WT/ask" >>"$WT/ask.log" 2>&1 & echo $! >"$WT/ask.pid"
          until curl -sf localhost:8765/health >/dev/null; do
            kill -0 "$(cat "$WT/ask.pid")" 2>/dev/null || { echo "ask exited: tail $WT/ask.log"; return 1; }; sleep 0.2; done; }
stopsrv() { kill -"${1:-TERM}" "$(cat "$WT/ask.pid")"; while kill -0 "$(cat "$WT/ask.pid")" 2>/dev/null; do sleep 0.5; done; }
tick()  { curl -s -X POST --max-time "${1:-270}" -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8765/internal/tick; local rc=$?; echo; return $rc; }
stats() { curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8765/internal/stats \
          | jq -c '{default: .queue.lanes.default, oldest_due_s: .queue.oldest_queued_age_seconds, housekeeping: .schedules.housekeeping}'; }
logs()  { jq -c 'select(.msg|test("^(job|lane timer|lane shutdown|schedule|scheduler|housekeeping|workers|shutting|server stopped|http server|request cancelled)"))
          | {t: .time[11:23], level, msg, job_id, attempt, outcome, err, next_run_at} | with_entries(select(.value != null))' "$WT/ask.log" | tail -n "${1:-12}"; }
jobrows() { wsql "SELECT id, kind, status, attempts AS att, max_attempts AS max, outcome,
                round(extract(epoch FROM run_at - now()))::int AS due_in_s, locked_by, left(last_error, 70) AS last_error
                FROM jobs ORDER BY id"; }
start; logs
```

(`jobrows`, not `jobs`: `jobs` is a shell builtin. `logs` shows only the schedule and job lines; `jq -c . "$WT/ask.log"` shows everything, including the `http request` lines. `start` refuses to run if something already answers on port 8765 — a server left over from an earlier run would otherwise answer instead — and stops waiting if the binary exits. In `jobrows`, `att` is the `attempts` column: attempts **used up** (failed or lost runs); a run that succeeds or is interrupted uses none. The log's `attempt` is the number of the run, `attempts + 1`, so a job that succeeds first time shows `att` 0 next to `job started` with `attempt` 1.)

```
11:19:11
11:19:11
{"t":"11:19:12.651","level":"INFO","msg":"schedule loaded"}
{"t":"11:19:12.651","level":"INFO","msg":"http server started"}
{"t":"11:19:12.651","level":"INFO","msg":"scheduler disabled"}
```

The whole boot (`jq -c '{t: .time[11:23], level, msg}' "$WT/ask.log"`): `service configured`, `migrations applied`, `demo data seeded`, `lane started` ×2, `schedule loaded`, `webhook routes disabled: WEBHOOK_TOKEN not set`, `http server started`, `scheduler disabled`, then `lane idle` (DEBUG) from each worker's start drain.

**Step 1 — schedule → job (D-012, D-318).** The scheduler loop is off; the tick runs its due-check. A schedule that never ran enqueues its most recent slot (catch-up) — here housekeeping's 03:30 Bangkok slot, which runs the purge at once.

```bash
tick; tick; jobrows; stats; logs 5
```
```
{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}
{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by | last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53353 |           |
(1 row)

{"default":{"queued":0,"running":0,"dead":0,"deferred":0},"oldest_due_s":null,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T11:19:12.919173Z"}}
{"t":"11:19:12.914","level":"DEBUG","msg":"job enqueued","job_id":1}
{"t":"11:19:12.914","level":"INFO","msg":"schedule slot enqueued"}
{"t":"11:19:12.916","level":"INFO","msg":"job started","job_id":1,"attempt":1}
{"t":"11:19:12.919","level":"INFO","msg":"housekeeping purged","job_id":1,"attempt":1}
{"t":"11:19:12.920","level":"INFO","msg":"job finished","job_id":1,"attempt":1,"outcome":"purged"}
```

The second tick enqueues nothing: one job per slot (key `date:<Bangkok date>`). `last_slot` is 03:30 Bangkok on 2026-12-06 in UTC. The full `schedule slot enqueued` line carries `"schedule":"housekeeping","slot":"2026-12-05T20:30:00Z","catch_up":false` (`false`: a fresh database has no earlier slot it missed).

**Step 2 — the SQL that creates a job.** Every walkthrough job is a row written by this `INSERT` (`noop` below wraps it):

```sql
INSERT INTO jobs (kind, lane, payload, idempotency_key, max_attempts, run_at, sort_at, created_at, updated_at)
VALUES ('noop', 'default', '{"v":1,"mode":"done"}', 'walkthrough:done', 3, now(), now(), now(), now())
RETURNING id;
```

`lane` must be `default` (a row on the wrong lane is refused and dies, D-272); `idempotency_key` must be new (`UNIQUE (kind, idempotency_key)`: this plain `INSERT` has no `ON CONFLICT`, so a repeated key fails with `ERROR: duplicate key value violates unique constraint "uq_jobs_kind_idempotency_key"` and `noop` below returns an empty id — pick another key); `created_at`, `updated_at` and `sort_at` have no defaults (D-262). Payload: `{"v":1,"mode":"done"|"retry"|"permanent","sleep_ms":0-60000}` (`sleep_ms` optional).

```bash
noop() { wval "INSERT INTO jobs (kind, lane, payload, idempotency_key, max_attempts, run_at, sort_at, created_at, updated_at)
               VALUES ('noop', 'default', '$2', 'walkthrough:$1', $3, now(), now(), now(), now()) RETURNING id"; }
```

**Step 3 — a job created and run.** A row written outside `Enqueue` wakes no worker (no `AfterCommit` notify, D-014/D-037), so it waits until the tick.

```bash
DONE=$(noop done '{"v":1,"mode":"done"}' 3); echo "id $DONE"; sleep 3; jobrows; stats
tick; jobrows; logs 2
```
```
id 2
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by | last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53356 |           |
  2 | noop         | queued    |   0 |   3 |         |       -3 |           |
(2 rows)

{"default":{"queued":1,"running":0,"dead":0,"deferred":0},"oldest_due_s":3,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T11:19:12.919173Z"}}
{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by | last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53356 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |       -3 |           |
(2 rows)

{"t":"11:19:16.275","level":"INFO","msg":"job started","job_id":2,"attempt":1}
{"t":"11:19:16.275","level":"INFO","msg":"job finished","job_id":2,"attempt":1,"outcome":"noop"}
```

**Step 4 — a retry picked up by the DB-armed timer, then dead (D-066, D-256, D-255).** The job asks for a retry; with `max_attempts` 2 it gets exactly one retry. The delay is the production backoff: uniform in [0, 30 s) for the first retry.

```bash
RETRY=$(noop retry '{"v":1,"mode":"retry"}' 2); echo "id $RETRY"
tick; jobrows; stats; logs 4
```
```
id 3
{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                   last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53357 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |       -3 |           |
  3 | noop         | queued    |   1 |   2 |         |       27 |           | pipeline: noop: retry requested by the payload
(3 rows)

{"default":{"queued":1,"running":0,"dead":0,"deferred":0},"oldest_due_s":null,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T11:19:12.919173Z"}}
{"t":"11:19:16.478","level":"INFO","msg":"job started","job_id":3,"attempt":1}
{"t":"11:19:16.479","level":"WARN","msg":"job retry scheduled","job_id":3,"attempt":1,"err":"pipeline: noop: retry requested by the payload"}
{"t":"11:19:16.479","level":"INFO","msg":"job finished","job_id":3,"attempt":1,"outcome":"retry"}
{"t":"11:19:16.480","level":"DEBUG","msg":"lane timer armed","next_run_at":"2026-12-06T11:19:43.461227Z"}
```

`remaining` is 0 and `stopped_by` is `idle` because the retry is **not due yet** (it counts due jobs only); `oldest_due_s` is `null` for the same reason. The delay drawn in this run was 26.98 s. The worker read `min(run_at)` from the database and armed its timer for it. Now make **no** request and wait until `due_in_s` has passed (here 27 s), then:

```bash
jobrows; logs 4
```
```
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                   last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53387 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |      -34 |           |
  3 | noop         | dead      |   2 |   2 | failed  |       -3 |           | pipeline: noop: retry requested by the payload
(3 rows)

{"t":"11:19:16.480","level":"DEBUG","msg":"lane timer armed","next_run_at":"2026-12-06T11:19:43.461227Z"}
{"t":"11:19:43.470","level":"INFO","msg":"job started","job_id":3,"attempt":2}
{"t":"11:19:43.471","level":"ERROR","msg":"job dead","job_id":3,"attempt":2,"outcome":"failed","err":"pipeline: noop: retry requested by the payload"}
{"t":"11:19:43.471","level":"INFO","msg":"job finished","job_id":3,"attempt":2,"outcome":"failed"}
```

Attempt 2 started 9 ms after `next_run_at`, and the last `http request` line before it (not shown by `logs`; see `jq -c . "$WT/ask.log"`) is the `GET /internal/stats` at 11:19:16.576 — nothing but the lane timer woke the worker. If the random delay is below ~1 s the timer floor still applies (armed at now + 1 s, D-276); repeat the step with a new key if you want a longer wait to watch.

**Step 5 — a job that fails permanently.** `Permanent` does not retry: dead after 1 attempt of 3.

```bash
PERM=$(noop permanent '{"v":1,"mode":"permanent"}' 3); tick; jobrows; stats
```
```
{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                         last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53387 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |      -34 |           |
  3 | noop         | dead      |   2 |   2 | failed  |       -4 |           | pipeline: noop: retry requested by the payload
  4 | noop         | dead      |   1 |   3 | failed  |        0 |           | pipeline: noop: permanent failure requested by the payload
(4 rows)

{"default":{"queued":0,"running":0,"dead":2,"deferred":0},"oldest_due_s":null,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T11:19:12.919173Z"}}
```

The log has `job dead` (ERROR, `attempt` 1, `err` `pipeline: noop: permanent failure requested by the payload`).

**Step 6 — re-queue a dead job (D-371, D-383).** First fix the cause (here: change what the payload asks for), then re-queue with the guarded `UPDATE` of the [debugging guide's SQL section](../docs/debugging-guide-go.md#sql-for-the-queue): `AND status='dead'` makes a mistyped id of a `running` job change nothing instead of creating a second run of it, and `updated_at` records the change:

```bash
wsql "UPDATE jobs SET payload = jsonb_set(payload, '{mode}', '\"done\"') WHERE id = $RETRY"
wsql "UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=$RETRY AND status='dead'"
jobrows; tick; jobrows
```
```
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                         last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53387 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |      -34 |           |
  3 | noop         | queued    |   0 |   2 | failed  |        0 |           | pipeline: noop: retry requested by the payload
  4 | noop         | dead      |   1 |   3 | failed  |        0 |           | pipeline: noop: permanent failure requested by the payload
(4 rows)

{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                         last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------------------
  1 | housekeeping | succeeded |   0 |   3 | purged  |   -53387 |           |
  2 | noop         | succeeded |   0 |   3 | noop    |      -34 |           |
  3 | noop         | succeeded |   0 |   2 | noop    |        0 |           | pipeline: noop: retry requested by the payload
  4 | noop         | dead      |   1 |   3 | failed  |       -1 |           | pipeline: noop: permanent failure requested by the payload
(4 rows)
```

The re-queued row keeps `outcome` `failed` and the old `last_error` until its next result, and — like step 3 — it does not run until the tick. After it succeeds, `last_error` is still kept (`Done` does not clear it, D-255).

**Step 7 — a restart recovers a stale lease (D-092, D-296).** A job that sleeps 30 s is running when the server is killed with `kill -9` (no shutdown sequence at all).

```bash
SLOW=$(noop crash '{"v":1,"mode":"done","sleep_ms":30000}' 3); echo "id $SLOW"
tick 3; echo "curl exit $?"            # wake the lane; stop waiting after 3 s (the job sleeps 30 s)
jobrows                                # running, locked_by default-1
stopsrv KILL                           # kill -9: no shutdown sequence, no interrupted write
jobrows                                # still running — a lease nobody holds
start; logs 6; jobrows
```
```
id 5

curl exit 28
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                         last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------------------
...
  5 | noop         | running   |   0 |   3 |         |       -3 | default-1 |
(5 rows)

 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                         last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+------------------------------------------------------------
...
  5 | noop         | running   |   0 |   3 |         |       -3 | default-1 |
(5 rows)

{"t":"11:19:50.561","level":"INFO","msg":"request cancelled","err":"context canceled"}
{"t":"11:19:50.814","level":"WARN","msg":"job recovered","job_id":5,"attempt":1}
{"t":"11:19:50.819","level":"INFO","msg":"schedule loaded"}
{"t":"11:19:50.819","level":"INFO","msg":"http server started"}
{"t":"11:19:50.819","level":"INFO","msg":"scheduler disabled"}
{"t":"11:19:50.823","level":"INFO","msg":"job started","job_id":5,"attempt":2}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                              last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+----------------------------------------------------------------------
...
  5 | noop         | running   |   1 |   3 |         |       -4 | default-1 | jobs: the process stopped while this job was running (boot recovery)
(5 rows)
```

(`...` = rows 1–4, unchanged.) `curl` exits 28 (its 3 s timeout); the old process logged the tick as `request cancelled` and `http request` with status 499 — the job it woke kept running. Your shell also prints `Killed: 9` for the killed process. After `kill -9` the row is unchanged: `running`, locked by a worker that no longer exists. The restart logs `job recovered` (WARN) **before** `http server started` — recovery runs before the port opens (in the full log it even comes before `demo data seeded`) — and the worker's start drain claims the job again at once (`job started`, attempt 2). The lost run cost one attempt (`att` 0 → 1, D-296; ⏳ D-313 — if the owner reverts D-296, `att` stays 0). About 30 s later:

```bash
jobrows; logs 2
```
```
...
  5 | noop         | succeeded |   1 |   3 | noop    |      -36 |           | jobs: the process stopped while this job was running (boot recovery)
(5 rows)

{"t":"11:19:50.823","level":"INFO","msg":"job started","job_id":5,"attempt":2}
{"t":"11:20:20.828","level":"INFO","msg":"job finished","job_id":5,"attempt":2,"outcome":"noop"}
```

A row whose lost run reaches `max_attempts` would be `dead` instead (try `max_attempts` 1).

**Step 8 (optional) — contrast: graceful SIGTERM (D-093).** The same kind of job, stopped with SIGTERM instead.

```bash
SOFT=$(noop sigterm '{"v":1,"mode":"done","sleep_ms":30000}' 3)
tick 3; stopsrv TERM; logs 9; jobrows
start; sleep 32; jobrows
```
```

{"t":"11:20:20.828","level":"INFO","msg":"job finished","job_id":5,"attempt":2,"outcome":"noop"}
{"t":"11:20:23.407","level":"INFO","msg":"job started","job_id":6,"attempt":1}
{"t":"11:20:26.414","level":"INFO","msg":"request cancelled","err":"context canceled"}
{"t":"11:20:26.423","level":"INFO","msg":"shutting down"}
{"t":"11:20:26.423","level":"INFO","msg":"server stopped"}
{"t":"11:20:46.425","level":"WARN","msg":"lane shutdown grace expired"}
{"t":"11:20:46.430","level":"WARN","msg":"job interrupted","job_id":6,"attempt":1,"outcome":"interrupted"}
{"t":"11:20:46.430","level":"INFO","msg":"job finished","job_id":6,"attempt":1,"outcome":"interrupted"}
{"t":"11:20:46.430","level":"INFO","msg":"workers stopped"}
 id |     kind     |  status   | att | max |   outcome   | due_in_s | locked_by |                              last_error
----+--------------+-----------+-----+-----+-------------+----------+-----------+----------------------------------------------------------------------
...
  6 | noop         | queued    |   0 |   3 | interrupted |        0 |           |
(6 rows)

 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                              last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+----------------------------------------------------------------------
...
  6 | noop         | succeeded |   0 |   3 | noop    |      -33 |           |
(6 rows)
```

`server stopped` is the HTTP server's line: it drains in parallel with the workers and had nothing left to wait for, so it came at once; `workers stopped` came after the 20 s grace (`lane shutdown grace expired`), when the running job was cancelled and re-queued as `interrupted` with **no** attempt used (`att` 0). The two lines have no fixed order (step 10 shows the other order). The next start has no `job recovered` line — nothing was left `running` — and runs the job at once to `succeeded`, `att` 0.

**Step 9 (optional) — the production guard.** Without `SEED_DEMO_DATA=true` the `noop` handler is not registered.

```bash
stopsrv TERM; export SEED_DEMO_DATA=false; start
GUARD=$(noop guard '{"v":1,"mode":"done"}' 3); tick; jobrows; logs 2
```
```
{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |     kind     |  status   | att | max | outcome | due_in_s | locked_by |                              last_error
----+--------------+-----------+-----+-----+---------+----------+-----------+----------------------------------------------------------------------
...
  7 | noop         | dead      |   1 |   3 | failed  |        0 |           | jobs: no handler registered for kind "noop"
(7 rows)

{"t":"11:21:19.561","level":"ERROR","msg":"job dead","job_id":7,"attempt":1,"outcome":"failed","err":"jobs: no handler registered for kind \"noop\""}
{"t":"11:21:19.561","level":"INFO","msg":"job finished","job_id":7,"attempt":1,"outcome":"failed"}
```

The handler never ran: the row died at its first claim.

**Step 10 — final stats, stop, clean up.**

```bash
stats; stopsrv TERM; tail -n 3 "$WT/ask.log" | jq -c '{msg}'
docker compose exec -T db dropdb -U ask ask_walkthrough   # only the scratch database
rm -r "$WT"
unset DATABASE_URL DATABASE_URL_DIRECT PORT LOG_LEVEL MIGRATE_ON_START SEED_DEMO_DATA SCHEDULER_ENABLED INTERNAL_TOKEN   # or close the terminal: make run would inherit what .env does not set
```
```
{"default":{"queued":0,"running":0,"dead":2,"deferred":0},"oldest_due_s":null,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T11:19:12.919173Z"}}
{"msg":"shutting down"}
{"msg":"server stopped"}
{"msg":"workers stopped"}
```

`dead` 2 = jobs 4 and 7 (job 3 was re-queued and succeeded). `server stopped` and `workers stopped` are written concurrently (an earlier run printed them in the other order); the process exits after both.

## CI

The `backend-go` job in `../.github/workflows/ci.yml` runs on every pull request and on pushes to `main`, next to the v1 `backend` and `frontend` jobs. In `backend-go/` it checks, in order: `gofmt -l .` (fails and lists any unformatted file), `go mod tidy -diff` and `go mod verify`, `go vet ./...` (also with `-tags integration`), golangci-lint v2.15.0 with `.golangci.yml` and `--build-tags integration`, `sqlc diff` (fails if `internal/store/sqlc/` is stale — run `make generate`), `go test -race -count=1 ./...` (`-count=1` because the restored build cache also holds test results, and a cached pass would hide a flaky test), then `make test-integration` against a `postgres:18` service container on the same port as compose (55432). The job times out after 15 minutes. The Go version comes from `go.mod`. Run the same checks locally (with `docker compose up -d db`) with `test -z "$(gofmt -l .)" && go mod tidy -diff && go mod verify && go vet ./... && go vet -tags integration ./... && golangci-lint run --build-tags integration && sqlc diff && go test -race -count=1 ./... && make test-integration` (`gofmt -l` alone exits 0 even when it lists files).

`.golangci.yml` is pinned by the architecture (D-101). Do not add linters, exclusions or `//nolint` comments without a new row in `../_bmad-output/planning-artifacts/decision-log-v2.md`.

## Configuration

All configuration comes from environment variables, parsed once at startup by `internal/config`. For local development copy the example file: `cp .env.example .env`. `make run` (and `make migrate`) sources `.env` as a shell script, so its values replace the same variables set in your shell, and any line that fails (a syntax error, or an unquoted value with a space) stops `make` before Go starts. An unset or empty variable uses its default; a missing **required** variable or an invalid value stops the process with one log line that names the variable, for example:

```
{"time":"...","level":"ERROR","msg":"service failed","err":"config: PORT: must be an integer from 1 to 65535, got \"abc\""}
```

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8000` | HTTP port (1–65535) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated CORS origins, each exactly `http(s)://host[:port]` (no path, trailing slash, `*` or default port such as `:80`/`:443`) |
| `DATABASE_URL` | **required** | PostgreSQL URL for the app pool (Neon: the *pooled* endpoint). Pool: max 4 connections, min 0, idle 1 min, connect timeout 10 s, no server-side prepared statements |
| `DATABASE_URL_DIRECT` | **required** | PostgreSQL URL used only by migrations (Neon: the *unpooled* endpoint, because the migration lock lives in one session). Locally both URLs are the same |
| `MIGRATE_ON_START` | `true` | `true` or `false`: apply pending migrations before the server starts |
| `NEWS_RETENTION_DAYS` | `7` | Integer 1–3650: `GET /news/` lists articles published in the last N × 24 h |
| `SEED_DEMO_DATA` | `false` | `true` or `false`: at startup, write v1's five demo articles (`news-001`…`news-005`, with analyses) and v1's daily brief (dated by the UTC date of the start, like v1), timestamps relative to the start time; rerunning refreshes them (a brief written by the brief job is never overwritten), so the daily purge never removes them while the process restarts at least every 30 days. Also registers the dev-only `noop` job kind for the [queue walkthrough](#queue-walkthrough-dev-only-story-47) (Story 4.7; with `false` a `noop` row dies unrun). Dev only — production starts empty |
| `WEBHOOK_TOKEN` | *(unset)* | Bearer token of `POST /webhooks/*`; at least 32 visible ASCII characters, no spaces. Unset or blank: the webhook routes are not registered (404). Never commit one; generate a throwaway local value with `openssl rand -hex 32` |
| `INTERNAL_TOKEN` | *(unset)* | Bearer token of `POST /internal/tick` and `GET /internal/stats`, same rules, and it must differ from `WEBHOOK_TOKEN` (boot fails otherwise, D-221). Unset: those routes are not registered |
| `TRUSTED_PROXY_HEADER` | *(unset)* | Header the host's proxy writes the client IP into, used only by the machine-route rate limit: `Fly-Client-IP` on Fly.io, `X-Forwarded-For` on Render (the right-most entry is used). Unset, header missing or not an IP: the TCP peer address. Set it only behind such a proxy |
| `JOB_MAX_DEFERRALS` | `50` | Integer 1–1000: the deferral that reaches this count marks the job `dead` with outcome `deferral_limit` (D-106). Read by the job queue |
| `ANALYSIS_CONCURRENCY` | `2` | Integer 1–4: workers of the analysis lane = Claude calls in parallel (the default lane always has 1 worker). Anything else fails the boot |
| `SCHEDULER_ENABLED` | `true` | `true` or `false` (any letter case): run the in-process scheduler's minute loop. `false` = no schedule fires; operate manually through `POST /internal/tick` (Story 4.6). Anything else fails the boot |
| `TICK_MAX_JOBS` | `20` | Integer 1–1000: `POST /internal/tick` stops waiting once this many job results were written during the call (`stopped_by: max_jobs`). Anything else fails the boot |
| `TICK_MAX_SECONDS` | `240` | Integer 1–600: `POST /internal/tick` stops waiting after this many seconds (`stopped_by: max_seconds`); the tick's write deadline is this + 15 s, so callers need an HTTP timeout of at least that. Anything else fails the boot |

When the configuration is printed or logged, any variable whose name contains `TOKEN`, `KEY`, `PASSWORD` or `URL` is shown as `[REDACTED]`. Errors about those variables name the variable but never repeat its value (`config: DATABASE_URL: required, not set`, `config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)`, `store: DATABASE_URL_DIRECT: invalid connection string (value not shown)`).

## Logs

Every line is one JSON object on stdout, with `time` in UTC. The level comes from `LOG_LEVEL`, so `warn` hides the INFO lines below. Each request gets a `request_id`: the incoming `X-Request-ID` header if it is 1–64 characters of `A-Z a-z 0-9 . _ -`, otherwise a new UUID. It is sent back in the `X-Request-ID` response header and is on every line logged for that request.

| `msg` | Level | When | Fields |
|---|---|---|---|
| `service configured` | INFO | config loaded | `port`, `log_level` |
| `migrations applied` | INFO | after migrating (boot with `MIGRATE_ON_START=true`, or `ask migrate up`); `applied` = 0 when nothing was pending | `applied`, `db_version` |
| `migrations skipped` | INFO | boot with `MIGRATE_ON_START=false` | — |
| `migration` | INFO | `ask migrate status`, one per embedded migration | `migration` (file name), `state` (`applied`/`pending`) |
| `migration status` | INFO | `ask migrate status`, last line | `db_version`, `pending` |
| `demo data seeded` | INFO | boot with `SEED_DEMO_DATA=true`, after migrations and before listening | — |
| `webhook routes disabled: WEBHOOK_TOKEN not set` | INFO | boot without `WEBHOOK_TOKEN`: `/webhooks/*` answer 404 | — |
| `internal routes disabled: INTERNAL_TOKEN not set` | INFO | boot without `INTERNAL_TOKEN`: `/internal/*` answer 404 | — |
| `http server started` | INFO | listening | `addr` |
| `http request` | INFO | after each request | `request_id`, `method`, `path`, `status`, `duration_ms` |
| `auth rejected: no bearer token` | INFO | a machine route was called without exactly one `Authorization: Bearer <token>` header (missing, other scheme, no `Bearer ` prefix); the client got 401 `{"detail":"Unauthorized"}`. The header value is never logged | `request_id`, `client_ip` |
| `auth rejected: wrong token` | INFO | a machine route was called with a bearer token that is not the configured one; 401. Neither token is logged | `request_id`, `client_ip` |
| `rate limited` | INFO | a client IP went over 1 request/s (burst 10) on the machine routes; the client got 429 `{"detail":"Too Many Requests"}` with `Retry-After` (seconds) | `request_id`, `client_ip` |
| `news ingested` | INFO | `POST /webhooks/news-ingest` stored a new article (200 `created`). The headline and body are never logged | `request_id`, `news_id` |
| `news ingest duplicate: source_url` | INFO | the article's `source_url` is already stored; nothing changed (200 `duplicate` with the stored article's id) | `request_id`, `news_id` (the stored article) |
| `news ingest duplicate: content_hash` | INFO | another stored article has the same normalised content (HTML, case and spacing ignored); nothing changed (200 `duplicate`) | `request_id`, `news_id` (the stored article) |
| `news ingest failed` | ERROR | the ingest could not read or write the database; the client got 500 `{"detail":"Internal Server Error"}` (499 and `request cancelled` if the client had gone) | `request_id`, `err` |
| `news ingest read failed` | ERROR | the request body could not be read (other than being over 1 MiB, which is a 413 and not logged); 500, or 499 if the client had gone | `request_id`, `err` |
| `analysis attached` | INFO | `POST /webhooks/ai-analysis` stored the first analysis of an article (200 `attached`). The summary and payload are never logged | `request_id`, `news_id` |
| `analysis updated` | INFO | `POST /webhooks/ai-analysis` replaced an existing analysis (worker, seed or an earlier webhook) (200 `updated`) | `request_id`, `news_id` |
| `analysis attach failed` | ERROR | the attach could not read or write the database; 500 `{"detail":"Internal Server Error"}` (499 and `request cancelled` if the client had gone). An unknown article (404) and a 422 add no line; the access line has the status | `request_id`, `err` |
| `analysis attach read failed` | ERROR | the request body could not be read (other than being over 1 MiB: 413, not logged); 500, or 499 if the client had gone | `request_id`, `err` |
| `ready check failed` | WARN | `GET /ready` could not run `SELECT 1` within 3 s; the client got 503 `{"status":"unavailable"}` | `request_id`, `err` |
| `request cancelled` | INFO | the client closed the connection before a database-backed answer (`/news/`, `/news/{id}`, `/daily-brief/`, `/trends/`, `/trends/{id}`, `/market/snapshot`, `/market/sectors`, `/ready`, `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis`, `POST /internal/tick`, `GET /internal/stats`) was ready; nothing is sent, the access line shows status **499** (not a server error) | `request_id`, `err` |
| `list news failed` | ERROR | `GET /news/` could not read the database; the client got 500 `{"detail":"Internal Server Error"}` | `request_id`, `err` |
| `get news failed` | ERROR | `GET /news/{id}` could not read the database (an unknown id is a 404, not this); the client got 500 | `request_id`, `err` |
| `get daily brief failed` | ERROR | `GET /daily-brief/` could not read the database (no brief for today or yesterday is a 404 `No daily brief available`, not this); the client got 500 | `request_id`, `err` |
| `list themes failed` | ERROR | `GET /trends/` could not read the database; the client got 500 | `request_id`, `err` |
| `get theme failed` | ERROR | `GET /trends/{id}` could not read the database (an unknown id is a 404 `Theme not found`, an archived one a 410 `Theme archived`, not this); the client got 500 | `request_id`, `err` |
| `get market snapshot failed` | ERROR | `GET /market/snapshot` could not read the database, or the stored snapshot failed validation (non-finite number, unknown direction, direction against the sign of `change_pct`); no snapshot is a 404 `No market snapshot available`, not this; the client got 500 | `request_id`, `err` |
| `list sectors failed` | ERROR | `GET /market/sectors` could not read the database or a row failed validation; the client got 500 | `request_id`, `err` |
| `response encode failed` | ERROR | a response value could not be JSON-encoded (e.g. NaN in a float); the client got 500 `{"detail":"Internal Server Error"}` | `request_id`, `err` |
| `panic recovered` | ERROR | a handler panicked; the client got 500 `{"detail":"Internal Server Error"}` (if the response had already started, the connection is aborted instead) | `request_id`, `err`, `stack` |
| `shutting down` | INFO | SIGINT/SIGTERM received (a second signal force-quits) | — |
| `server stopped` | INFO | all requests finished; exit code 0 | — |
| `service failed` | ERROR | bad config or arguments, migration failure, boot recovery failure (database unreachable at boot: `jobs: boot recovery: …`), port in use, or requests still running after 20 s; exit code 1 | `err` |
| `job enqueued` | DEBUG | (Epic 4) a job row was committed and its lane woken; a duplicate enqueue adds no line | `job_id`, `job_kind`, `lane` (+ `request_id` when enqueued by a request) |
| `job retry scheduled` | WARN | (Epic 4) a handler returned `Retry`: one attempt used, the job runs again after a full-jitter backoff (30 s doubling, cap 30 min) | `job_id`, `job_kind`, `lane`, `attempt` (set by the worker, Story 4.2), `err` (+ `request_id` when enqueued by a request) |
| `job deferred` | WARN | (Epic 4) a handler returned `Defer` (e.g. Claude overloaded): no attempt used, the job runs again at the given time | `job_id`, `job_kind`, `lane`, `attempt` (set by the worker, Story 4.2), `outcome` (+ `request_id` when enqueued by a request) |
| `job dead` | ERROR | (Epic 4) attempts exhausted, a `Permanent` failure (outcome `failed`; also a claimed row with an unknown kind or the wrong lane, a kind with no registered handler, and a `RetryWith` patch that cannot be merged), the `JOB_MAX_DEFERRALS`-th deferral (outcome `deferral_limit`), or boot recovery of a `running` job whose lost run reached `max_attempts` (outcome `failed`, `attempt` = the attempt lost) | `job_id`, `job_kind`, `lane`, `attempt` (set by the worker, Story 4.2), `outcome`, `err` (when there is one) (+ `request_id` when enqueued by a request) |
| `job started` | INFO | (Epic 4) a worker claimed a job and calls its handler | `job_id`, `job_kind`, `lane`, `attempt` (+ `request_id` when enqueued by a request) |
| `job finished` | INFO | (Epic 4) the handler's result was written; `outcome` is the row's outcome, or `retry` for a scheduled retry, `succeeded` for `Done("")`, `interrupted` for a job re-queued by shutdown | `job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `duration_ms` (+ `request_id` when enqueued by a request) |
| `job handler panicked` | ERROR | (Epic 4) the handler panicked; the worker recovered and the job is retried like `Retry` | `job_id`, `job_kind`, `lane`, `attempt`, `err`, `stack` (+ `request_id` when enqueued by a request) |
| `job finish failed` | ERROR | (Epic 4) the result could not be written; the row stays `running` until boot recovery re-queues it, counting the attempt | `job_id`, `job_kind`, `lane`, `attempt`, `err` (+ `request_id` when enqueued by a request) |
| `job claim failed` | WARN | (Epic 4) claiming a job failed (DB error); the lane looks again in 30 s (during shutdown the worker returns instead) | `lane`, `err` |
| `lane timer lookup failed` | WARN | (Epic 4) reading the lane's next `run_at` failed (DB error); the lane looks again in 30 s | `lane`, `err` |
| `lane timer armed` | DEBUG | (Epic 4) the lane timer was set: first arm, or an earlier instant than the pending one — the next queued `run_at` (at least 1 s ahead), or now + 30 s after a `job claim failed` / `lane timer lookup failed` | `lane`, `next_run_at` |
| `lane idle` | DEBUG | (Epic 4) a worker found no queued job in its lane and waits for a notify | `lane` |
| `lane started` | INFO | boot, one per lane, before listening (the workers start right after `http server started`) | `lane`, `workers` |
| `job recovered` | WARN | boot, before any worker: a job the previous process left `running` was re-queued (the lost run counts one attempt) | `job_id`, `job_kind`, `lane`, `attempt` (the attempt lost) (+ `request_id` when enqueued by a request) |
| `lane shutdown grace expired` | WARN | shutdown: handlers were still running 20 s after the lane stopped claiming; they are cancelled | `lane` |
| `job interrupted` | WARN | shutdown: a handler cancelled after the grace did not return `Done`; the job is re-queued to run at once, no attempt used | `job_id`, `job_kind`, `lane`, `attempt`, `outcome` (+ `request_id` when enqueued by a request) |
| `job interrupt failed` | ERROR | shutdown: the `interrupted` re-queue could not be written; the row stays `running` until the next boot's recovery (an attempt is counted) | `job_id`, `job_kind`, `lane`, `attempt`, `err` (+ `request_id` when enqueued by a request) |
| `workers stopped` | INFO | shutdown: every lane's workers have returned (the pool closes after the HTTP drain too) | — |
| `schedule loaded` | INFO | boot, one per registered schedule, before listening: its last enqueued slot from `schedule_runs` (`null` = never ran: the most recent slot is enqueued at the first due-check) and its next slot (UTC) | `schedule`, `job_kind`, `last_slot`, `next_slot` |
| `scheduler started` | INFO | boot with `SCHEDULER_ENABLED=true`, after the workers start: the minute loop runs (one due-check at once, then one per minute) | `schedules` |
| `scheduler disabled` | INFO | boot with `SCHEDULER_ENABLED=false`: no loop; slots are enqueued only through `POST /internal/tick` (Story 4.6) | `schedules` |
| `schedule last_slot in future` | WARN | boot: a schedule's stored last slot is later than now (clock ran ahead, restored DB, hand-edited row) — it stays silent until wall time passes it | `schedule`, `last_slot`, `next_slot` |
| `housekeeping purged` | INFO | the daily purge committed (rows deleted per table; cascaded analyses/links not counted) | `job_id`, `job_kind`, `lane`, `attempt`, `purged_themes`, `purged_news`, `purged_jobs` (+ `request_id` when enqueued by a request) |
| `schedule slot enqueued` | INFO | a due slot's job and `schedule_runs` row were committed in one transaction; `catch_up` is `true` when earlier missed slots were skipped (only the most recent one is enqueued) | `schedule`, `slot`, `job_kind`, `catch_up` |
| `schedule slot duplicate` | INFO | a due slot's job already existed (same kind + key: an overlapping schedule, or a lost `schedule_runs` row); the slot counts as handled and its row advances | `schedule`, `slot`, `job_kind` |
| `schedule slot skipped` | DEBUG | an AI-gated schedule's slot passed while AI is disabled: no job, no database call | `schedule`, `slot` |
| `schedule enqueue failed` | WARN | a due slot's transaction failed (rolled back: no job, no row); retried at the next minute | `schedule`, `slot`, `err` |
| `scheduler stopped` | INFO | shutdown (`SCHEDULER_ENABLED=true`): the loop has returned, before the workers stop claiming | — |
| `tick refused: shutting down` | INFO | `POST /internal/tick` during a graceful shutdown (a tick that was waiting when SIGTERM arrived, or one accepted after); the client got 503 `{"detail":"Service Unavailable"}` | `request_id` |
| `tick failed` | ERROR | `POST /internal/tick` could not read the database (the final `remaining` count); 500 `{"detail":"Internal Server Error"}` (499 and `request cancelled` if the client had gone). Per-schedule enqueue errors are not this: they log `schedule enqueue failed` and the tick still answers 200 | `request_id`, `err` |
| `tick write deadline not extended` | WARN | `POST /internal/tick` could not extend its write deadline to `TICK_MAX_SECONDS` + 15 s (the response writer does not support it); the tick still runs, but a tick longer than 30 s may be cut | `request_id`, `err` |
| `stats failed` | ERROR | `GET /internal/stats` could not read the database within 5 s; 500 (499 and `request cancelled` if the client had gone) | `request_id`, `err` |

## Layout

```
cmd/ask/main.go        wiring only: args → config → logger → migrate (direct URL) → pool (pooled URL) → job queue (boot recovery) → demo seed (SEED_DEMO_DATA)
                       → handler registry + workers (2 lanes) → scheduler (load) → services + HTTP handler (operator routes need the loaded scheduler)
                       → HTTP server → scheduler loop (SCHEDULER_ENABLED)
                       → signal → shutdown: stop the scheduler first (then refuse later due-checks), stop claiming (lanes marked stopped), 20 s grace,
                       re-queue interrupted, wait for the HTTP drain, close pool
                       `ask migrate up|status` runs only the migration step
internal/config/       typed Config, Load(), validation, redaction
internal/clock/        Clock interface (System, Fixed, Settable for tests that move time) and clock.Bangkok (embedded tzdata)
internal/logx/         JSON logger, standard log keys, logger-in-context helpers (With, From)
internal/domain/       contract unions and catalogues (catalog.go), Timestamp/Date (pinned wire formats),
                       NewsItem/AIAnalysis/DailyBrief/Theme, MarketSnapshot/SectorPerformance + Validate (market.go),
                       NewArticle/IngestResult (types.go) + NewArticle.Validate (article.go),
                       AttachStatus (types.go) + AIAnalysis.Validate and the 3/5 list limits (analysis.go),
                       normalize.go = NormalizeContent/ContentHash (the only importer of golang.org/x/net/html),
                       sentinel errors, ValidationError
internal/httpapi/      routes, middleware (request id → access log → recover → CORS → body limit; machine routes add
                       per-IP rate limit → bearer auth in machine.go, registered only when their token is set),
                       JSON 404/405, 307 slash redirects, writeJSON/writeError/writeValidationError,
                       v1 contract DTOs (dto.go), server timeouts, graceful shutdown, /ready, /news/* (news.go), /daily-brief/ (brief.go), /trends/* (trends.go),
                       /market/* (market.go; legacy/*.json = v1's embedded legacy mock data, only with SEED_DEMO_DATA),
                       POST /webhooks/news-ingest and POST /webhooks/ai-analysis (webhooks.go: decode, 422 list, 413, one log line per success);
                       POST /internal/tick and GET /internal/stats (internal.go: the tick's own write deadline, 503 during shutdown, pinned bodies);
                       contract_test.go = structural parity harness against testdata/contract
                       (contract_integration_test.go replays the data-backed cases against the seeded test DB)
internal/service/      rules shared by HTTP and (later) jobs: news.go = the feed's retention window, get by id, sorted categories,
                       Ingest (validate → in one transaction: url lookup → hash lookup → insert ON CONFLICT DO NOTHING → re-read on a lost race);
                       AttachAnalysis (validate → in one transaction: lock the article → has it an analysis? → upsert as source 'webhook');
                       brief.go = Bangkok "today", yesterday fallback; themes.go = active set and the 48 h / superseded archive rule (410);
                       market.go = stored snapshot and sectors, Bangkok clock for the legacy overview;
                       housekeeping.go = retention cutoffs from the clock, the three deletes in one transaction;
                       tick.go = due-check → wake both lanes → wait idle / TICK_MAX_JOBS / TICK_MAX_SECONDS → remaining count;
                       stats.go = the stats body from three aggregate queries
internal/pipeline/     one job handler per kind: housekeeping.go (purge → Done("purged") / Retry);
                       noop.go = the dev-only walkthrough kind (Done / Retry / Permanent as the payload asks; registered only with SEED_DEMO_DATA=true)
internal/jobs/         durable job queue: kinds/lanes/payloads/keys (incl. the dev-only noop kind, which Enqueue refuses), Enqueue (in the caller's tx, lane notified after COMMIT), results and backoff, lane workers (wait → claim → run → finish; DB-armed timer), registry by kind; boot recovery; shutdown grace;
                       drain.go = Finished / NotifyAll / WaitIdle (parked workers per lane, an activity broadcast; no DB call while waiting)
internal/scheduler/    typed Asia/Bangkok schedules (DailyAt, Every, IntervalInWindow); in-memory due-check every minute; one transaction
                       per due slot (job + schedule_runs); catch-up of the most recent missed slot; AI-gated schedules;
                       Stop (refuses later due-checks at shutdown) and Schedules (name + kind, for GET /internal/stats)
internal/market/       market-data Provider interface + "none" only — no provider, job or schedule until the owner chooses one (D-052)
internal/store/        the only package that imports pgx/sqlc/goose: pool (Open, Ready, Close),
                       WithTx + AfterCommit hooks, migrate.go (goose + advisory lock),
                       news.go (feed and by-id queries → domain.NewsItem; ingest lookups and insert inside a Tx),
                       analyses.go (attach: article lock + analysis check, webhook upsert — also used by the seed), brief.go (latest brief in a date range → domain.DailyBrief),
                       themes.go (active themes, one theme, its articles → domain.Theme / domain.NewsItem),
                       market.go (snapshot jsonb ↔ domain.MarketSnapshot, validated both ways; sectors),
                       seed.go (v1 demo articles, brief and market snapshot, dev only);
                       jobs.go (insert a job inside a Tx — duplicate kind+key is a no-op —, write a result to a running job, get one job);
                       schedule_runs.go (list every schedule's last slot; upsert one inside the slot's Tx);
                       housekeeping.go (the three purge DELETEs inside the purge's Tx);
                       stats.go (due queued count for the tick, the one-row queue stats, newest success per kind);
                       testhelpers_integration.go (build tag integration, never in the binary): InsertThemeForTest, InsertSectorsForTest,
                       DropAppTablesForTest (the one table list every package's reset uses), MarkJobRunningForTest, CountJobsForTest,
                       DeleteScheduleRunsForTest
  migrations/          embedded goose SQL files (NNNNN_<verb>_<object>.sql): news_items, ai_analyses, daily_briefs, themes + theme_articles,
                       market_snapshot + sector_performance, 00006 = CHECK stock_impacts is a JSON array,
                       00007 = jobs + schedule_runs
  queries/             all SQL, one file per area → `make generate`
  sqlc/                GENERATED by sqlc — never edit
docker-compose.yml     local postgres:18 (port 55432); docker/initdb/ creates ask_test
sqlc.yaml              sqlc config (engine postgresql, pgx/v5, output internal/store/sqlc)
```

`internal/` packages cannot be imported from outside this module (the compiler enforces it).

## Debugging

See [`docs/debugging-guide-go.md`](../docs/debugging-guide-go.md): how to run, read the logs with `jq`, use Delve (`dlv debug ./cmd/ask`, `dlv test`), run single tests, read a stack trace, Go-vs-Java gotchas, and one chapter per epic with its log lines and common failures. `.vscode/launch.json` has two VS Code debug configurations: "Run server" (loads `.env`) and "Debug current test".

## Rules for contributors and AI agents

`../_bmad-output/project-context-v2-go.md` holds the coding rules for this module; `../_bmad-output/planning-artifacts/architecture-v2.md` wins if they disagree.
