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

## v2 backend (Go)

The v2 backend (`backend-go/`, being built — see `_bmad-output/planning-artifacts/epics-v2.md`) serves the same read endpoints as above, with the same paths, JSON fields, status codes and `detail` strings; the sections above stay the v1 reference. This section lists only what differs.

### New public endpoint

| Endpoint | Returns | Notes |
|---|---|---|
| `GET /ready` | `{"status":"ready","ai":"enabled"\|"disabled"}` or 503 `{"status":"unavailable"}` | Runs `SELECT 1` on the database with a 3 s timeout. `GET /health` stays exactly v1 (`{"status":"healthy"}`) and never touches the database |

Public routes have no authentication and no rate limit in the app.

v1's static legacy market data (`GET /market/overview`, `/market/ticker`, `/market/indices`) is served only with `SEED_DEMO_DATA=true` and answers 404 otherwise (D-112).

### Machine routes: bearer token and rate limit

The webhooks no longer have an n8n caller; v2 keeps the two that are useful for manual backfill and protects them (D-047, D-050):

| Endpoint | Token |
|---|---|
| `POST /webhooks/news-ingest` | `WEBHOOK_TOKEN` |
| `POST /webhooks/ai-analysis` | `WEBHOOK_TOKEN` |
| `POST /internal/tick`, `GET /internal/stats` (operator endpoints, below) | `INTERNAL_TOKEN` |

- **Authentication.** Every request must send `Authorization: Bearer <token>`. A missing header, another scheme or a wrong token → **401** `{"detail":"Unauthorized"}` with `WWW-Authenticate: Bearer`.
- **Not configured → not there.** If the token's environment variable is unset, its routes are not registered and answer **404** `{"detail":"Not Found"}`.
- **Rate limit.** Per client IP, shared by all machine routes: 1 request per second with bursts of up to 10. Over the limit → **429** `{"detail":"Too Many Requests"}` with a `Retry-After` header in whole seconds. The limit is checked before the token, so failed attempts count too. Behind a hosting proxy the client IP is read from the header named by `TRUSTED_PROXY_HEADER` (`Fly-Client-IP` on Fly.io; on Render `X-Forwarded-For`, right-most entry), otherwise it is the TCP peer address.
- **Status of the handlers.** Both webhooks are live: `POST /webhooks/news-ingest` and `POST /webhooks/ai-analysis` (below), and so are the two operator endpoints (`POST /internal/tick`, `GET /internal/stats`).

### `POST /webhooks/news-ingest` in v2

Same payload (`NewsIngestPayload`) and response (`{"event_id": "...", "status": "created" | "duplicate"}`, 200) as v1. Differences and rules worth knowing:

- **Duplicates by normalised content (D-049).** v1 compared the SHA-256 of the raw `content`. v2 first strips HTML, decodes entities, drops `<script>`/`<style>` text, treats every tag as a space, collapses whitespace and lowercases, then hashes. So two copies that differ only in markup, case or spacing are duplicates: `<p>Fed holds&nbsp;rates</p>` and `fed  holds rates` give the same hash. Only the hash is normalised; the stored `content` is exactly what was sent.
- **Dedupe order (v1 parity).** Same `source_url` first, then same content hash; the answer is `duplicate` with the existing article's id. The URL is compared exactly (no normalisation). A duplicate never changes the stored article.
- **Validation (422, FastAPI list shape, every invalid field in one list).** As v1, plus:
  - `content` with no text left after removing HTML (`"<p> </p>"`, `"   "`) is refused (`["body","content"]`); otherwise it would collide with every other empty article (D-224).
  - A NUL character (`\u0000`) in any text field is refused on that field; PostgreSQL cannot store it (D-224).
  - A body that is not valid JSON, or not a JSON object, answers 422 with `loc` `["body"]` (FastAPI gives a position as a second element; D-223).
  - `featured` must be a JSON `true`/`false` (v1 also took `"true"`, `1`, …), `summary` must be a string when present, and `published_at` must be RFC 3339 with an offset (`2026-06-21T16:00:00+07:00` or `…Z`) (D-223).
  - Field names are matched case-insensitively (`Headline` is accepted where v1 answered 422); unknown fields, including `id`, `stock_impacts` and `ai_analysis`, are ignored. A new article always starts with `stock_impacts: []` and `ai_analysis: null`.
