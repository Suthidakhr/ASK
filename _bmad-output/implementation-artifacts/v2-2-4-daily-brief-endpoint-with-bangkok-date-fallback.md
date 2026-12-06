---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.4: Daily brief endpoint with Bangkok-date fallback

Status: done

<!-- ASK v2 story. Sprint key: v2-2-4-daily-brief-endpoint-with-bangkok-date-fallback (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As a working professional opening the home page,
I want today's brief, or yesterday's clearly marked as a fallback,
so that the home page is never empty before the 07:00 generation.

**Implements:** D-054 (date semantics), D-025, D-044, D-097 (nullable `model`/`prompt_version`) · **Requirements:** FR-D02, D03, D05 · UX-DR3, UX-DR6 · **Epic:** 2 (no owner gate — D-113) · **Owner item kept open:** D-054 / readiness M-4 (no brief for two days → 404) — implement the documented default, do not decide it.

## Acceptance Criteria

1. **Migration `00003_create_daily_briefs.sql`** creates `daily_briefs` exactly as the architecture schema table: `brief_date date` PRIMARY KEY, `overall_sentiment text`, `key_developments text[]`, `opportunities text[]`, `risks text[]`, `generated_at timestamptz`, `model text NULL`, `prompt_version text NULL` (D-097). Every contract column is `NOT NULL` (as in 2.3a, D-175). Constraints `ck_daily_briefs_overall_sentiment` (`bullish|bearish|neutral`) and `ck_daily_briefs_key_developments_count` (`cardinality(key_developments) BETWEEN 3 AND 5`). A working goose Down. Integration tests prove the names and that bad rows are refused.
2. **Seed.** With `SEED_DEMO_DATA=true`, `store.SeedDemo(ctx, now)` also upserts v1's `DAILY_BRIEF_DATA` (text verbatim), in the same transaction as the news seed, dated as v1's startup seed dated it relative to the injected clock: `brief_date` = the **UTC** date of `now` (v1 `_now.date()`, `_now = datetime.now(timezone.utc)`), `generated_at` = `now − 30 min`, `model`/`prompt_version` NULL. Idempotent: re-seeding the same date updates the one row; a row with `model` set (a worker brief, Story 7.1) is never overwritten by the seed.
3. **`GET /daily-brief/`**: "today" = the **Asia/Bangkok** calendar date of `clock.Now()` (computed once per request). A brief for today → 200 with `is_fallback: false`; else yesterday's (Bangkok) → 200 with `is_fallback: true`; else 404 `{"detail":"No daily brief available"}` (not logged as an error). A brief dated after today is never served. `brief_date` encodes `"YYYY-MM-DD"`, `generated_at` the pinned timestamp layout; lists are never `null` (`nonNil`). One SQL query per request. Store failure → ERROR `get daily brief failed` + 500; client gone → INFO `request cancelled` + 499 (D-187).
4. **Bangkok edge (unit test with `clock.Fixed`)**: "now" 2026-06-21T18:30:00Z (= 01:30 on 22 June in Bangkok) → today is 2026-06-22, yesterday 2026-06-21 (not the UTC date); 16:59:59Z is still 21 June, 17:00:00Z is 22 June.
5. **`GET /daily-brief`** (no slash) → 307 `Location: /daily-brief/`, query string kept, empty body (`redirectTo`, D-170).
6. **Parity.** `daily-brief-no-slash-redirect` replays DB-less (`replayedNow`) and on the DB stack; `daily-brief` replays against the seeded test DB with `clock.Fixed(2026-06-22T03:00:00Z)`. Both leave `fixtureOwners`. A DB-backed test also proves the fallback (`is_fallback: true` one Bangkok day later) and the 404 (two days later) on the full stack. A mutation check shows the parity test fails if the brief is wrong.
7. **Scope.** No brief job, prompt or `Save` (Story 7.1); no `POST /webhooks/daily-brief` (dropped, D-047 — stays 404). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — schema (AC 1)**
  - [x] 1.1 `internal/store/migrations/00003_create_daily_briefs.sql` (Up/Down).
  - [x] 1.2 Update the migration-count expectations (2 → 3) and the test reset lists (`DROP TABLE … daily_briefs …`) in `store/migrate_integration_test.go`, `store/testdb_integration_test.go`, `cmd/ask/main_integration_test.go`, `httpapi/contract_integration_test.go`.
  - [x] 1.3 Extend `TestSchemaNamesFollowTheConventions` / constraint tests to `daily_briefs` (bad sentiment, 2 and 6 developments refused; 3 and 5 accepted; NULL model/prompt_version accepted).
- [x] **Task 2 — store (AC 2, 3)**
  - [x] 2.1 `queries/briefs.sql`: `GetLatestDailyBrief :one` (`WHERE brief_date BETWEEN @oldest AND @newest ORDER BY brief_date DESC LIMIT 1`) and `UpsertSeedDailyBrief :exec` (`ON CONFLICT (brief_date) DO UPDATE … WHERE daily_briefs.model IS NULL`). `make generate`; `sqlc diff` clean.
  - [x] 2.2 `store/brief.go`: `LatestDailyBrief(ctx, oldest, newest domain.Date) (domain.DailyBrief, error)`; `pgx.ErrNoRows` → `domain.ErrNotFound`; `domain.Date` ↔ `pgtype.Date` from year/month/day (never a zone conversion).
  - [x] 2.3 `store/seed.go`: seed the brief in `SeedDemo`'s transaction.
  - [x] 2.4 Integration tests: range selection (today wins, yesterday fallback, future ignored, older → `ErrNotFound`), field round trip, seed idempotency, seed dated by UTC date, seed does not overwrite a worker row.
- [x] **Task 3 — domain + service (AC 3, 4)**
  - [x] 3.1 `domain.Date.AddDays(n)` + tests (month/year/leap boundaries).
  - [x] 3.2 `service/brief.go`: `Brief{store, clock}`, `Current(ctx) (domain.DailyBrief, bool, error)`; Bangkok today/yesterday; `isFallback = BriefDate != today`.
  - [x] 3.3 Unit tests (fake store): the AC 4 edges, the store asked for (yesterday, today), fallback flag, error wrapping keeps `ErrNotFound`.
- [x] **Task 4 — HTTP (AC 3, 5)**
  - [x] 4.1 `httpapi/brief.go`: `BriefReader` interface, `handleGetDailyBrief`; `Deps.Brief`; routes `GET /daily-brief` (307) and `GET /daily-brief/{$}`.
  - [x] 4.2 Unit tests: exact 200 body (key order, formats), fallback true, nil lists → `[]`, 404 body without ERROR, 500 + ERROR, cancel → 499, redirect with query, `POST /daily-brief/` 405, `/daily-brief/x` 404.
  - [x] 4.3 `cmd/ask/main.go` wiring; main integration tests: no seed → 404, seed → 200.
- [x] **Task 5 — parity (AC 6)**: inventory lists; `seededHandler` gets the brief service; DB-backed fallback/404 test; mutation check.
- [x] **Task 6 — docs and tracking**: README (routes, log line, layout), debugging guide (§1 boot lines `applied: 3`, §2 log table if any, §4 parity list + tracing `GET /daily-brief/`), decision rows from D-190, DW updates, story record, sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor). No AC violation. Seed brief text diffed mechanically against v1 `DAILY_BRIEF_DATA` (11 strings + `bullish`): identical. Reviewer re-ran two mutation checks (seed risk text → `daily-brief` parity fails at `$.risks[2]`; service "today" in UTC → 8 service sub-tests fail), both restored.

