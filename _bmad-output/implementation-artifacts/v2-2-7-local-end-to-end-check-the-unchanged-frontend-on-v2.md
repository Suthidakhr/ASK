---
baseline_commit: 5fd980a85f992231779fccda869bfbd6c093b502
---

# Story 2.7: Local end-to-end check — the unchanged frontend on v2

Status: done

<!-- ASK v2 story. Sprint key: v2-2-7-local-end-to-end-check-the-unchanged-frontend-on-v2. -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want to see the real frontend working against v2 on my machine,
so that I trust the parity tests with my own eyes before any pipeline work.

**Implements:** D-003 (frontend unchanged, v1 contract), D-059 (`NEXT_PUBLIC_API_URL` is inlined at build time) · **Requirements:** UJ-1, UJ-2, UJ-3 (read paths) · **Epic:** 2 (no owner gate).

## Acceptance Criteria

1. **Given** v2 running locally with `SEED_DEMO_DATA=true` on port 8000 and v1 stopped, **when** the frontend is started from `frontend/` with its default `NEXT_PUBLIC_API_URL` (or set to `http://localhost:8000`) — no frontend file changed — **then** Home (brief + news + sidebar widgets), News with each category filter, a News detail with analysis, a News detail without analysis ("Analysis in progress"), Trends (empty state, since no themes are seeded) and a 404 article page render without console errors from data shape problems.
2. **Given** the check, **when** it is complete, **then** this story file lists each page checked, the observed state, and any difference from v1 (expected: none), and any difference found becomes a failing parity case before it is fixed.
3. **Given** `docs/development.md`, **when** the story is complete, **then** it has a short "Run the frontend against backend-go" section (v1 sections untouched).

## Tasks / Subtasks

- [x] **Task 1 — environment (AC 1)**
  - [x] 1.1 Ports 8000/3000 free, v1 not running; `docker compose up -d db` in `backend-go/` (host port 55432 only — never the owner's 5432).
  - [x] 1.2 Build the v2 binary into the scratchpad and run it with env vars passed directly (`env -i …`, no `.env` file), `PORT=8000`, `SEED_DEMO_DATA=true`, compose DB `ask`.
  - [x] 1.3 Insert one article **without** an analysis into the dev DB via `psql` (local test data, `published_at = now()` — the frontend shows "Analysis in progress" only for articles younger than 24 h, otherwise "Analysis unavailable for this article."). Record the SQL.
- [x] **Task 2 — frontend (AC 1)**: start `frontend/` with `NEXT_PUBLIC_API_URL=http://localhost:8000` in the process environment (not a file); production build (`npm run build && npm run start`) so the check matches D-059's build-time inlining.
- [x] **Task 3 — page checks (AC 1, 2)**: curl the rendered HTML of Home, `/news`, `/news?category=<rates|energy|set|tech|global>`, a seeded detail, the no-analysis detail, `/trends`, `/news/<unknown id>`; confirm expected content and no error-boundary / "unavailable" state; watch the Next.js server log; console errors via headless Chrome if usable, else "owner to eyeball" with steps.
- [x] **Task 4 — v1 comparison (AC 2)**: run v1 unmodified from `backend/venv` (if it runs without installing anything), same pages, same no-analysis article posted through v1's `/webhooks/news-ingest` (in memory); compare observed states. Any difference → failing parity case in `backend-go` contract tests first, then the fix.
- [x] **Task 5 — docs (AC 3)**: `docs/development.md` → short "Run the frontend against backend-go" section; v1 sections untouched.
- [x] **Task 6 — checks and cleanup**: gofmt, vet, `go test -race -count=1 ./...`, `make test-integration`, golangci-lint 0 issues; stop every server; `docker compose down -v`; no `.env`; `git status --short frontend backend` empty (tracked `next-env.d.ts` / `tsconfig.json` restored if Next rewrites them).

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + independent spot check). 0 decision-needed, 7 patch (all applied), 1 defer, 13 dismissed.

