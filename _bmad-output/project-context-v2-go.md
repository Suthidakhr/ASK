---
project_name: 'ASK (Aware Signals & Knowledge) — v2 Go backend'
user_name: 'Suthidakhrueanak'
date: '2026-12-05'
scope: 'backend-go/ only. frontend/ and the v1 backend/ stay governed by _bmad-output/project-context.md'
sources: ['_bmad-output/planning-artifacts/architecture-v2.md (r3.3)', '_bmad-output/planning-artifacts/decision-log-v2.md', '_bmad-output/project-context.md (v1)']
mode: 'autonomous (orchestrator on owner behalf)'
sections_completed:
  ['technology_stack', 'language_rules', 'framework_rules', 'testing_rules', 'quality_rules', 'workflow_rules', 'anti_patterns']
existing_patterns_found: 0
status: 'complete'
updated: '2026-12-06 — correct course D-404/D-406/D-422: dedupe order, ingest category and domain-home rules (D-421); review triage D-428 (webhook URL+hash only, quota, description-only content, shared normaliser)'
rule_count: 174
open_gaps_listed: 0  # the 11 D-076 gaps were resolved in architecture r3.1 (D-091…D-101)
optimized_for_llm: true
---

# Project Context for AI Agents — backend-go (ASK v2)

_Rules AI agents must follow when writing code in `backend-go/`. There is no Go code yet: every rule comes from `architecture-v2.md` (r3) and the decision log. `[D-0xx]` points to the decision that explains why. If a rule here and the architecture disagree, the architecture wins. Log the conflict in `decision-log-v2.md` and do not choose an answer yourself._

---

## Technology Stack & Versions

- **Go 1.27** (`go 1.27` in `go.mod`), `CGO_ENABLED=0`, a single static binary in a distroless/static non-root image. The Anthropic SDK v2.18.0 needs Go 1.25 (`go 1.25` in its `go.mod`; verified in Story 1.4), so it does not raise our `go` line.
- **Module path:** `github.com/Suthidakhr/ASK/backend-go` (matches the `origin` remote) [D-079]. The module lives in the top-level directory `backend-go/`, next to the untouched v1 `backend/` [D-032].
- **Allowed modules (exact versions):** `github.com/jackc/pgx/v5` v5.13.0, `github.com/pressly/goose/v3` v3.30.2, `github.com/anthropics/anthropic-sdk-go/v2` v2.18.0, `github.com/mmcdole/gofeed` v1.5.0, `github.com/rs/cors` v1.11.1, `golang.org/x/time` v0.16.0, `golang.org/x/net` v0.63.0, `github.com/google/go-cmp` v0.7.0 (tests only).
- **Tools:** sqlc v1.31.1 (`sql_package: pgx/v5`) and golangci-lint v2.15.0 (CI).
- **No other modules.** That means no chi/gin/echo, no GORM/ent, no River, no robfig/cron, no viper/godotenv, no testify/testcontainers, no `golang.org/x/sync/errgroup`. A new dependency needs a decision-log entry first.
- **PostgreSQL 18** on Neon free tier (Singapore). Use `postgres:18` locally and in CI.
- **Stdlib choices:** `net/http.ServeMux` (Go 1.22+ patterns), `log/slog`, `encoding/json`, `embed`, `time/tzdata`, `crypto/subtle`, `testing`, `net/http/httptest`.
- **Unchanged and not yours to edit:** `frontend/` (Next.js 15.1, React 19, Tailwind 3.4) and `backend/` (v1 Python). Both are only sources of the contract.

## Critical Implementation Rules

### Language-Specific Rules (Go idioms, for a Java engineer)

**Errors (return values, not exceptions)**
- Check every `err` right away. Wrap it with context and `%w`: `fmt.Errorf("store: insert news %s: %w", id, err)`. Do not use `%v` for errors you wrap.
- Error strings are lowercase, have no trailing punctuation, and start with the package or operation (`"service: ingest: ..."`).
- Test errors with `errors.Is` (sentinels) or `errors.As` (types). Never compare `err.Error()` strings.
- The sentinels live in `domain`: `ErrNotFound`, `ErrArchived`, `ErrConflict`, plus `domain.ValidationError{Fields}`. `store` converts `pgx.ErrNoRows` into `domain.ErrNotFound`, so `pgx` errors never leave `store`.
- Log an error once, where it is handled (HTTP middleware or the worker loop). Lower layers wrap and return it. They do not log it as well.
- Never return a typed nil pointer as an `error`. A nil `*MyErr` inside an `error` interface is not `== nil`. Return a literal `nil`.
- No `panic` in request or job paths. The recover middleware and the worker wrapper turn panics into 500 or `Retry`. Only `main.go` may exit on startup failure.

**context.Context**
- `ctx context.Context` is the first parameter of every function that does I/O or blocks. Never store a ctx in a struct, and never pass `nil`; use `context.Background()` only in `main` and tests.
- Every outbound HTTP request uses `http.NewRequestWithContext`, and every DB call passes the caller's ctx (lint: `contextcheck`; `noctx` is not in the pinned set [D-101], so reviewers check it).
- Create the job timeout context only after the worker has waited, reserved budget and claimed the job [D-066]. Call `cancel()` with `defer`.
- Check `ctx.Err()` / `<-ctx.Done()` in every loop that can block.

**Goroutines and concurrency**
- Only `main.go`, the HTTP server, the scheduler loop and the lane workers start goroutines. Each one has an owner that waits for it (`sync.WaitGroup`) and exits on root-ctx cancellation.
- Never start fire-and-forget goroutines in HTTP handlers or services. Asynchronous work is always a job row.
- Protect shared in-memory state (budget spend and reservations, scheduler `last_slot`, lane notifier) with a `sync.Mutex`. Every test runs under `-race`.
- Lane notify is a broadcast: under a mutex, close the current `chan struct{}` and replace it. Never send on a channel to notify. Never hold a mutex while doing I/O.
- Timers: use one `time.Timer` per lane with `Reset`/`Stop`. Go ≥ 1.23 timer semantics mean no drain-before-Reset idiom is needed. Do not use `time.After` inside a loop. Stop tickers with `defer t.Stop()`.
- Since Go 1.22, each loop iteration gets its own loop variable, so do not add `x := x` copies.