- [x] [Review][Patch] Migration comment said "one brief per Bangkok calendar date" while the seed dates by the UTC date (D-192) [backend-go/internal/store/migrations/00003_create_daily_briefs.sql:1] — comment now states both dating rules (comment only, schema unchanged)
- [x] [Review][Defer] NULL array elements, multi-dimensional arrays and `'infinity'` timestamps pass the schema and would make the endpoint 500 [backend-go/internal/store/migrations/00003_create_daily_briefs.sql:7, backend-go/internal/store/brief.go:36] — deferred, same pattern pre-exists in news tables (DW-46); Go writers cannot produce these values
- [x] [Review][Defer] Seed guard `WHERE daily_briefs.model IS NULL` relies on the brief job always setting `model` [backend-go/internal/store/queries/briefs.sql] — deferred to Story 7.1 (DW-47), consistent with D-190

## Dev Notes

### v1 behaviour to mirror (read-only)

- `backend/app/routers/daily_brief.py`: `BKK_TZ = timezone(timedelta(hours=7))`; `today = datetime.now(BKK_TZ).date()`; `get_for_date(today)` → `is_fallback False`; else `get_for_date(today − 1)` → `is_fallback True`; else `HTTPException(404, "No daily brief available")`. Route is `/daily-brief/` only; FastAPI `redirect_slashes` answers `/daily-brief` with 307.
- `backend/app/services/daily_brief_store.py`: in-memory dict keyed by `brief_date.isoformat()`; `upsert` replaces the whole record.
- `backend/app/main.py` lifespan: `daily_brief_store.upsert(DAILY_BRIEF_DATA)` at every start.
- `backend/app/services/mock_data.py` `DAILY_BRIEF_DATA`: `bullish`, 4 key developments, 4 opportunities, 3 risks, `generated_at = _now − 30 min`, `brief_date = _now.date()` with `_now = datetime.now(timezone.utc)` (module import time) — **the UTC date**, not Bangkok. Under the fixture clock (03:00Z) both dates are 2026-06-22.
- `schemas.py` `DailyBrief`: `overall_sentiment, key_developments, opportunities, risks, generated_at (AwareDatetime), brief_date (date), is_fallback` — `httpapi.DailyBriefDTO` and `dailyBriefDTO(b, isFallback)` already mirror it (Story 2.2).
- Fixtures: `daily-brief.json` (200, `generated_at` `2026-06-22T02:30:00Z`, `brief_date` `2026-06-22`, `is_fallback` false), `daily-brief-no-slash-redirect.json` (307 → `http://localhost:8000/daily-brief/`).