- [x] [Review][Patch] Docs command block did not work as written: `cd frontend` ran from `backend-go/`, and `make run` blocks the shell [docs/development.md] — split into Terminal 1 / Terminal 2 blocks, each from the repo root.
- [x] [Review][Patch] Docs setup gaps: `docker compose up -d` returns before Postgres is ready (now `--wait`); `cp .env.example .env` overwrote an existing `.env` (now `[ -f .env ] ||`); no `npm install`; Go/make/Docker prerequisites not named [docs/development.md]
- [x] [Review][Patch] Fetch-cache delete was in prose only and tied to "before a production build"; the cache survives restarts too — now a step in the Terminal 2 block, and the switching bullet says stop → delete → start [docs/development.md]
- [x] [Review][Patch] `psql` line: no working directory stated, and a re-run failed on the duplicate id — now "from `backend-go/`" and `ON CONFLICT (id) DO UPDATE SET published_at = now()` (verified: two runs, `INSERT 0 1` each) [docs/development.md]
- [x] [Review][Patch] Expected states: "five articles" without saying a sixth appears after the insert (and only after the 60 s cache + reload); two different Trends empty texts not named; demo brief dated with the UTC start date not mentioned; Home and `/trends` are prerendered at build so the backend must run before `npm run build`; `down -v` also removes `ask_test` [docs/development.md]
- [x] [Review][Patch] Story claimed the docs SQL was "run verbatim during the check" — it was a different statement; claim corrected [this story, Completion Notes]
- [x] [Review][Patch] Dev Notes said the seed writes the brief by Bangkok date; `seed.go` uses the UTC date (D-192) — corrected [this story, Dev Notes]
- [x] [Review][Defer] `/news/<unknown id>` answers HTTP 200 (+ `noindex`) with "Article not found." because `notFound()` is streamed from inside Suspense — same with v1, frontend behaviour, frontend unchanged in v2 (D-003) [frontend/src/app/news/[id]/page.tsx] — deferred, pre-existing → DW-55

**Independent spot check (review):** compose DB on 55432, v2 binary with env vars only, `SEED_DEMO_DATA=true`, docs INSERT run verbatim, `fetch-cache` deleted, production build with `NEXT_PUBLIC_API_URL=http://localhost:8000` in the process env, `next start -p 3000`. All 11 pages HTTP 200 with no "unavailable" / error text; Home: ticker, brief (BULLISH, 05 Dec 2026, 4 developments), indices, "No active themes today.", 6 articles with the no-analysis one first ("Analysis in progress"); category filters: rates 1, energy 1, set 2, tech 1, global 1; `news-001` shows the AI summary, sectors, stock impacts, BULLISH, disclaimer; `e2e-no-analysis` shows "Analysis in progress"; `/trends` shows its empty text; `/news/does-not-exist` shows "Article not found." / "Back to News"; v2 log: only 404s for `/news/does-not-exist`; Next log silent after Ready. The dev's CDP evidence (v1 vs v2 `innerText`) diffs clean after normalising clock values. Then the patched docs section was followed step by step from `docker compose down -v` (with `make run` reading the `.env.example` values from the environment instead of a `.env` file).

## Dev Notes

### What the frontend reads (read-only reference)

- `frontend/src/lib/api.ts`: `BASE_URL = process.env.NEXT_PUBLIC_API_URL || "http://localhost:8000"`; `fetchAPI` throws on any non-2xx; `next: { revalidate: 60 }` (cached for 60 s in a production server — restart the frontend between v1 and v2 runs).
- Home (`app/page.tsx`): `/market/snapshot` (TickerBar + MarketOverviewWidget), `/news/`, `/daily-brief/` (DailyBriefServer), `/market/sectors` (SectorHeatmap — `[]` renders **nothing**, `null`/error renders "Sector data unavailable"), `/trends/` (TrendSummary — `[]` renders its empty text, error renders "Trends unavailable").
- News (`app/news/page.tsx`): slug → Thai category (`rates` ดอกเบี้ยโลก, `energy` พลังงาน, `set` หุ้นไทย, `tech` เทคโนโลยี, `global` ตลาดโลก); unknown slug → redirect `/news`.
- Detail (`app/news/[id]/page.tsx`): `/news/{id}`; a message containing `404` → `notFound()` → `not-found.tsx` "Article not found."; any other error is thrown (error boundary). `NewsDetailContent`: `ai_analysis !== null` → AIInsightBox summary; null and < 24 h old → "Analysis in progress"; null and older → "Analysis unavailable for this article.".
- Trends (`app/trends/page.tsx`): `[]` → "No active themes right now. Themes refresh daily."; error → "Market Trends temporarily unavailable".
- Error states to grep for: "unavailable", "temporarily unavailable", Next's error overlay / `__next_error__`, "Application error".

### v2 facts that shape the expected states

