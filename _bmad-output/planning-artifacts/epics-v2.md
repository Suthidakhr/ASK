---
stepsCompleted: [1, 2, 3, 4]
inputDocuments:
  - '_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md'
  - '_bmad-output/planning-artifacts/architecture-v2.md'
  - '_bmad-output/planning-artifacts/decision-log-v2.md'
  - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/DESIGN.md'
  - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/EXPERIENCE.md'
  - 'docs/api.md'
  - 'backend/app/models/schemas.py'
workflowType: 'epics-and-stories'
mode: 'autonomous (orchestrator on owner behalf; decisions D-078 onward in decision-log-v2.md)'
project_name: 'ASK (Aware Signals & Knowledge) — v2 (Go backend)'
date: '2026-12-05'
supersedes: 'nothing — v1 epics.md is kept unchanged as the historical record of the MVP'
status: 'complete — awaiting implementation-readiness check and the 🚦 owner gate'
revision: 'r1 — 2026-12-06: correct course for D-404 (near-duplicate dedupe), D-406 (mixed-topic feeds) and the owner feed-quality input D-422, see sprint-change-proposal-2026-12-06.md and D-411…D-426: Stories 5.6 and 5.7 added; Stories 5.1, 5.3, 5.4, 5.5, 6.1, 6.4, 6.6, Epic 9 gate and the requirements/coverage tables updated; D-403 and D-410 recorded. r2 — 2026-12-06: adversarial-review triage of the correct course (D-428): webhook keeps URL+hash only, outlet/number/window guards, cross-language limit (FR-N04 partial), rolling daily quota per source, description-only content + max_content_chars, shared text normaliser, in-memory duplicate-URL set'
---

# ASK v2 (Go backend) - Epic Breakdown

## Overview

This document provides the complete epic and story breakdown for ASK v2, decomposing the requirements from the PRD, the UX Design (backend obligations only), and the v2 Architecture (`architecture-v2.md`, r3.2 at planning; r3.3 after the 2026-12-06 correct course) into implementable stories. Readiness-check fixes are logged as D-105…D-112; Stories 2.3 and 6.3 are split into a/b parts (D-110) — references to "2.3" or "6.3" in the coverage tables mean both parts. **Correct course 2026-12-06** (`sprint-change-proposal-2026-12-06.md`, D-411…D-426, review triage D-428): near-duplicate dedupe (D-404) and per-article categories for mixed-topic feeds (D-406) are in v2 scope as new Stories 5.6 and 5.7; the owner's feed-quality input (D-422: diverse, clearly categorised, concise) adds category-accuracy checks (D-423), a rolling daily quota per source (D-424 🔁 D-428) and concise-summary rules in Epic 6 (D-425); no done story was changed or renumbered.

**What v2 is:** a contract-preserving rewrite of the backend. A new Go service in `backend-go/` serves the v1 HTTP contract (`docs/api.md`, verified against `backend/app/models/schemas.py` and the routers) to the **unchanged** Next.js frontend, stores data in PostgreSQL on Neon, and replaces the n8n workflows with in-process worker lanes. v2 adds no product features and removes none.

**How to read this document**

