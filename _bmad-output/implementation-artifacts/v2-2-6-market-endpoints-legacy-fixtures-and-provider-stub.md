---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.6: Market endpoints, legacy fixtures and provider stub

Status: done

<!-- ASK v2 story. Sprint key: v2-2-6-market-endpoints-legacy-fixtures-and-provider-stub (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As a retail investor,
I want the market widgets to show stored market data or an explicit "unavailable" state,
so that the sidebar never shows silent or made-up numbers in production.

**Implements:** D-052 (provider deferred, interface stub only), D-025 (demo data only with `SEED_DEMO_DATA=true`), D-044 (schema), D-112 (⏳ OWNER default: legacy endpoints 404 without the seed flag), D-036 (market provider in one place) · **Requirements:** NFR-D02 (backend side), FR-UX07 · UX-DR1, UX-DR3 · **Epic:** 2 (no owner gate — D-113; D-112's default applies, it is not a gate).

## Acceptance Criteria

1. **Migration `00005_create_market_tables.sql`** creates `market_snapshot` (single row: `id` PK with a check `id = 1`, `payload jsonb`, `snapshot_at timestamptz`) and `sector_performance` (`sector_name text` PK, `change_pct double precision`, `direction text` with a union CHECK, `top_article_id text NULL`, `updated_at timestamptz`, `position integer`), every other column `NOT NULL` (as D-175/D-190/D-195), constraint names `ck_<table>_<rule>`, a working goose Down. The data-layer rules of project-context ("direction must not contradict the sign of `change_pct`", finite numbers) are CHECKs on `sector_performance`. Integration tests prove the names and every check.
2. **Demo seed.** With `SEED_DEMO_DATA=true` the boot seed also writes v1's `MARKET_SNAPSHOT_DATA` verbatim (6 indices, 10 tickers, `market_open: true`, `snapshot_at` = now − 5 min, v1's import-time `_now − timedelta(minutes=5)`), in the same transaction as the news/brief seed, as an upsert of row `id = 1` (a restart refreshes it). Sector performance is **not** seeded (v1: empty until pushed).
3. **Finite numbers (v1 `_finite` parity).** The seed (write) path and the snapshot/sector read paths reject NaN/±Inf with an error; a read that hits such a value (or a direction outside the union, or a direction that contradicts the sign) answers 500 with one ERROR line, never a made-up or misleading number.
4. **Endpoints.**
   - `GET /market/snapshot` → 200 `MarketSnapshot` from the stored row, or 404 `{"detail":"No market snapshot available"}` (not logged as an error).
   - `GET /market/sectors` → 200 `SectorPerformance[]` ordered by `position` (ties `sector_name`), `[]` when empty (never `null` — DW-33 market part).
   - `GET /market/overview`, `/market/ticker`, `/market/indices` → **only when `SEED_DEMO_DATA=true`**: the static v1 legacy JSON embedded from `mock_data.py` under `internal/httpapi/legacy/`, with `overview.last_updated` = current Bangkok `HH:MM` and `overview.ai_summary.date` = current Bangkok `DD Mon YYYY` from the clock; otherwise 404 `{"detail":"No market overview available"}` / `{"detail":"No ticker data available"}` / `{"detail":"No index data available"}` (D-112 ⏳ OWNER default). Unit tests cover both modes; `clock.Fixed(2026-06-22T03:00Z)` gives `"10:00"` and `"22 Jun 2026"` (DW-34(a)).
   - Store failure → ERROR `get market snapshot failed` / `list sectors failed` + 500; client gone → INFO `request cancelled` + 499 (D-187).
   - Routes: each of the five with a trailing slash → 307 to the path without it (FastAPI `redirect_slashes`, query kept); `POST` on them → 405 `Allow: GET, HEAD`; `/market`, `/market/`, `/market/x` → 404; `POST /webhooks/market-snapshot` and `/webhooks/sector-performance` stay 404 (D-047).
5. **Provider stub.** `internal/market/provider.go` contains only the `Provider` interface and a `none` implementation. No job kind, schedule or wiring for market data exists (D-052).
6. **Parity.** The DB parity run replays `market-snapshot`, `market-sectors-empty`, `market-overview`, `market-ticker`, `market-indices` against the seeded test DB, then inserts — through a **test-only store helper** (build tag `integration`, never in the binary) — the three sectors of the `webhook-sector-performance` request body (same values, `position` = list index) and replays `market-sectors`. `market-overview`/`-ticker`/`-indices` also replay DB-less. Every `/market/*` fixture passes structurally, with only the existing `caseExceptions` for `market-overview` (`$.last_updated`, `$.ai_summary.date`, D-142); all six leave `fixtureOwners` (`webhook-sector-performance` stays as "input only"). A mutation check shows the parity tests fail on a wrong order or value.
7. **Scope.** No real provider, no network call, no sign-up (choosing one is D-052 ⏳ OWNER); no `market_data` job; no `POST /webhooks/market-snapshot` / `sector-performance` (D-047). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — schema (AC 1)**
  - [x] 1.1 `internal/store/migrations/00005_create_market_tables.sql` (Up/Down).
  - [x] 1.2 Migration counts 4 → 5 and reset lists (`sector_performance, market_snapshot`) in `store/migrate_integration_test.go`, `store/testdb_integration_test.go`, `cmd/ask/main_integration_test.go`, `httpapi/contract_integration_test.go`.
  - [x] 1.3 `TestSchemaNamesFollowTheConventions` covers the two tables; `TestMarketConstraints`: second snapshot row refused, bad direction, NaN/±Inf, sign contradiction refused, neutral with any sign and NULL `top_article_id` accepted.
- [x] **Task 2 — domain (AC 3)**: `domain/market.go` — `IndexQuote`, `TickerQuote`, `MarketSnapshot`, `SectorPerformance`, `Validate()` (finite, direction union, sign rule); table tests.
- [x] **Task 3 — store (AC 2, 3, 4, 6)**
  - [x] 3.1 `queries/market.sql`: `GetMarketSnapshot :one`, `UpsertSeedMarketSnapshot :exec`, `ListSectorPerformance :many`, `InsertSectorPerformance :exec` (test helper only until a provider exists). `make generate`; `sqlc diff` clean.
  - [x] 3.2 `store/market.go`: `MarketSnapshot(ctx)` (no row → `ErrNotFound`; decode + `Validate`), `ListSectorPerformance(ctx)` (`Validate` each row), payload encoding in one place.
  - [x] 3.3 `store/seed.go`: v1 `MARKET_SNAPSHOT_DATA` verbatim, validated before the write, same transaction.
  - [x] 3.4 `store/testhelpers_integration.go`: `InsertSectorsForTest(ctx, []domain.SectorPerformance)` (position = index, one transaction).
  - [x] 3.5 `store/market_integration_test.go`: not found, seed round trip + reseed refresh, bad payloads rejected on read, sectors order/tie/empty/NULL id/UTC.
- [x] **Task 4 — service + provider (AC 4, 5)**: `service/market.go` (`Market{store, clock}`, `Snapshot`, `Sectors`, `BangkokNow`) + tests; `market/provider.go` (`Provider`, `None`) + test.
- [x] **Task 5 — HTTP (AC 4)**: `httpapi/market.go` (`MarketReader`, five handlers, embedded `legacy/*.json`), `httpapi/legacy/{overview,ticker,indices}.json`, DTO mappers in `dto.go`, `Deps.Market` + `Deps.LegacyMarket`, routes; tests (bodies, both modes, 404/500/499, nil lists, routes, redirects); `main.go` wiring (`LegacyMarket: cfg.SeedDemoData`); `main_integration_test` checks both modes.
- [x] **Task 6 — parity (AC 6)**: inventory lists, `sectorsCase` + order check, sector insert hook, legacy cases DB-less, mutation check.
- [x] **Task 7 — docs and tracking**: README, debugging guide (§1 boot `applied: 5`, market tracing section), decision rows from D-200, DW updates (DW-33, DW-34(a), DW-46, new items), story record, sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor). 3 patch, 0 decision-needed, 2 defer, 9 dismissed.

