# API Reference

Base URL (local): `http://localhost:8000` · Interactive docs: `http://localhost:8000/docs` (Swagger UI, generated from the Pydantic schemas — always the source of truth for payload shapes).

There is **no `/api` prefix** — routes are mounted at the root.

## Read endpoints (GET)

Consumed by the Next.js frontend through `frontend/src/lib/api.ts`, cached with ISR (`revalidate: 60`).

| Endpoint | Returns | Notes |
|---|---|---|
| `GET /news/` | `NewsListResponse` | Only items from the last `NEWS_RETENTION_DAYS` (default 7), newest first. Query: `category`, `limit` (1–50, default 20) |
| `GET /news/categories` | `{ categories: string[] }` | |
| `GET /news/{news_id}` | `NewsItem` | 404 if not found |
| `GET /daily-brief/` | `DailyBrief` | Today's brief (Bangkok date); falls back to yesterday with `is_fallback: true`; 404 if neither exists |
| `GET /trends/` | `MarketThemeSummary[]` | Active themes only — archived after 48h without a new article |
| `GET /trends/{theme_id}` | `MarketTheme` | Theme with constituent articles |
| `GET /market/snapshot` | `MarketSnapshot` | Latest indices + tickers; 404 until first snapshot is pushed |
| `GET /market/sectors` | `SectorPerformance[]` | Latest sector performance |
| `GET /market/overview` | `MarketOverview` | Static mock data from the prototype — not fed by a webhook yet |
| `GET /market/ticker` | `{ ticker: [...] }` | Static mock data; not called by the frontend |
| `GET /market/indices` | `MarketIndex[]` | Static mock data; not called by the frontend |
| `GET /health` | `{ status }` | Liveness check |

## Write endpoints (POST webhooks)

Called only by n8n (see [n8n-setup.md](./n8n-setup.md)). All are safe to retry.

| Endpoint | Payload | Idempotency |
|---|---|---|
| `POST /webhooks/news-ingest` | `NewsIngestPayload` | Duplicate if `source_url` **or** content hash already seen → returns existing `event_id` with `status: "duplicate"` |
| `POST /webhooks/ai-analysis` | `AIAnalysisPayload` | Attaches/overwrites analysis on `news_id` (`attached` / `updated`); 404 if the article is unknown |
| `POST /webhooks/daily-brief` | `DailyBriefIngestPayload` | Upsert by `brief_date` (`created` / `updated`) |
| `POST /webhooks/themes` | `ThemeIngestPayload` | Upsert by `theme_id`; 422 if any `constituent_article_ids` is unknown |
| `POST /webhooks/market-snapshot` | `MarketSnapshot` | Replaces the previous snapshot |
| `POST /webhooks/sector-performance` | `SectorPerformance[]` | Replaces the previous list |

## Storage

All stores are **in-memory** (`backend/app/services/*_store.py`); data is lost on restart — persistence (PostgreSQL) is out of MVP scope. For local demos, the news store and (on startup) the daily brief and market snapshot stores are seeded from `mock_data.py`. Themes and sector performance start empty until n8n pushes them.