**Resources**
- `defer` the cleanup right after the acquire succeeds: `defer resp.Body.Close()`, `defer rows.Close()` (hand-written pgx in `store` only), `defer tx.Rollback(ctx)` inside `WithTx`. Do not use `defer` inside a long loop; extract a function instead.
- Every `http.Client` has an explicit `Timeout`. Never use `http.DefaultClient` or `http.Get`. Limits: sources 20 s plus a 5 MiB body cap (`io.LimitReader`); Claude 60 s per call.
- Read inbound bodies through `http.MaxBytesReader` (1 MiB).

**State and DI**
- No package-level variables for dependencies (pool, logger, clients, config). Package-level vars are allowed only for constants, `//go:embed` files and compiled regexps.
- Wire everything by hand with constructor injection in `cmd/ask/main.go`, through `NewX(...)` constructors. No DI container and no `init()` that does work.
- Define interfaces in the **consumer** package, with 1–3 methods. For example, `jobs` declares the small budget interface its analysis lane needs and does not import `service` (this avoids an import cycle, because `service` imports `jobs` for `Enqueue`).
- Never call `time.Now()` in business code. Inject `clock.Clock`, and compute `now` once per request or job.
- Call `os.Getenv` only in `internal/config`. Everything else receives typed `config.Config` fields.

**Time**
- Load `Asia/Bangkok` once in `clock` (the package imports `time/tzdata`). Never use `time.Local` or the server's time zone.
- All storage is `timestamptz`, and all API output is UTC. Convert to Bangkok only to compute schedule slots, `brief_date` and "today/yesterday".
- `timestamptz` keeps microseconds. Truncate with `t.Truncate(time.Microsecond)` before comparing a Go time with a round-tripped DB value.
- Scan `date` columns into `domain.Date` from year/month/day directly. Never apply a time-zone conversion to a date.

### Framework-Specific Rules