- **WHAT** comes from the PRD; **HOW** comes from the architecture. Decision IDs `[D-0xx]` refer to `decision-log-v2.md`. A decision marked 🔁 is superseded — follow its pointer.
- Every story lists the decisions it implements and the requirements it serves. A dev agent must read those decision rows before starting.
- Epics are ordered by **owner gate**: Epics 1–4 need no owner decision. Epics 5–9 state their gate in the epic header and list the ⏳ OWNER decision IDs they depend on. "Gated" stories can be written and fully tested with fakes before the gate; only the story marked **🚦 GATED** needs the owner's decision to be done.
- **Cross-cutting rules for every story** (from the architecture's Implementation Patterns and Enforcement Guidelines — they are not repeated in each AC):
  - DTO rules: no `omitempty`, non-nil slices (`[]`), pointers for nullable fields, pinned timestamp format, `domain.Date` for date-only fields [D-034, D-046].
  - SQL only in `internal/store/queries/*.sql`, regenerated with `make generate`; `sqlc diff` must be clean.
  - Every write idempotent; follow-up jobs enqueued in the same transaction; lanes notified only by post-commit hooks [D-014, D-037/D-066].
  - Never poll the DB while idle; never touch the DB in `/health`.
  - `context.Context` first; inject `clock.Clock` (no `time.Now()` in business code); log with the standard slog keys.
  - New env vars are added to `internal/config`, `backend-go/.env.example` and the debugging guide's config table in the same story.
  - Any route added or changed outside the frozen frontend contract is documented in the v2 section of `docs/api.md` in the same story.
  - `go vet`, `golangci-lint`, `go test -race ./...` and (from Epic 2) the `integration`-tagged tests pass in CI.
  - No commit or push by agents — the owner reviews and commits each epic.
  - The Go rules file `_bmad-output/project-context-v2-go.md` applies to every story [D-075]; the architecture wins on conflict.
- **Architecture gaps (D-076) — all resolved in architecture r3.1** (mapping D-090 kept for traceability; stories follow the resolution):

  | D-076 gap | Story | Resolution |
  |---|---|---|
  | `/internal/tick` drain (up to `TICK_MAX_SECONDS` 240 s) vs server `WriteTimeout` 30 s | 4.6 | resolved → D-091: synchronous; `SetWriteDeadline(now + TICK_MAX_SECONDS + 15s)` on tick only |
  | Stats/tick JSON field names | 4.6 | resolved → D-098: field names pinned in architecture *Pinned machine response bodies* |
  | Boot-only lease recovery with a 10-min lease age | 4.3 | resolved → D-092: boot resets every `running` job; lease is a safety value only |
  | Result for a job cancelled by shutdown | 4.3 | resolved → D-093: re-queue `run_at = now()`, no attempt, outcome `interrupted` |
  | Client IP behind the host's proxy (per-IP limiter) | 3.1 | resolved → D-094: `TRUSTED_PROXY_HEADER` (`Fly-Client-IP`; Render right-most `X-Forwarded-For`); unset → `RemoteAddr` |
  | JSON bodies for router-level 404/405 | 1.2 (fixtures in 1.5; re-checked by parity in 2.3b) | resolved → D-095: `{"detail":"Not Found"}` / `{"detail":"Method Not Allowed"}`; both in parity tests |
  | Integration-test DB sharing across packages | 2.1 | resolved → D-099: tag `integration`, `go test -tags integration -p 1 ./...`, per-test truncation, no `t.Parallel()` |
  | pgx statement cache through the Neon pooler | 2.1 (re-checked in 8.2) | resolved → D-100: `QueryExecModeExec` on the pooled URL |
  | revive `exported` rule vs "no comments explaining what" | 1.3 | resolved → D-101: pinned `.golangci.yml`, `exported` disabled |
  | Webhook `analysis_at` handling | 3.3 | resolved → D-096: keep the caller's value (v1 parity) |
  | `PROMPT_VERSION` derivation | 6.1 | resolved → D-097: per-prompt hand-set version + hash in `versions.json`, test-enforced |

## Requirements Inventory

### Functional Requirements

From PRD §6 (29 FRs). "v2 scope" states what the Go backend must do; *frontend-only* FRs are unaffected by v2 because the frontend is unchanged [D-003].

FR-N01: Collect financial news from curated trusted sources on a schedule — at least every 30 min during market hours (09:00–18:00 Bangkok), at least every 2 h outside. *v2 scope:* in-process scheduler + ingest job [D-005, D-012].
FR-N02: Store each news item with non-nullable headline, source name, source URL, timezone-aware publication timestamp, category, raw content; attribution survives to the UI. *v2 scope:* NOT NULL columns, non-pointer DTO fields.
FR-N03: Each news item has exactly one primary category of five. *v2 scope:* five Thai contract strings [D-035]; a single-topic source keeps one fixed category [D-057]; a mixed-topic source gets a category per article — feed category tag → keyword rules → the source's default category, deterministic, no Claude call [D-406, D-417, D-418, D-419]; correctness measured against a ≥ 90 % target on real articles [D-423].
*Diversity (owner input D-422):* a rolling 24 h quota of new articles per source (`MAX_NEW_PER_SOURCE_PER_DAY`, per-source `max_per_day`) keeps one outlet from flooding the feed [D-424 🔁 D-428].
FR-N04: Deduplicate by URL and content hash; duplicates from different sources do not appear twice. *v2 scope:* URL → normalised hash [D-049, D-062] on every path; on the RSS path also a headline near-duplicate check against other outlets' articles published within a time window [D-404, D-412–D-415, D-428] — **partial: same-language similar headlines**. Cross-language pairs (an English and a Thai report of the same story) and headlines reworded beyond shared wording are explicit known limits, measured in Story 5.4 (D-416, D-428).
FR-N05: Items older than 7 days (configurable) do not appear in the feed. *v2 scope:* read filter `NEWS_RETENTION_DAYS` + ingest freshness filter [D-043].
FR-N06: Feed shows "Last updated"; staleness warning after 60 min in market hours. *v2 scope:* `last_updated` = newest `published_at` or `null`; display is frontend.
FR-A01: Per item: 2–4 sentence summary, 0–3 sectors (standard labels), 0–5 tickers, sentiment union. *v2 scope:* Claude structured output + N2 validation [D-069, D-071].
FR-A02: Analysis triggered automatically within 5 min of ingest (p90). *v2 scope:* job enqueued in the ingest transaction, event-driven lanes [D-066, D-065].
FR-A03: Without analysis, item still shows with "Analysis pending". *v2 scope:* `ai_analysis: null`; never hide the article.
FR-A04: Non-removable AI disclaimer on every analysis surface. *Frontend-only — unaffected.*
FR-A05: Sentiment typed as the union at every layer. *v2 scope:* Go typed constants, DB CHECK, JSON-schema enum, webhook 422.
FR-A06: Analysis timestamp displayed; staleness after 24 h. *v2 scope:* true server-set `analysis_at`; display frontend.
FR-A07: Analysis always shown with source headline + link. *v2 scope:* analysis only ever embedded in a `NewsItem` with non-null attribution; display frontend.
FR-T01: Scheduled grouping into named themes (name, 2–3 sentence description, 2–8 constituents, overall sentiment). *v2 scope:* `cluster_themes` job [D-039].
FR-T02: Trends view shows active themes ordered by recency of newest constituent. *v2 scope:* `GET /trends/` ordered by server-computed `last_article_at`.
FR-T03: Expand a theme to see constituents with analysis. *v2 scope:* `GET /trends/{id}` with constituents.
FR-T04: Themes older than 48 h with no new constituent archived. *v2 scope:* active filter + 410 [D-039].
FR-D01: One brief per calendar day: overall sentiment, 3–5 developments, opportunities, risks. *v2 scope:* `daily_brief` job keyed by Bangkok date [D-054].
FR-D02: Brief is the home page entry point, always today's. *v2 scope:* `GET /daily-brief/` returns today's (Bangkok); layout is frontend.
FR-D03: Before today's brief exists, yesterday's stays visible with date label and "being prepared". *v2 scope:* `is_fallback: true` fallback.
FR-D04: Brief generated at a fixed configurable daily time (default 07:00 Bangkok). *v2 scope:* `DAILY_BRIEF_AT` schedule.
FR-D05: Brief shows generation timestamp + disclaimer. *v2 scope:* true `generated_at`; disclaimer frontend.
FR-UX01: Primary nav (Home, News, Trends, About). *Frontend-only — unaffected.*
FR-UX02: News filter by five categories; default all, newest first. *v2 scope:* `category` query param + ordering.
FR-UX03: List item fields (headline, source, relative time, category, sentiment badge). *v2 scope:* fields present in DTO; display frontend.
FR-UX04: Sentiment colour mapping enforced at the data layer. *Frontend-only — unaffected;* backend guarantees only union values reach it.
FR-UX05: Detail view fields. *v2 scope:* `GET /news/{id}` returns all fields; display frontend.
FR-UX06: Freshness surfaced; staleness after the ISR window. *Frontend-only (ISR) — backend returns true event times, never "now".*
FR-UX07: Errors never silent; "Data currently unavailable" with timestamp; empty feed explained. *v2 scope:* explicit 404/410 and `null` vs `[]` semantics preserved; rendering frontend.

### NonFunctional Requirements

NFR-P01: Home page LCP < 2.5 s. *v2 scope:* single indexed query per read endpoint; Neon cold start acceptable.
NFR-P02: Feed refreshes via ISR within 60 s. *Frontend-only — unaffected.*
NFR-P03: Analysis pipeline completes within 5 min of ingest at p90. *v2 scope:* lanes + caps; measured in `/internal/stats`; only on an always-on host [D-045].
NFR-R01: Idempotent writers under retry (widened to internal jobs) [D-005, D-014].
NFR-R02: Graceful degradation when AI is delayed or disabled — pending, not error [D-064].
NFR-R03: One failing category/source does not block others — per-source error isolation.
NFR-D01: Source attribution non-null at every layer.
NFR-D02: `isFinite()` guard before display. *Frontend-owned;* backend rejects non-finite numbers on every inbound path.
NFR-D03: All API datetimes timezone-aware UTC. *v2 scope:* pinned UTC format [D-046].
NFR-AI01: Prompt is version-controlled application code [D-015 🔁 D-040; prompts embedded].
NFR-AI02: Sentiment spot check (< 15 % wrong on 20 items) before public launch. *v2 scope:* model + prompt_version stored per analysis; check executed by the owner.
NFR-C01: Disclaimer on every AI surface. *Frontend-only — unaffected.*
NFR-C02: About/Disclaimer page content. *Frontend-only — unaffected.*
NFR-ACC01: WCAG 2.1 AA contrast + non-colour indicator. *Frontend-only — unaffected.*

### Additional Requirements

From `architecture-v2.md` (r3). No starter template: hand-scaffolded Go module [D-007] — this is Epic 1 Story 1.

- AR1 Scaffold `backend-go/` (Go 1.27, pinned module versions, Makefile, `.env.example`, `.golangci.yml`) [D-006, D-007, D-032].
- AR2 Typed env config, fail fast on missing infrastructure vars, secrets redacted [D-028].
- AR3 slog JSON logging with `request_id` / `job_id` / `news_id` and the standard key set; `/internal/stats`; no trace_id/pprof [D-051].
- AR4 stdlib `ServeMux` routing, server timeouts, 1 MiB body cap, CORS as v1, recover middleware, `{"detail":…}` errors [D-008].
- AR5 Structured-output spike decides Path A (JSON-schema output) or Path B (strict tool) once; only that path is built [D-071].
- AR6 v1 fixtures recorded by one method: `scripts/record_v1_fixtures.sh` under freezegun at 2026-06-22T03:00:00Z [D-073]; structural parity tests [D-046].
- AR7 PostgreSQL via pgx v5 + sqlc; goose migrations embedded, run at startup on the direct URL under an advisory lock, `ask migrate` command [D-009, D-010, D-048].
- AR8 Schema per D-044 (cascades, server-computed theme fields, `jobs` lane/outcome/request_id/deferrals, `ai_calls` ledger).
- AR9 `store.WithTx` + `AfterCommit` hooks; enqueue-in-transaction (outbox) [D-014, D-037].
- AR10 Durable job queue: two lanes, worker-pull model, SKIP LOCKED claim, DB-armed timer, zero idle DB calls, boot lease recovery, job-result table, backoff with full jitter, dead-letter, deferral cap [D-066, D-072, D-038 🔁].
- AR11 Typed Bangkok scheduler with catch-up of the most recent missed slot, one job per slot [D-012].
- AR12 Housekeeping job (daily 03:30) with cascade-safe purge [D-044].
- AR13 Two retained webhooks with bearer auth, per-IP rate limit, unregistered when token unset; four webhooks dropped [D-047, D-050].
- AR14 Ingestion: RSS via gofeed (item description only, never `content:encoded`; optional `max_content_chars`), `config/sources.json` with an `outlet`, a fixed category or per-article mode, optional `max_per_day`, `config/category_rules.json` keyword rules, freshness filter, per-run caps and a rolling daily quota per source, normalised content hash, headline near-duplicate check on the RSS path [D-023, D-043, D-049, D-057, D-065, D-406, D-412–D-418, D-427, D-428].
- AR15 Claude via `anthropic-sdk-go/v2`, SDK retries 0, `ai` package pure, prompts embedded with `PROMPT_VERSION`, `max_tokens` per kind, paragraph-boundary truncation, outcome mapping [D-056, D-060, D-069, D-070, D-072].
- AR16 AI disabled (no AI jobs at all) until `CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD`, `ANTHROPIC_API_KEY` set and the model priced; boot backfill when enabled [D-040, D-064].
- AR17 Spend guards: USD daily budget with in-memory reservation (1 char ≈ 1 token), analysis share 0.8, structural concurrency; every call ledgered [D-041 🔁 D-067, D-070].
- AR18 Brief/themes semantics: slot-date keys, preceding-24 h window, skip on no input, stale-slot rule, themes replace the active set [D-039, D-054, D-064].
- AR19 `/ready`, `/internal/tick`, `/internal/stats` operator endpoints; `/health` exactly v1 [D-068].
- AR20 Demo seed only with `SEED_DEMO_DATA=true`; production starts empty [D-025].
- AR21 Market: read stored data + legacy fixtures; `market.Provider` interface stub; no market job [D-052].
- AR22 CI `backend-go` job: vet, golangci-lint v2.15.0, sqlc diff, `go test -race`, integration tests against `postgres:18` [D-029, D-030].
- AR23 Container: multi-stage, distroless static, non-root; one instance only; host per owner gate [D-045]; Neon project [D-022].
- AR24 Neon consumption acceptance: project 7-day usage; > 70 CU-h/month triggers the documented levers [D-053].
- AR25 Cut-over: frontend rebuild + redeploy because `NEXT_PUBLIC_API_URL` is build-time [D-059]; chat widget stays disabled [D-026] — the chat feature is removed from v2 scope [D-403].
- AR26 `docs/debugging-guide-go.md` updated in the last story of every epic [D-031].

### Recorded as outside v2 scope

- AI chat assistant / the n8n chat widget replacement — removed from v2 scope by the owner [D-403]; PRD §5 already lists the AI chat assistant as out of scope.
- Global (non-Thai) stock news and analysis — future scope after v2 [D-410]. Ingestion design stays source- and language-agnostic where that costs nothing (rune-based headline similarity, Thai and English keyword rules).
- "Engaging presentation" of the feed (owner input D-422) — a frontend/UX preference for work after cut-over; v2 keeps the frontend unchanged [D-426 ⏳ OWNER]. v2's part is content quality: fewer duplicates (5.6), accurate categories (5.7, 5.4), source diversity (5.1, 5.2, 5.4), concise summaries (6.1, 6.4, 6.6).

### UX Design Requirements

The frontend is unchanged in v2, so visual/interaction UX-DRs (tokens, components, accessibility, motion) are **out of scope** for this plan. Only the UX rules that oblige the backend are listed:

UX-DR1: `null` (absent / not available) and `[]` (genuinely empty) must be preserved exactly in every response, because the frontend renders different states for them (EXPERIENCE "Error / Unavailable" vs "Empty State").
UX-DR2: An archived theme returns HTTP 410 `{"detail":"Theme archived"}`; an unknown one 404 `{"detail":"Theme not found"}` (Theme Detail states).
UX-DR3: Timestamps are true event times (`published_at`, `analysis_at`, `last_updated`, `generated_at`, `snapshot_at`, `updated_at`) — the frontend computes the 60-min feed and 24-h analysis staleness from them.
UX-DR4: An article without analysis is returned with `ai_analysis: null` (→ "Analysis in progress"), never omitted and never an error.
UX-DR5: Missing article → 404 `{"detail":"News not found"}` (→ "Article not found" page, never a framework error).
UX-DR6: Brief before today's generation → yesterday's brief with `is_fallback: true` (→ "Today's brief is being prepared"); no brief at all → 404.
UX-DR7: The UX "Analysis unavailable (permanent error)" state has **no field in the v1 contract**; a refused/dead analysis therefore looks "pending". Recorded as a gap, not implemented (contract change = owner/PM decision).

### FR Coverage Map

| Requirement | Epic(s) → story | Notes |
|---|---|---|
| FR-N01 | E4 (4.4 scheduler) · E5 (5.3 ingest schedule) · E8 (8.3 always-on host) | Conditional: not guaranteed on the Render fallback [D-045] |
| FR-N02 | E2 (2.3 schema/DTO) · E3 (3.2 webhook validation) · E5 (5.1 RSS mapping) | |
| FR-N03 | E2 (2.3 CHECK, categories) · E5 (5.1 category per source, 5.7 per-article category for mixed-topic sources) | D-057 🔁 D-406 |
| FR-N04 | E3 (3.2 URL → normalised hash) · E5 (5.3 same path, 5.6 headline near-duplicate on the RSS path, 5.4 measured on real sources) | **Partial: same-language similar headlines** [D-404, D-428]; cross-language and heavy rewording are known limits measured in 5.4 (D-416) |
| FR-N05 | E2 (2.3 read window) · E5 (5.2 freshness filter) | |
| FR-N06 | E2 (2.3 `last_updated`) | Display frontend |
| FR-A01 | E6 (6.1 prompt/schema, 6.2 client, 6.4 validation) | Ticker list ⏳ D-058 |
| FR-A02 | E4 (4.1–4.3 queue) · E6 (6.5 enqueue on ingest, SLO metric) · E8 (8.3 host) | Conditional on always-on host + AI enabled |
| FR-A03 | E2 (2.3 `ai_analysis: null`) · E6 (6.5 AI-disabled path) | |
| FR-A04 | — | Frontend-only, unaffected |
| FR-A05 | E2 (2.2 typed unions, 2.3 CHECK) · E3 (3.3 webhook 422) · E6 (6.1 schema enum, 6.4) | |
| FR-A06 | E2 (2.3 field) · E6 (6.4 server-set `analysis_at`) | |
| FR-A07 | E2 (2.3 analysis only inside `NewsItem`) | Display frontend |
| FR-T01 | E7 (7.2) | |
| FR-T02 | E2 (2.5 ordering) · E7 (7.2 server `last_article_at`) | |
| FR-T03 | E2 (2.5 `/trends/{id}`) | |
| FR-T04 | E2 (2.5 active filter + 410) · E7 (7.2 supersede) · E4 (4.5 purge) | |
| FR-D01 | E7 (7.1) | |
| FR-D02 | E2 (2.4 today, Bangkok) | Layout frontend |
| FR-D03 | E2 (2.4 fallback) | Weekend/holiday rule ⏳ D-054 |
| FR-D04 | E4 (4.4 `DailyAt`) · E7 (7.1 `DAILY_BRIEF_AT`) | |
| FR-D05 | E2 (2.4 `generated_at`) · E7 (7.1 server-set) | Disclaimer frontend |
| FR-UX01 | — | Frontend-only, unaffected |
| FR-UX02 | E2 (2.3 category filter + order) | |
| FR-UX03 | E2 (2.3 fields) | Display frontend |
| FR-UX04 | E2 (2.2 unions) | Mapping frontend-only |
| FR-UX05 | E2 (2.3 detail) | |
| FR-UX06 | E2 (2.3–2.6 true timestamps) | ISR frontend-only |
| FR-UX07 | E2 (2.3–2.6 404/410, `null` vs `[]`) | Rendering frontend |
| NFR-P01 | E2 (single indexed queries) · E8 (8.4 cold-start check) | |
| NFR-P02 | — | Frontend-only (ISR) |
| NFR-P03 | E4 · E6 (6.5 metric) · E8 (8.3, 8.4) | Conditional as FR-A02 |
| NFR-R01 | E3 (3.2, 3.3) · E4 (4.1 job keys) · E5 · E6 · E7 | |
| NFR-R02 | E2 (2.3) · E6 (6.3, 6.5) | |
| NFR-R03 | E5 (5.3 per-source isolation) | |
| NFR-D01 | E2 (2.3) · E3 (3.2) · E5 (5.1) | |
| NFR-D02 | E2 (2.6 finite check on stored/seed numbers) | Display guard frontend |
| NFR-D03 | E2 (2.2 pinned timestamp) | |
| NFR-AI01 | E6 (6.1) · E7 (7.1, 7.2) | |
| NFR-AI02 | E6 (6.4 model + prompt_version stored; 6.6 spot check) · E9 (9.1) | Executed by the owner |
| NFR-C01, NFR-C02, NFR-ACC01 | — | Frontend-only, unaffected |
| UX-DR1–6 | E2 (2.3–2.6) | |
| UX-DR7 | — | Gap: no contract field (see report) |

## Epic List

| # | Epic | Stories | Owner gate | Depends on |
|---|---|---|---|---|
| 1 | Go service foundation | 6 | none | — |
| 2 | Frontend reads every page from v2 (Postgres read API with parity) | 9 (2.3a/2.3b) | none | 1 |
| 3 | Secured manual backfill webhooks | 4 | none (secrets only for deployment) | 1, 2 |
| 4 | Durable job queue, scheduler and operator endpoints | 8 | none | 1, 2, 3 (4.6 reuses the machine-route chain from 3.1) |
| 5 | Scheduled news ingestion from RSS | 7 | **partial:** story 5.4 needs D-023 | 1–4 |
| 6 | AI impact analysis with cost controls | 8 (6.3a/6.3b) | **story 6.6 needs D-040, D-041/D-067 + API key (D-047)**; built and tested with a fake Claude before that | 1–5 (5.4 not required) |
| 7 | Daily brief and market themes | 4 | **story 7.3 needs D-040, D-041/D-067**; D-054 default applies | 1–6 |
| 8 | Free-tier production deployment | 5 | **D-045 (host + billing), D-022 (Neon sign-up), D-047 (secrets)** | 1–7 |
| 9 | Cut-over to v2 | 4 | **new cut-over go/no-go (D-089)** + all gates above | 1–8 |

### Epic 1: Go service foundation
The owner can run a Go service locally that answers `/` and `/health` exactly like v1, read its structured logs, debug it with Delve, see CI check it, and knows which structured-output path the AI epics will use. v1 contract fixtures are recorded.
**Covers:** AR1–AR6, AR22 (partial), AR26 · NFR-D03 groundwork.

### Epic 2: Frontend reads every page from v2
The unchanged Next.js frontend, pointed at a local v2 with demo seed data, renders Home, News, News detail, Trends and the market widgets, and every frontend route is proven structurally identical to v1 by parity tests.
**Covers:** FR-N02, N03, N05, N06, A03, A05, A06, A07, T02, T03, T04, D02, D03, D05, UX02, UX03, UX05, UX06, UX07 · NFR-P01, R02, D01, D02, D03 · UX-DR1–6 · AR7, AR8 (content tables), AR9, AR19 (`/ready`), AR20, AR21.

### Epic 3: Secured manual backfill webhooks
The owner can push an article or a hand-written analysis into v2 through the two retained webhooks, safely retried and protected by a token and rate limit; the frontend shows the result.
**Covers:** FR-N02, N04 (partial), A05 · NFR-R01, D01 · AR13.

### Epic 4: Durable job queue, scheduler and operator endpoints
Scheduled background work runs reliably: jobs survive restarts, retry with backoff, dead-letter visibly, never run twice per slot, and make zero DB calls while idle. The owner can trigger and inspect the pipeline with `/internal/tick` and `/internal/stats`; old data is purged daily.
**Covers:** FR-N01 (mechanism), A02 (mechanism), D04 (mechanism), T04 (purge) · NFR-R01, P03 (mechanism) · AR10, AR11, AR12, AR19.

### Epic 5: Scheduled news ingestion from RSS
New articles arrive on the FR-N01 cadence from configured feeds, de-duplicated (including same-language near-duplicates from different outlets), fresh-filtered, capped per run and per source per day, and categorised by source or, for mixed-topic sources, per article; one broken feed never blocks the others. **Gate:** production source list (story 5.4).
**Covers:** FR-N01, N02, N03, N04 (same-language near-duplicates), N05 · NFR-R03, D01 · AR14.

### Epic 6: AI impact analysis with cost controls
Every new article gets a Claude analysis within 5 min (p90) once the owner enables AI, with a hard USD daily budget, a ledger of every call and articles staying visible as "pending" whenever AI is disabled, delayed or out of budget. **Gate:** live enablement (story 6.6).
**Covers:** FR-A01, A02, A03, A05, A06 · NFR-P03, R02, AI01, AI02 · AR5 (applied), AR15–AR17.

### Epic 7: Daily brief and market themes
A daily brief and a fresh set of market themes are generated each morning at the configured Bangkok time from the preceding day's analysed news, within the reserved budget share. **Gate:** live run (story 7.3).
**Covers:** FR-D01, D04, D05, T01, T02, T04 · NFR-AI01, R01 · AR18.

### Epic 8: Free-tier production deployment
v2 runs in production on the owner-approved free host with Neon, secrets in the host's store, health checks on `/ready`, and a measured Neon/Claude cost after the first week. **Gate:** D-045, D-022, D-047.
**Covers:** FR-N01, A02 (conditions) · NFR-P01, P03 · AR23, AR24.

### Epic 9: Cut-over to v2
Real users see v2 data: production parity verified, the sentiment spot check passed, the frontend rebuilt against v2, and a documented rollback. v1 stays in the repository as history. **Gate:** cut-over go/no-go (D-089).
**Covers:** NFR-AI02 · AR25.

---

## Epic 1: Go service foundation

The owner can run a Go service locally that answers `/` and `/health` exactly like v1, read its structured logs, debug it with Delve, see CI check it, and knows which structured-output path the AI epics will use. v1 contract fixtures are recorded for Epic 2.

**Owner gate:** none. (Story 1.4's optional live confirmation call uses the owner's API key and is run by the owner — see D-080.)

### Story 1.1: Scaffold the backend-go module with typed configuration and clock

As the owner (a Java engineer new to Go),
I want a hand-scaffolded `backend-go/` module with typed configuration and an injectable clock,
So that every later story builds on a layout I can read end to end, with no framework magic.

**Implements:** D-006, D-007, D-028, D-032, D-079 · **Requirements:** AR1, AR2

**Acceptance Criteria:**

**Given** the repository root
**When** the story is complete
**Then** `backend-go/` exists with `go.mod` declaring module `github.com/Suthidakhr/ASK/backend-go` and `go 1.27`, and the dependencies from the architecture's "Initialization commands" pinned to the listed versions (pgx v5.13.0, goose v3.30.2, anthropic-sdk-go/v2 v2.18.0, gofeed v1.5.0, rs/cors v1.11.1, x/time v0.16.0, x/net v0.63.0, go-cmp v0.7.0) — modules not yet imported may be added by the story that first imports them, at the same version
**And** v1 `backend/` and `frontend/` are untouched.

**Given** the module
**When** `make run`, `make test` and `make lint` are invoked
**Then** they run `go run ./cmd/ask` (sourcing `.env` if present), `go test -race ./...` and `golangci-lint run` respectively
**And** `cmd/ask/main.go` contains wiring only (load config → build logger → start components), no business logic.

**Given** `internal/config`
**When** `config.Load()` reads the environment
**Then** it returns a typed `Config` struct with `PORT` (default `8000`), `LOG_LEVEL` (default `info`), `ALLOWED_ORIGINS` (comma list, default `http://localhost:3000`), and the `Config` value's `String()`/`LogValue()` redacts every field whose name contains `TOKEN`, `KEY`, `PASSWORD` or `URL`
**And** an invalid value (e.g. `PORT=abc`) makes the process exit with a one-line message naming the variable
**And** `config_test.go` covers defaults, invalid values and redaction (table-driven tests).

**Given** `internal/clock`
**When** business code needs the time
**Then** it uses the `Clock` interface (`Now() time.Time`) with a `System` and a `Fixed` implementation, and `clock.Bangkok` is the `Asia/Bangkok` location loaded with `time/tzdata` embedded
**And** a unit test proves `Bangkok` resolves even when the OS has no zoneinfo (uses the embedded database).

**Given** `backend-go/.env.example` and `backend-go/README.md`
**When** a new developer reads them
**Then** every variable introduced so far is documented with its default, and the README explains `make run`/`make test`/`make lint` and links to `docs/debugging-guide-go.md`.

### Story 1.2: HTTP server skeleton with structured logging, `/` and `/health`

As the owner,
I want the service to answer `GET /` and `GET /health` exactly like v1 with one JSON log line per request,
So that I can run v2 next to v1 and trace any request by its `request_id`.

**Implements:** D-008, D-051, D-068 · **Requirements:** AR3, AR4, AR19 (partial)

**Acceptance Criteria:**

**Given** `internal/logx`
**When** the service starts
**Then** it logs JSON to stdout via `log/slog` at `LOG_LEVEL`, the logger is injected (no package-level logger), and helpers `logx.With(ctx, attrs…)` / `logx.From(ctx)` carry attributes in `ctx`
**And** the standard key names from the architecture's Logging section are defined as constants in one place.

**Given** a request with no `X-Request-ID` header
**When** it is served
**Then** a new request id is generated, echoed in the `X-Request-ID` response header, attached to every log line of that request, and one INFO access line is written with `request_id`, `method`, `path`, `status`, `duration_ms`
**And** a valid incoming `X-Request-ID` (≤ 64 chars, `[A-Za-z0-9._-]`) is reused; an invalid one is replaced.

**Given** the server
**When** `GET /` is called
**Then** the response is 200 `{"service":"ASK API","version":"2.0.0","status":"ok"}`
**And** `GET /health` returns 200 with exactly `{"status":"healthy"}` and performs no I/O.

**Given** the router (D-095)
**When** an unknown path is requested, or a known path with a wrong method
**Then** the response is 404 `{"detail":"Not Found"}` from a catch-all `/` handler (the root route is registered as `GET /{$}` so it does not swallow unknown paths), or 405 `{"detail":"Method Not Allowed"}` from a thin wrapper around the mux that replaces ServeMux's plain-text body and keeps the `Allow` header; both with `Content-Type: application/json`
**And** `httptest` tests assert the exact bodies, status codes and the `Allow` header (e.g. `POST /health`, `GET /no-such-path`).

**Given** a handler that panics
**When** the request is served
**Then** the recover middleware returns 500 `{"detail":"Internal Server Error"}`, logs ERROR with `request_id` and the stack, and the server keeps running.

**Given** the server configuration
**When** it is constructed
**Then** `ReadHeaderTimeout` 5 s, `ReadTimeout` 15 s, `WriteTimeout` 30 s, `IdleTimeout` 60 s are set, POST bodies are wrapped in `http.MaxBytesReader` (1 MiB), and CORS replicates v1 (origins from `ALLOWED_ORIGINS`, credentials allowed, all methods and headers) via `rs/cors`
**And** responses are written only through `writeJSON(w, status, v)` / `writeError(w, status, detail)` in `internal/httpapi/respond.go`.

**Given** a running process
**When** it receives SIGTERM or SIGINT
**Then** it stops accepting connections, waits up to 20 s for in-flight requests, logs a shutdown line and exits 0.

**Given** the test suite
**When** `go test -race ./...` runs
**Then** `httptest`-based tests cover `/`, `/health` (exact body), router 404/405 JSON bodies, request-id generation/propagation/validation, panic recovery, and a CORS preflight from an allowed and a disallowed origin.

### Story 1.3: Continuous integration job for backend-go

As the owner,
I want CI to vet, lint and test `backend-go/` on every push and pull request,
So that the architecture's patterns are enforced automatically before I review a story.

**Implements:** D-029, D-030 · **Requirements:** AR22 (partial)

**Acceptance Criteria:**

**Given** `.github/workflows/ci.yml`
**When** the story is complete
**Then** a `backend-go` job exists alongside the unchanged v1 jobs, using Go 1.27 with module caching, working directory `backend-go`
**And** it runs `gofmt -l` (fails if any file is listed), `go vet ./...`, `golangci-lint` v2.15.0 and `go test -race ./...`.

**Given** `backend-go/.golangci.yml`
**When** the linter runs
**Then** its content is the architecture's pinned `.golangci.yml` (D-101): govet, staticcheck, errcheck, ineffassign, unused, gosec, revive (rule `exported` disabled), errorlint, contextcheck, bodyclose, sqlclosecheck, formatter gofmt; `golangci-lint config verify` passes
**And** the current code passes with no `//nolint` directives.

**Given** a deliberately unformatted file or a failing test on a branch
**When** CI runs
**Then** the `backend-go` job fails (verified once by the dev agent locally with `act` or by reasoning documented in the story file; no push is made by the agent).

### Story 1.4: Structured-output spike — choose Path A or Path B once

As the owner who pays for Claude,
I want the structured-output mechanism of the Go SDK checked before any AI code is written,
So that only one code path is built and tested (D-071).

**Implements:** D-071, D-055 🔁 (outcome mapping context), D-080 · **Requirements:** AR5, FR-A01 (groundwork)

**Acceptance Criteria:**

**Given** `anthropic-sdk-go/v2` v2.18.0 in the module cache
**When** the dev agent inspects `MessageNewParams` and related types
**Then** the story file records whether a JSON-schema structured-output parameter (`output_config.format` or the SDK's equivalent field) exists, with the exact Go type names and the SDK source file/line inspected
**And** it records the SDK's minimum Go version from its `go.mod` (an unverified fact in the architecture).

**Given** the inspection result
**When** a throwaway test (`backend-go/internal/ai/spike_test.go`, build tag `spike`) sends a request built with the candidate path to an `httptest` server
**Then** the test asserts the serialized request body contains the JSON schema in the expected position (Path A) or a single tool with `strict: true` and `tool_choice: {"type":"auto"}` (Path B)
**And** no network call to Anthropic is made by the default test run (the `spike` tag is excluded from `make test` and CI).

**Given** the owner chooses to run the live confirmation
**When** the owner runs `ANTHROPIC_API_KEY=… SPIKE_MODEL=… go test -tags spike -run TestSpikeLive ./internal/ai` (documented in the story file and in the debugging guide)
**Then** one real call with a tiny input is made and the parsed structured result is printed; without both env vars the test is skipped
**And** the dev agent never runs it with a real key itself.

**Given** the outcome
**When** the story is complete
**Then** a decision-log row is appended (next free D-ID) stating "Structured output: Path A|B", the evidence, and whether the live call was run (if not, status `⏳ OWNER: confirm with live call`)
**And** the `spike` test file is kept (tagged) as executable documentation; no production `ai` code is written in this story.

### Story 1.5: Record v1 contract fixtures under a frozen clock

As the owner,
I want every v1 frontend-facing response recorded once under a frozen clock,
So that Epic 2's parity tests compare v2 against real v1 behaviour, not against my reading of the docs.

**Implements:** D-046 🔁 D-073, D-062, D-081 · **Requirements:** AR6, UX-DR1–6

**Acceptance Criteria:**

**Given** `backend-go/scripts/record_v1_fixtures.sh`
**When** it is run (`make fixtures`)
**Then** it creates a throwaway virtualenv outside the repo tree (or under a git-ignored path) with **Python 3.13** (`python3.13` explicitly — the machine's default `python3` is 3.14, which cannot install v1's pinned `pydantic==2.9.2`; the script fails fast with a clear message if `python3.13` is missing), installs v1 `backend/requirements.txt` plus `freezegun`, starts the **unmodified** v1 FastAPI app with "now" frozen at `2026-06-22T03:00:00Z` for the whole process, and saves each response (status, headers of interest, body) as JSON under `backend-go/testdata/contract/<case>.json`
**And** the installed `freezegun` version is written into a `testdata/contract/README.md` (the architecture lists it as unverified).

**Given** v1 seeds news, the daily brief and the market snapshot but not themes or sector performance
**When** the script records the trends and sector cases
**Then** it first pushes data through v1's own `POST /webhooks/themes` (one active theme with ≥ 2 seed constituents and one theme whose `last_article_at` is > 48 h before the frozen instant) and `POST /webhooks/sector-performance`, stores those request payloads next to the fixtures, then records the GET responses
**And** v1 source files are not modified.

**Given** all 5 v1 seed news items already have analyses
**When** the script prepares the pending-analysis case
**Then** it first creates one article through v1's own `POST /webhooks/news-ingest` (`published_at` inside the 7-day window before the frozen instant), stores the request payload next to the fixtures, and records `GET /news/<returned id>` — the id is a UUID and is compared by format (D-073)
**And** for the ai-analysis case it records `POST /webhooks/ai-analysis` (attached) for that article followed by `GET /news/<id>`, so Story 3.3 has an "attached then read" fixture.

**Given** the case list
**When** the script completes
**Then** fixtures exist for at least: `GET /`, `/health`, `/news/` (default), `/news/?category=<each of the 5>`, `/news/?limit=1`, `/news/?limit=0`, `/news/?limit=51`, `/news/?limit=abc`, `/news/?category=` (empty), `/news/?category=invalid`, `/news/categories`, `/news/news-001` (with analysis), the pending-analysis item created above, `/news/does-not-exist`, `/news` (no slash → 307), `/daily-brief/`, `/daily-brief` (307), `/trends` (307), `/trends/`, `/trends/<active>`, `/trends/<archived>` (410), `/trends/unknown` (404), `/market/snapshot`, `/market/sectors`, `/market/overview`, `/market/ticker`, `/market/indices`, `POST /webhooks/news-ingest` (created, duplicate by URL, duplicate by content, 422 missing field, 422 bad URL), `POST /webhooks/ai-analysis` (attached, updated, 404, 422 bad sentiment), the attached-then-`GET /news/<id>` pair, an unknown path (`GET /no-such-path` → 404 `{"detail":"Not Found"}`) and a wrong method (`POST /health` → 405 `{"detail":"Method Not Allowed"}`)
**And** the observed behaviour of the empty-`category` and non-integer-`limit` cases is written into the fixtures README, resolving the open point in D-062.

**Given** the fixture files
**When** the story is reviewed
**Then** they are committed-ready (no secrets, no absolute local paths) and the script is idempotent (re-running overwrites with identical content).

### Story 1.6: Debugging guide skeleton and Epic 1 chapter

As the owner who must debug alone,
I want `docs/debugging-guide-go.md` started with the basics of running, logging and debugging Go,
So that from day one I can trace what the service does without help.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** `docs/debugging-guide-go.md` does not exist
**When** the story is complete
**Then** it exists with these sections: (1) How to run (`make run`, env vars table, `.env`), (2) Reading logs (slog JSON fields, filtering with `jq` by `request_id` / `job_id` / `news_id`), (3) Delve (`dlv debug ./cmd/ask`, breakpoints, `print`, `goroutines`, `stack`; VS Code launch configs), (4) Running one test (`go test ./internal/x -run TestName -v`, `-count=1`, `-race`, `dlv test ./internal/service -- -test.run TestIngest`), (5) Reading a Go stack trace and a panic (goroutine header, file:line, `created by`), (6) Go-vs-Java gotchas (errors as values vs exceptions, nil interface vs nil pointer, `defer` order, goroutine leaks and `ctx`, loop-variable semantics since Go 1.22, `go test -race`), (7) one chapter per epic
**And** every Java comparison is one or two sentences (e.g. `ServeMux` pattern ≈ `@GetMapping`, middleware ≈ servlet `Filter`).

**Given** `backend-go/.vscode/launch.json`
**When** the owner opens the folder in VS Code
**Then** there are configs "Run server" (loads `.env`) and "Debug current test".

**Given** the Epic 1 chapter
**When** the owner reads it
**Then** it explains: how a request flows through middleware (request id → logging → recover → CORS → handler), the exact log lines `/` and `/health` emit, how to provoke and read a recovered panic, how config errors look at boot, how to run the spike test (Story 1.4) and the fixture recorder (Story 1.5), and common failures (port 8000 in use, missing tzdata — explain why it cannot happen with the embed, freezegun install failure) with how to diagnose each.

---

## Epic 2: Frontend reads every page from v2

The unchanged Next.js frontend, pointed at a local v2 with demo seed data, renders every page, and every frontend route is proven structurally identical to v1 by parity tests.

**Owner gate:** none (local Postgres in Docker; Neon is Epic 8).

### Story 2.1: PostgreSQL store foundation, migrations runner and `/ready`

As the owner,
I want v2 to connect to PostgreSQL, run embedded migrations safely at startup and report readiness,
So that data survives restarts (v1 was in-memory) and the host can health-check the database separately from liveness.

**Implements:** D-009, D-010, D-022 (pool limits), D-048, D-068 · **Requirements:** AR7, AR9, AR19 (partial), AR22 (partial)

**Acceptance Criteria:**

**Given** `backend-go/docker-compose.yml`
**When** `docker compose up -d db` runs
**Then** a `postgres:18` container is available with a dev database and a separate test database, and `make test-integration` runs `go test -race -tags integration -p 1 ./...` with `TEST_DATABASE_URL`; each integration test truncates its tables first and does not call `t.Parallel()` (D-099); the app pool uses `QueryExecModeExec` (D-100).

**Given** config
**When** the service starts
**Then** `DATABASE_URL` (pooled) and `DATABASE_URL_DIRECT` (unpooled) are required infrastructure vars (missing → exit with a clear message), `MIGRATE_ON_START` defaults to `true`, and the `pgxpool` uses `MaxConns=4`, `MinConns=0`, `MaxConnIdleTime=1m` and a 10 s connect timeout.

**Given** `internal/store/migrate.go`
**When** migrations run (at startup or via `ask migrate up|status`)
**Then** goose applies the SQL files embedded from `internal/store/migrations/` over `DATABASE_URL_DIRECT` while holding a Postgres session advisory lock, and the app pool is opened only afterwards on `DATABASE_URL`
**And** an integration test runs `up` twice (second run is a no-op) and runs two concurrent `up` calls without error.

**Given** `store.WithTx(ctx, func(tx store.Tx) error)`
**When** the function returns nil
**Then** the transaction commits and every hook registered with `tx.AfterCommit(func())` runs once, after `COMMIT`, in registration order
**And** when the function returns an error or panics, the transaction rolls back and no hook runs (`tx_test.go`, integration tag).

**Given** `sqlc.yaml` (engine postgresql, `sql_package: pgx/v5`, output `internal/store/sqlc/`)
**When** `make generate` runs
**Then** code is generated, and CI runs `sqlc diff` (fails if generated code is stale).

**Given** `GET /ready`
**When** the database answers `SELECT 1` within 3 s
**Then** the response is 200 `{"status":"ready","ai":"disabled"}` (AI is always disabled until Epic 6 computes the flag)
**And** otherwise 503 `{"status":"unavailable"}` with a WARN log
**And** a test proves `/health` still returns 200 when the pool is closed (it never touches the DB).

**Given** CI
**When** the story is complete
**Then** the `backend-go` job also runs `sqlc diff` and the integration tests against a `postgres:18` service container.

### Story 2.2: Domain types, pinned timestamp format and the structural parity harness

As the owner,
I want the contract types, unions and the parity comparator in place before any endpoint,
So that "nil slice → null", wrong timestamp formats and unknown sentiments are caught by tests, not by users.

**Implements:** D-034, D-035, D-036, D-046 🔁 D-073, D-062 · **Requirements:** FR-A05, FR-UX04 (backend side), NFR-D03, UX-DR1

**Acceptance Criteria:**

**Given** `internal/domain/catalog.go`
**When** it is used
**Then** it defines `Category` with exactly the five Thai strings from v1 `schemas.py` (`ดอกเบี้ยโลก`, `พลังงาน`, `หุ้นไทย`, `เทคโนโลยี`, `ตลาดโลก`), `Sentiment` (`bullish`/`bearish`/`neutral`), `Direction` (`positive`/`negative`/`neutral`), the sector list verbatim from v1 `backend/app/ai/prompts.py`, and an empty ticker reference list (OQ-2), each union with `Valid()`; `catalog_test.go` asserts the exact values.

**Given** `domain.Timestamp` and `domain.Date`
**When** they are JSON-encoded
**Then** `Timestamp` always encodes UTC with layout `2006-01-02T15:04:05.000000Z` and `Date` encodes `"YYYY-MM-DD"`
**And** a unit test asserts the exact string for a known non-UTC input instant (e.g. 2026-06-22T10:00:00.5+07:00 → `"2026-06-22T03:00:00.500000Z"`), and decoding rejects timezone-naive input.

**Given** `internal/domain/types.go`
**When** it is reviewed
**Then** it defines `NewsItem`, `AIAnalysis`, `StockImpact`, `DailyBrief`, `Theme`, sentinel errors `ErrNotFound`, `ErrArchived`, `ErrConflict` and `ValidationError{Fields}`.

**Given** `internal/httpapi/dto.go` and `respond.go`
**When** a DTO is encoded
**Then** DTOs mirror the v1 Pydantic models field by field (same names and order, every field tagged, no `omitempty`), a `nonNil` helper guarantees `[]`, and `writeValidationError` produces `{"detail":[{"loc":[…],"msg":"…","type":"…"}]}` with `loc` starting `"query"` or `"body"`
**And** a test encodes a DTO with nil slices and asserts `[]` in the output.

**Given** `internal/httpapi/contract_test.go` helpers
**When** a v2 response is compared with a recorded fixture
**Then** the comparator applies rules (a)–(g) of the architecture's Parity testing section (identical key sets, identical JSON types incl. `null` vs `[]`, timestamps as instants, seed ids exact and generated ids by UUIDv4 format, list order, status + `detail` exact, 422 compared on `loc` only)
**And** self-tests prove the comparator fails on a missing key, on `null` vs `[]`, on a different instant, and passes on the same instant in different string formats.

### Story 2.3a: News list endpoint on PostgreSQL with demo seed

As a retail investor using the unchanged frontend,
I want the news feed, category filter and article detail served from v2,
So that I can browse news exactly as before, with articles still visible while analysis is pending.

**Implements:** D-025, D-033 🔁 D-044, D-061, D-062, D-034 · **Requirements:** FR-N02, N03, N05, N06, A03, A05, A06, A07, UX02, UX03, UX05, UX06, UX07 · NFR-D01, R02, P01 · UX-DR1, UX-DR3, UX-DR4, UX-DR5

**Acceptance Criteria:**

**Given** migrations `00001_create_news_items.sql` and `00002_create_ai_analyses.sql`
**When** they are applied
**Then** the tables, columns, constraints and indexes are exactly those of the architecture's schema table for `news_items` and `ai_analyses` (incl. `analysis_tracked bool NOT NULL default false` (D-108), `UNIQUE(source_url)`, `UNIQUE(content_hash)`, `CHECK (source_url ~ '^https?://')`, category CHECK, `ON DELETE CASCADE`, sentiment and cardinality CHECKs, the `source`/`model`/`prompt_version` CHECK, `input_truncated`, `input_original_chars`) with the naming conventions `idx_`/`uq_`/`ck_`
**And** each migration has a working goose Down.

**Given** `SEED_DEMO_DATA=true`
**When** the service starts
**Then** `store/seed.go` idempotently inserts the v1 `mock_data.py` news items (ids `news-001`…, same content, analyses and `stock_impacts`) and seeding is skipped entirely when the variable is false (default)
**And** an integration test runs the seed twice without duplicates.

**Given** `GET /news/` with optional `category` and `limit`
**When** it is called
**Then** it returns `{"items":[…],"last_updated":…}` with items where `published_at >= now − NEWS_RETENTION_DAYS` (default 7, from `clock`), newest first, at most `limit` (default 20), filtered by category if given; `last_updated` is the first item's `published_at` or `null` when empty
**And** `category` not in the five values, `limit` outside 1–50, empty `category` and non-integer `limit` produce 422 matching the recorded fixtures (`loc` `["query","category"]` / `["query","limit"]`)
**And** the list is one indexed SQL query (no per-item query).

**Given** a news item without an `ai_analyses` row
**When** it is returned in a list or detail
**Then** `ai_analysis` is `null`, `stock_impacts` is `[]` (never `null`), `featured` is a boolean, and `source`/`source_url` are non-null strings.

**Given** the parity harness and the Epic 1 fixtures
**When** `contract_test.go` runs with `clock.Fixed(2026-06-22T03:00:00Z)` against the seeded test DB
**Then** every recorded `GET /news/` list case passes structurally, including all 422 cases.

### Story 2.3b: News detail, categories and slash redirect

As a retail investor using the unchanged frontend,
I want article detail and the category list served from v2, and the slash-less URL to redirect like v1,
So that every news page and link behaves exactly as before.

**Implements:** D-061, D-062, D-073, D-095 · **Requirements:** FR-N03, A03, A06, A07, UX03, UX05, UX07 · UX-DR1, UX-DR4

**Acceptance Criteria:**

**Given** `GET /news/categories`, `GET /news/{id}` and `GET /news`
**When** they are called
**Then** they return `{"categories":[…5 sorted…]}`, the `NewsItem` or 404 `{"detail":"News not found"}`, and a 307 redirect to `/news/` (query string preserved) respectively.

**Given** the parity harness and the Epic 1 fixtures
**When** `contract_test.go` runs with `clock.Fixed(2026-06-22T03:00:00Z)` against the seeded test DB
**Then** every remaining recorded `/news*` case passes structurally, including the pending-analysis item (inserted by a test helper as a `news_items` row with the fixture's content and no analysis — `service.News.Ingest` arrives only in Story 3.2; UUID compared by format), and the router-level unknown-path 404 and wrong-method 405 fixtures from Story 1.5 also pass (D-095).

### Story 2.4: Daily brief endpoint with Bangkok-date fallback

As a working professional opening the home page,
I want today's brief, or yesterday's clearly marked as a fallback,
So that the home page is never empty before the 07:00 generation.

**Implements:** D-054 (date semantics), D-025, D-044 · **Requirements:** FR-D02, D03, D05 · UX-DR3, UX-DR6

**Acceptance Criteria:**

**Given** migration `00003_create_daily_briefs.sql`
**When** applied
**Then** `daily_briefs` matches the architecture (PK `brief_date date`, sentiment CHECK, `cardinality(key_developments) BETWEEN 3 AND 5`, `generated_at timestamptz`, `model text NULL`, `prompt_version text NULL` — D-097; seed rows leave both NULL).

**Given** `SEED_DEMO_DATA=true`
**When** the service starts
**Then** the v1 `DAILY_BRIEF_DATA` is seeded idempotently, dated the way v1 startup seeding dated it (relative to the injected clock).

**Given** `GET /daily-brief/`
**When** a brief exists for today's **Bangkok** date
**Then** it is returned with `is_fallback: false`; else yesterday's (Bangkok) with `is_fallback: true`; else 404 `{"detail":"No daily brief available"}`
**And** `brief_date` encodes as `"YYYY-MM-DD"` and `generated_at` as the pinned timestamp.

**Given** unit tests with `clock.Fixed`
**When** "now" is 2026-06-21T18:30:00Z (= 01:30 on 22 June in Bangkok)
**Then** "today" is 2026-06-22 (not the UTC date) — the 00:00–07:00 Bangkok edge from the architecture's test list.

**Given** `GET /daily-brief` (no slash) and the recorded fixtures
**When** parity tests run
**Then** the 307 redirect and the brief response pass structurally.

### Story 2.5: Trends endpoints with active/archived semantics and 410

As an active investor using the Trends view,
I want active themes ordered by their newest article and archived themes to answer 410,
So that I only see current narratives and stale links explain themselves.

**Implements:** D-039, D-044 · **Requirements:** FR-T02, T03, T04 · UX-DR2

**Acceptance Criteria:**

**Given** migration `00004_create_themes.sql`
**When** applied
**Then** `themes` (incl. `superseded_at`, `run_date`, `model text NULL`, `prompt_version text NULL` (D-097), server-computed `article_count`, `last_article_at`, `created_at`) and `theme_articles` (PK `(theme_id, news_id)`, both FKs `ON DELETE CASCADE`) match the architecture.

**Given** `service.Themes`
**When** themes are read at instant `now`
**Then** a theme is active iff `superseded_at IS NULL AND last_article_at > now − 48h`; `GET /trends/` returns active themes as `MarketThemeSummary[]` ordered by `last_article_at` desc (`[]` when none)
**And** `GET /trends/{id}` returns the `MarketTheme` with constituents newest first, 404 `{"detail":"Theme not found"}` if unknown, 410 `{"detail":"Theme archived"}` if superseded or archived.

**Given** the parity tests
**When** they insert, through a test-only store helper, the same themes the fixture script pushed to v1 (Story 1.5), with the same field values
**Then** `/trends/`, `/trends/{active}`, `/trends/{archived}` (410), `/trends/unknown` (404) and `/trends` (307) pass structurally
**And** unit tests cover the 48 h boundary (exactly 48 h → archived) and a superseded theme with a recent article (→ 410).

### Story 2.6: Market endpoints, legacy fixtures and provider stub

As a retail investor,
I want the market widgets to show stored market data or an explicit "unavailable" state,
So that the sidebar never shows silent or made-up numbers in production.

**Implements:** D-052, D-025, D-044 · **Requirements:** NFR-D02 (backend side), FR-UX07 · UX-DR1, UX-DR3

**Acceptance Criteria:**

**Given** migration `00005_create_market_tables.sql`
**When** applied
**Then** `market_snapshot` (single row `id=1`, `payload jsonb`, `snapshot_at`) and `sector_performance` (`sector_name` PK, `change_pct`, `direction` CHECK, `top_article_id` NULL, `updated_at`, `position`) match the architecture.

**Given** `SEED_DEMO_DATA=true`
**When** the service starts
**Then** the v1 `MARKET_SNAPSHOT_DATA` is seeded; sector performance is not seeded (v1 parity: empty until pushed)
**And** seed and read paths reject non-finite numbers (NaN/Inf) with an error (v1 `_finite` parity).

**Given** the endpoints
**When** they are called
**Then** `GET /market/snapshot` returns the stored snapshot or 404 `{"detail":"No market snapshot available"}`; `GET /market/sectors` returns the stored list ordered by `position` or `[]`; `GET /market/overview`, `/market/ticker`, `/market/indices` return the static legacy JSON embedded from v1 `mock_data.py` under `internal/httpapi/legacy/` (with `overview.last_updated` = current Bangkok `HH:MM` from the clock) **only when `SEED_DEMO_DATA=true`**; otherwise they return 404 `{"detail":"No market overview available"}` / `"No ticker data available"` / `"No index data available"` (D-112 ⏳ OWNER default — `/stocks` then hides its overview block); tests cover both modes.

**Given** `internal/market/provider.go`
**When** it is reviewed
**Then** it contains only the `Provider` interface and a `none` implementation; no job kind or schedule exists for market data.

**Given** the parity tests (sector rows inserted by a test helper matching the Story 1.5 push)
**When** they run
**Then** every `/market/*` fixture passes structurally.

### Story 2.7: Local end-to-end check — the unchanged frontend on v2

As the owner,
I want to see the real frontend working against v2 on my machine,
So that I trust the parity tests with my own eyes before any pipeline work.

**Implements:** D-003, D-059 (build-time env awareness) · **Requirements:** UJ-1, UJ-2, UJ-3 (read paths)

**Acceptance Criteria:**

**Given** v2 running locally with `SEED_DEMO_DATA=true` on port 8000 and v1 stopped
**When** the frontend is started from `frontend/` with its default `NEXT_PUBLIC_API_URL` (or set to `http://localhost:8000`) — no frontend file changed
**Then** Home (brief + news + sidebar widgets), News with each category filter, a News detail with analysis, a News detail without analysis ("Analysis in progress"), Trends (empty state, since no themes are seeded) and a 404 article page render without console errors from data shape problems.

**Given** the check
**When** it is complete
**Then** the story file lists each page checked, the observed state, and any difference from v1 (expected: none), and any difference found becomes a failing parity case before it is fixed.

**Given** `docs/development.md`
**When** the story is complete
**Then** it has a short "Run the frontend against backend-go" section (v1 sections untouched).

### Story 2.8: Debugging guide — Epic 2 chapter (read path and database)

As the owner,
I want a chapter on tracing read requests into SQL and diagnosing parity failures,
So that I can fix "the page shows nothing" problems alone.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** `docs/debugging-guide-go.md`
**When** the Epic 2 chapter is added
**Then** it explains: the request path `httpapi` handler → `service` → sqlc query (how to find the query name in a wrapped error), `store.WithTx` and `AfterCommit` with the Spring `TransactionSynchronization.afterCommit()` comparison, how migrations run (direct URL, advisory lock, `ask migrate status`), and the log lines emitted by `/ready` and the read endpoints.

**Given** the SQL section
**When** the owner needs to inspect data
**Then** ready-to-run `psql` queries exist for: latest news with/without analysis, items inside the retention window per category, today's and yesterday's brief by Bangkok date, active vs archived themes with the 48 h rule, goose version table.

**Given** the failure catalogue
**When** the owner hits a problem
**Then** it covers, each with symptom → diagnosis → fix: nil slice encoded as `null` (parity failure message), timestamp format mismatch, UTC vs Bangkok date bug in the brief, 422 `loc` mismatch, migration lock held / dirty migration, pool exhausted / Neon cold start timeout, `SEED_DEMO_DATA` accidentally true, and how to read a `contract_test.go` diff (go-cmp output).

---

## Epic 3: Secured manual backfill webhooks

The owner can push an article or a hand-written analysis into v2 through the two retained webhooks, safely retried and protected by a token and rate limit.

**Owner gate:** none to build and test (tests use generated tokens). Creating real `WEBHOOK_TOKEN` / `INTERNAL_TOKEN` values for deployed environments is ⏳ D-047 (handled in Epic 8).

### Story 3.1: Machine-route protection — bearer token, per-IP rate limit, conditional registration

As the owner,
I want machine endpoints protected and absent when not configured,
So that the v1 unauthenticated-webhook hole (deferred D1) is closed and scrapers cannot burn the Neon budget.

**Implements:** D-017 🔁 D-047, D-020 🔁 D-050 · **Requirements:** AR13

**Acceptance Criteria:**

**Given** a middleware chain for machine routes
**When** a request to a `/webhooks/*` route arrives
**Then** it requires `Authorization: Bearer <WEBHOOK_TOKEN>` compared with `crypto/subtle.ConstantTimeCompare`; missing or wrong → 401 `{"detail":"Unauthorized"}` (the same chain with `INTERNAL_TOKEN` is ready for `/internal/*` routes)
**And** the token value never appears in logs.

**Given** `WEBHOOK_TOKEN` (or `INTERNAL_TOKEN`) is unset
**When** the server starts
**Then** the corresponding routes are not registered (→ 404) and one INFO line says so.

**Given** a per-IP limiter (`golang.org/x/time/rate`, 1 req/s, burst 10) on machine routes only
**When** an IP exceeds it
**Then** the response is 429 `{"detail":"Too Many Requests"}` with a `Retry-After` header
**And** public GET routes are never rate-limited; idle limiter entries are evicted so memory stays bounded (test with many IPs).

**Given** `TRUSTED_PROXY_HEADER` (D-094)
**When** the limiter derives the client IP
**Then** if the variable is set to `Fly-Client-IP` (or any single-value header) the IP is that header's value; if it is set to `X-Forwarded-For` the **right-most** entry is used; if the variable is unset, or the header is missing or not a valid IP, the host part of `RemoteAddr` is used
**And** table tests cover: unset → `RemoteAddr`; `Fly-Client-IP` present; XFF `"1.1.1.1, 2.2.2.2"` → `2.2.2.2`; spoofed left-most XFF entry ignored; malformed header → `RemoteAddr`; two different client IPs behind the same proxy get separate buckets.

**Given** the dropped v1 webhooks `/webhooks/daily-brief`, `/themes`, `/market-snapshot`, `/sector-performance`
**When** they are called
**Then** they return 404 (not registered).

**Given** `docs/api.md`
**When** the story is complete
**Then** a new "v2 backend (Go)" section documents the bearer requirement, 401/429 responses, and the four dropped webhooks; the v1 sections are left as they are.

### Story 3.2: Article ingest service and `POST /webhooks/news-ingest`

As the owner,
I want to push an article manually and have duplicates recognised by URL or by normalised content,
So that backfills are safe to retry and the feed never shows the same story twice from markup differences.

**Implements:** D-014, D-049, D-062, D-061, D-047 · **Requirements:** FR-N02, N03, N04 (partial), NFR-R01, D01

**Acceptance Criteria:**

**Given** `internal/domain/normalize.go`
**When** content is hashed
**Then** HTML is stripped with `golang.org/x/net/html`, entities decoded, whitespace collapsed, text lowercased, and the SHA-256 hex digest returned
**And** table tests prove `<p>Hello&nbsp;World</p>` and `hello   world` hash equally, and different words hash differently.

**Given** `service.News.Ingest(ctx, domain.NewArticle)`
**When** it runs inside `store.WithTx`
**Then** it checks `source_url` first, then `content_hash`, returning `("duplicate", existing id)` on the first match, else inserts with a new UUIDv4 id and returns `("created", id)`
**And** two concurrent ingests of the same article result in one row and one `created` + one `duplicate` (unique-violation handled as duplicate; integration test).

**Given** `POST /webhooks/news-ingest` with a v1 `NewsIngestPayload`
**When** it is valid
**Then** the response is 200 `{"event_id":"<id>","status":"created"|"duplicate"}`; `summary` defaults to `""`, `featured` to `false`; `stock_impacts` stored as `[]`
**And** missing/empty `headline`, `source`, `content`, non-http(s) `source_url`, timezone-naive `published_at`, or an unknown category → 422 in FastAPI list shape with `loc` `["body", <field>]`; unknown fields are ignored.

**Given** the same payload delivered twice
**When** both are processed
**Then** exactly one `news_items` row exists and the second response is `duplicate` with the same `event_id` (NFR-R01 test).

**Given** AI is not yet implemented (always disabled before Epic 6)
**When** an article is created
**Then** nothing else is written (no job) and the article appears in `GET /news/` with `ai_analysis: null`.

**Given** the recorded webhook fixtures
**When** parity tests run
**Then** created/duplicate/422 cases pass (ids compared by format), with the D-049 behaviour change (normalised hash) noted in `docs/api.md` v2 section.

### Story 3.3: `POST /webhooks/ai-analysis` — manual analysis attach

As the owner,
I want to attach or correct an analysis by hand,
So that I can backfill or fix an article without paying for a Claude call.

**Implements:** D-047, D-044 · **Requirements:** FR-A01 (limits), A05, NFR-R01

**Acceptance Criteria:**

**Given** a v1 `AIAnalysisPayload` for an existing `news_id`
**When** it is posted
**Then** the analysis is upserted with `source='webhook'`, `model` and `prompt_version` NULL, `analysis_at` = the caller's value (D-096, v1 parity), and the response is `{"status":"attached"}` the first time and `{"status":"updated"}` afterwards.

**Given** an unknown `news_id`
**When** it is posted
**Then** the response is 404 `{"detail":"News item not found"}`.

**Given** `affected_sectors` with more than 3 items, `affected_stocks` with more than 5, a sentiment outside the union, an empty `summary` or a naive `analysis_at`
**When** it is posted
**Then** the response is 422 (FastAPI list shape, `loc` `["body", <field>]`) — the documented contract change of D-047 — and `docs/api.md` v2 section states it.

**Given** the analysis was attached
**When** `GET /news/{id}` is called
**Then** `ai_analysis` contains the posted values (parity with the v1 fixture "attached then read").

### Story 3.4: Debugging guide — Epic 3 chapter (webhooks)

As the owner,
I want to know how to call, trace and troubleshoot the webhooks,
So that manual backfills do not become a black box.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 3 chapter
**When** the owner reads it
**Then** it contains ready-to-run `curl` examples for both webhooks (token from env, `X-Request-ID` set by hand), the log lines each emits (`request_id`, `status`, `news_id`), and how to follow one `request_id` through the logs.

**Given** the SQL section
**When** the owner needs it
**Then** it has queries to find an article by URL or by content hash, to compute the normalised hash of a suspected duplicate, and to list analyses by `source` (`webhook` vs `worker`).

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: 401 (token unset vs wrong vs `Bearer` prefix missing), 404 because the route is not registered (token unset), 429 and `Retry-After`, 422 `loc` reading, unexpected `duplicate` (which key matched and why — URL vs normalised hash), and body over 1 MiB.

---

## Epic 4: Durable job queue, scheduler and operator endpoints

Scheduled background work runs reliably and observably, with zero DB calls while idle.

**Owner gate:** none.

### Story 4.1: Jobs schema, enqueue-in-transaction and job results

As the owner,
I want background jobs stored durably and enqueued atomically with the data that causes them,
So that no job is lost or duplicated when the process restarts (transactional outbox).

**Implements:** D-014, D-037 🔁 D-066, D-072, D-044 · **Requirements:** NFR-R01, AR9, AR10

**Acceptance Criteria:**

**Given** migration `00006_create_jobs_and_schedule_runs.sql`
**When** applied
**Then** `jobs` and `schedule_runs` match the architecture (incl. `lane`, `deferrals`, `sort_at`, `outcome`, `request_id`, `UNIQUE(kind, idempotency_key)`, partial indexes `(lane, run_at) WHERE status='queued'` and `(lane, sort_at DESC) WHERE status='queued'`).

**Given** `jobs.Enqueue(ctx, tx, jobs.Spec{Kind, Key, Payload, RunAt, MaxAttempts})`
**When** it is called inside `store.WithTx`
**Then** it inserts with `ON CONFLICT (kind, idempotency_key) DO NOTHING`, derives the lane from the kind, stores the request id from `ctx` in `jobs.request_id`, and registers `tx.AfterCommit(lane.Notify)`
**And** a duplicate enqueue is a no-op that still returns without error.

**Given** `internal/jobs/payloads.go`
**When** payloads and keys are built
**Then** payloads are versioned (`{"v":1,…}`, ids only) and the key builders produce exactly `slot:<RFC3339 UTC>`, `news:<id>:prompt:<version>`, `date:<YYYY-MM-DD>`; unit tests assert the strings.

**Given** `internal/jobs/result.go` and `backoff.go`
**When** a handler returns `Done(outcome)`, `Retry(err)`, `RetryWith(err, patch)`, `Defer(until, outcome)` or `Permanent(err)`
**Then** the effect on `status`, `attempts`, `deferrals`, `run_at`, `payload`, `outcome`, `last_error`, `finished_at` is exactly the architecture's "Job results and attempt accounting" table, attempts exhausted → `dead`, each `Defer` increments `deferrals` first and, if the new value is `>= JOB_MAX_DEFERRALS` (default 50), sets `dead` with outcome `deferral_limit` instead of rescheduling — the 50th deferral kills the job (D-106; unit test: 49th deferral → `queued`, 50th → `dead`)
**And** backoff is full jitter with base 30 s, cap 30 min (unit test with a seeded random source checks bounds per attempt).

### Story 4.2: Lane worker loop with SKIP LOCKED claim and DB-armed timer

As the owner,
I want worker goroutines that wake only on a post-commit notify or a timer derived from the database,
So that due jobs run promptly and the idle service never polls Neon.

**Implements:** D-066, D-037 🔁, D-038 🔁 D-072, D-042 🔁, D-077 · **Requirements:** FR-A02 (mechanism), NFR-P03 (mechanism), AR10

**Acceptance Criteria:**

**Given** a lane with N workers, a notifier (broadcast: close and replace a `chan struct{}`) and a timer
**When** a worker loops
**Then** it waits for notify / timer / shutdown, claims one due job with `UPDATE … WHERE id = (SELECT … FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *` (analysis lane ordered by `sort_at DESC`, default lane by `run_at ASC`), runs it, applies the result, and keeps claiming until none is due
**And** when nothing is due it reads `SELECT min(run_at) … WHERE status='queued' AND lane=$1` and arms the timer to it (or clears it), then waits — no other DB call.

**Given** a claimed job
**When** its handler runs
**Then** the timeout context is created only after the claim (analysis 90 s, ingest 5 min, brief/themes 3 min, housekeeping 2 min), the log context carries `job_id`, `job_kind`, `lane`, `attempt`, and one INFO line is written at start and at finish (with `outcome`, `duration_ms`); a handler panic is recovered and treated as `Retry`.

**Given** a lane hook for budget reservation (no-op in this epic), declared as a small interface in `jobs` (consumer-defined, D-077; `jobs` never imports `service`)
**When** the analysis lane loops
**Then** the hook is called before the claim and its "refused" result triggers a lane-level callback, so Epic 6 can plug in `AIBudget` without changing the loop.

**Given** the integration tests (tag `integration`)
**When** they run
**Then** they prove: a job enqueued in a committed transaction is run by a waiting worker; a job enqueued in a rolled-back transaction is never run; a `Retry` with a future `run_at` is picked up by the DB-armed timer without any notify; two workers never run the same job; with nothing due the lane makes zero DB calls over a test interval (counting store wrapper).

### Story 4.3: Boot lease recovery, graceful shutdown and wiring into main

As the owner,
I want the queue to recover cleanly after a crash or redeploy and stop cleanly on SIGTERM,
So that jobs left `running` by a dead process are retried and deploys do not corrupt state.

**Implements:** D-038 🔁 D-072, D-066 · **Requirements:** AR10

**Acceptance Criteria:**

**Given** any job in `running` at boot, whatever its `locked_at` age (D-092; `JOB_LEASE` is only a safety value)
**When** the process boots
**Then** it is set back to `queued` (attempts unchanged) and a WARN with `job_id` is logged; then both lanes are notified so they drain due work and arm timers.

**Given** `cmd/ask/main.go`
**When** the service starts
**Then** the default lane (1 worker) and the analysis lane (`ANALYSIS_CONCURRENCY`, default 2 workers) are started with a registry of handlers by kind (an unknown kind → `Permanent` with ERROR log), all goroutines under one root context.

**Given** SIGTERM
**When** jobs are running
**Then** workers stop claiming, running handlers get up to 20 s to finish, then still-running handlers are cancelled; a job cancelled by shutdown is re-queued with `run_at = now()`, attempts unchanged, outcome `interrupted` (D-093), then the pool closes; if that write fails the job is recovered at next boot by D-092 (integration tests for both).

### Story 4.4: Typed Bangkok scheduler with catch-up and one job per slot

As the owner,
I want schedules defined in Bangkok time that survive sleep and redeploys without duplicates,
So that the FR-N01 and FR-D04 cadences hold without a cron service.

**Implements:** D-012, D-064 (AI-gated schedules) · **Requirements:** FR-N01, D04 (mechanism), AR11

**Acceptance Criteria:**

**Given** `scheduler/schedule.go`
**When** `Next(after)` and `MostRecentSlot(now)` are computed
**Then** `IntervalInWindow` (e.g. every 30 min 09:00–18:30 Mon–Fri), `Every` (e.g. every 2 h) and `DailyAt` (e.g. 07:00) are evaluated in `Asia/Bangkok` and return UTC slot instants
**And** table tests cover window edges, weekends, DST-free Bangkok, and that a 30-min slot and a 2-h slot at the same instant produce the same key.

**Given** `scheduler.go`
**When** it runs
**Then** it loads `last_slot` per schedule from `schedule_runs` at boot, checks due slots **in memory** every minute, and only for a due slot opens one transaction that enqueues the job (key `slot:`/`date:`) and updates `schedule_runs`; the lane is notified after commit
**And** after downtime only the most recent missed slot per schedule is enqueued (catch-up), and a schedule can be registered as "AI-gated": when AI is disabled its slots pass **in memory only** — no job and no `schedule_runs` write, so no DB wake (D-109; test with the counting store).

**Given** `SCHEDULER_ENABLED=false`
**When** the service runs
**Then** no minute loop runs (manual operation via `/internal/tick` only)
**And** on SIGTERM the scheduler loop is stopped before the workers stop claiming (extends the Story 4.3 shutdown sequence).

**Given** tests
**When** they run
**Then** unit tests with `clock.Fixed` prove no DB access for non-due minutes (counting fake), catch-up after a 5-hour gap enqueues exactly one slot, and restart within the same slot does not enqueue twice (integration).

### Story 4.5: Housekeeping job — daily cascade-safe purge

As the owner,
I want old data purged daily without breaking foreign keys,
So that the database stays far below Neon's 1 GB and archived themes disappear (FR-T04).

**Implements:** D-044, D-082 · **Requirements:** FR-T04 (purge), AR12

**Acceptance Criteria:**

**Given** a `housekeeping` handler on the default lane scheduled `DailyAt 03:30` Bangkok (key `date:<Bangkok date>`, max attempts 3)
**When** it runs
**Then** in one transaction it deletes themes superseded or archived more than 7 days ago, then `news_items` older than 30 days (cascades remove analyses and theme links), then `jobs` finished more than 14 days ago, and returns `Done("purged")` with counts in the log.

**Given** the integration test
**When** purge runs with old articles that have analyses and belong to themes, plus an active theme with recent articles
**Then** it succeeds, the old rows are gone, the active theme and its constituents remain.

**Given** the `ai_calls` table does not exist yet
**When** this story is done
**Then** the 90-day `ai_calls` purge is explicitly left for Story 6.3a (no forward reference in code).

### Story 4.6: Operator endpoints — `POST /internal/tick` and `GET /internal/stats` (queue view)

As the owner,
I want to trigger the scheduler and see queue health from one call,
So that I can operate and diagnose the pipeline without SQL for the common cases.

**Implements:** D-051, D-019 🔁, D-045 (tick limits), D-068 · **Requirements:** AR19

**Acceptance Criteria:**

**Given** `INTERNAL_TOKEN` set and the machine-route chain from Story 3.1
**When** `POST /internal/tick` is called
**Then** it runs the scheduler due-check (incl. catch-up), notifies both lanes, waits until both lanes are idle or `TICK_MAX_JOBS` (20) / `TICK_MAX_SECONDS` (240) is reached, and returns exactly the pinned body `{"enqueued":n,"processed":m,"remaining":k,"stopped_by":"idle"|"max_jobs"|"max_seconds"}` (D-098)
**And** the tick route extends its own write deadline with `http.ResponseController.SetWriteDeadline(now + TICK_MAX_SECONDS + 15s)` so that a 240 s drain is not cut off by the 30 s server `WriteTimeout` (D-091); a test proves a drain longer than 30 s still returns its JSON.

**Given** `GET /internal/stats`
**When** it is called
**Then** it returns the body pinned in the architecture (D-098) — `version`, `ai` (`"disabled"` until Epic 6), `generated_at`, `queue` (`lanes.{analysis,default}.{queued,running,dead,deferred}`, `oldest_queued_age_seconds`, `deferred_by_outcome`), `schedules.<name>.{last_slot,last_success_at}`; `articles` and `claude` objects are present with `null`/0 values until their epics fill them; a test asserts the key set
**And** each figure is one SQL query defined in `queries/` (no per-row loops).

**Given** `docs/api.md` v2 section
**When** the story is complete
**Then** `/ready`, `/internal/tick` and `/internal/stats` are documented with auth and example responses.

### Story 4.7: Operator walkthrough — run the full queue locally

As the owner,
I want a scripted local walkthrough that exercises schedule → job → retry → dead → re-queue,
So that I see each reliability pattern working before any external source or AI is connected.

**Implements:** D-012, D-066, D-072, D-086 · **Requirements:** AR10, AR11

**Acceptance Criteria:**

**Given** a dev-only job kind `noop` (registered only when `SEED_DEMO_DATA=true`) whose payload can request `done`, `retry` or `permanent`
**When** the walkthrough in the story file is followed with `curl` on `/internal/tick` and `/internal/stats` plus the documented SQL
**Then** the owner observes: a job created and run; a retry with a later `run_at` picked up by the timer; a job going `dead`; re-queueing it with the documented `UPDATE`; a restart recovering a stale lease
**And** `noop` cannot be enqueued in production (registration guarded and unit-tested).

### Story 4.8: Debugging guide — Epic 4 chapter (queue and scheduler)

As the owner,
I want a chapter that explains goroutines, lanes, leases and the job SQL,
So that I can answer "why didn't this job run?" alone.

**Implements:** D-031, D-051 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 4 chapter
**When** the owner reads it
**Then** it explains the worker loop with a diagram, the post-commit notify (and why waking before commit would strand jobs), the DB-armed timer, lease recovery, and compares them to Quartz JDBC JobStore, `TransactionSynchronization.afterCommit()` and a consumer thread blocked on a `Condition`.

**Given** the SQL section
**When** the owner needs it
**Then** it has queries to: list queued/running/dead jobs by lane and kind, show one job's full row and history in logs by `job_id`, find the next `run_at` per lane, re-queue a dead job (`UPDATE jobs SET status='queued', run_at=now(), attempts=0 WHERE id=$1`), list `schedule_runs`, and count jobs by outcome over 24 h.

**Given** the failure catalogue
**When** the owner hits a problem
**Then** it covers: job stuck `queued` (timer armed? `run_at` in the future? lane notified?), job stuck `running` (lease, crash), duplicate slot runs (key mismatch), scheduler not firing (`SCHEDULER_ENABLED`, Bangkok vs UTC confusion), goroutine leak (how to dump goroutines with Delve / SIGQUIT), `deferral_limit` dead jobs, and the "post-commit hook not firing" case; plus how to use `/internal/tick` and `/internal/stats` and how to run one queue integration test with `-run`.

---

## Epic 5: Scheduled news ingestion from RSS

New articles arrive on the FR-N01 cadence from configured feeds, de-duplicated (including same-language near-duplicates from different outlets), fresh-filtered, capped per run and per source per day, and categorised by source or per article.

**Owner gate (partial):** Stories 5.1–5.3 and 5.5–5.7 need no owner decision (built and tested with `testdata/*.xml`; the production source list ships empty). **Story 5.4 is 🚦 GATED on ⏳ D-023** (source list + terms of use, PRD OQ-1). D-057 (mixed-topic feeds) is revised by the owner → D-406 and D-049 (near-duplicates) → D-404; their mechanisms are Stories 5.7 and 5.6 (correct course 2026-12-06, D-411…D-426).

**Implementation order** (D-420): 5.1 → 5.2 → 5.3 → 5.6 → 5.7 → 5.4 → 5.5. Stories 5.6 and 5.7 were added after planning and keep their numbers so that no existing reference changes; `sprint-status-v2.yaml` lists the keys in this order.

### Story 5.1: Source configuration and RSS fetcher

As the owner,
I want sources defined in one version-controlled file with exactly one category each, and a fetcher that maps feed items into validated articles,
So that changing sources edits config, not code (D-036).

Scope note (D-420, D-428): this story builds the fixed-category mode plus the optional entry fields `outlet`, `max_content_chars` and `max_per_day`. The per-article category mode for mixed-topic sources is added by Story 5.7, which extends the same entry format and fetcher; do not build it here.

**Implements:** D-023, D-036, D-057 (single-topic sources), D-427 (licensing), D-428 · **Requirements:** FR-N02, N03, NFR-D01, AR14

**Acceptance Criteria:**

**Given** `backend-go/config/sources.json` (embedded default, `SOURCES_FILE` override)
**When** it is loaded at boot
**Then** each entry has `name`, `url` (http/https), `category` (one of the five), `enabled`, and optional `outlet` (the publisher; defaults to `name`; two feeds of one publisher share it, e.g. two feeds of the same wire service), `max_content_chars` (integer ≥ 1) and `max_per_day` (integer ≥ 1, overrides `MAX_NEW_PER_SOURCE_PER_DAY`, Story 5.2); invalid entries fail boot with a message naming the entry and field; the embedded production default is an empty list `[]`
**And** a dev example file `config/sources.example.json` documents the format (with obviously fake URLs).

**Given** `ingest/rss.go` using gofeed
**When** a feed is fetched
**Then** the HTTP client has a 20 s timeout and the body is capped at 5 MiB; each item maps to `domain.NewArticle` with headline, source = entry name, `source_url` = item link, `published_at` (timezone-aware UTC; unparseable → item skipped with a reason), category = entry category, content = the item **description** only (RSS `<description>`, Atom `<summary>`; HTML kept for hashing) — **never** `content:encoded` / Atom `<content>`, which carry full article text that the sources' terms do not allow us to republish (D-427, D-428); when `max_content_chars` is set, the description is cut to at most that many runes (rune-safe, never inside a UTF-8 sequence; tags stripped first so the limit counts visible text)
**And** items missing headline, link or description are skipped with a reason (never stored with empty attribution); the headline is stored verbatim.

**Given** a testdata feed whose items carry both `<description>` and `content:encoded`, and an entry with `max_content_chars: 200`
**When** `rss_test.go` runs
**Then** the stored content equals the description (never the `content:encoded` text) and is at most 200 runes for Thai and English items.

**Given** `ingest/testdata/*.xml` (RSS 2.0, Atom, malformed, oversized, missing dates)
**When** `rss_test.go` runs with an `httptest` server
**Then** each case produces the expected articles or skip reasons.

### Story 5.2: Freshness filter, per-source and total caps

As the owner who pays for Claude and Neon,
I want only fresh articles ingested and bursts bounded,
So that articles that would never appear in the feed are not stored or analysed, and the 5-min p90 stays reachable.

**Implements:** D-043, D-065, D-424 🔁 D-428 · **Requirements:** FR-N05, NFR-P03 (burst bound), AR14 (diversity: owner input D-422)

**Acceptance Criteria:**

**Given** fetched articles and `now` from the clock
**When** the selection function runs
**Then** it drops items with `published_at < now − NEWS_RETENTION_DAYS`, `published_at > now + 15 min`, or no parseable date (each counted per source with reason), keeps at most `MAX_NEW_PER_SOURCE_PER_RUN` (default 10) **new** articles per source newest first, then at most `MAX_NEW_PER_RUN` across sources newest first
**And** `MAX_NEW_PER_RUN` defaults to `floor(ANALYSIS_CONCURRENCY × 240 / 30)` (= 16 at concurrency 2) unless set explicitly.

**Given** "new" means not already stored
**When** caps are applied
**Then** known URLs are excluded before counting toward the caps (one batched query, not one per item), together with the URLs held in the ingest job's in-memory duplicate set once Story 5.6 exists, so duplicates never consume cap slots.

**Given** the rolling daily quota per source (D-428, owner input D-422: one outlet must not flood the feed)
**When** a run selects articles
**Then** one grouped query per run (`SELECT source, count(*) FROM news_items WHERE created_at >= now − 24 h GROUP BY source`, inside the already-awake slot; no idle call) gives each source's stored count, and a source takes at most `min(MAX_NEW_PER_SOURCE_PER_RUN, quota − count)` new articles, where quota = the entry's `max_per_day` or `MAX_NEW_PER_SOURCE_PER_DAY` (default 30); a source at its quota logs one INFO `source quota reached` with `source`, `count`, `quota`
**And** `MAX_NEW_PER_SOURCE_PER_DAY` is added to config, `.env.example` and the guide's config table.

**Given** unit tests
**When** they run
**Then** they cover each filter boundary, the per-source cap, the total cap across three sources, the derived default, and the daily quota (under, at and over quota; entry override; quota smaller than the per-run cap).

### Story 5.3: `ingest_news` job on the FR-N01 schedule with per-source isolation

As a retail investor,
I want new articles to appear every 30 minutes in market hours and at least every 2 hours otherwise,
So that the feed stays current.

**Implements:** D-012, D-043, D-062, D-065, D-083 · **Requirements:** FR-N01, N04, NFR-R03, R01

**Acceptance Criteria:**

**Given** the scheduler
**When** the service starts with a non-empty enabled source list
**Then** `ingest_news` (default lane, max attempts 3, key `slot:<RFC3339 UTC>`) is scheduled every 30 min 09:00–18:30 Mon–Fri and every 2 h otherwise (Asia/Bangkok, env-configurable), with overlapping slots collapsing into one job
**And** with an empty source list the schedule is not registered and one WARN is logged at boot (no DB wakes for nothing; D-083).

**Given** an `ingest_news` run
**When** one source times out or returns malformed XML
**Then** a WARN with `source` and `err` is logged, the other sources are processed, and the job returns `Done(partial)` (the next slot is the retry for that source); all sources succeeding returns `Done(ingested)`; only **every** source failing or a DB error returns `Retry` (D-107; tests for all three).

**Given** selected articles
**When** each is stored
**Then** it goes through `service.News.Ingest` (URL → normalised hash, as the webhook; the RSS-only headline near-duplicate step of Story 5.6 is switched on by this job's call option once 5.6 is done), and the job's finish log line includes counts: fetched, skipped by reason, duplicates by `matched_by`, created per source.

**Given** `/internal/stats`
**When** it is called
**Then** it adds "articles ingested in the last 24 h".

**Given** an integration test with two `httptest` feeds (one failing) and `/internal/tick`
**When** the tick runs
**Then** articles from the healthy feed appear in `GET /news/` with `ai_analysis: null`, a second tick creates no duplicates, and the failing feed did not block the run.

### Story 5.4: 🚦 GATED — Production source list

As the owner,
I want the real launch sources configured once I have confirmed them and their terms of use,
So that production ingestion uses only sources I am allowed to use (PRD OQ-1).

**Gate:** ⏳ D-023 (source list + ToS). Do not start until the owner records it in `decision-log-v2.md`. (The former second gate, D-057 mixed-topic feeds, was decided by the owner as D-406; its mechanism is Story 5.7.) Needs Stories 5.6 and 5.7 done.

**Implements:** D-023, D-057 🔁 D-406, D-416, D-417, D-419, D-423, D-424 🔁 D-428, D-427 · **Requirements:** FR-N01, N03, N04

**Acceptance Criteria:**

**Given** the owner's confirmed list (name, URL, category or per-article mode, ToS note per source)
**When** it is added to `config/sources.json`
**Then** each source passes validation; a single-topic source has a fixed `category`; a mixed-topic source has a `default_category` and a `category_map` built from the category tags its feed actually publishes (observed in a fetched sample, listed in `config/SOURCES.md`); and the ToS note is recorded in the comment file `config/SOURCES.md` (JSON has no comments)
**And** each source's terms (D-427) are mapped to config in a table in `config/SOURCES.md` (constraint → `max_content_chars` / description-only / attribution / `outlet`), and a check of ≥ 5 stored articles per source confirms the headline is verbatim and the content equals the feed description except for the configured truncation.

**Given** the real list after a local run (D-417, D-419, D-423, D-428)
**When** at least 50 ingested articles across **all** sources (fixed and per-article) are labelled — by the owner or a reviewer who did not tune the rules, following a labelling guide written **before** labelling and kept in `config/SOURCES.md` (what each category covers and a precedence order for articles that fit two)
**Then** the share whose stored category matches the label is recorded in the story file, per source and with the `category_by` mix (source / feed tag / keyword / default); target ≥ 90 % overall; a fixed source below 90 % is switched to per-article mode; a per-article source below target → tune `category_map` and `config/category_rules.json` and re-measure; still below → record ⏳ OWNER in the decision log (the paid option is a `category` field in the analysis output, D-419) and continue with the rule-based result.

**Given** at least two days of real ingestion (D-424 🔁 D-428)
**When** each source's share of the stored articles is computed (guide SQL "articles per source per day")
**Then** the shares and the `source quota reached` lines are recorded in the story file, and any source above 40 % gets a lower `max_per_day` (or the global `MAX_NEW_PER_SOURCE_PER_DAY` is lowered), re-measured after one more day.

**Given** at least two days of real ingestion (D-416)
**When** the feed is reviewed for the same story from different outlets
**Then** missed near-duplicates — split into **same-language** and **cross-language** (EN vs TH) — and wrongly merged articles (false positives) are counted as **distinct `source_url`s**, not log lines, and recorded in the story file; the headline-pair fixture is extended with pairs from the real list's items and re-run; any false positive → raise `NEAR_DUP_THRESHOLD` or narrow `NEAR_DUP_WINDOW_HOURS`; the final values become the defaults with a decision-log entry; both miss rates go to the owner as the input of D-416; a rate the owner finds unacceptable → ⏳ OWNER (any paid method, which is also the only way to catch cross-language pairs), the deterministic method stays meanwhile.

**Given** a local run with the real list and `/internal/tick`
**When** the tick completes
**Then** every source fetched successfully or its failure reason is understood and documented, and a sample of ingested articles shows correct category, attribution and Bangkok-correct times in the frontend.

### Story 5.5: Debugging guide — Epic 5 chapter (ingestion)

As the owner,
I want to trace one article from feed to feed page,
So that I can explain any missing or duplicated article.

**Implements:** D-031, D-414, D-417, D-428 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 5 chapter
**When** the owner reads it
**Then** it traces `ingest_news` job → fetch per source → categorisation (`category_by`, Story 5.7) → selection (filters, per-run caps, daily quota, in-memory duplicate-URL set) → `service.News.Ingest` (URL → hash → headline near-duplicate on the RSS path only, Story 5.6) → feed, with the exact log lines and fields (`job_id`, `source`, skip reasons, counts, `matched_by`, `similarity`, incoming and matched `headline`, `source_url`, `category_by`, `news_id`)
**And** it shows how to recompute the similarity of two headlines with the Story 5.6 test helper, and states that the webhook keeps URL + hash dedupe only (manual backfill is deliberate)., and how to run one ingest manually with `SCHEDULER_ENABLED=false` + `/internal/tick`.

**Given** the SQL section
**When** the owner needs it
**Then** it has queries for: articles per source per day, articles per category per source (per-article sources), latest `published_at` per category (feed staleness), recent `ingest_news` jobs and outcomes, the near-duplicate candidates of a headline (the window query of Story 5.6), and finding why an article is missing (URL already stored? hash collision with which row? headline near-duplicate of which row?).

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: feed timeout / 403 / malformed XML, all items skipped as too old (clock or feed date issues), future-dated items, caps hit (and the p90 trade-off), `source quota reached`, near-duplicate missed (cross-language pair, reworded headline, same outlet, outside the window or the shorter no-number window, headline too short, number guard, more than 500 candidates in the window, process restarted so the duplicate-URL set was empty) or wrongly merged (`matched_by=headline` with `similarity`; tune `NEAR_DUP_*`), wrong category (fixed source config, or per-article: which `category_by` step decided and why), and gofeed parse differences between RSS and Atom.


### Story 5.6: Near-duplicate headline dedupe on the RSS ingest path

As a retail investor,
I want the same story from different outlets to appear once in the feed,
So that the feed looks curated, not repetitive (FR-N04, owner input D-404).

This story was added by the correct course of 2026-12-06 (`sprint-change-proposal-2026-12-06.md`) and revised by its review triage (D-428). Implement it after Story 5.3 (D-420).

The headline step runs **only on the RSS path**: the `ingest_news` job calls `service.News.Ingest` with the option switched on. The webhook keeps URL + content-hash dedupe only, because a manual backfill is deliberate, and a near-duplicate id returned to it would let `POST /webhooks/ai-analysis` overwrite another article's analysis (D-428).

Coverage is **partial by design**: same-language similar headlines only. Cross-language pairs (EN vs TH) and heavy rewording are known limits, measured in Story 5.4 (D-416).

**Implements:** D-404, D-412, D-413, D-414, D-415, D-416, D-428, D-062 · **Requirements:** FR-N04 (partial), NFR-R01, NFR-D01

**Acceptance Criteria:**

**Given** one shared text normaliser `domain.NormalizeText` in `internal/domain/normalize.go` (D-428, used by this story and by Story 5.7)
**When** it runs
**Then** it applies, in this order:
- NFKC (`golang.org/x/text/unicode/norm`, promoted from indirect at the version already in `go.mod`);
- removal of U+200B, U+200C, U+200D and U+FEFF;
- Thai repairs: `เเ` (two SARA E) → `แ`; a tone mark (U+0E48–U+0E4B) directly followed by NIKHAHIT (U+0E4D) is reordered to NIKHAHIT + tone mark, so every way of typing `น้ำ` normalises identically;
- lowercasing.

**And** table tests prove equality in both directions for SARA AM as one code point vs NIKHAHIT + SARA AA, both tone/NIKHAHIT orders, `เเ` vs `แ`, and text with and without zero-width characters.

**Given** `NormalizeHeadline(headline, source)`
**When** it runs
**Then** it applies `NormalizeText`, turns Unicode punctuation and symbols into spaces, collapses whitespace, and removes a trailing ` - <source>` / ` | <source>` segment equal (after `NormalizeText`) to the article's own source name
**And** table tests cover curly vs straight quotes, the outlet suffix and Thai text without spaces.

**Given** `HeadlineNumbers(headline)` (D-428)
**When** it extracts number tokens
**Then** it works on the NFKC headline **before** punctuation is stripped, maps Thai digits ๐–๙ to 0–9, takes `[0-9][0-9,]*(\.[0-9]+)?` as one token and drops thousand separators
**And** table tests show `1,450.25` vs `1,425.50` and `3.21` vs `1.30` are different numbers, and `๑,๔๕๐.๒๕` equals `1,450.25`.

**Given** `HeadlineSimilarity(a, b)`
**When** it is computed
**Then** it is the Jaccard index of the two normalised headlines' rune-trigram sets. It is `0` when:
- either headline has fewer than 12 runes;
- both headlines contain numbers and share none.

**Given** the candidate rules (D-428)
**When** a candidate is considered
**Then** it is skipped if:
- it is from the **same outlet** as the new article (the outlet is resolved from the candidate's stored `source` through the loaded source config; unknown or webhook sources count as their own outlet);
- the new headline has no number and the candidate was published more than 6 h away from the new article (a fixed constant, never wider than `NEAR_DUP_WINDOW_HOURS`).

**And** the match is the candidate with the highest similarity ≥ `NEAR_DUP_THRESHOLD`; ties go to the earliest `created_at` (M5).

**Given** `internal/domain/testdata/headline_pairs.json` (M2)
**When** it is built
**Then** it uses real headlines from the candidate feeds of D-427 where available (hand-written realistic headlines otherwise, marked as such), and has at least:

| Class | Minimum pairs | Expected result |
|---|---|---|
| Same story from different outlets, same language | 10 | `duplicate` |
| Recurring no-number series, including morning vs afternoon wraps | 8 | `created` |
| Same-outlet follow-ups | 6 | `created` |
| Same wording, different numbers | 6 | `created` |
| Same company, different events | 4 | `created` |
| Cross-language (EN vs TH) same story | 6 | `created` (labelled as an expected miss) |

**And** at the default threshold the test requires **zero false positives**, prints the recall per class, and the recall is recorded in the story file; Story 5.4 re-runs the test after adding pairs from the real list.

**Given** config
**When** the service boots
**Then** `NEAR_DUP_THRESHOLD` (default 0.5) is parsed; `0` turns the step off, and any value from 0.3 to 1 is accepted; any other value fails boot (L1)
**And** `NEAR_DUP_WINDOW_HOURS` (integer 1–168, default 24) is parsed
**And** both are added to `.env.example` and the guide's config table.

**Given** a new store query `NewsHeadlinesInWindow(from, to)` in `queries/news.sql`
**When** it runs
**Then** it returns `id`, `headline`, `source`, `created_at` of the articles with `published_at` in `[from, to]`, `ORDER BY published_at DESC, id LIMIT 500`
**And** its `EXPLAIN` (pasted in the story file) uses `idx_news_items_published_at`
**And** when the limit is reached, one WARN `near-dup candidates truncated` is logged: the oldest candidates are skipped, which can only miss a duplicate, never hide an article (L2; at about 100 articles a day the limit is not expected to be hit)
**And** there is no migration and no new column.

**Given** `service.News.Ingest` called by the `ingest_news` job with the near-duplicate option on (D-414 🔁 D-428)
**When** an article passes the URL and content-hash checks
**Then** it reads the candidates within ± `NEAR_DUP_WINDOW_HOURS` in the same transaction; on a match it returns `("duplicate", <matched id>)` with `MatchedBy = headline` and writes nothing; otherwise it inserts as before
**And** the duplicate log line carries `matched_by`, `similarity`, the incoming `headline`, `source` and `source_url`, and the matched `news_id`, `headline` and `source` (M3).

**Given** the `ingest_news` job (D-428, H4)
**When** an RSS item comes back as a duplicate of any kind (hash or headline; URL duplicates are already stored)
**Then** its `source_url` goes into an in-memory, per-process set of at most 5 000 entries (least recently added dropped first), and Story 5.2's selection excludes those URLs before the caps
**And** the same item is therefore not re-checked or re-logged on later slots. The set is lost on restart, which is accepted: the item is checked once more.

**Given** the webhook `POST /webhooks/news-ingest`
**When** an article whose headline is similar to a stored one arrives
**Then** it is `created` (URL + hash dedupe only, unchanged)
**And** the recorded parity fixtures pass unchanged
**And** this story updates the v2 section of `docs/api.md`, including the endpoint summary line, to say that the webhook dedupes by URL and normalised content only, while scheduled ingestion also drops same-language near-duplicates from other outlets.

**Given** the contract fixtures and the demo seed (L4)
**When** a test computes `HeadlineSimilarity` for every pair of their headlines
**Then** no pair is at or above the default threshold; any pair that is gets fixed or is documented in the story file.

**Given** a test helper (M3)
**When** the owner runs `go test ./internal/domain -run TestExplainHeadlineSimilarity` with `ASK_HEADLINE_A`, `ASK_HEADLINE_B` (and optionally the two source names) set
**Then** it prints both normalised headlines, their number tokens, the similarity and the decision; without the variables it is skipped. The Story 5.5 guide shows it.

**Given** integration tests on the test database
**When** they run
**Then** they prove:
- a reworded headline from another outlet within the window → `duplicate` with the first id;
- the same outlet → `created`;
- outside the window → `created`;
- two daily wraps with different numbers → both `created`;
- a no-number headline 7 h apart → `created`;
- the same near-duplicate delivered twice → the same id both times (NFR-R01);
- a second run does not re-check a duplicate whose URL is held in the in-memory set;
- `NEAR_DUP_THRESHOLD=0` → `created`;
- the webhook path never matches by headline;
- a near-duplicate writes no row in `news_items` or `jobs`.

**And** no DB call is added outside an `Ingest` call (idle behaviour unchanged).

### Story 5.7: Per-article category for mixed-topic sources

As a retail investor,
I want each article filed under the right one of the five categories even when its outlet covers many topics,
So that the category filters separate the news clearly (owner inputs D-406, D-422).

This story was added by the correct course of 2026-12-06 and revised by its review triage (D-428). Implement it after Story 5.6 and before 5.4 (D-420). It extends the entry format and fetcher of Story 5.1 and reuses `domain.NormalizeText` from Story 5.6.

**Implements:** D-406, D-417, D-418, D-419, D-423, D-428, D-036 · **Requirements:** FR-N03, FR-UX02, FR-UX03, NFR-D01, AR14

**Acceptance Criteria:**

**Given** `config/sources.json`
**When** it is loaded at boot
**Then** each entry has exactly one of `category` (fixed mode, unchanged from 5.1) or `default_category` (per-article mode), with an optional `category_map` (feed tag → category)
**And** every category value is one of the five
**And** map keys are passed through `domain.NormalizeText` at boot and must stay unique after that
**And** any invalid entry fails boot with a message naming the entry and field
**And** `config/sources.example.json` shows both modes with obviously fake URLs; existing fixed-mode entries need no change.

**Given** `config/category_rules.json` (embedded)
**When** it is loaded at boot
**Then** its keys are exactly the five categories
**And** each keyword is passed through `domain.NormalizeText` at boot and must be non-empty, unique and at least 3 runes long (Latin) or 2 runes long (Thai) (M4)
**And** invalid → boot fails naming the key
**And** the story ships a starter keyword list per category in English and Thai (reviewed with real items in Story 5.4).

**Given** the RSS fetcher
**When** an item is mapped
**Then** its feed category tags (gofeed `Item.Categories`: RSS `<category>`, Atom `term`) are passed to `ingest.Categorize`.

**Given** `ingest.Categorize(source, item)` (a pure function; tags, headline and content go through the same `domain.NormalizeText` as the keywords and map keys, D-428 H6)
**When** it runs
**Then** a fixed source returns its category with `category_by=source`
**And** a per-article source returns the first of these that hits:
1. the first feed tag (in feed order) found in `category_map` → `feed_tag`;
2. else the unique top keyword score > 0 over the normalised headline + the first 500 runes of normalised content (Thai-script keywords match as substrings, other keywords as whole words; score = distinct keywords hit) → `keyword`;
3. else `default_category` → `default`.

**And** table tests cover:
- each step;
- an unknown tag being ignored;
- a keyword tie → default;
- Thai substring matching with the keyword and the text typed in different forms (SARA AM one or two code points, both tone/NIKHAHIT orders, `เเ`, zero-width characters, in both directions);
- trap cases (M4): "oil" vs "turmoil", "rate" vs "corporate", "fed" vs "federation", and a Thai keyword that is a prefix of an unrelated word.

**Given** `ingest/testdata/mixed.xml` with a labelled expected category per item (tagged, keyword-only, untagged, Thai and English, plus off-topic items) (D-423)
**When** the categoriser test runs
**Then** every item gets its expected category.

**Given** an integration test with the mixed feed and `/internal/tick`
**When** the tick completes
**Then** each stored article has the expected category
**And** `GET /news/?category=พลังงาน` returns exactly the energy items
**And** `GET /news/categories` is unchanged and the contract parity tests still pass (the five v1 categories are the only values; frontend unchanged)
**And** the job's finish log line adds per-source counts by `category_by`, and a DEBUG line per article carries `news_id`, `category` and `category_by`.

**Given** the analysis pipeline (D-419)
**When** this story is done
**Then** no prompt, schema or Claude call has been added or changed; the category is final at ingest.

---

## Epic 6: AI impact analysis with cost controls

Every new article gets a Claude analysis within 5 min (p90) once the owner enables AI, inside a hard USD daily budget, with every call ledgered.

**Owner gate:** Stories 6.1–6.5 and 6.7 are built and tested **without spending** (fake Claude via `httptest`; AI disabled by default). **Story 6.6 is 🚦 GATED on ⏳ D-040 (`CLAUDE_MODEL`), ⏳ D-041 → D-067 (`CLAUDE_DAILY_BUDGET_USD`) and ⏳ D-047 (create `ANTHROPIC_API_KEY`)**. Also depends on the Story 1.4 outcome (Path A/B, D-071). ⏳ D-058 (SET ticker list) keeps its default (format check only).

### Story 6.1: Analysis prompt and output schema as versioned code

As the owner,
I want the analysis prompt and its JSON schema embedded and versioned,
So that every analysis can be tied to the exact prompt that produced it (NFR-AI01, AI02).

**Implements:** D-015 🔁 D-040 (prompts part), D-036, D-069, D-419, D-425 · **Requirements:** FR-A01, A05, NFR-AI01

**Acceptance Criteria:**

**Given** `internal/domain/prompts/analysis.md`
**When** it is created
**Then** it carries over v1 `SYSTEM_PROMPT` constraints (2–4 sentence plain-language summary, no price predictions, no security-specific recommendations) adapted for structured output, and is embedded with `//go:embed`
**And** it asks for a concise, to-the-point summary (owner input D-422 → D-425): 2–4 short sentences in plain words, the first saying what happened and the next why it matters for investors, no filler, hedging boilerplate, restating the headline or disclaimers (the frontend adds the disclaimer), target ≤ 400 characters for English; a `prompts_test.go` case asserts these rules are present in the prompt text. The schema keeps no length keyword (D-425).

**Given** `analysis.schema.json`
**When** it is reviewed
**Then** it requires `summary` (string), `affected_sectors` (array, items enum = the catalog sector list, maxItems 3), `affected_stocks` (array of strings, maxItems 5), `sentiment` (enum of the union), with `additionalProperties: false`
**And** `prompts_test.go` asserts the schema's sector enum equals `domain` catalog sectors exactly (single home, D-036) and the sentiment enum equals the union
**And** the schema has no `category` field: the article's category is final at ingest (Story 5.7) and the analysis does not assign or confirm it (D-419).

**Given** `prompts.Version(name)` and `prompts/versions.json`
**When** any prompt or schema file changes
**Then** that prompt's hand-set version is bumped and its recorded sha256 updated (D-097); `prompt_version` is stored on analysis, brief and theme rows
**And** `prompts_test.go` fails with a "bump the prompt version" message when a prompt's `.md` + `.schema.json` hash no longer matches `versions.json`.

### Story 6.2: Pure Claude client — chosen structured-output path and outcome mapping

As the owner,
I want one small package that turns (prompt, input) into a validated result, token usage and an outcome,
So that Claude behaviour is testable without the network and without budget logic (D-056).

**Implements:** D-056, D-060, D-070, D-071 (path from Story 1.4), D-072, D-055 🔁 · **Requirements:** FR-A01, AR15

**Acceptance Criteria:**

**Given** `internal/ai/client.go` (the only importer of the Anthropic SDK)
**When** it is constructed
**Then** SDK retries are 0, the per-call HTTP timeout is 60 s, `CLAUDE_EFFORT` (default `medium`) is sent explicitly, and `max_tokens` is 4 000 (analysis) / 8 000 (brief, themes), doubled when the payload flag `retry_with_more_tokens` is set
**And** only the path recorded by Story 1.4 is implemented (Path A or Path B); the system prompt is marked cacheable.

**Given** content longer than `CLAUDE_MAX_INPUT_CHARS` (12 000)
**When** input is prepared
**Then** it is cut at the last paragraph boundary before the limit, else the last sentence boundary, and `input_truncated` / `input_original_chars` are returned (table tests incl. Thai text without spaces).

**Given** fake Claude responses (httptest)
**When** the client parses them
**Then** the outcomes map exactly per the architecture: `refusal` → refused (permanent); `max_tokens` → truncated (caller decides RetryWith/Permanent); HTTP 429/529/`overloaded_error` → overloaded with Retry-After (default 60 s, max 15 min); network/timeout/other 5xx → retryable error; other 4xx → permanent; Path B only: no tool call → retryable `no_tool_call`
**And** every result includes token usage (input, output incl. thinking, cache read) and latency, even for failures that reached Claude.

**Given** the test suite
**When** it runs in CI
**Then** no test calls the real API.

### Story 6.3a: AI enablement, price table and `ai_calls` ledger

As the owner who pays,
I want AI to stay off until I set the model and a USD budget, with prices and a ledger table ready for every call,
So that spend can be bounded (Story 6.3b) and is visible to the cent.

**Implements:** D-040, D-041 🔁 D-067, D-064, D-070, D-044 · **Requirements:** NFR-R02, AR16, AR17

**Acceptance Criteria:**

**Given** config
**When** the service boots
**Then** AI is **enabled** only if `CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD` and `ANTHROPIC_API_KEY` are set and `config/claude_prices.json` has an entry for the model; otherwise one WARN at boot says which is missing, and `/ready` and `/internal/stats` report `"ai":"disabled"`
**And** `ANALYSIS_BUDGET_SHARE` (0.8) and `CLAUDE_MAX_INPUT_CHARS` are parsed; `CLAUDE_DAILY_CALL_LIMIT` and `CLAUDE_RPM` do not exist.

**Given** `config/claude_prices.json`
**When** it is reviewed
**Then** it lists input, output and cache-read $/MTok for `claude-opus-5-5`, `claude-sonnet-5-5`, `claude-haiku-5-5` with the source and date of the prices (architecture cost table).

**Given** migration `00007_create_ai_calls.sql`
**When** applied
**Then** `ai_calls` matches the architecture (incl. `cost_usd numeric(10,6)`, `outcome`, index on `created_at`)
**And** the housekeeping job from Story 4.5 now also deletes `ai_calls` older than 90 days (integration test updated).

### Story 6.3b: Budget service — reserve, settle and analysis share

As the owner who pays,
I want every Claude call reserved before it is made and settled from actual usage,
So that daily spend never exceeds my budget and the brief/themes keep their share.

**Implements:** D-041 🔁 D-067, D-070, D-044 · **Requirements:** AR17

**Acceptance Criteria:**

**Given** `service/aibudget.go`
**When** `Reserve(kind, inputChars, retryFlag)` is called
**Then** the estimate is `ceil(system_prompt_chars + input_chars) × in_price + max_tokens(kind, flag) × out_price` (1 char ≈ 1 token), refused if spent-today (Bangkok day, loaded from `ai_calls` at boot, then kept in memory) + reservations + estimate exceeds the budget — or, for `analyze_article`, exceeds `ANALYSIS_BUDGET_SHARE` × budget
**And** `Settle(reservation, usage, outcome)` replaces the reservation by the actual cost and inserts an `ai_calls` row for every call that reached Claude (incl. failures and retries); a reservation released without a call writes nothing.

**Given** `aibudget_test.go`
**When** it runs
**Then** it covers: analysis refused at 80 % while brief still allowed, day rollover at Bangkok midnight, concurrent reserves (race detector), cost computation from usage incl. cache reads, and failed calls counted.

**Given** `/internal/stats`
**When** AI is enabled
**Then** it reports `"ai":"enabled"`, spend today vs budget and vs analysis share.

### Story 6.4: `analyze_article` handler with N2 validation

As a retail investor,
I want each article's analysis to contain a valid summary, sectors, tickers and sentiment,
So that what I read is consistent and never breaks the page.

**Implements:** D-069, D-072, D-058, D-060, D-064 (stale rule), D-056, D-425, D-428 · **Requirements:** FR-A01, A05, A06, NFR-AI02

**Acceptance Criteria:**

**Given** an `analyze_article` job (payload `{"v":1,"news_id":…}`)
**When** it runs (budget already reserved by the lane)
**Then** it returns `Done(stale)` without calling Claude if the article is gone or `published_at < now − NEWS_RETENTION_DAYS`, and `Done(already_analysed)` if an analysis exists with `source='webhook'` or the current `prompt_version`.

**Given** a Claude result
**When** it is validated
**Then** invalid or extra sectors (beyond 3) and invalid or extra tickers (beyond 5; format uppercase letters/digits/dots ≤ 10 chars, plus membership in the OQ-2 list once that list is non-empty) are dropped with a WARN; an empty/whitespace `summary` or a sentiment outside the union → `Permanent` with outcome `invalid_output`
**And** a summary longer than 600 characters (Unicode code points, counted with `utf8.RuneCountInString`) logs one WARN `summary_long` (`news_id`, `chars`) and is stored as returned — no rewrite, no retry, no extra call (D-425 🔁 D-428: character count only, no sentence splitter).

**Given** a valid result
**When** it is stored
**Then** `ai_analyses` is upserted with `source='worker'`, `model`, `prompt_version`, `analysis_at` = server clock, `input_truncated`, `input_original_chars`, and the job returns `Done("analysed")`.

**Given** the outcome mapping
**When** Claude returns truncated / overloaded / retryable / permanent
**Then** the handler returns `RetryWith({"retry_with_more_tokens":true})` (then `Permanent(truncated)` if the flag was set), `Defer(until, deferred_overloaded)`, `Retry`, `Permanent` respectively, and `AIBudget.Settle` is called in every case where Claude was reached.

**Given** `analyze_test.go` with a fake Claude
**When** it runs
**Then** every branch above is covered, and log lines carry `job_id`, `news_id`, `model`, `input_tokens`, `output_tokens`, `cost_usd`, `outcome`.

### Story 6.5: Enqueue analysis on ingest, lane budget deferral and boot backfill

As a retail investor,
I want new articles analysed automatically within minutes, newest first, and still visible while waiting,
So that the feed fills with analysis without anyone pressing a button.

**Implements:** D-064, D-066, D-072 (budget deferral), D-065 · **Requirements:** FR-A02, A03, NFR-P03, R02

**Acceptance Criteria:**

**Given** AI is enabled
**When** `service.News.Ingest` creates an article (worker or webhook path)
**Then** an `analyze_article` job (key `news:<id>:prompt:<version>`, `sort_at = published_at`, max attempts 5) is enqueued and `news_items.analysis_tracked` is set to `true` in the same transaction, and the analysis lane is notified after commit (D-108)
**And** when AI is disabled no job is created (unchanged Epic 3/5 behaviour; test both).

**Given** the analysis lane loop
**When** a worker wants to claim
**Then** it reserves budget first; on refusal it runs the lane-wide budget deferral once (`UPDATE … SET run_at = <next Bangkok midnight> + random()*interval '10 minutes', deferrals = deferrals + 1, outcome='deferred_budget' WHERE lane='analysis' AND status='queued' AND run_at < <midnight>`) and goes back to waiting; the timer then arms after midnight.

**Given** a boot with AI enabled
**When** startup runs
**Then** one query enqueues `analyze_article` for every article within retention without analysis (idempotent keys), so the newest are analysed first; it does **not** set `analysis_tracked`, so backfilled articles never enter the 5-min metric (D-108).

**Given** `/internal/stats`
**When** it is called
**Then** it fills `articles.analysed_24h` and `articles.analysed_within_5m_pct_24h` / `_7d` exactly as defined in the architecture's pinned stats body (D-108): population = `analysis_tracked = true`, `created_at ∈ [now − window, now − 5 min)`, excluding webhook-sourced analyses; hit = worker analysis with `ai_analyses.created_at − news_items.created_at ≤ 5 min`; unanalysed/dead/refused = miss; empty population → `null`
**And** an integration test with a fixed clock covers: a hit, a miss, an article younger than 5 min (excluded), a backfilled article (excluded), an article ingested while AI was disabled (excluded).

**Given** integration tests with a fake Claude
**When** they run
**Then** they prove: webhook ingest → analysis stored and visible in `GET /news/{id}`; budget exhausted → all due analysis jobs moved past midnight and zero further DB calls before then (counting store); boot backfill enqueues only unanalysed in-retention articles; an overload `Defer` does not consume an attempt.

### Story 6.6: 🚦 GATED — Live AI enablement and sentiment spot check

As the owner,
I want to switch AI on with my chosen model and budget and verify quality and cost on real articles,
So that I know what I am paying for before any user sees it.

**Gate:** ⏳ D-040 (model), ⏳ D-041/D-067 (daily budget value), ⏳ D-047 (create `ANTHROPIC_API_KEY`). Uses the local or staging environment; production is Epic 8.

**Implements:** D-040, D-067, D-071 (live confirmation if not yet done), D-087, D-425 · **Requirements:** FR-A01, A02, NFR-AI02, NFR-P03

**Acceptance Criteria:**

**Given** the owner has set `CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD` and `ANTHROPIC_API_KEY` locally
**When** the service starts and articles are ingested (real sources if 5.4 is done, else webhook backfill of ≥ 20 real articles)
**Then** analyses appear in the frontend, `ai_calls` shows real token counts and costs, and `/internal/stats` shows spend vs budget.

**Given** the reservation estimate (1 char ≈ 1 token)
**When** a day of calls is compared with actual `usage`
**Then** the observed chars-per-token ratio for English and Thai content is recorded in the story file (the architecture flags it as unmeasured).

**Given** `docs/ai-quality-checklist.md`
**When** the owner runs the NFR-AI02 spot check on a random 20-item sample
**Then** the result (incorrect sentiment count, model, `prompt_version`) is recorded; ≥ 15 % wrong blocks Epic 9 until the prompt is fixed (new `PROMPT_VERSION`) and re-checked
**And** the same 20 summaries are checked for concision (D-425): the count over 600 characters (as the `summary_long` WARN) and the count with filler, a restated headline or more than 4 sentences (judged by the owner) are recorded; more than 3 of 20 → revise the prompt (new `PROMPT_VERSION`) and re-check before Epic 9.

**Given** Story 1.4 left the live structured-output confirmation open
**When** this story runs
**Then** the confirmation is recorded in the decision log.

### Story 6.7: Debugging guide — Epic 6 chapter (AI pipeline and cost)

As the owner,
I want to trace one article's analysis and every cent it cost,
So that I can explain any "pending forever" article or unexpected bill.

**Implements:** D-031, D-051 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 6 chapter
**When** the owner reads it
**Then** it traces `news_id` from the ingest log → `analyze_article` job → reservation → Claude call → validation WARNs → `ai_analyses` upsert → `ai_calls` row, with each log line and its fields, and explains AI enabled/disabled states and how to switch.

**Given** the SQL section
**When** the owner needs it
**Then** it has queries for: today's spend by kind and model (Bangkok day), cost per analysed article, calls by outcome, articles pending > 5 min with their job status, % analysed within 5 min, deferred analysis jobs and their `run_at`, analyses by `prompt_version` (for the spot check).

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: AI disabled (which variable is missing / model not priced), budget exhausted (deferred to midnight — expected), refusal (stays pending; UX-DR7 gap), truncation (`retry_with_more_tokens`), overloaded deferrals and `deferral_limit`, `invalid_output`, dropped sectors/tickers WARNs, structured-output parse errors, wrong API key (401 → permanent), and the at-least-once duplicate call after a crash.

---

## Epic 7: Daily brief and market themes

A daily brief and a fresh set of themes are generated each morning at the configured Bangkok time.

**Owner gate:** Stories 7.1, 7.2 and 7.4 are built and tested with a fake Claude. **Story 7.3 is 🚦 GATED on ⏳ D-040 and ⏳ D-041/D-067** (same as 6.6). ⏳ D-054 (PRD OQ-3 weekend/holiday rule) keeps its default: skip on zero input, previous brief remains the fallback.

### Story 7.1: `daily_brief` job

As a working professional,
I want a brief generated once per Bangkok day at the configured time from the preceding 24 hours of analysed news,
So that the home page has a fresh overview every morning.

**Implements:** D-054, D-064, D-069, D-070, D-067 · **Requirements:** FR-D01, D04, D05, NFR-AI01, R01

**Acceptance Criteria:**

**Given** `prompts/daily_brief.md` and `daily_brief.schema.json`
**When** they are embedded
**Then** the schema requires `overall_sentiment` (union), `key_developments` (3–5 strings), `opportunities` (0–5), `risks` (0–5), `additionalProperties: false`, covered by the `PROMPT_VERSION` hash test.

**Given** AI is enabled
**When** the scheduler reaches `DAILY_BRIEF_AT` (default 07:00 Bangkok)
**Then** a `daily_brief` job (default lane, key `date:<Bangkok date of slot>`, max attempts 5) is enqueued; when AI is disabled the slot passes without a job (AI-gated schedule from Story 4.4).

**Given** the job runs
**When** the slot date is before yesterday (Bangkok)
**Then** it returns `Done(stale)` without calling Claude.

**Given** analysed articles with `published_at ∈ [slot − 24 h, slot)`
**When** there are none
**Then** `Done(skipped_no_input)`, and `GET /daily-brief/` keeps serving yesterday's brief as fallback
**And** otherwise the handler reserves from the non-analysis budget share (refused → `Defer` to next Bangkok midnight + stagger), calls Claude, drops extra items beyond 5 with WARN, treats fewer than 3 developments or a sentiment outside the union as `Permanent(invalid_output)`, and upserts `daily_briefs` by `brief_date` with server `generated_at`, `model` and the brief prompt's `prompt_version` (D-097).

**Given** `brief_test.go` with a fake Claude and `clock.Fixed`
**When** it runs
**Then** it covers the slot window, the stale rule, skip on no input, re-run idempotency (same `brief_date` updated, not duplicated), the budget-share deferral, and that `GET /daily-brief/` returns the new brief with `is_fallback:false`.

### Story 7.2: `cluster_themes` job — replace the active set

As an active investor,
I want themes regrouped every morning from the last 48 hours of analysed news,
So that the Trends view reflects the current narrative.

**Implements:** D-039, D-054, D-064, D-069 · **Requirements:** FR-T01, T02, T04, NFR-AI01

**Acceptance Criteria:**

**Given** `prompts/themes.md` and `themes.schema.json`
**When** they are embedded
**Then** the schema asks for groups with `name`, `description`, `overall_sentiment` (union) and constituent article ids from the provided input set; covered by the `PROMPT_VERSION` hash test.

**Given** AI is enabled
**When** the scheduler reaches `THEMES_AT` (default 07:00 Bangkok)
**Then** a `cluster_themes` job (default lane, key `date:<Bangkok date>`, max attempts 5) is enqueued independently of the brief; AI-disabled → no job.

**Given** the job runs with analysed articles published in the 48 h before the slot
**When** the result is validated
**Then** ids not in the input set are dropped (WARN), groups with < 2 members are discarded, groups are truncated to 8 members, and `article_count`, `last_article_at` (max constituent `published_at`), `created_at` are computed by the server, and every new theme row stores `model` and the themes prompt's `prompt_version` (D-097)
**And** a run with ≥ 1 valid group inserts the new themes and sets `superseded_at` on all previously active themes in **one transaction**; a run with zero valid groups supersedes nothing; stale slot and zero input follow the same rules as the brief.

**Given** `themes_test.go` and an integration test
**When** they run
**Then** they prove: previously active themes return 410 after a successful run; a zero-group run leaves them active; `GET /trends/` orders the new themes by `last_article_at`; re-running the same slot is idempotent.

### Story 7.3: 🚦 GATED — Live brief and themes run

As the owner,
I want to see a real brief and real themes produced from my analysed articles,
So that I can judge quality and cost before deployment.

**Gate:** ⏳ D-040, ⏳ D-041/D-067 (and 6.6 done).

**Implements:** D-054, D-039 · **Requirements:** FR-D01, T01

**Acceptance Criteria:**

**Given** AI enabled locally with ≥ 24 h of analysed articles (or a backfilled set)
**When** the owner triggers the 07:00 slot via `/internal/tick` with the clock at the slot (or waits for it)
**Then** a brief and a set of themes appear in the frontend, `ai_calls` shows their cost, and the costs are compared with the architecture's estimate in the story file.

**Given** the outputs
**When** the owner reviews them
**Then** the brief has 3–5 plain-language developments and the themes have 2–8 constituents each; any quality issue becomes a prompt change with a new `PROMPT_VERSION`.

### Story 7.4: Debugging guide — Epic 7 chapter (brief and themes)

As the owner,
I want to know why today's brief or themes are missing or odd,
So that the home page problem "Today's brief is being prepared" all day can be diagnosed in minutes.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 7 chapter
**When** the owner reads it
**Then** it traces the 07:00 slot → `schedule_runs` → `daily_brief` / `cluster_themes` jobs → input window query → Claude → upsert / replace-set, with log lines and fields, and explains the Bangkok slot date vs UTC.

**Given** the SQL section
**When** the owner needs it
**Then** it has queries for: briefs by date, the input set the brief would use for a given slot, the current active themes and the ones superseded by the last run, theme constituents, and the jobs for a given Bangkok date.

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: `skipped_no_input` (weekend/holiday, D-054), `stale`, AI-gated slot passed while AI was disabled, budget share exhausted by analysis, `invalid_output` (fewer than 3 developments), all themes 410 after a run (expected supersede), zero-group run, and how to re-run a day's brief safely (re-queue the job; idempotent by `brief_date`).

---

## Epic 8: Free-tier production deployment

v2 runs in production on the owner-approved free host with Neon.

**Owner gate:** Story 8.1 needs no decision. **Stories 8.2–8.4 are 🚦 GATED on ⏳ D-045** (host: Fly.io billing/card terms confirmed, or Render's degraded mode explicitly accepted), **⏳ D-022** (Neon sign-up) and **⏳ D-047** (create secrets). If Render is chosen, FR-N01 and FR-A02/NFR-P03 are knowingly not guaranteed.

### Story 8.1: Production container image

As the owner,
I want a small, non-root container that runs anywhere,
So that the host choice stays reversible.

**Implements:** D-045 (host-agnostic), D-084 · **Requirements:** AR23

**Acceptance Criteria:**

**Given** `backend-go/Dockerfile`
**When** it is built
**Then** it is multi-stage (`golang:1.27` → `gcr.io/distroless/static` non-root), `CGO_ENABLED=0`, `-trimpath`, version injected via `-ldflags "-X main.version=$(git describe)"`, and the image contains only the binary (prompts, migrations, legacy JSON and default config are embedded).

**Given** the image
**When** it is run locally with docker compose Postgres and no AI vars
**Then** it migrates, serves `/health` and `/ready`, shows `"ai":"disabled"`, and stops cleanly on `docker stop` within 20 s
**And** `make docker` builds it and CI builds it (no push).

### Story 8.2: 🚦 GATED — Neon project and deployment runbook

As the owner,
I want the production database set up exactly as the architecture's budget assumes,
So that the free tier lasts the month.

**Gate:** ⏳ D-022 (Neon sign-up by the owner).

**Implements:** D-022, D-048, D-053 · **Requirements:** AR23, AR24

**Acceptance Criteria:**

**Given** `docs/deployment-v2.md`
**When** the owner follows it
**Then** it covers creating the Neon project (Postgres 18, `aws-ap-southeast-1`, compute min = max = 0.25 CU), obtaining the pooled (`DATABASE_URL`) and direct (`DATABASE_URL_DIRECT`) strings with `sslmode=require`, and where they are stored (host secret store only)
**And** the dev agent performs no sign-up and handles no secret values.

**Given** the owner has created the project
**When** `ask migrate up` is run against it from the owner's machine
**Then** all migrations apply and `ask migrate status` shows them.

### Story 8.3: 🚦 GATED — Deploy to the chosen host

As the owner,
I want v2 running on the free host with secrets, health checks and the scheduler,
So that the pipeline runs without my laptop.

**Gate:** ⏳ D-045 (host), ⏳ D-047 (secrets), 8.2 done.

**Implements:** D-045, D-021 🔁, D-047, D-059 (not yet — frontend unchanged here) · **Requirements:** FR-N01, A02, NFR-P03, AR23

**Acceptance Criteria:**

**Given** the owner's host choice is recorded
**When** the deployment config is added (`backend-go/fly.toml` for Fly.io, or Render settings in `docs/deployment-v2.md` plus `.github/workflows/tick.yml` calling `POST /internal/tick` at the FR-N01 cadence for Render)
**Then** exactly one instance runs, the health check uses `/ready`, secrets come from the host's store, and `tick.yml` is created **only** for Render.

**Given** the deployed service with AI disabled
**When** the owner checks it
**Then** `/health`, `/ready`, `/internal/stats` respond, scheduled ingest runs (if 5.4 is done) and logs are readable in the host's log viewer with `request_id`/`job_id`.

**Given** the owner then enables AI in production (values from 6.6)
**When** the first slots run
**Then** analyses appear and `/internal/stats` shows `articles.analysed_within_5m_pct_24h` (only `analysis_tracked` articles; the enable-time backfill is excluded by construction, D-108).

**Given** `docs/deployment-v2.md`
**When** the story is complete
**Then** it documents deploy, rollback to the previous image, secret rotation steps (owner-performed), and the one-instance rule.

### Story 8.4: 🚦 GATED — First-week cost and capacity measurement

As the owner,
I want the Neon and Claude consumption measured after 7 days,
So that I know the free tier and my budget hold, before real users arrive.

**Gate:** 8.3 done and 7 days elapsed.

**Implements:** D-053, D-064 🔁 recount, D-065 · **Requirements:** AR24, NFR-P01, NFR-P03

**Acceptance Criteria:**

**Given** 7 days in production
**When** the owner reads Neon consumption and `ai_calls`
**Then** the story file records projected CU-h/month, Claude $/month, % analysed within 5 min (7 d), and cold-start latency of the first read after scale-to-zero.

**Given** the projection exceeds 70 CU-h/month
**When** the levers are applied
**Then** unexpected wake sources (non-frontend callers of data endpoints) are investigated first; reducing off-hours ingest below "every 2 h" is **not** done without a new owner decision (FR-N01).

### Story 8.5: Debugging guide — Epic 8 chapter (production)

As the owner,
I want to debug production the same way I debug locally,
So that a 03:00 failure does not need anyone else.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 8 chapter
**When** the owner reads it
**Then** it explains: reading host logs and filtering by `request_id`/`job_id`, connecting `psql` to Neon (direct URL) safely, running the job SQL from earlier chapters in production, using `/internal/stats` and `/internal/tick` with the token, and redeploy/rollback.

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: Neon cold start (slow first request, `/ready` 503 briefly), Neon compute quota exhausted, migration lock on deploy, container crash loop (config error at boot), instance asleep (Render) and missed ticks, two instances accidentally running (lease rule broken), clock/timezone in the container (tzdata embedded), and secret missing after a redeploy.

---

## Epic 9: Cut-over to v2

Real users see v2 data, with a documented rollback; v1 stays in the repository as history.

**Owner gate:** 🚦 **⏳ D-089 (cut-over go/no-go)**, plus D-045, D-040/D-041 and D-023 decided and Epics 1–8 done. Deleting v1 or n8n artifacts is **not** part of this epic (owner decision). D-026 is confirmed by D-403: the chat feature is removed from v2 scope.

### Story 9.1: Pre-cut-over verification

As the owner,
I want production v2 checked against the v1 contract and the PRD's quality bars,
So that switching the frontend is a non-event for users.

**Implements:** D-046 🔁 D-073, D-059 · **Requirements:** NFR-AI02, success metrics (≥ 90 % analysed within 5 min, error-state rate)

**Acceptance Criteria:**

**Given** the deployed v2
**When** a smoke script (`backend-go/scripts/smoke.sh <base-url>`) runs
**Then** it checks status codes and key sets for every frontend route (`/news/`, each category, a detail, 404, `/news/categories`, `/daily-brief/`, `/trends/`, a theme or 404, `/market/*`) and the 307 redirects, failing on any structural difference from the fixtures' shapes.

**Given** the NFR-AI02 spot check from 6.6
**When** this story is checked
**Then** a result under 15 % incorrect exists for the **current** `CLAUDE_MODEL` and `PROMPT_VERSION`; if either changed since, the check is re-run.

**Given** `/internal/stats` over the last 7 days
**When** reviewed
**Then** `articles.analysed_within_5m_pct_7d` (D-108 definition: tracked articles only, backfill and AI-disabled periods excluded) ≥ 90 % (always-on host) or the owner has explicitly accepted the shortfall (Render), and the result is recorded.

### Story 9.2: 🚦 GATED — Frontend preview and production rebuild against v2

As a retail investor,
I want the site to switch to v2 without any visible change except fresher, persistent data,
So that I keep my morning routine.

**Gate:** ⏳ D-089.

**Implements:** D-059, D-026 · **Requirements:** AR25, UJ-1, UJ-2, UJ-3

**Acceptance Criteria:**

**Given** a frontend preview deployment built with `NEXT_PUBLIC_API_URL` = the v2 URL (no frontend code change; `NEXT_PUBLIC_N8N_CHAT_URL` empty)
**When** the owner walks through UJ-1 (morning brief), UJ-2 (energy impact check on mobile width) and UJ-3 (sector sweep via Trends)
**Then** each journey works, and the checklist with results is recorded in the story file.

**Given** the preview is approved
**When** the production frontend is **rebuilt and redeployed** with the new value
**Then** production pages load from v2 (verified by `X-Request-ID` appearing in v2 logs for frontend requests).

**Given** a problem after cut-over
**When** rollback is needed
**Then** the documented rollback (rebuild the frontend with the v1 URL; v1 backend left running until the owner retires it) is executed within one deploy.

### Story 9.3: Documentation at cut-over

As the owner (and future reviewers of my portfolio),
I want the repository docs to describe the system that is actually running,
So that the v1 → v2 story is clear and nothing misleads.

**Implements:** D-001, D-032, D-059 · **Requirements:** —

**Acceptance Criteria:**

**Given** `docs/architecture.md`, `README.md`, `docs/api.md`, `docs/README.md`
**When** updated
**Then** they state that v2 (`backend-go/`) is the live backend, link `architecture-v2.md` and `docs/deployment-v2.md`, keep v1 content as a clearly labelled historical section, and `docs/api.md` contains the final v2 section (machine and operator routes, dropped webhooks, D-047/D-049 behaviour changes).

**Given** v1 `backend/`, `docs/n8n-setup.md` and v1 planning artifacts
**When** this story completes
**Then** none of them is deleted or rewritten (retirement is an owner decision, listed in the hand-off).

### Story 9.4: Debugging guide — Epic 9 chapter (cut-over and rollback)

As the owner,
I want the guide to cover the live system end to end and the rollback path,
So that the guide is the single place I go when something breaks.

**Implements:** D-031 · **Requirements:** AR26

**Acceptance Criteria:**

**Given** the Epic 9 chapter
**When** the owner reads it
**Then** it explains how to tell whether a frontend request reached v2 (request ids, host logs), why changing `NEXT_PUBLIC_API_URL` requires a rebuild (build-time inlining, D-059), the rollback procedure step by step, and an end-to-end "one article's life" walkthrough linking the earlier chapters.

**Given** the failure catalogue
**When** something goes wrong
**Then** it covers: frontend still calling v1 (stale build), CORS errors from the production frontend origin (`ALLOWED_ORIGINS`), ISR serving stale pages for up to 60 s (expected), and data visible in v1 but not v2 (v1 was in-memory; v2 starts empty — expected, no migration of v1 data).

---

## Final Validation (step 4)

- **FR coverage:** every PRD FR and NFR appears in the coverage map; frontend-only ones (FR-A04, FR-UX01, FR-UX04 mapping, FR-UX06 ISR, NFR-P02, NFR-C01, NFR-C02, NFR-ACC01) are marked unaffected. Partial/conditional coverage is explicit: FR-N04 (r1/r2: same-language near-duplicates on the RSS path via Story 5.6, D-404/D-428; cross-language and heavy rewording are known limits, D-416), FR-A01 tickers (⏳ D-058), FR-D03 weekend rule (⏳ D-054), FR-N01/FR-A02/NFR-P03 (only on an always-on host, ⏳ D-045). UX-DR7 has no story by design (contract gap).
- **Starter template:** none (D-007); Story 1.1 is the hand scaffold.
- **Tables created when first needed:** content tables in Epic 2 (one story each), `jobs`/`schedule_runs` in 4.1, `ai_calls` in 6.3a — migration numbers 00001–00007 match the architecture's file list.
- **No forward dependencies:** checked story by story. Extension points are introduced before they are used (budget hook in 4.2 used in 6.5; AI-gated schedules in 4.4 used in 7.1/7.2; housekeeping extended in 6.3). Ingest in Epics 3 and 5 is correct on its own because AI is disabled until Epic 6.
- **Epic independence:** each epic delivers a working, testable increment on top of the previous ones; no epic needs a later one to function.
- **File churn:** `service/news.go` is touched in Epics 2, 3, 5 and 6 — accepted: each epic adds one clearly separated capability (read, webhook ingest, scheduled ingest, enqueue analysis) and the owner gates sit between them, so consolidation would put a gate inside an epic.
- **Debugging guide:** the last story of every epic (1.6, 2.8, 3.4, 4.8, 5.5, 6.7, 7.4, 8.5, 9.4) updates `docs/debugging-guide-go.md`; 1.6 also creates the skeleton.
