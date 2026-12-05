# ASK — Aware Signals & Knowledge

> *From news to understanding.*

[![CI](https://github.com/Suthidakhr/ASK/actions/workflows/ci.yml/badge.svg)](https://github.com/Suthidakhr/ASK/actions/workflows/ci.yml)
![Next.js 15](https://img.shields.io/badge/Next.js-15-black)
![FastAPI](https://img.shields.io/badge/FastAPI-0.115-009688)
![Python 3.13](https://img.shields.io/badge/Python-3.13-3776AB)
![TypeScript](https://img.shields.io/badge/TypeScript-strict-3178C6)

An AI-powered financial research companion for **Thai retail investors**. ASK reads the market news so you don't have to read dozens of articles: every article gets an AI impact analysis, related stories are grouped into market themes, and a daily brief summarises the morning.

<!-- TODO: add a screenshot or GIF of the home page here, e.g. ![ASK home page](docs/assets/home.png) -->

> **Not investment advice.** ASK explains news; it does not recommend trades. Every AI-generated surface carries a non-removable disclaimer.

---

## What it does

| | |
|---|---|
| 📰 **News feed with AI analysis** | Each article shows sentiment (bullish / bearish / neutral), affected sectors and stocks, and a plain-language "why it matters" |
| ☀️ **Daily market brief** | Generated at 07:00 Bangkok time; falls back to yesterday's brief until today's is ready |
| 🧭 **Market themes** | Related articles clustered into themes so you see the story, not the noise |
| 📈 **Market sidebar** | Ticker bar, index overview, sector heatmap and top themes at a glance |
| ♿ **Accessible by default** | WCAG 2.1 AA — colour is never the only signal, every state has a text equivalent |

## How it works

```mermaid
graph LR
    SRC[News & market sources] --> N8N[n8n workflows]
    N8N <--> AI[Claude AI]
    N8N -->|POST idempotent webhooks| API[FastAPI]
    WEB[Next.js · ISR 60s] -->|GET| API
```

**Push in, pull out.** Scheduled n8n workflows fetch sources, ask Claude for analysis, and push results into FastAPI through idempotent webhooks. The Next.js frontend only reads, using Server Components with a 60-second cache. The two sides never talk to each other directly. → [Architecture](docs/architecture.md)

| Layer | Stack |
|---|---|
| Frontend | Next.js 15 (App Router, Server Components), React 19, TypeScript strict, Tailwind CSS |
| Backend | FastAPI, Pydantic v2, Python 3.13 |
| Pipeline | n8n Cloud, Claude (Anthropic) |
| Testing | pytest + httpx, Vitest + React Testing Library, GitHub Actions |

## How I built it

ASK was built with the **[BMAD Method](https://github.com/bmad-code-org/BMAD-METHOD)** — a structured, spec-driven workflow for AI-assisted development — instead of ad-hoc prompting:

1. **Plan** — PRD (29 functional / 14 non-functional requirements) → UX design spec → architecture decisions traced to requirements → implementation-readiness check
2. **Break down** — 6 epics, 28 stories, each with Given/When/Then acceptance criteria
3. **Build story by story** — each story gets its own spec file, implementation, and a multi-layer adversarial code review; review findings are either patched or logged with a reason in a [technical-debt register](_bmad-output/implementation-artifacts/deferred-work.md)
4. **Guard rails for AI agents** — a [91-rule project context](_bmad-output/project-context.md) that every coding agent loads before touching code

Result: ~400 automated tests, a commit history that maps 1:1 to stories, and planning documents that still match the code. The full story, including what went wrong, is in the [BMAD workflow case study](docs/process/bmad-workflow-guide.md).

### Engineering highlights

- **Idempotent ingestion** — n8n retries are safe: news is deduplicated by URL *and* content hash; briefs and themes upsert by key.
- **Failure isolation** — each widget has its own Suspense boundary and a `null` = error / `[]` = empty contract, so one failing API never blanks the page.
- **Type-safe financial data** — sentiment and direction are union types from Pydantic to TypeScript to UI; numbers are guarded with `isFinite` before formatting.
- **Timezone correctness** — timezone-aware datetimes end to end, UTC in storage, Bangkok time in the UI.
- **Versioned AI prompt** — the Claude system prompt lives in code with tests for its constraints, plus a manual quality checklist.

## Quick start

```bash
# Backend
cd backend && python3 -m venv venv && source venv/bin/activate
pip install -r requirements.txt
uvicorn app.main:app --reload --port 8000      # http://localhost:8000/docs

# Frontend (new terminal)
cd frontend && npm install && npm run dev      # http://localhost:3000
```

Runs on seeded mock data — no n8n account needed to try it. Tests, env vars and conventions: [Development guide](docs/development.md).

## Documentation

| | |
|---|---|
| [Architecture](docs/architecture.md) | How the pieces fit together |
| [API reference](docs/api.md) | Every endpoint and its idempotency rule |
| [Development guide](docs/development.md) | Setup, tests, env vars, conventions |
| [n8n setup](docs/n8n-setup.md) | The five data workflows |
| [All docs](docs/README.md) | Including PRD, UX spec, epics and story files |

## Status

**MVP complete** — all 6 epics and 28 stories done.

Deliberately out of scope for the MVP: persistent database (stores are in-memory), user accounts, portfolio tracking, push notifications, Thai-language UI, native apps.
