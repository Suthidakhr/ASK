# v1 contract fixtures

Recorded responses of the unmodified v1 FastAPI backend (`../../../backend/`), used by the Epic 2–3 parity tests (planned `internal/httpapi/contract_test.go`, Story 2.2) to compare v2 against real v1 behaviour [D-046 → D-073]. Do not edit these files by hand: re-record them.

```bash
cd backend-go && make fixtures     # = ./scripts/record_v1_fixtures.sh, ~25 s, needs python3.13 and PyPI access
```

CI does not run the recorder; it only reads the committed files.

## How they are recorded

`scripts/record_v1_fixtures.sh`:

1. Fails fast unless `python3.13` exists (override with `PYTHON=…`). v1 pins `pydantic==2.9.2`, which does not install on Python 3.14.
2. Creates a throwaway virtualenv under `$TMPDIR` (outside the repo; deleted on exit) and installs `backend/requirements.txt` plus `freezegun==1.5.5`.
3. Starts v1 on a free `127.0.0.1` port through `scripts/v1_frozen_server.py`, which, before importing v1:
   - freezes the clock with `freeze_time("2026-06-22T03:00:00Z", real_asyncio=True)` for the whole process (v1 computes its seed timestamps at import time);
   - replaces `uuid.uuid4` with a seeded generator, so the id of the article created through the webhook is the same valid UUIDv4 on every run;
   - sets `ALLOWED_ORIGINS=http://localhost:3000` and `NEWS_RETENTION_DAYS=7` explicitly.
   The server runs with a clean environment (`env -i`), `TZ=UTC`, `PYTHONHASHSEED=0` (stable set order in the 405 `Allow` header) and `PYTHONDONTWRITEBYTECODE=1` (no `__pycache__` written into `backend/`). No v1 file is changed.
4. Runs `scripts/record_v1_fixtures.py`, which sends the cases below in order with `Host: localhost:8000` (so redirect `Location` headers do not contain the random port) and writes one file per case. It stops if v1 answers a status other than the expected one (every case is checked), if a webhook reports a different outcome than its case name (`created` / `duplicate` with the expected `event_id` / `attached` / `updated`), or if seed item `news-001` is not at `2026-06-21T21:00:00Z` (frozen instant − 6 h, proof the freeze worked).
5. Checks that the installed freezegun version is the one in the "Recorded with" table below (fails otherwise), then replaces the `*.json` files here only after the whole run succeeded (copy first, then remove stale cases; this README stays), and kills the server (also on error or Ctrl-C). On failure it prints the tail of the v1 server log. Needs `curl` for the readiness probe.

Re-running produces byte-identical files.

### Recorded with

