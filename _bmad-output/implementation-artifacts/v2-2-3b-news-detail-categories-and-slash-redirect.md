---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.3b: News detail, categories and slash redirect

Status: done

<!-- ASK v2 story. Sprint key: v2-2-3b-news-detail-categories-and-slash-redirect (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As a retail investor using the unchanged frontend,
I want article detail and the category list served from v2, and the slash-less URL to redirect like v1,
so that every news page and link behaves exactly as before.

**Implements:** D-061, D-062, D-073, D-095 · **Requirements:** FR-N03, A03, A06, A07, UX03, UX05, UX07 · UX-DR1, UX-DR4 · **Epic:** 2 (no owner gate — D-113) · **Targets deferred items:** DW-40 (client disconnect → ERROR + 500), DW-33 (`CategoriesResponse` part)

## Acceptance Criteria

1. **`GET /news/categories`** → 200 `{"categories":[…]}`: the five `domain.Categories()` sorted by code point (v1 `sorted(set)`), i.e. `ดอกเบี้ยโลก, ตลาดโลก, พลังงาน, หุ้นไทย, เทคโนโลยี`; built through a mapper with `nonNil` (DW-33). No database call.
2. **`GET /news/{id}`** → 200 `NewsItem` (same DTO as the list, `ai_analysis` joined in one query, `null` while pending, `stock_impacts` `[]`), or 404 `{"detail":"News not found"}` when no row has that id. Like v1 `news_store.get_by_id`, **no retention window** applies. An id that cannot be a stored id (invalid UTF-8, NUL byte) is 404 `News not found` without a query (v1 decodes it to U+FFFD and finds nothing). `GET /news/categories` wins over `{id}` (ServeMux precedence).
3. **`GET /news`** → 307, `Location: /news/` with the query string kept, empty body (reuse `redirectTo`, D-170). `GET /news/{id}/` (incl. `/news/categories/`) → 307 to the slash-less path with the query kept, like FastAPI `redirect_slashes`.
4. **Cancelled requests (DW-40).** When the request context was cancelled (client gone) and the store call fails, the handler logs one INFO `request cancelled` (with `err`), writes no body and the access line shows status **499**; no ERROR line, no 500. Applies to every store-backed handler (`/news/`, `/news/{id}`, `/ready`) through one helper.
5. **Parity.** `contract_test` with `clock.Fixed(2026-06-22T03:00:00Z)` against the seeded test DB passes `news-categories`, `news-item-seed`, `news-item-not-found`, `news-no-slash-redirect`, `news-item-pending` (the article inserted by a test helper as a `news_items` row with the fixture's content and no analysis; the request uses the helper's UUIDv4 through `subst`), plus the router-level `not-found-path` (404) and `method-not-allowed` (405) fixtures; `news-no-slash-redirect` also replays DB-less. `news-item-attached` stays with Story 3.3 (needs the analysis webhook).
6. **Scope.** No ingest/normaliser/analysis attach (3.2/3.3), no daily-brief/trends redirects (2.4/2.5). No change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — store (AC 2)**
  - [x] 1.1 `queries/news.sql`: `GetNews :one` — same select list and `LEFT JOIN` as `ListNews`, `WHERE n.id = @id`. `make generate`; `sqlc diff` clean.
  - [x] 1.2 `store/news.go`: `GetNews(ctx, id) (domain.NewsItem, error)`; `pgx.ErrNoRows` → `domain.ErrNotFound` (wrapped); reuse `newsItemFromRow` (row types have identical fields → conversion).
  - [x] 1.3 Integration tests: seed item with analysis, pending item (null analysis, `[]` impacts), unknown id → `ErrNotFound`, item older than the retention window still returned.
- [x] **Task 2 — service (AC 1, 2)**: `News.Get(ctx, id)` (errors wrapped, `ErrNotFound` still matches `errors.Is`); `News.Categories()` = sorted copy of `domain.Categories()`. Unit tests.
- [x] **Task 3 — HTTP (AC 1–4)**
  - [x] 3.1 `NewsLister` → `NewsReader{List, Get, Categories}`; routes `GET /news` (307), `GET /news/categories`, `GET /news/{id}`, `GET /news/{id}/{$}` (307 slash-less).
  - [x] 3.2 `categoriesResponse` mapper with `nonNil`; `handleGetNews` (UTF-8/NUL guard, `ErrNotFound` → 404 `News not found`).
  - [x] 3.3 `writeStoreFailure(w, r, msg, err)` in `respond.go`: cancelled → INFO + 499 no body; else ERROR `msg` + generic 500. Use it in `/news/`, `/news/{id}`; `/ready` keeps its 503 but logs a cancel as INFO and answers 499.
  - [x] 3.4 Unit tests: categories body exact, detail 200/404/500/cancel, guard ids, redirects (query kept, empty body), precedence (`/news/categories` not looked up as an id), routes table updated.
- [x] **Task 4 — parity (AC 5)**: move the five `news-*` cases from `fixtureOwners`; `news-no-slash-redirect` into `replayedNow`; DB list gets `news-categories`, `news-item-seed`, `news-item-not-found`, `news-no-slash-redirect`, `not-found-path`, `method-not-allowed`, `news-item-pending` (last: its row is inserted right before it, so the list cases never see it). Insert helper reads the fixture body.
- [x] **Task 5 — docs and tracking**: debugging guide (log line `request cancelled`/499, news routes, DB parity list), README route list; decision rows from D-184; DW-40 closed, DW-33 updated; story record; sprint status → review.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + reviewer probes). 0 decision-needed, 4 patch (applied), 3 defer, 7 dismissed. Open redirect: none possible (D-189).

