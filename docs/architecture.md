# Architecture

How ASK fits together today. For the *why* behind each decision (and the requirement it traces to), see the BMAD architecture decision document: [`_bmad-output/planning-artifacts/architecture.md`](../_bmad-output/planning-artifacts/architecture.md).

## System overview

```mermaid
graph LR
    subgraph Sources
        RSS[News RSS / APIs]
        MKT[Market data]
    end

    subgraph Orchestration["n8n Cloud (scheduled workflows)"]
        N8N[n8n]
        CLAUDE[Claude AI]
    end

    subgraph Backend["FastAPI · Python 3.13"]
        WH[/webhooks/*/]
        RD[GET routers]
        MEM[(In-memory stores)]
    end

    subgraph Frontend["Next.js 15 · App Router"]
        NX[Server Components<br/>ISR 60s]
        CHAT[n8n chat widget]
    end

    RSS --> N8N
    MKT --> N8N
    N8N <--> CLAUDE
    N8N -->|POST| WH --> MEM
    RD --> MEM
    NX -->|GET| RD
    CHAT -.->|chat webhook| N8N
```

**Push in, pull out.** n8n is the only writer: it fetches sources, asks Claude for analysis, and POSTs results to idempotent webhooks. Next.js is the only reader: Server Components fetch from FastAPI with a 60-second ISR cache. The frontend never calls n8n for data (the optional chat widget is the one exception, and it is isolated in `N8nChat.tsx`).

## Data pipelines

| Pipeline | Schedule (n8n) | Webhook | Shown in |
|---|---|---|---|
| News ingest | Every 30 min in market hours, every 2h otherwise | `POST /webhooks/news-ingest` | News feed |
| AI analysis | After each ingest | `POST /webhooks/ai-analysis` | `AIInsightBox`, news detail |
| Daily brief | 07:00 Bangkok | `POST /webhooks/daily-brief` | `DailyBriefCard` (home) |
| Theme clustering | Daily, after analysis | `POST /webhooks/themes` | `/trends`, `TrendSummary` |
| Market data | Every 15 min, market hours (Mon–Fri) | `POST /webhooks/market-snapshot`, `/sector-performance` | `TickerBar`, `MarketOverviewWidget`, `SectorHeatmap` |

Exact cron expressions, payloads and env vars: [n8n-setup.md](./n8n-setup.md). End-to-end check: [e2e-validation.md](./e2e-validation.md). The Claude system prompt is version-controlled in `backend/app/ai/prompts.py` and spot-checked with [ai-quality-checklist.md](./ai-quality-checklist.md).

## Backend layout

```
backend/app/
├── main.py            # App, CORS (ALLOWED_ORIGINS), startup seeding, router registration
├── ai/prompts.py      # Version-controlled Claude system prompt + constraints
├── models/schemas.py  # Every Pydantic model (snake_case, AwareDatetime, Literal unions)
├── routers/           # HTTP layer only — validation in, response model out
│   ├── news.py  daily_brief.py  trends.py  market.py
│   └── webhooks.py    # All POST /webhooks/* (idempotent)
└── services/          # State + business rules (thread-safe in-memory stores)
    ├── news_store.py             # dedup by URL / content hash, AI analysis attach
    ├── daily_brief_store.py      # upsert by brief_date
    ├── theme_store.py            # upsert by theme_id, 48h auto-archive
    ├── market_snapshot_store.py  # latest snapshot
    ├── sector_performance_store.py
    └── mock_data.py              # seed data for local demo
```

## Frontend layout

```
frontend/src/
├── app/                     # Routes (Server Components fetch data here)
│   ├── page.tsx             # Home: Daily Brief + market sidebar + news feed
│   ├── news/  news/[id]/    # Feed with category filter · article detail
│   ├── trends/  trends/[id]/# Market themes · theme detail
│   ├── stocks/              # Market overview + sector heatmap
│   └── about/               # Disclaimer and product scope
├── components/              # One file per component, each with a colocated *.test.tsx
├── lib/api.ts               # The only place that calls the backend
└── types/index.ts           # Mirrors backend schemas.py by hand
```

Every async widget sits in its own `<Suspense>` boundary and receives `T | null` (null = fetch failed → error state; empty array = no data). One failing API call never blanks the page.

## Cross-cutting rules

- **Schema parity** — `types/index.ts` mirrors `schemas.py` field-for-field in `snake_case`. Optional Pydantic fields are `T | null` in TypeScript.
- **Constrained values** — sentiment and direction are `Literal`/union types end to end, never free strings.
- **Time** — `AwareDatetime` everywhere, stored as UTC, displayed in Bangkok time (UTC+7).
- **Compliance** — every surface showing AI output renders a non-removable disclaimer.
- **Accessibility** — WCAG 2.1 AA; color is never the only signal (▲/▼ and text accompany red/green).

The full rule set (91 rules) that AI coding agents follow: [`_bmad-output/project-context.md`](../_bmad-output/project-context.md).

## Known limitations

- In-memory storage — restarts lose ingested data (seeded mock data comes back).
- `GET /market/overview` still serves static prototype data.
- Technical debt deferred during code review is tracked with reasons in [`deferred-work.md`](../_bmad-output/implementation-artifacts/deferred-work.md).
