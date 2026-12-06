---
stepsCompleted: [1, 2, 3, 4, 5, 6, 7, 8]
revision: 'r3.3 — 2026-12-06: correct course D-404/D-406 + owner feed-quality input D-422 (sprint-change-proposal-2026-12-06.md, D-411…D-426): headline near-duplicate dedupe, per-article category for mixed-topic sources, per-source cap override, D-403/D-410 recorded; adversarial review triaged as D-428 (webhook keeps URL+hash only, outlet/number/window guards, FR-N04 partial for cross-language, rolling daily quota, description-only content, shared normaliser, in-memory duplicate-URL set). r3.2 — 2026-12-05: readiness-check fixes D-105…D-112 on top of r3.1; r3 (final review round: r2 independently re-reviewed once, 22 fixed, 4 partial, 8 new defects; fixes D-064…D-074) plus r3.1 technical gap resolutions D-091…D-102 (the D-076 gaps); neither r3 nor r3.1 is re-reviewed'
inputDocuments:
  - '_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md'
  - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/DESIGN.md'
  - '_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/EXPERIENCE.md'
  - '_bmad-output/planning-artifacts/architecture.md'
  - 'docs/architecture.md'
  - 'docs/api.md'
  - 'docs/n8n-setup.md'
  - 'docs/ai-quality-checklist.md'
  - 'backend/app/models/schemas.py'
  - 'backend/app/routers/news.py'
  - 'backend/app/routers/daily_brief.py'
  - 'backend/app/routers/trends.py'
  - 'backend/app/routers/market.py'
  - 'backend/app/routers/webhooks.py'
  - 'backend/app/services/news_store.py'
  - 'backend/app/services/theme_store.py'
  - 'backend/app/services/daily_brief_store.py'
  - 'backend/app/main.py'
  - 'backend/app/ai/prompts.py'
  - 'frontend/src/types/index.ts'
  - 'frontend/src/lib/api.ts'
  - 'frontend/src/components/N8nChat.tsx'
  - '_bmad-output/project-context.md'
  - '_bmad-output/implementation-artifacts/deferred-work.md'
  - '_bmad-output/planning-artifacts/decision-log-v2.md'
workflowType: 'architecture'
lastStep: 8
status: 'complete'
completedAt: '2026-12-05'
mode: 'autonomous (orchestrator on owner behalf; see decision-log-v2.md)'
project_name: 'ASK (Aware Signals & Knowledge) — v2 (Go backend)'
user_name: 'Suthidakhrueanak'
date: '2026-12-05'
supersedes: '_bmad-output/planning-artifacts/architecture.md (v1 — Python/FastAPI + n8n; kept as historical record)'
---

# Architecture Decision Document

_This document builds collaboratively through step-by-step discovery. Sections are appended as we work through each architectural decision together._

> **How this document was produced.** Generated with the BMAD `bmad-create-architecture` workflow in autonomous mode on 2026-12-05 while the owner was away. Every decision taken on the owner's behalf is logged in [`decision-log-v2.md`](./decision-log-v2.md) (IDs D-005 onward, referenced inline as `[D-0xx]`). Items marked **⏳ OWNER** have a safe, reversible default in place and need the owner's confirmation.

---

## Project Context Analysis

### What v2 is

v2 is a **contract-preserving rewrite of the ASK backend** (Strangler pattern): the Python/FastAPI backend and the n8n Cloud pipeline are replaced by **one Go service** that serves the exact v1 HTTP contract to the unchanged Next.js frontend and runs the data pipeline itself as in-process workers backed by PostgreSQL (Neon free tier). Product scope is the PRD as written — v2 adds no product features and removes none.

### Requirements Overview

**Functional Requirements:** 29 FRs in 5 domains (PRD §6).

| Domain | FRs | Owned by (v2) | Architectural meaning |
|---|---|---|---|
| News Aggregation | FR-N01–N06 (6) | Go ingestion worker + read API | Scheduled fetch from sources, dedup by URL + content hash, exactly-one category, 7-day feed window, `last_updated` for staleness |
| AI Impact Analysis | FR-A01–A07 (7) | Go analysis worker (Claude) + read API | One Claude call per *new* article; strict schema (sentiment union); p90 ≤ 5 min after ingest; article visible while analysis pending |
| Market Trends | FR-T01–T04 (4) | Go themes worker (Claude) + read API | Daily clustering of recent analysed articles; 48 h archive computed at read time |
| Daily Brief | FR-D01–D05 (5) | Go brief worker (Claude) + read API | One brief per Bangkok calendar date; fallback to yesterday; configurable trigger time |
| Navigation & UX | FR-UX01–UX07 (7) | **Frontend (unchanged)** | Backend obligations only: correct timestamps, null vs empty semantics, explicit 404/410, category filter |

Architecturally there are now **four write paths, all inside the Go process** (ingest → analyse → brief/themes, plus market data) and **one read path** (Next.js Server Components → Go HTTP API, ISR 60 s). The v1 "push in via webhooks" boundary becomes an in-process boundary: workers call the same service layer the HTTP webhooks call, so idempotency rules are enforced in one place.

**Non-Functional Requirements that drive the architecture:**

| NFR | Architectural impact in v2 |
|---|---|
| NFR-P01 LCP < 2.5 s, NFR-P02 ISR 60 s | Backend read endpoints must answer fast from a possibly *cold* Neon compute (scale-to-zero, cold start on first query). Read queries are single indexed queries; no fan-out. |
| NFR-P03 / FR-A02 analysis p90 ≤ 5 min | Analysis job is enqueued in the same transaction as the article insert and dispatched immediately (event-driven, not polled). Retry backoff starts at 30 s. Measured via `/internal/stats`. |
| NFR-R01 idempotency | Enforced by database unique constraints (URL, content hash, brief date, theme id, job idempotency key) — not by in-memory locks. |
| NFR-R02 graceful AI delay | `ai_analysis: null` = pending; the article row is committed before any AI work. |
| NFR-R03 category isolation | One failing source feed does not fail the ingestion job for other feeds (per-source error handling). |
| NFR-D01 source attribution non-null | `source` and `source_url` are `NOT NULL` columns with CHECK constraints; Go DTO fields are non-pointer strings. |
| NFR-D02 finite numbers | Market numbers validated finite on ingest (parity with v1 `_finite`). |
| NFR-D03 timezone-aware datetimes | `timestamptz` everywhere; API emits RFC 3339 UTC. |
| NFR-AI01 prompt as code | Prompts are version-controlled files embedded in the binary (`//go:embed`) with a `PROMPT_VERSION`; never runtime-editable. |
| NFR-AI02 spot check | Every analysis row stores model + prompt version so the checklist can be run per prompt version. |
| NFR-C01/C02, NFR-ACC01 | Frontend-owned; backend guarantees the sentiment/direction unions so the frontend never receives an unknown value (fixes the `SentimentBadge` crash class in deferred-work). |
| Success metric "≥ 90 % of articles analysed within 5 min" | Computable from stored timestamps (`news_items.created_at` vs `ai_analyses.created_at`). |

**Fixed v2 constraints (owner-decided, D-002…D-004):** Go backend; Next.js frontend unchanged and served the v1 contract; n8n replaced by in-process Go workers; PostgreSQL on Neon free tier; free hosting only; owner pays for Claude (dedupe, rate-limit, cache); portfolio-grade reliability patterns, each traced to a requirement; owner (Java core-banking engineer, new to Go) must be able to debug alone.

**UX implications (DESIGN.md / EXPERIENCE.md):** no real-time push, no websockets, no client-side data fetching on first load, no auth. Backend-relevant UX rules: `null` (fetch failed / not present) vs `[]` (genuinely empty) must be preserved exactly, because the frontend renders different states for them; theme expiry is signalled with **HTTP 410**; staleness is computed by the frontend from `published_at`, `analysis_at`, `last_updated`, `generated_at` — the backend must return true event times, never "now".

### Classification of the PRD's n8n references [D-005]

The PRD mentions n8n 14 times on 13 lines. Each is classified as either a **product need (kept as-is)** or a **v1 implementation detail (reinterpreted for Go workers)**. No requirement is added or removed.

| PRD location | Text (abridged) | Classification | v2 reinterpretation |
|---|---|---|---|
| §5 In Scope, News Aggregation | "Collect and categorize … via n8n" | Product need = collect & categorise. "via n8n" = v1 detail | Ingestion worker inside the Go service |
| FR-N01 | "collect … via n8n workflows on a scheduled basis … every 30 min in market hours, ≥ every 2 h outside" | **Schedule = product need (kept exactly)**; "n8n workflows" = v1 detail | In-process scheduler, Asia/Bangkok time, same cadence, configurable |
| FR-N01 assumption | "sources … configured within n8n workflows" | v1 detail | Sources configured in version-controlled config in the Go repo (list is OQ-1, ⏳ OWNER) |
| FR-A02 | "triggered automatically via n8n within 5 min (p90)" | **5-min p90 = product need (kept)**; "via n8n" = v1 detail | Analysis job enqueued in the ingest transaction; event-driven dispatch |
| FR-A01–A07 assumption | "Claude, called via n8n workflow" | "Claude" = kept (owner pays for Claude); "via n8n" = v1 detail | Claude called from Go via the official Anthropic Go SDK |
| FR-T01 assumption | "triggered by a scheduled n8n workflow (default 07:00 BKK)" | Daily schedule + default time = kept; "n8n" = v1 detail | Scheduler `themes` entry, default 07:00 Asia/Bangkok |
| FR-D04 | "triggered via n8n at a fixed daily time (07:00 BKK), configurable" | Fixed daily time + configurability = kept; "via n8n" = v1 detail | Scheduler `daily_brief` entry, `DAILY_BRIEF_AT=07:00` env |
| NFR-P03 | "pipeline (n8n → Claude → API) within 5 min p90" | Latency target kept; the arrow chain = v1 detail | Ingest-commit → analysis-commit ≤ 5 min p90 |
| NFR-R01 (2 mentions) | "All n8n webhook endpoints … idempotent; duplicate deliveries (n8n retry behavior) …" | **Idempotency under retry = product need (kept and widened)**; "n8n webhook" = v1 detail | Applies to (a) the two retained webhooks (`news-ingest`, `ai-analysis`) and (b) every internal job (jobs are retried too). Enforced by DB unique keys. |
| NFR-D01 | "non-nullable at every layer: n8n ingestion schema, Pydantic model, API response, UI" | Non-null attribution = kept; layer names = v1 detail | Layers become: source parser → Go domain struct → SQL `NOT NULL` → JSON DTO → UI |
| §9 Roadmap (post-MVP) | "Automated reports … via n8n scheduled workflows" | Out of scope; informational | No change. Would become another scheduled job kind if ever approved. |
| OQ-1 | "Source list drives n8n workflow design" | Open question kept | Source list drives ingestion config — still ⏳ OWNER |
| OQ-5 | "Affects architecture and n8n integration scope" | Open question kept | v2 assumes no end-user auth (PRD §5 out-of-scope) |

One more n8n dependency exists outside the PRD: the frontend's optional **n8n chat widget** (`N8nChat.tsx`). The AI chat assistant is out of MVP scope (PRD §5), so v2 does not replace it; the widget already disables itself when `NEXT_PUBLIC_N8N_CHAT_URL` is unset [D-026; owner removed chat from v2 scope, D-403].

### Scale & Complexity

- **Primary domain:** API backend + background data pipeline (the frontend is fixed).
- **Complexity level: Medium.** Low user-facing complexity (read-only, no auth, single tenant, low traffic) but a multi-stage async pipeline with an external paid dependency (Claude), strict idempotency and data-integrity rules, compliance-sensitive output, and hard free-tier resource limits.
- **Data volume:** tens to low hundreds of articles per day; 7-day feed window; well under Neon's 1 GB free storage.
- **Estimated architectural components (in one deployable):** HTTP API, scheduler, job queue with two worker lanes, 5 job handlers (ingest, analyse, daily brief, themes, housekeeping), Claude client + budget service, source fetchers, market-data provider interface (no job until a provider is chosen), PostgreSQL store, observability.

### Technical Constraints & Dependencies

1. **HTTP contract is frozen** — `docs/api.md`, verified against `schemas.py`, the routers and `frontend/src/types/index.ts`. Paths (no `/api` prefix; trailing slashes on `/news/`, `/daily-brief/`, `/trends/`), snake_case field names, status codes (200/404/410/422), `null` vs `[]` semantics. Discrepancies found while verifying, all preserved as *code* behaves: `GET /trends/{id}` returns **410** for archived themes (not listed in `api.md`); `/news/categories` returns the five **Thai** category strings (PRD lists English names — those are display labels); `NewsItem.source_url` is `string | null` in TS but always non-null from the backend (deferred D2 — v2 keeps it non-null).
2. **Neon free tier (verified 2026-12-05):** 100 CU-hours per project per month, scale-to-zero after 5 min idle (cannot be disabled), 1 GB storage, 5 GB egress, max 2 CU, no credit card. *Any* periodic DB query keeps the compute awake: at the 0.25 CU minimum an always-awake database costs ~186 CU-h/month — nearly double the allowance. **The pipeline must not poll the database while idle.** This single constraint shapes the job-queue design.
3. **Free hosting:** the in-process scheduler needs a process that is running at scheduled times. Free tiers that sleep (Render: after 15 min without inbound traffic; Koyeb: after 1 h) require a catch-up-on-boot scheduler plus an external wake-up trigger.
4. **Claude is paid by the owner** — never call it for an article that is already analysed (dedupe before calling); cap spend per day in USD. Delivery is at-least-once, so a process crash in the middle of a Claude call can cause one repeat call for that article — the only accepted duplicate.
5. **Owner is new to Go** — standard library first, a small set of widely used libraries, explicit SQL, no framework magic (no DI container, no ORM).
6. **Thai time** — all schedules are defined in `Asia/Bangkok`; all storage and API output is UTC.
7. **No end-user auth** (PRD §5). The only authenticated surfaces are machine endpoints (`/webhooks/*`, `/internal/*`).

### Cross-Cutting Concerns Identified

1. **Contract parity** — every response structurally identical to v1: same keys, same JSON types, `null` vs `[]` preserved, timestamps that parse to the same instants, same status codes and `detail` strings. Verified by structural golden tests recorded from v1 (not byte comparison).
2. **Idempotency everywhere** — HTTP webhooks *and* internal jobs are retried; every write is an upsert or an insert guarded by a unique key.
3. **Reliability of scheduled work** — retries with backoff, dead-lettering, catch-up after the process was asleep or redeployed, no duplicate runs per schedule slot.
4. **Cost control** — Claude (dedupe → USD/day budget with an analysis share that reserves money for brief/themes → bounded Claude concurrency; AI jobs are not even created until the owner sets model + budget) and Neon (no idle polling, deferrals with concrete future `run_at`, small pool, `/health` never touches the DB).
5. **Observability for a solo debugger** — structured JSON logs with `request_id` / `job_id` (plus `news_id` on pipeline lines), one `/internal/stats` view of pipeline health, a per-epic debugging guide (`docs/debugging-guide-go.md`) with ready-to-run SQL for job inspection.
6. **Time correctness** — Bangkok calendar date for the daily brief (fixes deferred 4-3 D2), UTC everywhere else.
7. **Data integrity & compliance** — non-null attribution, sentiment/direction unions enforced at DB (CHECK), Go (typed constants), and Claude output (JSON-schema structured output).
8. **Security of machine endpoints** — v1 webhooks were unauthenticated (deferred 3-1 D1, 6-1 D1); v2 keeps only the two webhooks that still have a use (manual backfill) and protects them with a bearer token and per-IP rate limits.