- **Body size.** A body over 1 MiB → **413** `{"detail":"Request Entity Too Large"}` and the connection is closed. The token check runs first, so an unauthenticated body is never read (D-227).
- **No freshness filter.** As in v1, any `published_at` is accepted here; the age limit applies only to the RSS job (D-043).
- **Cost note.** Once AI is enabled (Epic 6), every `created` article queues one paid Claude analysis (D-047). Duplicates queue nothing.

### `POST /webhooks/ai-analysis` in v2

Same payload (`AIAnalysisPayload`) and response (`{"status": "attached" | "updated"}`, 200) as v1: `attached` when the article had no analysis, `updated` when it had one. An unknown `news_id` → **404** `{"detail":"News item not found"}` (not `News not found`, which is `GET /news/{id}`); the payload is validated first, so an invalid payload for an unknown article is a 422, as in v1. Differences and rules worth knowing:

- **List limits (D-047, a deliberate change from v1).** More than 3 `affected_sectors` or more than 5 `affected_stocks` → 422 `too_long` on the field (`["body","affected_sectors"]`); the elements of a list that is too long are not checked. Empty lists, empty strings and duplicates are accepted, as in v1.
- **Validation (422, FastAPI list shape, every invalid field in one list).** As v1, plus:
  - A list element that is not a string is reported with its index, as FastAPI does: `["body","affected_stocks",1]` (the index is a JSON number) (D-239).
  - A NUL character (`\u0000`) in `summary` or in a list element is refused on that field or element; a `news_id` containing NUL is simply an unknown article (404) (D-224, D-240).
  - A body that is not valid JSON, or not a JSON object, answers 422 with `loc` `["body"]`, and `analysis_at` must be RFC 3339 with an offset — the same rules as news-ingest (D-223). Field names are matched case-insensitively and unknown fields are ignored, also as news-ingest.
  - `sentiment` must be exactly `bullish`, `bearish` or `neutral` (`null`, numbers and other cases → `literal_error`).
- **Body size.** Over 1 MiB → **413** `{"detail":"Request Entity Too Large"}`, connection closed, as news-ingest (D-227).
- **`analysis_at` is kept as sent (D-096)** and returned in UTC by `GET /news/…`; it is not replaced by the server time.
- **An attach replaces any existing analysis**, also one written by the AI worker, and marks it `source='webhook'`, so the worker never re-analyses that article (Epic 6). Use it to correct an analysis by hand. Concurrent deliveries for the same article give exactly one `attached` (D-236, D-244: the article row is locked, then the analysis is checked in a separate statement); a repeated delivery answers `updated` and leaves the same single row.
- **Cost note.** An attach never calls Claude and queues nothing.

### Operator endpoints (`/internal/*`)

Two endpoints for the owner, not used by the frontend. Both need `Authorization: Bearer $INTERNAL_TOKEN`, answer **404** when `INTERNAL_TOKEN` is unset, and share the machine-route rules above (401 on a missing or wrong token — the webhook token never opens them — and 429 with `Retry-After` over the per-IP limit). The bodies are pinned by the architecture (D-098); every key is always present and `null` means "no value", never a missing key.

#### `POST /internal/tick` — run the scheduler now and wait for the queue

One synchronous call (D-019, D-045): (1) the scheduler's due-check, catch-up included — every schedule whose slot is due enqueues one job, as the minute loop would; (2) both lanes are woken; (3) the call waits, without polling the database, until both lanes are idle, `TICK_MAX_JOBS` results were written (default 20), or `TICK_MAX_SECONDS` passed (default 240). This is how the pipeline is driven by hand with `SCHEDULER_ENABLED=false`, and how a host without an always-on process can be kept running by an external cron. The call extends its own write deadline to `TICK_MAX_SECONDS + 15 s` (the other routes keep 30 s, D-091), so **the caller needs an HTTP timeout of at least `TICK_MAX_SECONDS + 15` seconds** (e.g. `curl --max-time 270`).

```bash
curl -s -X POST -H "Authorization: Bearer $INTERNAL_TOKEN" http://localhost:8000/internal/tick
```

```json
{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}
```