| Package | Version |
|---|---|
| Python | 3.13 |
| freezegun | **1.5.5** (pinned in the script; resolves the "freezegun version unverified" note in architecture-v2 / D-073) |
| fastapi | 0.115.0 |
| starlette | 0.38.6 (not pinned by v1; resolved by fastapi's range) |
| pydantic / pydantic-core | 2.9.2 / 2.23.4 |
| uvicorn | 0.30.6 |

The script prints the freezegun, fastapi, starlette and pydantic versions at the end of every run.

## File format

```json
{
  "case": "news-list-limit-abc",
  "request":  { "method": "GET", "path": "/news/?limit=abc", "body": null },
  "response": { "status": 422, "headers": { "content-type": "application/json" }, "body": { "detail": [ … ] } }
}
```

- `request.path` is the exact request target (query percent-encoded, Thai categories included). `request.body` is the JSON sent (for webhooks) or `null`; the request payloads pushed before the trends, sector and news cases live here, next to the responses.
- `response.headers` keeps only `content-type`, `location` and `allow`. `response.body` is the parsed JSON, or `null` for an empty body (307 redirects).

## Cases (49, in recording order)

State matters: later cases see data pushed by earlier ones.

**Seed state** (v1 seeds 5 news items with analyses, the daily brief and the market snapshot)

| Case | Request | Status |
|---|---|---|
| `root` | `GET /` | 200 |
| `health` | `GET /health` | 200 |
| `health-trailing-slash` | `GET /health/` | 307 → `/health` |
| `news-list-default` | `GET /news/` | 200 |
| `news-list-category-{interest-rates,energy,thai-stocks,technology,global-markets}` | `GET /news/?category=<ดอกเบี้ยโลก, พลังงาน, หุ้นไทย, เทคโนโลยี, ตลาดโลก>` | 200 |
| `news-list-limit-1` / `-limit-0` / `-limit-51` / `-limit-abc` | `GET /news/?limit=…` | 200 / 422 / 422 / 422 |
| `news-list-category-empty` / `-category-invalid` | `GET /news/?category=` / `?category=invalid` | 422 / 422 |
| `news-categories` | `GET /news/categories` | 200 |
| `news-item-seed` | `GET /news/news-001` (with analysis) | 200 |
| `news-item-not-found` | `GET /news/does-not-exist` | 404 |
| `news-no-slash-redirect` | `GET /news` | 307 → `/news/` |
| `daily-brief` | `GET /daily-brief/` | 200 |
| `daily-brief-no-slash-redirect` | `GET /daily-brief` | 307 |
| `trends-no-slash-redirect` | `GET /trends` | 307 |
| `trends-list-empty` | `GET /trends/` before any theme | 200 `[]` |
| `market-snapshot` | `GET /market/snapshot` | 200 |
| `market-sectors-empty` | `GET /market/sectors` before any push | 200 `[]` |
| `market-overview` / `market-ticker` / `market-indices` | legacy mock endpoints | 200 |
| `not-found-path` | `GET /no-such-path` | 404 `{"detail":"Not Found"}` |
| `method-not-allowed` | `POST /health` | 405 `{"detail":"Method Not Allowed"}`, `allow: GET` |

**Themes and sector performance** pushed through v1's own webhooks (v1 seeds neither, D-081)

| Case | Request | Status |
|---|---|---|
| `webhook-themes-active-created` | `POST /webhooks/themes` — `theme-fed-energy`, constituents `news-001`, `news-002`, `last_article_at` 3 h before the frozen instant | 200 `created` |
| `webhook-themes-archived-created` | `POST /webhooks/themes` — `theme-old-infrastructure`, `last_article_at` 72 h before | 200 `created` |
| `trends-list` | `GET /trends/` | 200 (active theme only) |
| `trends-item-active` | `GET /trends/theme-fed-energy` | 200 (constituents newest first) |
| `trends-item-archived` | `GET /trends/theme-old-infrastructure` | 410 `Theme archived` |
| `trends-item-unknown` | `GET /trends/unknown` | 404 `Theme not found` |
| `webhook-sector-performance` | `POST /webhooks/sector-performance` (3 sectors, one `top_article_id: null`) | 200 `updated` |
| `market-sectors` | `GET /market/sectors` | 200 |

**News ingest and AI analysis** (one new article, the "pending analysis" case)

| Case | Request | Status |
|---|---|---|
| `webhook-news-ingest-created` | `POST /webhooks/news-ingest`, `published_at` 2026-06-21T16:00:00+07:00 | 200 `created`, `event_id` = UUIDv4 |
| `news-item-pending` | `GET /news/<event_id>` | 200, `ai_analysis: null`, `stock_impacts: []` |
| `webhook-news-ingest-duplicate-url` | same `source_url`, different content | 200 `duplicate`, the created article's id |
| `webhook-news-ingest-duplicate-content` | new URL, content of `news-001` | 200 `duplicate`, `news-001` |
| `webhook-news-ingest-missing-field` | no `headline` | 422 `loc ["body","headline"]` |
| `webhook-news-ingest-bad-url` | `source_url` `ftp://…` | 422 `loc ["body","source_url"]` |
| `webhook-ai-analysis-attached` | analysis for the new article | 200 `attached` |
| `news-item-attached` | `GET /news/<event_id>` | 200, analysis present (attached-then-read pair for Story 3.3) |
| `webhook-ai-analysis-updated` | second analysis, same article | 200 `updated` |
| `webhook-ai-analysis-not-found` | `news_id: does-not-exist` | 404 `News item not found` |
| `webhook-ai-analysis-bad-sentiment` | `sentiment: very-bullish` | 422 `loc ["body","sentiment"]` |

## Observed v1 behaviour (resolves the open point in D-062)

- **Empty `category`** (`/news/?category=`): **422**, `loc: ["query","category"]`, `type: literal_error`. FastAPI 0.115.0 does not treat an empty value as "no filter" for `NewsCategory | None`; it validates `""` against the 5 literals and fails.
- **Non-integer `limit`** (`/news/?limit=abc`): **422**, `loc: ["query","limit"]`, `type: int_parsing`. `limit=0` and `limit=51` are also 422 on the same `loc` (`greater_than_equal` / `less_than_equal`).
- Both match the architecture's expectation (422 on the same `loc`); v2 must answer the same once `/news/` exists (Epic 2). Parity compares 422 bodies on `loc` only — v1 also returns `msg`, `input` and `ctx`.

## Other things worth knowing when writing parity tests

- **Timestamps keep the input's offset.** Seed and server-side times come out as `…Z`; the article created with `+07:00` comes back as `2026-06-21T16:00:00+07:00`. Compare instants, not strings (D-046).
- **Server-generated id** (`event_id`, and the new article's `id`): compare by UUIDv4 format (D-073). It is stable across recordings only because of the seeded `uuid4` in the launcher. The same id is baked into later fixtures' requests (`news-item-pending` / `news-item-attached` `request.path`, `webhook-ai-analysis-*` `request.body.news_id`): a parity test that replays them against v2 must substitute the `event_id` v2 returned for `webhook-news-ingest-created`.
- **307 redirects** (`/news`, `/daily-brief`, `/trends`, `/health/`) have an empty body, no `content-type`, and an absolute `Location` built from the request's `Host` (`http://localhost:8000/news/`).
- **`/market/overview` `last_updated` is `"03:00"`** and `ai_summary.date` is `"22 Jun 2026"`. v1 formats the *naive local* time (`datetime.now()`, `date.today()`), which under freezegun is UTC. On a machine set to Bangkok time real v1 would show `"10:00"`; v2 emits the Bangkok `HH:MM` (architecture). Compare these two fields by format (`HH:MM`, `DD Mon YYYY`), not by value. `market-snapshot` `market_open: true` is a seed constant in v1 (`mock_data.py`), not computed from the clock.
- **Two different 404 strings** for a missing article: `GET /news/{id}` → `News not found`; `POST /webhooks/ai-analysis` → `News item not found`.
- **405** carries `allow: GET` (no `HEAD`).
- Content-hash dedupe in v1 hashes the raw `content` (SHA-256, no normalisation); the fixture uses byte-identical content, so it holds for v2's normalised hash too.
