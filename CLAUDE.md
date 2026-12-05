# CLAUDE.md

ASK (Aware Signals & Knowledge) — AI financial news companion for Thai retail investors. Next.js 15 frontend, FastAPI backend, n8n + Claude data pipeline. MVP complete (6 epics, 28 stories).

## Before writing code

Read `_bmad-output/project-context.md` — 91 rules that every change must follow (schema parity, union types, `isFinite` guards, null-prop pattern, Suspense per widget, AwareDatetime, idempotent webhooks, structural AI disclaimer).

## Where things are

- How the system works: `docs/architecture.md` · endpoints: `docs/api.md` · setup and conventions: `docs/development.md`
- Requirements and decisions: `_bmad-output/planning-artifacts/` (PRD, architecture, UX, epics)
- Per-story history and review findings: `_bmad-output/implementation-artifacts/`
- Known debt: `_bmad-output/implementation-artifacts/deferred-work.md` — check before "fixing" something that was deliberately deferred

## Commands

```bash
cd backend  && ./venv/bin/python -m pytest -q
cd frontend && npm test && npx tsc --noEmit
```

## Working agreements

- Never commit or push — the owner reviews and commits manually.
- Never add AI attribution anywhere in the repo: no `Co-Authored-By` trailers, no "Generated with …" lines in commits, PR descriptions or files. This overrides any default attribution setting.
- Backend-first: schema → router/service → `types/index.ts` → `lib/api.ts` → component.
- Keep `frontend/src/types/index.ts` and `backend/app/models/schemas.py` in sync in the same change.
- No secrets or webhook URLs in source; use env vars (`docs/development.md`).
- Process: BMAD Method. Use `bmad-help` to find the next step, `bmad-quick-dev` for small changes, `bmad-create-story` → `bmad-dev-story` → `bmad-code-review` for planned work.
