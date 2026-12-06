---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.3a: News list endpoint on PostgreSQL with demo seed

Status: done

<!-- ASK v2 story. Sprint key: v2-2-3a-news-list-endpoint-on-postgresql-with-demo-seed (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As a retail investor using the unchanged frontend,
I want the news feed and category filter served from v2,
so that I can browse news exactly as before, with articles still visible while analysis is pending.

**Implements:** D-025, D-033 🔁 D-044, D-061, D-062, D-034 · **Requirements:** FR-N02, N03, N05, N06, A03, A05, A06, A07, UX02, UX03, UX05, UX06, UX07 · NFR-D01, R02, P01 · UX-DR1, UX-DR3, UX-DR4, UX-DR5 · **Epic:** 2 (no owner gate — D-113) · **Targets deferred items:** DW-28, DW-33 (news list part), DW-21(b) (retention part)

## Acceptance Criteria

1. **Migrations.** `internal/store/migrations/00001_create_news_items.sql` and `00002_create_ai_analyses.sql` create exactly the architecture schema-table columns, constraints and indexes for `news_items` and `ai_analyses`: `analysis_tracked bool NOT NULL default false` (D-108), `UNIQUE(source_url)`, `UNIQUE(content_hash)`, `CHECK (source_url ~ '^https?://')`, category CHECK (5 values), FK `ON DELETE CASCADE`, sentiment CHECK, `cardinality` CHECKs (≤ 3 sectors, ≤ 5 stocks), the `source`/`model`/`prompt_version` CHECK, `input_truncated`, `input_original_chars`; indexes `(published_at DESC)` and `(category, published_at DESC)`; names `idx_`/`uq_`/`ck_`. Each migration has a working goose Down (integration test: up → down-to-0 → up).
2. **Demo seed.** With `SEED_DEMO_DATA=true` the service (after migrations, before listening) idempotently writes v1 `mock_data.py` `NEWS_DATA` verbatim: ids `news-001`…`news-005`, same text, analyses and `stock_impacts`, timestamps relative to the clock exactly as v1 computes them at import (`now − 6h`, analysis `now − 5h45m`, …). `SEED_DEMO_DATA` false/unset (default) → no seed call at all. Integration test: seed twice → 5 articles, 5 analyses, no duplicates.
3. **`GET /news/`.** Optional `category`, `limit` → `{"items":[…],"last_updated":…}` with items where `published_at >= now − NEWS_RETENTION_DAYS` (default 7; `now` from `clock`), newest first, at most `limit` (default 20), category-filtered if given; `last_updated` = first item's `published_at` or `null`. `category` not one of the 5, empty `category`, `limit` outside 1–50 and non-integer `limit` → 422 with `loc` `["query","category"]` / `["query","limit"]`. The list is **one** indexed SQL query (no per-item query).
4. **Pending analysis.** An item without an `ai_analyses` row has `ai_analysis: null`, `stock_impacts: []`, boolean `featured`, non-null `source`/`source_url`; an empty feed is `{"items":[],"last_updated":null}` (DW-33).
5. **Parity.** `contract_test` with `clock.Fixed(2026-06-22T03:00:00Z)` against the seeded test DB passes every recorded `GET /news/` list case (12 fixtures, incl. the five 422 cases).
6. **Scope.** No `GET /news/{id}`, `/news/categories`, `/news` redirect (2.3b), no ingest/normaliser (3.2). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — migrations (AC 1; DW-28)**
  - [x] 1.1 `00001_create_news_items.sql`, `00002_create_ai_analyses.sql` (+ Down). Columns with defaults are also `NOT NULL` (contract fields are non-null) — decision row.
  - [x] 1.2 Drop the `ErrNoMigrations` branch in `migrate.go` (the set can no longer be empty; an empty embed is now an error). Unit test: every embedded file is `NNNNN_<verb>_<object>.sql` (or `README.md`), versions contiguous from 1 — a misnamed file fails CI instead of being silently ignored.
  - [x] 1.3 Integration: up/down/up on the real set; schema introspection test (constraint and index names, CHECKs reject bad rows, cascade delete).
  - [x] 1.4 Resetting: a shared test helper drops the app tables + `goose_db_version` where a test needs a fresh schema; `cmd/ask` integration tests and `TestEmbeddedMigrationsUp` reset first (D-099, DW-28).
- [x] **Task 2 — queries + store mapping (AC 3, 4)**
  - [x] 2.1 `queries/news.sql`: `ListNews` (one `LEFT JOIN ai_analyses`, `published_at >= @since`, optional category via `sqlc.narg`, `ORDER BY published_at DESC, id`, `LIMIT`); seed upserts `UpsertSeedNewsItem`, `UpsertSeedAnalysis` (`queries/analyses.sql`). `make generate`.
  - [x] 2.2 `store/news.go`: `ListNews(ctx, since, category, limit) ([]domain.NewsItem, error)`; jsonb `stock_impacts` decoded through a store-private struct; pgtype never leaves store.
  - [x] 2.3 `store/seed.go`: `SeedDemo(ctx, now)` — v1 NEWS_DATA verbatim, one transaction, upsert by id.
- [x] **Task 3 — service (AC 3)**: `service/news.go` `News{store, clock, retention}`; `List(ctx, category, limit)` computes `now` once and the cutoff.
- [x] **Task 4 — HTTP (AC 3, 4)**: `httpapi/news.go` — query parsing with FastAPI/Pydantic parity (last value wins; Pydantic int forms; category then limit in one 422), `NewsListResponse` with `nonNil`. `NewHandler(logger, origins, Deps{Ready, News})`.
- [x] **Task 5 — config + wiring (AC 2, 3)**: `NEWS_RETENTION_DAYS` (int ≥ 1, default 7), `SEED_DEMO_DATA` (bool, default false); `main.go` order config → logger → migrate → pool → seed (if enabled) → services → HTTP; DW-28 boot test with an unreachable direct URL.
- [x] **Task 6 — tests (AC 2–5; DW-21(b), DW-33)**: unit handler tests with a fake lister (422 table, defaults, empty feed `[]`/`null`, error → 500); 422 fixtures also replayed in the DB-less `TestContractParity`; integration `contract_integration_test.go` replays all 12 list fixtures against seeded `ask_test`; store tests (seed twice, pending item → null/[] , retention boundary incl. an article older than 7 days, category filter, limit, tie order).
- [x] **Task 7 — docs and tracking**: `.env.example`, README, debugging guide (env table, boot lines, `make run` with seed); decision rows from D-175; DW updates; story record; sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + reviewer checks). 0 decision-needed, 5 patch (applied), 3 defer, 15 dismissed.

