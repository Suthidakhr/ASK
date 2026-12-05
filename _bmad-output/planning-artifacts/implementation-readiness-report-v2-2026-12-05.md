---
stepsCompleted: [1, 2, 3, 4, 5, 6]
workflow: 'bmad-check-implementation-readiness'
mode: 'autonomous (orchestrator on owner behalf; decisions D-103, D-104 in decision-log-v2.md)'
scope: 'ASK v2 (Go backend) only'
documentsIncluded:
  prd: '_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md'
  ux:
    - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/DESIGN.md'
    - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/EXPERIENCE.md'
  architecture: '_bmad-output/planning-artifacts/architecture-v2.md (r3.1)'
  epics: '_bmad-output/planning-artifacts/epics-v2.md (9 epics, 51 stories)'
  agentRules: '_bmad-output/project-context-v2-go.md'
  decisions: '_bmad-output/planning-artifacts/decision-log-v2.md (D-001…D-102 at assessment time)'
documentsExcluded:
  - '_bmad-output/planning-artifacts/architecture.md (v1, historical)'
  - '_bmad-output/planning-artifacts/epics.md (v1, historical)'
  - '_bmad-output/planning-artifacts/implementation-readiness-report-2026-06-20.md (v1, historical)'
  - '_bmad-output/project-context.md (v1 rules; governs frontend/ and v1 backend/ only per D-075)'
assessor: 'Claude (BMAD readiness workflow, autonomous mode)'
date: '2026-12-05'
verdict:
  epics_1_4: 'READY WITH CONDITIONS'
  epics_5_9: 'NOT READY (blocked by owner gates; the ungated build stories can follow Epic 4 once the conditions below are met)'
---

# Implementation Readiness Assessment Report

**Date:** 2026-12-05
**Project:** ASK — v2 (Go backend)

---

## 1. Document Discovery

### Inventory

| Type | Selected for v2 | Other files found | Resolution |
|---|---|---|---|
| PRD | `prds/prd-ASK-2026-06-20/prd.md` (whole, 333 lines) | none | Only PRD. v2 keeps the WHAT and changes the HOW (D-005). |
| UX | `ux-designs/ux-ASK-2026-06-20/DESIGN.md`, `EXPERIENCE.md` | `review-accessibility.md`, `review-compliance.md`, `review-rubric.md` in the same folder | Review files are v1 UX reviews; not needed because the v2 frontend does not change. |
| Architecture | `architecture-v2.md` (r3.1, 973 lines) | `architecture.md` (v1) | **Duplicate. Chose v2**, as instructed. v1 is a historical record (D-001). |
| Epics | `epics-v2.md` (1,676 lines) | `epics.md` (v1) | **Duplicate. Chose v2**, as instructed. |
| Agent rules | `project-context-v2-go.md` | `project-context.md` (v1). The skill's `persistent_facts` glob loads it automatically. | v1 rules apply only to `frontend/` and v1 `backend/` (D-075). For `backend-go/` they were used only to check the carry-over list. |
| Decisions | `decision-log-v2.md` | — | Next free ID at assessment time: D-103. |

No sharded copies were found. No required document is missing.

### Environment facts checked (relevant to starting Epic 1)

- **No Go toolchain on this machine** (`go`, `golangci-lint`, `sqlc` not on PATH). Docker 29.2.1 is installed.
- Default `python3` is 3.14. v1 pins `pydantic==2.9.2`, and its `pydantic-core` has no 3.14 wheels. The existing `backend/venv` uses **Python 3.13**, so Story 1.5's throwaway virtualenv should use 3.13.
- `backend/app/main.py` has an **uncommitted** change (the `ALLOWED_ORIGINS` env parsing that v2 says it copies). Fixtures recorded in Story 1.5 would come from an uncommitted v1 revision.

---

## 2. PRD Analysis

### Functional Requirements (29)