| Field | Meaning |
|---|---|
| `enqueued` | Jobs the due-check of this call inserted (a slot already enqueued counts 0). |
| `processed` | Results written to the `jobs` table during the call (from before its due-check until it stops waiting) — any result: succeeded, retry scheduled, deferred or dead. It includes jobs that started before the call and, when two ticks run at once, the other tick's jobs (both are allowed; each reports what finished during its own call). |
| `remaining` | Queued jobs (both lanes) due when the call ended. Retries and deferrals scheduled for later are not counted. |
| `stopped_by` | `idle` (every worker found nothing due), `max_jobs` (`TICK_MAX_JOBS` results written) or `max_seconds` (`TICK_MAX_SECONDS` passed). With `max_jobs`/`max_seconds` the lanes keep working after the answer. |

Status codes: **200** as above; **503** `{"detail":"Service Unavailable"}` once a graceful shutdown has begun (also for a tick that was waiting when SIGTERM arrived); **500** `{"detail":"Internal Server Error"}` on a database error (details in the log line `tick failed`). `GET /internal/tick` → **405** with `Allow: POST`.

#### `GET /internal/stats` — queue and schedule health

```bash
curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" http://localhost:8000/internal/stats
```

```json
{"version":"2.0.0","ai":"disabled","generated_at":"2026-06-22T03:00:00.000000Z",
 "queue":{"lanes":{"analysis":{"queued":4,"running":1,"dead":2,"deferred":2},
                   "default":{"queued":2,"running":1,"dead":1,"deferred":0}},
          "oldest_queued_age_seconds":90,
          "deferred_by_outcome":{"deferred_budget":1,"deferred_overloaded":1}},
 "schedules":{"housekeeping":{"last_slot":"2026-06-21T20:30:00.000000Z","last_success_at":"2026-06-21T20:30:01.204311Z"}},
 "articles":{"ingested_24h":0,"analysed_24h":0,"analysed_within_5m_pct_24h":null,"analysed_within_5m_pct_7d":null},
 "claude":{"budget_usd":null,"spent_today_usd":0,"reserved_usd":0,"analysis_spent_today_usd":0,"analysis_share":0}}
```

| Field | Meaning |
|---|---|
| `version`, `ai` | The API version (as `GET /`) and whether AI analysis is enabled (as `GET /ready`; always `disabled` until Epic 6). |
| `generated_at` | When the figures were read (UTC). |
| `queue.lanes.<lane>.queued` | Every queued job of the lane, due or not, deferred ones included. |
| `queue.lanes.<lane>.running` / `dead` | Jobs being run now / dead jobs still kept (housekeeping deletes finished jobs after 14 days). |
| `queue.lanes.<lane>.deferred` | Queued jobs whose last result was a deferral (`deferred_budget` or `deferred_overloaded`); a subset of `queued`. |
| `queue.oldest_queued_age_seconds` | Whole seconds the oldest **due** queued job has waited past its `run_at`; `null` when nothing is due. Future retries and deferrals are not "waiting". |
| `queue.deferred_by_outcome` | Queued jobs per deferral outcome, both lanes. |
| `schedules.<name>` | One key per registered schedule (today: `housekeeping`). `last_slot` is the last slot enqueued (from `schedule_runs`; `null` if it never ran); `last_success_at` is the newest succeeded job of the schedule's kind (`null` if none is kept — finished jobs are kept 14 days). |
| `articles.*`, `claude.*` | Placeholders with the final key set: `ingested_24h` is filled by Story 5.3, the `analysed_*` figures by 6.5, `ai` and `claude.*` by 6.3a/6.3b. Until then `0` / `null`. |

Each call runs three small queries and wakes the database: use it by hand, never as a health check (that is `GET /health`). Status codes: **200**; **500** on a database error (log line `stats failed`). `POST /internal/stats` → **405** with `Allow: GET, HEAD`.

### Dropped webhooks

`POST /webhooks/daily-brief`, `/webhooks/themes`, `/webhooks/market-snapshot` and `/webhooks/sector-performance` do not exist in v2 and answer **404** `{"detail":"Not Found"}` (with or without a token). Their data is produced by v2's own background jobs instead (daily brief and themes) or by a future market-data provider; the frontend never called them.
