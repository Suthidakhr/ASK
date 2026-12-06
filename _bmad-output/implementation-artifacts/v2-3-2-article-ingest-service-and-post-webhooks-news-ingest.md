---
baseline_commit: 9f91b5756344c023fef2c23abe18fb92be8019f6
---

# Story 3.2: Article ingest service and `POST /webhooks/news-ingest`

Status: done

<!-- ASK v2 story. Sprint key: v2-3-2-article-ingest-service-and-post-webhooks-news-ingest (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want to push an article manually and have duplicates recognised by URL or by normalised content,
so that backfills are safe to retry and the feed never shows the same story twice from markup differences.

**Implements:** D-014, D-049, D-062, D-061, D-047 · **Requirements:** FR-N02, FR-N03, FR-N04 (partial), NFR-R01, NFR-D01 · **Epic:** 3 (no owner gate to build and test — D-113; real `WEBHOOK_TOKEN` values stay ⏳ D-047, Epic 8) · **Decisions made while creating this story:** D-223…D-229 · **Closes deferred items:** DW-6 (413), DW-35 (seed hash), DW-39 (stock_impacts on write) · **Narrows:** DW-32 (one-element `["body"]` loc)

## Acceptance Criteria

1. **Normaliser.** `internal/domain/normalize.go` exposes `NormalizeContent(s string) string` and `ContentHash(s string) string`. HTML is stripped with `golang.org/x/net/html` (v0.63.0, tokenizer), entities decoded, every tag boundary counts as whitespace, `<script>`/`<style>` text dropped, whitespace collapsed (`strings.Fields`, which also splits on U+00A0 NBSP), text lowercased (`strings.ToLower`); `ContentHash` returns the lowercase hex SHA-256 (64 chars) of the normalised text (D-049, D-225). Table tests prove `<p>Hello&nbsp;World</p>` and `hello   world` hash equally, different words hash differently, and the other D-225 rules hold. `domain/normalize.go` is the **only** importer of `x/net/html`.
2. **Ingest service.** `service.News.Ingest(ctx, domain.NewArticle) (domain.IngestResult, error)` validates the article (`NewArticle.Validate`), then inside **one** `store.WithTx`: looks up `source_url` first, then `content_hash`, returning `duplicate` with the matching row's id on the first match; otherwise inserts with a new UUIDv4 id (stdlib `uuid.NewV4()`) and returns `created` (D-062, D-226). Two concurrent ingests of the same article result in **one** row, one `created` and one `duplicate` — the insert is `ON CONFLICT DO NOTHING` and a lost race re-reads the winner's id (integration tests: a deterministic interleaving and a concurrent `-race` run).
3. **Webhook happy path.** With `WEBHOOK_TOKEN` set and a valid bearer token, `POST /webhooks/news-ingest` with a v1 `NewsIngestPayload` answers **200** `{"event_id":"<id>","status":"created"|"duplicate"}`; `summary` defaults to `""`, `featured` to `false`; `stock_impacts` is stored as `[]` (any `stock_impacts`, `id`, `ai_analysis` or other unknown field in the body is ignored). The stored `content` is the caller's text **verbatim** (only the hash is normalised).
4. **Webhook validation.** Missing, `null`, non-string or empty `headline`, `source`, `content`; `source_url` not starting with `http://` / `https://`; `published_at` missing, not RFC 3339, or timezone-naive; `category` outside the five Thai values; `summary` not a string; `featured` not a JSON boolean → **422** in FastAPI list shape with `loc` `["body", <field>]`, **all** invalid fields in one list, in v1 field order (`headline, source, source_url, published_at, category, content, summary, featured`). Two v2-only 422s (D-224): `content` with no text after normalisation, and a NUL character (`\u0000`) in any text field. A body that is not valid JSON or not a JSON object → 422 with `loc` `["body"]` (D-223). Unknown fields are ignored.
5. **Body limit (DW-6).** A body over 1 MiB → **413** `{"detail":"Request Entity Too Large"}` with `Connection: close`; a declared `Content-Length` over 1 MiB is refused before reading (D-227). The guard (rate limit → bearer) still runs first, so unauthenticated bodies are never read.
6. **Idempotent retry (NFR-R01).** The same payload delivered twice → exactly one `news_items` row; the second response is `duplicate` with the **same** `event_id` (integration test through the HTTP handler on the real database).
7. **AI disabled (before Epic 6).** A `created` article writes nothing else: no analysis row, `analysis_tracked = false`, no job (the jobs table does not exist yet). The article appears in `GET /news/` and `GET /news/{id}` with `ai_analysis: null` and `stock_impacts: []`.
8. **Parity.** The recorded `webhook-news-ingest-created`, `news-item-pending`, `webhook-news-ingest-duplicate-url`, `webhook-news-ingest-duplicate-content` and `webhook-news-ingest-missing-field` / `-bad-url` cases replay against the seeded database **through the real webhook**, in the v1 recording order, with ids compared by format (created) and then exactly (substituted); they leave `fixtureOwners`. `webhook-news-ingest-duplicate-content` answers `news-001`, which requires the seed to store the **normalised** hash (DW-35).
9. **Logs.** Each successful ingest logs exactly one INFO line from the handler with `news_id` (and the request's `request_id` from the ctx logger): `news ingested` (created), `news ingest duplicate: source_url` or `news ingest duplicate: content_hash` (D-228). No article body, headline or token in any log line. A store failure → ERROR `news ingest failed` + generic 500 (or 499 if the client left, `writeServiceError`).
10. **Docs.** `docs/api.md` "v2 backend (Go)" section: news-ingest is live (ai-analysis still 501 until 3.3); the D-049 behaviour change (normalised hash: markup/case/whitespace-only differences are duplicates); the v2-only 422s and the `["body"]` loc (D-223, D-224); 413 over 1 MiB (D-227); a `created` article will enqueue a paid analysis once AI is enabled (Epic 6, D-047). v1 sections untouched. `backend-go/README.md` status, log-line table and layout updated.
11. **Scope.** No `/webhooks/ai-analysis` handler (Story 3.3), no job enqueue / `analysis_tracked` / AI-enabled switch (Story 6.5), no RSS (Epic 5), no Epic 3 debugging-guide chapter (Story 3.4). No change under `backend/` or `frontend/`. No real token anywhere.

## Tasks / Subtasks

- [x] **Task 1 — dependency and normaliser (AC 1)**
  - [x] 1.1 `go get golang.org/x/net@v0.63.0` (verified on proxy.golang.org: exists, `go 1.26.0` in its go.mod, so our `go 1.27` line is unchanged); `go mod tidy`; go.sum today has only an indirect v0.62.0 line. It becomes a direct dependency.
  - [x] 1.2 `internal/domain/normalize.go`: `NormalizeContent` (tokenizer loop: `TextToken` → `string(z.Text())` (already entity-decoded) unless inside `script`/`style`; `StartTagToken`/`EndTagToken`/`SelfClosingTagToken` → write a space and track script/style depth; `ErrorToken` with `io.EOF` → stop) → `strings.Join(strings.Fields(...), " ")` → `strings.ToLower`. `ContentHash(s) = hex(sha256(NormalizeContent(s)))`.
  - [x] 1.3 `normalize_test.go` (table, `t.Parallel()`): the AC pair; `<p>Hello</p><p>World</p>` = `hello world`; `Fed` vs `fed` equal; `A &amp; B` = `a & b`; `<script>x()</script>Hi` = `hi`; Thai text unchanged; tabs/newlines/NBSP collapse; `""`, `"   "`, `"<p></p>"` → `""`; different words → different hash; hash is 64 lowercase hex chars; a known-vector test (`ContentHash("hello world")` = SHA-256 of `"hello world"` = `b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9`).
- [x] **Task 2 — domain input type (AC 2, 4)**
  - [x] 2.1 `domain.NewArticle` in `types.go`: `Headline, Summary, Source, SourceURL, Content string; Category Category; PublishedAt time.Time; Featured bool` (no id, no stock impacts — they are server-set). RSS (Story 5.1) will produce the same type.
  - [x] 2.2 `func (a NewArticle) Validate() *ValidationError` (nil when valid — return a literal `nil`, never a typed nil inside `error`): non-empty `headline`/`source`/`content` (`string_too_short`); `source_url` prefix `http://`/`https://`, case-sensitive like v1 (`value_error`); `Category.Valid()` (`literal_error`); `PublishedAt` non-zero; `NormalizeContent(content) == ""` → `content` `value_error` (D-224); NUL in any text field → that field `value_error` (D-224). Fields in v1 order. Whitespace-only `headline`/`source` are **accepted** (v1 `min_length=1`, D-223). Table tests.
- [x] **Task 3 — schema and queries (AC 2, 3)**
  - [x] 3.1 Migration `internal/store/migrations/00006_add_news_items_stock_impacts_check.sql`: `ALTER TABLE news_items ADD CONSTRAINT ck_news_items_stock_impacts_array CHECK (jsonb_typeof(stock_impacts) = 'array')`; Down drops it (DW-39, D-229). Update the migration-count assertions (5 → 6) in `internal/store/migrate_integration_test.go` (lines ~158–185) and `cmd/ask/main_integration_test.go` (~270, ~395). The architecture's planned `00006_create_jobs…`/`00007_create_ai_calls` simply become 00007/00008 (goose orders by number; nothing is applied anywhere yet beyond 00005).
  - [x] 3.2 `queries/news.sql`: `-- name: NewsIDBySourceURL :one` `SELECT id FROM news_items WHERE source_url = $1`; `-- name: NewsIDByContentHash :one` `SELECT id FROM news_items WHERE content_hash = $1`; `-- name: InsertNews :one` `INSERT INTO news_items (id, headline, summary, source, source_url, content, content_hash, category, published_at, featured, created_at) VALUES (…) ON CONFLICT DO NOTHING RETURNING id` (no conflict target → covers the PK, `uq_news_items_source_url` and `uq_news_items_content_hash`; `stock_impacts` and `analysis_tracked` take their column defaults `[]` / `false`). Run `make generate`; commit the generated code; `sqlc diff` clean.
  - [x] 3.3 `store/news.go`: `NewsIDBySourceURL(ctx, tx Tx, url) (string, error)`, `NewsIDByContentHash(ctx, tx Tx, hash) (string, error)` (both: `pgx.ErrNoRows` → wrap `domain.ErrNotFound`), `InsertNews(ctx, tx Tx, id string, a domain.NewArticle, hash string, createdAt time.Time) (inserted bool, err error)` (`pgx.ErrNoRows` from `RETURNING` = conflict → `false, nil`). All three run on `s.q.WithTx(tx.conn())` — the pattern of `InsertThemeForTest`. No pgx type leaves `store`.
  - [x] 3.4 `store/seed.go`: `seedContentHash` → `domain.ContentHash` (delete the raw-hash helper and its `crypto/sha256`/`encoding/hex` imports if unused) (DW-35). The seed upserts every boot, so existing dev databases are corrected on the next start.
- [x] **Task 4 — service (AC 2, 7)** in `service/news.go`
  - [x] 4.1 Extend the consumer interface `NewsStore` with `WithTx(ctx, func(store.Tx) error) error` and the three store methods above (`service` → `store` is an allowed direction; the `store.Tx` type is sealed, so no pgx leaks). Existing unit-test fake `fakeNewsStore` gets the new methods (or embeds `NewsStore` and only the read tests use it).
  - [x] 4.2 In **`domain/types.go`** (not `service`: `httpapi` imports only `domain` and `logx` today and must not need `service`): `type IngestStatus string` with `IngestCreated = "created"`, `IngestDuplicate = "duplicate"`; `type IngestResult struct { ID string; Status IngestStatus; MatchedBy string }` where `MatchedBy` is `"source_url"`, `"content_hash"` or `""` (created) — needed for the D-228 log line and Story 3.4's "which key matched" (D-226). `Ingest` returns `(domain.IngestResult, error)`.
  - [x] 4.3 `Ingest`: `if ve := in.Validate(); ve != nil { return IngestResult{}, ve }`; `hash := domain.ContentHash(in.Content)`; `now := n.clock.Now()` once; `id := n.newID()` (field set in `NewNews` to `func() string { return uuid.NewV4().String() }`, overridable in same-package tests — no constructor change). Inside `WithTx`: url lookup → hash lookup → `InsertNews` → if not inserted: url lookup, then hash lookup (READ COMMITTED: each statement sees the winner's committed row) → found = `duplicate`; neither found → `fmt.Errorf("service: ingest: insert conflicted but no matching row: %w", domain.ErrConflict)`. Errors wrapped `service: ingest: …%w`; nothing logged here.
  - [x] 4.4 No AI switch, no enqueue, no `analysis_tracked` (Story 6.5 adds them in this same transaction — leave no stub; D-229).
  - [x] 4.5 Unit tests (fake store, table-driven): validation error returned before any store call; dedupe order (URL match wins even when the hash also matches another row → URL row's id); hash match; created path passes id/hash/`createdAt = clock` to `InsertNews`; conflict path re-reads URL then hash; conflict with no row → `ErrConflict`; store errors wrapped (`errors.Is`).
- [x] **Task 5 — HTTP handler (AC 3, 4, 5, 9)** in new `internal/httpapi/webhooks.go`
  - [x] 5.1 Consumer interface `NewsIngester { Ingest(ctx context.Context, a domain.NewArticle) (domain.IngestResult, error) }` in `webhooks.go`; `Deps.Ingest NewsIngester`; `main.go` sets it to the same `*service.News` value as `Deps.News` (D-226).
  - [x] 5.2 Request DTO in `dto.go`: `NewsIngestPayload` with every field `json.RawMessage` (`headline, source, source_url, published_at, category, content, summary, featured`) so decoding never stops at a type error and "missing" (nil) ≠ `null` ≠ value (D-223).
  - [x] 5.3 `handleNewsIngest(ingest NewsIngester)`: `r.ContentLength > maxBodyBytes` → 413 early; `io.ReadAll(r.Body)` (`limitBody` already wraps it) — `var mbe *http.MaxBytesError; errors.As(err, &mbe)` → 413 with `Connection: close`; any other read error → `writeServiceError(w, r, "news ingest read failed", err)` (499 when the client left, else 500; no new status). `json.Unmarshal(body, &p)` (Unmarshal, not Decoder, so trailing data is invalid JSON): syntax error / empty body → 422 `loc ["body"]` type `json_invalid`; `*json.UnmarshalTypeError` at top level (array, string, number) → 422 `loc ["body"]` type `model_attributes_type`. Body `null` decodes to all-nil → every required field `missing`.
  - [x] 5.4 Field decoding in v1 order, collecting **all** `FieldError`s: required strings — nil → `missing`, `null`/non-string → `string_type`; `published_at` — nil → `missing`, non-string → `datetime_type`, parse with `time.Parse(time.RFC3339, s)`; a string that parses as a datetime **without** offset (try layout `2006-01-02T15:04:05` and with fraction) → `timezone_aware`, anything else → `datetime_from_date_parsing`; `category` — non-string → `string_type`… then `literal_error` via `Validate`; `summary` — nil → `""`, `null`/non-string → `string_type`; `featured` — nil → `false`, anything but JSON `true`/`false` → `bool_type` (D-223). Then `Validate()` on the decoded article; **skip** its errors for fields that already failed decoding (no double entry per field); sort by v1 field order. Any error → `writeValidationError(w, r, locBody, ve)`.
  - [x] 5.5 `respond.go`: `FieldError{Field: ""}` → `loc` `["body"]` (one element); query errors unchanged (D-223, DW-32 partly).
  - [x] 5.6 Call `ingest.Ingest(r.Context(), article)`: `*domain.ValidationError` (`errors.As`) → 422 body loc (defensive, same rules); other error → `writeServiceError(w, r, "news ingest failed", err)`; success → the D-228 INFO line with `logx.KeyNewsID`, then `writeJSON(w, r, 200, WebhookIngestResponse{EventID: res.ID, Status: string(res.Status)})` (DTO exists in `dto.go`).
  - [x] 5.7 `server.go`: replace `notImplemented` for `POST /webhooks/news-ingest` with `handleNewsIngest(deps.Ingest)`; `ai-analysis` keeps `notImplemented` until 3.3. Nothing else in the guard/registration changes.
- [x] **Task 6 — tests (AC 2–9)**
  - [x] 6.1 `webhooks_test.go` (unit, fake `NewsIngester`, `t.Parallel()`): failure modes first — table for every AC 4 422 (each alone and several at once: one list, v1 order, no duplicate field), invalid JSON, `[]`, `"x"`, empty body, `null` body, NUL in headline, `<p> </p>` content, naive and date-only `published_at`, `+07:00` accepted, `featured: "true"` → 422, `summary: null` → 422, unknown fields and `stock_impacts` ignored (fake sees `NewArticle` without them), `Headline` (capitalised key) — document the encoding/json case-insensitive match as accepted (D-223); 413 by `Content-Length` and by streamed body (`httptest` with a 1 MiB + 1 body and `ContentLength = -1`), `Connection: close`; service error → 500 + ERROR line; created / duplicate(source_url) / duplicate(content_hash) → 200 bodies and the exact INFO messages with `news_id`; the request body/headline never appears in logs.
  - [x] 6.2 Update `machine_test.go` / `cmd/ask/main_integration_test.go`, which assert **501** on `news-ingest` (lines ~255–270, 398, 434–441, 459–470; main ~315): replace "501" with a helper `guardPassed(code)` (true for any status other than 401/404/429) or send a valid body to a fake ingester; keep `TestWebhookRateLimitConcurrent`'s exact count (10 passed, rest 429). The real-binary test `TestRunProtectsWebhooksWithToken` now posts a valid payload → 200 `created`, again → `duplicate` with the same id, and still finds no token in the output.
  - [x] 6.3 `service/news_integration_test.go` (`//go:build integration`, real Postgres, no `t.Parallel()`, reset + migrate like `seededHandlerAt`): (a) created then same URL → duplicate same id; (b) new URL, same text with different markup/case/whitespace → duplicate by `content_hash` (D-049); (c) URL match wins over a hash match of a different row; (d) **deterministic race**: a wrapper store that, after the real lookups miss and before `InsertNews`, runs a second `Ingest` of the same article to completion on another connection — the first then gets `duplicate` with the winner's id; one row; (e) **concurrent** `-race`: 4 goroutines (pool `MaxConns=4`) released by a barrier ingest the same article → exactly one `created`, the rest `duplicate`, all the same id, `count(*) = 1`; (f) AI disabled: after `created`, `analysis_tracked = false`, no `ai_analyses` row, `stock_impacts = '[]'`, `created_at` = clock instant, stored `content` byte-identical to the input; (g) the new CHECK: an `UPDATE news_items SET stock_impacts = '{}'` (test-only SQL) fails with `ck_news_items_stock_impacts_array`.
  - [x] 6.4 `store` integration: `InsertNews` conflict on each unique key returns `false, nil`; lookups return `ErrNotFound`; seed rows now carry `domain.ContentHash(content)` (DW-35).
  - [x] 6.5 HTTP + DB (`internal/httpapi/webhooks_integration_test.go`, tag `integration`, using `seededHandler`): NFR-R01 — the same payload twice → one row, second `duplicate` with the same `event_id`; after `created`, `GET /news/` lists the article (in `published_at` order among the seed items, pinned UTC format even though the input was `+07:00` — DW-21b) and `GET /news/{id}` shows `ai_analysis: null`, `stock_impacts: []`.
  - [x] 6.6 Parity (`contract_test.go`, `contract_integration_test.go`): `seededHandlerAt` adds `Ingest: news` and `Machine: MachineAuth{WebhookToken: <generated ≥ 32-char test token>}`; the DB replay goes through a small wrapper that sets `Authorization: Bearer <token>` on every request (`replay` stays unchanged). Replace `insertPendingArticle` and the single trailing `pendingCase` with the **ingest block** at the end of `replayedWithDB`, in recording order: `webhook-news-ingest-created` (replay directly, read v2's `event_id` from the body, compare by UUIDv4 format) → `news-item-pending` → `webhook-news-ingest-duplicate-url` → `webhook-news-ingest-duplicate-content` → `webhook-news-ingest-missing-field` → `webhook-news-ingest-bad-url`, each later case with `subst{v1 id → v2 id}` (rule d, exact). Move the five cases out of `fixtureOwners`; keep `news-item-attached` and the `webhook-ai-analysis-*` cases owned by 3.3. Update the "must be last" check to "the ingest block is last" (its article must not be seen by the list cases). Delete `insertPendingArticle` and its raw-SHA-256 import if unused. `TestContractFixtureInventory` must still account for every fixture. ≤ 10 webhook requests in this run (one IP, burst 10).
  - [x] 6.7 Mutation checks (record in Debug Log): hash order swapped (URL after hash) → 6.3(c)/4.5 fail; `ON CONFLICT` removed → 6.3(d)/(e) fail with a unique violation; seed back to raw hash → parity `duplicate-content` fails; tag-as-whitespace removed → normaliser table fails; NBSP not collapsed → AC pair fails; errors not aggregated → multi-error table fails; 413 mapping removed → 413 tests fail.
- [x] **Task 7 — docs and tracking (AC 10)**
  - [x] 7.1 `docs/api.md` v2 section: replace the "Status of the handlers" bullet (news-ingest live; ai-analysis 501 until 3.3) and add a short "`POST /webhooks/news-ingest` in v2" list: normalised-hash dedupe (D-049) with an example; URL compared exactly (no normalisation, v1 parity); a duplicate never updates the stored row (v1 parity); 422 additions (empty-after-HTML content, NUL, `["body"]` loc, `featured` JSON boolean only, `published_at` RFC 3339 only); 413 over 1 MiB; no freshness filter on this path (v1 parity; the RSS job has one, D-043); from Epic 6, when AI is enabled, a `created` article enqueues a paid Claude analysis (D-047).
  - [x] 7.2 `backend-go/README.md`: status line, log-line table (`news ingested`, `news ingest duplicate: source_url|content_hash`, `news ingest failed`), layout (`webhooks.go`, `normalize.go`, migration 00006).
  - [x] 7.3 `deferred-work-v2.md`: mark DW-6, DW-35, DW-39 resolved (one line each, pointing at D-227/D-229); add to DW-32 what 3.2 settled (RFC 3339 only kept; `["body"]` loc added; list-index `loc` still open for 3.3).
  - [x] 7.4 Any further decision the dev makes → new `decision-log-v2.md` rows (continue after D-229). Story record; sprint status → `review`. Engineering-journal entry is left to the orchestrator. The Epic 3 debugging-guide chapter is Story 3.4.

### Review Findings

Code review 2026-12-06 (bmad-code-review, autonomous; Blind Hunter + Edge Case Hunter + Acceptance Auditor). All 11 ACs met. 2 patch, 3 defer, 14 dismissed (D-235).

- [x] [Review][Patch] `WithTx` relied on the server's default isolation; the ingest lost-race re-read requires READ COMMITTED — pinned with `pgx.TxOptions{IsoLevel: pgx.ReadCommitted}` (D-233) [backend-go/internal/store/tx.go:38]
- [x] [Review][Patch] `WebhookIngestResponse.Status` was a plain `string` (DW-33 named 3.2) — typed `domain.IngestStatus` (D-234) [backend-go/internal/httpapi/dto.go:138]
- [x] [Review][Defer] Normaliser equivalence gaps: other raw-text tags, `<script/>`, `<` + letter in plain text [backend-go/internal/domain/normalize.go:15] — deferred, DW-65 (RSS, Epic 5)
- [x] [Review][Defer] Invalid UTF-8 not validated for the RSS path [backend-go/internal/domain/article.go:9] — deferred, DW-66 (Story 5.1)
- [x] [Review][Defer] Handler nits: non-cancel read error → ERROR/500, nil `Deps.Ingest` panics per request, triple tokenisation [backend-go/internal/httpapi/webhooks.go:35] — deferred, DW-67

## Dev Notes

### Current state of the files this story changes (read each before editing)

- **`internal/httpapi/server.go`** — `routes(logger, deps, now)` registers public routes, then `registerMachine` for the webhook group with `notImplemented` handlers for both webhooks (D-216) and an empty `/internal/*` group. `Deps` has `Ready, News, Brief, Themes, Market, LegacyMarket, Machine`. **Change:** add `Deps.Ingest`, swap the news-ingest handler. **Preserve:** no catch-all, method-specific patterns, the four dropped webhooks never registered, the guard order (limit → bearer → handler).
- **`internal/httpapi/machine.go`** — guard, client IP, limiter, `registerMachine`, `notImplemented`. **No change**; `notImplemented` stays for ai-analysis until 3.3.
- **`internal/httpapi/middleware.go`** — global chain: request id → access log → recover → CORS → `limitBody` (wraps `r.Body` in `http.MaxBytesReader` 1 MiB lazily, `maxBodyBytes = 1 << 20`). The handler owns the 413 mapping (DW-6). Because the writer given to `MaxBytesReader` is our `statusWriter`, net/http's own "close after too-large" is not triggered — set `Connection: close` yourself (D-227).
- **`internal/httpapi/respond.go`** — `writeJSON`, `writeError`, `writeServiceError` (499/500 + ERROR line), `writeValidationError(w, r, locQuery|locBody, ve)` with `validationItem{Loc []string, Msg, Type}`. **Change:** empty `Field` → one-element loc.
- **`internal/httpapi/dto.go`** — `WebhookIngestResponse{EventID, Status}` already exists (used by the harness's DTO round-trip test). Add `NewsIngestPayload`.
- **`internal/service/news.go`** — `NewsStore` (ListNews, GetNews), `News{store, clock, retentionDays}`, `NewNews(s, c, retentionDays)`, `List`, `Get`, `Categories`. **Preserve** the read paths and the constructor signature (main and tests call it).
- **`internal/store/news.go`** — read mapping (`newsItemFromRow`, `decodeStockImpacts`, `encodeStockImpacts`, `timestamptz`). **`internal/store/tx.go`** — `WithTx` (READ COMMITTED default, rollback on a detached ctx, hooks after COMMIT) and the sealed `Tx` (`conn()` unexported). Ingest registers **no** hook, so DW-29 (commit ctx, nesting) stays with Epic 4 (Story 4.1, first hook user). Never call `WithTx` inside `WithTx`, and do not use the pool (`s.q`) inside the tx function — use `s.q.WithTx(tx.conn())`, or the pool can deadlock at `MaxConns=4`.
- **`internal/store/seed.go`** — `seedOne` upserts by id with `seedContentHash` (raw SHA-256). **Change:** normalised hash. Dev-only risk: a dev database where a webhook article was created with the same *normalised* text as a seed article before this change would make the seed upsert fail with `uq_news_items_content_hash` at boot; fix with `docker compose down -v` (note it in the Completion Notes; production never seeds, D-183).
- **`internal/store/migrations/00001_create_news_items.sql`** — `UNIQUE(source_url)`, `UNIQUE(content_hash)`, `CHECK (source_url ~ '^https?://')`, category CHECK, `stock_impacts jsonb NOT NULL DEFAULT '[]'`, `created_at DEFAULT now()`, `analysis_tracked DEFAULT false`. Never edit it; add 00006.
- **`internal/httpapi/contract_test.go` / `contract_integration_test.go`** — `replayedWithDB` ends with `sectorsCase, pendingCase`; `insertPendingArticle` inserts the pending article by SQL with a raw hash; `fixtureOwners` maps the five ingest cases to "3.2". `replay` sends no `Authorization` header. See Task 6.6.
- **`cmd/ask/main.go`** — builds `httpapi.Deps` (line ~117). Add `Ingest: news` (reuse the `*service.News` value; build it once into a variable).

### Why the ingest is written this way (Java comparison for the owner)

- `WithTx` ≈ `@Transactional` on a service method; `ON CONFLICT DO NOTHING RETURNING id` ≈ an `INSERT … ON CONFLICT` in a JPA native query that returns no row instead of throwing `DataIntegrityViolationException`. We do not catch the unique-violation error (SQLSTATE 23505) because, in PostgreSQL, any error aborts the whole transaction — the re-read would need a savepoint. `DO NOTHING` keeps the transaction usable, so the "lost the race" path is a plain re-read (D-226).
- READ COMMITTED (the default) is required: the second INSERT waits on the first transaction's uncommitted unique-index entry; after the first commits, the conflict is detected and the next SELECT sees the committed row. Under REPEATABLE READ the re-read would not see it.
- Decoding into `json.RawMessage` fields ≈ reading a Jackson `JsonNode` and validating each field yourself: Go's `encoding/json` stops reporting after the first type mismatch, and FastAPI lists every invalid field at once (D-223).

### Architecture guardrails

- Layering: `httpapi` → `service` → `store`; `httpapi` never imports `store` (and does not need `service`: the result type lives in `domain`). Only `domain/normalize.go` imports `x/net/html`.
- `service.News.Ingest` is the single ingest path: Story 5.3's RSS job will call it too, so validation and dedupe live there or in `domain`, never only in the handler.
- No `time.Now()` in service/store — `clock.Clock` once per call; ids from stdlib `uuid.NewV4()` (D-124 precedent; v1 used `uuid4`).
- Errors: wrap with `%w`, lowercase, `service: ingest: …`; log once in the handler; never a typed nil `*ValidationError` inside an `error`.
- No goroutines in the handler or service; nothing asynchronous (no AI before Epic 6).
- Detail strings verbatim; 413 detail `Request Entity Too Large` (Go `http.StatusText(413)`, same convention as `Not Found`/`Method Not Allowed`, D-095/D-227).
- No new log keys: `news_id` and `request_id` exist (`logx.KeyNewsID`); the match is in the message (D-228).

### v1 behaviour to keep (backend/app/routers/webhooks.py, services/news_store.py, models/schemas.py)

- `NewsIngestPayload`: `headline`, `source`, `content` `min_length=1`; `source_url` must start with `http://` or `https://` (case-sensitive); `published_at: AwareDatetime`; `category: Literal[5 Thai values]`; `summary: str = ""`; `featured: bool = False`; unknown fields ignored.
- `news_store.ingest`: URL first, then content hash, return the existing id with `duplicate`; else `uuid4` id, `ai_analysis: None`, `stock_impacts: []`, `created`. A duplicate never modifies the stored article. The seed articles take part in dedupe (fixture `duplicate-content` → `news-001`).
- Response `{"event_id": str, "status": "created"|"duplicate"}`; 422 is FastAPI's list shape.
- v1 had no body-size limit and hashed raw content: the 413 and the normalised hash are the two intended behaviour changes (D-049, architecture "Request hardening").

### Testing standards

- stdlib `testing` + `httptest` + go-cmp; table-driven; unit tests `t.Parallel()`; integration tests `//go:build integration`, `TEST_DATABASE_URL`, reset per test, no `t.Parallel()`, `make test-integration` (`-p 1`). No DB mocks for the dedupe/race proofs (6.3/6.5); the fake store in 4.5 only checks call order.
- Failure-mode tests first (422s, 413, store error, conflict) — project-context rule.
- No `time.Sleep`; the race test uses a barrier (`sync.WaitGroup` + a start channel) and the deterministic interleaving test uses a store wrapper, not timing.
- Final checks as in Story 3.1: `gofmt -l .` empty; `go vet ./...` (+ `-tags integration`, `-tags spike`); `go test -race -count=1 ./...`; `make test-integration` twice in a row; `sqlc diff`; `golangci-lint run` (+ build tags) → 0 issues; `go mod tidy -diff`, `go mod verify`. Compose DB on port 55432 only; `docker compose down -v` at the end.
- Real-binary check (as 3.1): build into the session scratchpad, `env -i` with a generated token (`openssl rand -hex 32`, never written to a file), `SEED_DEMO_DATA=true`: created → 200; same again → duplicate same id; the `duplicate-content` fixture body → `news-001`; markup variant of a created article → duplicate; a 2 MiB body → 413; `GET /news/` shows the article with `ai_analysis: null`; grep the token and the headline in the log = 0.

### Previous story intelligence (3.1)

- Machine guard and registration are done and reviewed (D-216…D-222); only the handler changes. Tests that relied on the 501 placeholder must be adapted (Task 6.2).
- gosec G101 flags constants named `…Token` with string values — name test token constants without "Token" or generate them at runtime (D-217).
- Review found an integration helper sending `{}` on GETs; keep request helpers explicit about bodies.
- Concurrency tests with `-race` are expected for anything shared (3.1 added `TestWebhookRateLimitConcurrent`).
- DW-58(d)/DW-6 explicitly handed the 413 to this story.

### Git intelligence

- HEAD `9f91b57` (Epic 2 docs); Story 3.1 is done but **uncommitted** in the working tree (`machine.go`, `machine_test.go`, config, server, logx, docs). Build on the working tree; do not revert or commit anything.
- Epic 2 commits established: sqlc queries + store mapping per table, build-tagged test helpers (`testhelpers_integration.go`, D-197), parity cases moved from `fixtureOwners` into `replayedWithDB` with ordering guards (`themesOrder`, `sectorsOrder`).

### Latest technical notes

- `golang.org/x/net` v0.63.0 is the current latest on proxy.golang.org (checked 2026-12-06), `go 1.26.0`, requires `x/text v0.44.0` (already in go.sum). Use `html.NewTokenizer(strings.NewReader(s))`; `z.Text()` returns unescaped text; `z.TagName()` for script/style tracking; the tokenizer treats `<` followed by a letter as a tag start (e.g. `x<y` drops text) — harmless because only the hash uses the normalised text and both copies normalise the same way.
- Go 1.27 stdlib `uuid`: `uuid.NewV4()` (explicit v4; `New()` does not promise a version — D-188 note).
- `time.Parse(time.RFC3339, …)` rejects strings without an offset; to classify "naive" vs "garbage" try `"2006-01-02T15:04:05.999999999"` as a second layout.

### Project Structure Notes

- New: `internal/domain/normalize.go` (+ test), `internal/httpapi/webhooks.go` (+ tests, + `webhooks_integration_test.go`), `internal/service/news_integration_test.go`, `internal/store/migrations/00006_add_news_items_stock_impacts_check.sql`.
- Modified: `domain/types.go`, `httpapi/{server,dto,respond,machine_test,contract_test,contract_integration_test}.go`, `service/{news,news_test}.go`, `store/{news,seed}.go`, `store/queries/news.sql`, `store/sqlc/*` (generated), `store/migrate_integration_test.go`, `cmd/ask/{main,main_integration_test}.go`, `go.mod`/`go.sum`, `docs/api.md`, `backend-go/README.md`, tracking files.
- Variance: architecture source tree numbers the jobs migration 00006; it becomes 00007 (D-229). Project-context says "decode into structs whose required fields are pointers"; this story uses `json.RawMessage` fields (still a struct, still missing ≠ zero) to aggregate type errors (D-223) — logged, not a silent edit of project-context.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 3, Story 3.2 (and 3.3/3.4 for what not to do here)
- `_bmad-output/planning-artifacts/architecture-v2.md` → Schema (`news_items`), Ingestion rules (dedupe order, normalised hash), Format Patterns 7–8 (stock_impacts, inbound JSON), Pattern Examples (`News.Ingest`), Request hardening (1 MiB), Endpoint inventory (news-ingest row)
- `_bmad-output/project-context-v2-go.md` → Inbound JSON (webhooks), Data access (dedupe order, content_hash), HTTP contract, Layering, Testing Rules
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-014, D-043, D-047, D-049, D-062, D-061, D-095, D-124, D-174, D-183, D-188, D-197, D-216…D-222, D-223…D-229
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-6, DW-21(b), DW-29, DW-32, DW-35, DW-39, DW-58(d)
- `backend-go/testdata/contract/README.md` → news ingest cases and their order; "Content-hash dedupe in v1 hashes the raw content…"
- v1: `backend/app/routers/webhooks.py`, `backend/app/services/news_store.py`, `backend/app/models/schemas.py` (`NewsIngestPayload`, `WebhookIngestResponse`)
- Previous story: `v2-3-1-machine-route-protection-bearer-token-per-ip-rate-limit-conditional-registration.md`

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (claude-opus-5-5), bmad-dev-story in autonomous mode (orchestrator brief).

### Debug Log References

- Red phase observed for the normaliser (`undefined: ContentHash`) and `NewArticle.Validate` (`undefined`) before implementing; the existing 501 assertions in `machine_test.go` failed as expected once the handler was wired (422 for the `{}` body), then were replaced by `guardPassed` (Task 6.2).
- Tokenizer probe (scratch test, deleted): `<script/>Hi there` → `hi there`; `<script><script>x</script>y</script>Hi` → `y hi` (script content is one raw-text token, so a flag suffices — D-231); `x<y z` → `x` (known, harmless: both copies normalise the same way); `<!-- c -->Hi` → `hi`.
- `encoding/json` probe (scratch module, deleted): a `json.RawMessage` field is nil when the key is missing and the 4 bytes `null` for an explicit null; top-level `[]`, `"x"`, `5` → `*json.UnmarshalTypeError`; empty body / `{} x` → syntax errors. This is what the 422 mapping relies on.
- **Mutation checks (6.7)** — each applied temporarily, the named tests failed, the file was restored (all files byte-identical afterwards; `sqlc diff` clean):
  - dedupe order swapped (hash before URL) → `TestIngestDedupeOrder/url_match_wins…`, `TestIngestDedupeWithDatabase/{same url…, url match wins…}`, `TestIngestLostRaceReadsTheWinner`.
  - `ON CONFLICT DO NOTHING` removed (in the generated SQL) → `TestIngestLostRaceReadsTheWinner`, `TestIngestConcurrentSameArticle` (unique violation).
  - seed back to the raw SHA-256 → parity `webhook-news-ingest-duplicate-content`, `TestSeedStoresNormalisedHash`.
  - start/end tags no longer whitespace → `TestNormalizeContent/block_tags_are_word_boundaries`, `TestContentHash/markup…`.
  - NBSP not collapsed (ASCII-only split) → `TestNormalizeContent/entity_NBSP_inside_a_tag`, `…/tabs,_newlines_and_a_raw_NBSP_collapse`, `TestContentHash/markup…`.
  - errors not aggregated (first only) → `TestNewsIngestValidation/{several at once, empty object, body null}`.
  - 413 mapping removed → `TestNewsIngestBodyLimit/streamed_body_over_1_MiB`; early Content-Length check removed → `…/declared_Content-Length…`; `Connection: close` removed → both 413 subtests.
  - (extra) null not rejected for strings → `TestNewsIngestValidation/summary_null`; NUL rule removed → five `TestNewArticleValidate/NUL…` cases.
- Real-binary check (scratchpad build, `env -i`, token from `openssl rand -hex 32` held only in a shell variable, `SEED_DEMO_DATA=true`, compose dev DB): created 200 → same payload 200 `duplicate` same id → `duplicate-content` fixture body → `news-001` → markup/case variant → `duplicate` (content_hash) → 2 MiB body → 413 `Request Entity Too Large` → `GET /news/?limit=1` shows the article with `ai_analysis: null`, `stock_impacts: []`, UTC pinned `published_at`. Token, headline and body found 0 times in the log; the four D-228 lines carried `request_id` and `news_id`.

### Completion Notes List

- Story context created by create-story (autonomous mode): comprehensive developer guide; decisions D-223…D-229 recorded.
- **Implemented:** `domain.NormalizeContent`/`ContentHash` (x/net/html v0.63.0 tokenizer, now a direct dependency; only `domain/normalize.go` imports it); `domain.NewArticle`, `IngestStatus`, `IngestResult{ID, Status, MatchedBy}` and `NewArticle.Validate` (v1 rules + D-224, one error per field, v1 order); migration 00006 (`ck_news_items_stock_impacts_array`); sqlc queries `NewsIDBySourceURL`, `NewsIDByContentHash`, `InsertNews … ON CONFLICT DO NOTHING RETURNING id`; store methods on the sealed `Tx`; seed hash normalised (DW-35); `service.News.Ingest` (validate → one `WithTx`: url → hash → insert → re-read url → hash on a lost race → `ErrConflict` if nothing found; clock once, `uuid.NewV4` via overridable `newID`); `POST /webhooks/news-ingest` (`webhooks.go`: 413 early and streamed with `Connection: close`, RawMessage DTO, all-fields 422 in v1 order, `["body"]` loc for non-object/invalid JSON, one D-228 INFO line, `writeServiceError` on failure); `Deps.Ingest` wired in `main.go` to the same `*service.News`.
- **Tests added:** normaliser and Validate tables; service unit tests with a call-order fake (failure modes first); handler unit tests (41 validation cases, decoding, responses/logs, service errors incl. 499, body limit incl. exactly-1-MiB and "unauthenticated body never read"); store ingest integration tests (conflict on each unique key → `false, nil`, tx still usable; seed hash); service integration tests (dedupe, markup variant, URL-over-hash, duplicate never updates, deterministic race via `racingStore`, 4-goroutine `-race` race, AI-disabled row shape + CHECK); HTTP+DB idempotency (NFR-R01) with feed order and pinned UTC; parity ingest block through the real webhook (six cases, recording order, id substituted); real-binary webhook test now 200 created → duplicate same id.
- **Contract:** v1 HTTP contract preserved; differences only those of D-049/D-223/D-224/D-227, documented in `docs/api.md` "v2 backend (Go)". `/webhooks/ai-analysis` still 501 (Story 3.3). No job enqueue, no `analysis_tracked` write, no AI switch (D-229, Story 6.5).
- **Dev-only note (from Dev Notes):** a local dev database in which a webhook article was created with the same *normalised* text as a seed article before this change would make the seed upsert fail at boot with `uq_news_items_content_hash`; fix with `docker compose down -v` (production never seeds, D-183). Recorded under DW-39 as still open (dev only).
- **New decisions:** D-230 (validation placement/precedence, shared category message, `news ingest read failed` line), D-231 (normaliser edge cases), D-232 (test wiring). **New deferred item:** DW-64 (project-context and architecture text lag D-223/D-229). DW-6, DW-35, DW-39 marked resolved; DW-32 narrowed; DW-58(d) resolved.
- **Verification (all green):** `gofmt -l .` empty; `go build ./...`; `go vet ./...` (+ `-tags integration`, `-tags spike`); `golangci-lint run` with `--build-tags integration` and `--build-tags spike` → 0 issues; `sqlc diff` clean; `go mod tidy -diff`, `go mod verify`; `go test -race -count=1 ./...` → 664 tests pass; `make test-integration` (compose `postgres:18` on 55432) twice in a row → 795 tests pass each, 9/9 packages ok.

### File List

- `backend-go/go.mod`, `backend-go/go.sum` (modified: `golang.org/x/net` v0.63.0 direct)
- `backend-go/internal/domain/normalize.go` (new), `backend-go/internal/domain/normalize_test.go` (new)
- `backend-go/internal/domain/article.go` (new), `backend-go/internal/domain/article_test.go` (new)
- `backend-go/internal/domain/types.go` (modified: `NewArticle`, `IngestStatus`, `IngestResult`, `MatchedBy*`)
- `backend-go/internal/domain/catalog.go` (modified: `CategoryLiteralMsg`)
- `backend-go/internal/store/migrations/00006_add_news_items_stock_impacts_check.sql` (new)
- `backend-go/internal/store/queries/news.sql` (modified), `backend-go/internal/store/sqlc/news.sql.go` (regenerated)
- `backend-go/internal/store/news.go` (modified: ingest lookups and insert), `backend-go/internal/store/seed.go` (modified: normalised hash)
- `backend-go/internal/store/ingest_integration_test.go` (new), `backend-go/internal/store/news_integration_test.go` (modified), `backend-go/internal/store/migrate_integration_test.go` (modified: 6 migrations)
- `backend-go/internal/service/news.go` (modified: `NewsStore` ingest methods, `newID`, `Ingest`), `backend-go/internal/service/news_test.go` (modified: fake embeds `NewsStore`)
- `backend-go/internal/service/news_ingest_test.go` (new), `backend-go/internal/service/news_integration_test.go` (new)
- `backend-go/internal/httpapi/webhooks.go` (new), `backend-go/internal/httpapi/webhooks_test.go` (new), `backend-go/internal/httpapi/webhooks_integration_test.go` (new)
- `backend-go/internal/httpapi/server.go` (modified: `Deps.Ingest`, news-ingest handler), `backend-go/internal/httpapi/dto.go` (modified: `NewsIngestPayload`), `backend-go/internal/httpapi/respond.go` (modified: `["body"]` loc), `backend-go/internal/httpapi/news.go` (modified: uses `domain.CategoryLiteralMsg`), `backend-go/internal/httpapi/machine.go` (modified: `notImplemented` comment)
- `backend-go/internal/httpapi/machine_test.go` (modified: `guardPassed`), `backend-go/internal/httpapi/contract_test.go` (modified: ingest block), `backend-go/internal/httpapi/contract_integration_test.go` (modified: token + `withBearer`, ingest block via the webhook, `insertPendingArticle` removed)
- `backend-go/cmd/ask/main.go` (modified: `Ingest: news`), `backend-go/cmd/ask/main_integration_test.go` (modified: 6 migrations, `doBody`, created → duplicate through the real binary)
- `backend-go/README.md` (modified: status, curl example, log table, layout)
- `backend-go/internal/store/tx.go` (modified in code review: READ COMMITTED pinned, D-233)
- `docs/api.md` (modified: v2 section only)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified: D-230…D-232)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified: DW-6/35/39 resolved, DW-32 narrowed, DW-58(d), DW-64 new)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified: status)
- `_bmad-output/implementation-artifacts/v2-3-2-article-ingest-service-and-post-webhooks-news-ingest.md` (this file)

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-06 | Implemented (dev-story, autonomous mode): normaliser, `NewArticle.Validate`, migration 00006, ingest queries/store/service, `POST /webhooks/news-ingest`, seed hash, parity through the real webhook, docs; D-230…D-232, DW-64; status review |
| 2026-12-06 | Code review (autonomous): 2 patches applied (D-233 READ COMMITTED pinned in `WithTx`, D-234 typed webhook status), DW-65…DW-67 deferred, D-235 triage; status done |