- [x] [Review][Patch] Malformed query pairs (`;`, bad `%` escape, no `=`) were dropped by `url.ParseQuery` → 200 with defaults where v1 answers 422; now parsed like Starlette's `parse_qsl` (D-182) [backend-go/internal/httpapi/news.go:58]
- [x] [Review][Patch] A ~1 MB all-digit `limit` cost ~0.5 s CPU in `math/big`; inputs over 4300 chars are now `int_parsing_size` like pydantic-core (D-182) [backend-go/internal/httpapi/news.go:166]
- [x] [Review][Patch] DB parity test migrated without resetting the schema (D-181); now drops the app tables + `goose_db_version` first; store `migratedStore` likewise [backend-go/internal/httpapi/contract_integration_test.go:32, backend-go/internal/store/testdb_integration_test.go:49]
- [x] [Review][Patch] `?limit=+5` handler test exercised a space, not a sign (`+` decodes to space); added `%2B5` and labelled the case [backend-go/internal/httpapi/news_test.go:118]
- [x] [Review][Patch] Migrations README named a non-existent `migrate_test.go` [backend-go/internal/store/migrations/README.md:5]
- [x] [Review][Defer] `SEED_DEMO_DATA` in production would re-date demo articles to the top of the real feed at each boot; cannot overwrite real rows (UUID ids) (D-183) [backend-go/cmd/ask/main.go] — deferred, DW-38 (deploy story)
- [x] [Review][Defer] `stock_impacts` not validated at write time; one malformed row 500s the feed; seed collisions on `source_url`/`content_hash` stop boot [backend-go/internal/store/news.go:82] — deferred, DW-39 (Story 3.2)
- [x] [Review][Defer] Client disconnect logged as ERROR + 500 [backend-go/internal/httpapi/news.go:34] — deferred, DW-40 (2.3b, cross-cutting)