**HTTP contract (frozen v1 contract, the #1 source of silent bugs) [D-046, D-034, D-061, D-062]**
- Every route the frontend uses must stay structurally identical to v1: same paths, keys, JSON types, `null` vs `[]`, status codes and `detail` strings. The source of truth is `docs/api.md` plus `backend/app/models/schemas.py` plus `frontend/src/types/index.ts`.
- DTOs live only in `internal/httpapi/dto.go`, one per v1 Pydantic model. They use the same field names in the same order, and each field is tagged `json:"snake_name"`. The JSON name equals the Pydantic field name and the DB column name.
- **Never use `omitempty`** anywhere in DTOs. **Never alias or rename** a contract field (no camelCase).
- Nullable values are pointers that encode as `null`: `ai_analysis`, `last_updated`, `top_article_id`, `StockImpact.Reason` (`*string`).
- Lists are never nil: wrap every slice with `nonNil(xs)` before encoding, so empty lists encode as `[]`. Under `encoding/json`, a nil slice encodes as `null`, which breaks the frontend.
- Timestamps are `domain.Timestamp`. It is always UTC with the layout `2006-01-02T15:04:05.000000Z` (6 fractional digits, `Z`), and a unit test asserts the exact string. Never put a raw `time.Time` in a DTO.
- `brief_date` is `domain.Date`, which encodes as `"YYYY-MM-DD"`. It is never a `time.Time`.
- Unions are typed strings with constants plus `Valid()`: `domain.Sentiment` (`bullish|bearish|neutral`), `domain.Direction` (`positive|negative|neutral`), `domain.Category` (exactly five Thai strings: `ดอกเบี้ยโลก`, `พลังงาน`, `หุ้นไทย`, `เทคโนโลยี`, `ตลาดโลก`) [D-035]. Validate on every inbound path (HTTP, Claude output, source parse). Never send an unknown value to the frontend.
- Numbers are `float64`. Reject NaN/±Inf on input (`math.IsNaN`, `math.IsInf`); `encoding/json` fails on them at encode time. Never encode a decimal type as a JSON string.
- `source` and `source_url` are non-pointer strings, never empty. `source_url` stays non-null even though TS types it `string | null`.
- `stock_impacts` is `[]StockImpact` and `featured` is a `bool`. Production articles have `[]` and `false`. Only the dev seed and the `news-ingest` webhook (`featured`) set other values.
- Write responses only through `writeJSON(w, r, status, v)`, `writeError(w, r, status, detail)` and `writeValidationError(w, r, locQuery|locBody, ve)` in `respond.go` (`r` lets an encode failure be logged, D-167). Never call `json.NewEncoder(w)` or `w.Write` in handlers.
- Error bodies are `{"detail":"<msg>"}` for 401/404/410/429/business-422. Request-validation 422 uses the FastAPI list shape `{"detail":[{"loc":[...],"msg":"...","type":"..."}]}`, with `loc` = `["query",param]` or `["body",field]`. The 500 body is exactly `{"detail":"Internal Server Error"}`; the details go only to the log, with `request_id`.
- Copy `detail` strings verbatim: `"News not found"`, `"News item not found"` (webhook), `"No daily brief available"`, `"Theme not found"`, `"Theme archived"`, `"No market snapshot available"`, `"Unauthorized"`, `"Too Many Requests"`.
- Error mapping: `ErrNotFound`→404, `ErrArchived`→410, `ValidationError`→422, bad token→401, rate limit→429 plus a `Retry-After` header, everything else→500.
- Never return 5xx because the pipeline is behind or AI is disabled. A pending analysis is `ai_analysis: null` [NFR-R02].
- Return the true event times (`published_at`, `analysis_at`, `last_updated`, `generated_at`, `snapshot_at`, `updated_at`), never "now". The frontend computes staleness from them. The only exception is the legacy `/market/overview` `last_updated` (current Bangkok `HH:MM`, v1 behaviour), and the legacy `/market/overview`, `/ticker`, `/indices` fixtures are served **only when `SEED_DEMO_DATA=true`**; otherwise they return 404 `{"detail":"No market overview available"}` / `"No ticker data available"` / `"No index data available"` [D-112 ⏳ OWNER default].

**Routing (`net/http.ServeMux`) [D-008]**
- Register method plus pattern: `GET /news/{$}`, `GET /news/categories`, `GET /news/{id}`, `GET /daily-brief/{$}`, `GET /trends/{$}`, `GET /trends/{id}`, `GET /market/...`, `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis`, `POST /internal/tick`, `GET /internal/stats`, `GET /health`, `GET /ready`, `GET /{$}`.
- Register explicit **307** redirect handlers for `/news`, `/daily-brief` and `/trends` (FastAPI parity). Do not rely on ServeMux's built-in redirect (that one is 301).
- Do **not** implement `POST /webhooks/daily-brief`, `/themes`, `/market-snapshot` or `/sector-performance`; they must 404 [D-047]. New routes may go only under `/internal/`.
- `GET /` returns `{"service":"ASK API","version":"2.0.0","status":"ok"}`. `GET /health` returns exactly `{"status":"healthy"}` and **never touches the DB** [D-068]. `GET /ready` runs `SELECT 1` with a 3 s timeout and returns `{"status":"ready","ai":"enabled"|"disabled"}` or 503 `{"status":"unavailable"}`.
- `GET /news/`: `category` must be one of the 5 values and `limit` must be an integer from 1 to 50 (default 20). Anything else returns 422 with `loc` `["query","category"]` or `["query","limit"]`. The feed covers `published_at >= now − NEWS_RETENTION_DAYS`, newest first. `last_updated` is the first item's `published_at`, or `null`.
- `GET /trends/{id}`: an unknown id is 404, a superseded or archived theme is **410**, and constituents are ordered newest first. The `GET /trends/` active set: `superseded_at IS NULL AND last_article_at > now − 48h`, ordered by `last_article_at DESC`.
- `GET /daily-brief/`: return today's brief (Bangkok date), else yesterday's with `is_fallback: true`, else 404.
- Machine routes: the webhooks require `Authorization: Bearer <WEBHOOK_TOKEN>` and `/internal/*` requires `INTERNAL_TOKEN`. Compare tokens with `crypto/subtle.ConstantTimeCompare`. **If the token env var is unset, do not register the routes** (they 404). Apply a per-IP limit (`x/time/rate`, 1 req/s, burst 10) to these routes only [D-047, D-050]. Client IP: the header named by `TRUSTED_PROXY_HEADER` (`Fly-Client-IP` on Fly; `X-Forwarded-For` on Render, right-most entry); unset/missing/unparseable → host of `RemoteAddr` [D-094]. Public GETs have no app-level rate limit.
- Server timeouts: `ReadHeaderTimeout 5s`, `ReadTimeout 15s`, `WriteTimeout 30s`, `IdleTimeout 60s`. Only `POST /internal/tick` (synchronous) extends its own deadline with `http.ResponseController.SetWriteDeadline(now + TICK_MAX_SECONDS + 15s)` [D-091]. Unknown path → 404 `{"detail":"Not Found"}` (catch-all `/` handler; root is `GET /{$}`); wrong method → 405 `{"detail":"Method Not Allowed"}` (mux wrapper, keep `Allow`); both covered by parity tests [D-095]. `/internal/tick` and `/internal/stats` bodies use exactly the field names pinned in the architecture (*Pinned machine response bodies*) [D-098]. CORS comes from `rs/cors`, with origins from `ALLOWED_ORIGINS`, credentials allowed, and all methods and headers allowed.
- Middleware order: request id → logging → recover → CORS → (machine routes) rate limit + bearer auth → max body. Take `X-Request-ID` from the request (after validation) or generate one, echo it in the response, and store it on jobs that the request enqueues.

**Inbound JSON (webhooks)**
- Decode into structs whose required fields are pointers, so a missing field is different from a zero value. Ignore unknown fields (do **not** call `DisallowUnknownFields`; Pydantic ignores them too).
- Collect **all** field errors into one 422 list. Do not stop at the first error.
- `news-ingest`: `headline`, `source` and `content` must be non-empty; `source_url` must match `^https?://`; `published_at` must be timezone-aware; `category` must be in the union; `summary` defaults to `""`; `featured` defaults to `false`. Respond `{"event_id":...,"status":"created"|"duplicate"}`. A `created` article enqueues `analyze_article` **only if AI is enabled**.
- `ai-analysis`: an unknown `news_id` is 404 `"News item not found"`. More than 3 `affected_sectors`, more than 5 `affected_stocks`, or a sentiment outside the union is 422 (a deliberate change from v1, D-047). Store the analysis with `source='webhook'` and `model`/`prompt_version` = NULL, keeping the **caller's** `analysis_at` (v1 parity) [D-096]. Respond `{"status":"attached"|"updated"}`.

**Layering and package boundaries [D-036, D-056]**
- Dependencies point one way: `httpapi` / `pipeline` → `service` → `store` (sqlc) → Postgres. In addition, `pipeline` → `ai` and `ingest`; `scheduler` → `jobs`; everything may import `domain`. `httpapi` never imports `store`.
- Only `ai` imports the Anthropic SDK, only `ingest` imports gofeed, only `store` imports pgx/pgtype/sqlc/goose, and only `domain/normalize.go` imports `x/net/html`. Do not let `pgtype.*` or sqlc row types leave `store`; map them to `domain` types.
- `service` holds every rule shared by HTTP and jobs: dedupe order, upserts, the brief fallback, archive/supersede, Bangkok dates and the budget. `POST /webhooks/news-ingest` and `pipeline/ingest.go` both call `service.News.Ingest`.
- `scheduler` and `jobs` know nothing about news. Each `pipeline` file handles one job kind, and each `httpapi` file handles one resource.
- Domain content has exactly one home: sources in `config/sources.json`; category keyword rules in `config/category_rules.json`; categories, sectors, unions and tickers in `internal/domain/catalog.go`; prompts and schemas in `internal/domain/prompts/`; the market provider in `internal/market` [D-036]. Do not hard-code these anywhere else.

**Data access (pgx + sqlc + goose) [D-009, D-010, D-048]**
- Write SQL only in `internal/store/queries/*.sql` (`-- name: X :one|:many|:exec|:execrows`). Generated code lives in `internal/store/sqlc/`: never edit it by hand, run `make generate`, and commit it (CI runs `sqlc diff`).
- Migrations go in `internal/store/migrations/NNNNN_<verb>_<object>.sql` with goose `-- +goose Up` and `-- +goose Down`, embedded with `embed.FS`. Never edit a migration that has already been applied; add a new one.
- Name constraints `idx_<table>_<cols>`, `uq_<table>_<cols>` and `ck_<table>_<rule>`. Tables are plural snake_case. The PK is `id` unless the natural key is the contract (`brief_date`, `theme_id`, `news_id`).
- The DB enforces the invariants as well: `NOT NULL` attribution, `CHECK` for unions, `^https?://` and cardinalities, `UNIQUE` for idempotency, and FK `ON DELETE CASCADE` exactly as in the schema table [D-044]. A Go `Validate()` check does not replace a constraint.
- `DATABASE_URL` (Neon pooled) is used for the app `pgxpool` with `MaxConns=4`, `MinConns=0`, `MaxConnIdleTime=1m`, a 10 s connect timeout and `DefaultQueryExecMode = pgx.QueryExecModeExec` (no server-side statement cache through the pooler; change only with a measured reason) [D-100]. `DATABASE_URL_DIRECT` (unpooled) is used **only** for goose under its advisory lock.
- Only `service` opens transactions, through `store.WithTx(ctx, func(tx store.Tx) error)`. `tx.AfterCommit(fn)` hooks run only after a successful COMMIT and are dropped on rollback.
- Make every write idempotent, using `ON CONFLICT` on the business key or an upsert [D-014]. Duplicate enqueue is a no-op through `UNIQUE(kind, idempotency_key)`.
- Ingest dedupe order [D-062, D-414]: (1) same `source_url` → `duplicate` with the existing row's id; (2) same normalised `content_hash` → `duplicate` with that row's id; (3) **RSS path only** (`ingest_news` call option): headline near-duplicate from another outlet within ± `NEAR_DUP_WINDOW_HOURS` (similarity ≥ `NEAR_DUP_THRESHOLD`, number/no-number/length guards) → `duplicate` with the matched row's id, `matched_by=headline` (Story 5.6, D-412/D-413/D-428); (4) insert → `created`. The webhook uses steps 1, 2, 4 only — never match a webhook article by headline (it would let the analysis webhook overwrite another article). A duplicate writes nothing and enqueues nothing.
- `content_hash` = SHA-256 (hex, 64 chars) of normalised content: HTML stripped, entities decoded, whitespace collapsed, lowercased (`domain/normalize.go`) [D-049].
- News ids are UUID strings. Dev-seed rows keep their `news-001`-style ids.

**Job queue [D-066, D-072, D-037]**
- Create jobs only with `jobs.Enqueue(ctx, tx, jobs.Spec{Kind, Key, Payload, RunAt, MaxAttempts})`, inside the caller's transaction. `Enqueue` registers `tx.AfterCommit(lane.Notify)`. Never notify before COMMIT.
- The lane comes from the kind: `analyze_article` uses the `analysis` lane (`ANALYSIS_CONCURRENCY` workers, default 2). `ingest_news`, `daily_brief`, `cluster_themes` and `housekeeping` use the `default` lane (1 worker).
- Idempotency key formats are fixed: `slot:<RFC3339 UTC slot>` (ingest), `news:<id>:prompt:<PROMPT_VERSION>` (analysis), `date:<YYYY-MM-DD Bangkok>` (brief, themes, housekeeping).
- Payloads are small, versioned and carry ids only (`{"v":1,"news_id":"..."}`), defined in `internal/jobs/payloads.go`. Handlers re-read state from the DB. Retry state lives in the payload (`retry_with_more_tokens`), never in memory.
- Max attempts: ingest 3, analyze 5, brief 5, themes 5, housekeeping 3. Timeouts: analysis 90 s, ingest 5 min, brief and themes 3 min, housekeeping 2 min. `JOB_LEASE` = 10 min.
- Worker loop: wait (notify | lane timer | shutdown) → *(analysis lane)* `AIBudget.Reserve` → claim → run → settle → claim again until nothing is due. If no job is claimed, release the reservation, read `min(run_at)` of the lane's queued jobs **from the DB**, arm the timer, and wait.
- Claim with `UPDATE jobs SET status='running', locked_at=now(), locked_by=$w WHERE id=(SELECT id ... WHERE status='queued' AND lane=$1 AND run_at<=now() ORDER BY <lane order> FOR UPDATE SKIP LOCKED LIMIT 1) RETURNING *`. Lane order: analysis = `sort_at DESC`, default = `run_at ASC`.
- Handler signature: `func(ctx context.Context, job jobs.Job) jobs.Result`. Use the result table exactly as written. `Done(outcome)` leaves attempts unchanged and sets status `succeeded`. `Retry(err)` adds 1 attempt and sets `run_at` = now + full-jitter backoff (base 30 s, cap 30 min). `RetryWith(err, patch)` adds 1 attempt and merges the patch into the payload. `Defer(until, outcome)` leaves attempts unchanged and adds 1 to `deferrals`. `Permanent(err)` adds 1 attempt and sets status `dead`.
- **Never increment `attempts` at claim time.** Waiting, budget deferral and overload deferral never consume an attempt. When attempts reach `max_attempts` the job is `dead`; every deferral increments `deferrals` first, and if the new value is `>= JOB_MAX_DEFERRALS` (50) the job becomes `dead` with outcome `deferral_limit` instead of being rescheduled — the 50th deferral kills it; the lane-wide budget deferral applies the same rule inside its single statement [D-106].
- Every deferral sets a concrete future `run_at`. Never defer by a short fixed interval just to check again, because that wakes Neon.
- Budget deferral is lane-wide and done in one statement: every due queued analysis job moves to the next Bangkok midnight plus `random()*10 min`, with `deferrals+1` and outcome `deferred_budget`. After that, workers arm the timer from the DB and make no DB calls until then.
- Boot sequence: reset **every** `running` job to `queued` regardless of lease age (single instance; the previous process is gone) [D-092], then the AI backfill (if enabled), then notify both lanes. `/internal/tick` also notifies both lanes.
- Outcomes, job kinds, lanes and schedule names are snake_case strings, spelled the same in the DB, logs and config: `analysed`, `ingested`, `partial`, `purged`, `skipped_no_input`, `stale`, `already_analysed`, `interrupted`, `deferred_overloaded`, `deferred_budget`, `deferral_limit`, `invalid_output`, `refused`, `truncated`.
- Graceful shutdown on SIGTERM: stop the scheduler, stop claiming, wait up to 20 s, cancel what is still running, then close the pool. A job cancelled by shutdown (not by its own timeout) is re-queued with `run_at = now()`, attempts **not** consumed, outcome `interrupted`, written with a fresh 5 s context [D-093].

**Scheduler [D-012]**
- Use the typed schedules `IntervalInWindow`, `Every` and `DailyAt`, evaluated in Asia/Bangkok. No cron strings and no cron library.
- Run the due-check every minute **in memory** against `last_slot`, which is loaded from `schedule_runs` at boot. Only a due slot touches the DB: one transaction inserts the job and updates `schedule_runs`.
- On catch-up, enqueue only the most recent missed slot per schedule. Overlapping FR-N01 slots share a key and collapse into one job.
- Defaults: ingest every 30 min from 09:00 to 18:30 Mon–Fri and every 2 h otherwise; `daily_brief` at `DAILY_BRIEF_AT` (07:00); `cluster_themes` at `THEMES_AT` (07:00), independent of the brief; `housekeeping` at 03:30.
- While AI is disabled, `daily_brief` and `cluster_themes` slots pass **in memory only**: no job and no `schedule_runs` write (no DB wake) [D-064, D-109].

**Pipeline rules**
- Ingest [D-043, D-057, D-065, D-406, D-417, D-424]: each source has either a fixed `category` or per-article mode (`default_category` + `category_map`; feed tag → `config/category_rules.json` keywords → default, from Story 5.7); every result is one of the five categories, decided at ingest, never by Claude (D-419). All matching text goes through the one `domain.NormalizeText` (keywords/keys at boot, text at runtime). Each source also has a rolling 24 h quota (`max_per_day` / `MAX_NEW_PER_SOURCE_PER_DAY`) [D-428]. Content = the feed description only, never `content:encoded`; `max_content_chars` truncates rune-safely [D-427, D-428]. Skip items with `published_at < now − NEWS_RETENTION_DAYS`, items more than 15 min in the future, and items without a parseable date. Take at most `MAX_NEW_PER_SOURCE_PER_RUN` (10) and at most `MAX_NEW_PER_RUN` (default `floor(ANALYSIS_CONCURRENCY×240/30)` = 16) per run, newest first. A failed source logs a WARN and is skipped; the other sources continue, and the next slot is the retry for it. The job returns `Done(ingested)` if all sources succeeded, `Done(partial)` if some failed, and `Retry` only if **every** source failed or on a DB error [D-107].
- Each new article is inserted, and `analyze_article` enqueued only if AI is enabled, in **one** transaction; that same transaction sets `news_items.analysis_tracked = true`. The boot backfill never sets it. Only tracked articles enter the "% analysed within 5 min" metric, defined exactly in the architecture's pinned stats body [D-108].
- Analyze: `Done(already_analysed)` if an analysis exists with `source='webhook'` or the same `prompt_version`. `Done(stale)` if the article is gone or outside the retention window. The server sets `analysis_at`.
- Brief and themes: `brief_date` is the Bangkok date of the **slot**, not of the run. A slot date before yesterday (Bangkok) → `Done(stale)` with no Claude call. The brief input is analysed articles with `published_at ∈ [slot−24h, slot)`; no input → `Done(skipped_no_input)`. The themes input is analysed articles within 48 h before the slot.
- Themes [D-039]: drop ids that are not in the input (WARN), drop groups with fewer than 2 members, and keep at most 8. The **server** computes `article_count`, `last_article_at` and `created_at`. A successful run sets `superseded_at` on the previous active set in the same transaction; a run with zero valid groups supersedes nothing.
- Housekeeping is one transaction, in this order: themes superseded or archived more than 7 days ago, `news_items` older than 30 days, jobs finished more than 14 days ago, `ai_calls` older than 90 days. `NEWS_RETENTION_DAYS` only limits what the feed returns.

**Claude (anthropic-sdk-go v2) [D-040, D-067, D-069–D-072]**
- Only `pipeline` handlers call `ai.Client`, and only along this path: `AIBudget.Reserve` (done by the analysis-lane worker before claiming, or by the brief/themes handler itself) → `ai.Client` → `AIBudget.Settle`. `Settle` writes `ai_calls` and **always** runs, including on error (`defer`).
- `internal/ai` is pure: (prompt name, input) → typed result + usage + stop reason/outcome. It has no budget, no DB and no logging of prompts.
- Set SDK retries to **0**. Only the job queue retries. Never add retry loops in clients or handlers.
- Do not hard-code a model id and do not use a default. Read `CLAUDE_MODEL`. AI is enabled only when `CLAUDE_MODEL`, `CLAUDE_DAILY_BUDGET_USD` and `ANTHROPIC_API_KEY` are all set **and** `config/claude_prices.json` has an entry for the model. Otherwise AI is disabled: log one WARN at boot, create no AI jobs, and keep the process running.
- Always send `CLAUDE_EFFORT` (default `medium`) explicitly. Pin `max_tokens`: analysis 4000, brief 8000, themes 8000; use 2× those values when the payload has `retry_with_more_tokens: true`.
- Structured output: **Path A** — JSON-schema output via `MessageNewParams.OutputConfig.Format` (`anthropic.JSONOutputFormatParam{Schema: …}`), effort in `OutputConfig.Effort` [D-071, D-136; live confirmation ⏳ OWNER]. Path B (strict tool) is **not** built and there is no `no_tool_call` outcome. Never send `tools`/`tool_choice` for structured output, and never force `tool_choice`. Every schema `object` needs `additionalProperties: false`. The executable reference is `internal/ai/spike_test.go` (tag `spike`).
- Client construction [D-138]: `option.WithoutEnvironmentDefaults()` + `option.WithAPIKey(cfg key)` + `option.WithMaxRetries(0)` + an `http.Client` with `Timeout` 60 s, so no shell variable can redirect or re-authenticate calls. The SDK sends the key as `Authorization: Bearer …`. Select the JSON text block by `Type == "text"` (a thinking block can come first).
- Outcome mapping: `refusal` → `Permanent(refused)`. `max_tokens` → `RetryWith{retry_with_more_tokens:true}`, or `Permanent(truncated)` if the flag is already set. 429/529/`overloaded_error` → `Defer(now+Retry-After)` (default 60 s, max 15 min). Network errors, timeouts and other 5xx → `Retry`. Other 4xx → `Permanent`.
- The N2 rule: drop invalid or extra sectors (more than 3) and tickers (more than 5, or not matching uppercase letters/digits/dots up to 10 chars), with a WARN. Treat the result as `Permanent(invalid_output)` **only** if the summary is empty or whitespace, or the sentiment is outside the union. Brief and themes follow the same principle: fewer than 3 `key_developments` is invalid, and extra items beyond 5 are dropped.
- Prompts are files in `internal/domain/prompts/*.md` plus `*.schema.json`, embedded. Each prompt has its own hand-set version in `prompts/versions.json` (`{name: {version, sha256}}`, hash over the `.md` + `.schema.json`); bump the version and update the hash on any edit — `prompts_test.go` recomputes the hash so a silent edit fails CI. `prompt_version` is stored on every worker-written analysis, brief and theme row; the analysis idempotency key uses the analysis prompt's version [D-097]. Prompts are never editable at runtime. Store `model` alongside it.
- Trim input longer than `CLAUDE_MAX_INPUT_CHARS` (12000) at the last paragraph boundary, or else the last sentence boundary, and record `input_truncated` and `input_original_chars`.
- Budget [D-067, D-070]: the guards are the USD daily budget (Bangkok day), `ANALYSIS_BUDGET_SHARE` (0.8, analysis only) and structural concurrency, and nothing else. Reservation = `(system_prompt_chars + input_chars) × in_price + max_tokens × out_price`, which assumes 1 char ≈ 1 token. Hold reservations in memory, and replace each one with the actual `usage` cost (thinking counted as output, cache reads at the cache price). Retries and failed calls that reached Claude count toward the spend.
- Never log `ANTHROPIC_API_KEY`, prompts, article bodies or the whole `Config`.

**Config and logging [D-028, D-051]**
- Parse env vars once in `config.Load()` into a typed `config.Config`. A missing required infrastructure var stops the process with a clear message. Missing AI vars disable AI and do not fail the process. Secrets are redacted when logged (implement `slog.LogValuer` on `Config`). Document every var in `backend-go/.env.example`, with no real values.
- Env var names are SCREAMING_SNAKE with an area prefix (`CLAUDE_`, `JOB_`, `ANALYSIS_`, `TICK_`). `CLAUDE_DAILY_CALL_LIMIT` and `CLAUDE_RPM` do **not** exist.
- Use `log/slog` with the JSON handler on stdout and the level from `LOG_LEVEL`. Get the logger from ctx with `logx.From(ctx)`, which carries the request/job attributes. Do not use `log.Printf` or `fmt.Println`.
- Use exactly these standard keys: `request_id`, `job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `schedule`, `news_id`, `source`, `method`, `path`, `status`, `duration_ms`, `err`, `model`, `input_tokens`, `output_tokens`, `cost_usd` — plus `stack` (panic lines, D-127) the boot-only `port`, `log_level`, `addr` (D-130), the migration-only `migration`, `state`, `applied`, `pending`, `db_version` (D-156), and the machine-route-only `client_ip` (D-218), all as `logx.Key*` constants. Every pipeline line carries `news_id` when there is one.
- Levels: DEBUG for internals; INFO for one line per request and per job start/finish; WARN for retryable failures, deferrals, source failures and AI disabled (once); ERROR for dead jobs, 5xx and startup failure.

### Testing Rules

- Use the stdlib `testing` package, `net/http/httptest` and `go-cmp` (`if diff := cmp.Diff(want, got); diff != ""`). No testify and no mocking framework [D-029].
- Write table-driven tests with `t.Run(tc.name, ...)` for every function that has branches (unions, schedules, backoff, the result table, the N2 rule, dedupe order, Bangkok date edges).
- Put test files next to the code (`foo_test.go`). Integration tests use `//go:build integration` plus `TEST_DATABASE_URL`, run against a real Postgres 18, and each test truncates the tables it uses before it runs; **no `t.Parallel()`** in integration tests. Unit tests stay parallel-safe [D-099]. **Never mock the DB.**
- Use a fake Claude: an `httptest.Server` or a custom transport behind `ai.Client`. Tests never make paid calls. The only real call is the manual D-071 spike, which uses a test key.
- Fix time with `clock.Fixed`. Contract tests use `2026-06-22T03:00:00Z`, the same instant the v1 fixtures were recorded at.
- Run unit tests with `go test -race ./...` and integration tests with `go test -race -tags integration -p 1 ./...` (one package at a time) [D-099]. Do not use fixed `time.Sleep` to wait for async work; wait for an observable condition with a deadline.
- **Parity tests** (`internal/httpapi/contract_test.go`, fixtures in `backend-go/testdata/contract/`, recorded only by `scripts/record_v1_fixtures.sh` [D-073]) compare structure: identical key sets, identical JSON types (`null` vs `[]` fails), timestamps as instants, seed ids exactly, generated ids by UUIDv4 format, list order, status plus `detail` exactly, and 422 on `loc` only. Every change to a frontend route adds or updates a parity test. Fixtures are re-recorded only with `make fixtures` (never edited by hand); `testdata/contract/README.md` lists the 49 cases, their order and observed v1 quirks — read it before writing a parity test (e.g. `/market/overview` `last_updated` is compared by `HH:MM` format only, D-142).
- Required queue/store integration tests: an enqueue inside a tx runs after commit and not after rollback; a retry with a future `run_at` is picked up by the DB-armed timer; boot recovers a stale `running` job; a budget deferral makes no DB calls before midnight (counting fake store); the housekeeping purge with themes and analyses present succeeds and leaves active themes intact; a duplicate delivery to each webhook and job is a no-op.
- `domain.Timestamp` has a test that asserts the exact output string for a known instant.
- Use fixtures with the real structure and explicit timestamps. Never use magic-value financial mock data (carried over from v1).
- For financial and pipeline features, write the failure-mode test (null analysis, empty list, 404/410, AI disabled, budget exhausted) before the happy-path test.
- Do not test library internals (ServeMux routing, pgx, goose, the SDK). Do test our use of them (status codes, 307s, constraint violations).

### Code Quality & Style Rules

- Code must pass `gofmt`, `go vet` and golangci-lint v2 using the `.golangci.yml` pinned in the architecture: govet, staticcheck, errcheck, ineffassign, unused, gosec, revive (rule `exported` **disabled** — no forced doc comments), errorlint, contextcheck, bodyclose, sqlclosecheck [D-101]. Every struct that gets marshalled needs explicit json tags.
- Package names are short, lowercase and singular, named for what they provide (`store`, `jobs`, `scheduler`, `ai`, `httpapi`, `domain`, `ingest`, `market`, `service`, `pipeline`, `config`, `logx`, `clock`). Never `util`, `common`, `helpers` or `models`.
- Identifiers use MixedCaps with acronyms in caps (`NewsID`, `sourceURL`, `HTTPClient`). Sentinels are `ErrX`, error types `XError`, constructors `NewX`. File names are snake_case.
- Do not stutter: write `jobs.Spec`, not `jobs.JobSpec`; `store.Tx`, not `store.StoreTx`.
- Accept interfaces and return concrete structs. Do not add an interface until a second implementation or a test fake needs it.
- Comments: none by default. Write one only for a non-obvious *why* (a hidden constraint, a workaround, contract parity, Neon cost). Never explain *what* the code does (carried over from v1).
- Keep embedded assets under the package that owns them (`domain/prompts/`, `store/migrations/`, `httpapi/legacy/`). Deployable domain config goes in `backend-go/config/` (`sources.json`, `claude_prices.json`).
- The `main.go` wiring order is: config → logger → migrate (direct URL) → pool (pooled URL) → services → HTTP + scheduler + lanes → signal handling. `main.go` contains no business logic.

### Development Workflow Rules

- **Never `git commit`, `git push` or delete branches.** The owner reviews and commits. Messages use conventional commits (`feat|fix|refactor|test|docs|chore: ...`, with an optional `(story-x.y)` scope). Branches are named `feat/`, `fix/` or `chore/`.
- Change order for a backend feature: migration → `queries/*.sql` → `make generate` → `store` mapping → `service` → `pipeline`/`httpapi` → DTO plus parity test → `docs/api.md` (v2 section only).
- **Frontend routes are frozen.** A change to their paths, keys, types, status codes or `detail` strings is a contract change. It needs an owner decision and coordinated edits to `frontend/src/types/index.ts`, `frontend/src/lib/api.ts` and `docs/api.md`, so agents never make it on their own.
- Local dev: `docker compose up -d db` → `make run`. Dev settings: `MIGRATE_ON_START=true`, `SEED_DEMO_DATA=true`, AI off (no `CLAUDE_MODEL`), port `:8000`. Set `SCHEDULER_ENABLED=false` to drive work manually through `/internal/tick`.
- Makefile targets: `run`, `test`, `test-integration`, `lint`, `generate`, `migrate`, `fixtures`, `docker`. The build embeds the version with `-ldflags "-X main.version=$(git describe)"`.
- The demo seed runs only with `SEED_DEMO_DATA=true`. Production starts empty and shows honest unavailable states [D-025].
- Secrets (`DATABASE_URL`, `DATABASE_URL_DIRECT`, `ANTHROPIC_API_KEY`, `WEBHOOK_TOKEN`, `INTERNAL_TOKEN`) come only from env vars and never from code, fixtures or logs. `.env` is local only and git-ignored. Creating secrets is an owner task.
- The last story of every epic updates `docs/debugging-guide-go.md` with: new code paths, their log lines, common failures and how to diagnose each, and ready-to-run job SQL [D-031].
- Any pattern change (or a deviation found in review) gets a `decision-log-v2.md` row, or an entry in `deferred-work.md`.
- Owner gates block specific epics. Do not work around them: real ingestion waits for the source list (OQ-1); AI output waits for `CLAUDE_MODEL` plus the budget; deployment waits for host billing terms. Ship the code paths with safe defaults (empty `sources.json`, AI disabled).

### Critical Don't-Miss Rules

**Neon free-tier (100 CU-h/month) — idle polling is a bug**
- Never write `for { time.Sleep(...); claim() }` or any periodic DB query. While nothing is due, workers are blocked waiting for notify/timer/shutdown and make **zero** DB calls.
- Do not use LISTEN/NOTIFY, do not run a background pool ping, and do not let `/health` hit the DB. Keep `MinConns=0`.
- Re-derive the lane timer from `min(run_at)` in the DB every time a worker finds no due job. Never keep the next-run time only in memory.

**Cost (the owner pays for Claude)**
- Dedupe before calling: never call Claude for an article that already has an analysis with the same `prompt_version` or `source='webhook'`. The only accepted duplicate call is a repeat after a crash (at-least-once delivery).
- Every call that reaches Claude is written to `ai_calls`, including failures and retries.
- While AI is disabled, create no AI jobs, run no periodic re-check, and return no error to readers.

**Anti-patterns (each one has broken a design review)**
- `json:"items,omitempty"`, or a nil slice in a DTO: the key disappears or becomes `null`, and the frontend breaks.
- `brief_date` as a `time.Time`, or a non-UTC timestamp or variable fraction digits in output.
- A package-level `*pgxpool.Pool`, logger or client. Calling `time.Now()` in store, service or pipeline code.
- Notifying a lane before COMMIT. Enqueuing outside the article's transaction. Incrementing `attempts` at claim time.
- Deferring by a short fixed interval to check again. Keeping retry state in memory.
- Calling the Anthropic SDK outside `internal/ai`, or calling `ai.Client` without Reserve and Settle. Retry loops in handlers or clients. SDK retries left on.
- Logging `ANTHROPIC_API_KEY`, tokens, `Config`, prompts or article bodies.
- SQL strings outside `internal/store/queries`, or editing `internal/store/sqlc/`.
- Inventing tickers, sectors, categories or sources. They come only from `catalog.go` and `config/` (OQ-1 and OQ-2 are pending with the owner).

**Compliance and data integrity (carried over from v1)**
- Source attribution (`source`, `source_url`) is non-null at every layer: parser → domain struct → SQL `NOT NULL` → DTO.
- Never fabricate data to fill an empty state. Absent data is 404 or `null`, and an empty list is `[]`, exactly as the contract says. Mock data never reaches production.
- When market data is written (dev seed, or a future provider), `direction` must not contradict the sign of `change_pct` (green = positive, red = negative is enforced at the data layer).
- The AI disclaimer and the staleness UI are owned by the frontend and always shown. v2 adds no field that affects them.

**Architecture gaps — all resolved (D-076 → architecture r3.1)**
- `/internal/tick` vs `WriteTimeout` 30 s → resolved → D-091: tick stays synchronous and calls `SetWriteDeadline(now + TICK_MAX_SECONDS + 15s)`; other routes keep 30 s.
- Lease recovery with a 10-min age → resolved → D-092: at boot reset every `running` job; the lease is only a safety value.
- Shutdown-cancelled job → resolved → D-093: re-queue `run_at = now()`, no attempt, outcome `interrupted`.
- Client IP behind a proxy → resolved → D-094: `TRUSTED_PROXY_HEADER` (Fly `Fly-Client-IP`; Render right-most `X-Forwarded-For`); unset → `RemoteAddr`.
- JSON 404/405 → resolved → D-095: `{"detail":"Not Found"}` / `{"detail":"Method Not Allowed"}` via catch-all handler + mux wrapper; in parity tests.
- Webhook `analysis_at` → resolved → D-096: keep the caller's value; server time only on the worker path.
- `PROMPT_VERSION` derivation → resolved → D-097: per-prompt hand-set version + recorded hash in `versions.json`, test-enforced.
- Stats/tick field names → resolved → D-098: pinned in the architecture endpoint section.
- Integration-test DB sharing → resolved → D-099: tag `integration`, `-p 1`, per-test truncation, no `t.Parallel()`.
- pgx statement cache via Neon pooler → resolved → D-100: `QueryExecModeExec` on the pooled URL; goose (direct URL) unaffected.
- `.golangci.yml` / revive `exported` → resolved → D-101: pinned linter set, `exported` disabled.

---

## v1 Rules: What Carries Over to backend-go

**Restated above for Go:** snake_case JSON with no aliasing; `T | null` meaning a nullable field is always present as `null`, never omitted; `null` vs `[]` semantics; sentiment, direction and category unions; finite numbers (`_finite` parity); timezone-aware datetimes stored and emitted in UTC; non-null source attribution; idempotent writers; prompts as version-controlled code; secrets only in env; no *what* comments; conventional commits and branch names; a real test DB with no DB mocks; fixtures with real structure and explicit timestamps; failure-mode test first for financial data; never mislead with empty or fabricated data.

**Python-specific — does NOT apply to backend-go:** `X | None` / `list[X]` typing syntax; `async def` endpoints; `httpx.AsyncClient` lifespan; `asyncio` rules; FastAPI routers, `response_model` and `dependency_overrides`; every Pydantic v2 rule (`field_validator`, `ConfigDict`, `model_dump`, `from_attributes`, `AwareDatetime`, `Decimal`→float); pytest, `asyncio_mode`, `ASGITransport` and the `tests/` mirror layout; `python-dotenv`; `asyncpg` pool sizing; Alembic; `uvicorn` run commands; Swagger `/docs` (no v2 equivalent); the "do not test the DB until PostgreSQL is added" rule (superseded: always use a real DB); the "CORS = localhost:3000 in `main.py`" rule (v2 uses `ALLOWED_ORIGINS`); the n8n webhook-UUID and "every n8n workflow needs a POST endpoint" rules (n8n is retired, and only 2 webhooks remain).

**Still in force, but frontend-only (v1 file governs them):** all TypeScript, Next.js, React, Tailwind and Vitest rules, the AI disclaimer, staleness and colour rules in components, and the rule that the n8n chat widget stays disabled (`NEXT_PUBLIC_N8N_CHAT_URL` empty, D-026).

---

## Usage Guidelines

**For AI Agents:**
- Read this file before writing any code in `backend-go/`. For anything in `frontend/`, read `_bmad-output/project-context.md` instead.
- Follow every rule exactly as written. When in doubt, choose the more restrictive option, and check `decision-log-v2.md` for the reason (rows marked 🔁 are superseded; follow the pointer).
- Start with **Critical Don't-Miss Rules** and the **HTTP contract** rules.
- If you find a new pattern or a conflict, add a decision-log row. Do not edit this file silently.

**For Humans:**
- Keep this file lean: keep only rules whose absence would make an agent write wrong code.
- Update it when the architecture changes, when an owner gate is decided, or after the D-071 structured-output spike.
- New architecture gaps found later go in a decision-log row and in the gaps list above until resolved.

Last Updated: 2026-12-05
