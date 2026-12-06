---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.1: PostgreSQL store foundation, migrations runner and `/ready`

Status: done

<!-- ASK v2 story. Sprint key: v2-2-1-postgresql-store-foundation-migrations-runner-and-ready (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want v2 to connect to PostgreSQL, run embedded migrations safely at startup and report readiness,
so that data survives restarts (v1 was in-memory) and the host can health-check the database separately from liveness.

**Implements:** D-009, D-010, D-022 (pool limits), D-048, D-068, D-099, D-100, D-030 (CI part) · **Requirements:** AR7, AR9, AR19 (partial), AR22 (partial) · **Epic:** 2 (no owner gate — D-113; local Postgres in Docker, Neon is Epic 8) · **Closes:** DW-2, DW-14, DW-16 (tidy/verify part), DW-24

## Acceptance Criteria

1. **Local database.** Given `backend-go/docker-compose.yml`, when `docker compose up -d db` runs, then a `postgres:18` container is available with a dev database (`ask`) and a separate test database (`ask_test`); `make test-integration` runs `go test -race -tags integration -p 1 ./...` with `TEST_DATABASE_URL`; each integration test truncates (or drops) the tables it uses first and does not call `t.Parallel()` (D-099); the app pool uses `QueryExecModeExec` (D-100).
2. **Config.** `DATABASE_URL` (pooled) and `DATABASE_URL_DIRECT` (unpooled) are required infrastructure vars — missing → the process exits with a clear message naming the variable and **never echoing a secret value** (DW-2); `MIGRATE_ON_START` defaults to `true`; the `pgxpool` uses `MaxConns=4`, `MinConns=0`, `MaxConnIdleTime=1m`, a 10 s connect timeout and `DefaultQueryExecMode = QueryExecModeExec`.
3. **Migrations.** `internal/store/migrate.go` applies the SQL files embedded from `internal/store/migrations/` with goose over `DATABASE_URL_DIRECT` while holding a Postgres **session** advisory lock, at startup (if `MIGRATE_ON_START`) or via `ask migrate up|status`; the app pool on `DATABASE_URL` is opened only afterwards. An integration test runs `up` twice (second run is a no-op) and two concurrent `up` calls without error.
4. **Transactions.** `store.WithTx(ctx, func(tx store.Tx) error)`: when the function returns nil the transaction commits and every hook registered with `tx.AfterCommit(func())` runs once, after `COMMIT`, in registration order; when the function returns an error or panics, the transaction rolls back and no hook runs (`tx_test.go`, integration tag).
5. **sqlc.** `sqlc.yaml` (engine postgresql, `sql_package: pgx/v5`, output `internal/store/sqlc/`); `make generate` generates code; CI runs `sqlc diff` (fails if generated code is stale).
6. **`/ready`.** When the database answers `SELECT 1` within 3 s → 200 `{"status":"ready","ai":"disabled"}` (AI is always disabled until Epic 6); otherwise 503 `{"status":"unavailable"}` with a WARN log; a test proves `/health` still returns 200 when the pool is closed (it never touches the DB).
7. **CI.** The `backend-go` job also runs `sqlc diff` and the integration tests against a `postgres:18` service container; v1 jobs unchanged.

## Tasks / Subtasks

- [x] **Task 1 — dependencies and local database (AC: 1)**
  - [x] 1.1 `go get github.com/jackc/pgx/v5@v5.13.0 github.com/pressly/goose/v3@v3.30.2` (exact pinned versions, project-context "Allowed modules"); `go mod tidy`; `go mod verify`.
  - [x] 1.2 `backend-go/docker-compose.yml`: service `db`, image `postgres:18`, host port **55432** → 5432 (D-147: the owner's Homebrew Postgres already listens on 5432 — never touch it), `POSTGRES_USER/PASSWORD/DB = ask/ask/ask` (local throwaway values), init script `docker/initdb/01-create-test-db.sql` creates `ask_test`, named volume `ask-pgdata` at `/var/lib/postgresql` (postgres 18 layout), `pg_isready` healthcheck.
  - [x] 1.3 Makefile: `test-integration` (`TEST_DATABASE_URL ?= postgres://ask:ask@localhost:55432/ask_test?sslmode=disable`, `go test -race -count=1 -tags integration -p 1 ./...`), `generate` (`sqlc generate`), `migrate` / `migrate-status` (load `.env`, `go run ./cmd/ask migrate up|status`). Harden `.env` loading with `set -e` (DW-24).
- [x] **Task 2 — config (AC: 2)**
  - [x] 2.1 `Config` gains `DatabaseURL` (`DATABASE_URL`), `DatabaseURLDirect` (`DATABASE_URL_DIRECT`), `MigrateOnStart` (`MIGRATE_ON_START`), each with `env` tag and listed in `fields()` (redaction is name-based: both URLs show `[REDACTED]`).
  - [x] 2.2 Missing/blank URL → `config: DATABASE_URL: required, not set` (value never echoed — DW-2). `MIGRATE_ON_START`: empty → true; `true`/`false` (any case) only; else `config: MIGRATE_ON_START: must be true or false, got "…"`.
  - [x] 2.3 Unit tests: required vars, defaults, invalid bool, redaction of the new fields in `String()`/`LogValue()`, no error message contains a secret value.
- [x] **Task 3 — store package: pool, Ready, WithTx (AC: 2, 4, 6)**
  - [x] 3.1 `internal/store/store.go`: `Open(ctx, databaseURL) (*Store, error)` builds a `pgxpool` from `poolConfig(url)` (limits above, `ConnectTimeout = 10s`, `QueryExecModeExec`); no eager connect (MinConns=0, D-153). Parse error → `store: DATABASE_URL: invalid connection string (value not shown)` — the pgx cause is dropped because it can contain the URL (DW-2). `Close()`. `Ready(ctx) error` runs the sqlc `Ping` query.
  - [x] 3.2 `internal/store/queries/health.sql`: `-- name: Ping :one` / `SELECT 1;` (D-149). `sqlc.yaml` at module root; `make generate` → `internal/store/sqlc/` committed.
  - [x] 3.3 `internal/store/tx.go`: `Tx` sealed interface (`AfterCommit(func())` + unexported pgx accessor); `(*Store).WithTx`: begin → fn → commit → hooks in order; error → rollback, no hooks; panic → rollback, re-panic, no hooks; rollback uses `context.WithoutCancel` (D-150).
  - [x] 3.4 Unit test `poolConfig` (limits, exec mode, timeout; bad URL error hides the value).
- [x] **Task 4 — migrations runner (AC: 3)**
  - [x] 4.1 `internal/store/migrate.go`: `//go:embed migrations`; `NewMigrator(directURL)` opens `database/sql` via `pgx/v5/stdlib` (`ConnectTimeout` 10 s) and a goose `Provider` (`DialectPostgres`, `WithSessionLocker(lock.NewPostgresSessionLocker(lock.WithLockTimeout(1, 300)))`, `WithDisableGlobalRegistry(true)`); `Up(ctx) (applied int, version int64, err)`, `Status(ctx) ([]MigrationState, int64, error)`, `Close()`. No pgx/goose type leaves `store`.
  - [x] 4.2 Empty set (D-148): `migrations/` holds only `README.md` until Story 2.3a adds `00001_create_news_items.sql`; goose's `ErrNoMigrations` → `Up`/`Status` are a no-op returning 0.
  - [x] 4.3 Runner tests use a test-only FS `internal/store/testdata/migrations/` (two tiny migrations) with its own version table `goose_test_db_version`, so the lock and idempotency are proven now: `up` twice (2 applied, then 0), two concurrent `up` calls (both nil, 2 applied in total, version 2), `Status` after `up`, production FS `up` is a no-op. Unit test: unreachable direct URL → error without the password.
- [x] **Task 5 — `/ready` (AC: 6)**
  - [x] 5.1 `internal/httpapi/health.go`: exported consumer interface `ReadyChecker{ Ready(ctx) error }` (D-151); `GET /ready` with a 3 s timeout → 200 `{"status":"ready","ai":"disabled"}` or 503 `{"status":"unavailable"}` + WARN `ready check failed` (`request_id`, `err`). `NewHandler(logger, origins, ready)`.
  - [x] 5.2 Unit tests with a fake checker: 200 body, 503 body + one WARN line, checker gets a ctx with a ~3 s deadline, `/health` never calls the checker, 405 on `POST /ready`.
  - [x] 5.3 Integration test: real store, `Close()`d → `/health` 200, `/ready` 503; open store → `/ready` 200.
- [x] **Task 6 — wiring and CLI (AC: 2, 3)**
  - [x] 6.1 `cmd/ask/main.go`: `run(ctx, args, stdout)`; args `[]` → serve, `migrate up` / `migrate status` → migrations only, anything else → `usage: ask [migrate up|migrate status]` error before config is loaded.
  - [x] 6.2 Serve order: config → logger → migrate on `DATABASE_URL_DIRECT` (if `MIGRATE_ON_START`, else INFO `migrations skipped`) → `store.Open(DATABASE_URL)` → HTTP → on shutdown close the pool after the HTTP drain.
  - [x] 6.3 Log lines: `migrations applied` (`applied`, `db_version`), `migration` (`migration`, `state`) + `migration status` (`db_version`, `pending`) for `status`; new `logx` keys (D-156).
  - [x] 6.4 Tests: unit — missing `DATABASE_URL` names the variable; unknown args → usage; migrate failure on an unreachable direct URL stops boot before listening. Integration (`main_integration_test.go`) — the former port-taken and serve-until-cancelled tests, now with `TEST_DATABASE_URL`, plus `migrate up`/`status` through `run`.
- [x] **Task 7 — CI (AC: 5, 7; DW-14, DW-16)**
  - [x] 7.1 `backend-go` job: `timeout-minutes: 15`; `services.postgres` (`postgres:18`, `ask/ask/ask_test`, ports `55432:5432`, `pg_isready` health options); steps added: `go mod tidy -diff` + `go mod verify`, `go vet -tags integration ./...`, lint with `args: --build-tags integration`, `sqlc-dev/setup-sqlc` (sqlc 1.31.1) + `sqlc diff`, `make test-integration`. v1 jobs and `on:` untouched.
  - [x] 7.2 Validate YAML; run every new `run:` step locally against the compose DB.
- [x] **Task 8 — docs and tracking**
  - [x] 8.1 `.env.example`: the three new vars (local compose values) + note on `TEST_DATABASE_URL`. `backend-go/README.md`: prerequisites (Docker, sqlc), commands table, config table, logs table, layout, CI paragraph.
  - [x] 8.2 `docs/debugging-guide-go.md`: only fix what this story makes wrong — §1 start the DB first, env table rows, `.env` loading after DW-24, boot lines; §4 integration-test command. (The Epic 2 chapter is Story 2.8.)
  - [x] 8.3 Decision rows D-147…; DW items closed/added; story Dev Agent Record; sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter + Edge Case Hunter + Acceptance Auditor). 0 decision-needed, 8 patch (all applied), 5 defer, ~14 dismissed.

- [x] [Review][Patch] `"pooled"` case of `TestRunFailsOnUnparseableDatabaseURLs` only passes because the migration set is empty; once 2.3a embeds a migration, boot would dial the direct URL first and the exact error match fails — case now sets `MIGRATE_ON_START=false` [backend-go/cmd/ask/main_test.go:49]
- [x] [Review][Patch] `Migrator.Up` reported `applied=0` on a mid-run failure (goose returns nil results; the applied list is in `*goose.PartialError`) — now `errors.As` → `len(partial.Applied)` [backend-go/internal/store/migrate.go:87]
- [x] [Review][Patch] `TestMigrateUpWaitsForTheAdvisoryLock` called `newProbeMigrator(t)` (may `t.Fatal`/`t.Cleanup`) inside a goroutine — migrator now built on the test goroutine [backend-go/internal/store/migrate_integration_test.go:121]
- [x] [Review][Patch] `parseArgs` joined args with spaces, so `ask ""` served and `ask "migrate up"` (one arg) migrated — exact slice match now, tests extended [backend-go/cmd/ask/main.go:70]
- [x] [Review][Patch] compose and CI `pg_isready` used the Unix socket, which the entrypoint's temporary init server also answers, so "healthy" could precede `ask_test` creation — now `-h 127.0.0.1` (verified: fresh volume → healthy → `ask_test` exists) [backend-go/docker-compose.yml:27, .github/workflows/ci.yml:62]
- [x] [Review][Patch] CI comment claimed the service matches compose; CI has only `ask_test` — comment corrected [.github/workflows/ci.yml:53]
- [x] [Review][Patch] `Tx.AfterCommit` contract undocumented for concurrency/late registration — doc comment states goroutine and post-COMMIT limits [backend-go/internal/store/tx.go:15]
- [x] [Review][Patch] README: `make lint` "add `--build-tags integration`" (target takes no args), local CI chain missed `go mod verify`, `db_version` 0 shown as a DB read while the set is empty — all corrected [backend-go/README.md:35,57,87]
- [x] [Review][Defer] `/ready` as the host health check would keep Neon awake (constraint #2) and is an unauthenticated way to hold the 4-conn pool; 3 s deadline vs 10 s cold-start connect [backend-go/internal/httpapi/health.go:53] — deferred, DW-27 (Epic 8 deploy)
- [x] [Review][Defer] Empty-set shortcut never contacts the DB (unreachable direct URL boots; `migrate status` says version 0); Task 6.4 "unreachable direct URL stops boot" test impossible until a migration exists; `cmd/ask` integration tests migrate `ask_test` without resetting `goose_db_version`; misnamed migration file is silently ignored [backend-go/internal/store/migrate.go:70] — deferred, DW-28 (Story 2.3a)
- [x] [Review][Defer] `WithTx` edge cases: COMMIT on the caller ctx (cancel → unknown outcome), rollback ctx has no deadline, a panicking hook skips later hooks, nested `WithTx` can exhaust the 4-conn pool [backend-go/internal/store/tx.go:35] — deferred, DW-29 (first story registering hooks, Epic 3/4)
- [x] [Review][Defer] Shutdown: `pgxpool.Close` waits without bound for connections held by handlers still running after the 20 s drain [backend-go/cmd/ask/main.go:104] — deferred, appended to DW-7
- [x] [Review][Defer] A malformed `DATABASE_URL` is detected only after migrations ran; SIGTERM during the lock wait exits 1 as `service failed` [backend-go/cmd/ask/main.go:91] — deferred, DW-30 (Epic 8 deploy runbook)

## Dev Notes

### Current state of the files this story changes

- `cmd/ask/main.go` — `run(ctx, stdout)`: config → logger → `service configured` → `NewHandler(logger, origins)` → listen → `Serve`. **Preserve:** signal handling (second signal force-quits), `service failed` exit 1, the four lifecycle lines, `[::]:PORT` bind.
- `cmd/ask/main_test.go` — `TestRunFailsWhenPortIsTaken` and `TestRunServesUntilCancelled` boot the whole service; once `DATABASE_URL` is required they need a database → move them to an `integration`-tagged file (keep their assertions; extend the expected log lines).
- `internal/config/config.go` — name-based redaction (`TOKEN`/`KEY`/`PASSWORD`/`URL`), `fields()` must list every field under its env tag (test-enforced). Errors start with `config: <VAR>: `, single line (test-enforced). DW-2: these errors echo the raw value — fine for PORT/LOG_LEVEL, **never** for the URLs.
- `internal/httpapi/server.go` / `health.go` — `routes()` registers `GET /{$}` and `GET /health`; `/health` has no I/O on purpose (D-068). **Preserve:** JSON 404/405 router (D-123), body key order via structs.
- `Makefile` — `run` sources `.env` with `set -a; … . ./.env || exit 1` (DW-24 flaw: a bad non-last line is ignored).
- `.github/workflows/ci.yml` — `backend-go` job: checkout@v7, setup-go@v7, gofmt, vet, golangci-lint-action@v9 v2.15.0, `go test -race -count=1 ./...` (D-133, D-135).

### Architecture guardrails

- Only `store` imports pgx / pgtype / sqlc / goose; `pgx` errors never leave `store` (wrap with `store: …: %w` where the text is safe). `httpapi` never imports `store` — `/ready` uses a consumer-defined interface, wired in `main`.
- SQL only in `internal/store/queries/*.sql` (production code). Generated code in `internal/store/sqlc/` is never hand-edited.
- No package-level dependency variables; `//go:embed` vars are allowed.
- `ctx` first on every I/O function; `context.Background()` only in `main` and tests.
- Migration file naming `NNNNN_<verb>_<object>.sql`; **do not create** `00001_create_news_items.sql` here — that is Story 2.3a (its AC names the file). Domain types/parity harness are Story 2.2. No tables in this story.
- Integration tests: `//go:build integration`, `TEST_DATABASE_URL`, reset own tables first, no `t.Parallel()`, never mock the DB. Missing `TEST_DATABASE_URL` under the tag → `t.Fatal` (a silent skip would let CI pass without a DB).
- Logging: standard keys via `logx` constants; never log the URLs or `Config` as a whole.

### Library facts (checked in the module cache, v3.30.2 / v5.13.0)

- goose `NewProvider` returns `ErrNoMigrations` when the FS has no migrations — handled as an empty set (D-148).
- goose `Provider.initialize` takes one `*sql.Conn`, acquires the **session** lock on it (`pg_try_advisory_lock` retried), runs migrations on that same connection, then unlocks with a detached ctx. Default lock retry is every 5 s for 5 min; we use 1 s × 300 (D-155). `Status` also takes the lock.
- `goose.WithTableName` gives the test FS its own version table, so the production `goose_db_version` is untouched by runner tests.
- sqlc 1.31.1 generates from a schema dir that has no `.sql` files (checked) — `Ping` returns `int32`.
- `pgxpool.NewWithConfig` does not connect when `MinConns=0`.

### Testing standards

- Unit: `go test -race -count=1 ./...` (no DB). Integration: `make test-integration` against `docker compose up -d db`; run twice to prove resets/idempotency.
- Lint with and without `--build-tags integration`; `go vet` with `-tags integration` and `-tags spike`.

### Previous story intelligence (Epic 1)

- Config errors are one line, prefixed `config: VAR: ` (1.1); boot/lifecycle lines follow `LOG_LEVEL` (D-122/D-128); new log keys need a decision row (D-130).
- CI uses `-count=1` because GOCACHE holds test results (D-135) — same reason for `make test-integration`.
- The debugging guide is verified from real runs (D-143) — any changed command/line must be re-run, not imagined.
- `make run` `.env` flaw documented as DW-24.

### References

- Story source: `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.1
- `_bmad-output/planning-artifacts/architecture-v2.md` → Data Architecture (two connection strings, migrations), Structure Patterns (transactions, tests), Endpoint inventory (`/ready`), Infrastructure (CI D-030), Project Directory Structure (`store/`)
- `_bmad-output/project-context-v2-go.md` → Data access, Testing rules, Workflow
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-2, DW-14, DW-16, DW-24

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- Library facts checked in the module cache before coding: goose v3.30.2 `NewProvider` → `ErrNoMigrations` on an empty FS; `Provider.initialize` locks (`pg_try_advisory_lock`, retried) and migrates on the same `*sql.Conn`; `Status`/`GetDBVersion` also lock. sqlc 1.31.1 generates from a schema folder with only a README (scratch probe). `postgres:18` = PostgreSQL 18.7 (Debian 18.7-1.pgdg13+5), `PGDATA=/var/lib/postgresql/18/docker`, volume `/var/lib/postgresql`. `sqlc-dev/setup-sqlc` latest release v5.0.0 (input `sqlc-version`).
- Port check: nothing listened on 55432 before `docker compose up -d db`; the owner's Postgres on 5432 was never connected to.
- First lint pass found 7 issues (gosec G101 on test URL literals with a password, bodyclose on a test helper returning `*http.Response`, contextcheck on a hook using `context.Background()`); fixed in code (runtime-built URLs, helper returns a plain struct, ctx passed) — no `//nolint`.
- First concurrent-`up` run finished in 0.03 s (the two migrators did not overlap), so a second test holds `pg_advisory_lock(4097083626)` on another session and proves `Up` waits ≥ 1.5 s and completes after the unlock.
- Real runs against the compose DB (pasted into README/guide): `make run` → `service configured`, `migrations applied {applied:0, db_version:0}`, `http server started`; `/ready` 200 `{"status":"ready","ai":"disabled"}`; with `docker compose stop db` → `/ready` 503 `{"status":"unavailable"}` + WARN `ready check failed` (`store: ping: failed to connect to user=ask database=ask: … connection refused`), `/health` 200; `make migrate` / `make migrate-status`; missing `DATABASE_URL` → `config: DATABASE_URL: required, not set`; `ask migrate down` → usage error; `(set -a; . ./.env; set +a; PORT=8001 go run ./cmd/ask)` → `"port":8001`; `LOG_LEVEL=warn` in `.env` → no output.
- DW-24 check (scratch copy of the Makefile, `go run` replaced by `echo`): bad first line → `./.env: line 1: http://b.test: No such file or directory`, `make: *** [run] Error 1`; syntax error → `Error 2`; valid `.env` and no `.env` → Go starts.
- CI: YAML parsed (`ruby -ryaml`: jobs `backend`, `frontend`, `backend-go`; timeout 15; service port `55432:5432`); every `run:` step extracted from the YAML and run with `bash -eo pipefail` in `backend-go/` → exit 0. Negative proofs in a scratch copy: edited query → `sqlc diff` exit 1; removed `go.mod` line → `go mod tidy -diff` exit 1. `git diff .github/workflows/ci.yml` removes only the old one-line `go vet` run.
- Final checks (2026-12-05, go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go mod tidy -diff` clean; `go mod verify` all modules verified; `sqlc diff` clean; `golangci-lint config verify` ok; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.` each; `go test -race -count=1 ./...` ok (7 packages, sqlc no tests); `make test-integration` twice in a row → ok both times (store ≈ 4.5–5 s because of the lock-wait test); no `nolint`; `git status --short backend frontend` empty.
- Clean-up: `.env` deleted; `docker compose down -v` (container, network and `ask-pgdata` volume removed); the pulled `postgres:18` image is left in the local Docker image cache.

### Completion Notes List

- **Store foundation** (`internal/store`): `Open` (pgxpool: MaxConns 4, MinConns 0, idle 1 min, connect 10 s, `QueryExecModeExec`; lazy), `Ready` (sqlc `Ping` = `SELECT 1`), `Close`; `WithTx` + sealed `Tx` with `AfterCommit` hooks (commit → hooks in order; error/panic/commit failure → rollback, no hooks; panic re-raised); `Migrator` (goose provider over `DATABASE_URL_DIRECT` via `pgx/v5/stdlib`, session advisory lock 1 s × 300, embedded `migrations/`, `Up`/`Status`/`Close`, no pgx/goose types exported).
- **No table migration** (D-148): `migrations/` has only a README until Story 2.3a; runner/lock/idempotency proven with `testdata/migrations` + `goose_test_db_version`: up twice (2 → 0), two concurrent ups (2 applied in total, both nil), up waits for a held advisory lock, status pending/applied, embedded set up twice.
- **Config**: `DATABASE_URL`, `DATABASE_URL_DIRECT` required; `MIGRATE_ON_START` default true; secrets never echoed (DW-2 closed).
- **`/ready`**: `httpapi.ReadyChecker`, 3 s timeout, 200/503 bodies, WARN line; unit tests with a stub (bodies, WARN, ~3 s deadline, `/health` never calls the checker, 405) and integration tests (real pool; closed pool → `/health` 200, `/ready` 503; unreachable pool URL through the real binary path).
- **CLI/wiring**: `ask`, `ask migrate up|status`; boot order config → logger → migrate → pool → HTTP; pool closed after the drain.
- **Tooling**: `docker-compose.yml` (postgres:18, 127.0.0.1:55432, `ask` + `ask_test`), Makefile `test-integration`, `generate`, `migrate`, `migrate-status`, hardened `.env` loading (DW-24 closed); `sqlc.yaml`; CI job extended (DW-14 closed, DW-16 tidy/verify part closed).
- **Docs**: README (quick start, prerequisites, commands, local database, CI, config, logs, layout); debugging guide only where this story changed behaviour (§1 start/boot lines/env table/`.env` loading/without make, §2 warn-level check, §4 integration tests, port-in-use note); project-context-v2-go log keys. The Epic 2 chapter is left to Story 2.8.
- **Decisions** D-147…D-162; **deferred** DW-25 (`docs/api.md` v2 section for `/ready`), DW-26 (architecture sync). Engineering-journal entry left to the orchestrator.
- **Verified only locally:** the CI job (GitHub Actions not run; `setup-sqlc@v5` and the service container are untested on GitHub).

### File List

- `backend-go/go.mod`, `backend-go/go.sum` (modified — pgx v5.13.0, goose v3.30.2)
- `backend-go/docker-compose.yml` (new)
- `backend-go/docker/initdb/01-create-test-db.sql` (new)
- `backend-go/sqlc.yaml` (new)
- `backend-go/Makefile` (modified)
- `backend-go/.env.example` (modified)
- `backend-go/README.md` (modified)
- `backend-go/cmd/ask/main.go` (modified)
- `backend-go/cmd/ask/main_test.go` (modified)
- `backend-go/cmd/ask/main_integration_test.go` (new)
- `backend-go/internal/config/config.go`, `config_test.go` (modified)
- `backend-go/internal/httpapi/health.go`, `server.go`, `server_test.go` (modified)
- `backend-go/internal/logx/logx.go` (modified)
- `backend-go/internal/store/store.go`, `tx.go`, `migrate.go` (new)
- `backend-go/internal/store/store_test.go`, `testdb_integration_test.go`, `store_integration_test.go`, `tx_test.go`, `migrate_integration_test.go` (new)
- `backend-go/internal/store/migrations/README.md` (new)
- `backend-go/internal/store/queries/health.sql` (new)
- `backend-go/internal/store/sqlc/db.go`, `health.sql.go`, `models.go` (new, generated)
- `backend-go/internal/store/testdata/migrations/00001_create_migrate_probe.sql`, `00002_add_migrate_probe_note.sql` (new, test-only)
- `.github/workflows/ci.yml` (modified — `backend-go` job only)
- `docs/debugging-guide-go.md` (modified — §1, §2, §4, port-in-use note)
- `_bmad-output/project-context-v2-go.md` (modified — log keys)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-147…D-162)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-2/14/24 resolved, DW-16 partly, DW-25, DW-26)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — epic 2 in-progress, 2.1 → review)
- `_bmad-output/implementation-artifacts/v2-2-1-postgresql-store-foundation-migrations-runner-and-ready.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): store foundation, migrations runner, `/ready`, compose DB on 55432, CI service + `sqlc diff`; D-147…D-162; DW-2, DW-14, DW-24 closed, DW-16 partly; DW-25, DW-26 deferred; status review |
| 2026-12-05 | Code review (autonomous): 8 patches applied, 5 deferred (DW-27…DW-30, DW-7 note), D-163; all checks re-run green; status done |