## Dev Notes

### Current state of the files this story changes

- `internal/store/migrate.go` — `newMigrator` treats `goose.ErrNoMigrations` as an empty set (`provider == nil`, D-148); `Up`/`Status` short-circuit. **Change:** remove (DW-28). **Preserve:** session lock 1 s × 300, `PartialError` count, no URL in errors.
- `internal/store/migrations/README.md` says the folder is empty until 2.3a — update.
- `internal/httpapi/server.go` — `NewHandler(logger, origins, ready)` / `routes(ready)`; JSON 404/405 router, unclean-path 404, `redirectTo`. **Preserve** all of it; only add `GET /news/{$}`.
- `internal/httpapi/dto.go` — `NewsListResponse`, `newsItemDTOs` (already `make(..., 0, n)` → never nil). Add a list mapper.
- `internal/httpapi/contract_test.go` — `replayedNow` / `fixtureOwners`; move the twelve `news-list-*` cases out of `fixtureOwners`.
- `internal/config/config.go` — every field in `fields()` with its env tag (test-enforced); errors `config: VAR: …`.
- `cmd/ask/main.go` — serve order; `MIGRATE_ON_START=false` skips migrations.
- `cmd/ask/main_integration_test.go` — `TestRunServesUntilCancelled` expects `applied` 0 (true only while the set was empty) — must reset the schema first and expect 2.

### v1 behaviour to mirror (backend/app/routers/news.py, services/mock_data.py)

- Seed timestamps: `_now = datetime.now(timezone.utc)` at import; `published_at = _now − 6h/5h/4h/3h/1h`, `analysis_at = published + 15 min`. Frozen at 03:00Z → news-001 21:00Z … news-005 02:00Z (fixtures confirm). v2 mirrors this by seeding with `clock.Now()` at boot.
- List: `cutoff = now − NEWS_RETENTION_DAYS days`; `published_at >= cutoff`; category filter; `sorted(reverse=True)` by `published_at`; `[:limit]`; `last_updated = data[0].published_at`.
- Query validation (FastAPI 0.115 / Pydantic 2.9.2, probed in the v1 venv): `category=` → `literal_error`; `limit=abc` → `int_parsing`; `0` → `greater_than_equal`; `51` → `less_than_equal`. Pydantic accepts `" 5 "`, `"+5"`, `"05"`, `"5.0"`, `"5.00"`, `"1_0"`; rejects `"5.5"`, `"5."`, `"0x5"`, `"1e1"`, `"1__0"`. Starlette takes the **last** value of a repeated key.
- `stock_impacts` seed entries have no `reason` → `null` in the contract.

### Architecture guardrails