| ID | Requirement (PRD §6, full sense) |
|---|---|
| FR-N01 | Collect financial news from curated trusted sources on a schedule: at least every 30 min during market hours (09:00–18:00 Bangkok), at least every 2 h outside market hours. ("via n8n workflows" is a v1 detail, per D-005.) |
| FR-N02 | Store each item with non-nullable headline, source name, source URL, timezone-aware publication timestamp, category tag and raw content body. Source name and URL survive the whole pipeline to the UI. |
| FR-N03 | Each item has exactly one primary category: Global Markets, Thai Stocks, Technology, Energy or Macroeconomics. |
| FR-N04 | Deduplicate by URL and content hash. Duplicate articles from different sources do not appear as separate items. |
| FR-N05 | Items with a publication timestamp older than 7 days do not appear in the main feed. The threshold is configurable in the backend. |
| FR-N06 | Every feed view shows "Last updated". If the newest item in a category is older than 60 min during market hours, a staleness warning is shown. |
| FR-A01 | For every item, generate: a 2–4 sentence plain-language summary, 0–3 affected sectors with standard labels, 0–5 affected stocks/indices as tickers, and a sentiment of exactly "bullish", "bearish" or "neutral". |
| FR-A02 | Analysis runs automatically within 5 min of ingestion (p90). |
| FR-A03 | Before analysis completes, the UI shows headline, source and timestamp with "Analysis pending". The article is never hidden. |
| FR-A04 | Every surface that shows AI analysis includes the fixed disclaimer. It cannot be removed by a prop, flag or configuration. |
| FR-A05 | Sentiment is typed as the union at every layer. No free-form strings. |
| FR-A06 | The analysis timestamp is shown. Analysis older than 24 h shows a staleness indicator. |
| FR-A07 | Analysis always shows the source headline and a link. It never appears detached from its source. |
| FR-T01 | On a schedule, group related items into named themes: name, 2–3 sentence description, 2–8 constituent items with analysis, and overall sentiment. |
| FR-T02 | The Trends view shows all active themes, ordered by the recency of their newest constituent. |
| FR-T03 | A theme can be expanded to show all constituents with their summaries and sentiment. |
| FR-T04 | Themes older than 48 h with no new constituent are archived and removed from the primary Trends view. |
| FR-D01 | One Daily Brief per calendar day: overall sentiment, 3–5 key developments, notable opportunities and notable risks. |
| FR-D02 | The Daily Brief is the primary entry point at the top of the home page and always shows the current day's brief. |
| FR-D03 | Before today's brief exists, the previous day's brief stays visible with a date label and "Today's brief is being prepared". |
| FR-D04 | The brief is generated at a fixed, configurable daily time (default 07:00 Bangkok). |
| FR-D05 | The brief shows its generation timestamp and the brief disclaimer. |
| FR-UX01 | Primary navigation: Home, News, Trends, About/Disclaimer. |
| FR-UX02 | News can be filtered by the five categories. The default shows all, newest first. |
| FR-UX03 | Each list item shows headline, source, relative time, category and a sentiment badge. |
| FR-UX04 | Sentiment colours (green/red/gray) are enforced at the data layer, not by CSS convention. |
| FR-UX05 | The detail view shows headline, source with link, published time, summary, sectors, stocks, sentiment, analysis time and disclaimer. |
| FR-UX06 | Data freshness is surfaced. Anything not updated within the ISR window (60 s) shows a staleness state. |
| FR-UX07 | Error states are never empty or silent: an explicit, timestamped "Data currently unavailable" message. An empty feed is never shown without explanation. |

### Non-Functional Requirements (14)

| ID | Requirement |
|---|---|
| NFR-P01 | Home page LCP < 2.5 s on broadband (desktop, Chrome). |
| NFR-P02 | The feed refreshes via ISR within 60 s of new backend content. |
| NFR-P03 | The analysis pipeline completes within 5 min of ingestion at p90. |
| NFR-R01 | Ingestion endpoints are idempotent under duplicate delivery (payload hash or event ID). |
| NFR-R02 | Graceful degradation when AI is delayed: items stay accessible with "Analysis pending", not an error. |
| NFR-R03 | The app stays usable if any single category feed is unavailable. |
| NFR-D01 | Source attribution is non-nullable at every pipeline layer. |
| NFR-D02 | Numbers get an `isFinite()` guard before display. `NaN` never reaches the DOM. |
| NFR-D03 | API datetimes are timezone-aware UTC. The frontend converts to Bangkok time. |
| NFR-AI01 | The AI system prompt is version-controlled application code. |
| NFR-AI02 | A manual sentiment spot check (< 15 % wrong on 20 items) is run before public launch. |
| NFR-C01 | Every AI-content component shows the disclaimer. This cannot be overridden. |
| NFR-C02 | The About/Disclaimer page states scope, sources, limitations and non-advisory status. |
| NFR-ACC01 | WCAG 2.1 AA contrast, with a non-colour indicator alongside sentiment colour. |

