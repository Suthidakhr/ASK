# Story 2.8: Debugging guide — Epic 2 chapter (read path and database)

Status: done

<!-- ASK v2 story. Sprint key: v2-2-8-debugging-guide-epic-2-chapter-read-path-and-database (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want a chapter on tracing read requests into SQL and diagnosing parity failures,
so that I can fix "the page shows nothing" problems alone.

**Implements:** D-031 · **Requirements:** AR26 · **Epic:** 2 (frontend reads every page from v2, last story of the epic, no owner gate — D-113)

## Acceptance Criteria

1. **Read path and database internals.** Given `docs/debugging-guide-go.md`, when the Epic 2 chapter is added, then it explains: the request path `httpapi` handler → `service` → sqlc query (how to find the query name in a wrapped error), `store.WithTx` and `AfterCommit` with the Spring `TransactionSynchronization.afterCommit()` comparison, how migrations run (direct URL, advisory lock, `ask migrate status`), and the log lines emitted by `/ready` and the read endpoints.
2. **SQL section.** Given the SQL section, when the owner needs to inspect data, then ready-to-run `psql` queries exist for: latest news with/without analysis, items inside the retention window per category, today's and yesterday's brief by Bangkok date, active vs archived themes with the 48 h rule, goose version table.
3. **Failure catalogue.** Given the failure catalogue, when the owner hits a problem, then it covers, each with symptom → diagnosis → fix: nil slice encoded as `null` (parity failure message), timestamp format mismatch, UTC vs Bangkok date bug in the brief, 422 `loc` mismatch, migration lock held / dirty migration, pool exhausted / Neon cold start timeout, `SEED_DEMO_DATA` accidentally true, and how to read a `contract_test.go` diff (go-cmp output).
4. **Accuracy (orchestrator brief).** Every command, SQL statement, log line and error in the chapter comes from a real run against the compose database (host port 55432 — never the owner's Postgres on 5432): DB down (`docker compose stop db`) with `/ready` 503 and its logs, a failed migration, a slow query / `EXPLAIN`, a parity failure through a scratch mutation that is reverted, Delve on a store/service function. Anything that cannot be run is marked **Not verified**. No Anthropic or external API call.
5. **Coherent structure.** The Epic 2 pieces Stories 2.1–2.7 added to §1/§2/§4 (seed notes, 499, parity tests, tracing sections for news detail, daily brief, trends, market) are gathered into the Epic 2 chapter or linked from it — moved, not duplicated; §1–§6 keep only the epic-independent basics.
6. **Hygiene.** No change under `backend/` or `frontend/`, no Go code change; Go checks stay green (gofmt, vet, `go test -race -count=1 ./...`, `make test-integration`, golangci-lint 0 issues); at the end the servers are stopped, `docker compose down -v` run, no `.env`, binary or scratch file left.

## Tasks / Subtasks

- [x] **Task 1 — real runs (AC: 1–4)**
  - [x] 1.1 Compose DB up (`--wait`), v2 binary with env vars only, boot lines, `ask migrate status`, every read endpoint + its access line.
  - [x] 1.2 `psql` queries of AC 2 run against the seeded dev database; `EXPLAIN (ANALYZE)` of the feed query; `pg_stat_activity` during a blocked query.
  - [x] 1.3 DB down: `/ready` 503 + WARN, read endpoint 500 + ERROR (wrapped error → query name), `/health` 200, boot with DB down; `docker compose pause` for the cold-start-like timeout; pool exhaustion with a table lock.
  - [x] 1.4 Migration: failing scratch migration (embedded, reverted) → error and `goose_db_version`; lock held from `psql` (`pg_advisory_lock(4097083626)`) → wait and timeout.
  - [x] 1.5 Scratch mutations (each reverted, tree diff clean): nil slice → `null`; timestamp layout; UTC brief date; 422 `loc`; a go-cmp diff.
  - [x] 1.6 `SEED_DEMO_DATA` true by accident: symptoms, SQL check, clean-up statement.
  - [x] 1.7 Delve: headless `dlv debug` with a breakpoint in `store.(*Store).ListNews` / `service.(*News).List` hit by a curl.
- [x] **Task 2 — write the chapter and restructure (AC: 1–3, 5)** — Epic 2 chapter in §7; §1 seed paragraph, §2 499 paragraph, §4 parity/tracing sections moved into it (pointers left); Epic 2 log keys in §2; stale Epic 1 tzdata note corrected; internal anchors checked by script (0 broken).
- [x] **Task 3 — records and checks (AC: 6)** — decision rows, deferred items, gofmt/vet/tests/integration/lint, cleanup, sprint status `review`.

### Review Findings

Code review 2026-12-06 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + 20 re-run commands against the compose DB on 55432). All patches applied to `docs/debugging-guide-go.md`; no Go code changed (backend-go `git diff`/`status` sha1 identical before/after).

- [x] [Review][Patch] `"S\u0026P 500"` lost its escape when §4 was moved (read `"S&P 500"`, which shows no escaping) [docs/debugging-guide-go.md: Tracing `/market/*`]
- [x] [Review][Patch] "Confirm" `migrate status` output was captured before the failing start (00:19:01 vs 00:19:04) and used an `ask` binary not on PATH — replaced with a re-run captured after the failure (`db_version` 5, `00006` pending, column count 0) [A migration fails]
- [x] [Review][Patch] `ask migrate up|status` never log `service configured`; lock-held symptom reworded [The migration lock is held]
- [x] [Review][Patch] "a database that is down at boot is found by the migration step" was unconditional — qualified for `MIGRATE_ON_START=false` [Start the database and the server]
- [x] [Review][Patch] HikariCP comparison mapped `ConnectTimeout` to `connectionTimeout` (Hikari's is an acquire timeout; pgxpool here has none) [Start the database and the server]
- [x] [Review][Patch] Not-verified pooler note cited DW-30 instead of DW-56; DW-56 added to the cold-start entry [lock held, Neon cold start]
- [x] [Review][Patch] Error-prefix table did not cover row-decode/validation errors (`store: news <id>: decode …`, `store: sector performance "<name>": …`) [How a read request flows]
- [x] [Review][Patch] `AfterCommit`: panicking hook not recovered, hooks registered after COMMIT never run, single-goroutine rule (tx.go doc) [Transactions]
- [x] [Review][Patch] Query 2 used calendar-day `make_interval(days => …)`; now `hours => 24 * :days` like the service (re-run, same counts); `-v` works with stdin or `-f`, not `-c` [psql query 2]
- [x] [Review][Patch] `enable_seqscan = off` does not "force" the index — reworded [EXPLAIN]
- [x] [Review][Patch] `TestContractParity` row omitted the `GET /news/` 422 cases (they need no DB) [Parity tests]
- [x] [Review][Patch] Readable request ids (`down-ready`, `slow-2`…) unexplained — note that they come from `X-Request-ID` [chapter intro]
- [x] [Review][Patch] `/ready` error text under `docker compose pause` varies (`store: ping: context deadline exceeded` with/without `timeout:`); noted; cold-start entry got its Diagnosis bullet; catalogue got a "A parity test fails" pointer entry (AC 3 format) [Neon cold start, Failure catalogue]
- [x] [Review][Patch] Header date claim too broad; Delve path root (`./backend-go/` vs `./internal/`) explained; `[::]:8000` sentence after `[::]:8767` output; §4 `docker compose up -d --wait db` [header, §1, §4, Delve session]
- [x] [Review][Patch] AC 5: diagnostic sentences dropped while condensing §4 restored (theme not listed, frozen-clock seed instant, themes inserted too early, `legacy/overview.json`, `/stocks` hides overview, `BangkokNow`, direction-sign rule); run transcripts left out (D-215)
- [x] [Review][Defer] No catalogue entry for "post-commit hook not firing" (D-031 item 4) — deferred, no hook exists until Epic 4 (DW-57)

Dismissed (verified false or noise): goose lock id `4097083626` is goose's `DefaultLockID` (v3.30.2 `lock/session_locker_options.go`); `make run` with a bad `.env` line really prints `Error 1` (re-run with the Makefile's `LOAD_ENV`); migration connections do use the 10 s connect timeout (`migrate.go` sets `ConnectTimeout`); "middleware chain from section 3" is correct (§3 shows it); module path `github.com/Suthidakhr/ASK` is the public module name; positional demo INSERTs, v1 instants without six digits, the one-off override without `set -e` — accepted as written.

## Dev Notes

- **Scope:** documentation only (`docs/debugging-guide-go.md`), plus BMAD records. No Go code, no `backend/`/`frontend/` change. Scratch mutations are temporary and reverted; `git diff --stat backend-go` must be identical before and after.
- **Real behaviours the chapter must describe** (Stories 2.1–2.7 Dev Notes and Review Findings):
  - Pool: `store.Open` is lazy (`MinConns=0`), `MaxConns=4`, `MaxConnIdleTime=1m`, `ConnectTimeout=10s` (Neon cold start), `QueryExecModeExec` (no server-side prepared statements, D-100). Errors never print the URL (DW-2).
  - Boot order (`cmd/ask/main.go`): config → `migrateUp` on `DATABASE_URL_DIRECT` → `store.Open` on `DATABASE_URL` → `SeedDemo` (only with `SEED_DEMO_DATA=true`) → services → listen.
  - Migrations: goose v3 Provider, embedded `internal/store/migrations`, Postgres **session** advisory lock (id `4097083626`, goose `lock.DefaultLockID`) retried every 1 s for up to 300 tries; `PartialError` count; empty set is an error (D-181). `ask migrate up|status`, `make migrate`, `make migrate-status`.
  - `/ready`: `SELECT 1` (`Ping`) with a 3 s deadline; 503 `{"status":"unavailable"}` + WARN `ready check failed`; 200 `{"status":"ready","ai":"disabled"}`. `/health` has no I/O (D-068); `/ready` must not be the host health check on Neon (DW-27).
  - Read-path errors: `writeServiceError` → ERROR `<msg>` + 500 generic body, or INFO `request cancelled` + 499 (D-187). 404/410/422 are not logged.
  - Errors are wrapped `service: <op>: store: <op>: <cause>`; the store prefix names the store method, which calls the sqlc query of the same name.
  - `WithTx` + `AfterCommit` (tx.go): hooks run after COMMIT on the caller goroutine; rollback on error/panic; today only `SeedDemo` and test helpers use it (DW-29 edge cases).
  - Parity harness rules (a)–(g) at the top of `contract_test.go` — the harness prints its own per-path lines, not go-cmp; go-cmp (`cmp.Diff`) is used by the unit tests (`dto_test.go`, `news_test.go`, `config_test.go`…).
  - Brief: Bangkok "today" (D-191), seed dated with the UTC date (D-192), fallback only yesterday (D-194). Themes: 48 h rule, exactly 48 h archived (D-196). Seed writes no themes (D-198), no sectors (D-201). `COLLATE "C"` for sectors (D-206), DW-53 for the other tie-breaks.
  - Seed: `news-001`…`news-005`, refreshed on each start, guard is `SEED_DEMO_DATA` only (D-183, DW-38).
  - Frontend fetch cache (`docs/development.md`, Story 2.7): link, do not copy.
- **Accuracy method:** as D-143 — paste real output; trimming stated; **Not verified** where not run.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.8
- `_bmad-output/planning-artifacts/architecture-v2.md` → "Debugging & Code-Tracing Guide Requirement [D-031]"
- `_bmad-output/project-context-v2-go.md`
- Story files v2-1-6, v2-2-1 … v2-2-7; `deferred-work-v2.md` DW-27, DW-29, DW-30, DW-38, DW-53
- `backend-go/internal/store/{store,tx,migrate}.go`, `cmd/ask/main.go`, `internal/httpapi/{health,respond}.go`, `internal/httpapi/contract_test.go`

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- Environment: compose `postgres:18` on 127.0.0.1:55432 (fresh volume; `ask`/`ask_test` `en_US.utf8`), v2 built with `go build` into the session scratch folder, env vars from a scratch `env.sh` (values of `.env.example`), servers on 8000 (main), 8003 (Delve), 8004 (boot failures). The owner's 5432 was never used. No `.env` created.
- Real runs captured: `migrate status` (fresh, 5 pending); `migrate up` waiting 6 s behind `pg_advisory_lock(4097083626)` then `applied 5`; 330 s hold → after 5:00.66 `store: migrate version: failed to acquire lock` (nothing pending) and after 5:01.92 `store: migrate up: failed to initialize: failed to acquire lock` (one pending, scratch binary); boot with `MIGRATE_ON_START=false` (`migrations skipped`); every read endpoint + access lines (path logged without query string); the five AC-2 psql queries (`-v` only works via stdin — `-c` gave `syntax error at or near ":"`); `EXPLAIN (ANALYZE, BUFFERS)` (index scans); table lock + 5 requests → `/ready` 503 `store: ping: context deadline exceeded` after 3001 ms, five 499 `request cancelled` after 15 s, `pg_stat_activity` showing `-- name: ListNews :many` waiting on `Lock`; `pg_locks` + `pg_blocking_pids`, `pg_cancel_backend` (SQLSTATE 57014 → 500), `pg_terminate_backend` (holder `FATAL: terminating connection…`); `docker compose stop db` → `/health` 200, `/ready` 503, `/news/` and `/daily-brief/` 500 with the wrapped errors; boot with DB down (migrate step / seed `store: begin:` / both off → server starts, `/ready` 503); recovery without restart after `docker compose start db`; `docker compose pause db` → `/ready` 503 at 3 s, `/news/` 500 at 10 s (`failed to receive message: timeout`); failing scratch migration `00006_add_dbg_note.sql` (`ADD COLUMN … NOT NULL`, SQLSTATE 23502, `db_version` stays 5, `00006` pending, column absent) — file deleted right after building the scratch binary; `SEED_DEMO_DATA` evidence (log line, row counts), restart without seed (`/market/overview` 404) and the clean-up transaction (`DELETE 5/1/1`; theme links cascaded).
- Scratch code mutations, each restored by copying the saved file back and checked with `cmp` (files are untracked): `themeSummaryDTOs` `var out` → `TestListThemesEmpty` + parity `$: JSON type null, v1 has array`; `TimestampLayout = time.RFC3339` → `not in the pinned layout` lines + `TestTimestamp*`; `bangkokDate` in UTC → `TestBriefTodayIsTheBangkokDate`/`TestBriefFallback`/`TestDailyBriefFallbackWithDatabase` failures (the `daily-brief` parity case still passed: fixtures recorded at 10:00 Bangkok); `locBody` in `handleListNews` → parity `$.detail[0].loc[0]: got "body", v1 "query"` + go-cmp diff in `TestListNewsValidationErrors`. Two first attempts at the brief mutation did not compile (unused/undefined `clock`); the third (`t.In(time.UTC)`) was used.
- Delve 1.27.2: headless `dlv debug ./cmd/ask` + `dlv connect --init`: breakpoints on `store.(*Store).ListNews` and `service.(*News).List`, `args`, `print`, `stack` (handler → service → store); `dlv test ./internal/service` with `break service.bangkokDate`, `print t`, `stepout` → `Values returned: … day: 22`. Output piped through `head` truncated one session's later `next` lines (source listings are long); the guide shows only the commands whose output was seen.
- Checks (backend-go, 2026-12-06): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (9 packages); `make test-integration` ok (9 packages); `golangci-lint run` and `--build-tags integration` → `0 issues.` `git diff`/`git status` of `backend-go` identical to the snapshot taken before the work (sha1 compared); `git status --short -- backend frontend` empty.

### Completion Notes List

- `docs/debugging-guide-go.md`: new **Epic 2 — Read path and database** chapter (AC 1–3): package map; start/boot order, lazy pool limits (HikariCP comparison), `/health` vs `/ready` (DW-27); handler → service → store → sqlc flow, error-prefix → query table for every read path, query name visible in `pg_stat_activity`, Delve on service/store with `stepout`; `WithTx`/`AfterCommit` with the `TransactionSynchronization.afterCommit()` comparison; migrations (direct URL, advisory lock id, 5-minute wait, `goose_db_version`, `ask migrate status|up`, Flyway comparison); log lines of `/ready` and the read endpoints (what is and is not logged, 499); demo seed; psql section with the five required queries + `EXPLAIN` + `pg_stat_activity`/`pg_locks`/cancel/terminate; per-endpoint tracing (moved from §4); parity tests and how to read harness vs go-cmp output; failure catalogue (triage, DB down, nil slice, timestamp, UTC vs Bangkok, 422 `loc`, migration fails / no dirty state, lock held, pool exhausted, Neon cold start, `SEED_DEMO_DATA` true, missing `TEST_DATABASE_URL`).
- Restructure (AC 5, D-211): Epic-2 material moved out of §1/§2/§4 with pointers; no duplicated sections remain.
- **Not verified** (marked in the guide): real Neon cold start and pooler/advisory-lock behaviour (DW-56); `-- +goose NO TRANSACTION` partial failure; `password authentication failed` / `database does not exist` texts; a Go-side connection leak seen via `goroutines -with user`.
- Decisions D-211…D-214; deferred DW-56. Engineering-journal entry left to the orchestrator (as in Story 1.6).
- Not changed: Go code, migrations, CI, `backend/`, `frontend/`, fixtures.

### File List

- `docs/debugging-guide-go.md` (modified — Epic 2 chapter, restructure of §1/§2/§4, Epic 1 tzdata note)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-211…D-214)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-56)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.8 → review)
- `_bmad-output/implementation-artifacts/v2-2-8-debugging-guide-epic-2-chapter-read-path-and-database.md` (this story, new)

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-06 | Dev: Epic 2 chapter from real runs against the compose database, guide restructured (D-211), D-211…D-214, DW-56; status review |
| 2026-12-06 | Code review (autonomous): 15 patches applied to the guide, 1 deferred (DW-57), D-215; status done |
