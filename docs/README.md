# ASK Documentation

## System docs

| Doc | Read it when you want to… |
|---|---|
| [architecture.md](./architecture.md) | Understand how n8n, FastAPI and Next.js fit together |
| [api.md](./api.md) | Look up an endpoint, its payload, or its idempotency rule |
| [development.md](./development.md) | Run the project, run tests, set env vars, add a feature |
| [n8n-setup.md](./n8n-setup.md) | Configure the five n8n workflows (cron, payloads, secrets) |
| [e2e-validation.md](./e2e-validation.md) | Verify the full pipeline end to end |
| [ai-quality-checklist.md](./ai-quality-checklist.md) | Spot-check the quality of Claude's analysis |
| [debugging-guide-go.md](./debugging-guide-go.md) | Run, log-trace and debug the v2 Go backend (`backend-go/`): Delve, single tests, stack traces, Go-vs-Java gotchas, one chapter per v2 epic |

## Planning & delivery (BMAD artifacts)

Generated and maintained through the BMAD Method in [`_bmad-output/`](../_bmad-output/):

| Artifact | What it is |
|---|---|
| [PRD](../_bmad-output/planning-artifacts/prds/prd-ASK-2026-06-20/prd.md) | Product requirements — 29 functional, 14 non-functional |
| [Architecture decisions](../_bmad-output/planning-artifacts/architecture.md) | Why each technical choice was made, traced to requirements |
| [DESIGN.md](../_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/DESIGN.md) · [EXPERIENCE.md](../_bmad-output/planning-artifacts/ux-designs/ux-ASK-2026-06-20/EXPERIENCE.md) | Visual identity and interaction behaviour |
| [Epics & stories](../_bmad-output/planning-artifacts/epics.md) | 6 epics, 28 stories with Given/When/Then acceptance criteria |
| [Story files](../_bmad-output/implementation-artifacts/) | One per story: tasks, dev notes, code-review findings |
| [deferred-work.md](../_bmad-output/implementation-artifacts/deferred-work.md) | Technical-debt register with a reason for every deferral |
| [project-context.md](../_bmad-output/project-context.md) | 91 implementation rules for AI coding agents |

## Process

| Doc | |
|---|---|
| [process/bmad-workflow-guide.md](./process/bmad-workflow-guide.md) | Case study: building ASK with BMAD, lessons learned |
| [process/v2-owner-gates.md](./process/v2-owner-gates.md) | v2 decisions waiting for the owner, grouped by the epic they unblock (Thai) |
| [process/v2-engineering-journal.md](./process/v2-engineering-journal.md) | v2 (Go) step-by-step journal: each BMAD step mapped to software-engineering practice (Thai) |
| [process/bmad-install-guide.md](./process/bmad-install-guide.md) | How BMAD was installed for this project |
| [process/bmad-complete-guide-en.md](./process/bmad-complete-guide-en.md) · [TH](./process/bmad-complete-guide-th.md) | Reference for every BMAD skill and agent |

## Archive

- [archive/architecture-prototype-th.md](./archive/architecture-prototype-th.md) — the pre-BMAD prototype plan (Thai). Outdated; kept to show how the design evolved.
