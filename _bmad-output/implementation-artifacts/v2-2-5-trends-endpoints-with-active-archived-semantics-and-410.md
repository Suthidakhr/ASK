---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.5: Trends endpoints with active/archived semantics and 410

Status: done

<!-- ASK v2 story. Sprint key: v2-2-5-trends-endpoints-with-active-archived-semantics-and-410 (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As an active investor using the Trends view,
I want active themes ordered by their newest article and archived themes to answer 410,
so that I only see current narratives and stale links explain themselves.

**Implements:** D-039 (replace-set semantics, server-computed fields, archive rule, 410), D-044 (schema: `superseded_at`, `run_date`, cascades), D-097 (nullable `model`/`prompt_version`), D-081 (parity rows through a test-only store helper) · **Requirements:** FR-T02, FR-T03, FR-T04 · UX-DR2 · **Epic:** 2 (no owner gate — D-113).

## Acceptance Criteria

1. **Migration `00004_create_themes.sql`** creates `themes` with exactly the architecture's columns — `theme_id text` PK, `name`, `description`, `overall_sentiment`, `article_count integer`, `last_article_at timestamptz`, `created_at timestamptz`, `superseded_at timestamptz NULL`, `run_date date`, `model text NULL`, `prompt_version text NULL` (D-097) — every other column `NOT NULL` (as D-175/D-190), check `ck_themes_overall_sentiment` (`bullish|bearish|neutral`); and `theme_articles` with PK `(theme_id, news_id)`, FK `theme_id` → `themes` `ON DELETE CASCADE`, FK `news_id` → `news_items` `ON DELETE CASCADE`. `created_at` has **no** database default: the server computes it (D-039). A working goose Down (drops `theme_articles`, then `themes`). Integration tests prove the names, the check, both FKs (unknown news id refused) and both cascades.
2. **`service.Themes`** reads the clock **once per call** (`now`). A theme is **active** iff `superseded_at IS NULL AND last_article_at > now − 48h`; otherwise it is **archived** (FR-T04). `Active(ctx)` returns the active themes ordered by `last_article_at` desc (ties: `theme_id` asc); `Get(ctx, id)` returns the theme and its constituents, or an error matching `domain.ErrNotFound` (unknown id) or `domain.ErrArchived` (superseded, or `last_article_at ≤ now − 48h`). Constituents are loaded only for an active theme.
3. **`GET /trends/`** → 200 `MarketThemeSummary[]` (`[]` when none, never `null` — DW-33 trends part); one SQL query.
   **`GET /trends/{id}`** → 200 `MarketTheme` with `constituent_articles` as full `NewsItem`s (analysis joined, `stock_impacts`, `featured`) **newest first** (`published_at` desc, ties `id` asc), one query for the theme + one for the constituents; 404 `{"detail":"Theme not found"}`; 410 `{"detail":"Theme archived"}`. 404/410 are not logged as errors. Store failure → ERROR `list themes failed` / `get theme failed` + 500; client gone → INFO `request cancelled` + 499 (D-187).
   Same id guards as `GET /news/{id}` (D-184): an escaped slash in the id → router 404 `Not Found`; invalid UTF-8 / NUL → 404 `Theme not found` without a query.
4. **Routes:** `GET /trends` → 307 `Location: /trends/` (query kept, empty body — `redirectTo`, D-170); `GET /trends/{id}/` → 307 to `/trends/{id}` (`redirectWithoutSlash`, D-186/D-189); `POST /trends/` 405 `Allow: GET, HEAD`; `/trends/a/b` 404; `POST /webhooks/themes` stays 404 (D-047).
5. **Unit tests** (fake store, `clock.Fixed`): the 48 h boundary — `last_article_at` exactly `now − 48h` → archived (410) and not listed; 1 ns later → active — and a **superseded theme with a recent article → 410**; the cutoff passed to the store is `now − 48h`; errors keep `ErrNotFound`.
6. **Parity.** The DB parity run inserts, **through a test-only store helper** (build tag `integration`, never in the production binary), the two themes the fixture script pushed to v1 (`webhook-themes-active-created`, `webhook-themes-archived-created` request bodies — same field values, constituents included), after `trends-list-empty` and before `trends-list`. Then `trends-no-slash-redirect` (also DB-less), `trends-list-empty`, `trends-list`, `trends-item-active`, `trends-item-archived` (410), `trends-item-unknown` (404) pass structurally with `clock.Fixed(2026-06-22T03:00:00Z)` and leave `fixtureOwners`. A mutation check shows the parity test fails if the theme or its constituent order is wrong.
7. **Scope.** No clustering job, prompt, `ReplaceActiveSet` or housekeeping purge (Story 4.5 / Story 7.2); no `POST /webhooks/themes` (D-047); the demo seed writes **no** themes (v1 seeded none — `/trends/` is `[]` in dev, as in v1). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — schema (AC 1)**
  - [x] 1.1 `internal/store/migrations/00004_create_themes.sql` (Up/Down).
  - [x] 1.2 Migration counts 3 → 4 and the test reset lists (`DROP TABLE … theme_articles, themes, …`) in `store/migrate_integration_test.go`, `store/testdb_integration_test.go`, `cmd/ask/main_integration_test.go`, `httpapi/contract_integration_test.go`.
  - [x] 1.3 `TestSchemaNamesFollowTheConventions` covers `themes`/`theme_articles`; `TestThemeConstraints`: bad sentiment refused, unknown news id refused (FK), NULL model/prompt_version/superseded_at accepted, deleting a news item removes its `theme_articles` row, deleting a theme removes its `theme_articles` rows.
- [x] **Task 2 — store (AC 2, 3, 6)**
  - [x] 2.1 `queries/themes.sql`: `ListActiveThemes :many` (`superseded_at IS NULL AND last_article_at > @cutoff ORDER BY last_article_at DESC, theme_id`), `GetTheme :one`, `ListThemeArticles :many` (same select list as `ListNews`, joined through `theme_articles`, `ORDER BY published_at DESC, id`), `InsertTheme :exec`, `InsertThemeArticle :exec` (used only by the test helper until Story 7.2). `make generate`; `sqlc diff` clean.
  - [x] 2.2 `store/themes.go`: `ListActiveThemes(ctx, cutoff)`, `GetTheme(ctx, id)` (`pgx.ErrNoRows` → `domain.ErrNotFound`), `ListThemeArticles(ctx, id)` (maps through `newsItemFromRow`).
  - [x] 2.3 `store/testhelpers_integration.go` (`//go:build integration`): `InsertThemeForTest(ctx, TestTheme)` — theme + constituents in one `WithTx`.
  - [x] 2.4 `store/themes_integration_test.go`: list cutoff (exactly at cutoff excluded), superseded excluded, order + tie-break, empty list, `GetTheme` round trip incl. `superseded_at`, unknown → `ErrNotFound`, constituents newest first with analysis/pending, empty constituents.
- [x] **Task 3 — domain + service (AC 2, 5)**
  - [x] 3.1 `domain.Theme` gains `SupersededAt *time.Time` (storage-only, never encoded).
  - [x] 3.2 `service/themes.go`: `ThemeStore` interface, `Themes{store, clock}`, `NewThemes`, `Active`, `Get`, `archiveAfter = 48 * time.Hour`.
  - [x] 3.3 `service/themes_test.go`: AC 5 cases.
- [x] **Task 4 — HTTP (AC 3, 4)**
  - [x] 4.1 `httpapi/trends.go`: `ThemeReader`, `handleListThemes`, `handleGetTheme`; `themeSummaryDTOs` in `dto.go`; `Deps.Themes`; routes in `server.go`.
  - [x] 4.2 Tests: exact 200 bodies (list, detail with constituents), nil list → `[]`, 404/410 bodies with no ERROR, 500 + ERROR, cancel → 499, id guards, route/redirect rows in `server_test.go`, stub in `newTestHandler`.
  - [x] 4.3 `cmd/ask/main.go` wiring; `main_integration_test`: `GET /trends/` → `[]` on boot (with and without seed).
- [x] **Task 5 — parity (AC 6)**: inventory lists, theme insert hook + order check, `seededHandlerAt` gets the themes service, DB-backed 410-for-superseded / 48 h test on the full stack, mutation check.
- [x] **Task 6 — docs and tracking**: README (routes, log lines, layout), debugging guide (§1 `applied: 4`, §4 parity list + "Tracing `GET /trends/`"), decision rows from D-195, DW updates (DW-33, DW-46, DW-43/44 scope), story record, sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor). No AC violation. Reviewer re-ran two mutation checks on the DB parity run (constituents `ORDER BY published_at ASC` → `trends-item-active` fails at `$.constituent_articles[0].ai_analysis…`; `created_at` from `last_article_at` in `themeSummaryDTO` → `trends-list` and `trends-item-active` fail at `created_at`), both restored, `sqlc diff` clean. `go tool nm` on a fresh `ask` build: no `InsertTheme*`/`TestTheme` symbol. Triage: D-199.

