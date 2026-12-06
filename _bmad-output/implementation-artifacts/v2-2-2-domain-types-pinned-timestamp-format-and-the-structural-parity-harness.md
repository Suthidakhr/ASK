---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.2: Domain types, pinned timestamp format and the structural parity harness

Status: done

<!-- ASK v2 story. Sprint key: v2-2-2-domain-types-pinned-timestamp-format-and-the-structural-parity-harness (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want the contract types, unions and the parity comparator in place before any endpoint,
so that "nil slice → null", wrong timestamp formats and unknown sentiments are caught by tests, not by users.

**Implements:** D-034, D-035, D-036, D-046 🔁 D-073, D-062 · **Requirements:** FR-A05, FR-UX04 (backend side), NFR-D03, UX-DR1 · **Epic:** 2 (no owner gate — D-113) · **Targets deferred items:** DW-4, DW-5, DW-19 (harness part), DW-21

## Acceptance Criteria

1. **Catalog.** `internal/domain/catalog.go` defines `Category` with exactly the five Thai strings from v1 `schemas.py` (`ดอกเบี้ยโลก`, `พลังงาน`, `หุ้นไทย`, `เทคโนโลยี`, `ตลาดโลก`, in that order), `Sentiment` (`bullish`/`bearish`/`neutral`), `Direction` (`positive`/`negative`/`neutral`), the sector list verbatim from v1 `backend/app/ai/prompts.py` (Banking, Finance, Energy, Technology, Materials, Healthcare, Consumer, Industrial, Real Estate, Utilities) and an empty ticker reference list (OQ-2); each union has `Valid()`; `catalog_test.go` asserts the exact values.
2. **Timestamp and Date.** `domain.Timestamp` always JSON-encodes UTC with layout `2006-01-02T15:04:05.000000Z`; `domain.Date` encodes `"YYYY-MM-DD"`. A unit test asserts the exact string for a known non-UTC instant (2026-06-22T10:00:00.5+07:00 → `"2026-06-22T03:00:00.500000Z"`), and decoding rejects timezone-naive input.
3. **Domain types.** `internal/domain/types.go` defines `NewsItem`, `AIAnalysis`, `StockImpact`, `DailyBrief`, `Theme`, sentinel errors `ErrNotFound`, `ErrArchived`, `ErrConflict` and `ValidationError{Fields}`.
4. **DTOs and respond helpers.** `internal/httpapi/dto.go` DTOs mirror the v1 Pydantic models field by field (same names and order, every field tagged, no `omitempty`); a `nonNil` helper guarantees `[]`; `writeValidationError` produces `{"detail":[{"loc":[…],"msg":"…","type":"…"}]}` with `loc` starting `"query"` or `"body"`. A test encodes a DTO with nil slices and asserts `[]` in the output.
5. **Parity harness.** `internal/httpapi/contract_test.go` helpers compare a v2 response with a recorded fixture by rules (a)–(g) of the architecture's Parity testing section: (a) identical key sets, (b) identical JSON types incl. `null` vs `[]`, (c) timestamps as instants, (d) seed ids exact and generated ids by UUIDv4 format, (e) list order, (f) status + `detail` exact, (g) 422 compared on `loc` only. Self-tests prove the comparator **fails** on a missing key, on `null` vs `[]`, on a different instant, and **passes** on the same instant in different string formats.
6. **Harness proven on real fixtures (orchestrator brief).** The harness replays the fixtures for routes that already exist (`/`, `/health`, unknown-path 404, wrong-method 405) against the real handler and they pass; negative tests show it fails on a structural mismatch; every fixture in `testdata/contract/` is either replayed now or assigned to the story that will replay it.
7. **Scope.** No endpoint, migration or store code for news, brief, trends or market (Stories 2.3a–2.6). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — catalog (AC: 1)**
  - [x] 1.1 `internal/domain/catalog.go`: `type Category string` + 5 constants (v1 order) + `Valid()` + `Categories() []Category` (a fresh copy each call); `Sentiment`, `Direction` likewise (`Sentiments()`, `Directions()`); `type Sector string` + 10 constants (prompts.py order) + `Valid()` + `Sectors()`; `TickerReference() []string` returns an empty, non-nil slice (OQ-2). Package comment for `domain`.
  - [x] 1.2 `catalog_test.go`: exact values and order of every list, `Valid()` table (each member true; `""`, case variants, `very-bullish`, an English category name false), accessors return copies (mutating the result does not change the next call), ticker list empty and non-nil.
- [x] **Task 2 — Timestamp and Date (AC: 2)**
  - [x] 2.1 `internal/domain/timestamp.go`: `TimestampLayout` const; `Timestamp` struct wrapping `time.Time`; `NewTimestamp(t)` = UTC + truncate to µs (Postgres precision); `Time()`, `String()`, `Equal()`; `MarshalJSON` → `"<layout>"`; `UnmarshalJSON`: JSON `null` is a no-op (encoding/json convention — required fields use pointers), otherwise a JSON string in RFC 3339 **with** an offset (`Z` or `±hh:mm`, any fraction digits); naive or malformed → error.
  - [x] 2.2 `Date` (year, month, day — no time zone): `NewDate(y, m, d) (Date, error)` (rejects impossible dates), `DateOf(t)` (calendar date in `t`'s location), `ParseDate("YYYY-MM-DD")` (exact form only), `String()`, `MarshalJSON`/`UnmarshalJSON`.
  - [x] 2.3 `timestamp_test.go`: the exact AC string; zero and nanosecond inputs (truncation, not rounding); UTC/`+07:00`/fraction inputs decode to the same instant; naive, date-only, empty, number and garbage inputs rejected; `null` leaves the value untouched; round trip. Date: exact encoding, `DateOf` in Bangkok at 2026-06-21T18:30Z → `2026-06-22`, invalid dates and non-exact forms (`2026-6-1`, `2026-06-22T00:00:00Z`) rejected.
- [x] **Task 3 — domain types and errors (AC: 3)**
  - [x] 3.1 `internal/domain/types.go`: `StockImpact{Symbol, Direction, Reason *string}`, `AIAnalysis{Summary, AffectedSectors []string, AffectedStocks []string, Sentiment, AnalysisAt time.Time}`, `NewsItem{ID, Headline, Summary, SourceURL, Content, Category, PublishedAt time.Time, Source, AIAnalysis *AIAnalysis, StockImpacts []StockImpact, Featured}`, `DailyBrief{BriefDate Date, OverallSentiment, KeyDevelopments, Opportunities, Risks []string, GeneratedAt time.Time}`, `Theme{ID, Name, Description, OverallSentiment, ArticleCount int, LastArticleAt, CreatedAt time.Time}` — contract fields only; columns such as `superseded_at`, `model`, `prompt_version` arrive with their stories.
  - [x] 3.2 `errors.go` (same package): `ErrNotFound`, `ErrArchived`, `ErrConflict`; `FieldError{Field, Msg, Type}`; `ValidationError{Fields []FieldError}` with a pointer-receiver `Error()`.
  - [x] 3.3 Tests: `errors.Is` on wrapped sentinels; `errors.As` finds a wrapped `*ValidationError`; `Error()` text lists every field.
- [x] **Task 4 — DTOs, `nonNil`, respond helpers (AC: 4; DW-5)**
  - [x] 4.1 `internal/httpapi/dto.go`: `nonNil[T]`; exported DTOs for the v1 response models v2 serves — `StockImpactDTO`, `AIAnalysisDTO`, `NewsItemDTO`, `NewsListResponse`, `CategoriesResponse`, `DailyBriefDTO`, `MarketThemeSummaryDTO`, `MarketThemeDTO`, `IndexItemDTO`, `TickerItemDTO`, `MarketSnapshotDTO`, `SectorPerformanceDTO`, `WebhookIngestResponse`, `AIAnalysisResponse` — v1 field order, `json:"snake"` tags, no `omitempty`, timestamps `domain.Timestamp`, `brief_date` `domain.Date`, nullable = pointer. Mappers from domain: `newsItemDTO`, `aiAnalysisDTO`, `dailyBriefDTO(b, isFallback)`, `themeSummaryDTO`, `themeDTO(theme, articles)` — every slice through `nonNil`.
  - [x] 4.2 `respond.go`: `writeJSON(w, r, status, v)` / `writeError(w, r, status, detail)` take the request so an encode failure is logged at ERROR (`response encode failed`, `err`) before the generic 500 (DW-5); `writeValidationError(w, r, locQuery|locBody, *domain.ValidationError)` → 422 list shape (`loc` = `[source, field]`, `msg`, `type`; empty list → `[]`). Update every caller and test.
  - [x] 4.3 `dto_test.go`: reflection check over every DTO — each field has a `json` tag, no `omitempty`/`-`/`string` option, and the key order equals the list written from `schemas.py`; mappers with nil slices and nil analysis encode `[]` / `null` (exact JSON); a DTO built without `nonNil` encodes `null` (shows why the helper exists); `writeValidationError` exact bodies for query and body; encode-failure log line.
- [x] **Task 5 — parity harness (AC: 5, 6; DW-4, DW-19, DW-21)**
  - [x] 5.1 `contract_test.go`: `loadFixture(t, case)`; `replay(t, h, fx, subst)` (request target `http://localhost:8000<path>` so `Host` matches the recording; `subst` replaces ids baked into later fixtures' path/body — README note); `compareResponse(fx, got, rules) []string` returning every mismatch with its JSON path; `assertParity(t, h, case)`.
  - [x] 5.2 Rules: (a) key sets; (b) JSON kinds (`null`, bool, number, string, array, object); numbers compared numerically (`38947.0` = `38947`); (c) an expected string in RFC 3339 date-time form is a timestamp: v2's value must be in the pinned layout and the same instant; (d) an expected UUIDv4 is compared by format, every other string exactly (seed ids included); (e) arrays by length and position; (f) status and every other scalar exactly, incl. `detail`; (g) 422 with a list `detail`: same length, `loc` equal per element, v2 elements must carry string `msg` and `type`. Headers: `content-type` exact, `location` resolved against the request URL, `allow` as a method set (v2's implicit `HEAD` beside `GET` ignored); a header absent from the fixture must be absent from v2. Body `null` ⇔ empty v2 body.
  - [x] 5.3 Named per-case exceptions in one table, each with its reason: `root` `$.version` = `"2.0.0"` (v2 identifies itself; Story 1.2 AC); `market-overview` `$.last_updated` by `HH:MM` and `$.ai_summary.date` by `DD Mon YYYY` (D-142, DW-19) — used by Story 2.6.
  - [x] 5.4 DW-4: `GET /health/{$}` → 307 `Location: /health` (query kept, no body, no content type) via a reusable `redirectTo(target)` handler that 2.3b/2.4/2.5 use for their slash redirects.
  - [x] 5.5 Tests: comparator self-tests (table: each rule passes and fails as specified, incl. the four AC cases); `TestContractParity` replays `root`, `health`, `health-trailing-slash`, `not-found-path`, `method-not-allowed` against `NewHandler`; negative end-to-end: broken handlers (extra key, `null` list, non-pinned timestamp, wrong status) produce mismatches; DTO ↔ fixture round trip: each 2xx read/webhook-response fixture decoded strictly into its DTO and re-encoded passes the comparator (proves DTO key sets and timestamp handling against real v1 output); fixture inventory: every `*.json` in `testdata/contract/` is replayed now or owned by a named later story.
- [x] **Task 6 — docs and tracking**
  - [x] 6.1 `backend-go/README.md` layout/tests; `docs/debugging-guide-go.md` only where this story makes it wrong (`writeJSON` signature in examples, how to run the parity tests); project-context-v2-go `writeJSON` line.
  - [x] 6.2 Decision rows from D-164; DW-4, DW-5 closed, DW-19 and DW-21 updated; Dev Agent Record; sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + reviewer's own mutation tests). All ACs met; 7 patched, 3 deferred groups, rest dismissed.

- [x] [Review][Patch] Rule (d) let a wrong generated id pass: once `replay` substitutes v1's id, v2 must return exactly its own id (duplicate ingest with a fresh UUID and a read-back with another article's id both passed before; proven in a scratch copy) [backend-go/internal/httpapi/contract_test.go:392] — D-174
- [x] [Review][Patch] Trailing `]`/`}` after the JSON body passed (`dec.More()`); now `dec.Token() == io.EOF` [backend-go/internal/httpapi/contract_test.go:292]
- [x] [Review][Patch] A `caseExceptions` path that never matches (typo, container path, stale) was silently ignored; now fails "exception never applied" [backend-go/internal/httpapi/contract_test.go:278]
- [x] [Review][Patch] 422 elements could carry any extra key; now only v1's keys plus `msg`/`type` [backend-go/internal/httpapi/contract_test.go:460]
- [x] [Review][Patch] Duplicate response headers and repeated `Allow` methods were hidden (`Header.Get`, `slices.Compact`) [backend-go/internal/httpapi/contract_test.go:185]
- [x] [Review][Patch] Zero `Timestamp` encoded as year 1 while zero `Date` refused; both refuse now; `ParseDate("0000-01-01")` rejected like `NewDate`; decode comment no longer claims full AwareDatetime parity [backend-go/internal/domain/timestamp.go:36] — D-173 (revises D-164)
- [x] [Review][Patch] DTO nullability was not pinned (round trip cannot see it): reflection test now requires pointer ⇔ v1 `X | None` and catches `*time.Time`/`[]time.Time` [backend-go/internal/httpapi/dto_test.go:37]
- [x] [Review][Defer] Inbound timestamp forms stricter than Pydantic; `loc` cannot hold integer indices [backend-go/internal/domain/timestamp.go:44] — deferred, DW-32 (Epic 3)
- [x] [Review][Defer] Lists outside mappers (news items, categories, snapshot, top-level trends/sectors) can encode `null`; webhook `status` fields untyped [backend-go/internal/httpapi/dto.go:47] — deferred, DW-33 (2.3a–2.6, 3.2/3.3)
- [x] [Review][Defer] market-overview value check, `POST /health/` 405 vs v1 307 (D-170), `HEAD /ready` hits the DB, `subst` order [backend-go/internal/httpapi/server.go:24] — deferred, DW-34

## Dev Notes

### Current state of the files this story changes

- `internal/httpapi/respond.go` — `writeJSON(w, status, v)` marshals with `json.Marshal` (no trailing newline, byte-identical to FastAPI), on error writes `{"detail":"Internal Server Error"}` 500 **without logging** (DW-5). `writeError(w, status, detail)`. Callers: `server.go` (router 404/405), `health.go` (root/health/ready), `middleware.go` (`reportPanic` 500), tests (`respond_test.go`, `middleware_test.go`, `server_test.go`). **Preserve:** no trailing newline, `Content-Type: application/json`, the generic 500 body.
- `internal/httpapi/server.go` — `routes(ready)` registers `GET /{$}`, `GET /health`, `GET /ready`; `router` wrapper turns ServeMux 404/405 into JSON (D-095/D-123), unclean paths → 404 (D-131). **Preserve:** `/health/extra` → 404 (existing test), 405 `Allow: GET, HEAD`.
- `internal/httpapi/health.go` — `apiVersion = "2.0.0"` (deliberate, Story 1.2 AC); v1 fixture says `1.0.0`.
- `internal/domain/` does not exist yet.

### Architecture guardrails

- DTO rules (architecture Format Patterns 1–9): DTOs only in `dto.go`; never `omitempty`; nullable = pointer; lists via `nonNil`; one `domain.Timestamp` type; `brief_date` as `domain.Date`; unions typed with `Valid()`.
- Domain content has one home (D-036): categories, sentiments, directions, sectors, tickers only in `catalog.go`.
- Layering: `httpapi` → `domain` allowed; `domain` imports nothing internal. No package-level mutable state exposed (accessors return copies).
- Tests: stdlib `testing` + `go-cmp`; table-driven; unit tests parallel-safe; no DB in this story.
- Comments only for a non-obvious *why*.

### Fixture facts (testdata/contract/README.md)

- File shape `{"case","request":{"method","path","body"},"response":{"status","headers","body"}}`; headers kept: `content-type`, `location`, `allow`; 307 bodies are `null`.
- v1 keeps the input offset (`+07:00`) and writes `Z` for UTC; frozen instant has no fractions.
- `allow: GET` on 405 (v2 adds `HEAD` because ServeMux GET patterns match HEAD — Story 1.2).
- `/market/overview` `last_updated` `"03:00"` and `ai_summary.date` `"22 Jun 2026"` → compare by format (D-142).
- The generated article id is a UUIDv4 baked into later fixtures' requests — a replay must substitute v2's id.
- v1 seed `affected_sectors` are Thai labels (`ท่องเที่ยว`, `ค้าปลีก`…), not the prompts.py catalogue → `AIAnalysis.AffectedSectors` stays `[]string`.

### Scope boundaries (do not pull forward)

- Endpoints, migrations, store queries, seed: 2.3a–2.6. Slash redirects for `/news`, `/daily-brief`, `/trends`: 2.3b/2.4/2.5 (they reuse `redirectTo`). Inbound payload DTOs and body decoding: Epic 3. Legacy market JSON: 2.6 (served raw, no DTO). CORS parity: middleware (D-126), not fixtures.

### Previous story intelligence (2.1 and Epic 1)

- Lint found gosec/bodyclose/contextcheck issues last time — avoid helpers that return `*http.Response`; build test values at runtime if gosec flags literals; no `//nolint`.
- `go test -race -count=1`; lint with and without `--build-tags integration`; vet `-tags integration` and `-tags spike`.
- The debugging guide is verified from real runs (D-143).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.2
- `_bmad-output/planning-artifacts/architecture-v2.md` → Format Patterns (API DTOs, Parity testing), Process Patterns (errors), Domain Isolation, Project Directory Structure (`domain/`, `httpapi/`)
- `_bmad-output/project-context-v2-go.md` → HTTP contract, Testing rules
- `backend/app/models/schemas.py`, `backend/app/ai/prompts.py` (read-only v1 truth)
- `backend-go/testdata/contract/README.md`
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-4, DW-5, DW-19, DW-21

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- Go facts checked on go1.27.4 before relying on them: `time.Format` with `.000000` truncates (test `999_999_999 ns → .999999`); `time.Parse(time.RFC3339, …)` accepts any number of fraction digits and rejects naive input; `reflect.Type.Fields()` iterator exists (used by the DTO key-order test); ServeMux `GET /health/{$}` matches only `/health/` (existing `/health/extra` → 404 test still passes).
- First lint pass: 1 issue — gosec G304 on `os.ReadFile(filepath.Join(fixtureDir, name))` in the harness; fixed with `fs.ReadFile(os.DirFS(fixtureDir), …)` (fs paths cannot escape the root), no `//nolint` anywhere.
- Mutation check of the harness (scratch copy of the module, repo untouched): disabling the JSON-kind check → 5 failing tests; the missing-key check → 5; the instant comparison → 3; header comparison → 3; removing the `GET /health/` route → 2. Each rule is load-bearing.
- Real binary (port 8765, compose DB): `GET /health/?x=1` → `307`, `Location: /health?x=1`, `Content-Length: 0`, no `Content-Type`; `POST /health/` → 405 `Allow: GET, HEAD` JSON; access lines `"path":"/health/","status":307` and `405`. The guide's parity-failure sample was captured from a real run with the redirect route removed (scratch copy).
- Final checks (2026-12-05, go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go mod tidy -diff` clean (no new module; go-cmp was already a test dependency); `go mod verify` all modules verified; `sqlc diff` clean; `golangci-lint run` and `--build-tags integration` and `--build-tags spike` → `0 issues.`; `go test -race -count=1 ./...` ok; `make test-integration` against `docker compose up -d db` (port 55432 free before start; the owner's 5432 never touched) ok for all packages; `docker compose down -v` afterwards (container, network, volume removed); `git status --short backend frontend` empty.

### Completion Notes List

- **Domain** (`internal/domain`, new): `catalog.go` (5 Thai categories in v1 order, sentiments, directions, 10 prompts.py sectors, all typed with `Valid()`, copy-returning accessors, empty ticker list — D-165); `timestamp.go` (`Timestamp` pinned UTC µs layout, RFC 3339-with-offset decode, naive rejected; `Date` civil date, exact `YYYY-MM-DD`, `DateOf`, zero Date refuses to encode — D-164); `types.go` (NewsItem, AIAnalysis, StockImpact, DailyBrief, Theme — contract fields only); `errors.go` (sentinels, `ValidationError{Fields}` — D-168). AC example verified: 2026-06-22T10:00:00.5+07:00 → `"2026-06-22T03:00:00.500000Z"`.
- **DTOs** (`httpapi/dto.go`): 14 response DTOs mirroring `schemas.py` (reflection test pins key order, forbids tag options/embedding/raw `time.Time`), `nonNil`, domain→DTO mappers for 2.3a–2.5 (D-166). Tests show nil slices → `[]`, nil analysis/reason/last_updated → `null`, and why `nonNil` exists (raw nil → `null`).
- **Respond helpers**: `writeJSON`/`writeError` now take `r` and log `response encode failed` (DW-5 closed, D-167); `writeValidationError` with typed `locQuery`/`locBody`.
- **Parity harness** (`httpapi/contract_test.go`): `loadFixture`, `replay` (with id substitution), `compareResponse`/`compareBodies`/`compareHeaders`, `assertParity`, `caseExceptions` (root version; market-overview HH:MM / DD Mon YYYY — DW-19 harness part) — rules (a)–(g) plus exact-by-default scalars and pinned-layout check on v2 timestamps (D-169). `TestContractParity` passes for `root`, `health`, `health-trailing-slash`, `not-found-path`, `method-not-allowed`; `TestContractFixtureInventory` accounts for all 49 fixtures (D-171).
- **Harness proofs** (`contract_harness_test.go`): 41-case comparator table incl. the four AC cases (missing key, null vs [], different instant → fail; same instant in different formats → pass); header table; broken-handler end-to-end cases (extra/missing key, wrong status, plain-text 404, 405 without Allow, 301, redirect body, nil slice → null, v1's own non-pinned timestamps); id substitution; DTO ↔ 18 real v1 fixtures round trip.
- **DW-4 closed** (D-170): `GET /health/` 307 → `/health` via reusable `redirectTo`. **DW-21** triaged (D-172): a, c, d, e closed; b retargeted to 2.3a/3.2/3.3. New **DW-31** (architecture text sync).
- **Docs**: README (status paragraph, layout, log table), debugging guide (request-flow line, `handleBoom` example signature, new §4 "Parity tests against the v1 fixtures" with real output, log table row), project-context-v2-go (`writeJSON` rule). Engineering-journal entry left to the orchestrator.
- **Not done (scope):** no endpoint, migration, store query or seed for news/brief/trends/market; slash redirects for `/news`, `/daily-brief`, `/trends` are left to 2.3b/2.4/2.5 (they reuse `redirectTo`).

### File List

- `backend-go/internal/domain/catalog.go`, `catalog_test.go` (new)
- `backend-go/internal/domain/timestamp.go`, `timestamp_test.go` (new)
- `backend-go/internal/domain/types.go` (new)
- `backend-go/internal/domain/errors.go`, `errors_test.go` (new)
- `backend-go/internal/httpapi/dto.go`, `dto_test.go` (new)
- `backend-go/internal/httpapi/contract_test.go`, `contract_harness_test.go` (new)
- `backend-go/internal/httpapi/respond.go`, `respond_test.go` (modified — `r` parameter, encode-failure log, `writeValidationError`)
- `backend-go/internal/httpapi/server.go`, `server_test.go` (modified — `redirectTo`, `GET /health/{$}`, redirect tests)
- `backend-go/internal/httpapi/health.go`, `middleware.go`, `middleware_test.go` (modified — new `writeJSON`/`writeError` signature)
- `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified)
- `_bmad-output/project-context-v2-go.md` (modified — `writeJSON` rule)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-164…D-172)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-4, DW-5 resolved; DW-19, DW-21 updated; DW-31 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.2 → review)
- `_bmad-output/implementation-artifacts/v2-2-2-domain-types-pinned-timestamp-format-and-the-structural-parity-harness.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): domain catalog/types/errors, Timestamp/Date, DTOs + mappers, respond helpers, `/health/` 307, structural parity harness with self-tests, fixture inventory and DTO round trip; D-164…D-172; DW-4, DW-5 closed, DW-19/DW-21 updated, DW-31 added; status review |
| 2026-12-05 | Code review (autonomous): comparator hardened (exact substituted ids, trailing data, stale exceptions, 422 element keys, duplicate headers — D-174); zero `Timestamp` refuses to encode, `ParseDate` year range (D-173); DTO nullability pinned; DW-32…DW-34; debugging guide parity note; status done |