### Additional Requirements and Constraints

- **Open questions with PRD-stated deadlines:**
  - OQ-1 (source list) says "Must resolve before development".
  - OQ-2 (SET ticker list) says "Must resolve before AI pipeline".
  - OQ-3 (holidays/weekends) and OQ-5 (auth) say "before launch".
  - v2 relaxes OQ-1 and OQ-2 to "before the gated story" (D-085). That is a sensible reading for a backend rewrite, but it changes a PRD-stated precondition, so **the owner should accept it explicitly at the approval gate** (see §6).
- **Success metrics that v2 must be able to measure:**
  - ≥ 90 % of articles analysed within 5 min.
  - < 5 % of page loads show an error state.
  - < 15 % wrong sentiment.
- **Constraints from outside the PRD** (orchestrator §5, D-002…D-004): Go, unchanged frontend serving the v1 contract, Neon free tier, free hosting, owner-paid Claude.

### PRD Completeness Assessment

The PRD is clear and numbered, and it is sufficient for v2 because v2 reinterprets only HOW. Its weak points carry over to v2:
- OQ-1, OQ-2 and OQ-3 are still open.
- "Market hours" ignores Thai public holidays.
- The PRD says "English (MVP)", but the v1 contract and seed content are Thai. This is a known v1 reality and not a v2 issue.

---

## 3. Epic Coverage Validation

### Coverage Matrix

I checked each claim in the epics' FR Coverage Map against the story ACs.

| FR | Claimed coverage | Verified in story ACs | Status |
|---|---|---|---|
| FR-N01 | 4.4, 5.3, 8.3 | 4.4 typed schedules and catch-up; 5.3 cadence 09:00–18:30 Mon–Fri / 2 h otherwise | ✓ Covered, **conditional** on an always-on host (D-045). Thai holidays not handled (PRD silent). |
| FR-N02 | 2.3, 3.2, 5.1 | NOT NULL schema, non-pointer DTO fields, webhook 422, RSS skip on missing fields | ✓ |
| FR-N03 | 2.3, 5.1 | category CHECK; one category per source | ✓ (mixed feeds ⏳ D-057) |
| FR-N04 | 3.2, 5.3 | URL, then normalised hash; concurrent-ingest test | ◐ **Partial by design**: near-duplicates are ⏳ D-049 |
| FR-N05 | 2.3, 5.2 | read window `NEWS_RETENTION_DAYS`; ingest freshness filter | ✓ |
| FR-N06 | 2.3 | `last_updated` = newest `published_at` or `null` | ✓ (display is frontend) |
| FR-A01 | 6.1, 6.2, 6.4 | schema enum, N2 drop rules | ◐ Ticker list ⏳ D-058. The **2–4 sentence** length is only prompt-guided; the server checks only "non-empty" (acceptable, but the spot check should look at it). |
| FR-A02 | 4.1–4.3, 6.5, 8.3 | enqueue in the ingest transaction, post-commit wake, metric | ✓ Conditional (host + AI enabled). **The metric definition has a gap (see M-3).** |
| FR-A03 | 2.3, 6.5 | `ai_analysis: null` and both AI-disabled paths tested | ✓ |
| FR-A04 | — | frontend unchanged | ✓ N/A (frontend-only) |
| FR-A05 | 2.2, 2.3, 3.3, 6.1, 6.4 | typed union, CHECK, schema enum, 422 | ✓ |
| FR-A06 | 2.3, 6.4 | server `analysis_at` (worker); caller value (webhook, D-096) | ✓ |
| FR-A07 | 2.3 | analysis only inside `NewsItem` | ✓ |
| FR-T01 | 7.2 | filtering rules, server-computed fields | ✓ |
| FR-T02 | 2.5, 7.2 | ordering by server `last_article_at` | ✓ |
| FR-T03 | 2.5 | `/trends/{id}` with constituents | ✓ |
| FR-T04 | 2.5, 7.2, 4.5 | active filter, 410, supersede, purge | ✓ |
| FR-D01 | 7.1 | schema 3–5 / 0–5 / 0–5 | ✓ |
| FR-D02 | 2.4 | Bangkok "today" | ✓ |
| FR-D03 | 2.4 | yesterday with `is_fallback` | ◐ **Gap on consecutive skipped days (see M-4).** |
| FR-D04 | 4.4, 7.1 | `DailyAt`, `DAILY_BRIEF_AT` | ✓ |
| FR-D05 | 2.4, 7.1 | server `generated_at` | ✓ |
| FR-UX01 | — | frontend | ✓ N/A |
| FR-UX02 | 2.3 | category filter, newest first | ✓ |
| FR-UX03 | 2.3 | DTO fields | ✓ |
| FR-UX04 | 2.2 | unions guaranteed | ✓ (mapping is frontend) |
| FR-UX05 | 2.3 | detail | ✓ |
| FR-UX06 | 2.3–2.6 | true event times | ✓. **Exception:** `/market/overview.last_updated` = "now" (see M-6). |
| FR-UX07 | 2.3–2.6 | 404/410 and `null` vs `[]` | ✓ |

