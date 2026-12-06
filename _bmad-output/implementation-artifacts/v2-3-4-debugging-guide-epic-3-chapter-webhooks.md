# Story 3.4: Debugging guide — Epic 3 chapter (webhooks)

Status: done

<!-- ASK v2 story. Sprint key: v2-3-4-debugging-guide-epic-3-chapter-webhooks (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want to know how to call, trace and troubleshoot the webhooks,
so that manual backfills do not become a black box.

**Implements:** D-031 · **Requirements:** AR26 · **Epic:** 3 (machine routes and webhooks, last story of the epic, no owner gate)

## Acceptance Criteria

1. **Calling and tracing.** Given the Epic 3 chapter in `docs/debugging-guide-go.md` (§7, after the Epic 2 chapter), when the owner reads it, then it contains ready-to-run `curl` examples for `POST /webhooks/news-ingest` and `POST /webhooks/ai-analysis` (token read from the environment, `X-Request-ID` set by hand), the log lines each emits (`request_id`, `status`, `news_id`), and how to follow one `request_id` through the logs.
2. **SQL section.** Given the SQL section, when the owner needs it, then it has queries to find an article by URL or by content hash, a correct way to compute the normalised hash of a suspected duplicate, and a query listing analyses by `source` (`webhook` vs `worker`).
3. **Failure catalogue.** Given the failure catalogue, when something goes wrong, then it covers (symptom → diagnosis → fix): 401 (token unset vs wrong vs `Bearer` prefix missing), 404 because the route is not registered (token unset), 429 and `Retry-After`, reading a 422 `loc` (including a list-element `loc` with an integer index), an unexpected `duplicate` (which key matched and why — URL vs normalised hash), and a body over 1 MiB (413).
4. **Deferred items targeted here.** DW-67 (a) — a body read error that is not a client cancel logs ERROR `… read failed` + 500 — is explained in the catalogue; the attach concurrency behaviour (D-236/D-244: the article row lock, `attached` vs `updated`) and its known limit (DW-68) are explained; DW-61 (two INFO lines per refused request) is described as expected log volume.
5. **Accuracy (orchestrator brief).** Every command, log line, status, error body, env var, Make target and SQL statement is taken from the code in `backend-go/` and produced by a real run: the binary built into the session scratch folder, run against the compose database (host port 55432, never 5432) with a throwaway token kept in a shell variable only (never written to a repo file). The normalised hash is not claimed to be computable in pure SQL unless an identical result was verified; anything not run is marked **Not verified**.
6. **Hygiene.** Documentation only: no Go code change (backend-go `git diff`/`status` identical before and after), no `backend/`/`frontend/` change, no `.env` or scratch file left in the repo, the compose database left running (never `down -v`), the binary stopped.

## Tasks / Subtasks

- [x] **Task 1 — real runs (AC: 1–5)**
  - [x] 1.1 Build `./cmd/ask` into the scratchpad; start it twice: without `WEBHOOK_TOKEN` (boot line, 404 on both webhooks) and with a token from `openssl rand -hex 32` held in a shell variable.
  - [x] 1.2 news-ingest: `created`, `duplicate: source_url`, `duplicate: content_hash` (same text with different markup/case/spacing); ai-analysis: `attached`, `updated`, 404 `News item not found`; capture each access line and INFO line.
  - [x] 1.3 Failures: 401 ×3 (no header, wrong token, missing `Bearer ` prefix / other scheme), 429 with `Retry-After` (11 rapid calls), 422 bodies (missing field, naive datetime, bad `category`, non-object body, list-element `loc`, too many sectors), 413 (declared and streamed/chunked), and the `request_id` trail with `jq`.
  - [x] 1.4 SQL: find by URL, by hash, analyses by `source`; compute the normalised hash (Go helper) and check whether a SQL expression gives the same value (plain text and HTML cases).
- [x] **Task 2 — write the chapter (AC: 1–4)** — Epic 3 chapter in §7, contents entry, §1 "Epic 3 chapter follows in Story 3.4" pointer updated, Java comparisons where useful; internal anchors checked.
- [x] **Task 3 — records and checks (AC: 5–6)** — decision rows after D-247, DW items marked where covered, sprint status `review`, backend-go diff snapshot compared, Go tests run only if Go code was touched (it should not be).

### Review Findings

Code review 2026-12-06 (autonomous; documentation change, so the layers were adapted: acceptance audit against the story ACs and epics-v2 Story 3.4, plus an accuracy pass that grepped every quoted log message, key, status, body, header, env var, Make target, file:line and SQL object against `backend-go/`, re-ran every SQL statement of the chapter against the compose database inside a rolled-back transaction, and re-computed the normaliser hashes with the real `domain` package through `go test -overlay` — no file added to the repo). All ACs met; no HIGH/MEDIUM issue. Triage: D-251.

- [x] [Review][Patch] Epic 1 "Config errors at boot" said the database-URL errors end with `(value not shown)`; they can only fail as `required, not set` (only the token errors say `(value not shown)`) [docs/debugging-guide-go.md:916]
- [x] [Review][Patch] "An unexpected duplicate" fix gave `DELETE FROM news_items WHERE id = '<id>'` without a warning; added: not undoable, cascades to the analysis and `theme_articles` (leaves Trends), SELECT first, never on production without a backup [docs/debugging-guide-go.md:2493]
- [x] [Review][Patch] DW-68 paragraph was garbled ("overwritten correctly but reported as attached"); reworded [docs/debugging-guide-go.md:2394]
- [x] [Review][Patch] The READ COMMITTED snapshot note under "Concurrent attaches" was labelled *Java comparison*; relabelled *Why two statements* [docs/debugging-guide-go.md:2365]
- [x] [Review][Defer] The hash helper asks the owner to create and then `rm` a file in `internal/domain/`; `go test -overlay` would do the same without touching the repo (risk: a forgotten scratch file gets committed) [docs/debugging-guide-go.md:2277] — deferred, DW-71

## Dev Notes

- **Scope:** documentation only (`docs/debugging-guide-go.md`) plus BMAD records. No Go code. Do not run `docker compose down -v`; leave the database up.
- **What the chapter must describe (from the code, not from memory):**
  - Registration (`internal/httpapi/server.go`, `machine.go`): `registerMachine` adds `POST /webhooks/news-ingest` and `POST /webhooks/ai-analysis` only when `WEBHOOK_TOKEN` is non-empty; otherwise one INFO `webhook routes disabled: WEBHOOK_TOKEN not set` at boot and the routes fall through to the router's 404 `{"detail":"Not Found"}` (D-047). Same for `INTERNAL_TOKEN` (`internal routes disabled: INTERNAL_TOKEN not set`).
  - Guard order (`machineGuard.protect`): per-IP rate limit **first** (`rate.Limit(1)`, burst 10; INFO `rate limited` with `client_ip`; 429 `{"detail":"Too Many Requests"}` + `Retry-After` seconds rounded up, min 1), then bearer: exactly one `Authorization` header, scheme `Bearer` case-insensitive, one space, non-empty rest (`auth rejected: no bearer token`), then SHA-256 digests compared with `subtle.ConstantTimeCompare` (`auth rejected: wrong token`); both 401 `{"detail":"Unauthorized"}` + `WWW-Authenticate: Bearer`. The token is never logged. Refused calls also consume a token of the bucket (only the 429 refusal does not).
  - Client IP: `TRUSTED_PROXY_HEADER` (canonical form; `X-Forwarded-For` right-most entry) else the TCP peer; `::ffff:` unmapped.
  - Body: `limitBody` (1 MiB, `maxBodyBytes = 1 << 20`) and `readWebhookBody`: declared `Content-Length` > 1 MiB refused before reading, streamed over → `*http.MaxBytesError`; both 413 `{"detail":"Request Entity Too Large"}` + `Connection: close`, not logged beyond the access line. Other read errors → ERROR `news ingest read failed` / `analysis attach read failed` + 500, or 499 `request cancelled` (DW-67 a).
  - news-ingest: decode into `json.RawMessage` fields, every invalid field in v1 order (`headline, source, source_url, published_at, category, content, summary, featured`); `loc` `["body", field]`, or `["body"]` for a non-object / invalid JSON body. Service: `Validate` → `ContentHash` → one tx: `NewsIDBySourceURL` → `NewsIDByContentHash` → `InsertNews … ON CONFLICT DO NOTHING` → re-read on conflict (D-226). Response `{"event_id": "<id>", "status": "created"|"duplicate"}`; log `news ingested` or `news ingest duplicate: source_url|content_hash` with `news_id` (the stored article for a duplicate, D-228). A duplicate changes nothing.
  - Normaliser (`domain/normalize.go`): x/net/html tokenizer, text tokens kept (entities decoded), `script`/`style` text dropped, every tag boundary a space, `strings.Fields` (Unicode whitespace) joined by one space, `strings.ToLower`; `ContentHash` = lowercase hex SHA-256 of that, stored in `content_hash char(64)` (unique). Content that normalises to "" is a 422 (D-224). Gaps: DW-65.
  - ai-analysis: fields `news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at`; lists ≤ 3 / ≤ 5 (`too_long`), element errors `["body","affected_sectors",1]` with a JSON number (D-239); unknown article → 404 `{"detail":"News item not found"}` with no extra log line (D-242); success → INFO `analysis attached` / `analysis updated` + `news_id`, response `{"status":"attached"|"updated"}`. Service: one tx `SELECT … FOR UPDATE` on the article, then `NewsHasAnalysis`, then `UpsertWebhookAnalysis` (source `'webhook'`, model/prompt_version NULL, `analysis_at` as sent) (D-236, D-244). DW-68: only writers that take the same lock are serialised.
  - Tables: `news_items` (`uq_news_items_source_url`, `uq_news_items_content_hash`, `ck_news_items_source_url`, `ck_news_items_category`), `ai_analyses` (`source IN ('worker','webhook')`).
- **Accuracy method:** as D-143 — paste real output, state trimming, mark **Not verified**.
- **Normalised hash:** no CLI exists for it. A throwaway test file (same pattern as the Epic 1 scratch panic test) is the honest method; a SQL expression may only be offered for the cases where it was shown to be equal.

### Project Structure Notes

- Only `docs/debugging-guide-go.md` changes in `docs/`; chapter placed before the `<!-- Next chapter … -->` marker, which moves to Epic 4.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Story 3.4
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-047, D-050, D-094, D-218, D-223…D-247
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-61, DW-65, DW-67, DW-68, DW-69
- Story files v2-3-1, v2-3-2, v2-3-3; v2-2-8 (chapter format)
- `backend-go/internal/httpapi/{server,machine,webhooks,respond,middleware,dto}.go`, `internal/service/news.go`, `internal/store/{analyses,news}.go`, `internal/store/queries/{news,analyses}.sql`, `internal/store/migrations/0000{1,2}_*.sql`, `internal/domain/{normalize,article,analysis,types}.go`, `README.md` (Logs)

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- Environment: compose `postgres:18` on 127.0.0.1:55432, dev database `ask` (`en_US.utf8`, db_version 6); binary `go build -o <scratchpad>/ask ./cmd/ask`; env vars from a scratch `env.sh` (`.env.example` values, `PORT=8765`, `SEED_DEMO_DATA=false`); throwaway token from `openssl rand -hex 32` kept in the session scratch folder (outside the repo, deleted at the end). No `.env` created; the owner's 5432 never used; the database left running.
- Real runs: boot without token (two `… routes disabled` lines, both webhooks 404) and with token; short token → `config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)`; ingest `created` / `duplicate: source_url` / `duplicate: content_hash`; attach `attached` / `updated` / 404 `News item not found`; 401 ×6 variants (+ lower-case `bearer` accepted); GET → 405 `Allow: POST`; trailing slash, typo and `/webhooks/daily-brief` → 404 with token; 12+1 rapid calls → 429 `Retry-After: 1` on both webhooks, allowed again after 1 s; `::1` vs `127.0.0.1` separate buckets, `X-Forwarded-For` ignored without `TRUSTED_PROXY_HEADER`; 422 bodies (five-field ingest, `["body"]` for array and invalid JSON, list-element `loc` with integer index, `too_long`, 422 before 404); 413 declared and chunked (1 048 770-byte body), 401 for an unauthenticated big body; raw-socket partial bodies → 499 `unexpected EOF` and 499 `i/o timeout` after 15 s (client received `499 status code 499`); `pg_cancel_backend` on a waiting `NewsIDBySourceURL` → ERROR `news ingest failed` + 500 with SQLSTATE 57014; two concurrent attaches behind a psql `FOR UPDATE` holder → `pg_stat_activity` (`LockNewsForAnalysis`, `transactionid`/`tuple`, `pg_blocking_pids`) → one `attached`, one `updated` after ~5 s; four `jq` trails; SQL by URL, by hash, which-key-matched (`-v` + `:'var'`), analyses by source; clean-up `DELETE 2` with cascade check.
- Normalised hash: `go run` of an outside file → `use of internal package … not allowed`; throwaway `internal/domain/scratch_hash_test.go` (deleted) gave `4400177e…` for both the stored HTML content and the plain-text duplicate; SQL shortcut compared on five inputs (equal for plain/Thai, different for HTML, U+00A0, `&amp;`); DW-65 (c) collision `SET<b and x>3 rose` = `SET 3 rose` (`ff6fa160…`).
- Checks: backend-go `git diff` + `git status --short` sha1 identical before/after (`a16800a2…`); `git status --short -- backend frontend` empty; `gofmt -l .` empty, `go vet ./...` ok, `go test -count=1 ./...` ok; 70 internal anchors in the guide resolve (script, 0 broken). Server stopped (`server stopped` line), no process left.

### Completion Notes List

- `docs/debugging-guide-go.md`: new **Epic 3 — Webhooks** chapter (AC 1–4): package map; turning the routes on (token in `.env`, same value exported for curl); request flow guard → handler → service → store with Spring Security / Bucket4j / `@Valid` / `PESSIMISTIC_WRITE` comparisons and practical consequences of the order; ready-to-run curl for both webhooks with real responses; all log lines (real lines + table); following one `request_id` and one `news_id` with `jq`; SQL by URL, by hash, which key matched, the normalised hash (Go helper + SQL shortcut with its limits), analyses by `source`; concurrent attaches (D-236/D-244, `pg_stat_activity` evidence, DW-68); failure catalogue: 404 not registered, 401 variants, 429 + `Retry-After` + client IP, 422 `loc` (incl. list index), unexpected duplicate (URL vs hash, DW-65), 413, body read errors / 499 (DW-67 a), 500 with error-prefix → query table; clean-up SQL.
- Cross-links: contents, header date note, §1 token paragraph, §2 `news_id` key row and follow-an-article paragraph, Epic 2 422 entry → Epic 3. Next-chapter marker moved to Epic 4.
- **Not verified** (marked in the guide): Delve breakpoints for the webhook path; the ERROR `… read failed` + 500 path (not reproducible with net/http here); the `insert conflicted but no matching row` error; the NUL-character 422.
- Decisions D-248…D-250; DW-67 (a) resolved; DW-61/DW-68 annotated (stay open); new DW-70 (stalled uploader receives a literal 499). Engineering-journal entry left to the orchestrator.
- Not changed: Go code, migrations, README, `docs/api.md`, `backend/`, `frontend/`.

### File List

- `docs/debugging-guide-go.md` (modified — Epic 3 chapter and cross-links)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-248…D-250)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-67 a resolved, DW-61/DW-68 notes, DW-70)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 3.4 → review)
- `_bmad-output/implementation-artifacts/v2-3-4-debugging-guide-epic-3-chapter-webhooks.md` (this story, new)

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-06 | Dev: Epic 3 chapter from real runs against the compose database, D-248…D-250, DW-67 (a) resolved, DW-70; status review |
| 2026-12-06 | Code review (autonomous): 4 doc patches applied, 1 deferred (DW-71), D-251; status done |