- D-198: the demo seed writes no themes, as v1 → Trends empty state in both.
- D-201: sector performance not seeded (v1: empty until pushed) → heatmap renders nothing in both.
- D-194: brief falls back to yesterday only; the seed writes its brief dated with the **UTC** date of the start, as v1 (D-192; between 00:00 and 07:00 Bangkok it is served as yesterday's fallback) → brief card shows. *(Corrected in code review: was "Bangkok date".)*
- D-112: `/market/overview` etc. served only with `SEED_DEMO_DATA=true` (on here) → `/stocks` would match v1; not in this AC's page list.
- v1 has no seeded article without analysis — it gets one through `POST /webhooks/news-ingest` (in memory); v2 has no such webhook yet (D-047 / Epic 3), so the row is inserted with `psql`.

### Guardrails

- No change under `frontend/` or `backend/` (not even config); build output (`frontend/.next/`, `tsconfig.tsbuildinfo`) is git-ignored.
- No `.env` files; env passed on the command line. Compose DB on 55432 only. No external API calls.
- Parity fixes follow the established flow: failing case in `internal/httpapi/contract_test.go` / `contract_integration_test.go` first (D-169/D-173).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 2.7
- `_bmad-output/planning-artifacts/architecture-v2.md` → Frontend (unchanged, D-003), cut-over plan (D-059)
- `_bmad-output/project-context-v2-go.md`; `_bmad-output/project-context.md` (frontend rules, read-only)
- Prior stories v2-2-1 … v2-2-6; `backend-go/README.md` (run), `backend-go/docker-compose.yml`

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- **Setup (2026-12-05, ~13:25–13:40 UTC):** ports 8000/3000 free, v1 not running. `docker compose up -d db` (55432; the owner's 5432 untouched). `go build -o <scratchpad>/ask ./cmd/ask`, run with `env -i … PORT=8000 SEED_DEMO_DATA=true DATABASE_URL=…55432/ask DATABASE_URL_DIRECT=…` (no `.env`). Boot: `migrations applied {applied:5, db_version:5}`, `demo data seeded`, `http server started [::]:8000`.
- **Article without analysis (D-209):** inserted into the dev DB with `psql`:
  `INSERT INTO news_items (id, headline, summary, source, source_url, content, content_hash, category, published_at) VALUES ('e2e-no-analysis', 'E2E check: article without analysis', 'Local test row for Story 2.7', 'Local test', 'https://example.invalid/e2e-no-analysis', 'Local end-to-end check body.', encode(sha256(convert_to('Local end-to-end check body.', 'UTF8')), 'hex'), 'หุ้นไทย', now());`
  `GET /news/e2e-no-analysis` → `"ai_analysis":null,"stock_impacts":[]`. v1 got the same article through `POST /webhooks/news-ingest` (in memory, id `b97bfacf-…`).
- **Frontend:** `NEXT_PUBLIC_API_URL=http://localhost:8000 npm run build` then `next start -p 3000` (production build — D-059). The owner's git-ignored `frontend/.env.local` holds the same value; the process variable takes precedence (verified: the built server chunks contain only `http://localhost:8000`).
- **First run artefact (D-208):** Next's data cache (`.next/cache/fetch-cache`, `revalidate: 60`) survives builds; the first render of Home and `/news?category=set` came from older cached `/news/` responses (no `e2e-no-analysis`), then refreshed in the background. Every later run deleted `fetch-cache` before the build; all results below are from clean builds.
- **Console method (D-208):** `--headless=new --dump-dom --enable-logging` printed no console lines and did not exit, so headless Chrome 153 was started with `--remote-debugging-port=9222` (scratchpad profile) and a Node 20 script (`--experimental-websocket`, scratchpad only) opened each page in a new target, recorded `Runtime.consoleAPICalled` (error/warning/assert), `Runtime.exceptionThrown`, `Log.entryAdded` (error/warning) and responses ≥ 400 for 6 s, then read `document.body.innerText`.
- **Server logs:** Next (`next start`) printed nothing after `Ready` in all runs; v2 logged no WARN/ERROR — the only non-2xx were the expected `404 /news/does-not-exist`.
- **v1 comparison:** v1 run unmodified (`backend/venv/bin/uvicorn app.main:app --port 8000`, `PYTHONDONTWRITEBYTECODE=1`, nothing installed), frontend rebuilt with a cleared fetch cache, same 11 URLs, same script. `document.body.innerText` diffed per page v1 vs v2: **identical on all 11 pages** once clock values are normalised; the raw differences are only seed-relative times (brief `generated_at` 20:01 vs 20:04 BKK; article published times 14:31 vs 14:34; the no-analysis article 20:31 vs 20:25) — each backend seeds relative to its own start.
- **Checks:** `gofmt -l .` empty; `go vet ./...` and `-tags integration` ok; `go test -race -count=1 ./...` ok (9 packages); `make test-integration` ok; `golangci-lint run` and `--build-tags integration` → `0 issues.`
- **Cleanup:** frontend, v1, v2 and headless Chrome stopped (ports 8000/3000/9222 free); `docker compose down -v` (container, network and `ask-pgdata` volume removed); binary and Chrome profile deleted from the scratchpad; no `.env` created; `git status --short frontend backend` empty (`next-env.d.ts`, `tsconfig.json` not rewritten; `.next/` and `tsconfig.tsbuildinfo` are git-ignored build output).

### Completion Notes List

**Pages checked (frontend production build on v2, `SEED_DEMO_DATA=true`):**

| Page | URL | Observed on v2 | Console / errors | Difference from v1 |
|---|---|---|---|---|
| Home | `/` | Ticker bar with indices; AI Daily Brief card (BULLISH, 05 Dec 2026, 4 key developments, disclaimer); market indices widget; sector heatmap hidden (sectors `[]`); Trends widget "No active themes today."; feed of 6 articles (no-analysis one first, card shows "Analysis in progress") | none (see favicon note) | none |
| News — All | `/news` | 6 articles, newest first, category tabs | none | none |
| News — Rates | `/news?category=rates` | news-001 only | none | none |
| News — Energy | `/news?category=energy` | news-002 only | none | none |
| News — SET | `/news?category=set` | e2e-no-analysis + news-003 | none | none |
| News — Tech | `/news?category=tech` | news-004 only | none | none |
| News — Global | `/news?category=global` | news-005 only | none | none |
| Detail with analysis | `/news/news-001` | headline, source, Thai date, AI summary box, affected sectors, stock impacts, BULLISH badge, AI disclaimer | none | none |
| Detail without analysis | `/news/e2e-no-analysis` | headline, source, "Analysis in progress", disclaimer | none | none |
| Trends | `/trends` | "No active themes right now. Themes refresh daily." empty state | none | none (v1 seeds no themes either, D-198) |
| 404 article | `/news/does-not-exist` | "Article not found. ← Back to News" (HTTP 200 with `noindex`: Next streams `notFound()` from inside Suspense — same with v1) | none | none |

No page showed an "unavailable" / error-boundary state; no console error from data shape on any page, against either backend.

- **Only console message seen:** `Failed to load resource … 404 /favicon.ico` on the first page of the fresh browser session — the frontend ships no favicon; Next serves that path, the backend is never asked. Not a data-shape error (D-210), recorded as DW-54.
- **Differences from v1:** none, so no parity case was added (AC 2's "failing parity case before the fix" had nothing to trigger). Not in the AC list but observed: `/stocks` uses `/market/overview`, served because `SEED_DEMO_DATA=true` (D-112); in production it would 404 by the D-112 default.
- **Docs:** `docs/development.md` → new "Run the frontend against backend-go" section between "Run locally" and "Tests" (v1 sections unchanged): compose DB + `make run`, build-time `NEXT_PUBLIC_API_URL`, clearing the fetch cache when switching backends, expected demo states, the `psql` line for a no-analysis article. *(Corrected in code review: the dev check ran the longer statement in the Debug Log, not the docs line; the review re-ran the docs line verbatim, now with `ON CONFLICT (id) DO UPDATE SET published_at = now()` so it can be re-run.)*
- **Decisions:** D-208 (check method), D-209 (no-analysis article via `psql`), D-210 (favicon). DW-54 added. No ⏳ OWNER items. `docs/debugging-guide-go.md` not changed — this story adds no code path; the Epic 2 chapter is Story 2.8. Engineering-journal entry left to the orchestrator.

### File List

- `docs/development.md` (modified — "Run the frontend against backend-go" section)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-208…D-210)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-54)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 2.7 → review)
- `_bmad-output/implementation-artifacts/v2-2-7-local-end-to-end-check-the-unchanged-frontend-on-v2.md` (this story)

No file under `backend-go/`, `backend/` or `frontend/` changed.

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev (autonomous): frontend production build checked against v2 and v1 on 11 pages (curl + headless Chrome over CDP); no difference, no data-shape console error; docs section added; D-208…D-210, DW-54; status review |
| 2026-12-05 | Code review (autonomous): independent spot check passed; 7 doc/story patches applied (docs commands now work as written); DW-55 deferred; status done |
