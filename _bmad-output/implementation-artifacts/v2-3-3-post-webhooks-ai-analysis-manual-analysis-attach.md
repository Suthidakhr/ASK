---
baseline_commit: 9f91b5756344c023fef2c23abe18fb92be8019f6
---

# Story 3.3: `POST /webhooks/ai-analysis` — manual analysis attach

Status: done

<!-- ASK v2 story. Sprint key: v2-3-3-post-webhooks-ai-analysis-manual-analysis-attach (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want to attach or correct an analysis by hand,
so that I can backfill or fix an article without paying for a Claude call.

**Implements:** D-047, D-044, D-096 · **Requirements:** FR-A01 (limits), FR-A05, NFR-R01 · **Epic:** 3 (no owner gate to build and test — D-113; real `WEBHOOK_TOKEN` values stay ⏳ D-047, Epic 8) · **Decisions made while creating this story:** D-236…D-243 · **Closes deferred items:** DW-32 (list-index `loc`), DW-33 (`AIAnalysisResponse.Status` typing — last open part), DW-21(b) (read after `updated`)

## Acceptance Criteria

1. **Attach and update (v1 parity, D-096, D-237).** With `WEBHOOK_TOKEN` set and a valid bearer token, `POST /webhooks/ai-analysis` with a valid v1 `AIAnalysisPayload` for an existing `news_id` answers **200** `{"status":"attached"}` when the article had no analysis and `{"status":"updated"}` when it had one (from the worker, the seed or an earlier webhook). The row in `ai_analyses` holds exactly the posted `summary`, `affected_sectors`, `affected_stocks` (order kept), `sentiment` and the **caller's** `analysis_at`; `source = 'webhook'`, `model` and `prompt_version` NULL, `input_truncated = false`, `input_original_chars` NULL; `created_at` is kept on update, `updated_at` = the service clock. Nothing on `news_items` changes (`analysis_tracked` untouched).
2. **Exactly one `attached` under concurrency (NFR-R01, D-236).** Attach runs in **one** `store.WithTx` that first locks the article row (`SELECT … FOR UPDATE`) and reads whether an analysis exists, then upserts. N concurrent first deliveries for the same article → exactly one `attached`, N−1 `updated`, one `ai_analyses` row (integration test, `-race`, barrier start). Delivering the same payload twice leaves one row with the same values (second answer `updated`).
3. **Unknown article (v1 parity, D-240).** An unknown `news_id` → **404** `{"detail":"News item not found"}` (note: not `News not found`, which is `GET /news/{id}`). A `news_id` containing a NUL character → the same 404 without a database call. The payload is fully validated first: an invalid payload for an unknown article is a 422, as in v1.
4. **Validation (422, FastAPI list shape, D-238, D-239).** Every invalid field in one list, in v1 field order (`news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at`), each list-item error after its field and in index order:
   - `news_id`: missing → `missing`; `null`/non-string → `string_type`. Any string (also `""`) passes validation (then 404 if unknown).
   - `summary`: missing → `missing`; `null`/non-string → `string_type`; `""` → `string_too_short` (v1 `min_length=1`; whitespace-only accepted); NUL → `value_error` (D-224 extended).
   - `affected_sectors` / `affected_stocks`: missing → `missing`; not a JSON array (incl. `null`) → `list_type`; **more than 3 sectors / 5 stocks → `too_long` on the field (the D-047 contract change; items are then not checked)**; an element that is not a JSON string → `string_type` with `loc` `["body","affected_sectors",<index>]` (integer index, as FastAPI); an element with NUL → `value_error` at that index. Empty lists, empty-string elements and duplicates are accepted (v1 parity).
   - `sentiment`: missing → `missing`; anything but `"bullish"`, `"bearish"`, `"neutral"` (incl. `null`, numbers, other case) → `literal_error`.
   - `analysis_at`: same rules as news-ingest `published_at` — missing → `missing`; non-string → `datetime_type`; naive date-time → `timezone_aware`; anything else not RFC 3339 → `datetime_from_date_parsing`.
   - Body not valid JSON → `["body"]` `json_invalid`; not a JSON object → `["body"]` `model_attributes_type`; body `null` → every required field `missing` (D-223 rules). Unknown fields are ignored.
5. **Body limit.** Over 1 MiB → **413** `{"detail":"Request Entity Too Large"}` with `Connection: close` (declared `Content-Length` refused before reading; streamed body via `*http.MaxBytesError`) — the same helper as news-ingest (D-227). The machine guard (rate limit → bearer) still runs first.
6. **Read after attach (v1 parity).** After `attached`, `GET /news/{id}` and `GET /news/` show `ai_analysis` with the posted values (`analysis_at` as the pinned UTC timestamp); after `updated`, they show the new values (closes DW-21(b)).
7. **Parity.** The recorded `webhook-ai-analysis-attached`, `news-item-attached`, `webhook-ai-analysis-updated`, `webhook-ai-analysis-not-found` and `webhook-ai-analysis-bad-sentiment` cases replay against the seeded database **through the real webhook**, appended to the ingest block in v1 recording order, with v1's generated id substituted by v2's (exact compare); they leave `fixtureOwners` (which then holds only the three input-only entries). `TestContractFixtureInventory` still accounts for every fixture.
8. **Logs (D-242).** Each successful attach logs exactly one INFO line from the handler — `analysis attached` or `analysis updated` — with `news_id` (plus `request_id` from the ctx logger). 404 and 422 add no line (the access line carries the status). A store failure → ERROR `analysis attach failed` + generic 500 (499 if the client left, `writeServiceError`); a body read failure → ERROR `analysis attach read failed`. Never the summary text, the payload or the token.
9. **Docs.** `docs/api.md` "v2 backend (Go)": the "Status of the handlers" bullet says both webhooks are live; a new "`POST /webhooks/ai-analysis` in v2" list states the D-047 limits (> 3 sectors / > 5 stocks → 422 `too_long`), the other v2-only 422 rules (NUL, `["body"]` loc, `analysis_at` RFC 3339 only, list-item `loc` with index), 413, `analysis_at` kept as sent (D-096), an attach replaces any existing analysis (also one from the AI worker) and marks it `source='webhook'` so the worker never re-analyses that article (Epic 6), and it costs no Claude call. v1 sections untouched. `backend-go/README.md` status paragraph, log-line table and layout updated.
10. **Scope.** No Claude call, no job, no AI switch, no change to `analysis_tracked` (Epic 6); no Epic 3 debugging-guide chapter (Story 3.4); no new dependency; no migration (the `ai_analyses` CHECKs from 00002 already enforce sentiment and the 3/5 limits as the database backstop). No change under `backend/` or `frontend/`. No real token anywhere.

## Tasks / Subtasks

- [x] **Task 1 — domain (AC 1, 4)**
  - [x] 1.1 `domain/errors.go`: add `Index *int` to `FieldError` — the element of a list field, nil for the field itself (D-239). `ValidationError.Error()` prints `field[i]: msg` when set. Update `errors_test.go`.
  - [x] 1.2 `domain/types.go`: `type AttachStatus string` with `AttachAttached AttachStatus = "attached"`, `AttachUpdated AttachStatus = "updated"` (v1 `Literal["attached","updated"]`).
  - [x] 1.3 New `domain/analysis.go`: `const MaxAffectedSectors = 3`, `MaxAffectedStocks = 5` (FR-A01; the Epic 6 worker uses the same constants to drop invalid items) and `func (a AIAnalysis) Validate() *ValidationError` — `summary` `""` → `string_too_short`, NUL → `value_error`; each list: `len > max` → one `too_long` (`"List should have at most 3 items after validation, not 4"`), else NUL per element → `value_error` with `Index`; `!Sentiment.Valid()` → `literal_error` (msg from a new `SentimentLiteralMsg()` in `catalog.go`, built like `CategoryLiteralMsg`: `Input should be 'bullish', 'bearish' or 'neutral'`); zero `AnalysisAt` → `missing`. v1 field order; one error per field except per-index element errors. Return a literal `nil` when valid. Table tests in `analysis_test.go` (failure modes first: 4 sectors, 6 stocks, exactly 3/5 accepted, `[]` accepted, NUL at index 1 → `Index` 1, empty summary, whitespace summary accepted, bad sentiment, zero time, several at once in order).
- [x] **Task 2 — store (AC 1, 2, 3)**
  - [x] 2.1 `queries/analyses.sql`: rename `UpsertSeedAnalysis` → **`UpsertWebhookAnalysis`** (same SQL: insert with `source='webhook'`, `created_at = updated_at = sqlc.arg(now)`; `ON CONFLICT (news_id) DO UPDATE` sets every analysis field, `source='webhook'`, `model = NULL`, `prompt_version = NULL`, `input_truncated = false`, `input_original_chars = NULL`, `updated_at`; `created_at` kept). Update its comment: used by the webhook and the demo seed (D-237). `seed.go` calls the new name.
  - [x] 2.2 `queries/news.sql` (or `analyses.sql`): `-- name: LockNewsForAnalysis :one` `SELECT EXISTS (SELECT 1 FROM ai_analyses a WHERE a.news_id = n.id) AS has_analysis FROM news_items n WHERE n.id = sqlc.arg(id) FOR UPDATE OF n;` — one round trip: locks the article and says whether it has an analysis (D-236). `make generate`; commit the generated code; `sqlc diff` clean.
  - [x] 2.3 `store/news.go` (or new `store/analyses.go`): `LockNewsForAnalysis(ctx, t Tx, id string) (hasAnalysis bool, err error)` (`pgx.ErrNoRows` → wrap `domain.ErrNotFound`) and `UpsertWebhookAnalysis(ctx, t Tx, newsID string, a domain.AIAnalysis, now time.Time) error`, both on `s.q.WithTx(t.conn())` (pattern of `InsertNews`). **Pass non-nil slices**: pgx encodes a nil `[]string` as SQL NULL → `NOT NULL` violation → 500; wrap with a local `nonNilStrings` (or `slices.Clip(append([]string{}, xs...))`) so `[]` stores `'{}'`.
- [x] **Task 3 — service (AC 1, 2, 3)** in `service/news.go`
  - [x] 3.1 Extend `NewsStore` with `LockNewsForAnalysis` and `UpsertWebhookAnalysis`. Existing fakes embed `NewsStore`, so they still compile.
  - [x] 3.2 `func (n *News) AttachAnalysis(ctx context.Context, newsID string, a domain.AIAnalysis) (domain.AttachStatus, error)`: `if ve := a.Validate(); ve != nil { return "", ve }`; `if strings.IndexByte(newsID, 0) >= 0 { return "", fmt.Errorf("service: attach analysis: %w", domain.ErrNotFound) }` (D-240); `now := n.clock.Now()` once; inside one `WithTx`: `had, err := LockNewsForAnalysis` (ErrNotFound passes through wrapped) → `UpsertWebhookAnalysis(…, now)` → status `updated` if `had` else `attached`. Errors wrapped `service: attach analysis: …%w`; nothing logged here. No nested `WithTx`, no pool query inside the tx function.
  - [x] 3.3 Unit tests in new `service/news_attach_test.go` (call-order fake embedding `NewsStore`, failure modes first): validation error before any store call; NUL id → `ErrNotFound`, no store call; lock `ErrNotFound` → `errors.Is(err, domain.ErrNotFound)` and no upsert; lock/upsert/tx errors wrapped; `had=false` → `attached`, `had=true` → `updated`; upsert receives the caller's `AnalysisAt` unchanged and `now` = clock.
- [x] **Task 4 — HTTP handler (AC 1, 3, 4, 5, 8)** in `internal/httpapi/webhooks.go`
  - [x] 4.1 Refactor first (no behaviour change for news-ingest; its tests must stay green): extract `readWebhookBody(w, r, readFailedMsg string) ([]byte, bool)` (early `Content-Length` 413, `io.ReadAll`, `*http.MaxBytesError` → `writeTooLarge`, other error → `writeServiceError`); rename `decodePublishedAt(raw)` → `decodeAwareDatetime(field string, raw json.RawMessage)`; extract the "decode errors win over `Validate` errors, then sort by field order" merge into a helper that also sorts by `Index` (nil first, then ascending).
  - [x] 4.2 Consumer interface `AnalysisAttacher { AttachAnalysis(ctx context.Context, newsID string, a domain.AIAnalysis) (domain.AttachStatus, error) }`; `Deps.Attach AnalysisAttacher` in `server.go`; `cmd/ask/main.go` sets `Attach: news` (same `*service.News`).
  - [x] 4.3 `dto.go`: `AIAnalysisPayload` with every field `json.RawMessage` (`news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at`); `AIAnalysisResponse.Status` becomes `domain.AttachStatus` (closes DW-33).
  - [x] 4.4 `decodeAIAnalysis(body) (newsID string, a domain.AIAnalysis, ve *domain.ValidationError)` per AC 4: lists decode into `[]json.RawMessage` (non-array or `null` → `list_type`, `"Input should be a valid list"`); if `len > max` → record `too_long` here (the elements are not decoded, so `Validate` would see an empty list and miss it; share the message through a small domain helper such as `domain.TooLongMsg(max, n)`); else each element via `decodeString` → failure `string_type` with `Index`; collected into `make([]string, 0, n)` (never nil). `sentiment`: decode as string if possible, anything else (incl. `null`, number) → `literal_error` with `SentimentLiteralMsg()`. Then `a.Validate()`, skip fields that already failed decoding, sort (v1 order, then index).
  - [x] 4.5 `handleAIAnalysis(attach AnalysisAttacher)`: read body (`"analysis attach read failed"`) → decode → 422 `writeValidationError(w, r, locBody, ve)` → `attach.AttachAnalysis(r.Context(), newsID, a)`: `errors.As(*domain.ValidationError)` → 422 (defensive); `errors.Is(domain.ErrNotFound)` → `writeError(w, r, 404, "News item not found")`; other → `writeServiceError(w, r, "analysis attach failed", err)`; success → `logx.From(r.Context()).Info("analysis "+string(status), logx.KeyNewsID, newsID)` then `writeJSON(w, r, 200, AIAnalysisResponse{Status: status})`.
  - [x] 4.6 `respond.go`: `validationItem.Loc` becomes `[]any`; loc = `[src]`, + `Field` when not empty, + `*Index` when set (an `int`, so JSON has a number). Output for existing cases is byte-identical (respond tests stay green).
  - [x] 4.7 `server.go`: `{"POST /webhooks/ai-analysis", handleAIAnalysis(deps.Attach)}`; delete `notImplemented` from `machine.go` (no caller left) and update the D-216 comments. Nothing else in the guard/registration changes.
- [x] **Task 5 — tests (AC 1–8)**
  - [x] 5.1 `webhooks_test.go` (unit, fake `AnalysisAttacher`, `t.Parallel()`), failure modes first: table for every AC 4 rule alone and several at once (one list, v1 order, index order, no duplicate field), 4 sectors → `["body","affected_sectors"]` `too_long`, 6 stocks, `["a", 5, "b"]` → `["body","affected_sectors",1]` with the index a JSON **number**, `null` list → `list_type`, `"KBANK"` (string, not list) → `list_type`, `[]` accepted, `sentiment: "Bullish"` / `null` / `1` → `literal_error`, naive and date-only `analysis_at`, `+07:00` accepted, NUL in summary and in a list element, invalid JSON, `[]` body, `null` body, unknown fields ignored, `NewsID` with NUL reaches the fake (the 404 comes from the service); 413 by `Content-Length` and streamed; fake returns `ErrNotFound` → 404 `{"detail":"News item not found"}`; other error → 500 + ERROR `analysis attach failed`; `attached` / `updated` → 200 bodies and exactly one INFO line each with `news_id`; summary text never in logs. Write a `locsAny` helper that decodes `loc` as `[]any` (the existing `locs` helper decodes `[]string` and stays for news-ingest).
  - [x] 5.2 `service/news_integration_test.go` (or new `news_attach_integration_test.go`, `//go:build integration`, real Postgres, reset + migrate, no `t.Parallel()`): (a) attach on a created article → `attached`, row values exact, `source='webhook'`, model/prompt NULL, `created_at = updated_at = clock`; (b) second attach with other values → `updated`, values replaced, `created_at` kept, `updated_at` = later clock; (c) unknown id → `ErrNotFound`, no row; (d) attach over a **worker-style** row (insert by test SQL with `source='worker'`, `model`, `prompt_version`, `input_truncated=true`, `input_original_chars`) → `updated`, row now `source='webhook'`, NULLs, `false`; (e) `[]` lists store `'{}'` and read back as `[]` through `GetNews`; (f) concurrent: 4 goroutines (pool `MaxConns=4`) released by a barrier attach to the same article without analysis → exactly one `attached`, three `updated`, `count(*) = 1`; (g) `news_items` row (incl. `analysis_tracked`) unchanged after attach.
  - [x] 5.3 HTTP + DB (`webhooks_integration_test.go`, `seededHandler`): ingest an article → attach → `GET /news/{id}` shows the posted analysis (`analysis_at` pinned UTC) and `GET /news/` lists it with the analysis → attach other values → `updated` → `GET /news/{id}` shows the new values (DW-21(b)); attach to seed `news-001` (already analysed) → `updated` on the first call; NFR-R01: same payload twice → one row.
  - [x] 5.4 Parity (`contract_test.go`, `contract_integration_test.go`): `seededHandlerAt` adds `Attach: news`. Append to `ingestBlock`, in recording order: `webhook-ai-analysis-attached`, `news-item-attached`, `webhook-ai-analysis-updated`, `webhook-ai-analysis-not-found`, `webhook-ai-analysis-bad-sentiment` (the existing `ingestSubst` substitution covers their `news_id` / path; `not-found` uses the literal `does-not-exist`). Remove the five entries from `fixtureOwners`. Update the block's doc comment (and rename `ingestBlock` → `webhookBlock` only if it stays a trivial rename). The block then sends **9** webhook POSTs from one IP — inside the burst of 10 with the frozen clock; a comment says so, since a tenth webhook case would need a second client IP or a clock advance.
  - [x] 5.5 Adapt: `machine_test.go` `guardPassed` comment (ai-analysis now 422s the `{}` body like news-ingest — `newMachineHandler` has no `Attach`, which is never called for `{}`); `respond_test.go` if it asserts the `Loc` type; `contract_harness_test.go` DTO round trip still decodes `AIAnalysisResponse` (now typed). `cmd/ask/main_integration_test.go` `TestRunProtectsWebhooksWithToken`: after the created → duplicate steps, post an analysis for the created id → 200 `attached`, again → `updated`, and still no token in the output.
  - [x] 5.6 Mutation checks (record in Debug Log): `FOR UPDATE` removed → 5.2(f) fails (two `attached`) at least intermittently over `-count=20` — if it does not, say so and keep the deterministic proof via a wrapper store that runs a second attach between lock-read and upsert on another connection (it must block, then report `updated`); `had` ignored (always `attached`) → 5.2(b), parity `updated` fail; max 3 → 4 → AC 4 table fails; index dropped from `loc` → index tests fail; `source='webhook'` not set on update → 5.2(d) fails; nil slice passed to the store → 5.2(e) fails with a NOT NULL violation.
- [x] **Task 6 — docs and tracking (AC 9)**
  - [x] 6.1 `docs/api.md` v2 section per AC 9 (replace the 501 bullet; add the ai-analysis list after the news-ingest list). v1 sections untouched.
  - [x] 6.2 `backend-go/README.md`: status paragraph (ai-analysis live, no 501), log table rows `analysis attached`, `analysis updated`, `analysis attach failed`, `analysis attach read failed`, layout (`domain/analysis.go`).
  - [x] 6.3 `deferred-work-v2.md`: DW-32 resolved (list-index loc, D-239; timestamp forms stay RFC 3339 only, D-223); DW-33 resolved (D-241); DW-21(b) resolved (5.3). One line each.
  - [x] 6.4 Further decisions → new `decision-log-v2.md` rows after D-243. Story record; sprint status → `review`. Journal entry is the orchestrator's; the Epic 3 debugging-guide chapter is Story 3.4.

### Review Findings

Code review 2026-12-06 (autonomous; Blind Hunter + Acceptance Auditor layers, edge cases traced by the reviewer). No AC violation; the D-244 lock-then-check was verified independently as correct under READ COMMITTED. Triage: D-247.

- [x] [Review][Patch] README `request cancelled` row did not list `POST /webhooks/ai-analysis` (it reaches 499 via `writeServiceError`) [backend-go/README.md:121]
- [x] [Review][Patch] `docs/api.md` credited the concurrency guarantee to D-236 only; now D-236 + D-244 [docs/api.md:100]
- [x] [Review][Patch] No ai-analysis test that the guard runs before the body is read / before the 413 (AC 5); added `without a token the body is never read, even over 1 MiB` [backend-go/internal/httpapi/webhooks_test.go]
- [x] [Review][Defer] Attach lock serialises only writers that take it; Epic 6 worker must lock first; `FOR NO KEY UPDATE` would suffice [backend-go/internal/store/queries/analyses.sql] — deferred, DW-68
- [x] [Review][Defer] Explicit year-1 `analysis_at` reported as `missing` (`IsZero` means absent; same in news-ingest) [backend-go/internal/domain/analysis.go:52] — deferred, DW-69

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`internal/httpapi/webhooks.go`** (Story 3.2) — `NewsIngester`, `ingestFieldOrder`, `handleNewsIngest` (413 early + streamed, `io.ReadAll`, `decodeNewsIngest`, service call, one D-228 INFO line), `writeTooLarge`, `decodeNewsIngest` (RawMessage DTO → `failed` map → `Validate` merge → v1 order), `bodyError`, `decodeString` (rejects `null`), `naiveLayouts`, `decodePublishedAt`. **Change:** extract shared helpers (Task 4.1), add the ai-analysis handler and decoder. **Preserve:** every news-ingest behaviour and log line; all `webhooks_test.go` news-ingest tests pass unchanged.
- **`internal/httpapi/server.go`** — `Deps{Ready, News, Brief, Themes, Market, LegacyMarket, Ingest, Machine}`; `routes` registers `POST /webhooks/ai-analysis` → `notImplemented` inside the machine group (line ~89). **Change:** `Deps.Attach`, the handler. **Preserve:** guard order (limit → bearer → handler), no catch-all, the four dropped webhooks never registered.
- **`internal/httpapi/machine.go`** — guard, limiter, `notImplemented` (only caller is server.go). **Change:** remove `notImplemented` and its comment.
- **`internal/httpapi/respond.go`** — `validationItem{Loc []string, Msg, Type}`, `writeValidationError` (empty `Field` → `["body"]`). **Change:** `Loc []any` + index.
- **`internal/httpapi/dto.go`** — `AIAnalysisDTO` (read side, keep), `AIAnalysisResponse{Status string}` (type it), `NewsIngestPayload` (pattern for the new payload).
- **`internal/domain/errors.go`, `types.go`, `catalog.go`** — `FieldError{Field, Msg, Type}`, `AIAnalysis{Summary, AffectedSectors, AffectedStocks, Sentiment, AnalysisAt}` (the read type; reuse it as the input — no new input type is needed because the webhook sets exactly these fields), `Sentiment.Valid()`, `CategoryLiteralMsg()` (pattern for `SentimentLiteralMsg`).
- **`internal/service/news.go`** — `NewsStore` (reads + `WithTx` + three ingest methods), `News{store, clock, retentionDays, newID}`, `Ingest`. Architecture source tree puts `AttachAnalysis (webhook)` here. **Preserve** the constructor signature.
- **`internal/store/queries/analyses.sql`** — only `UpsertSeedAnalysis` (source `'webhook'`, the exact upsert this story needs); **`store/seed.go`** `seedOne` calls it (line ~124). **`store/tx.go`** — `WithTx` pins READ COMMITTED (D-233); the lock + re-read logic below relies on it.
- **`internal/store/migrations/00002_create_ai_analyses.sql`** — PK `news_id` FK → `news_items` ON DELETE CASCADE; `text[] NOT NULL` lists; CHECKs: sentiment union, `cardinality ≤ 3/5`, source `worker|webhook`, `source='webhook' OR (model AND prompt_version NOT NULL)`. Never edit; no new migration needed.
- **`internal/httpapi/contract_test.go` / `contract_integration_test.go`** — `ingestBlock` (6 cases) last in `replayedWithDB`, `ingestBlockIsLast`, `ingestSubst` (v1 id → v2 id), `fixtureOwners` holds the five 3.3 cases + three input-only entries, `seededHandlerAt` wraps with `withBearer`.
- **`cmd/ask/main.go`** — `news := service.NewNews(…)`; `Deps{…, Ingest: news, …}` (line ~117). Add `Attach: news`.

### Why attach is written this way (Java comparison for the owner)

- `SELECT … FOR UPDATE OF n` on the article ≈ JPA `@Lock(PESSIMISTIC_WRITE)` on the parent entity inside `@Transactional`: the second concurrent attach for the same article waits at the lock until the first commits, and under READ COMMITTED its next statement sees the committed analysis, so it answers `updated`. v1 got the same "exactly one `attached`" from a Python `threading.Lock` (D-236).
- The lock also gives Epic 6 a single serialization point per article: the analysis worker can take the same lock before its "skip if `source='webhook'`" check, so a manual correction can never be overwritten by a racing worker (note for Story 6.x; nothing to do here).
- We do not use `INSERT … ON CONFLICT … RETURNING (xmax = 0)`: it works but relies on a PostgreSQL internal; PostgreSQL 18's `RETURNING old.*` is documented but sqlc v1.31's parser support is unverified. The lock version is plain SQL the owner can read and debug (D-236).
- `json.RawMessage` per field ≈ reading a Jackson `JsonNode` and validating each field yourself, so every error is listed at once (D-223). A JSON list is decoded as `[]json.RawMessage` so a bad element can be reported with its index — FastAPI's `["body","affected_sectors",1]` (D-239).

### Architecture guardrails

- Layering: `httpapi` → `service` → `store`; `httpapi` imports `domain` and `logx` only (the status type lives in `domain`). No pgx type leaves `store`.
- `service.News.AttachAnalysis` is the single attach path; the limits live in `domain` (`MaxAffectedSectors/Stocks`) because the Epic 6 worker enforces the same FR-A01 limits (it drops invalid items with a WARN instead of a 422 — different reaction, same numbers).
- No `time.Now()` in service/store — `clock.Clock` once per call; `analysis_at` is the caller's (D-096), `created_at`/`updated_at` the clock's.
- Errors: wrap with `%w`, lowercase, `service: attach analysis: …`; log once in the handler; never a typed nil `*ValidationError` inside an `error`.
- No goroutines, no AI, no job. Detail strings verbatim: `News item not found`.
- No new log keys (`news_id`, `request_id` exist). Do not log the caller's unknown `news_id` (arbitrary input up to 1 MiB; the access line has the 404).
- Never call `WithTx` inside `WithTx`; inside the tx function use only `s.q.WithTx(tx.conn())` (pool `MaxConns=4`, DW-29).

### v1 behaviour to keep (`backend/app/routers/webhooks.py`, `services/news_store.py`, `models/schemas.py`)

- `AIAnalysisPayload`: `news_id: str`, `summary: str (min_length=1)`, `affected_sectors: list[str]`, `affected_stocks: list[str]`, `sentiment: Literal["bullish","bearish","neutral"]`, `analysis_at: AwareDatetime`; unknown fields ignored. v1 had **no** list limits — the 3/5 limits are the D-047 change.
- `attach_analysis`: under a lock, find the item; `"attached"` if its `ai_analysis` was `None` else `"updated"`; replace the whole analysis with `model_dump(exclude={"news_id"})`; unknown id → `None` → 404 `News item not found`. Seed articles have analyses, so the first attach to `news-001` is `updated`.
- Response `{"status": "attached"|"updated"}` (200). 422 before 404 (Pydantic runs before the handler).
- v1 test file `backend/tests/routers/test_webhooks_ai_analysis.py` covers: attached, read-after, second delivery `updated`, values replaced, unknown → 404, bad sentiment, naive `analysis_at`, empty summary, missing `news_id`, round trip. Every one has a v2 equivalent in Task 5.
- Fixture notes (`testdata/contract/README.md`): ai-analysis cases follow the ingest cases (attached → `news-item-attached` → updated → not-found → bad-sentiment); `news-item-attached` shows `published_at` with `+07:00` (v2 pins UTC; the comparator compares instants — already passing for `news-item-pending`).

### Testing standards

- stdlib `testing` + `httptest` + go-cmp; table-driven; unit tests `t.Parallel()`; integration tests `//go:build integration`, `TEST_DATABASE_URL`, reset per test, no `t.Parallel()`, `make test-integration` (`-p 1`). Never mock the DB for the attach/concurrency proofs.
- Failure-mode tests first (422s, 404, 413, store error).
- No `time.Sleep`: the concurrency test uses a barrier (`sync.WaitGroup` + start channel).
- Final checks as in Story 3.2: `gofmt -l .` empty; `go vet ./...` (+ `-tags integration`, `-tags spike`); `go test -race -count=1 ./...`; `make test-integration` twice in a row; `sqlc diff`; `golangci-lint run` (+ build tags) → 0 issues; `go mod tidy -diff`, `go mod verify`. Compose DB on port 55432 only; `docker compose down -v` at the end.
- Real-binary check (as 3.2): build into the session scratchpad, `env -i`, token from `openssl rand -hex 32` held only in a shell variable, `SEED_DEMO_DATA=true`: ingest an article → attach → 200 `attached` → same again → `updated` → `GET /news/{id}` shows it → `news-001` → `updated` → `does-not-exist` → 404 `News item not found` → 4 sectors → 422 `too_long` → 2 MiB → 413; grep the token and the summary text in the log = 0.

### Previous story intelligence (3.1, 3.2)

- 3.2 established the webhook pattern this story copies: RawMessage DTO, per-field decode, `Validate` in `domain` re-run by the service, merge without duplicate fields, `writeValidationError(locBody)`, `writeTooLarge`, one INFO line per success, `writeServiceError` for failures, consumer interface + `Deps` field + same `*service.News` in `main.go`.
- 3.2 review: `WithTx` pins READ COMMITTED (D-233) — the attach lock logic depends on it; typed webhook status (D-234) — do the same for `AIAnalysisResponse` (D-241).
- 3.2 deferred DW-67(b): a nil `Deps.Ingest` panics per request; same for `Deps.Attach` — accepted, `main.go` wires both.
- 3.1: gosec G101 flags constants named `…Token` with string values — generate test tokens at runtime. Parity DB run authenticates via `withBearer`; burst 10 per IP with a frozen limiter clock.
- `encoding/json` matches field names case-insensitively (`News_ID` decodes into `news_id`) — accepted and documented in 3.2 (D-223); same here, no new doc line needed beyond "as news-ingest".

### Git intelligence

- HEAD `9f91b57` (Epic 2 docs). Stories 3.1 and 3.2 are done but **uncommitted** in the working tree (`machine.go`, `webhooks.go`, `normalize.go`, `article.go`, migration 00006, ingest queries, parity ingest block, docs). Build on the working tree; do not revert or commit anything.
- No new library; `go.mod` unchanged by this story (x/net already direct since 3.2).

### Latest technical notes

- No new dependency, so no version research was needed. pgx v5 encodes a nil Go slice as SQL `NULL` (and an empty non-nil slice as `'{}'`) — hence the non-nil rule in Task 2.3.
- PostgreSQL stores `timestamptz` with microsecond precision; a caller's nanosecond `analysis_at` is rounded on write. Parity is unaffected (fixtures use whole seconds).
- Pydantic 2.9 messages used for wording (parity compares `loc` only): `too_long` "List should have at most 3 items after validation, not 4"; `list_type` "Input should be a valid list"; `literal_error` "Input should be 'bullish', 'bearish' or 'neutral'".

### Project Structure Notes

- New: `internal/domain/analysis.go` (+ `analysis_test.go`), `internal/service/news_attach_test.go` (+ integration test file if not appended to `news_integration_test.go`).
- Modified: `domain/{errors,errors_test,types,catalog}.go`, `httpapi/{webhooks,webhooks_test,webhooks_integration_test,dto,respond,server,machine,machine_test,contract_test,contract_integration_test}.go`, `service/news.go`, `store/{news.go or analyses.go,seed.go}`, `store/queries/{analyses,news}.sql`, `store/sqlc/*` (generated), `cmd/ask/{main,main_integration_test}.go`, `docs/api.md`, `backend-go/README.md`, tracking files.
- Variance: the architecture lists the endpoint row's 422 causes as "> 3 sectors, > 5 stocks, sentiment outside the union"; this story also returns 422 for NUL and list-element type errors with an index `loc` (D-238/D-239) — consistent with D-224/D-223, documented in `docs/api.md`.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 3, Story 3.3 (and 3.4 for what not to do here); Story 1.5 for the fixture order
- `_bmad-output/planning-artifacts/architecture-v2.md` → Schema (`ai_analyses`), Endpoint inventory (`POST /webhooks/ai-analysis` row), Jobs table (analyze skips `source='webhook'`), source tree (`service/news.go` AttachAnalysis)
- `_bmad-output/project-context-v2-go.md` → Inbound JSON (webhooks), HTTP contract, Layering, Testing Rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-044, D-047, D-096, D-216, D-223, D-224, D-227, D-228, D-233, D-234, D-236…D-243
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-21(b), DW-29, DW-32, DW-33, DW-67
- `backend-go/testdata/contract/README.md` → ai-analysis cases, "two different 404 strings"
- v1: `backend/app/routers/webhooks.py`, `backend/app/services/news_store.py` (`attach_analysis`), `backend/app/models/schemas.py` (`AIAnalysisPayload`, `AIAnalysisResponse`), `backend/tests/routers/test_webhooks_ai_analysis.py`
- Previous story: `v2-3-2-article-ingest-service-and-post-webhooks-news-ingest.md`

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (bmad-dev-story, autonomous mode)

### Debug Log References

- **D-236 query checked on postgres:18 before coding (scratch schema in `ask_test`, dropped after):** session A locks the parent and inserts the child, holds 3 s, commits; session B runs D-236's single statement and waits. Result: `single_stmt=false`, then `next_stmt=true` in B's next statement. Under READ COMMITTED a statement keeps its start snapshot, so the one-statement lock+EXISTS would answer `attached` twice. Fixed by D-244 (lock statement, then a separate `NewsHasAnalysis`; same store method signature).
- **Mutation checks (Task 5.6), each applied to a backed-up file, run, restored (`sqlc generate` re-run for SQL mutations; `sqlc diff` clean afterwards):**
  - M1 `FOR UPDATE` removed → `TestAttachConcurrentFirstDeliveries` **did not fail** in `-race -count=20` (0/20; the goroutines do not overlap tightly enough). As the task allows, the deterministic proof is kept: `TestAttachWaitsForLockAndSeesCommittedAnalysis` fails ("rival attach never blocked on the article lock").
  - M2 analysis check read before the lock wait (what D-236's single statement does) → `TestAttachWaitsForLockAndSeesCommittedAnalysis` fails: `rival = "attached"; want updated`.
  - M3 `had` ignored → `TestAttachStatus` (unit) and `TestAttachWithDatabase` second/redelivery subtests fail (`attached`, want `updated`); parity `webhook-ai-analysis-updated` also depends on it.
  - M4 `MaxAffectedSectors` 3 → 4 → `TestAIAnalysisValidate`, `TestAnalysisMessages` and the httpapi 422 table fail.
  - M5 index dropped from `loc` → `TestAIAnalysisValidation` fails (`affected_stocks:string_type` instead of `affected_stocks/0`).
  - M6 `source` not set on update → `TestAttachOverWorkerRow` fails (the DB CHECK `ck_ai_analyses_model_prompt_version` refuses the row); M6b `model` not cleared → same test fails on `Model`.
  - M7 nil slice passed to the store → `TestAttachEmptyLists` fails with the NOT NULL violation on `affected_sectors`.
- **Real-binary check** (binary built into the session scratchpad, `env -i`, token from `openssl rand -hex 32` in a shell variable only, `SEED_DEMO_DATA=true`, `ask_test` database): ingest → 200 `created`; attach → 200 `attached`; again → 200 `updated`; `GET /news/{id}` shows the analysis with `analysis_at` `2026-12-06T03:00:00.000000Z` (sent as `10:00+07:00`); `news-001` → `updated`; `does-not-exist` → 404 `News item not found`; 4 sectors → 422 `["body","affected_sectors"]` `too_long`; 2 MiB → 413; no token → 401. Token in log: 0; summary in log: 0; log lines: `analysis attached` ×1, `analysis updated` ×2.
- One lint round: `contextcheck` flagged `context.Background()` inside subtests of the new service integration test; helpers now take `ctx`.

### Completion Notes List

- Story context created by create-story (autonomous mode): comprehensive developer guide; decisions D-236…D-243 recorded.
- **Domain:** `FieldError.Index` (+ `field[i]` in `Error()`), `AttachStatus`, `SentimentLiteralMsg`, new `analysis.go` with `MaxAffectedSectors/Stocks`, `TooLongMsg` and `AIAnalysis.Validate` (v1 order, one error per field, element errors with index, literal nil when valid).
- **Store:** `UpsertSeedAnalysis` renamed `UpsertWebhookAnalysis` (same SQL, comment updated); `LockNewsForAnalysis` (`SELECT id … FOR UPDATE`) + `NewsHasAnalysis` queries (D-244); `store/analyses.go` with `LockNewsForAnalysis(ctx, tx, id) (bool, error)` (no row → `ErrNotFound`) and `UpsertWebhookAnalysis` (non-nil lists); the seed shares the upsert helper (D-246).
- **Service:** `NewsStore` gains the two methods; `News.AttachAnalysis` validates, refuses a NUL id as `ErrNotFound` without a DB call (D-240), reads the clock once and runs lock → upsert in one `WithTx`; errors wrapped `service: attach analysis: …`; nothing logged.
- **HTTP:** shared `readWebhookBody`, `unmarshalPayload`, `decodeAwareDatetime(field, raw)` and `mergeValidation` (field + index aware, D-245) extracted from news-ingest with its tests unchanged; `AIAnalysisPayload` (all `json.RawMessage`), `AIAnalysisResponse.Status` typed (DW-33); `decodeAIAnalysis` and `handleAIAnalysis` per AC 4/5/8; `validationItem.Loc []any` with the int index; `Deps.Attach`, route registered, `notImplemented` removed; `main.go` wires `Attach: news`.
- **Tests:** domain table tests; service unit tests (call-order fake); service integration tests (exact row, update keeps `created_at`, unknown id, worker row replaced, `[]` lists, `news_items` untouched, deterministic lock-wait proof, 4-goroutine barrier test); handler unit tests (every AC 4 rule, index as a JSON number, 404/500/499/422-from-service, 413 both ways, read failure, log lines, no summary/token in logs); HTTP+DB read-after-attach/update (DW-21(b)); parity: the five fixtures replay through the real webhook (9 webhook POSTs, within the burst of 10); `fixtureOwners` holds only the three input-only entries; `TestRunProtectsWebhooksWithToken` extended (attached → updated through the real binary).
- **Docs/tracking:** `docs/api.md` v2 section (status bullet, new ai-analysis list; v1 sections untouched); `backend-go/README.md` status paragraph, four log rows, layout; DW-21, DW-32, DW-33 marked resolved; D-244…D-246 logged, D-236 marked 🔁 revised → D-244.
- **Not done here (by design):** engineering journal (orchestrator) and the Epic 3 debugging-guide chapter (Story 3.4). `docker compose down -v` from the Dev Notes was **not** run: the brief forbids removing volumes; the compose DB was left running.
- Story Task 2.2 still shows D-236's single-statement SQL as written by create-story (dev-story may not edit task text); the implemented query is D-244's.

### File List

New:
- `backend-go/internal/domain/analysis.go`
- `backend-go/internal/domain/analysis_test.go`
- `backend-go/internal/store/analyses.go`
- `backend-go/internal/service/news_attach_test.go`
- `backend-go/internal/service/news_attach_integration_test.go`

Modified (on top of the uncommitted Stories 3.1/3.2 where those files were already changed):
- `backend-go/internal/domain/errors.go`, `errors_test.go`, `types.go`, `catalog.go`
- `backend-go/internal/store/queries/analyses.sql`, `backend-go/internal/store/sqlc/analyses.sql.go` (generated), `backend-go/internal/store/seed.go`
- `backend-go/internal/service/news.go`
- `backend-go/internal/httpapi/webhooks.go`, `webhooks_test.go`, `webhooks_integration_test.go`, `dto.go`, `respond.go`, `server.go`, `machine.go`, `machine_test.go`, `contract_test.go`, `contract_integration_test.go`
- `backend-go/cmd/ask/main.go`, `backend-go/cmd/ask/main_integration_test.go`
- `backend-go/README.md`, `docs/api.md`
- `_bmad-output/implementation-artifacts/deferred-work-v2.md`, `_bmad-output/implementation-artifacts/sprint-status-v2.yaml`, `_bmad-output/planning-artifacts/decision-log-v2.md`, this story file

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-06 | Implemented (dev-story, autonomous mode): `POST /webhooks/ai-analysis` live with v1 parity, D-047 limits, index `loc`, row-lock attach (D-244 corrects D-236's query), parity cases replayed; DW-21(b), DW-32, DW-33 closed; status review |
| 2026-12-06 | Code review (autonomous): 3 low patches applied (README 499 row, api.md D-244 reference, ai-analysis guard-order test); DW-68, DW-69 deferred; D-247; status done |