- [x] [Review][Patch] `/news/a%2Fb/` answered 307 → `/news/a%2Fb` → 404; v1 answered 404 directly — `redirectWithoutSlash` now 404s an id containing `/` (mutation-checked) [backend-go/internal/httpapi/server.go:56]
- [x] [Review][Patch] No test pinned the open-redirect guarantee — rows for `/news//evil.com/`, `/news/%2F%2Fevil.com/` (404), `/news/%5C%5Cevil.com/`, `/%6Eews/x/` (Location stays a path) [backend-go/internal/httpapi/server_test.go:76]
- [x] [Review][Patch] "pending case last" enforced only under the `integration` tag — also checked in `TestContractFixtureInventory` [backend-go/internal/httpapi/contract_test.go:596]
- [x] [Review][Patch] `insertPendingArticle` silently relied on the `stock_impacts` default — asserts the fixture value is `[]`; `writeIfCancelled` comment corrected (forced close and unrelated causes also become 499) [backend-go/internal/httpapi/contract_integration_test.go:115, backend-go/internal/httpapi/respond.go:43]
- [x] [Review][Defer] Forced `srv.Close` and unrelated store errors during a disconnect log as INFO 499 (DW-42, with DW-7) [backend-go/internal/httpapi/respond.go:50] — deferred, design of D-187
- [x] [Review][Defer] No per-query deadline on news handlers; no id length cap (DW-43) [backend-go/internal/httpapi/news.go:58] — deferred, pre-existing
- [x] [Review][Defer] `/news/..` detail `Not Found` vs v1 `News not found` (DW-44) [backend-go/internal/httpapi/server.go:73] — deferred, pre-existing (Story 1.2)

## Dev Notes

### Current state of the files this story changes

- `internal/httpapi/server.go` — `routes(deps)` registers `/`, `/health`, `/health/` (307), `/ready`, `/news/{$}`; `router` turns ServeMux 404/405 into JSON; `isCleanPath` 404s unclean paths; `redirectTo(target)` is the 307 helper. **Preserve** all of it.
- `internal/httpapi/news.go` — `NewsLister` (List only), `handleListNews` logs ERROR `list news failed` + 500 for any error (DW-40), Starlette query parsing (D-182). **Preserve** the parsing exactly.
- `internal/httpapi/health.go` — `/ready` logs WARN `ready check failed` + 503 on any error.
- `internal/httpapi/dto.go` — `CategoriesResponse{Categories []domain.Category}` exists without a mapper (DW-33).
- `internal/httpapi/contract_test.go` — `replayedNow`, `replayedWithDB`, `fixtureOwners`; `contract_integration_test.go` `seededHandler` resets, migrates, seeds at the recording instant.
- `internal/store/news.go` / `queries/news.sql` — `ListNews` + mapper `newsItemFromRow(sqlc.ListNewsRow)`.
- `internal/service/news.go` — `NewsStore{ListNews}`, `News.List`.