- [x] [Review][Patch] Themes job attributed to "Epic 5" (it is Epic 7, Story 7.2; housekeeping is Story 4.5) [backend-go/internal/store/queries/themes.sql:61, backend-go/internal/store/sqlc/themes.sql.go:81, backend-go/internal/store/testhelpers_integration.go:24, backend-go/internal/httpapi/contract_test.go:500, backend-go/internal/httpapi/contract_integration_test.go:167, backend-go/cmd/ask/main_integration_test.go:205, backend-go/README.md:5,20, docs/debugging-guide-go.md:44,537, decision-log D-195/D-197/D-198, this story AC 7 / Dev Notes] — corrected (comments/docs only; sqlc regenerated)
- [x] [Review][Patch] Debugging guide's "real parity output" for the trends mutations was spliced (a sibling subtest shown nested) [docs/debugging-guide-go.md:564] — replaced with verbatim output from the two re-run mutation checks
- [x] [Review][Defer] `theme_id` PK across runs: a reused model slug fails the run or revives a superseded row; idempotent re-run of a slot; supersede-only so the two-read detail stays safe; server-computed `last_article_at` needs 7.2's own test (parity keeps v1's webhook value); no `theme_articles(news_id)` index for the purge cascade [backend-go/internal/store/migrations/00004_create_themes.sql:10,26] — deferred to Story 7.2 / 4.5 (DW-49)
- [x] [Review][Defer] `last_article_at = 'infinity'` (manual SQL only) is listed with a zero timestamp but 410 on detail [backend-go/internal/store/themes.go:70] — added to DW-46 (one fix across all tables, D-195)