---

## Starter Template Evaluation

### Primary Technology Domain

**Go API service with embedded background workers**, replacing `backend/` (Python). The frontend (`frontend/`, Next.js 15.1 / React 19 / Tailwind 3.4) is unchanged and is **not** part of this evaluation.

### Technical Preferences (from D-002…D-004, orchestrator §5 and `project-context.md`)

- Language: Go. Owner knows Java/Spring deeply, Go not yet → stdlib-first, explicit code, no "magic".
- Database: PostgreSQL (Neon free tier). Hosting: free tiers only, container-friendly.
- Integrations: Anthropic Claude API (paid by owner); news sources (RSS/API — OQ-1); market data source (undecided).
- Rules from v1 `project-context.md` that **carry over** to v2 (language-neutral): snake_case JSON, no field aliasing, `T | null` (not omitted) for optional fields, union types for sentiment/direction, timezone-aware datetimes stored in UTC, idempotent writers, prompts as version-controlled code, secrets only in env vars, no comments explaining *what*, conventional commits, backend-first change order (schema → handler → TS types → `api.ts` → component). Rules that **do not carry over**: all Python/Pydantic/FastAPI/pytest/asyncpg/Alembic rules (replaced by the Go patterns in this document). A Go-specific `project-context-v2-go.md` is the next pipeline phase.

### Starter Options Considered

Go has no dominant official project generator (no equivalent of `create-next-app` or Spring Initializr); `go mod init` plus a conventional layout is the norm.

