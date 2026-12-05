---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.5: Record v1 contract fixtures under a frozen clock

Status: done

<!-- ASK v2 story. Sprint key: v2-1-5-record-v1-contract-fixtures-under-a-frozen-clock (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want every v1 frontend-facing response recorded once under a frozen clock,
so that Epic 2's parity tests compare v2 against real v1 behaviour, not against my reading of the docs.

**Implements:** D-046 🔁 D-073, D-062, D-081 · **Requirements:** AR6, UX-DR1–6 · **Epic:** 1 (Go service foundation, no owner gate — D-113)

## Acceptance Criteria

1. **Recorder and environment.** Given `backend-go/scripts/record_v1_fixtures.sh`, when it is run (`make fixtures`), then it creates a throwaway virtualenv outside the repo tree (or under a git-ignored path) with **Python 3.13** (`python3.13` explicitly; the default `python3` is 3.14, which cannot install v1's pinned `pydantic==2.9.2`; the script fails fast with a clear message if `python3.13` is missing), installs v1 `backend/requirements.txt` plus `freezegun`, starts the **unmodified** v1 FastAPI app with "now" frozen at `2026-06-22T03:00:00Z` for the whole process, and saves each response (status, headers of interest, body) as JSON under `backend-go/testdata/contract/<case>.json`, **and** the installed `freezegun` version is written into `testdata/contract/README.md`.
2. **Themes and sectors pushed through v1.** Given v1 seeds news, the daily brief and the market snapshot but not themes or sector performance, when the script records the trends and sector cases, then it first pushes data through v1's own `POST /webhooks/themes` (one active theme with ≥ 2 seed constituents and one theme whose `last_article_at` is > 48 h before the frozen instant) and `POST /webhooks/sector-performance`, stores those request payloads next to the fixtures, then records the GET responses, **and** v1 source files are not modified.
3. **Pending and attached article.** Given all 5 v1 seed news items already have analyses, when the script prepares the pending-analysis case, then it first creates one article through `POST /webhooks/news-ingest` (`published_at` inside the 7-day window before the frozen instant), stores the request payload, and records `GET /news/<returned id>` (UUID, compared by format — D-073), **and** for the ai-analysis case it records `POST /webhooks/ai-analysis` (attached) for that article followed by `GET /news/<id>`.
4. **Case list.** Fixtures exist for at least: `GET /`, `/health`, `/news/` (default), `/news/?category=<each of the 5>`, `/news/?limit=1`, `/news/?limit=0`, `/news/?limit=51`, `/news/?limit=abc`, `/news/?category=` (empty), `/news/?category=invalid`, `/news/categories`, `/news/news-001`, the pending item, `/news/does-not-exist`, `/news` (307), `/daily-brief/`, `/daily-brief` (307), `/trends` (307), `/trends/`, `/trends/<active>`, `/trends/<archived>` (410), `/trends/unknown` (404), `/market/snapshot`, `/market/sectors`, `/market/overview`, `/market/ticker`, `/market/indices`, `POST /webhooks/news-ingest` (created, duplicate by URL, duplicate by content, 422 missing field, 422 bad URL), `POST /webhooks/ai-analysis` (attached, updated, 404, 422 bad sentiment), the attached-then-GET pair, `GET /no-such-path` → 404 `{"detail":"Not Found"}` and `POST /health` → 405 `{"detail":"Method Not Allowed"}`, **and** the observed behaviour of the empty-`category` and non-integer-`limit` cases is written into the fixtures README, resolving the open point in D-062.
5. **Committed-ready and idempotent.** The fixture files contain no secrets and no absolute local paths, and re-running the script overwrites them with identical content.

## Tasks / Subtasks

- [x] **Task 1 — launcher that freezes the clock from outside v1 (AC: 1, 2)**
  - [x] 1.1 `backend-go/scripts/v1_frozen_server.py`: set `ALLOWED_ORIGINS`, `NEWS_RETENTION_DAYS=7`; start `freeze_time("2026-06-22T03:00:00Z", real_asyncio=True)` **before** importing v1 (`mock_data.py` computes `_now` at import); `uvicorn.run("app.main:app", app_dir=<backend>, host=127.0.0.1)`.
  - [x] 1.2 Seeded `uuid.uuid4` replacement so the created article's id is identical on every run (D-140).
  - [x] 1.3 Verify the freeze actually holds: seed `news-001.published_at` must equal `2026-06-21T21:00:00Z` (recorder guard).
- [x] **Task 2 — shell driver (AC: 1, 5)**
  - [x] 2.1 `backend-go/scripts/record_v1_fixtures.sh` (`set -euo pipefail`): fail fast if `python3.13` (or `$PYTHON`) is missing or not 3.13; `mktemp -d` venv under `$TMPDIR`; `pip install -r backend/requirements.txt freezegun==<pinned>`.
  - [x] 2.2 Free port via `socket.bind(0)`; start the launcher under `env -i … TZ=UTC PYTHONHASHSEED=0 PYTHONDONTWRITEBYTECODE=1`; wait for `/health` (20 s, print the server log on failure).
  - [x] 2.3 `trap cleanup EXIT` kills the server and deletes the venv; INT/TERM map to exit 130/143.
  - [x] 2.4 Record into a staging dir; replace `testdata/contract/*.json` only after success (README kept).
- [x] **Task 3 — recorder and the case list (AC: 2, 3, 4)**
  - [x] 3.1 `backend-go/scripts/record_v1_fixtures.py` (httpx from v1's requirements): ordered cases — seed reads, theme/sector webhooks then their reads, news-ingest cases then the pending read, ai-analysis attached → read → updated → 404 → 422.
  - [x] 3.2 Every request sends `Host: localhost:8000` (stable `Location`); keep only `content-type`, `location`, `allow`; fail on any unexpected status.
- [x] **Task 4 — README, Makefile, docs (AC: 1, 4)**
  - [x] 4.1 `testdata/contract/README.md`: how it is recorded, versions (freezegun 1.5.5), file format, all 49 cases in order, D-062 observations, parity-test notes.
  - [x] 4.2 `make fixtures` target; `backend-go/README.md` command row. CI unchanged (does not run it).
- [x] **Task 5 — verification (AC: 5)**
  - [x] 5.1 Run twice, `diff -r` → identical; scan for local paths/secrets; `git status backend frontend` clean, no new files under `backend/`.
  - [x] 5.2 Fail-fast (`PYTHON=python3` → 3.14, `PYTHON=no-such-python`) and TERM-during-startup cleanup checked.
  - [x] 5.3 `gofmt -l .`, `go vet ./...`, `go test -race -count=1 ./...`, `golangci-lint run`, `shellcheck`.
- [x] **Task 6 — record decisions (AC: 1, 4)**
  - [x] 6.1 Decision rows D-139…D-142; DW-19, DW-20; DW-4/DW-16 notes; project-context parity rule note.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter + Edge Case Hunter + Acceptance Auditor). 0 decision-needed, 9 patch (all applied), 2 defer, 9 dismissed. Re-recorded after the patches: `diff -r` byte-identical, `backend/`/`frontend/` clean.

- [x] [Review][Patch] 3 cases recorded without a status check although README/D-139 say every status is checked (two are the D-062 cases) — now `expect(…, 307/422/422)` [backend-go/scripts/record_v1_fixtures.py:172]
- [x] [Review][Patch] Webhook 200 outcomes not checked: a `created` could be saved as `webhook-news-ingest-duplicate-*`, a seed article as `news-item-pending` — added `expect_outcome` (status + `event_id`) and a pending `ai_analysis is null` guard [backend-go/scripts/record_v1_fixtures.py:155]
- [x] [Review][Patch] Readiness probe had no timeout and honoured proxy vars — `--noproxy '*' --max-time 2` [backend-go/scripts/record_v1_fixtures.sh:82]
- [x] [Review][Patch] Port bind race: a foreign server answering `/health` could be recorded — liveness check of our server after the wait (freeze guard is the second line) [backend-go/scripts/record_v1_fixtures.sh:98]
- [x] [Review][Patch] `curl` missing → misleading 20 s timeout — fail-fast check [backend-go/scripts/record_v1_fixtures.sh:36]
- [x] [Review][Patch] Server log deleted unseen when recording fails after startup — EXIT trap prints its tail on any non-zero exit [backend-go/scripts/record_v1_fixtures.sh:45]
- [x] [Review][Patch] Fixture replace deleted before copying (failed `cp` → empty dir) — copy first, then remove stale cases [backend-go/scripts/record_v1_fixtures.sh:118]
- [x] [Review][Patch] AC1 "installed freezegun version is written into README" was static text only — the script now fails if the README table does not name the installed version (verified with a mismatching README in a scratch copy: run stops, fixtures untouched) [backend-go/scripts/record_v1_fixtures.sh:109]
- [x] [Review][Patch] Doc accuracy: README stated v2 behaviour as fact and cited a not-yet-existing `contract_test.go`; generated-id substitution for replayed requests undocumented; `ai_summary.date` format compare and `market_open` constant noted; D-073 row still "freezegun unverified"; DW-19 misquoted the architecture [backend-go/testdata/contract/README.md, decision-log-v2.md D-073, deferred-work-v2.md DW-19]
- [x] [Review][Defer] Coverage gaps for the parity harness: CORS, list-after-ingest/read-after-update/retention, fractional seconds, UTC/BKK date boundary, raw wire bytes [backend-go/scripts/record_v1_fixtures.py] — deferred to Story 2.2 as DW-21
- [x] [Review][Defer] Seeded `uuid.uuid4` is process-global; a dependency that calls it would shift ids [backend-go/scripts/v1_frozen_server.py:46] — deferred as DW-22 (same trigger as DW-20)

## Dev Notes

- **v1 facts that shape the recorder.** `backend/app/services/mock_data.py` sets `_now = datetime.now(timezone.utc)` and `TODAY = date.today()` at import → freeze before import. `news_store.ingest` uses `uuid.uuid4()` → seeded replacement for idempotency. `market.get_market_overview` uses naive `datetime.now().strftime("%H:%M")`. `main.py` calls `load_dotenv()` → set env vars explicitly (dotenv never overrides). Theme archive cutoff: `last_article_at <= now − 48 h` → 410. Routers have prefix + `"/"` routes, so Starlette's `redirect_slashes` answers 307 for `/news`, `/daily-brief`, `/trends`, and `/health/`.
- **freezegun 1.5.5 pitfall (found in dev):** `FakeDatetime.now(tz)` adds `tz_offset` even for aware results, so `tz_offset=7` shifted every seed time 7 h into the future. Do not use `tz_offset` (D-139).
- **Out of scope:** the parity harness and comparisons (Story 2.2 and Epic 2/3), debugging-guide chapter (Story 1.6). No Go code changes.
- **Constraints:** v1 under `backend/`/`frontend/` read-only (not even bytecode: `PYTHONDONTWRITEBYTECODE=1`); existing `backend/venv` untouched; no secrets.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` — Story 1.5
- `_bmad-output/planning-artifacts/architecture-v2.md` — "Parity testing" [D-046 🔁 D-073], API table row `GET /news/` [D-062], project tree (`scripts/record_v1_fixtures.sh`, Makefile `fixtures`)
- `_bmad-output/planning-artifacts/decision-log-v2.md` — D-046, D-062, D-073, D-081
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` — DW-4 (`/health/`), DW-16 (gofmt walks `testdata/`)
- `docs/api.md`; `backend/app/main.py`, `routers/*.py`, `services/*_store.py`, `services/mock_data.py`, `models/schemas.py`

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- First recording used `tz_offset=7`: `news-list-default` showed seed times `2026-06-22T04:00:00Z…09:00:00Z` (after the frozen instant). `freezegun/api.py` `FakeDatetime.now`: `tz.fromutc(now.replace(tzinfo=tz)) + cls._tz_offset()` → offset applied to aware times too. Removed `tz_offset`; added the `news-001` guard. Second recording: `news-001` 21:00Z … `news-005` 02:00Z, `last_updated` 02:00Z, snapshot 02:55Z, brief `generated_at` 02:30Z, `brief_date` 2026-06-22, `is_fallback` false.
- Idempotency: two consecutive `./scripts/record_v1_fixtures.sh` runs (each with its own fresh venv and random port) → `diff -r run1 testdata/contract` → no output, `IDENTICAL`. Each run ~24 s.
- Cleanup: `PYTHON=python3` → `python3 is Python 3.14, need 3.13.` exit 1; `PYTHON=no-such-python` → install hint, exit 1. `kill -TERM` while the server was starting → exit 143, `pgrep -fl v1_frozen_server` empty, no `ask-v1-fixtures.*` left in `$TMPDIR`, fixtures unchanged.
- v1 untouched: `git status --short backend frontend` empty; `find backend frontend/src -newer scripts/v1_frozen_server.py` empty.
- Scan: `grep -rniE "token|secret|api[_-]?key|password|/Users|suthida|/var/folders|127\.0\.0\.1" testdata` → only the README sentence about the `127.0.0.1` bind.
- Checks (backend-go, 2026-12-05): `gofmt -l .` → empty; `go vet ./...` → ok; `go test -race -count=1 ./...` → ok `cmd/ask`, `internal/clock`, `internal/config`, `internal/httpapi`, `internal/logx`; `golangci-lint run` → `0 issues.`; `shellcheck scripts/record_v1_fixtures.sh` (ShellCheck 0.11.0 from the `shellcheck-py` wheel in a scratch venv outside the repo; not installed on the machine) → no findings; `py_compile` of both Python scripts ok (`__pycache__` removed afterwards).

### Completion Notes List

- 49 fixtures in `backend-go/testdata/contract/` (AC list + `health-trailing-slash`, `trends-list-empty`, `market-sectors-empty`); README lists them in recording order with statuses.
- **D-062 resolved:** empty `category` → 422 `loc ["query","category"]` (`literal_error`); `limit=abc` → 422 `loc ["query","limit"]` (`int_parsing`) (D-142).
- **freezegun 1.5.5**, pinned in the script (D-141); also fastapi 0.115.0, starlette 0.38.6, pydantic 2.9.2 / core 2.23.4, uvicorn 0.30.6.
- Observed v1 details not in `docs/api.md`: 307 for no-slash paths and `/health/` (absolute `Location` from `Host`, empty body, no content-type); 405 `allow: GET`; 410 `Theme archived`; two 404 strings (`News not found` vs `News item not found`); `/market/overview` `last_updated` uses naive server-local time (`"03:00"` under freezegun = UTC); timestamps echo the input offset (`+07:00`).
- Decisions: D-139 (launcher approach), D-140 (seeded uuid4), D-141 (fixture shape, pin, extra cases), D-142 (D-062 + overview `last_updated`). Deferred: DW-19 (architecture text), DW-20 (v1 transitive deps unpinned). Notes added to DW-4 and DW-16.
- Not changed: `backend/`, `frontend/`, CI workflow, Go code.

### File List

- `backend-go/scripts/record_v1_fixtures.sh` (new)
- `backend-go/scripts/v1_frozen_server.py` (new)
- `backend-go/scripts/record_v1_fixtures.py` (new)
- `backend-go/testdata/contract/README.md` (new)
- `backend-go/testdata/contract/*.json` (new — 49 files)
- `backend-go/Makefile` (modified — `fixtures` target)
- `backend-go/README.md` (modified — `make fixtures` row)
- `_bmad-output/project-context-v2-go.md` (modified — parity-test fixture note)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-139…D-142)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-19, DW-20; notes on DW-4, DW-16)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 1.5 → review)
- `_bmad-output/implementation-artifacts/v2-1-5-record-v1-contract-fixtures-under-a-frozen-clock.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev: recorder (launcher + driver + case recorder), 49 fixtures, README, `make fixtures`; D-139…D-142, DW-19/20; status review |
| 2026-12-05 | Code review (autonomous): 9 patches applied (status/outcome assertions, probe hardening, safe replace, freezegun README guard, doc fixes), DW-21/DW-22 deferred; re-recorded byte-identical; status done |