### Current state of the files this story changes

- `internal/httpapi/server.go` — `Deps{Ready, News}`; `routes()` registers `/`, `/health`, `/health/` (307), `/ready`, the news routes. **Preserve** everything; add the two brief routes and `Deps.Brief`.
- `internal/httpapi/dto.go` — `DailyBriefDTO` + `dailyBriefDTO` exist and use `nonNil`; no change expected.
- `internal/httpapi/respond.go` — `writeServiceError` (ERROR + 500, or 499 on cancel), `writeError`.
- `internal/store/seed.go` — `SeedDemo(ctx, now)` upserts the five articles in one `WithTx`; add the brief there (one transaction, one `demo data seeded` line).
- `internal/domain/timestamp.go` — `Date{year, month, day}`, `NewDate`, `DateOf(t)` (date in `t`'s own location), comparable with `==`.
- `internal/clock/clock.go` — `clock.Bangkok`, `clock.Fixed{T}`. DW-3 (moving clock) is **not** needed: each test builds its own `clock.Fixed`.
- Tests that hard-code "2 migrations" or drop only `ai_analyses, news_items`: see Task 1.2.

### Architecture guardrails

- Layering `httpapi` → `service` → `store`; consumer interfaces (D-180); only store imports pgx; `pgx.ErrNoRows` → `domain.ErrNotFound` in store.
- Time: never `time.Now()` in service/store; Bangkok only to compute dates; `brief_date` is `domain.Date`, scanned from year/month/day.
- SQL only in `queries/*.sql`; generated code committed; integration tests reset first, no `t.Parallel()`.
- 404 for a missing brief is the documented honest state (D-025, "never fabricate"); with no seed in production the endpoint is 404 until Story 7.1 writes briefs.
- D-054 ⏳ OWNER: the fallback is **yesterday only** (architecture). After two days without a brief the endpoint is 404 (readiness M-4). Do not widen the window.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.4 (and 7.1 for what is *not* in scope)
- `_bmad-output/planning-artifacts/architecture-v2.md` → schema table (`daily_briefs`), API table (`GET /daily-brief/`), Brief & themes semantics, open item 6 (M-4)
- `_bmad-output/project-context-v2-go.md` → Time, HTTP contract, Routing, Data access
- `backend-go/testdata/contract/README.md`, fixtures `daily-brief*.json`
- Prior stories: v2-2-2 (D-164/D-173 Timestamp/Date, harness D-169/D-174, `redirectTo` D-170), v2-2-3a (seed D-176/D-183, `Deps` D-180), v2-2-3b (499 D-187, redirects D-186/D-189)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-3, DW-21(d), DW-33, DW-34(b), DW-38

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- v1 truth read (read-only): `routers/daily_brief.py` (UTC+7 today, today → yesterday → 404 `No daily brief available`), `services/daily_brief_store.py`, `main.py` lifespan seed, `mock_data.py` `DAILY_BRIEF_DATA` (`brief_date = _now.date()` with `_now` UTC, `generated_at = _now − 30 min`), `schemas.py` `DailyBrief`, `docs/api.md`; frontend `DailyBriefServer.tsx` (any non-2xx → `DailyBriefCardError`).
- First `make test-integration` green after the changes. Verbose DB parity: 21 `TestContractParityWithDatabase` sub-tests pass (19 from 2.3a/2.3b + `daily-brief`, `daily-brief-no-slash-redirect`, before `news-item-pending`); DB-less `TestContractParity` adds `daily-brief-no-slash-redirect` (12 cases). `TestDailyBriefFallbackWithDatabase` 6 cases pass.
- Mutation checks (each restored): one seed risk text changed → `daily-brief` fails `$.risks[2]: got …อ่อน…, v1 …แข็ง…`; `generated_at` now − 31 min → `$.generated_at: instant 2026-06-22T02:29:00.000000Z, v1 2026-06-22T02:30:00Z`; `is_fallback` inverted → `$.is_fallback: got true, v1 false`; service "today" in UTC instead of Bangkok → `TestBriefTodayIsTheBangkokDate` fails at 18:30Z, 17:00Z and 31 Dec 17:00Z (test then reordered to report the asked range before the error); seed dated by the Bangkok date → `TestSeedDemoBrief` fails (missing `2026-06-21`).
- Real binary (`go build -o <scratchpad>/ask ./cmd/ask`, env vars passed directly, no `.env`; port 8766, compose dev DB on 55432, `SEED_DEMO_DATA=true`): boot `service configured` → `migrations applied {applied:3, db_version:3}` → `demo data seeded` → `http server started`; `GET /daily-brief/` 200 with the v1 text, `brief_date` 2026-12-05, `generated_at` boot − 30 min, `is_fallback:false` (12:35Z = 19:35 Bangkok); `GET /daily-brief?x=1` 307 `Location: /daily-brief/?x=1`, `Content-Length: 0`; `POST /daily-brief/` 405 `Allow: GET, HEAD`; `POST /webhooks/daily-brief` 404; after `UPDATE daily_briefs SET brief_date = brief_date - 1` → `brief_date 2026-12-04`, `is_fallback:true`; after a second one → 404 `{"detail":"No daily brief available"}` (no ERROR line); `\d daily_briefs` shows the NOT NULL columns; SIGTERM → `shutting down`, `server stopped`.
- Final checks (go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (8 packages); `make test-integration` green three times (once during dev, twice in a row at the end); `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.`; `go mod tidy -diff` clean; port 55432 only (owner's 5432 untouched); `docker compose down -v` at the end; no `.env`, server or container left; `git status --short backend frontend` empty.

### Completion Notes List

- **Schema (D-190):** `00003_create_daily_briefs.sql` — architecture columns, contract columns NOT NULL, `ck_daily_briefs_overall_sentiment`, `ck_daily_briefs_key_developments_count`; Down drops the table. Tests: constraint names in `TestSchemaNamesFollowTheConventions`; `TestDailyBriefConstraints` (bad sentiment, 0/2/6 developments refused; 3/5, NULL or set model accepted; duplicate date → PK); migration counts 2 → 3 and reset lists updated in four test files.
- **Store (D-191, D-192):** `queries/briefs.sql` `GetLatestDailyBrief` (range, newest first, LIMIT 1) and `UpsertSeedDailyBrief` (`WHERE daily_briefs.model IS NULL`); `store/brief.go` `LatestDailyBrief` with `pgDate`/`dateFromPG` (year/month/day only); `SeedDemo` writes the brief in the same transaction, dated by the UTC date (v1). Tests: `TestLatestDailyBrief` (empty, out-of-range only, yesterday, today wins, field round trip incl. microseconds and UTC location), `TestDailyBriefDateIgnoresTheSessionTimeZone` (three session time zones via the connection string), `TestSeedDemoBrief`, `TestSeedDemoKeepsAWorkerBrief`.
- **Domain/service:** `domain.Date.AddDays`; `service.Brief.Current` (Bangkok today, one store call for yesterday…today, `fallback = date != today`). Tests: AC 4 edges incl. 16:59:59Z/17:00Z, year end, a non-UTC clock zone; fallback table (today, both, yesterday, two days old → `ErrNotFound`, tomorrow ignored); error wrapping.
- **HTTP:** `httpapi/brief.go` (`BriefReader`, `handleGetDailyBrief`, `No daily brief available` not logged, `get daily brief failed` ERROR + 500, cancel → 499 via `writeServiceError`); `Deps.Brief`; routes `GET /daily-brief` (307) and `GET /daily-brief/{$}`; `main.go` wiring. Tests: exact body for both fallback values, nil lists → `[]` (DW-33 brief part), zero date → 500, redirect without a service call, route/redirect rows (405, `/daily-brief/x` 404, `POST /webhooks/daily-brief` 404), cancel row; `cmd/ask` integration: no seed → 404, seed → 200 on both boots, migrations 3.
- **Parity (D-193):** both daily-brief fixtures replayed (redirect DB-less and with DB); `seededHandlerAt` for the clock; `TestDailyBriefFallbackWithDatabase`; `fixtureOwners` no longer lists 2.4. No `caseExceptions` added.
- **Owner item (D-194 ⏳ OWNER, part of D-054):** fallback is yesterday only; two days without a brief → 404 (frontend error card). Production has no brief until Epic 7.
- **Docs:** README (status, curl, `SEED_DEMO_DATA`, log table `get daily brief failed` / `request cancelled` paths, layout), `.env.example` and `config.go` seed wording, debugging guide §1 (boot lines with `applied: 3`, seed brief dating) and §4 (DB parity list, "Tracing `GET /daily-brief/`" with SQL, experiments and mutation output). DW-33 brief part noted, DW-3 noted (not needed), DW-38 note, DW-45 added. Engineering-journal entry left to the orchestrator.

### File List

- `backend-go/internal/store/migrations/00003_create_daily_briefs.sql` (new)
- `backend-go/internal/store/queries/briefs.sql` (new)
- `backend-go/internal/store/sqlc/briefs.sql.go` (generated, new), `backend-go/internal/store/sqlc/models.go` (regenerated)
- `backend-go/internal/store/brief.go` (new), `brief_integration_test.go` (new)
- `backend-go/internal/store/seed.go` (modified — demo brief)
- `backend-go/internal/store/news_integration_test.go`, `migrate_integration_test.go`, `testdb_integration_test.go` (modified — schema names, migration count, reset list)
- `backend-go/internal/domain/timestamp.go`, `timestamp_test.go` (modified — `Date.AddDays`)
- `backend-go/internal/service/brief.go`, `brief_test.go` (new)
- `backend-go/internal/httpapi/brief.go`, `brief_test.go` (new)
- `backend-go/internal/httpapi/server.go` (modified — `Deps.Brief`, daily-brief routes), `server_test.go` (modified — rows, stub in `newTestHandler`)
- `backend-go/internal/httpapi/news_test.go` (modified — cancel test covers `/daily-brief/`)
- `backend-go/internal/httpapi/contract_test.go` (modified — inventory lists), `contract_integration_test.go` (modified — `seededHandlerAt`, brief service, reset list, cancel path, `TestDailyBriefFallbackWithDatabase`)
- `backend-go/cmd/ask/main.go` (modified — wiring), `main_integration_test.go` (modified — migration count, reset list, brief 404/200)
- `backend-go/internal/config/config.go` (modified — comment), `backend-go/.env.example` (modified — comment)
- `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified — §1, §4)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-190…D-194)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-3/DW-33/DW-38 notes, DW-45 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.4 → review)
- `_bmad-output/implementation-artifacts/v2-2-4-daily-brief-endpoint-with-bangkok-date-fallback.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): `daily_briefs` migration, seed brief (UTC-dated like v1, never overwrites a worker brief), `GET /daily-brief/` with Bangkok today/yesterday fallback and 404, `GET /daily-brief` 307; both daily-brief fixtures replay; D-190…D-194 (D-194 ⏳ OWNER, part of D-054); DW-45 added; status review |
| 2026-12-05 | Code review (autonomous): 0 decision-needed, 1 patch applied (migration comment), 2 deferred (DW-46, DW-47), 6 dismissed; status done |