| Option | What it gives | Verdict |
|---|---|---|
| **Hand scaffold: `go mod init` + `cmd/` + `internal/`** (stdlib `net/http`) | Nothing pre-decided; every file is understood by the owner | **Selected** [D-007] |
| `go-blueprint` (melkeydev, latest v0.10.11, 2025-07-10 — verified on proxy.golang.org) | Interactive generator: choose framework (chi/gin/echo/fiber/stdlib…), DB driver, Docker, CI | Rejected: last release > 1 year old; generates framework wiring and files the owner has not chosen; little left after removing what we don't need |
| Framework starters (gin/echo/fiber templates) | Router + middleware conventions | Rejected: Go 1.22+ stdlib `ServeMux` covers method + path-parameter routing; a framework adds a second set of idioms to learn and a non-stdlib `Context` type |
| Job-queue-centric starter (River + sqlc + pgx templates) | Durable queue with retries, periodic jobs | Rejected for now — see D-011 → D-037 (River's default 1 s fetch poll keeps Neon awake) |

### Selected Starter: none — hand-scaffolded Go module

**Rationale:** the service is small (≈ 15 endpoints, 5 job kinds) and the owner's learning goal favours seeing every moving part. Java/Spring comparison: this is like choosing plain Servlet API + JDBC templates instead of Spring Boot auto-configuration — more lines, zero hidden behaviour, and every stack trace points at your own code.

**Initialization commands** (first implementation story; directory name per D-032):

```bash
mkdir backend-go && cd backend-go
go mod init github.com/Suthidakhr/ASK/backend-go   # module path per D-079 (matches the origin remote)
go get github.com/jackc/pgx/v5@v5.13.0
go get github.com/pressly/goose/v3@v3.30.2
go get github.com/anthropics/anthropic-sdk-go/v2@v2.18.0
go get github.com/mmcdole/gofeed@v1.5.0
go get github.com/rs/cors@v1.11.1
go get golang.org/x/time@v0.16.0
go get golang.org/x/net@v0.63.0                  # html tokenizer for content normalisation (already required by gofeed v1.5.0)
go get github.com/google/go-cmp@v0.7.0            # tests only
go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1
```

### Verified Versions (web-checked 2026-12-05)

| Component | Version | Verified via | Notes |
|---|---|---|---|
| Go toolchain | **1.27.x** (go1.27.4, 2026-11-10; 1.27.0 released 2026-08-19) | go.dev/doc/devel/release | `go.mod`: `go 1.27`. Go 1.26 (latest go1.26.11) is the other supported release. |
| pgx (PostgreSQL driver + pool) | **v5.13.0** (2026-11-11) | proxy.golang.org `@latest` | GitHub releases page showed v5.11.0 (lags tags); proxy is authoritative |
| sqlc (SQL → typed Go code generator) | **v1.31.1** (2026-04-22) | GitHub releases + proxy | Supports `sql_package: pgx/v5` (v1.31.0 dropped pgx v4) |
| goose (migrations) | **v3.30.2** (2026-11-25) | GitHub releases + proxy + pkg.go.dev | Embedded migrations via `embed.FS` (`goose.NewProvider(dialect, db, fsys)`) confirmed |
| Anthropic Go SDK | **v2.18.0** (2026-12-03), module `github.com/anthropics/anthropic-sdk-go/v2` | GitHub releases + proxy | Minimum Go version for the SDK **not verified** (check its `go.mod` at scaffold time) |
| gofeed (RSS/Atom parser) | **v1.5.0** (2026-09-25) | GitHub releases + proxy | |
| rs/cors | **v1.11.1** (2024-08-29) | proxy (repo has no GitHub releases) | Stable, low-churn; only used to replicate v1 CORS behaviour |
| golang.org/x/time (`rate` token bucket) | **v0.16.0** (2026-08-19) | proxy + pkg.go.dev | `rate.Limiter.Wait(ctx)` confirmed |
| golang.org/x/net (`html` tokenizer) | **v0.63.0** (2026-11-17) | proxy; gofeed v1.5.0 `go.mod` requires the same version | Used only to strip HTML before content hashing |
| go-cmp (test diffs) | **v0.7.0** (2025-01-14) | proxy | |
| golangci-lint | **v2.15.0** (2026-10-16), module `.../golangci-lint/v2` | GitHub releases + proxy | CI only |
| PostgreSQL (Neon) | **18** is Neon's default for new projects (14–19 supported) | neon.com/docs/postgresql/postgres-version-policy | Local dev/CI: `postgres:18` image (exact patch tag **not verified**) |
| Considered, not chosen | chi v5.5.0 (2026-10-14), River v0.51.2 (2026-11-09; `FetchPollIntervalDefault = 1s` in `client.go`), robfig/cron v3.0.1 (last release 2020-01-04) | proxy + source | See D-008, D-037, D-012 |

### Architectural Decisions Provided by the (Hand) Scaffold

**Language & Runtime:** Go 1.27, single statically linked binary, `CGO_ENABLED=0`, distroless/static container image.

**Styling Solution:** N/A (backend only; frontend unchanged).

**Build Tooling:** `go build`; a `Makefile` with `run`, `test`, `lint`, `generate` (sqlc), `migrate`; multi-stage `Dockerfile`.

**Testing Framework:** stdlib `testing` + `net/http/httptest`; `go-cmp` for readable diffs; integration tests against a real PostgreSQL (docker compose locally, service container in CI) — never DB mocks (carries over v1 rule "use a real test DB").

**Code Organization:** `cmd/ask/main.go` (wiring only) + `internal/<package>` by responsibility (see Project Structure). `internal/` prevents import from outside the module — Go's compiler-enforced equivalent of Java package-private modules.

**Development Experience:** `make run` (sources `.env`), VS Code Go extension + Delve debugger (`dlv`), `go test ./...`, `sqlc generate` after SQL changes.

**Note:** Project initialisation with the commands above is the **first implementation story** of v2.

---

## Core Architectural Decisions

> **Revision r2.** This section was revised after an independent adversarial review (26 findings). Decisions superseded by the review are marked 🔁 in the decision log with a pointer to their replacement (D-037…D-063).

### Decision Priority Analysis

**Already decided (not re-decided here):** Go backend (D-002); Next.js frontend unchanged + v1 contract (D-003); n8n → in-process Go workers, PostgreSQL on Neon free (D-004); no end-user auth (PRD §5).

**Critical decisions (block implementation):**
- Contract-parity rules and structural parity tests [D-046, D-034, D-061, D-062]
- Data model, migrations, cascade rules [D-009, D-010, D-044, D-048]
- Job queue (post-commit wake, DB-armed timer, two lanes, attempt accounting) and scheduler under the Neon no-idle-polling constraint [D-037, D-038, D-012, D-014, D-042]
- Claude integration: model + budget set by the owner, AI disabled until then; USD budget with reservation; outcome mapping [D-040, D-041, D-055, D-056]
- Theme lifecycle (each run replaces the active set) [D-039]
- Domain-specific parts isolated behind their own boundaries [D-036]

**Important decisions (shape the architecture):**
- Router, config, observability, machine-endpoint auth and rate limits [D-008, D-028, D-051, D-047, D-050]
- Hosting and its gate [D-045, D-022]
- Ingestion freshness, per-run caps + rolling daily quota per source, normalised dedupe + headline near-duplicate dedupe (RSS path), category by source or per article [D-043, D-049, D-057, D-406, D-412–D-418, D-428]
- Brief/theme scheduling semantics [D-054]

**Deferred decisions (with rationale):**
- **`market_data` job kind and schedule** — deferred until the owner chooses a provider (D-052). Only the `market.Provider` interface stub ships; read endpoints serve whatever is stored (dev seed only).
- Prometheus/OpenTelemetry export — no free scraping backend in scope; `/internal/stats` covers the success metrics.
- Message Batches API (50 % cheaper, up to 24 h latency) — incompatible with the 5-min p90 for per-article analysis; possible later for themes/brief (owner decision).
- Prompt caching beyond marking the system prompt cacheable — the analysis system prompt may fall below the 512-token minimum on current models; check `cache_read_input_tokens` in `ai_calls`.
- Semantic (meaning-level) duplicate detection for heavily reworded headlines and **cross-language pairs (EN vs TH)** — deterministic same-language headline similarity is built (D-412, D-428); a paid method only if Story 5.4's measurement shows the need (D-416, ⏳ OWNER conditional).
- Multi-instance deployment — v2 runs exactly one instance; boot recovery of every `running` job (D-092) assumes it.
- Full-article scraping, conditional GET per feed, Thai-language output — not required by the PRD.

### Data Architecture

**Database:** PostgreSQL 18 on Neon free tier, region `aws-ap-southeast-1` (Singapore; verified available) [D-022 ⏳ OWNER: sign-up]. Neon compute fixed at **min = max = 0.25 CU** so autoscaling cannot burn the 100 CU-h allowance.

**Two connection strings** [D-048]: `DATABASE_URL` = Neon **pooled** endpoint, used by the application pool (`pgxpool`: `MaxConns=4`, `MinConns=0`, `MaxConnIdleTime=1m`, `DefaultQueryExecMode = QueryExecModeExec` [D-100] — no server-side prepared-statement cache, which is safe with the pooler's transaction mode; revisit only with a measured reason). `DATABASE_URL_DIRECT` = **unpooled** endpoint, used only by goose migrations, because the migration advisory lock is session-scoped and a transaction-mode pooler does not keep a session (unaffected by D-100).

**Access layer:** `pgx/v5` + **sqlc**-generated query code [D-009]. *Java comparison:* MyBatis mapper files / `JdbcTemplate` with generated row mappers.

**Migrations:** goose v3, SQL files embedded in the binary, applied at startup under a Postgres advisory lock on the direct connection (`MIGRATE_ON_START=true` default), also runnable as `ask migrate up|status` [D-010]. *Java comparison:* Flyway.

**Schema (v2 initial)** [D-044, replaces D-033]:

| Table | Key columns | Integrity rules | Traces to |
|---|---|---|---|
| `news_items` | `id text PK` (UUID string; dev-seed rows keep `news-001` ids), `headline`, `summary` (default `''`), `source`, `source_url`, `content`, `content_hash char(64)`, `category`, `published_at timestamptz`, `featured bool default false`, `stock_impacts jsonb default '[]'`, `created_at timestamptz`, `analysis_tracked bool NOT NULL default false` (true only when the article's `analyze_article` job was enqueued in its own ingest transaction, D-108) | `UNIQUE(source_url)`, `UNIQUE(content_hash)` (SHA-256 of *normalised* content, D-049), `NOT NULL` on headline/source/source_url/content/category/published_at, `CHECK (source_url ~ '^https?://')`, `CHECK (category IN (…5 values…))`; indexes `(published_at DESC)`, `(category, published_at DESC)` | FR-N02–N05, NFR-D01, NFR-R01 |
| `ai_analyses` | `news_id PK`, FK → `news_items(id)` **ON DELETE CASCADE**, `summary`, `affected_sectors text[]`, `affected_stocks text[]`, `sentiment`, `analysis_at timestamptz`, `source` (`worker` \| `webhook`), `model text NULL`, `prompt_version text NULL`, `input_truncated bool default false`, `input_original_chars int NULL`, `created_at`, `updated_at` | `CHECK (sentiment IN ('bullish','bearish','neutral'))`, `CHECK (cardinality(affected_sectors) <= 3)`, `CHECK (cardinality(affected_stocks) <= 5)`, `CHECK (source = 'webhook' OR (model IS NOT NULL AND prompt_version IS NOT NULL))` — webhook-sourced rows have `NULL` model/prompt_version | FR-A01, A05, A06, NFR-AI02 |
| `daily_briefs` | `brief_date date PK` (Bangkok date of the schedule slot), `overall_sentiment`, `key_developments text[]`, `opportunities text[]`, `risks text[]`, `generated_at timestamptz`, `model text NULL`, `prompt_version text NULL` (D-097) | sentiment CHECK; `CHECK (cardinality(key_developments) BETWEEN 3 AND 5)` | FR-D01–D03 |
| `themes` | `theme_id text PK`, `name`, `description`, `overall_sentiment`, `article_count int`, `last_article_at timestamptz`, `created_at timestamptz`, `superseded_at timestamptz NULL`, `run_date date`, `model text NULL`, `prompt_version text NULL` (D-097) | sentiment CHECK; `article_count`, `last_article_at`, `created_at` **computed by the server** (D-039) | FR-T01–T04 |
| `theme_articles` | `(theme_id, news_id)` PK; FK → `themes` ON DELETE CASCADE; FK → `news_items` ON DELETE CASCADE | constituent ids must exist | FR-T01, FR-T03 |
| `market_snapshot` | single row `id=1`, `payload jsonb`, `snapshot_at` | written only by dev seed until a provider exists (D-052) | Epic 6 widgets |
| `sector_performance` | `sector_name PK`, `change_pct`, `direction`, `top_article_id NULL`, `updated_at`, `position int` | direction CHECK | Epic 6 widgets |
| `jobs` | `id bigserial`, `kind`, `lane` (`analysis` \| `default`), `payload jsonb`, `idempotency_key`, `status` (`queued`/`running`/`succeeded`/`dead`), `attempts`, `max_attempts`, `deferrals int default 0`, `run_at`, `sort_at timestamptz` (analysis: article `published_at`; others: `run_at`), `locked_at`, `locked_by`, `last_error`, `outcome text NULL`, `request_id text NULL`, `created_at`, `updated_at`, `finished_at` | `UNIQUE(kind, idempotency_key)`; partial indexes `(lane, run_at) WHERE status='queued'` and `(lane, sort_at DESC) WHERE status='queued'` | NFR-R01, FR-A02, FR-N01, FR-D04 |
| `schedule_runs` | `schedule_name PK`, `last_slot timestamptz`, `last_enqueued_at` | one row per schedule | catch-up after sleep/redeploy |
| `ai_calls` | `id`, `job_id`, `kind`, `model`, `prompt_version`, `input_tokens`, `output_tokens`, `cache_read_tokens`, `cost_usd numeric(10,6)`, `outcome` (`ok`/`refused`/`truncated`/`invalid_output`/`error`/`overloaded`/`no_tool_call` — the last only if Path B is chosen, D-071), `latency_ms`, `created_at` | append-only ledger; index on `created_at`; **every call that reaches Claude is recorded, including failures and retries** | cost guard (owner pays), NFR-AI02 |

**Housekeeping** [D-044]: its own job kind `housekeeping`, schedule daily at 03:30 Asia/Bangkok (a quiet slot, its own short wake — counted in the Neon budget below). It deletes, in one transaction: themes superseded or archived more than 7 days ago (cascade removes `theme_articles`), then `news_items` older than 30 days (cascade removes `ai_analyses` and any remaining `theme_articles`), then `jobs` finished > 14 days ago, then `ai_calls` older than 90 days. Required integration test: purge with themes + analyses present succeeds and leaves active themes intact. `NEWS_RETENTION_DAYS` (default 7) still governs only what the feed returns (FR-N05).

**Validation strategy:** validate at the boundary (HTTP decode, source parse, Claude output) in plain Go `Validate()` methods returning field-level errors; the database re-enforces invariants with CHECK/UNIQUE/FK constraints (Bean Validation + DB constraints, in Spring terms). No validation library.

**Caching:** none in the backend. Next.js ISR (60 s) is the read cache. The cost-relevant "cache" is not re-calling Claude (D-014).

**Neon compute budget** [D-053] — arithmetic, assumptions stated (unmeasured until deployed):

| Wake source | Per weekday | Per weekend day | Basis |
|---|---|---|---|
| Market-hours ingest slots (09:00–18:30, every 30 min) | 20 slots × 7 min = 140 min | — | each slot ≈ 1 min fetch/insert + ≈ 1 min analysis burst (≈ 3 new articles at ≈ 30 s each, analysis concurrency 2) + 5 min suspend tail; slots 30 min apart so wakes do not overlap |
| Off-hours ingest slots (every 2 h; the 5 even-hour slots inside 09:00–18:30 collapse into market slots) | 7 slots × 7 min = 49 min | 12 slots × 7 min = 84 min | same per-slot cost |
| 07:00 brief + themes (separate jobs, same wake) | ≈ 3 min + 5 tail = 8 min | 8 min | two Claude calls with larger input |
| 03:30 housekeeping | ≈ 6 min | ≈ 6 min | own wake (04:00 off-hours slot is 30 min later, no overlap) |
| Budget-deferral release (only on days the budget ran out) | ≤ 15 min | ≤ 15 min | deferred jobs get `run_at` = next Bangkok midnight + 0–10 min stagger (one wake, ≈ 10 min work spread + 5 min tail); no other deferral creates wakes — AI-disabled creates no AI jobs at all, Claude 429/529 deferrals fall inside an already-awake window |
| **Pipeline subtotal** | **≈ 203 min ≈ 3.4 h** (+ ≤ 15 min on budget-exhausted days) | **≈ 98 min ≈ 1.6 h** (+ ≤ 15 min) | |
| Month (22 weekdays + 8 weekend days) | 22 × 3.4 = 74.8 h | 8 × 1.6 = 12.8 h | **≈ 88 h × 0.25 CU ≈ 22 CU-h**; worst case budget exhausted every day: + 30 × 0.25 h × 0.25 CU ≈ + 1.9 CU-h |
| ISR / reader wakes | Assume 30 reader "visit clusters" per day outside pipeline wakes, each ≈ 6 min (query + 5 min tail) → 3 h/day → 90 h/month | | **≈ 22.5 CU-h** |
| **Estimated total** | | | **≈ 45 CU-h / month** (≤ 47 if the budget runs out daily) of 100 allowed. With AI disabled the analysis bursts disappear, so the figure is an upper bound for that mode. |

Uncertainties: bots or uptime monitors calling data endpoints (not `/health`) can keep the database awake continuously (worst case ≈ 186 CU-h); first-run backfill after an empty database. **Acceptance threshold:** after 7 days in production, project the Neon consumption to 30 days; if it exceeds **70 CU-h/month**, first look for unexpected wake sources in the logs (non-frontend callers of data endpoints), then reduce off-hours ingest frequency. Reducing it below "at least every 2 h" would relax FR-N01, so that step needs the owner's approval (⏳ OWNER, conditional).

### Authentication & Security

- **End users:** no authentication (PRD §5; OQ-5 unresolved → read-only public API).
- **Machine endpoints** [D-047, D-050]: the two retained webhooks require `Authorization: Bearer <WEBHOOK_TOKEN>`; `/internal/*` requires `INTERNAL_TOKEN`. Missing/invalid → `401 {"detail":"Unauthorized"}`. If a token env var is unset, its routes are **not registered** (404). Constant-time comparison (`crypto/subtle`). Per-IP rate limit on these routes only: 1 req/s, burst 10. Client IP [D-094]: if `TRUSTED_PROXY_HEADER` is set, the IP is read from that header (`Fly-Client-IP` on Fly.io; on Render set `X-Forwarded-For`, and the **right-most** entry is used); unset, missing or unparseable → host part of `RemoteAddr`. Over the limit → `429 {"detail":"Too Many Requests"}` + `Retry-After`. Public GETs are not rate-limited by the app (the host/edge is the place for that if ever needed). ⏳ OWNER: create the secrets.
- **Secrets:** env vars only (`DATABASE_URL`, `DATABASE_URL_DIRECT`, `ANTHROPIC_API_KEY`, `WEBHOOK_TOKEN`, `INTERNAL_TOKEN`), set in the host's secret store; redacted from logs. `.env` for local only, git-ignored.
- **CORS:** replicate v1 — origins from `ALLOWED_ORIGINS`, credentials allowed, all methods/headers (`rs/cors`).
- **Transport:** TLS terminated by the host; Neon with `sslmode=require`.
- **Request hardening:** `http.MaxBytesReader` 1 MiB on POST bodies; server timeouts (`ReadHeaderTimeout 5s`, `ReadTimeout 15s`, `WriteTimeout 30s`, `IdleTimeout 60s`); the only exception is `POST /internal/tick`, which extends its own deadline with `http.ResponseController.SetWriteDeadline(now + TICK_MAX_SECONDS + 15 s)` [D-091]; every outbound HTTP client has a timeout.

### API & Communication Patterns

**Style:** REST/JSON, the frozen v1 contract for every route the **frontend** uses [D-046]. Router: stdlib `net/http.ServeMux` with Go 1.22+ patterns [D-008]. *Spring comparison:* a pattern = `@GetMapping`; middleware = servlet `Filter`.

**Endpoint inventory:**

| Route | v2 behaviour (`detail` strings verbatim from v1) |
|---|---|
| `GET /` | `{"service":"ASK API","version":"2.0.0","status":"ok"}` |
| `GET /health` | exactly v1: `{"status":"healthy"}`; never touches the DB [D-068] |
| `GET /ready` *(new)* | `SELECT 1` with 3 s timeout → 200 `{"status":"ready","ai":"enabled"\|"disabled"}` / 503 `{"status":"unavailable"}` |
| `GET /news/` | `category` ∈ the 5 values, `limit` integer 1–50 (default 20); invalid → 422 with `loc: ["query","category"]` / `["query","limit"]`. Empty `?category=` and non-integer `limit` follow FastAPI (expected 422; confirmed when recording v1 fixtures) [D-062]. Items with `published_at >= now − NEWS_RETENTION_DAYS`, newest first; `last_updated` = first item's `published_at` or `null` |
| `GET /news/categories` | `{"categories":[…5 Thai strings, sorted…]}` |
| `GET /news/{id}` | `NewsItem` or 404 `{"detail":"News not found"}` |
| `GET /daily-brief/` | today (Bangkok) → else yesterday with `is_fallback:true` → else 404 `{"detail":"No daily brief available"}` |
| `GET /trends/` | active themes (not superseded and `last_article_at > now − 48h`), ordered by `last_article_at` desc |
| `GET /trends/{id}` | 404 `{"detail":"Theme not found"}`; superseded or archived → **410** `{"detail":"Theme archived"}`; constituents newest first |
| `GET /market/snapshot` | stored snapshot or 404 `{"detail":"No market snapshot available"}` |
| `GET /market/sectors` | stored list (possibly `[]`) |
| `GET /market/overview`, `/market/ticker`, `/market/indices` | **only when `SEED_DEMO_DATA=true`** (dev, parity tests): static legacy fixtures embedded from v1 `mock_data.py`, `overview.last_updated` = current Bangkok `HH:MM`. Otherwise (production default) → 404 `{"detail":"No market overview available"}` / `"No ticker data available"` / `"No index data available"` [D-112 ⏳ OWNER: safe default; the `/stocks` page then hides its overview block instead of showing mock numbers] |
| `POST /webhooks/news-ingest` | v1 payload/response: `{"event_id":…,"status":"created"\|"duplicate"}`; validation 422 in FastAPI list shape. **New side effect:** when AI is enabled, a `created` article enqueues a paid Claude analysis (same as worker-ingested articles); when AI is disabled, nothing is enqueued |
| `POST /webhooks/ai-analysis` | v1 payload/response `{"status":"attached"\|"updated"}`; unknown `news_id` → 404 `{"detail":"News item not found"}`. **Contract change (D-047):** `affected_sectors` > 3 or `affected_stocks` > 5 or sentiment outside the union → 422 (v1 accepted counts above the limits). Stored with `source='webhook'`, `model`/`prompt_version` = `NULL`; `analysis_at` = the **caller's value** (v1 parity) [D-096] — server time is used only on the worker path |
| `POST /webhooks/daily-brief`, `/themes`, `/market-snapshot`, `/sector-performance` | **Not implemented in v2** (no caller after n8n retirement; the frontend never calls them) → 404 [D-047] |
| `POST /internal/tick` *(new)* | **synchronous** (the open request keeps a sleeping host awake while it drains) [D-091]: runs the scheduler due-check, notifies both lanes, waits until the lanes are idle or `TICK_MAX_JOBS` (default 20) / `TICK_MAX_SECONDS` (default 240) is reached, then responds with the pinned body below (D-098). Callers need an HTTP timeout ≥ `TICK_MAX_SECONDS` + 15 s; host proxy request limits are unverified |
| `GET /internal/stats` *(new)* | pipeline health JSON, pinned below (D-098) |

**Pinned machine response bodies** [D-098] (snake_case; counts are integers; timestamps use the pinned layout; absent values are `null`, never omitted):
- `POST /internal/tick` → `{"enqueued": int, "processed": int, "remaining": int, "stopped_by": "idle"|"max_jobs"|"max_seconds"}` — `enqueued` = jobs created by the due-check, `processed` = jobs finished (any result) during the call, `remaining` = queued jobs with `run_at <= now()` at return.
- `GET /internal/stats` → `{"version": str, "ai": "enabled"|"disabled", "generated_at": ts, "queue": {"lanes": {"analysis": Q, "default": Q}, "oldest_queued_age_seconds": int|null, "deferred_by_outcome": {"deferred_budget": int, "deferred_overloaded": int}}, "schedules": {"<schedule name>": {"last_slot": ts|null, "last_success_at": ts|null}}, "articles": {"ingested_24h": int, "analysed_24h": int, "analysed_within_5m_pct_24h": float|null, "analysed_within_5m_pct_7d": float|null}, "claude": {"budget_usd": float|null, "spent_today_usd": float, "reserved_usd": float, "analysis_spent_today_usd": float, "analysis_share": float}}`, where `Q = {"queued": int, "running": int, "dead": int, "deferred": int}`. `articles.analysed_within_5m_pct_*` [D-108] = among articles with `analysis_tracked = true` and `created_at ∈ [now − window, now − 5 min)`, excluding those whose analysis has `source='webhook'`: the percentage with a worker analysis whose `ai_analyses.created_at − news_items.created_at ≤ 5 min`. Articles still unanalysed, dead or refused count as misses; `null` when the population is empty. Articles ingested while AI was disabled and articles enqueued by the enable-time backfill have `analysis_tracked = false` and never enter the metric. `queue.lanes` is the only queue breakdown (no per-kind block). A contract test asserts these key sets.

Trailing-slash behaviour: FastAPI answers `/news`, `/daily-brief`, `/trends` with **307 → slash form**; v2 registers explicit 307 redirect handlers (parity test). The frontend always calls the slash form.

**Error format:** `{"detail":"<message>"}` for 401/404/410/429/business 422; request-validation 422 uses the FastAPI list shape `{"detail":[{"loc":[…],"msg":"…","type":"…"}]}` (`loc` starts with `"query"` for query params and `"body"` for JSON fields; `msg`/`type` wording is not part of the contract). Unexpected errors → 500 `{"detail":"Internal Server Error"}`, stack only in logs with `request_id`. **Router-level errors** [D-095]: unknown path → 404 `{"detail":"Not Found"}` via a catch-all `/` handler (the root route is registered as `GET /{$}`); wrong method → 405 `{"detail":"Method Not Allowed"}` via a thin wrapper around the mux that replaces ServeMux's plain-text 405 body and keeps its `Allow` header. Both are in the parity tests.

**Internal communication:** one process. HTTP handlers and job handlers call `internal/service`; asynchronous work goes through the `jobs` table plus an in-memory wake signal.

**API documentation:** `docs/api.md` stays the frontend contract (unchanged for every frontend route); a v2 section is added for auth on the two webhooks, the dropped webhooks, `/ready` and `/internal/*`. FastAPI's `/docs` page has no v2 equivalent (known difference).

### Pipeline Architecture (replaces the n8n workflows)

```
  Asia/Bangkok schedules (in-memory due-check; catch-up at boot and on /internal/tick)
 ┌───────────┐  tx: INSERT job ON CONFLICT DO NOTHING; COMMIT; post-commit → lane.Notify()   ┌────────────┐
 │ scheduler │ ──────────────────────────────────────────────────────────────────────────▶ │ jobs table │
 └───────────┘                                                                              └─────▲──────┘
 service.Ingest (tx: article + analyze job only if AI enabled; post-commit → Notify) ────────────┤
                                                                                                │ each worker:
   analysis lane: ANALYSIS_CONCURRENCY workers        default lane: 1 worker                     │ wait(notify|timer)
   loop: wait → reserve budget → claim → run          loop: wait → claim → run                   │ → [reserve] → claim
         (analyze_article)                                  (ingest, brief, themes, housekeeping)│ → run → settle
```

| v1 n8n workflow | v2 job kind (lane) | Schedule (Asia/Bangkok, env-configurable) | Idempotency key | Max attempts | Notes |
|---|---|---|---|---|---|
| 1 News Ingestion | `ingest_news` (default) | every 30 min 09:00–18:30 Mon–Fri; every 2 h otherwise (FR-N01) | `slot:<RFC3339 UTC slot>` | 3 | See *Ingestion rules*. Each new article: insert + (if AI enabled) enqueue `analyze_article` in one transaction. |
| 2 AI Analysis | `analyze_article` (analysis) | event-driven; boot backfill (D-064) | `news:<id>:prompt:<PROMPT_VERSION>` | 5 | Skips if an analysis exists with `source='webhook'` or the same `prompt_version`; `stale` if the article is gone or outside the retention window. Claimed **newest article first**. |
| 3 Daily Brief | `daily_brief` (default) | daily at `DAILY_BRIEF_AT` (default 07:00) (FR-D04); not scheduled while AI is disabled | `date:<Bangkok date of slot>` | 5 | See *Brief & themes semantics*. |
| 4 Theme Clustering | `cluster_themes` (default) | daily at `THEMES_AT` (default 07:00), independent of the brief; not scheduled while AI is disabled | `date:<Bangkok date of slot>` | 5 | Replaces the active set (D-039). |
| 5 Market Data | — | **deferred** (D-052) | — | — | `market.Provider` interface stub only. |
| (new) | `housekeeping` (default) | daily 03:30 | `date:<Bangkok date>` | 3 | Retention purge (above). |

**Concurrency model — one model, workers pull** [D-066 — replaces the r2 dispatcher description in D-037/D-042]:
- Each lane is a fixed set of worker goroutines plus one lane **notifier** (a broadcast: the current `chan struct{}` is closed and replaced) and one lane **timer**. There is no separate dispatcher that hands jobs to workers.
- Each worker loops:
  1. **Wait** for: lane notify, lane timer, or shutdown.
  2. *(analysis lane only)* **Reserve budget** for one analysis call (`AIBudget.Reserve`, in memory). If the reservation is refused, the worker runs the **budget deferral** once for the lane (below) and goes back to waiting.
  3. **Claim** one due job: `UPDATE jobs SET status='running', locked_at=now(), locked_by=$worker WHERE id = (SELECT id FROM jobs WHERE status='queued' AND lane=$1 AND run_at <= now() ORDER BY <lane order> FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`. Lane order: analysis = `sort_at DESC` (article `published_at`, newest first); default = `run_at ASC`.
  4. If no row: release the reservation; read `SELECT min(run_at) FROM jobs WHERE status='queued' AND lane=$1` from the **database**, set the lane timer to it (or clear it), go back to 1.
  5. **Run** the handler under `context.WithTimeout` (the timeout starts here, after waiting and reservation), record the result, settle the reservation from actual usage, then go straight back to 3 (keep draining while jobs are due).
- `Enqueue` registers a **post-commit hook** (`store.WithTx` runs hooks only after `COMMIT`; discarded on rollback) that calls `lane.Notify()`. Workers therefore never wake before the row is visible.
- **Claude concurrency limit** = `ANALYSIS_CONCURRENCY` (analysis lane workers, default 2) + 1 (the single default-lane worker, which runs brief/themes). No semaphore or token bucket is needed; concurrency is structural.
- **Boot:** (1) recovery: **every** `running` job → `queued`, regardless of lease age, because the single previous process is gone [D-092]; (2) AI backfill if enabled (D-064); (3) notify both lanes (each worker drains, then arms the timer from the DB). `/internal/tick` also notifies both lanes.
- While nothing is due, workers are blocked in step 1 and make **no DB calls**.

**Job results and attempt accounting** [D-038 🔁 → D-072]:

| Handler result | Meaning | `attempts` | New `run_at` |
|---|---|---|---|
| `Done(outcome)` | success or nothing to do: `analysed`, `purged`, `ingested`, `partial` (ingest: ≥ 1 source failed, ≥ 1 succeeded), `skipped_no_input`, `stale`, `already_analysed` | unchanged | — (status `succeeded`) |
| `Retry(err)` | network error, Claude 5xx (other than 529), DB error; ingest only when **every** source failed or on a DB error (a single source failure is not a job failure, D-107) | +1 | now + backoff (full jitter, base 30 s, cap 30 min) |
| `RetryWith(err, payloadPatch)` | same as Retry but changes the payload for the next attempt — used only for `{"retry_with_more_tokens": true}` after a `max_tokens` stop | +1 | now + backoff |
| `Defer(until, outcome)` | Claude 429 / 529 / `overloaded_error` → `until = now + Retry-After` (default 60 s, max 15 min), outcome `deferred_overloaded`; budget exhausted → next Bangkok midnight + 0–10 min stagger, outcome `deferred_budget` | unchanged; `deferrals` +1 | `until` |
| `Permanent(err)` | refusal, invalid output per the N2 rule, other 4xx, unknown article on webhook paths | +1 | — (status `dead`) |

Attempts exhausted → `dead`. **Deferral cap** [D-106]: every deferral increments `deferrals` first; if the new value `>= JOB_MAX_DEFERRALS` (default 50) the job becomes `dead` with outcome `deferral_limit` instead of being rescheduled — i.e. the 50th deferral kills it. The lane-wide budget deferral applies the same rule in its single statement (`status = CASE WHEN deferrals + 1 >= $max THEN 'dead' ELSE 'queued' END`).

- **Budget deferral (lane-wide, no periodic re-check):** one statement moves every due analysis job to the next Bangkok midnight with a per-row random 0–10 min stagger: `UPDATE jobs SET run_at = $midnight + random() * interval '10 minutes', deferrals = deferrals + 1, outcome = 'deferred_budget' WHERE lane='analysis' AND status='queued' AND run_at < $midnight`. Workers then arm the timer from `min(run_at)` — the next DB wake is after midnight. Brief/themes that cannot reserve (their 20 % share exhausted) defer the same way individually.
- **Timeouts:** analysis 90 s, ingest 5 min, brief/themes 3 min, housekeeping 2 min.
- **Lease:** `JOB_LEASE = 10 min` remains only as a safety value (recorded in `locked_at`, reported by `/internal/stats` if exceeded); recovery does not depend on it (D-092).
- **Delivery semantics:** **at-least-once**. Data writes are idempotent. Cost: a crash after Claude answered but before the analysis committed repeats that one call after restart — at most `ANALYSIS_CONCURRENCY + 1` repeated calls per crash. In-memory reservations vanish on crash; the ledger records settled calls only, so a crash can under-count spend by at most those in-flight calls.
- **Graceful shutdown:** SIGTERM → stop scheduler → workers stop claiming → wait ≤ 20 s → cancel the jobs still running → close pool. A job whose context was cancelled **by shutdown** (not by its own timeout) is re-queued with `run_at = now()`, attempts **not** consumed, outcome `interrupted` logged, using a fresh 5 s context for the update [D-093]; if that update fails, boot recovery (D-092) re-queues it. Spend from a Claude call that already returned is still settled.
- **Ingest and the 5-min metric** [D-108]: `service.News.Ingest` sets `analysis_tracked = true` in the same transaction that enqueues `analyze_article`; the boot backfill enqueues jobs without touching the flag.
- **Required integration tests:** enqueue in a transaction → a worker runs it after commit, not on rollback; a retry with future `run_at` is picked up via the DB-armed timer; boot with a stale `running` job recovers it; budget deferral moves due analysis jobs to after midnight and makes no further DB calls before then (counting fake store).
- *Java comparison:* transactional outbox + Quartz JDBC JobStore; the post-commit hook is `TransactionSynchronization.afterCommit()`; each worker is like a `@Scheduled`-free consumer thread blocked on a `Condition`.

**Scheduler** [D-012]:
- Typed schedules (`IntervalInWindow`, `Every`, `DailyAt`) evaluated in `Asia/Bangkok` (`time/tzdata` embedded). No cron-string library.
- Every minute, an **in-memory** due-check against `last_slot` (loaded at boot from `schedule_runs`). Only a due slot touches the DB: one transaction inserts the job and updates `schedule_runs`; the post-commit hook notifies the lane.
- While AI is disabled, `daily_brief` and `cluster_themes` slots pass **in memory only** — no job and no `schedule_runs` write, so no DB wake [D-109]. When AI is later enabled, normal catch-up enqueues at most the latest missed slot, which the stale rule (slot before yesterday → `Done(stale)`) bounds.
- Catch-up: only the most recent missed slot per schedule is enqueued. Overlapping FR-N01 slots share kind + key and collapse into one job.

**Ingestion rules** [D-043, D-049, D-057, D-065; r3.3: D-406, D-412–D-418, D-427, D-428]:
- **Content and licensing** [D-427, D-428]: `content` = the feed item description (RSS `<description>`, Atom `<summary>`), never `content:encoded` / Atom `<content>`; an optional per-entry `max_content_chars` cuts it rune-safely (visible text). The headline is stored verbatim. v2 does not otherwise shorten the content it shows. Each entry has an optional `outlet` (publisher, defaults to `name`).
- **Category — fixed or per article** [D-057, D-406 → D-417, D-418, D-419]: each entry in `config/sources.json` has exactly one of `category` (single-topic source: every item gets it, `category_by=source`) or `default_category` + optional `category_map` {feed tag → category} (mixed-topic source). For a per-article source `ingest.Categorize` picks, first hit wins: the first item feed tag (gofeed `Item.Categories`) found in `category_map` (`feed_tag`) → the unique top keyword score from `config/category_rules.json` over the normalised headline + first 500 runes of content (Thai keywords as substrings, others as whole words; keywords ≥ 3 runes Latin / ≥ 2 Thai; `keyword`) → `default_category` (`default`). Tags, keywords, map keys, headline and content all pass through the one shared `domain.NormalizeText` (NFKC, zero-width characters removed, Thai repairs `เเ`→`แ` and tone/NIKHAHIT order, lowercase) — keywords and keys at boot, text at runtime (D-428). Every value is one of the five v1 categories (validated at boot; DB CHECK unchanged), so the frontend and `GET /news/categories` are unchanged. Deterministic, no Claude call; the analysis output has no category field (D-419). Correctness is measured on real articles in Story 5.4 (target ≥ 90 %, D-423).
- **Freshness filter:** skip items with `published_at < now − NEWS_RETENTION_DAYS`, `published_at > now + 15 min`, or no parseable date; skips logged per source.
- **Per-source cap:** at most `MAX_NEW_PER_SOURCE_PER_RUN` (default 10) new articles per source per run, newest first; plus a **rolling daily quota** so one outlet cannot flood the feed (D-424 🔁 D-428): one grouped query per run (`SELECT source, count(*) FROM news_items WHERE created_at >= now − 24 h GROUP BY source`, inside the awake slot; a few thousand rows within the 30-day purge, no index needed) and each source takes at most `min(MAX_NEW_PER_SOURCE_PER_RUN, quota − stored)` where quota = entry `max_per_day` or `MAX_NEW_PER_SOURCE_PER_DAY` (30); set from measured shares in Story 5.4. The feed order itself stays newest-first (contract).
- **Total cap per run** [D-065]: at most `MAX_NEW_PER_RUN` new articles across all sources, newest first. Default derived from the p90 target: the ingest step itself takes ≈ 1 min of the 5-min budget, leaving ≈ 4 min = 240 s for analysis; with `ANALYSIS_CONCURRENCY = 2` workers and ≈ 30 s per Claude call, capacity = 2 × 240 s / 30 s = **16 articles**. `MAX_NEW_PER_RUN` defaults to `floor(ANALYSIS_CONCURRENCY × 240 / 30)` and can be overridden. Articles over the cap are not inserted this slot (logged) and are picked up by the next slot if still fresh.
- **Dedupe order** [D-062, D-414]: (1) `source_url` → `duplicate` with that row's id; (2) normalised `content_hash` → `duplicate` with that row's id; (3) **RSS path only:** headline near-duplicate → `duplicate` with the matched row's id (`matched_by=headline`); (4) insert → `created`. The webhook uses steps 1, 2 and 4 only (D-428): a manual backfill is deliberate, and returning another article's id would let `POST /webhooks/ai-analysis` overwrite that article's analysis. A duplicate of any kind writes nothing and enqueues no analysis. The `ingest_news` job keeps an in-memory, per-process set (≤ 5 000, oldest dropped) of `source_url`s that came back as hash or headline duplicates; the selection excludes them before the caps, so a duplicate that stays in its feed is checked once per process, not every slot (lost on restart — checked once more).
- **Normalised hash** [D-049]: SHA-256 over content with HTML stripped (`golang.org/x/net/html`), entities decoded, whitespace collapsed, lowercased.
- **Headline near-duplicate** [D-404 → D-412, D-413, D-415, D-416, 🔁 D-428]: `domain.NormalizeHeadline` = `NormalizeText` + punctuation/symbols → space, whitespace collapsed, own-source suffix ` - <source>` / ` | <source>` removed; similarity = Jaccard of rune-trigram sets. Candidates = `SELECT id, headline, source, created_at FROM news_items WHERE published_at BETWEEN $1 AND $2 ORDER BY published_at DESC, id LIMIT 500` with ± `NEAR_DUP_WINDOW_HOURS` (24) around the new article, in the ingest transaction (uses `idx_news_items_published_at`; no new column or migration). If the limit is hit a WARN is logged and the oldest candidates are skipped — this can only miss a duplicate (not expected at ≈ 100 articles/day). Candidates from the **same outlet** are skipped (resolved from the stored `source` through the source config). A headline with no number only matches candidates within 6 h. Number tokens are taken from the NFKC headline before punctuation stripping (Thai digits mapped, thousand separators dropped); if both headlines have numbers and share none → no match. Headlines < 12 runes never match. Match = highest similarity ≥ `NEAR_DUP_THRESHOLD` (0.5 provisional; `0` = off; otherwise 0.3–1), ties → earliest `created_at`. A labelled pair fixture (minimum counts per hard class) must give zero false positives. No lock: two near-duplicates ingested at the same instant may both be created (accepted, D-415). **Cost:** one indexed read (≈ 30 KB) per *new* RSS article that passed steps 1–2 (≈ 100/day ≈ 90 MB/month), because the duplicate-URL set stops re-checks; only inside an awake slot — no idle DB call, Neon CU-h unchanged, Claude spend unchanged or lower. **Coverage: partial** — same-language similar headlines only; cross-language (EN vs TH) pairs and heavily reworded headlines are not detected; Story 5.4 measures both miss rates for the owner (D-416).
- Per-source failures are logged WARN and skipped; other sources continue (NFR-R03); the next slot is the retry for that source. Job result [D-107]: all sources succeeded → `Done(ingested)`; some failed → `Done(partial)`; **all** failed or a DB error → `Retry`.

**Brief & themes semantics** [D-054, D-039, D-064]:
- Independent scheduled jobs; neither waits for the other.
- **`brief_date`** = Bangkok calendar date of the schedule slot. A brief/themes job whose slot date is **before yesterday** (Bangkok) when it runs → `Done(stale)` without calling Claude.
- **"Preceding 24 h"** = articles with `published_at ∈ [slot − 24 h, slot)` that have an analysis. None → `Done(skipped_no_input)`; previous brief remains the fallback (PRD OQ-3, D-054 ⏳ OWNER).
- Output schema: `overall_sentiment` (union), `key_developments` 3–5, `opportunities` 0–5, `risks` 0–5; `generated_at` set by the server. Output validity follows the N2 rule below (fewer than 3 developments, an empty development list, or a sentiment outside the union is permanently invalid; extra items beyond 5 are dropped with a WARN).
- **Themes:** input = analysed articles with `published_at` in the 48 h before the slot. The server drops ids not in the input set (WARN), discards groups with < 2 members, truncates to 8, and computes `article_count`, `last_article_at`, `created_at`. Each successful run replaces the active set in one transaction (`superseded_at`); a run with zero valid groups supersedes nothing. Archive (FR-T04) = superseded OR server `last_article_at ≤ now − 48 h`. Trade-off: no theme identity across days (v1 behaved the same).

### AI Integration (Claude) [D-040, D-041, D-055, D-056; r3: D-064, D-067, D-069, D-070, D-071, D-072]

- **SDK:** official `github.com/anthropics/anthropic-sdk-go/v2` (v2.18.0), SDK retries = 0 (the queue owns retries).
- **Package boundary** [D-056]: `internal/ai` is pure — (prompt name, input) → result + token usage + stop reason/outcome. Budget and the `ai_calls` ledger live in `internal/service/aibudget.go` and the pipeline handlers.
- **Model — owner decides** [D-040 ⏳ OWNER]: single `CLAUDE_MODEL` env var, no default. AI is **enabled** only when `CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD` and `ANTHROPIC_API_KEY` are set and the model has an entry in `config/claude_prices.json`.
- **While AI is disabled** [D-064]: no AI jobs are created at all — ingest does not enqueue `analyze_article`, the scheduler does not enqueue `daily_brief`/`cluster_themes`. One WARN at boot; `/internal/stats` and `/ready` report `"ai":"disabled"`. Articles show as "Analysis pending" (NFR-R02). No periodic re-check, so no DB wakes.
- **When AI becomes enabled** (a restart with the variables set) [D-064]: at boot, one query enqueues `analyze_article` for every article with `published_at ≥ now − NEWS_RETENTION_DAYS` and no analysis (idempotent keys; `sort_at = published_at`, so newest first). If the budget is short, the newest articles are analysed first and the rest defer to the next day; an `analyze_article` whose article is deleted or has left the retention window by the time it runs → `Done(stale)` with no Claude call.
- **Effort:** `CLAUDE_EFFORT` (default `medium`), sent explicitly.
- **`max_tokens` pinned per job kind** [D-070]: `analyze_article` 4 000, `daily_brief` 8 000, `cluster_themes` 8 000 (output including adaptive thinking). A payload with `retry_with_more_tokens: true` uses 2× the pinned value.
- **Structured output — one path, decided at scaffold time** [D-071]: the first epic includes a spike that inspects anthropic-sdk-go v2.18.0's `MessageNewParams` for the structured-output parameter (`output_config.format`) and runs one real call against a test key. If supported → **Path A**: JSON-schema structured output. If not → **Path B**: one tool with `strict: true` and the same JSON schema, `tool_choice: auto` + an explicit instruction to call it (forced `tool_choice` returns 400 on Opus 5.5 / Sonnet 5.5 per the Claude API reference); a response without the tool call → `Retry`. The decision is recorded as a decision-log entry in that story; **only the chosen path is implemented**, the other is not built.
- **Output validation — the N2 rule** [D-069]: the sector catalogue (Banking, Finance, Energy, Technology, Materials, Healthcare, Consumer, Industrial, Real Estate, Utilities — from v1 `prompts.py`) is an **enum in the JSON output schema**. On the server: invalid or extra sectors (beyond 3) and invalid or extra tickers (beyond 5; format per D-058: uppercase letters/digits/dots, ≤ 10 chars, and membership in the OQ-2 list once provided) are **dropped with a WARN**, not failed. The analysis is **permanently invalid** only if `summary` is empty/whitespace or `sentiment` is outside the union → `Permanent` (outcome `invalid_output`). Brief/themes follow the same principle (drop invalid items, fail only when the essential content is missing).
- **Outcome mapping** [D-055 🔁 → D-072]:
  - `stop_reason = refusal` → `Permanent` (`refused`); the article stays pending (no contract field for "unavailable"; see gaps).
  - `stop_reason = max_tokens` without `retry_with_more_tokens` → `RetryWith({"retry_with_more_tokens": true})`; with the flag already set → `Permanent` (`truncated`).
  - HTTP 429, 529 or `overloaded_error` → `Defer(now + Retry-After)` (default 60 s, max 15 min), **no attempt consumed**.
  - Network errors, timeouts, other 5xx → `Retry` (attempt consumed).
  - Other 4xx (400/401/403/404/413) → `Permanent`.
  - Invalid output → per the N2 rule above (no special retry-once).
- **Prompts:** `internal/domain/prompts/{analysis,daily_brief,themes}.md` + `*.schema.json`, embedded. **Prompt versions** [D-097]: one hand-set version string **per prompt**, recorded in `internal/domain/prompts/versions.json` next to the files as `{name: {version, sha256}}` (hash over the `.md` + `.schema.json` pair). `prompt_version` is stored on every `ai_analyses`, `daily_briefs` and `themes` row; the analysis idempotency key uses the analysis prompt's version. Any edit to a prompt or schema requires bumping its version and updating the hash; `prompts_test.go` recomputes the hashes, so a silent edit fails CI.
- **Concise summaries** [D-422 → D-425]: the analysis prompt asks for 2–4 short plain sentences (what happened, then why it matters for investors; no filler, no restated headline, no disclaimer — the frontend adds it; target ≤ 400 characters for English). The schema carries no length keyword; a summary over 600 characters (code points; no sentence splitter, D-428) logs WARN `summary_long` and is stored as returned (no retry, no extra call); the Story 6.6 spot check counts rule breaks. No category field in the output (D-419).
- **Input trimming** [D-060]: content longer than `CLAUDE_MAX_INPUT_CHARS` (default 12 000) is cut at the last paragraph (else sentence) boundary; `input_truncated` and `input_original_chars` recorded.
- **Spend control — three guards only** [D-041 🔁 → D-067, ⏳ OWNER: budget value]:
  1. **USD daily budget** `CLAUDE_DAILY_BUDGET_USD` (required; Bangkok day). Spent today = sum of `ai_calls.cost_usd` for today (read once at boot, then maintained in memory) + in-flight reservations. Cost = tokens × `config/claude_prices.json` prices (thinking counted as output; cache reads at cache price). Retries and failed calls that reached Claude count.
  2. **Analysis share** `ANALYSIS_BUDGET_SHARE` (default 0.8): `analyze_article` may not push today's spend above 80 % of the budget; the remaining 20 % is for `daily_brief` + `cluster_themes`.
  3. **Claude concurrency limit**: structural, `ANALYSIS_CONCURRENCY` + 1 (see Concurrency model).
  - The r2 call cap (`CLAUDE_DAILY_CALL_LIMIT`) and the RPM token bucket (`CLAUDE_RPM`) are **removed**.
- **Reservation** [D-070]: held **in memory** (single instance). Estimate = `input_tokens_est × in_price + max_tokens(kind, flag) × out_price`, with `input_tokens_est = ceil((system_prompt_chars + input_chars) / 1.0)` — i.e. a conservative **1 character ≈ 1 token**. English averages ≈ 4 characters per token; Thai script usually needs more tokens per character than English, so one token per character is chosen as a deliberately pessimistic estimate (not measured for this tokenizer — compare with actual `usage` in `ai_calls` during the first days; the `count_tokens` endpoint is not used, to avoid an extra request per call). After the call the reservation is replaced by the actual cost from the response `usage`.

**Expected monthly Claude cost at default settings** (prices per MTok from the Claude API reference, cached 2026-11-03; thinking billed as output). **Assumptions:** 100 new articles/day analysed; per analysis ≈ 1 500 input tokens (≈ 500 system prompt + ≈ 1 000 article/RSS text) and ≈ 600 output tokens (≈ 250 JSON + adaptive thinking at `medium`); one brief/day ≈ 15 000 in / 4 000 out; one themes run/day ≈ 30 000 in / 5 000 out; 30 days; no cache hits; +10 % for retries. Monthly tokens ≈ 5.85 M input, 2.07 M output (before the 10 %).

| Model (`CLAUDE_MODEL`) | Input / output $ per MTok | Estimated $/month | Suggested `CLAUDE_DAILY_BUDGET_USD` (≈ 2× daily expectation) |
|---|---|---|---|
| `claude-opus-5-5` | $4 / $20 | (23.40 + 41.40) × 1.1 ≈ **$71** | ≈ $5 |
| `claude-sonnet-5-5` | $2 / $10 | (11.70 + 20.70) × 1.1 ≈ **$36** | ≈ $2.50 |
| `claude-haiku-5-5` | $0.10 / $0.50 (prompts ≤ 100K tokens) | (0.59 + 1.04) × 1.1 ≈ **$1.80** | ≈ $0.15 |

The budget must also cover the worst-case reservation of one call: with Opus 5.5, one analysis reserves ≈ (12 500 × $4 + 4 000 × $20) / 1 M ≈ $0.13, so a budget below ≈ $0.50/day would block most calls. These are planning estimates; read real token counts from `ai_calls`. Any model change must be followed by the NFR-AI02 sentiment spot check.

**Throughput vs. p90 (FR-A02, NFR-P03)** [D-042, D-065]: with Claude latency `t ≈ 15–40 s` per analysis and `ANALYSIS_CONCURRENCY = 2`, a burst of `N` new articles finishes in ≈ `N × t / 2`. `MAX_NEW_PER_RUN = 16` keeps a full slot within ≈ 4 min at `t = 30 s` (plus ≈ 1 min ingest = 5 min). Typical load (≈ 100 articles/day over ≈ 27 slots ≈ 4 per slot) completes in ≈ 1 min. If `t` is higher in practice (e.g. 40 s), the derived cap drops to 12 or `ANALYSIS_CONCURRENCY` can be raised (cost depends on calls, not concurrency). The first run after enabling AI is a backfill and is excluded from the p90 measurement.

### Frontend Architecture

Unchanged (D-003). Configuration-only actions: at cut-over `NEXT_PUBLIC_API_URL` points to v2 — because `NEXT_PUBLIC_*` values are inlined at **build time**, the frontend must be **rebuilt and redeployed** after changing it (D-059). `NEXT_PUBLIC_N8N_CHAT_URL` stays empty (D-026).

### Infrastructure & Deployment

**Hosting** [D-045 — replaces D-021]: one container (distroless static, non-root), host-agnostic.

| Host | Free terms (verified 2026-12-05) | Meets NFR-P03 / FR-N01? | Status |
|---|---|---|---|
| **Fly.io Free plan** | Announced 2026-11-23: $5 usage/month, covers "a hobby app on a shared-cpu-1x Machine, running all month (with no sleeping!)". Card requirement and behaviour beyond the $5 ("move to Pay As You Go", nothing shut off) **not fully verified** | Yes — always on | **Preferred. ⏳ OWNER gate before the deployment epic:** owner confirms card requirement and that usage beyond $5 cannot silently bill (e.g. spending limit or alerts) |
| **Render Free web service** | 750 instance-h/month, 0.1 CPU / 512 MB, spins down after 15 min without inbound traffic, ~1 min spin-up | **No.** Articles ingested at a tick are analysed only while the instance stays awake; scheduled GitHub Actions can be delayed or skipped, so neither the 30-min cadence nor the 5-min p90 can be guaranteed | Fallback only, accepted as "degraded" by the owner if chosen |
| Koyeb Free | 1 web service, 512 MB / 0.1 vCPU, sleeps after 1 h idle, Frankfurt / Washington only | No (same as Render, farther away) | Not recommended |
| Railway, Cloud Run, Oracle Always Free | trial / billing account / card | — | Out |

On a sleeping host, `.github/workflows/tick.yml` calls `POST /internal/tick` at the FR-N01 cadence; the tick drains due work up to `TICK_MAX_JOBS` / `TICK_MAX_SECONDS` so the request returns before platform timeouts. Not needed on an always-on host.

**CI** [D-030]: add a `backend-go` job to `.github/workflows/ci.yml`: `go vet`, `golangci-lint` v2, `sqlc diff`, `go test -race ./...` (unit), then `go test -race -tags integration -p 1 ./...` against a `postgres:18` service container [D-099].

**Environment configuration** [D-028]: env vars parsed once at boot into a typed `config.Config` (stdlib); missing required infrastructure vars → exit with a clear message. AI vars (`CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD`, `ANTHROPIC_API_KEY`) are optional at boot — if any is missing, AI is disabled (D-040) rather than the process failing. Queue/spend tuning vars added in r3: `ANALYSIS_CONCURRENCY` (2), `ANALYSIS_BUDGET_SHARE` (0.8), `MAX_NEW_PER_SOURCE_PER_RUN` (10), `MAX_NEW_PER_RUN` (derived, 16), `JOB_MAX_DEFERRALS` (50); r3.3: `NEAR_DUP_THRESHOLD` (0.5; `0` = off; else 0.3–1), `NEAR_DUP_WINDOW_HOURS` (24), `MAX_NEW_PER_SOURCE_PER_DAY` (30); `CLAUDE_DAILY_CALL_LIMIT` and `CLAUDE_RPM` no longer exist. `backend-go/.env.example` documents every variable.

**Monitoring & logging** [D-051]: slog JSON to stdout. `/internal/stats` returns the pinned body (D-098): queue counts by lane and status, oldest queued age, dead job count, deferred job count by outcome, last success per schedule, articles ingested/analysed in the last 24 h, **% analysed within 5 min** (24 h and 7 d), Claude spend today vs budget and vs analysis share, AI enabled flag (`"ai":"enabled"|"disabled"`), build version.

**Scaling:** exactly one instance (D-092 boot recovery assumes it).

**Cut-over plan** [D-059]: (1) deploy v2 alongside v1; (2) structural parity tests pass; (3) owner sets `CLAUDE_MODEL` + budget and confirms sources; (4) frontend preview build with `NEXT_PUBLIC_API_URL` = v2, checked; (5) production frontend **rebuilt and redeployed** with the new value; (6) v1 backend and n8n docs kept as history (deletion ⏳ OWNER).

### Domain Isolation [D-036]

Kept as instructed by the owner. Every domain-specific element has exactly one home, so a domain change edits config/prompt files, not the pipeline:

| Domain-specific element | Single home | Pipeline depends on |
|---|---|---|
| Source list, `outlet`, category mode per source (fixed `category` or per-article `default_category` + `category_map`), optional `max_per_day` and `max_content_chars` | `backend-go/config/sources.json` (embedded default, `SOURCES_FILE` override) | `domain.Source` |
| Category keyword rules (per-article sources) | `backend-go/config/category_rules.json` (embedded) | `ingest.Categorize` |
| Category set, sector labels (from v1 `prompts.py`: Banking, Finance, Energy, Technology, Materials, Healthcare, Consumer, Industrial, Real Estate, Utilities), sentiment/direction unions, ticker reference list (empty until OQ-2) | `internal/domain/catalog.go` | typed values from `domain` |
| Claude prompts + output schemas | `internal/domain/prompts/*.md`, `*.schema.json` | `ai.Client` (prompt name + input → validated struct) |
| Market-data provider | `internal/market` (`Provider` interface, `none` only) | interface only |

Caveat: categories and the sentiment/direction unions are also part of the HTTP contract and `frontend/src/types/index.ts`, so changing them is a contract change that touches the frontend.

### Decision Impact Analysis

**Implementation sequence (gates in bold):**
1. Scaffold module, config, logging, HTTP server, `/health`, CI job; record v1 golden fixtures under a frozen clock.
2. Migrations + sqlc queries + dev seed.
3. Read endpoints with structural parity tests.
4. The two retained webhooks (auth, rate limit, idempotency, dedupe order).
5. Job queue (post-commit wake, lanes, DB-armed timer) + scheduler + `/internal/tick`, `/internal/stats` + housekeeping.
6. Ingestion job (sources config, freshness filter, caps, normalised hash). **Gate: owner confirms sources (OQ-1).**
7. **Gate: owner sets `CLAUDE_MODEL` + `CLAUDE_DAILY_BUDGET_USD`.** Analysis job + budget service.
8. Daily brief + themes jobs.
9. **Gate: owner confirms host billing terms (Fly.io) or accepts Render's degraded mode.** Deployment, Neon, cut-over (frontend rebuild).
Each epic ends with a `docs/debugging-guide-go.md` chapter (D-031).

**Cross-component dependencies:** `store.WithTx` post-commit hooks are a prerequisite for the queue; the budget service sits between the analysis-lane worker loop / pipeline handlers and `ai`; themes/brief depend on analyses; the Neon budget depends on workers never polling, deferrals always carrying a concrete future `run_at`, and `/health` never touching the DB; contract parity depends on the serialization rules below.

---

## Implementation Patterns & Consistency Rules

### Pattern Categories Defined

**Critical conflict points identified: 26** — places where two AI agents (or the owner and an agent) would plausibly write incompatible Go code: nil slice vs `[]`, `omitempty`, timestamp format, date-only fields, nullable sub-objects, error wrapping, context passing, logger access, transaction ownership and post-commit hooks, attempt accounting, where SQL lives, package naming, test location, retry classification, idempotency keys, dedupe order, log field names, budget checks, and so on. Each is pinned below.

### Naming Patterns

**Database:** tables plural snake_case; columns snake_case; **API field name = column name** where the field exists in both. PK `id` unless the natural key is the contract (`brief_date`, `theme_id`, `news_id`). FK `<referenced singular>_id`. Indexes `idx_<table>_<cols>`, unique `uq_<table>_<cols>`, checks `ck_<table>_<rule>`. Migrations `NNNNN_<verb>_<object>.sql` with goose Up/Down.

**API:** fixed by the v1 contract (snake_case keys, existing paths). New routes only under `/internal/`. Headers: `X-Request-ID`, `Authorization: Bearer`.

**Go code:** short lowercase singular package names named for what they provide (`store`, `jobs`, `scheduler`, `ai`, `httpapi`, `domain`, `ingest`, `market`, `service`, `pipeline`) — never `util`/`common`/`helpers`/`models`. MixedCaps, acronyms in caps (`NewsID`, `sourceURL`). Sentinel errors `ErrX`, error types `XError`, constructors `NewX`. Interfaces defined in the consumer package, 1–3 methods. Files snake_case. Job kinds, lanes, schedule names, outcomes: snake_case strings used identically in DB, logs and config. Env vars SCREAMING_SNAKE with area prefix (`CLAUDE_`, `JOB_`, `ANALYSIS_`).

### Structure Patterns

- **Layering (one direction):** `httpapi` / `pipeline` → `service` → `store` (sqlc) → PostgreSQL; `pipeline` → `ai` (pure) and `ingest`; everyone → `domain`. Handlers never import `store`. *Spring comparison:* Controller → Service → Repository, wired by hand in `cmd/ask/main.go`.
- **Dependency injection:** constructor injection in `main.go`; no package-level dependency variables (pool, logger, clients). Package-level vars only for constants, embedded files, compiled regexps.
- **SQL:** only in `internal/store/queries/*.sql`; generated code in `internal/store/sqlc/` (never hand-edited; `make generate`).
- **Transactions:** owned by `service` via `store.WithTx(ctx, func(tx store.Tx) error)`. `tx.AfterCommit(func())` registers hooks that run only after a successful `COMMIT`. `jobs.Enqueue` always uses it to notify the lane. Ingest-and-enqueue is one transaction.
- **Claude calls:** only `pipeline` handlers call `ai.Client`, and only under a budget reservation (taken by the analysis-lane worker loop before claiming, or by the brief/themes handler itself); they always finish with `AIBudget.Settle(...)` (writes `ai_calls`) — including on error.
- **Tests:** co-located `_test.go`. Unit tests are parallel-safe (`t.Parallel()` allowed). Integration tests [D-099]: build tag `integration` (`//go:build integration`), run only with `go test -tags integration -p 1 ./...` (one package at a time against the shared `TEST_DATABASE_URL`); each test truncates the tables it uses before it runs; **no `t.Parallel()`** in integration tests. Contract fixtures in `backend-go/testdata/contract/`.
- **Assets:** embedded under the owning package (`internal/domain/prompts/`, `internal/store/migrations/`, `internal/httpapi/legacy/`); deployable domain config in `backend-go/config/` (`sources.json`, `claude_prices.json`).

### Format Patterns

**API DTOs (contract parity — the #1 source of silent bugs):**
1. DTOs live only in `internal/httpapi/dto.go`, one per v1 Pydantic model, same field names and order, every field tagged `json:"snake_name"`. **Never `omitempty`.**
2. Nullable values are pointers and encode as `null`: `ai_analysis`, `last_updated`, `top_article_id`, and `StockImpact.Reason *string` [D-061]. Lists are **never nil** — map through `nonNil(xs)` so empty lists encode as `[]`.
3. **Pinned timestamp format** [D-046]: every `time.Time` is converted to UTC and encoded with the layout `2006-01-02T15:04:05.000000Z` (always 6 fractional digits, `Z`) via one `domain.Timestamp` type; there is a unit test asserting the exact string for a known instant. (Pydantic emits the input's offset and variable fractions; parity tests therefore compare parsed instants, not strings — see Parity testing.)
4. Date-only (`brief_date`): `domain.Date`, encodes `"YYYY-MM-DD"`.
5. Floats `float64`; non-finite values rejected on input.
6. Unions: `type Sentiment string` with constants and `Valid()`; same for `Direction`, `Category`. Validated on every inbound path (HTTP, Claude output, source parse).
7. `stock_impacts` [D-061]: `[]StockImpact` (`symbol`, `direction`, `reason *string`). Production articles always have `stock_impacts: []` and `featured: false` (v1 parity — v1 ingestion set the same); only the dev seed has values. `featured` may be set through the `news-ingest` webhook payload (v1 parity).
8. Inbound JSON: decoder with `MaxBytesReader`; unknown fields ignored (Pydantic default); required fields decoded into pointer fields so "missing" ≠ zero value; errors aggregated into the FastAPI 422 list shape with `loc` `["body", <field>]`; query-param errors use `["query", <param>]` [D-062].
9. Responses only via `writeJSON(w, status, v)` / `writeError(w, status, detail)`.

**Parity testing** [D-046 🔁 → D-073]: golden fixtures are recorded by **one method only**: `scripts/record_v1_fixtures.sh` starts the v1 FastAPI app with its seed data inside a throwaway virtualenv where the `freezegun` package pins "now" to a fixed instant (`2026-06-22T03:00:00Z`) for the whole process, then saves each response; v1 source files are not modified. Go tests use `clock.Fixed` at the same instant. Comparison is **structural** (`contract_test.go`): (a) identical key sets at every level; (b) identical JSON types per key — `null` vs `[]` differences fail; (c) timestamps parsed and compared as instants; (d) **ids:** seed ids (`news-001` …) compared exactly; server-generated ids (`event_id` and ids of articles created during the test) compared **by format** (UUIDv4 regex), never by value; (e) list order compared; (f) status codes and `detail` strings compared exactly; (g) FastAPI 422 bodies compared on `loc` only. (`freezegun` version not verified; it is a recording-time tool only.)

**Example (good):**
```go
type NewsListResponse struct {
    Items       []NewsItemDTO     `json:"items"`        // always non-nil
    LastUpdated *domain.Timestamp `json:"last_updated"` // null when feed empty
}
```
**Anti-pattern:** `` Items []NewsItemDTO `json:"items,omitempty"` `` — drops the key; the frontend reads `undefined`.

### Communication Patterns

**Jobs:**
- Created only via `jobs.Enqueue(ctx, tx, jobs.Spec{Kind, Key, Payload, RunAt, MaxAttempts})`; lane derived from kind.
- Payloads small, versioned, ids only (`{"v":1,"news_id":"…"}`) in `internal/jobs/payloads.go`; handlers re-read from DB.
- Idempotency key formats (fixed): `slot:<RFC3339 UTC slot>`, `news:<id>:prompt:<version>`, `date:<YYYY-MM-DD Bangkok>`. Duplicate enqueue = no-op.
- Handler signature `func(ctx context.Context, job jobs.Job) jobs.Result`. Results and their effect on `attempts`/`run_at` are exactly the table in *Job results and attempt accounting*: `Done`, `Retry`, `RetryWith` (payload patch, e.g. `retry_with_more_tokens`), `Defer` (no attempt), `Permanent`. Retry state lives in the payload, never in memory.

**State:** no in-memory domain state. In-memory only: scheduler `last_slot` cache, the lane timers (re-derived from the DB whenever a worker finds no due job), lane notifiers, and today's spend + in-flight budget reservations (loaded from `ai_calls` at boot).

**Logging** [D-051 — replaces D-019]:
- `log/slog` JSON handler on stdout; level from `LOG_LEVEL`. Logger injected; request/job attributes carried in `ctx` (`logx.From(ctx)`).
- Standard keys (exact): `request_id`, `job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `schedule`, `news_id`, `source`, `method`, `path`, `status`, `duration_ms`, `err`, `model`, `input_tokens`, `output_tokens`, `cost_usd`.
- `request_id` from `X-Request-ID` (validated) or generated; echoed in the response; stored on jobs enqueued by that request (`jobs.request_id`). Pipeline items are followed by `news_id` (ingest log → `analyze_article` job → `ai_calls`).
- Levels: DEBUG internals; INFO one line per request and per job start/finish; WARN retryable failure, budget or overload deferral, source failure, AI disabled (once, at boot); ERROR dead job, 5xx, startup failure. Never log secrets, article bodies or full prompts.

### Process Patterns

**Errors:** wrap with context (`fmt.Errorf("store: insert news %s: %w", id, err)`), check with `errors.Is/As`. Sentinels in `domain`: `ErrNotFound`, `ErrArchived`, `ErrConflict`; `domain.ValidationError{Fields}`. HTTP mapping: NotFound→404, Archived→410, Validation→422, Unauthorized→401, rate limit→429, else 500 (generic body, logged with `request_id`). No `panic` in request/job paths; recover middleware/wrapper converts panics. *Java comparison:* `@ControllerAdvice`, but errors are returned values.

**Context:** first parameter of every I/O function; never stored in structs; the job timeout context is created only after the worker has waited, reserved budget and claimed.

**Idempotency (NFR-R01):** every write is safe to run twice (`ON CONFLICT` on the business key or upsert); v1 status semantics reproduced (`created`/`duplicate`, `attached`/`updated`).

**Time:** never `time.Now()` in business code — inject `clock.Clock`; compute `now` once per request/job.

**Retries:** only the job queue retries; no retry loops in handlers or clients; SDK retries off; source fetches are retried by the next slot.

**Loading states:** frontend-owned; backend keeps `ai_analysis: null` (pending) distinct from errors and never 5xx because the pipeline is behind or AI is disabled.

### Debugging & Code-Tracing Guide Requirement [D-031]

`docs/debugging-guide-go.md` is required and updated in the last story of every v2 epic. Minimum contents for a Java engineer new to Go:
1. Delve: `dlv debug ./cmd/ask`, VS Code `backend-go/.vscode/launch.json`, breakpoints in HTTP and job handlers, `dlv test ./internal/service -- -test.run TestIngest`.
2. Tracing a request: `X-Request-ID` → logs → handler → service → sqlc query name in the wrapped error.
3. Tracing a pipeline item: `news_id` / `job_id` in logs → documented SQL: list queued/dead jobs by lane and kind, show one job's history, re-queue a dead job (`UPDATE jobs SET status='queued', run_at=now(), attempts=0 WHERE id=$1`), today's Claude spend from `ai_calls`, articles analysed within 5 min — plus reading `/internal/stats` and calling `/internal/tick`.
4. Per-epic chapter: new code paths, the log lines they emit, common failures (Neon cold start, AI disabled, budget deferral, Claude refusal/truncation, 422 parity mismatch, nil slice → `null`, post-commit hook not firing) and how to diagnose each.
5. Go-vs-Java gotchas: nil interfaces, goroutine leaks and `ctx`, `defer` order, `go test -race`, loop-variable semantics since Go 1.22.

### Enforcement Guidelines

**All AI agents MUST:**
- Keep the v1 contract structurally identical (DTO rules, pinned timestamp, `domain.Date`) and add a structural parity test for every frontend route touched.
- Put SQL only in `internal/store/queries`; regenerate with sqlc.
- Make every write idempotent; enqueue follow-up jobs in the same transaction; notify lanes only through post-commit hooks.
- Never poll the DB while idle; never touch the DB in `/health`.
- Never call Claude outside `pipeline` → `AIBudget.Reserve` → `ai.Client` → `AIBudget.Settle`.
- Count an attempt only when work ran or Claude was called; deferrals never consume attempts.
- Pass `context.Context` first; inject `clock.Clock`; log with the standard keys.
- Keep domain content in its single home (D-036).
- Update `docs/debugging-guide-go.md` in each epic's last story.

**Enforcement:** `gofmt`, `go vet`, `golangci-lint` v2 with the pinned `.golangci.yml` below [D-101], `sqlc diff`, structural parity tests and the queue integration tests in CI; `bmad-code-review` checks this section. Violations are fixed or logged in `deferred-work.md`; pattern changes require a decision-log entry.

**`.golangci.yml` (pinned)** [D-101] — linters: govet, staticcheck, errcheck, ineffassign, unused, gosec, revive (with the `exported` rule disabled, so doc comments are not forced — "no *what* comments" stays the rule), errorlint, contextcheck, bodyclose, sqlclosecheck. revive rules are listed explicitly because a `rules` list replaces revive's defaults:

```yaml
version: "2"
linters:
  default: none
  enable: [govet, staticcheck, errcheck, ineffassign, unused, gosec, revive, errorlint, contextcheck, bodyclose, sqlclosecheck]
  settings:
    revive:
      rules: # revive defaults minus `exported`
        - name: blank-imports
        - name: context-as-argument
        - name: context-keys-type
        - name: dot-imports
        - name: empty-block
        - name: error-naming
        - name: error-return
        - name: error-strings
        - name: errorf
        - name: increment-decrement
        - name: indent-error-flow
        - name: package-comments
        - name: range
        - name: receiver-naming
        - name: redefines-builtin-id
        - name: superfluous-else
        - name: time-naming
        - name: unexported-return
        - name: unreachable-code
        - name: unused-parameter
        - name: var-declaration
        - name: var-naming
formatters:
  enable: [gofmt]
```
The file is checked with `golangci-lint config verify` in the scaffold story (schema not run against v2.15.0 while writing this document).

### Pattern Examples

**Good:**
```go
// service layer: one unit of work, idempotent, job enqueued in the same tx, lane notified after COMMIT
func (s *News) Ingest(ctx context.Context, in domain.NewArticle) (id, status string, err error) {
    err = s.store.WithTx(ctx, func(tx store.Tx) error {
        row, inserted, err := s.insertOrGetExisting(ctx, tx, in) // URL first, then normalised hash
        if err != nil {
            return fmt.Errorf("ingest %s: %w", in.SourceURL, err)
        }
        id, status = row.ID, "duplicate"
        if !inserted {
            return nil
        }
        status = "created"
        if !s.ai.Enabled() { // D-064: no AI jobs while AI is disabled
            return nil
        }
        return s.jobs.Enqueue(ctx, tx, jobs.AnalyzeArticle(row.ID, prompts.Version("analysis"))) // registers tx.AfterCommit(notify)
    })
    return id, status, err
}
```

**Anti-patterns:** package-level `*pgxpool.Pool`; `time.Now()` inside store helpers; `for { time.Sleep(time.Second); claim() }`; notifying a lane before `COMMIT`; incrementing `attempts` at claim time; deferring with a short fixed interval just to re-check (creates DB wakes); keeping retry state in memory instead of the payload; calling the Anthropic SDK outside `internal/ai`; `json:"items,omitempty"`; `brief_date` as `time.Time`; retry loops in handlers; logging `ANTHROPIC_API_KEY` or the whole `Config`.

---

## Project Structure & Boundaries

### Complete Project Directory Structure

v2 lives in a new top-level directory **`backend-go/`** next to the untouched v1 `backend/` (needed to record parity fixtures; removing v1 is an owner decision) [D-032].

```
AlphaBrief/                                  # repo root (existing)
├── backend/                                 # v1 Python — unchanged; parity-fixture source
├── frontend/                                # Next.js — unchanged (rebuilt at cut-over only)
├── backend-go/                              # NEW — ASK v2 API + workers
│   ├── go.mod / go.sum
│   ├── Makefile                             # run, test, test-integration, lint, generate, migrate, fixtures, docker
│   ├── Dockerfile                           # multi-stage: golang:1.27 → distroless/static (non-root)
│   ├── docker-compose.yml                   # local postgres:18
│   ├── .env.example                         # every env var documented, no real values
│   ├── .golangci.yml
│   ├── sqlc.yaml                            # engine postgresql, sql_package pgx/v5
│   ├── .vscode/launch.json                  # Delve: run server, debug test
│   ├── README.md
│   ├── cmd/ask/main.go                      # wiring only: config → logger → migrate (direct URL) → pool (pooled URL) → services → http + scheduler + worker lanes; signals
│   ├── config/
│   │   ├── sources.json                     # DOMAIN: sources + fixed category or per-article mode (OQ-1, ⏳ OWNER); prod list empty
│   │   ├── category_rules.json              # DOMAIN: keywords per category for per-article sources (D-418)
│   │   └── claude_prices.json               # $/MTok per model id (input, output, cache read); AI refuses to start without an entry for CLAUDE_MODEL
│   ├── scripts/
│   │   └── record_v1_fixtures.sh            # runs v1 FastAPI with frozen clock + seed, saves responses to testdata/contract
│   ├── internal/
│   │   ├── config/        config.go  config_test.go          # typed Config, Load(), AI-enabled computation, redaction
│   │   ├── logx/          logx.go                            # slog setup, ctx helpers, standard keys
│   │   ├── clock/         clock.go                           # Clock interface; Asia/Bangkok (embeds time/tzdata)
│   │   ├── domain/                                           # DOMAIN boundary
│   │   │   ├── types.go                                      # NewsItem, AIAnalysis, DailyBrief, Theme, StockImpact, errors
│   │   │   ├── catalog.go     catalog_test.go                # categories, sectors (from v1 prompts.py), unions, ticker list (empty until OQ-2)
│   │   │   ├── timestamp.go   timestamp_test.go              # pinned UTC format; Date type
│   │   │   ├── normalize.go   normalize_test.go              # content normalisation + SHA-256 (x/net/html)
│   │   │   └── prompts/
│   │   │       ├── prompts.go                                # //go:embed, Version(name), Load(name)
│   │   │       ├── versions.json                             # per-prompt version + sha256 (D-097)
│   │   │       ├── analysis.md  analysis.schema.json         # analysis.md carried over from v1 SYSTEM_PROMPT
│   │   │       ├── daily_brief.md  daily_brief.schema.json   # key_developments 3–5
│   │   │       ├── themes.md  themes.schema.json
│   │   │       └── prompts_test.go                           # hash of each prompt+schema matches versions.json
│   │   ├── store/
│   │   │   ├── store.go                                      # pool, WithTx + AfterCommit hooks, Ready()
│   │   │   ├── tx_test.go                                    # hooks run after commit, not after rollback
│   │   │   ├── migrate.go                                    # goose over embedded FS on DATABASE_URL_DIRECT, advisory lock
│   │   │   ├── migrations/
│   │   │   │   ├── 00001_create_news_items.sql
│   │   │   │   ├── 00002_create_ai_analyses.sql             # FK ON DELETE CASCADE, nullable model/prompt_version
│   │   │   │   ├── 00003_create_daily_briefs.sql
│   │   │   │   ├── 00004_create_themes.sql                  # themes (superseded_at) + theme_articles (cascades)
│   │   │   │   ├── 00005_create_market_tables.sql
│   │   │   │   ├── 00006_create_jobs_and_schedule_runs.sql  # lane, outcome, request_id
│   │   │   │   └── 00007_create_ai_calls.sql                # cost_usd, outcome
│   │   │   ├── queries/     news.sql analyses.sql briefs.sql themes.sql market.sql jobs.sql ai_calls.sql housekeeping.sql
│   │   │   ├── sqlc/                                         # GENERATED — do not edit
│   │   │   ├── seed.go                                       # dev-only demo seed (SEED_DEMO_DATA=true)
│   │   │   └── store_integration_test.go                     # incl. purge with themes + analyses present
│   │   ├── service/
│   │   │   ├── news.go        news_test.go                   # list/get/categories; Ingest (URL → hash dedupe, enqueue); AttachAnalysis (webhook)
│   │   │   ├── brief.go       brief_test.go                  # today/yesterday fallback (Bangkok); Save
│   │   │   ├── themes.go      themes_test.go                 # active/archived; ReplaceActiveSet (server-computed fields)
│   │   │   ├── market.go                                     # read stored snapshot/sectors
│   │   │   ├── aibudget.go    aibudget_test.go               # in-memory Reserve/Settle, USD budget, analysis share, price table, 1 char ≈ 1 token estimate
│   │   │   ├── housekeeping.go
│   │   │   └── stats.go                                      # /internal/stats queries
│   │   ├── jobs/
│   │   │   ├── queue.go                                      # Enqueue (+AfterCommit wake), claim, complete, retry, defer, dead, interrupted re-queue, boot recovery of all running jobs (D-092)
│   │   │   ├── lane.go        lane_test.go                   # worker loop (wait → [reserve] → claim → run), notifier, DB-armed timer, budget deferral, recover, timeouts
│   │   │   ├── result.go                                     # Done/Retry/RetryWith/Defer/Permanent
│   │   │   ├── backoff.go     backoff_test.go
│   │   │   ├── payloads.go                                   # versioned payloads + key builders + kind→lane
│   │   │   └── queue_integration_test.go                     # enqueue-in-tx → run; rollback → not; timer; boot recovery; deferral cap
│   │   ├── scheduler/
│   │   │   ├── schedule.go    schedule_test.go               # IntervalInWindow, Every, DailyAt; Next()
│   │   │   └── scheduler.go   scheduler_test.go              # minute loop, in-memory last_slot, catch-up, Tick()
│   │   ├── pipeline/                                         # one job kind per file
│   │   │   ├── ingest.go        ingest_test.go               # freshness filter, per-source cap, per-source errors
│   │   │   ├── analyze.go       analyze_test.go              # (reserved by lane) → stale check → ai → drop invalid items (WARN) → upsert → settle
│   │   │   ├── brief.go         brief_test.go                # slot date, published_at window, skip on no input
│   │   │   ├── themes.go        themes_test.go               # group filtering, replace active set
│   │   │   └── housekeeping.go
│   │   ├── ingest/
│   │   │   ├── sources.go                                    # load + validate config/sources.json and config/category_rules.json
│   │   │   ├── categorize.go    categorize_test.go           # per-article category: feed tag → keyword rules → default (D-417)
│   │   │   ├── rss.go           rss_test.go                  # gofeed, timeout, 5 MiB cap → domain.NewArticle
│   │   │   └── testdata/*.xml
│   │   ├── ai/                                               # pure Claude wrapper (no budget, no DB)
│   │   │   ├── client.go        client_test.go               # structured output (or strict-tool fallback), outcome mapping, paragraph truncation
│   │   │   └── errors.go
│   │   ├── market/
│   │   │   └── provider.go                                   # Provider interface + "none"; no job until a provider is chosen (D-052)
│   │   └── httpapi/
│   │       ├── server.go                                     # routes, timeouts, 307 slash redirects
│   │       ├── middleware.go                                 # request id, logging, recover, CORS, per-IP limit + bearer auth (machine routes), max body
│   │       ├── dto.go                                        # v1 contract DTOs
│   │       ├── respond.go                                    # writeJSON / writeError / FastAPI-style 422 (body + query loc)
│   │       ├── news.go  brief.go  trends.go  market.go  webhooks.go  internal.go  health.go
│   │       ├── legacy/      overview.json  ticker.json  indices.json
│   │       └── contract_test.go                              # structural parity tests
│   └── testdata/contract/                                    # v1 responses recorded under a frozen clock
├── docs/
│   ├── api.md                               # UPDATE: v2 section (webhook auth, dropped webhooks, 422 limits on ai-analysis, /ready, /internal/*); frontend routes unchanged
│   ├── architecture.md                      # UPDATE at cut-over (v1 kept as history)
│   ├── debugging-guide-go.md                # NEW — required, one chapter per v2 epic, includes job SQL
│   ├── deployment-v2.md                     # NEW — Neon (pooled + direct URLs), host, secrets, cut-over incl. frontend rebuild
│   └── n8n-setup.md                         # unchanged (historical)
└── .github/workflows/
    ├── ci.yml                               # UPDATE: backend-go job
    └── tick.yml                             # NEW only if the Render fallback is chosen
```

### Architectural Boundaries

**API boundaries:**
- Public read API (no auth, no app-level rate limit): `/`, `/health`, `/ready`, `/news/*`, `/daily-brief/`, `/trends/*`, `/market/*`.
- Machine write API (`WEBHOOK_TOKEN`, per-IP limit): `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis` — manual backfill/correction only.
- Operator API (`INTERNAL_TOKEN`, per-IP limit): `POST /internal/tick`, `GET /internal/stats`.
- Only `httpapi` knows HTTP; it depends on `service` and `domain`.

**Component boundaries:**
- `scheduler` knows schedules and `jobs.Enqueue`; nothing about news.
- `jobs` knows rows, lanes, backoff, deferrals, results; nothing about news.
- `pipeline` orchestrates one kind per file using `service`, `ingest`, `ai`.
- `ai` is the only importer of the Anthropic SDK and is pure (input → result + usage + outcome); `ingest` the only importer of gofeed; `store` the only importer of pgx/sqlc; `domain/normalize.go` the only user of x/net/html.

**Service boundaries:** `service` holds every rule shared by HTTP and jobs (dedupe order, upsert semantics, fallback, archive/supersede, Bangkok dates, budget). `/webhooks/news-ingest` and `pipeline/ingest.go` both call `service.News.Ingest`.

**Data boundaries:** PostgreSQL is the single source of truth; access only via `store`; transactions opened only by `service`; post-commit hooks are the only bridge from data writes to in-memory signals.

### Requirements to Structure Mapping

| Requirement | Primary locations | Tests | Coverage |
|---|---|---|---|
| FR-N01 schedule | `scheduler/schedule.go`, `pipeline/ingest.go` | `schedule_test.go` (windows, weekends, overlap collapse) | Full on always-on host; **not guaranteed on Render fallback** |
| FR-N02, NFR-D01 attribution | `domain/types.go`, `ingest/rss.go`, migration 00001 | `rss_test.go`, store integration | Full |
| FR-N03 one category | `config/sources.json` (fixed or per-article), `config/category_rules.json`, `ingest/categorize.go`, `domain/catalog.go`, CHECK | `catalog_test.go`, `categorize_test.go` (labelled mixed feed) | Full; accuracy measured on real sources in Story 5.4 (D-423) |
| FR-N04 dedup | `service/news.go` (URL → normalised hash → headline near-duplicate on the RSS path), `pipeline/ingest.go` (duplicate-URL set), `domain/normalize.go`, unique keys | `news_test.go`, `normalize_test.go` (incl. labelled headline pairs), webhook tests | **Partial:** same URL and same normalised text on every path; same-language similar headlines from other outlets on the RSS path; cross-language pairs and heavy rewording not detected (D-416, D-428) |
| FR-N05 7-day window, FR-N06 `last_updated` | `service/news.go`, `queries/news.sql`; freshness filter at ingest | parity tests | Full |
| FR-A01, A05 content & union | prompts + schemas, `ai/client.go`, `pipeline/analyze.go`, CHECKs; ticker validation pending OQ-2 | `analyze_test.go` (fake Claude), `prompts_test.go` | Full except ticker list (OQ-2) |
| FR-A02, NFR-P03 ≤ 5 min p90 | `jobs` (post-commit wake, analysis lane), `service/stats.go` | `queue_integration_test.go` | Full on always-on host with AI enabled; **not on Render fallback** |
| FR-A03, NFR-R02 pending | `httpapi/dto.go` (`ai_analysis` → `null`), AI-disabled deferral | parity "pending" fixture | Full |
| FR-A06 timestamp | `pipeline/analyze.go` (server-set) | `analyze_test.go` | Full |
| FR-T01–T04 themes | `pipeline/themes.go`, `service/themes.go`, `httpapi/trends.go` (410) | `themes_test.go`, parity 404/410 | Full (replace-set semantics, D-039) |
| FR-D01–D05 brief | `pipeline/brief.go`, `service/brief.go` | `brief_test.go` (slot date, 00:00–07:00 BKK edge) | Full; weekend/holiday rule pending OQ-3 |
| NFR-R01 idempotency | `service/*`, `jobs/queue.go` | duplicate-delivery tests per webhook and per job | Full |
| NFR-AI01 / AI02 | `domain/prompts/`, `ai_analyses.model/prompt_version` | `prompts_test.go`; manual checklist | Full |
| Market widgets (Epic 6) | `service/market.go`, `httpapi/legacy/`, `market/provider.go` (stub) | parity fixtures | Read-only; live data deferred (D-052) |
| Cost control | `service/aibudget.go`, `ai_calls`, `config/claude_prices.json` | `aibudget_test.go` (analysis share, reservation estimate, deferral to midnight, retries counted) | Full once owner sets model + budget |
| Neon budget | `jobs/lane.go`, `httpapi/health.go` | lane test counting DB calls while idle and after a budget deferral | Estimate only until measured |
| Debuggability | `logx/`, `.vscode/launch.json`, `docs/debugging-guide-go.md` | — | Full |

### Integration Points

**Internal communication:** function calls within one process; asynchronous work only through `jobs` + post-commit wake signals. Goroutines: HTTP server, scheduler loop, worker goroutines per lane (`ANALYSIS_CONCURRENCY` analysis, 1 default), each pulling its own jobs. One root `context` cancelled on SIGTERM.

**External integrations:**

| External | Package | Timeout | Failure behaviour |
|---|---|---|---|
| Neon PostgreSQL | `store` | per-query ctx; connect 10 s (cold start) | request → 500 / `/ready` 503; job → retry |
| Anthropic Claude API | `ai` (called from `pipeline`) | 60 s per call, inside the 90 s job timeout | see outcome mapping (D-055); budget/cap → defer |
| News sources | `ingest` | 20 s per source, 5 MiB cap | skip source this slot, WARN |
| Market data provider | `market` | — | none configured (D-052) |
| Next.js frontend | `httpapi` | server timeouts | n/a |
| GitHub Actions tick (Render fallback only) | `httpapi/internal.go` | `TICK_MAX_SECONDS` | missed tick = later catch-up |

**Data flow (one article):** slot due → `ingest_news` (default lane) → fetch sources → freshness filter + per-source and total caps → `service.News.Ingest` (tx: insert ON CONFLICT + enqueue `analyze_article` if AI enabled; COMMIT; post-commit hook notifies the analysis lane) → a waiting analysis worker reserves budget → claims the newest due job → stale check → `ai.Client` → drop invalid items → upsert `ai_analyses` → settle spend into `ai_calls` → ISR revalidates within 60 s → user sees analysis. 07:00 BKK: `daily_brief` and `cluster_themes` run independently on the default-lane worker.

### File Organization Patterns

- **Configuration:** runtime = env vars (`internal/config`); domain = `backend-go/config/*.json` (embedded defaults, path overrides); tooling config at `backend-go/` root.
- **Source:** by responsibility under `internal/`; one job kind per file in `pipeline/`; one resource per file in `httpapi/`.
- **Tests:** co-located; integration tagged; fixtures in `testdata/`.
- **Assets:** prompts, migrations, legacy fixtures embedded → the binary is the deployable.

### Development Workflow Integration

- **Dev:** `docker compose up -d db` → `make run` (loads `.env`; `MIGRATE_ON_START=true`, `SEED_DEMO_DATA=true`; `CLAUDE_MODEL` unset → AI disabled, no spend) → API on `:8000` (v1 port, so the frontend default works). `SCHEDULER_ENABLED=false` for manual runs via `/internal/tick`.
- **Build:** `make generate` → `go build -trimpath -ldflags "-X main.version=$(git describe)"` → Docker image.
- **Deploy:** container on the chosen host with secrets in its store; migrations on the direct URL under an advisory lock; `/ready` as health check; `docs/deployment-v2.md` runbook including the frontend rebuild at cut-over.

---

## Architecture Validation Results

> **Review history.** r1 claimed "no contradictory decisions" and "no critical gaps"; an independent adversarial review disproved both (3 critical, 11 major, 12 minor findings), and r2 addressed them (D-037…D-063). **r2 was then independently re-reviewed once:** 22 findings fixed, 4 partially fixed (#4, #9, #13, #20), 0 not fixed, plus 8 new defects (N1–N8). **r3** (final revision round) addresses the partials and N1–N8 with D-064…D-074. **r3.1** resolves the 11 technical gaps found while deriving the Go rules (D-076) plus one example fix, with D-091…D-102. **r3.2** applies the implementation-readiness check's technical fixes (D-105…D-111) and records one new owner item with a safe default (D-112, `/market/*` legacy mock data in production). **The r3, r3.1 and r3.2 changes have not been independently re-reviewed** (r3.1 was read by the readiness check, which is not an architecture re-review); statements about them below are the author's self-check.

### Coherence Validation

**Decision compatibility:** Go 1.27 with pgx v5.13 / sqlc v1.31 / goose v3.30 / PostgreSQL 18 is a standard combination; the Anthropic Go SDK's minimum Go version is unverified. The queue now has one concurrency model (r3, D-066): each worker waits for a post-commit notify or the DB-armed timer, reserves budget (analysis lane), claims, runs; boot recovery of every `running` job (D-092), shutdown re-queue without an attempt (D-093); single instance. Deferrals always carry a concrete future `run_at`, so no deferral causes periodic DB wakes (D-064, D-072). AI-disabled-by-default is consistent with "owner decides the model" and with NFR-R02 (articles stay visible as pending). Retained webhooks (2) match the endpoint inventory, structure and tests.

**Contradictions resolved in r3:** dispatcher hand-off vs worker-acquires-before-claim (one worker-pull model, D-066); `/health` additive field vs the frozen contract (reverted, D-068); "retry once" for semantic errors vs model-independent validity (N2 rule, D-069); runtime structured-output fallback vs "one path" (scaffold-time decision, D-071); parity ids "compared exactly" vs generated UUIDs (format comparison, D-073). **Contradictions found and resolved in r2:** "never call Claude twice" vs at-least-once delivery (now stated as one possible repeat per crash); attempts counted at claim vs deferrals (now counted only on real work); themes "upsert by id" vs FR-T04 with model-supplied `last_article_at` (now server-computed + replace-set); housekeeping deleting articles referenced by FK without cascade (now cascades and its own job); migrations' session advisory lock over a transaction pooler (now direct URL); "Render works" vs NFR-P03 (now stated as not meeting it).

**Pattern consistency / structure alignment:** naming, layering, and the single retry owner match the tree; `ai` is pure and budget logic lives in `service`; every decision has a home in the tree.

### Requirements Coverage Validation

See the Coverage column in *Requirements to Structure Mapping*. Summary: FR-N02/N03/N05/N06, FR-A01 (except ticker list)/A03/A05/A06/A07, FR-T01–T04, FR-D01–D05 (except OQ-3 rule), NFR-R01/R02/R03, NFR-D01–D03, NFR-AI01/AI02 are fully supported. **Partially supported:** FR-N04 (r3.3: same-language near-duplicates on the RSS path are covered; cross-language pairs and heavy rewording are not, D-416/D-428), FR-A01 stock tickers (OQ-2 list missing). (r3.3: FR-N03 mixed-topic feeds are now covered, D-406.) **Conditionally supported:** FR-N01 and FR-A02/NFR-P03 only on an always-on host with AI enabled — not on the Render fallback. Frontend-owned FR-UX*, NFR-C*, NFR-ACC01, NFR-P01/P02 are unchanged; the backend preserves their inputs.

### Implementation Readiness Validation

**Decision completeness:** all architectural decisions have rationale and decision-log IDs; library versions verified 2026-12-05. Deliberately left to the owner: Claude model + daily budget, host, news sources, ticker list, market provider.
**Structure completeness:** file-level tree for `backend-go/` and touched repo files.
**Pattern completeness:** 26 conflict points pinned with examples and CI enforcement; queue behaviour backed by required integration tests.

### Gap Analysis Results

**Critical gaps (architecture):** none known after r3 — r3 fixes not independently re-reviewed.

**Owner gates (block specific epics, not the start of implementation):**
1. **Claude model + daily budget** (D-040, D-041 → D-067) — blocks the analysis/brief/themes epics from producing output (AI disabled until set). Cost table provided.
2. **Host billing terms** (D-045) — Fly.io card/overage terms confirmed, or Render's degraded mode explicitly accepted — blocks the deployment epic.
3. **News sources + terms of use** (D-023, PRD OQ-1) — blocks real ingestion (mixed-topic feeds decided by the owner, D-406).

**Important gaps (⏳ OWNER, defaults in place):**
4. SET ticker reference list (PRD OQ-2, D-058) — default: tickers accepted as returned by Claude, format-checked only (uppercase letters/digits/dots, ≤ 10 chars).
5. Near-duplicate dedupe (D-049 → D-404) — deterministic same-language method D-412/D-428 is in scope; cross-language and heavy rewording remain gaps; a paid method only after Story 5.4's measurement (D-416).
6. Weekend/holiday brief (PRD OQ-3, D-054) — default: skip on zero input. Known consequence (readiness M-4): after two consecutive skipped days `GET /daily-brief/` returns 404 because the fallback is yesterday only; part of the D-054 owner decision.
7. Market data provider (D-024 → D-052) — default: no job; endpoints serve stored data (dev seed only).
8. Secrets creation (D-047): `WEBHOOK_TOKEN`, `INTERNAL_TOKEN`, `ANTHROPIC_API_KEY`, DB URLs.
9. Chat widget not replaced (D-026) — chat removed from v2 scope by the owner (D-403).
10. Neon over-budget lever that would relax FR-N01 (D-053) — only if measurement exceeds 70 CU-h/month.
11. Legacy `/market/overview`, `/ticker`, `/indices` mock data in production (D-112) — default: 404 in production, fixtures only with `SEED_DEMO_DATA=true`; `/stocks` hides its overview block.

**Nice-to-have gaps:** OpenAPI generation; metrics export; ETag fetching; Message Batches for brief/themes; a contract field for "analysis permanently unavailable" (UX describes the state, v1 contract has no field — a refused/dead analysis looks "pending"; contract change = owner/PM decision).

### Validation Issues Addressed

All 26 review findings, by number → decision: 1 → D-037; 2 → D-039; 3 → D-040, D-041; 4 → D-038, D-042; 5 → D-043; 6 → D-038; 7 → D-044; 8 → D-045; 9 → D-046; 10 → D-047; 11 → D-048; 12 → D-049; 13 → D-050, D-051, D-047, D-052 (D-036 kept); 14 → D-053; 15 → D-054; 16 → D-038, D-041; 17 → D-061; 18–19 → D-062; 20 → D-055; 21 → D-056; 22 → D-057; 23 → D-058; 24 → D-059; 25 → D-060; 26 → D-063. **r3 (re-review):** partial #4 → D-065 (total per-run cap with arithmetic); partials #9/#13/#20 → covered by N5–N8; N1 → D-064, D-072 (Neon table recounted); N2 → D-069; N3 → D-066; N4 → D-070; N5 → D-068; N6 → D-073; N7 → D-067, D-071; N8 → D-072; validation update → D-074. **r3.1 (D-076 gaps):** tick vs WriteTimeout → D-091; lease recovery → D-092; shutdown-cancel result → D-093; client IP → D-094; JSON 404/405 → D-095; webhook `analysis_at` → D-096; `PROMPT_VERSION` → D-097; stats/tick fields → D-098; integration-test DB sharing → D-099; pgx exec mode via pooler → D-100; golangci/revive `exported` → D-101; Good example enqueues only when AI enabled → D-102. **r3.2 (readiness check):** deferral cap `>=` after increment → D-106; ingest per-source failure → `Done(partial)` → D-107; 5-min metric population (`analysis_tracked`) → D-108; AI-gated slots in memory only → D-109; story ACs/splits/hygiene → D-105, D-110, D-111; legacy market mock data in production → D-112 ⏳ OWNER (default 404). Not decided here: M-4 consecutive-skip brief 404 (belongs to D-054 ⏳ OWNER). Earlier issues (River polling vs Neon, Bangkok `brief_date`, server-side `analysis_at`, webhook auth, theme FK race, 410 missing from `docs/api.md`) remain addressed. **r3.3 (correct course 2026-12-06, owner D-404/D-406/D-422):** PRD not edited → D-411; near-duplicate method/guards/order/no-lock/limit → D-412…D-416; per-article category, keyword rules, no AI category → D-417…D-419; story structure → D-420; derived docs → D-421; category accuracy target → D-423; per-source cap override → D-424 (🔁 rolling daily quota, D-428); concise analysis prompt → D-425; engaging presentation → D-426 ⏳ OWNER (future UX); adversarial review of the correct course → D-428.

### Architecture Completeness Checklist

**Requirements Analysis**

- [x] Project context thoroughly analyzed
- [x] Scale and complexity assessed
- [x] Technical constraints identified
- [x] Cross-cutting concerns mapped

**Architectural Decisions**

- [x] Critical decisions documented with versions
- [ ] Technology stack fully specified — the Claude model, the host and the news sources are intentionally left to the owner (gates 1–3)
- [x] Integration patterns defined
- [x] Performance considerations addressed (throughput-vs-p90 and Neon estimates; both unmeasured)

**Implementation Patterns**

- [x] Naming conventions established
- [x] Structure patterns defined
- [x] Communication patterns specified
- [x] Process patterns documented

**Project Structure**

- [x] Complete directory structure defined
- [x] Component boundaries established
- [x] Integration points mapped
- [x] Requirements to structure mapping complete

### Architecture Readiness Assessment

**Overall Status:** **NOT READY** (by the template rule: an Architectural Decisions item is unchecked). In practice: the scaffold, schema, read-API, webhook and queue/scheduler epics can be implemented once the owner approves the architecture at the 🚦 owner gate; the AI epics need gate 1, real ingestion needs gate 3, and deployment needs gate 2. Status becomes READY WITH MINOR GAPS when gates 1–3 are decided, and an independent re-review of the r3 changes is recommended.

**Confidence Level:** medium — the design is conventional, the external facts used were checked and r2 was re-reviewed once, but the r3 changes have not been re-reviewed, the Neon and throughput numbers are estimates, and four facts are unverified (Anthropic Go SDK minimum Go version and structured-output binding — resolved by the first-epic spike, D-071; Thai characters-per-token ratio — the 1:1 reservation estimate is deliberately pessimistic, D-070; `freezegun` version; Fly.io overage/card terms; exact `postgres:18` patch tag).

**Key Strengths:**
- Contract-preserving rewrite with structural parity tests recorded from v1.
- Reliability patterns each traced to a requirement: transactional outbox with post-commit wake (FR-A02), jittered retries + dead-letter with honest attempt accounting (success metric ≥ 90 %), idempotency by DB keys (NFR-R01), at-least-once semantics stated with their cost impact.
- Owner-controlled spend: no model chosen silently, USD budget with reservation for the daily brief/themes, every call ledgered, cost table per model.
- Designed around the real free-tier limits, with arithmetic and an acceptance threshold.
- Small dependency surface (8 Go modules plus the sqlc tool), explicit SQL, Java/Spring analogies, mandatory debugging guide.
- Domain content isolated (owner instruction).

**Areas for Future Enhancement:** OTel/metrics; River or similar if the database ever becomes always-on; Message Batches for non-urgent AI work; semantic duplicate detection if Story 5.4 shows the need (D-416); "analysis unavailable" contract field; retiring v1 and n8n docs (owner); global (non-Thai) stock news and analysis (D-410); AI chat assistant (D-403); a more engaging feed presentation — frontend/UX work after cut-over (D-426).

### Implementation Handoff

**AI Agent Guidelines:**
- Follow the decisions exactly; consult `decision-log-v2.md` for the why (rows marked 🔁 are superseded — follow the pointer).
- Apply the Implementation Patterns (DTO rules, post-commit notify, the job-result table, worker loop, budget path, no idle polling, no periodic deferral re-checks).
- Respect package boundaries; propose changes via a logged decision.
- Derive the Go agent rules file (`project-context-v2-go.md`) from the Implementation Patterns section.

**First Implementation Priority:** scaffold `backend-go/` (Starter Template Evaluation commands), `GET /health`, typed config, slog logging, CI job — then the structured-output spike (D-071) and `scripts/record_v1_fixtures.sh` to capture v1 responses under a freezegun-frozen clock into `backend-go/testdata/contract/`.