Dismissed (12): two-read race on the detail (D-196; housekeeping only deletes themes archived/superseded > 7 days, supersede keeps rows and links — see DW-49(b)); `article_count` not recounted after purges and no retention window on constituents (v1 behaviour, D-196); sqlc `InsertTheme`/`InsertThemeArticle` in the untagged package (D-197; not linked into the binary, no route); helper compiled with `-tags integration` (no binary is built with it); helper does not write `model`/`prompt_version` (not read by 2.5); cross-package DB wipes (`make test-integration` uses `-p 1`); µs vs ns boundary (pgx floors the cutoff, stored values are whole µs, so list and detail agree); no `LIMIT` (≤ 8 themes per run, active set bounded by supersede); row-type conversions (compile-checked); tie-break collation (deterministic within one database, only on equal timestamps); unit-level "not listed" uses a fake (covered by `TestListActiveThemes` and `TestTrendsArchiveWithDatabase`); duplicate news ids in the helper (fixtures have none).

## Dev Notes

### v1 behaviour to mirror (read-only)

- `backend/app/routers/trends.py`: `GET /trends/` → `[MarketThemeSummary(**t) for t in theme_store.get_active()]`; `GET /trends/{theme_id}` → `get_by_id` None → 404 `Theme not found`; `is_archived` → 410 `Theme archived`; constituents = `news_store.get_by_id` of each id (missing ids silently dropped), sorted by `published_at` desc (stable sort: ties keep id-list order).
- `backend/app/services/theme_store.py`: `ARCHIVE_HOURS = 48`; active iff `last_article_at > now − 48h`; archived iff `last_article_at ≤ now − 48h` — "exactly 48 h → archived". v1 had no supersede (whole-theme replace by id); v2 adds `superseded_at` (D-039).
- `schemas.py`: `MarketThemeSummary` (`theme_id, name, description, overall_sentiment, article_count, last_article_at, created_at`), `MarketTheme` (+ `constituent_articles: list[NewsItem]`). `httpapi.MarketThemeSummaryDTO`, `MarketThemeDTO`, `themeSummaryDTO`, `themeDTO` already exist (Story 2.2).
- v1 seeded no themes (D-081); the recorder pushed them through `POST /webhooks/themes` (fixtures `webhook-themes-*`). Active theme: `theme-fed-energy`, constituents `news-001` (21:00Z) + `news-002` (22:00Z), `last_article_at` 2026-06-22T00:00Z (3 h before the frozen instant; webhook-supplied, so not the max constituent time — the test helper stores the fixture values as given). Archived theme: `theme-old-infrastructure`, `news-003`, `last_article_at` 2026-06-19T03:00Z (72 h).
- Frontend: `api.getTrends()` → `/trends/`, `api.getTheme(id)` → `/trends/${id}`; `app/trends/[id]/page.tsx` treats `API error: 410` as the archived state.

