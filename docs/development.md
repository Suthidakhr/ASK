# Development Guide

## Prerequisites

- Node 20+ and npm
- Python 3.13
- An n8n Cloud account — only needed to run the real data pipeline; the app runs on seeded mock data without it

## Run locally

**Backend** (start first)

```bash
cd backend
python3 -m venv venv
source venv/bin/activate          # Windows: venv\Scripts\activate
pip install -r requirements.txt
cp .env.example .env              # optional — defaults work locally
uvicorn app.main:app --reload --port 8000
```

API at `http://localhost:8000` · Swagger UI at `http://localhost:8000/docs`

**Frontend**

```bash
cd frontend
npm install
cp .env.example .env.local        # optional — defaults work locally
npm run dev
```

App at `http://localhost:3000`

## Run the frontend against backend-go

The v2 Go service ([`backend-go/`](../backend-go/README.md); needs Go, `make` and Docker) serves the same HTTP contract on the same port, so the frontend runs against it unchanged. Stop the v1 backend first (both use port 8000).

Terminal 1, from the repo root:

```bash
cd backend-go
docker compose up -d --wait db    # local PostgreSQL on localhost:55432, waits until it is healthy
[ -f .env ] || cp .env.example .env   # local-only values, SEED_DEMO_DATA=true; keeps an existing .env
make run                          # migrates, seeds the demo data, serves on :8000 (stays in the foreground)
```

Terminal 2, from the repo root, once the backend is up:

```bash
cd frontend
npm install                       # first time only
rm -rf .next/cache/fetch-cache    # drop data cached from another backend
NEXT_PUBLIC_API_URL=http://localhost:8000 npm run build && npm run start
```

- `NEXT_PUBLIC_API_URL` is inlined at **build time**: after pointing it at another backend, rebuild (`npm run dev` picks it up on restart). A variable set in the shell overrides `frontend/.env.local`.
- Start the backend before `npm run build`: Home and `/trends` are prerendered during the build with data from the API.
- Switching between v1 and v2: stop the frontend, delete `frontend/.next/cache/fetch-cache`, then start it again (and rebuild for a production build). The cache is kept on disk across restarts and builds; without the delete, the first request can show data cached from the other backend (`revalidate: 60` serves stale data, then refreshes).
- Expected with the demo seed: Home shows the brief, five articles and the market widget; the sector heatmap is hidden (no sectors until a provider pushes them); the Trends widget on Home says "No active themes today." and `/trends` says "No active themes right now. Themes refresh daily." (no themes are seeded). The same as v1. The demo brief is dated with the UTC date at startup, so after the UTC date changes restart `make run` to refresh it.
- To see "Analysis in progress" on a detail page you need an article with no analysis published in the last 24 h. The seed has none; add one to the local database (from `backend-go/`; running it again resets the article to "now"):

```bash
docker compose exec -T db psql -U ask -d ask -c "INSERT INTO news_items (id, headline, source, source_url, content, content_hash, category, published_at) VALUES ('e2e-no-analysis', 'Article without analysis', 'Local test', 'https://example.invalid/e2e', 'Body.', encode(sha256(convert_to('Body.', 'UTF8')), 'hex'), 'หุ้นไทย', now()) ON CONFLICT (id) DO UPDATE SET published_at = now();"
```

Then open `http://localhost:3000/news/e2e-no-analysis`. Lists (Home, `/news`) show it, as a sixth article, after their 60-second cache expires and the page is reloaded. `docker compose down -v` removes all local data (the `ask` and `ask_test` databases).

## Tests

```bash
cd backend  && pytest            # pytest + pytest-asyncio + httpx ASGI client
cd frontend && npm test          # Vitest + React Testing Library
cd frontend && npx tsc --noEmit  # type check
```

The same checks run in GitHub Actions on every push and pull request ([`.github/workflows/ci.yml`](../.github/workflows/ci.yml)).

## Environment variables

**Backend** — `backend/.env` (loaded with python-dotenv)

| Variable | Default | Purpose |
|---|---|---|
| `ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated CORS allowlist — add the deployed frontend URL |
| `NEWS_RETENTION_DAYS` | `7` | How many days of news `GET /news/` returns |

**Frontend** — `frontend/.env.local`

| Variable | Default | Purpose |
|---|---|---|
| `NEXT_PUBLIC_API_URL` | `http://localhost:8000` | Backend base URL |
| `NEXT_PUBLIC_N8N_CHAT_URL` | *(unset)* | n8n chat widget webhook. Widget is skipped when unset and only loads in production builds |

n8n's own variables (webhook URLs it POSTs to) live in n8n — see [n8n-setup.md](./n8n-setup.md).

> Never commit `.env` files or webhook URLs. Webhook UUIDs act as credentials: keep them in env vars so they can be rotated without a code change.

## Adding a feature

Work backend-first so the contract exists before the UI:

1. Pydantic model in `backend/app/models/schemas.py`
2. Route in `backend/app/routers/` (HTTP only) + logic/state in `backend/app/services/`
3. Mirror the model in `frontend/src/types/index.ts` — same field names, `T | null` for optional fields
4. Fetch function in `frontend/src/lib/api.ts` (`revalidate: 60`, same value for every call to a URL)
5. Component + colocated test, wrapped in its own `<Suspense>` boundary

## Conventions that prevent real bugs

| Rule | Why |
|---|---|
| `types/index.ts` and `schemas.py` stay in sync by hand, both `snake_case`, no Pydantic `alias=` | Mismatch is the #1 source of silent bugs — the UI just shows blanks |
| Sentiment/direction are union types, never `string` | A typo becomes a compile error instead of a wrong badge |
| `isFinite(x) ? x.toFixed(2) : "—"` before formatting numbers | `NaN`/`Infinity` from upstream data would otherwise crash or show garbage |
| Data props are `T[] \| null`: `null` → error state, `[]` → empty state | Distinguishes "API failed" from "nothing today" |
| One `<Suspense>` per async widget | One failing call doesn't blank the whole sidebar |
| `AwareDatetime` only; UTC in storage, Bangkok time in UI | Naive datetimes silently shift by 7 hours |
| Webhooks are idempotent | n8n retries failed calls |
| AI disclaimer is structural, not a prop | Compliance can't be switched off by accident |

The complete list (91 rules) is in [`_bmad-output/project-context.md`](../_bmad-output/project-context.md) — it is also what AI coding agents load before writing code here.

## Git

Conventional commits — `feat:`, `fix:`, `refactor:`, `test:`, `docs:`, `chore:`; story work is scoped, e.g. `feat(story-6.5): ...`.
Branches: `feat/<feature>` · `fix/<issue>` · `chore/<task>`.