| NFR | Coverage | Status |
|---|---|---|
| P01 | 2.x single indexed queries; 8.4 records cold-start latency | ◐ No AC measures LCP after cut-over (minor; ISR shields most reads) |
| P02 | frontend | ✓ N/A |
| P03 | 4.x, 6.5, 8.3, 8.4, 9.1 | ✓ conditional; metric gap M-3 |
| R01 | 3.2, 3.3, 4.1, 5.3, 7.1, 7.2 | ✓ |
| R02 | 2.3, 6.3, 6.5 | ✓ |
| R03 | 5.3 | ✓ |
| D01 | 2.3, 3.2, 5.1 | ✓ |
| D02 | 2.6 | ✓ (backend side) |
| D03 | 2.2 | ✓ |
| AI01 | 6.1, 7.1, 7.2 | ✓ |
| AI02 | 6.4, 6.6, 9.1 | ✓ |
| C01, C02, ACC01 | frontend | ✓ N/A |

### Missing Requirements

No FR or NFR is untraced. The partial or conditional items are explicit and tied to owner decisions:
- N04 (D-049)
- A01 tickers (D-058)
- N01, A02 and P03 (D-045)
- D03 (D-054, plus gap M-4)

### Coverage Statistics

- Total PRD FRs: 29
- Traced to a story, or justified as frontend-only: 29 (100 %)
  - Backend-scoped FRs with a story: 27
  - Frontend-only, unaffected: 2 (FR-A04, FR-UX01)
- Fully covered: 24. Partial or conditional: 5 (N01, N04, A01, A02, D03).
- NFRs: 14 of 14 traced (4 are frontend-only).

---

## 4. UX Alignment Assessment

### UX Document Status

Found: `DESIGN.md` and `EXPERIENCE.md`. The frontend is unchanged in v2 (D-003), so UX alignment means **the backend keeps every input the UX states depend on**.

### Alignment (UX ↔ PRD ↔ Architecture)

| UX state / rule (EXPERIENCE.md) | Backend input needed | v2 architecture / story | Aligned? |
|---|---|---|---|
| "Analysis in progress" (pending) | `ai_analysis: null` | NFR-R02, 2.3, 6.5 | ✓ |
| Feed staleness 60 min / analysis staleness 24 h | true `published_at` / `analysis_at` | UX-DR3; worker sets `analysis_at` | ✓ |
| "Today's brief is being prepared" | yesterday + `is_fallback:true` | 2.4 | ✓ for 1 day; **✗ after 2+ skipped days** (M-4) |
| Theme archived / not found | 410 / 404 | 2.5 | ✓ |
| "No active themes today. Themes are refreshed daily at 07:00" | `[]` from `/trends/` | 2.5, `THEMES_AT` default 07:00 | ✓ (with AI disabled, the list stays empty indefinitely) |
| Article 404 page | 404 `{"detail":"News not found"}` | 2.3 | ✓ |
| "Analysis unavailable" (permanent error) | needs a field | **no contract field** (UX-DR7) | ✗ Known, logged gap. A refused/dead analysis looks "pending" forever. Contract change = owner decision. |
| Market/sector "unavailable · [timestamp]" | 404 / `[]` | 2.6 | ✓ for snapshot/sectors; **✗ for `/market/overview`**, which serves static mock data with a current timestamp (M-6) |
| No websockets / real-time | — | none built | ✓ |

### Warnings

1. **UX-DR7 gap**: the UX "permanent error" state cannot be reached. This is accepted and documented. It needs an owner/PM decision before launch if it matters.
2. **`/stocks` page fed by static mock data** (M-6). This is a v1 behaviour carried forward for parity, and it contradicts D-025 and the "mock data never reaches production" rule.