### Current state of the files this story changes

- `internal/httpapi/server.go` — `Deps{Ready, News, Brief}`; routes for `/`, health, ready, news, daily-brief. **Preserve** all; add `Deps.Themes` and the four trends routes.
- `internal/httpapi/dto.go` — theme DTOs and mappers exist; add `themeSummaryDTOs` (never nil).
- `internal/httpapi/news.go` — id guards in `handleGetNews`; `redirectWithoutSlash` reads `PathValue("id")`, so the trends wildcard must be named `id`.
- `internal/store/news.go` — `newsItemFromRow(sqlc.ListNewsRow)`; `ListThemeArticles` must select the same columns so its row type converts.
- `internal/domain/types.go` — `Theme{ID, Name, Description, OverallSentiment, ArticleCount, LastArticleAt, CreatedAt}`; `domain.ErrArchived` exists.
- `internal/httpapi/contract_test.go` — `replayedNow`, `replayedWithDB` (pending case last), `fixtureOwners`; `contract_integration_test.go` — `seededHandlerAt` (reset list, services).

### Architecture guardrails

- Layering `httpapi` → `service` → `store`; consumer interfaces (D-180); only store imports pgx; SQL only in `queries/*.sql`; generated code committed.
- The archive rule is a service rule (project-context: "service holds … archive/supersede"); the list query receives the cutoff from the service, the detail decision is made in Go from the row.
- Time: never `time.Now()` outside `clock.System`; `last_article_at`/`created_at` are returned as stored (true event times).
- Integration tests reset first, no `t.Parallel()`. The parity theme insert is test-only (build tag), not a v1-style webhook (D-047).
- Housekeeping (purge after 7 days) and `ReplaceActiveSet` belong to Story 4.5 (housekeeping) and Story 7.2 (themes job).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.5 (and Story 7.2 themes job for what is not in scope)
- `_bmad-output/planning-artifacts/architecture-v2.md` → schema table (`themes`, `theme_articles`), API table (`GET /trends/`, `/trends/{id}`), Brief & themes semantics, housekeeping
- `_bmad-output/project-context-v2-go.md` → HTTP contract, Routing, Data access, Themes, Testing
- `backend-go/testdata/contract/README.md`, fixtures `trends-*.json`, `webhook-themes-*.json`
- Prior stories: v2-2-2 (harness D-169/D-173/D-174, `redirectTo` D-170), v2-2-3a (seed D-176, `Deps` D-180), v2-2-3b (499 D-187, redirects D-186/D-189, id guards D-184), v2-2-4 (D-190…D-194)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-33, DW-34(b), DW-43, DW-44, DW-46

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- v1 truth read (read-only): `routers/trends.py` (404 `Theme not found`, 410 `Theme archived`, constituents via `news_store.get_by_id`, missing ids dropped, sorted `published_at` desc), `services/theme_store.py` (`ARCHIVE_HOURS = 48`, active `>`, archived `<=`), `schemas.py` `MarketThemeSummary` / `MarketTheme` / `ThemeIngestPayload`; fixtures `trends-*`, `webhook-themes-*`, fixtures README (recording order); frontend `api.ts` (`/trends/`, `/trends/${id}`) and `app/trends/[id]/page.tsx` (410 → archived state).
- First `make test-integration` green after the changes; verbose run shows `TestContractParityWithDatabase/trends-no-slash-redirect`, `trends-list-empty`, `trends-list`, `trends-item-active`, `trends-item-archived`, `trends-item-unknown` passing (27 DB cases now) and `TestContractParity/trends-no-slash-redirect` DB-less (13 cases).
- Mutation checks (each restored, `sqlc diff` clean afterwards): constituents `ORDER BY published_at ASC` → `trends-item-active` fails at `$.constituent_articles[0]…` (wrong article's analysis); DTO `created_at` from `last_article_at` → `trends-list` and `trends-item-active` fail at `$.created_at`; service boundary `Before` instead of `!After` (exactly 48 h active) → `TestThemesGetArchiveRule/exactly_48_h_old` and `TestTrendsArchiveWithDatabase/exactly_48_h` (200, want 410) fail; supersede check removed → `TestThemesGetArchiveRule/superseded…` and `TestTrendsArchiveWithDatabase/superseded_with_a_recent_article` fail; list query `>=` cutoff → `TestListActiveThemes` and `TestTrendsArchiveWithDatabase/exactly_48_h` (list not `[]`) fail.
- gosec G115 on the helper's `int32(article_count)`: a bounds check like `store.ListNews` plus the conversion hoisted out of the `WithTx` closure (gosec does not carry the range check into the closure); no `nolint`.
- Real binary (`go build -o <scratchpad>/ask ./cmd/ask`, env vars passed directly, no `.env`; port 8767, compose dev DB on 55432, `SEED_DEMO_DATA=true`): boot `service configured` → `migrations applied {applied:4, db_version:4}` → `demo data seeded` → `http server started`; `GET /trends/` 200 `[]`; `GET /trends?x=1` 307 `Location: /trends/?x=1`; `GET /trends/theme-fed-energy` 404 `Theme not found`; `GET /trends/x/` 307 `/trends/x`; `GET /trends/%FF` 404 `Theme not found`; `POST /trends/` 405 `Allow: GET, HEAD`; `POST /webhooks/themes` 404. After inserting `t-active` (1 h) and `t-old` (48 h + 1 s) by psql: list = `t-active` only, its constituents `news-002` then `news-001`, `t-old` → 410 `Theme archived`; after `UPDATE … superseded_at = now()` `t-active` → 410 and list `[]`; deleting `news-003` removed `t-old`'s link (cascade). No ERROR line; SIGTERM → `shutting down`, `server stopped`. `go tool nm` on the binary: no `InsertThemeForTest`; `go list` of `internal/store` (no tags) excludes `testhelpers_integration.go`.
- Final checks (go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (8 packages); `make test-integration` green twice in a row at the end (plus once during dev); `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.`; `go mod tidy -diff` clean, `go mod verify` ok; port 55432 only (owner's 5432 untouched); `docker compose down -v` at the end; no `.env`, server or container left; `git status --short backend frontend` empty.

### Completion Notes List

- **Schema (D-195):** `00004_create_themes.sql` — architecture columns, non-nullable except `superseded_at`/`model`/`prompt_version`, `ck_themes_overall_sentiment`, no default on `created_at`; `theme_articles` PK `(theme_id, news_id)` with both cascades; Down drops both. Tests: names in `TestSchemaNamesFollowTheConventions`; `TestThemeConstraints` (bad sentiment, unknown news id → `theme_articles_news_id_fkey` with no theme row left, duplicate id → `themes_pkey`, NULLs accepted); `TestThemeArticlesCascade` (both directions, articles kept when a theme goes). Migration counts 3 → 4 and reset lists updated in four test files.
- **Store:** `queries/themes.sql` (`ListActiveThemes`, `GetTheme`, `ListThemeArticles` with the `ListNews` select list, `InsertTheme`, `InsertThemeArticle`); `store/themes.go` (`ListActiveThemes`, `GetTheme` → `ErrNotFound`, `ListThemeArticles` via `newsItemFromRow`); `store/testhelpers_integration.go` (`TestTheme`, `InsertThemeForTest`, one transaction). Tests: `TestListActiveThemes` (empty non-nil, superseded/at-cutoff excluded, 1 µs inside included, order + tie-break, round trip, UTC), `TestGetTheme` (archived + superseded returned with `superseded_at`), `TestListThemeArticles` (newest first, tie-break, analysis joined / pending, empty and unknown → `[]`).
- **Domain/service (D-196):** `domain.Theme.SupersededAt`; `service.Themes` (`Active`, `Get`, `archived`, `archiveAfter = 48h`). Tests: cutoff = now − 48 h, the AC 5 boundary table (3 h, 48 h − 1 ns active; exactly 48 h, 72 h, superseded-recent archived; no constituent read when archived), error wrapping.
- **HTTP:** `httpapi/trends.go` (`ThemeReader`, `handleListThemes`, `handleGetTheme`, id guards), `themeSummaryDTOs`, `Deps.Themes`, four routes; `main.go` wiring. Tests: `[]` for nil/empty (DW-33 trends part closed), exact list and detail bodies (key order, pinned timestamps, constituents as full `NewsItem`s, empty constituents `[]`), 404/410 without ERROR, 500 + ERROR for both routes, id guards without a service call, redirects without a service call, route rows (405s, `/trends/a/b`, `/trends/a%2Fb/`, `/trends//evil.com/`, `POST /webhooks/themes` 404), redirect rows, cancel rows (unit and DB); `cmd/ask` integration: `GET /trends/` → `[]` with and without seed.
- **Parity (D-197):** all six `trends-*` fixtures replay on the DB stack (`trends-no-slash-redirect` also DB-less); fixture themes inserted at `themesCase` from `themeInputs` through `store.InsertThemeForTest`; `themesOrder()` checked in both test files; `TestTrendsArchiveWithDatabase` (48 h − 1 ns, exactly 48 h, superseded-recent → 410 and unlisted). No `caseExceptions` added.
- **Seed (D-198):** no demo themes (v1 had none).
- **Docs:** README (status, curl, request-cancelled paths, two new log lines, layout), debugging guide §1 (boot lines with `applied: 4`, no seed themes) and §4 (DB parity list and ordering, "Tracing `GET /trends/` and `GET /trends/{id}`" with SQL, a by-hand experiment and real mutation output). DW-33 trends part closed; DW-43/DW-44/DW-46 notes; DW-48 added. Engineering-journal entry left to the orchestrator.

### File List

- `backend-go/internal/store/migrations/00004_create_themes.sql` (new)
- `backend-go/internal/store/queries/themes.sql` (new)
- `backend-go/internal/store/sqlc/themes.sql.go` (generated, new), `backend-go/internal/store/sqlc/models.go` (regenerated)
- `backend-go/internal/store/themes.go` (new), `themes_integration_test.go` (new), `testhelpers_integration.go` (new, build tag `integration`)
- `backend-go/internal/store/news_integration_test.go`, `migrate_integration_test.go`, `testdb_integration_test.go` (modified — schema names, migration count, reset list)
- `backend-go/internal/domain/types.go` (modified — `Theme.SupersededAt`)
- `backend-go/internal/service/themes.go`, `themes_test.go` (new)
- `backend-go/internal/httpapi/trends.go`, `trends_test.go` (new)
- `backend-go/internal/httpapi/dto.go` (modified — `themeSummaryDTOs`), `server.go` (modified — `Deps.Themes`, trends routes, redirect comment), `server_test.go` (modified — rows, stub in `newTestHandler`), `news_test.go` (modified — cancel test covers the trends routes)
- `backend-go/internal/httpapi/contract_test.go` (modified — inventory lists, `themesCase`, `themeInputs`, `themesOrder`), `contract_integration_test.go` (modified — themes service, reset list, `insertFixtureThemes`, cancel paths, `TestTrendsArchiveWithDatabase`)
- `backend-go/cmd/ask/main.go` (modified — wiring), `main_integration_test.go` (modified — migration count, reset list, `GET /trends/` checks)
- `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified — §1, §4)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-195…D-198)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-33/DW-43/DW-44/DW-46 notes, DW-48 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.5 → review)
- `_bmad-output/implementation-artifacts/v2-2-5-trends-endpoints-with-active-archived-semantics-and-410.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): `themes`/`theme_articles` migration, trends read path (`GET /trends/`, `GET /trends/{id}` with 404/410, 307s), test-only `store.InsertThemeForTest` (build tag), all six `trends-*` fixtures replay; D-195…D-198; DW-33 trends part closed, DW-48 added; status review |
| 2026-12-05 | Code review (autonomous): no AC violation; 2 patches (Epic 7 / Story 4.5 references, verbatim mutation output in the debugging guide), 2 deferred (DW-49, DW-46 note), 12 dismissed; D-199; status done |