### v1 behaviour to mirror (backend/app/routers/news.py, read-only)

- `CATEGORIES = {item["category"] for item in NEWS_DATA}` → `sorted(...)`: the 5 seed categories = the 5 catalogue values; Python sorts by code point = Go byte order for UTF-8.
- `get_news_by_id(news_id: str)`: `news_store.get_by_id` — no retention filter; `HTTPException(404, "News not found")`.
- Route order: `/`, `/categories`, `/{news_id}` — `/news/categories` is never an id.
- `redirect_slashes=True`: `/news` → 307 `/news/`; `/news/x/` → 307 `/news/x` (path `{news_id}` matches one segment only).

### Architecture guardrails

- Layering `httpapi` → `service` → `store`; httpapi production code never imports store (consumer interfaces, D-180). Only store imports pgx; `pgx.ErrNoRows` becomes `domain.ErrNotFound` in store.
- SQL only in `queries/*.sql`, generated code committed, `sqlc diff` clean.
- DTOs: no `omitempty`; lists through `nonNil`; `domain.Timestamp`.
- 307 handlers explicit (never ServeMux's 301). Integration tests: tag `integration`, reset first, no `t.Parallel()`.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.3b
- `_bmad-output/planning-artifacts/architecture-v2.md` → API endpoint inventory (lines ~321–339), Routing; `_bmad-output/project-context-v2-go.md` → Routing (`GET /news/categories`, `GET /news/{id}`, 307 handlers)
- `backend/app/routers/news.py`, `docs/api.md` (read-only)
- `backend-go/testdata/contract/README.md` (recording order: the pending/attached cases come after webhooks)
- Prior stories: v2-2-2 (harness rules D-169/D-173/D-174, `redirectTo` D-170), v2-2-3a (D-178/D-182 parsing, D-176 seed, D-180 `Deps`, review DW-40)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-33, DW-34(b), DW-40

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- v1 truth read (read-only): `routers/news.py` (`CATEGORIES` = set of seed categories, `sorted`; `get_news_by_id` → `news_store.get_by_id`, no retention filter, 404 `News not found`; route order `/`, `/categories`, `/{news_id}`), `docs/api.md`.
- Edge probing while writing tests: `/news/%E0%B8%81%2F/` is 404 in v2 (decoded path `/news/ก//` is unclean) — also v1's answer (stripping one slash leaves `/news/ก/`, no route), so the test case was changed rather than the code.
- First integration run green. Verbose parity run: 19 `TestContractParityWithDatabase` sub-tests pass (12 list cases + `news-categories`, `news-item-seed`, `news-item-not-found`, `news-no-slash-redirect`, `not-found-path`, `method-not-allowed`, `news-item-pending`); 11 DB-less `TestContractParity` cases pass (new: `news-no-slash-redirect`).
- Mutation checks (each restored): categories unsorted → `news-categories` fails (`$.categories[1]: got "พลังงาน", v1 "ตลาดโลก"`…); pending insert without the id substitution → `news-item-pending` fails (`status: got 404, v1 200` + missing keys); detail text `Not found` → `news-item-not-found` fails (`$.detail: got "Not found", v1 "News not found"`).
- Real binary (`go build -o <scratchpad>/ask ./cmd/ask`, env vars passed directly, no `.env`; port 8765, compose dev DB, `SEED_DEMO_DATA=true`): boot `service configured` → `migrations applied {applied:2}` → `demo data seeded` → `http server started`; `GET /news/categories` 200 five sorted Thai strings; `GET /news/news-001` 200 full item; `GET /news/does-not-exist` 404 `{"detail":"News not found"}`; `GET /news?category=พลังงาน&limit=2` 307 `Location: /news/?category=…&limit=2`; `GET /news/news-001/` 307 `/news/news-001`; `GET /news/%FF` 404 `News not found`; `POST /news/news-001` 405; `curl -L /news?limit=2` → `news-005, news-004`; SIGTERM → `shutting down`, `server stopped`.
- Final checks (go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (8 packages); `make test-integration` green three times (once before the real-DB cancel test, twice in a row after); `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.`; `go mod tidy -diff` clean; port 55432 only (owner's 5432 untouched); `docker compose down -v` at the end; no `.env`, server or container left; `git status --short backend frontend` empty.

### Completion Notes List

- **Store:** `GetNews` query (same select list as `ListNews`, one `LEFT JOIN`); `Store.GetNews` maps through the shared `newsItemFromRow` via a row-type conversion; `pgx.ErrNoRows` → `domain.ErrNotFound`. Integration test: equals the feed's item for `news-001`, pending item nil analysis/`[]`, an article a year old still returned, unknown/empty/case-different ids → `ErrNotFound`.
- **Service:** `News.Get` (no window, wraps errors, `ErrNotFound` preserved), `News.Categories` (sorted copy of the catalogue) (D-184, D-185).
- **HTTP:** `NewsReader{List, Get, Categories}` (renamed from `NewsLister`); routes `GET /news` (307), `/news/categories`, `/news/{id}`, `/news/{id}/` (307 slash-less, D-186); detail id guards (D-184); `categoriesResponse` with `nonNil` (DW-33 part).
- **DW-40 (D-187):** `writeIfCancelled` / `writeServiceError` — cancelled request → INFO `request cancelled`, no body, 499 in the access line; ERROR + 500 otherwise; `/ready` checks it before its WARN + 503. Unit test for the three routes, own-deadline-still-500 test, real-pgx integration test.
- **Parity (D-188):** `news-item-pending` replayed with a test-inserted pending row under a fresh UUIDv4 + substitution (must be the last DB case, enforced); router-level 404/405 also on the DB stack; `news-item-attached` remains Story 3.3. No `caseExceptions` added.
- **Docs:** README (status line, log table: `request cancelled`, `get news failed`; layout), debugging guide §2 (499 / `request cancelled` with a `jq` filter) and §4 (DB parity case list, pending-case rule, mutation output, tracing `GET /news/{id}` / categories / redirects). Decisions D-184…D-188; DW-40 closed, DW-33 categories part closed, DW-41 added (architecture text). Engineering-journal entry left to the orchestrator.

### File List

- `backend-go/internal/store/queries/news.sql` (modified — `GetNews`)
- `backend-go/internal/store/sqlc/news.sql.go` (regenerated)
- `backend-go/internal/store/news.go` (modified — `GetNews`), `news_integration_test.go` (modified — `TestGetNews`)
- `backend-go/internal/service/news.go`, `news_test.go` (modified — `Get`, `Categories`)
- `backend-go/internal/httpapi/news.go` (modified — `NewsReader`, categories/detail handlers), `news_test.go` (modified)
- `backend-go/internal/httpapi/respond.go` (modified — `writeIfCancelled`, `writeServiceError`), `health.go` (modified — cancel check in `/ready`)
- `backend-go/internal/httpapi/server.go` (modified — news routes, `redirectWithoutSlash`), `server_test.go` (modified — routes/redirect rows)
- `backend-go/internal/httpapi/contract_test.go` (modified — inventory lists, `pendingCase`), `contract_integration_test.go` (modified — `insertPendingArticle`, `TestCancelledRequestWithDatabase`)
- `backend-go/README.md` (modified)
- `docs/debugging-guide-go.md` (modified — §2, §4)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-184…D-188)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-40 resolved, DW-33 updated, DW-41 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.3b → review)
- `_bmad-output/implementation-artifacts/v2-2-3b-news-detail-categories-and-slash-redirect.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): `GET /news/{id}`, `/news/categories`, `/news` and `/news/{id}/` 307s; client-disconnect 499 handling (DW-40); 7 more fixtures replay against the seeded DB (incl. `news-item-pending` via a test-inserted row); D-184…D-188; DW-40 closed, DW-33 part closed, DW-41 added; status review |
| 2026-12-05 | Code review (autonomous): 4 patches applied (escaped-slash redirect → 404, open-redirect tests, pending-case checks, cancel comment), DW-42…DW-44 deferred, D-189; status done |