---

## 5. Epic Quality Review

### 5.1 Epic structure

| Epic | User value | Independent of later epics | Notes |
|---|---|---|---|
| 1 Go service foundation | 🟡 Operator/owner value only. It is a technical milestone by BMAD standards. | ✓ | Acceptable for a contract-preserving backend rewrite whose first user is the operator. Story 1.1 is the hand scaffold, as the "no starter template" rule (D-007) requires. |
| 2 Frontend reads every page from v2 | ✓ User-visible (the unchanged frontend works on v2) | ✓ | Brownfield integration point (2.7) is present. |
| 3 Secured manual backfill webhooks | ✓ Owner value | ✓ | — |
| 4 Durable job queue, scheduler, operator endpoints | 🟡 Technical milestone | ✓ (uses 3.1's auth chain, which is earlier) | Epic List says "Depends on 1, 2", but **Story 4.6 needs Story 3.1** (machine-route chain). The table is inaccurate, but the order is still valid. |
| 5 Ingestion | ✓ | ✓ | 5.4 gated |
| 6 AI analysis | ✓ | ✓ | 6.6 gated |
| 7 Brief + themes | ✓ | ✓ | 7.3 gated |
| 8 Deployment | 🟡 Operational | ✓ | 8.2–8.4 gated |
| 9 Cut-over | ✓ | ✓ | gated |

### 5.2 Dependency analysis

- **No forward dependencies found in code paths.** Extension points come before their use:
  - budget hook 4.2 → used in 6.5
  - AI-gated schedules 4.4 → used in 7.1 and 7.2
  - housekeeping 4.5 → extended in 6.3
- **Cosmetic forward mention:** Story 4.4 refers to `/internal/tick` (built in 4.6) in prose only; 4.4 does not test it. Harmless.
- **Tables are created when first needed:** 00001/00002 in 2.3, 00003 in 2.4, 00004 in 2.5, 00005 in 2.6, 00006 in 4.1, 00007 in 6.3. ✓

### 5.3 Story quality findings

#### 🔴 Critical

None. No story depends on a later story, no epic needs a later epic, and every FR traces.

#### 🟠 Major (fix before the named story starts)

- **E-1 — D-095 (JSON 404/405) was never put into any story AC.**
  - The epics overview maps it to "1.2 (re-checked by parity in 2.3)". Story 1.2's ACs do not mention the catch-all `/` handler, `GET /{$}`, the `{"detail":"Not Found"}` body or the 405 wrapper.
  - Story 1.5's fixture list has no unknown-path or wrong-method case.
  - Result: an agent following the ACs would ship ServeMux's plain-text 404/405 and still pass.
  - **Blocks 1.2 / 1.5 / 2.3 quality.**
- **E-2 — D-094 (`TRUSTED_PROXY_HEADER` client IP) is missing from Story 3.1's ACs.** The mapping table says 3.1, but the AC only says "per-IP limiter". Behind Fly or Render every client would share one bucket.
- **E-3 — Story 1.5 fixtures cannot satisfy the stories that consume them:**
  - (a) It requires "a seed item without analysis", but **all 5 v1 seed items have analyses** (`mock_data.py`). Story 2.3's "pending-analysis item" parity case therefore has no fixture unless the script first creates one through v1's `POST /webhooks/news-ingest` and records `GET /news/{that id}` (with UUID-format comparison).
  - (b) Story 2.5 tests `/trends` (307), but 1.5's list has only `/news` and `/daily-brief` redirects.
  - (c) Story 3.3 cites a v1 fixture "attached then read" that 1.5 does not list.
  - (d) The unknown-path 404 and 405 cases (E-1) are also missing.
- **E-4 — Off-by-one on the deferral cap.**
  - Story 4.1: `deferrals ≥ JOB_MAX_DEFERRALS → dead`.
  - project-context-v2-go: "when `deferrals` **exceeds** `JOB_MAX_DEFERRALS`".
  - Architecture: "capped at 50".
  - Story 4.1 has an exact-effect AC, so this must be pinned before it starts.
- **E-5 — Oversized stories.**
  - 2.3: two migrations, seed, three endpoints, 307, full `/news*` parity.
  - 6.3: config, price table, migration, budget service, stats, housekeeping change.
  - 4.2: lane loop, claim, timer, panic recovery, budget hook, five integration proofs.
  - They are coherent and not "epic-sized", but each is at the upper limit for one dev-agent pass. Recommendation: allow the dev agent to split 2.3 (news list + seed | detail + categories + redirect) and 6.3 (enablement + ledger | budget service) without a re-plan.

#### 🟡 Minor

- **E-6:** Stories 2.4 and 2.5 list the `daily_briefs` / `themes` columns but omit `model` and `prompt_version` (added by D-097). "Matches the architecture" covers it implicitly, so name them. Stories 7.1 and 7.2 should also say they write `model` and `prompt_version` (only 6.1 says so).
- **E-7:** Story 4.5 returns `Done("purged")` and 6.4 returns `Done("analysed")`. Neither outcome is in the project-context outcome list. Add them so logs and SQL stay consistent.
- **E-8:** Story 4.4 records AI-gated slots "as passed". If that writes `schedule_runs` while AI is disabled, it adds a daily DB wake that the Neon table does not count. Clarify: in-memory only, or accepted.
- **E-9:** Story 1.3 AC "verified once … by reasoning documented in the story file" is not an objective test. Acceptable for a CI story; noted.
- **E-10:** Story 9.1 lists "error-state rate" in its requirements but has no AC for it.
- **E-11:** Epic 1 and Epic 4 are technical milestones (see 5.1). Accepted given the rewrite's nature; no change needed.

### 5.4 Contradictions between documents

| # | Where | Contradiction | Affects |
|---|---|---|---|
| X-1 | Architecture "Job results" table vs "Ingestion rules" | Table: "source error in ingest" → `Retry`. Ingestion rules and Story 5.3: per-source failure → WARN, skip, `Done`; only a DB error → `Retry`. | Epic 5 (5.3). The stories follow the ingestion rules; fix the table. |
| X-2 | Architecture Coherence Validation (line ~879) | Still says "boot recovery with a lease longer than any timeout". D-092 replaced this with "reset every `running` job". | Doc hygiene; Story 4.3 follows D-092 ✓ |
| X-3 | Architecture Monitoring section vs pinned `/internal/stats` body (D-098) | Monitoring says "queue depth by lane/status/**kind**"; the pinned body has lanes only. | 4.6: the pinned body wins (D-098) |
| X-4 | project-context-v2-go §Tech stack vs D-079 | Rules file: module path "`github.com/<owner>/ask/backend-go` … owner still has to confirm". D-079 and Story 1.1: `github.com/Suthidakhr/ASK/backend-go` (matches `origin`). | 1.1 follows D-079 ✓; rules file stale |
| X-5 | D-025 and project-context ("Mock data never reaches production") vs architecture endpoint inventory and Story 2.6 | `/market/overview`, `/ticker`, `/indices` serve static v1 mock numbers in **production**, with `overview.last_updated` = current Bangkok time. The frontend `/stocks` page calls `/market/overview`. | M-6, needs an owner decision before Epic 9 |
| X-6 | Architecture "Brief & themes semantics" vs `GET /daily-brief/` | "None → skipped_no_input; **previous brief remains the fallback**", but the endpoint only falls back to *yesterday*. After 2 consecutive skipped (or AI-disabled) days, the home page gets 404 → "unavailable". | M-4, Epic 7 / D-054 |
| X-7 | Decision log status vs epics | Epics gate Stories 6.6 and 7.3 on "⏳ D-040" and "⏳ D-041/D-067". In the log, **D-040 and D-041 are 🔁 revised** and their successors (D-064, D-067, D-068) are ✅. The live "choose model" and "budget value" owner items exist only inside superseded rows. | Owner-gate bookkeeping (logged as D-104) |
| X-8 | epics-v2 header vs architecture | The epics header says it decomposes architecture "r3"; the gap table says r3.1. | Cosmetic |

### 5.5 Agent-rule consistency (project-context-v2-go vs architecture vs ACs)

I checked these rule areas against the story ACs; they agree:
- DTO rules
- timestamp format
- 307 redirects
- dropped webhooks
- webhook auth/unregistration
- tick deadline
- boot recovery and shutdown re-queue
- integration-test flags
- `QueryExecModeExec`
- pinned golangci
- Claude outcome mapping
- N2 rule
- budget formula
- prompt versioning

Exceptions: E-4 and X-4. I also checked the webhook validation ACs (3.2, 3.3) against v1 `schemas.py`. Empty `headline`/`source`/`content`/`summary` → 422 and naive datetimes → 422 match v1 (`min_length=1`, `AwareDatetime`), so they are **not** new contract changes. The only contract change is D-047's cardinality and sentiment 422.

---

## 6. Summary and Recommendations

### Overall Readiness Status

| Scope | Verdict | Reason |
|---|---|---|
| **Epics 1–4** | **READY WITH CONDITIONS** | Full traceability, no forward dependencies, ACs testable and consistent with the architecture and rules. The conditions are small edits to the epics document plus the pipeline's owner-approval gate and local tooling. |
| **Epics 5–9** | **NOT READY** | Each needs at least one ⏳ OWNER decision to finish (5.4, 6.6, 7.3, 8.2–8.4, 9.x). Two specification gaps (M-3, M-4) and one compliance contradiction (M-6) must be settled first. The ungated build stories (5.1–5.3, 5.5, 6.1–6.5, 6.7, 7.1, 7.2, 7.4, 8.1) may start after Epic 4 once X-1, M-3 and E-6/E-7 are fixed. |

### Top issues, ranked

**Group (a): blocks starting Epics 1–4 (no owner product decision needed)**

1. **🚦 Pipeline owner gate (orchestrator phase 5).** No code may be written until the owner approves `architecture-v2.md` r3.1 and `epics-v2.md`. This is the only owner action that blocks Epic 1. At that gate the owner should also explicitly accept:
   - that PRD OQ-1 ("before development") and OQ-2 ("before AI pipeline") are deferred to Stories 5.4 and 6.6 (D-085);
   - that r3/r3.1 have not been independently re-reviewed (an independent re-review is recommended, not blocking).
2. **E-1 + E-3: Story 1.2 and the Story 1.5 fixture list are incomplete.** Add these before 1.2 and 1.5 start:
   - D-095 404/405 JSON;
   - an unanalysed article case (created via v1 `news-ingest`);
   - `/trends` 307;
   - "attached then read";
   - unknown-path and wrong-method cases.
3. **E-2: Story 3.1 must include D-094** (`TRUSTED_PROXY_HEADER`, right-most XFF, `RemoteAddr` fallback) with tests.
4. **E-4: pin the deferral cap comparison** (`>` or `≥`) in architecture, rules and Story 4.1.
5. **Environment preconditions** (not planning defects):
   - install Go 1.27.x, golangci-lint v2.15.0 and sqlc v1.31.1;
   - use Python 3.13 for the fixture virtualenv (3.14 cannot install `pydantic==2.9.2`);
   - the owner commits the pending v1 `backend/app/main.py` `ALLOWED_ORIGINS` change before Story 1.5, so fixtures come from a known v1 revision.

**Group (b): blocks only later, gated epics**

6. **M-3: "% analysed within 5 min" excludes the backfill, but there is no defined mechanism** (architecture, Stories 6.5, 8.3, 9.1). Define it before 6.5, e.g. count only articles whose `created_at` is after the AI-enabled boot time, or only `analyze_article` jobs not created by backfill (e.g. a payload flag). Without it, 9.1's ≥ 90 % check is not reproducible.
7. **M-4 / X-6: Daily brief fallback after consecutive skipped days returns 404.** Fold this into the D-054 / OQ-3 decision. Options:
   - accept it (the frontend shows "unavailable");
   - fall back to the latest brief within N days. This changes the `is_fallback` semantics but not the contract shape.
8. **M-6 / X-5: Static mock market data in production** (`/market/overview` feeds `/stocks`; `last_updated` = now). This is v1 parity, but it violates D-025 and the rules file. Owner decision before Epic 9: keep it with a visible "demo data" label (frontend change), return 404/unavailable, or hide the page.
9. **X-7 / D-104: owner gates live in superseded rows.** Treat D-040 (model) and D-041 (budget value) as the live ⏳ OWNER gates. The orchestrator should record the owner's answers as new rows that point back to them.
10. **X-1:** fix the architecture job-result table ("source error in ingest") before Story 5.3.
11. **E-6, E-7, E-8, E-10, X-2, X-3, X-4:** minor document hygiene; fix in the next architecture/epics touch-up.

### ⏳ OWNER decisions, grouped by what they unblock

**Before any code (unblocks Epics 1–4)**
- 🚦 Approve `architecture-v2.md` (r3.1) + `epics-v2.md`, accepting the OQ-1/OQ-2 deferral (D-085) and the un-re-reviewed r3/r3.1 status (D-074).
- (Optional, already defaulted ✅) confirm or rename the module path `github.com/Suthidakhr/ASK/backend-go` (D-079) and the directory `backend-go/` (D-032).
- (Housekeeping, not a decision) commit the pending v1 `backend/app/main.py` change; install the Go toolchain.

**Epic 1, optional and can wait until Epic 6**
- D-080 — run the live structured-output confirmation call (`-tags spike`) with your own key.

**Epic 5 (Story 5.4)**
- D-023 — production source list + terms of use (PRD OQ-1).
- D-057 — allow mixed-topic feeds or not.
- D-049 — near-duplicate (headline-similarity) dedupe. Default: not implemented, so FR-N04 stays partial.

**Epic 6 (Story 6.6)**
- D-040 — choose `CLAUDE_MODEL` (cost table in the architecture).
- D-041 → D-067 — set `CLAUDE_DAILY_BUDGET_USD`.
- D-047 — create `ANTHROPIC_API_KEY`.
- D-058 — SET ticker reference list (PRD OQ-2, which the PRD says is "before AI pipeline"). Default: format check only.
- D-080 — live structured-output confirmation, if not done in Epic 1.
- New: accept or define the backfill-exclusion rule for the 5-min metric (M-3). This is technical, so the architect can decide it if the owner prefers.

**Epic 7 (Story 7.3)**
- D-040 / D-041 (same as Epic 6).
- D-054 — weekend/holiday brief rule (PRD OQ-3), **including the consecutive-skip 404 behaviour (M-4)**.

**Epic 8 (Stories 8.2–8.4)**
- D-045 — host: Fly.io (confirm card/overage terms) or explicitly accept Render's degraded mode (FR-N01 and NFR-P03 not guaranteed).
- D-022 — Neon sign-up.
- D-047 — create `WEBHOOK_TOKEN`, `INTERNAL_TOKEN`, `DATABASE_URL`, `DATABASE_URL_DIRECT` (and the production `ANTHROPIC_API_KEY`).
- D-053 (conditional) — only if the measured Neon use exceeds 70 CU-h/month: approve reducing off-hours ingest below every 2 h (relaxes FR-N01).

**Epic 9 (cut-over)**
- D-089 — cut-over go/no-go.
- D-026 — confirm the n8n chat widget stays disabled.
- D-052 — market data provider (default none).
- **New: M-6** — what production shows for `/market/overview` (static mock data today).
- UX-DR7 — whether a contract field for "analysis unavailable" is wanted before launch (contract change).
- Retiring v1 `backend/` and n8n docs — explicitly outside the plan (escalation list).

### Recommended Next Steps

1. Owner reviews this report at the 🚦 gate, approves architecture + epics, and accepts the OQ-1/OQ-2 deferral.
2. A planning touch-up (no owner input needed) applies E-1 to E-4 to `epics-v2.md` (and E-4, X-1 and X-2 to the architecture and rules file) before Story 1.1 starts. Log it as one decision row.
3. Run `bmad-sprint-planning` for Epics 1–4 only. Keep Epics 5–9 in the backlog with their gates visible.
4. Before Epic 6, resolve M-3. Before Epic 7, have the owner decide D-054 with M-4 in view. Before Epic 9, have the owner decide M-6.
5. Optional but recommended: one independent adversarial re-review of the r3/r3.1 changes (D-064…D-102), giving the reviewer only the documents.

### Final Note

This assessment found **25 issues in 6 categories**:
- 1 pipeline gate
- 5 major story defects (E-1 to E-5)
- 5 minor story defects (E-6 to E-10; E-11 needs no change)
- 8 cross-document contradictions (X-1 to X-8)
- 3 specification/UX gaps for later epics (M-3, M-4, M-6)
- 3 environment notes (no Go toolchain, Python 3.14 vs pinned pydantic, uncommitted v1 `main.py`)

There are no critical violations. Traceability is complete, and the plan is unusually explicit about owner gates. The Group (a) items are small document edits plus the owner's approval. Group (b) items do not block Epics 1–4. You may proceed as-is after the gate, but fixing E-1 to E-4 first avoids rework in Epics 1–3.

*Assessor: Claude (BMAD `bmad-check-implementation-readiness`, autonomous mode), 2026-12-05. Decisions taken during this run: D-103, D-104.*