- Layering: `httpapi` → `service` → `store`; `httpapi` production code never imports `store` (consumer interface `NewsLister`). Only `store` imports pgx/pgtype/sqlc. No `time.Now()` outside `clock`/`main`.
- SQL only in `queries/*.sql`; generated code committed; `sqlc diff` clean.
- DTOs: no `omitempty`; lists via `nonNil`; `domain.Timestamp` pinned layout.
- Integration tests: tag `integration`, `TEST_DATABASE_URL`, reset first, no `t.Parallel()`.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.3a
- `_bmad-output/planning-artifacts/architecture-v2.md` → Data Architecture (schema table), API (endpoint inventory), Format Patterns (DTOs, Parity testing), Project Directory Structure (`store/seed.go`, `service/news.go`, `httpapi/news.go`)
- `_bmad-output/project-context-v2-go.md` → HTTP contract, Routing, Data access, Testing rules
- `backend/app/routers/news.py`, `backend/app/services/mock_data.py`, `backend/app/models/schemas.py` (read-only)
- `backend-go/testdata/contract/README.md`
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-21, DW-28, DW-33

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- v1 truth read: `routers/news.py` (cutoff `now − timedelta(days=N)`, `>=`, stable sort desc, `[:limit]`, `last_updated = data[0]`), `services/mock_data.py` (`_now` at import; offsets 6/5/4/3/1 h, analyses +15 min), `schemas.py`. Pydantic 2.9.2 int parsing probed in `backend/venv` (read-only, `python -I -c`): accepts `" 5"`, `+5`, `05`, `5.0`, `5.00`, `1_0`, `\t5\n`, huge ints; rejects `5.5`, `5.`, `.0`, `0x5`, `1e1`, `1__0`, `_1`, `1_`, `+-5`, `５`, `""`.
- Seed literals generated from `mock_data.py` with a throwaway AST script (scratchpad), so the Thai text is byte-for-byte v1's.
- First integration run: seed failed `invalid input syntax for type json (22P02)` — in `QueryExecModeExec` pgx sends a `[]byte` parameter as bytea. Fixed by `sqlc.arg(stock_impacts)::text::jsonb` and a string parameter (comment in `queries/news.sql`).
- Index check (compose DB, `enable_seqscan=off`, custom plan as unnamed statements get): no category → `Bitmap Index Scan on idx_news_items_published_at`; with category → `Index Scan using idx_news_items_category_published_at` (+ incremental sort on `id`). The `$2 IS NULL OR …` branch folds once parameters are bound.
- Mutation check: seed `news-001` offset 6 h → 7 h makes `TestContractParityWithDatabase` fail on `news-list-default` and `news-list-category-interest-rates` (`$.items[4].published_at: instant 2026-06-21T20:00:00.000000Z, v1 2026-06-21T21:00:00Z`); restored. Verbose run lists all 12 `news-list-*` sub-tests passing against the DB and the 5 422 cases passing in the DB-less `TestContractParity`.
- Real binary (port 8765, compose dev DB, `SEED_DEMO_DATA=true`): boot lines `service configured` → `migrations applied {applied:2, db_version:2}` → `demo data seeded` → `http server started`; `GET /news/` 200 with 5 items `news-005…news-001`, `last_updated` = news-005; `?limit=2` 2 items; `?limit=abc` 422 `loc ["query","limit"]`; energy category → `news-002`; SIGTERM → `shutting down`, `server stopped`; DB then held 5 articles, 5 analyses, goose version 2. Pasted into the debugging guide §1.
- A `make run` re-check with `cp .env.example .env` was refused by the session's permission classifier (it also deleted `.env` and killed the process); not retried. `.env` loading is unchanged since Story 2.1 and the same binary path was verified directly.
- Final checks (2026-12-05, go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go mod tidy -diff` clean; `go mod verify` all verified; `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.` (no `//nolint`, no `#nosec`); `go test -race -count=1 ./...` ok (8 packages); `make test-integration` green three times (twice in a row after the fix, once after the docs); port 55432 free before `docker compose up -d db`, the owner's 5432 never touched; `docker compose down -v` at the end; `git status --short backend frontend` empty.

### Completion Notes List

- **Schema** (`00001_create_news_items.sql`, `00002_create_ai_analyses.sql`, both with Down): architecture columns, `UNIQUE`/`CHECK`/FK cascade/indexes with `uq_`/`ck_`/`idx_` names; defaulted contract columns also `NOT NULL` (D-175). Integration: names introspected, every CHECK/UNIQUE/FK proven to refuse a bad row by constraint name, cascade delete, up → down 0 → up.
- **Migrations (DW-28 closed, D-181):** empty-set branch removed; file-name/contiguity unit test; unreachable direct URL stops boot before listening (unit test, no DB); migrating integration tests reset the schema first.
- **Store:** `ListNews` (one `LEFT JOIN` query, `published_at >= since`, optional category, `ORDER BY published_at DESC, id`, `LIMIT`) → `domain.NewsItem`; `stock_impacts` jsonb via a storage struct; `SeedDemo(ctx, now)` upserts v1 `NEWS_DATA` verbatim in one tx (D-176), raw-content hash until 3.2 (D-177, DW-35).
- **Service:** `service.News.List` computes the window from the injected clock (`now − N × 24 h`).
- **HTTP:** `GET /news/{$}` with FastAPI/Pydantic query parity (D-178), `nonNil` items, `last_updated` pointer; `NewHandler(…, Deps{Ready, News})` (D-180). `GET /news` (no slash), `/news/{id}`, `/news/categories` remain 2.3b.
- **Config:** `NEWS_RETENTION_DAYS` (1–3650, default 7), `SEED_DEMO_DATA` (default false) (D-179); wiring config → logger → migrate → pool → seed → services → HTTP; INFO `demo data seeded`, ERROR `list news failed`.
- **Parity:** 12 `news-list-*` fixtures replay against the seeded DB with `clock.Fixed(2026-06-22T03:00:00Z)` (`TestContractParityWithDatabase`, new `replayedWithDB` list in the inventory); the 5 422 cases also replay without a DB. No `caseExceptions` were needed.
- **DW:** DW-28 closed; DW-33 news-list part closed; DW-21(b) retention part closed; new DW-35 (seed hash → 3.2), DW-36 (architecture text), DW-37 (chunked responses).
- **Docs:** README (status, commands, config, logs, layout), debugging guide §1 (boot lines, env table, `.env` variable count) and §4 (DB-backed parity run with real failure output), `.env.example` (two variables; dev example sets `SEED_DEMO_DATA=true`). Engineering-journal entry left to the orchestrator.

### File List

- `backend-go/internal/store/migrations/00001_create_news_items.sql`, `00002_create_ai_analyses.sql` (new), `README.md` (modified)
- `backend-go/internal/store/queries/news.sql`, `analyses.sql` (new)
- `backend-go/internal/store/sqlc/news.sql.go`, `analyses.sql.go` (new, generated), `models.go` (regenerated)
- `backend-go/internal/store/news.go`, `seed.go` (new)
- `backend-go/internal/store/migrate.go` (modified — empty-set branch removed)
- `backend-go/internal/store/store_test.go` (modified — naming/contiguity/empty-set tests replace the empty no-op test)
- `backend-go/internal/store/testdb_integration_test.go`, `migrate_integration_test.go` (modified), `news_integration_test.go` (new)
- `backend-go/internal/service/news.go`, `news_test.go` (new)
- `backend-go/internal/httpapi/news.go`, `news_test.go`, `contract_integration_test.go` (new)
- `backend-go/internal/httpapi/server.go`, `server_test.go`, `contract_test.go` (modified)
- `backend-go/internal/config/config.go`, `config_test.go` (modified)
- `backend-go/cmd/ask/main.go`, `main_test.go`, `main_integration_test.go` (modified)
- `backend-go/.env.example`, `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified — §1, §4)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-175…D-181; D-148 marked revised)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-28 resolved, DW-21/DW-33 updated, DW-35…DW-37 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.3a → review)
- `_bmad-output/implementation-artifacts/v2-2-3a-news-list-endpoint-on-postgresql-with-demo-seed.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): news/analyses migrations, `GET /news/` (store → service → handler), v1 demo seed, config vars, DW-28 fixes; 12 news-list fixtures replay against the seeded DB; D-175…D-181; DW-28 closed, DW-21(b)/DW-33 partly, DW-35…DW-37 added; status review |
| 2026-12-05 | Code review (autonomous): seed verified verbatim against `mock_data.py` (mechanical AST diff); 5 patches (Starlette query parsing, `limit` size cap, parity-test schema reset, test/README fixes); D-182, D-183; DW-38…DW-40; status done |