- [x] [Review][Patch] Sector tie-break depended on the database default collation (local `en_US.utf8` vs Neon's default) → `ORDER BY position, sector_name COLLATE "C"`; tie test now uses Thai + mixed-case names, fails without the `COLLATE` (D-206) [backend-go/internal/store/queries/market.sql:27]
- [x] [Review][Patch] A missing/`null` item key in the stored snapshot (e.g. no `value`/`price`/`change_pct`) was served as 0 / `""` → items decoded through pointers, exactly their own four keys required; seven new bad-payload cases (D-207) [backend-go/internal/store/market.go:41]
- [x] [Review][Patch] Embedded legacy JSON was decoded only with `LegacyMarket` on, so the D-202 boot panic never ran in production → decoded at every start [backend-go/internal/httpapi/server.go:51]
- [x] [Review][Defer] Other free-text tie-breaks (news `id`, `theme_id`) also use the default collation [backend-go/internal/store/queries/news.sql:27] — deferred, pre-existing (DW-53)
- [x] [Review][Defer] Provider-story items: case-insensitive payload keys, empty names / duplicate position, demo snapshot persisting after the flag is turned off, zero with a coloured direction [backend-go/internal/store/migrations/00005_create_market_tables.sql:20] — deferred (DW-50 f–i)

## Dev Notes

### v1 behaviour to mirror (read-only)

- `backend/app/routers/market.py`: `/overview` returns `{indices: MARKET_INDICES, sectors: SECTORS, trends: TRENDS, ai_summary: AI_SUMMARY, last_updated: datetime.now().strftime("%H:%M"), news_count: len(NEWS_DATA)}` (naive local time; `news_count` is the constant 5); `/ticker` → `{"ticker": TICKER_DATA}`; `/indices` → `MARKET_INDICES`; `/snapshot` → store or 404 `No market snapshot available`; `/sectors` → `[SectorPerformance(**s) for s in store.get_all()]` in pushed order.
- `mock_data.py`: `AI_SUMMARY.date = TODAY` = `date.today().strftime("%d %b %Y")` computed **at import** (process start); `MARKET_SNAPSHOT_DATA.snapshot_at = _now − 5 min` (`_now` UTC at import); `market_open: True` is a constant.
- `main.py` lifespan seeds `market_snapshot_store.set(MARKET_SNAPSHOT_DATA)`; sector performance only through `POST /webhooks/sector-performance` (replace-all, list order kept).
- `schemas.py`: `IndexItem{name,value,change_pct,direction}`, `TickerItem{symbol,price,change_pct,direction}` (finite validators), `MarketSnapshot{indices,tickers,market_open,snapshot_at}`, `SectorPerformance{sector_name,change_pct,direction,top_article_id|null,updated_at}` (no finite validator on `change_pct` in v1 — v2 is stricter, DB CHECK). Legacy models `MarketIndex`, `LegacySectorItem`, `TrendItem`, `AISummary`, `MarketOverview`.
- Frontend reads only `/market/overview` (`/stocks` page), `/market/snapshot` and `/market/sectors`; `/ticker` and `/indices` have no caller but stay for parity.
- Fixtures: `market-overview` records `last_updated "03:00"`, `ai_summary.date "22 Jun 2026"` (UTC under freezegun, D-142) — compared by format through the existing `caseExceptions`.

### Current state of the files this story changes

- `internal/httpapi/server.go` — `Deps{Ready, News, Brief, Themes}`; **preserve** every route; add `Deps.Market`, `Deps.LegacyMarket` and the market routes.
- `internal/httpapi/dto.go` — `IndexItemDTO`, `TickerItemDTO`, `MarketSnapshotDTO`, `SectorPerformanceDTO` exist (Story 2.2); add the mappers (lists never nil). Header comment already says the legacy endpoints serve embedded v1 JSON.
- `internal/store/seed.go` — `SeedDemo` (news + brief in one `WithTx`); add the snapshot to the same transaction.
- `internal/store/testhelpers_integration.go` — `InsertThemeForTest` pattern (D-197); add the sectors helper next to it.
- `internal/httpapi/contract_test.go` — `replayedNow`, `replayedWithDB` (`pendingCase` last, `themesCase`), `fixtureOwners`, `caseExceptions["market-overview"]`; `contract_integration_test.go` — `seededHandlerAt`, reset list.
- `cmd/ask/main.go` — wiring; `TestHealthAnswersWhenThePoolIsClosed` builds `Deps{Ready}` only, so a nil `Market` must not be touched unless a market route is called.

### Architecture guardrails

- Layering `httpapi` → `service` → `store`; consumer interfaces (D-180); SQL only in `queries/*.sql`; generated code committed; only store imports pgx.
- Bangkok time belongs to `service` (project-context); `httpapi` only formats it. Never `time.Now()` outside `clock.System`.
- Embedded assets stay under the owning package (`internal/httpapi/legacy/`); package-level vars only for `//go:embed`.
- The provider is a stub: `internal/market` is the single home for it (D-036); no job kind/schedule (D-052). Integration tests reset first, no `t.Parallel()`.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.6
- `_bmad-output/planning-artifacts/architecture-v2.md` → schema table (`market_snapshot`, `sector_performance`), API table (`/market/*`, D-112), Deferred decisions (D-052), Domain Isolation (D-036), project tree (`market/provider.go`, `httpapi/legacy/`)
- `_bmad-output/project-context-v2-go.md` → HTTP contract (finite numbers, D-112), Compliance (direction vs sign), Testing
- `backend-go/testdata/contract/README.md`; fixtures `market-*.json`, `webhook-sector-performance.json`
- Prior stories: v2-2-2 (harness D-169/D-173/D-174), v2-2-3a (seed D-176, `Deps` D-180), v2-2-3b (499 D-187, redirects D-186), v2-2-4 (D-192), v2-2-5 (test-only helper D-197)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-19, DW-33, DW-34(a), DW-46

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- v1 truth read (read-only): `routers/market.py`, `services/market_snapshot_store.py`, `services/sector_performance_store.py`, `mock_data.py` (`MARKET_INDICES`, `SECTORS`, `TRENDS`, `AI_SUMMARY` with `TODAY` at import, `TICKER_DATA`, `MARKET_SNAPSHOT_DATA` with `_now − 5 min`), `main.py` lifespan seed, `schemas.py` market models and `_finite`; fixtures `market-*`, `webhook-sector-performance`, fixtures README; frontend `lib/api.ts` (reads only overview/snapshot/sectors) and `SectorHeatmap.test.tsx` (neutral at −0.08).
- `legacy/*.json` generated from the recorded fixture bodies (overview without `last_updated` / `ai_summary.date`) and checked equal to `mock_data.py` by executing it with `python3 -I` (indices, sectors, trends, ai_summary minus date, `news_count` = `len(NEWS_DATA)`, ticker, indices: all `True`).
- First integration run: `TestListSectorPerformance` tie order failed on Thai names (database collation orders Thai differently from code points) — the tie test now uses ASCII names; the production tie-break is unchanged (deterministic within one database, as D-196 noted for themes).
- Mutation checks (each restored; `sqlc diff` clean afterwards): sectors `ORDER BY position DESC` → `market-sectors` fails at `$[0]…`; seed `snapshot_at` now − 4 min → `market-snapshot` fails at `$.snapshot_at`; `legacy/overview.json` `news_count` 6 → `market-overview` fails in both the DB and the DB-less run; `last_updated` formatted `15:04:05` → `market-overview` fails on the `HH:MM` exception; DTO `top_article_id` always nil → `market-sectors` fails at `$[0].top_article_id`; ticker symbol `"AOT "` in the seed → `market-snapshot` fails at `$.tickers[2].symbol`; `service.Market.BangkokNow` returning UTC → `TestMarketBangkokNow` fails.
- Real binary (`go build -o <scratchpad>/ask ./cmd/ask`, env vars passed directly with `env -i`, no `.env`; port 8767; compose DB on 55432, `ask_test` reset first). Without `SEED_DEMO_DATA`: boot `migrations applied {applied:5, db_version:5}`; `/market/snapshot` 404 `No market snapshot available`, `/market/sectors` 200 `[]`, `/market/overview` / `ticker` / `indices` 404 with their three messages, `GET /market/snapshot/?x=1` 307 → `/market/snapshot?x=1`, `/market/` 404, `POST /webhooks/sector-performance` 404, `POST /market/snapshot` 405 `Allow: GET, HEAD`. With `SEED_DEMO_DATA=true` at 13:13 UTC: `demo data seeded`; snapshot 200 (v1 values), sectors `[]`, overview `last_updated "20:13"`, `date "05 Dec 2026"`, `news_count 5`, 6/9/4 indices/sectors/trends; ticker and indices 200. Flipping `tickers[0].direction` by `jsonb_set` → 500 and one ERROR `get market snapshot failed … tickers[0] "SET": direction negative contradicts change_pct 0.6`; inserting a NaN sector by psql → refused by `ck_sector_performance_change_pct_finite`. SIGTERM → `shutting down`, `server stopped`. `go tool nm` on the binary: no `InsertSectorsForTest` / `InsertThemeForTest`, no `internal/market` symbol (not wired, D-203).
- Final checks (go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (9 packages); `make test-integration` green twice in a row at the end (plus during dev); DB parity run 33 cases (was 27), DB-less 16 (was 13); `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.`; `go mod tidy -diff` clean, `go mod verify` ok; port 55432 only (owner's 5432 untouched); `docker compose down -v` at the end; no `.env`, server, binary or container left; `git status --short backend frontend` empty.

### Completion Notes List

- **Schema (D-200):** `00005_create_market_tables.sql` — `market_snapshot` (single-row check) and `sector_performance` (`NOT NULL`s, union, finite and direction-sign checks, no FK on `top_article_id`); Down drops both. Tests: names in `TestSchemaNamesFollowTheConventions`; `TestMarketConstraints` (second row, unknown direction, NaN/±Infinity, positive-with-fall, negative-with-rise refused by name; neutral either sign, zero with any direction, NULL top id accepted). Migration counts 4 → 5 and reset lists updated in four test files.
- **Domain (D-201):** `domain/market.go` — `IndexQuote`, `TickerQuote`, `MarketSnapshot`, `SectorPerformance`, `Validate()`; table tests for every rule.
- **Store (D-201):** `queries/market.sql` (`GetMarketSnapshot`, `UpsertSeedMarketSnapshot`, `ListSectorPerformance`, `InsertSectorPerformance`); `store/market.go` (payload encode/decode in one place, validated both ways; `MarketSnapshot` → `ErrNotFound` when no row; `ListSectorPerformance` non-nil, validated; v1 `MARKET_SNAPSHOT_DATA` as `demoSnapshot`); `seed.go` writes it in the same transaction; `testhelpers_integration.go` `InsertSectorsForTest` + `sectorParams` (build tag). Tests: `TestSeedDemoMarketSnapshot` (not found before, exact v1 values, `snapshot_at` = now − 5 min, reseed keeps one row, no sectors seeded, UTC), `TestMarketSnapshotReadRejectsBadPayloads` (1e400, sign, unknown direction, unknown key, missing key, null list, wrong JSON type), `TestEncodeSnapshotRejectsBadValues`, `TestListSectorPerformance` (empty non-nil, order, NULL id, UTC, tie-break, helper validates and is all-or-nothing).
- **Service / provider (D-203):** `service/market.go` (`Snapshot`, `Sectors`, `BangkokNow`) + tests (pass-through, `ErrNotFound` kept, Bangkok clock incl. a year crossing — DW-34(a)); `internal/market/provider.go` (`Provider`, `None`, `ErrNoProvider`) + test; not wired, no job.
- **HTTP (D-202, D-205):** `httpapi/market.go` (`MarketReader`, five handlers, embedded `legacy/*.json` decoded into typed structs once), DTO mappers in `dto.go`, `Deps.Market` + `Deps.LegacyMarket`, routes with trailing-slash 307s; `main.go` wires `service.NewMarket` and `LegacyMarket: cfg.SeedDemoData`. Tests: 404 snapshot not logged, `[]` for nil/empty sectors (DW-33 market part closed), 500 + ERROR for both DB routes, exact snapshot/sector bodies (nil lists → `[]`, pinned UTC time, `top_article_id` null), legacy off → three 404s while snapshot/sectors still served, Bangkok clock fields (03:00Z → `"10:00"`, `"22 Jun 2026"`), legacy bodies token-equal to the fixtures in v1's key order, route/redirect rows, cancel rows (unit and DB); `cmd/ask` integration: both modes on the real binary path.
- **Parity (D-204):** all six `market-*` fixtures replay on the DB stack; `market-overview` / `-ticker` / `-indices` also DB-less; sectors inserted at `sectorsCase` from `sectorInput` through `store.InsertSectorsForTest`; `sectorsOrder()` in both test files; `TestMarketSnapshotBadDataWithDatabase` (direction against sign, 1e400 → 500 + ERROR; no row → 404). No `caseExceptions` added. `fixtureOwners` keeps only `webhook-sector-performance` ("input only") of the market fixtures.
- **Docs:** README (status, curl, request-cancelled paths, two new log lines, layout incl. `internal/market`), debugging guide §1 (boot lines with `applied: 5` from real runs, seed writes the snapshot, legacy flag) and §4 (DB parity list and order, "Tracing `/market/*`" with SQL, a by-hand experiment and real mutation output). Decision rows D-200…D-205. DW-33 (market part) and DW-34(a) closed; notes on DW-19 and DW-46; DW-50, DW-51, DW-52 added. Engineering-journal entry left to the orchestrator. `docs/api.md` not changed (no earlier v2 story changed it; its v2 section belongs to a later story).
- **Owner items:** none new. D-112 (legacy endpoints 404 without `SEED_DEMO_DATA`) and D-052 (market provider: cost/licence/sign-up) stay ⏳ OWNER with their defaults applied; nothing here calls or chooses a provider.

### File List

- `backend-go/internal/store/migrations/00005_create_market_tables.sql` (new)
- `backend-go/internal/store/queries/market.sql` (new)
- `backend-go/internal/store/sqlc/market.sql.go` (generated, new), `backend-go/internal/store/sqlc/models.go` (regenerated)
- `backend-go/internal/store/market.go` (new), `market_integration_test.go` (new)
- `backend-go/internal/store/seed.go` (modified — snapshot in the seed transaction), `testhelpers_integration.go` (modified — `InsertSectorsForTest`, `sectorParams`)
- `backend-go/internal/store/news_integration_test.go`, `migrate_integration_test.go`, `testdb_integration_test.go` (modified — schema names, migration count, reset list)
- `backend-go/internal/domain/market.go`, `market_test.go` (new); `catalog.go` (modified — package comment)
- `backend-go/internal/service/market.go`, `market_test.go` (new)
- `backend-go/internal/market/provider.go`, `provider_test.go` (new)
- `backend-go/internal/httpapi/market.go`, `market_test.go` (new); `legacy/overview.json`, `legacy/ticker.json`, `legacy/indices.json` (new)
- `backend-go/internal/httpapi/dto.go` (modified — market mappers, header comment), `server.go` (modified — `Deps.Market`, `Deps.LegacyMarket`, market routes), `server_test.go` (modified — rows, stub in `newTestHandler`), `news_test.go` (modified — cancel test covers the market routes)
- `backend-go/internal/httpapi/contract_test.go` (modified — `recordingInstant`, inventory lists, `sectorsCase`, `sectorInput`, `sectorsOrder`), `contract_integration_test.go` (modified — market service, reset list, `insertFixtureSectors`, `TestMarketSnapshotBadDataWithDatabase`, cancel paths)
- `backend-go/cmd/ask/main.go` (modified — wiring), `main_integration_test.go` (modified — migration count, reset list, market checks in both modes)
- `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified — §1, §4)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-200…D-205)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-19/DW-33/DW-34/DW-46 notes, DW-50…DW-52 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.6 → review)
- `_bmad-output/implementation-artifacts/v2-2-6-market-endpoints-legacy-fixtures-and-provider-stub.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): market tables migration, snapshot/sectors read path with validation both ways, v1 snapshot in the demo seed, legacy endpoints behind `SEED_DEMO_DATA` (D-112 default), `market.Provider` stub, test-only `store.InsertSectorsForTest`, all six `market-*` fixtures replay; D-200…D-205; DW-33 market part and DW-34(a) closed, DW-50…DW-52 added; status review |
| 2026-12-05 | Code review (autonomous): sector tie-break `COLLATE "C"` (D-206), strict snapshot item decode + legacy JSON decoded at every start (D-207); DW-53 and DW-50 f–i deferred; status done |
