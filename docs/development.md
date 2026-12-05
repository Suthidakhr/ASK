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
