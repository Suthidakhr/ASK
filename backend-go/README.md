# backend-go — ASK v2 API and workers

The Go rewrite of the ASK backend. It will serve the same HTTP contract as the v1 Python backend (`../backend/`, kept unchanged) to the unchanged Next.js frontend, store data in PostgreSQL and run the news pipeline in-process.

The module is being built story by story (see `../_bmad-output/planning-artifacts/epics-v2.md`). Right now it contains typed configuration, an injectable clock, JSON logging, an HTTP server that answers `GET /` and `GET /health` (and the `GET /health/` 307) like v1, the PostgreSQL foundation: a connection pool, transactions with post-commit hooks, embedded goose migrations and `GET /ready`, the v1 contract types (domain types, pinned timestamp format, DTOs) and the structural parity harness that compares v2 answers with recorded v1 responses, and the news endpoints on PostgreSQL — `GET /news/` (feed), `GET /news/{id}` (one article), `GET /news/categories`, and the v1 307 redirects `GET /news` → `/news/`, `GET /news/{id}/` → `/news/{id}` (tables `news_items`, `ai_analyses`; v1's five demo articles with `SEED_DEMO_DATA=true`), and the daily brief `GET /daily-brief/` — today's brief by the Bangkok calendar date, else yesterday's with `is_fallback: true`, else 404 — with its `GET /daily-brief` 307 (table `daily_briefs`; v1's demo brief with `SEED_DEMO_DATA=true`; no brief is generated yet — that is Epic 7), and the trends endpoints `GET /trends/` (active themes: not superseded, newest article less than 48 h old, newest first) and `GET /trends/{id}` (the theme with its articles newest first; 404 unknown, **410** superseded or archived), with the 307s `GET /trends` → `/trends/` and `GET /trends/{id}/` → `/trends/{id}` (tables `themes`, `theme_articles`; no themes exist until the themes job, Epic 7 Story 7.2, so the list is `[]` — the demo seed writes none, as in v1), and the market endpoints: `GET /market/snapshot` (the stored snapshot or 404 `No market snapshot available`; v1's demo snapshot with `SEED_DEMO_DATA=true`) and `GET /market/sectors` (stored sectors in order, `[]` when none — nothing writes them yet), plus v1's static legacy mock data `GET /market/overview`, `/ticker`, `/indices`, served **only with `SEED_DEMO_DATA=true`** and 404 otherwise (D-112) (tables `market_snapshot`, `sector_performance`; no market-data provider exists — `internal/market` is an interface stub until the owner chooses one, D-052). Machine routes are protected (Story 3.1): with `WEBHOOK_TOKEN` set, `POST /webhooks/news-ingest` and `POST /webhooks/ai-analysis` require `Authorization: Bearer <WEBHOOK_TOKEN>` (401 otherwise) and are rate-limited per client IP (1 request/s, burst 10, 429 with `Retry-After`). Without the token they are not registered (404); v1's other four webhooks are never registered (404). `POST /webhooks/news-ingest` stores an article (Story 3.2): v1's payload and response, duplicates found by `source_url` and then by the normalised content hash (markup, case and spacing ignored) and answered with the existing id, every invalid field in one 422, 413 over 1 MiB (differences from v1 in `../docs/api.md`, "v2 backend"). No analysis is queued yet (AI arrives in Epic 6). `POST /webhooks/ai-analysis` attaches or replaces an article's analysis by hand (Story 3.3): v1's payload and response (`attached` / `updated`), 404 `News item not found` for an unknown article, at most 3 sectors and 5 stocks (more is a 422 — a change from v1), list-element errors with their index, 413 over 1 MiB, `analysis_at` kept as sent; the analysis is stored with `source='webhook'`, so the future AI worker never re-analyses that article, and no Claude call is made (details in `../docs/api.md`, "v2 backend").

```bash
docker compose up -d db     # local PostgreSQL 18 on localhost:55432 (dev db "ask", test db "ask_test")
cp .env.example .env        # once
make run                    # migrates, then serves on :8000 (the v1 port)
```

Stop it with Ctrl-C (SIGINT) or SIGTERM, which waits up to 20 s for requests still in progress, then closes the database pool.

```bash
curl -i localhost:8000/health                            # {"status":"healthy"} — never touches the database
curl -i localhost:8000/ready                             # {"status":"ready","ai":"disabled"}, or 503 {"status":"unavailable"}
curl -i -H 'X-Request-ID: my-id-1' localhost:8000/      # the id is echoed and appears in the log line
curl -s localhost:8000/daily-brief/                      # the brief (needs SEED_DEMO_DATA=true until Epic 7), or 404 {"detail":"No daily brief available"}
curl -s localhost:8000/trends/                           # [] until the themes job (Epic 7, Story 7.2) writes themes
curl -s localhost:8000/market/snapshot                   # the demo snapshot (SEED_DEMO_DATA=true), or 404 {"detail":"No market snapshot available"}
curl -s localhost:8000/market/overview                   # v1's legacy demo data with SEED_DEMO_DATA=true, else 404 {"detail":"No market overview available"}
# needs WEBHOOK_TOKEN in .env (a throwaway local value: openssl rand -hex 32); a second identical call answers "duplicate" with the same event_id
curl -s -H "Authorization: Bearer $WEBHOOK_TOKEN" -H 'Content-Type: application/json' localhost:8000/webhooks/news-ingest \
  -d '{"headline":"Test","source":"Me","source_url":"https://example.com/1","published_at":"2026-12-06T09:00:00+07:00","category":"พลังงาน","content":"<p>Some text</p>"}'
```

## Prerequisites

- Go 1.27 (`go version`)
- Docker with Compose (`docker compose version`) for the local PostgreSQL
- golangci-lint v2.15.0 (only for `make lint`)
- sqlc v1.31.1 (only for `make generate`: `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`)

## Commands

| Command | What it does |
|---|---|
| `make run` | Loads `.env` if it exists, then runs `go run ./cmd/ask` (migrate if `MIGRATE_ON_START`, seed the demo articles if `SEED_DEMO_DATA`, then serve) |
| `make test` | Runs every unit test with the race detector: `go test -race ./...` (no database needed) |
| `make test-integration` | Unit **and** integration tests against PostgreSQL: `go test -race -count=1 -tags integration -p 1 ./...` with `TEST_DATABASE_URL` (default: the compose test database `ask_test`). Needs `docker compose up -d db` |
| `make lint` | Runs `golangci-lint run` with the pinned linter set in `.golangci.yml` (to lint the integration tests too, run `golangci-lint run --build-tags integration` directly; `make lint` takes no arguments) |
| `make generate` | Runs `sqlc generate`: `internal/store/queries/*.sql` → `internal/store/sqlc/` (commit the result) |
| `make migrate` | Loads `.env`, then `go run ./cmd/ask migrate up`: applies pending migrations over `DATABASE_URL_DIRECT` and exits |
| `make migrate-status` | Loads `.env`, then `go run ./cmd/ask migrate status`: one `migration` line per embedded migration (`applied`/`pending`) and a `migration status` line with `db_version` and `pending` |
| `make fixtures` | Re-records the v1 contract fixtures in `testdata/contract/` from the unmodified v1 app under a frozen clock (needs `python3.13` and PyPI access; not run in CI). See `testdata/contract/README.md` |

Run one package or one test: `go test ./internal/config -run TestLoadDefaultsAndOverrides -v`. An integration test: `TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_test?sslmode=disable' go test -tags integration ./internal/store -run TestWithTx -v -count=1`.

### Local database

`docker-compose.yml` runs `postgres:18` with host port **55432** (not 5432, so it never collides with a PostgreSQL already installed on the machine). On the first start of its volume it creates two databases: `ask` (dev, used by `.env`) and `ask_test` (integration tests; each test resets the tables it uses, so never point `TEST_DATABASE_URL` at data you want to keep). The user and password `ask`/`ask` are local-only throwaway values.

| Command | Effect |
|---|---|
| `docker compose up -d db` | start (waits for nothing; `docker compose ps` shows `healthy` after a few seconds) |
| `docker compose stop db` | stop, keep the container and data |
| `docker compose down` | remove the container; the data stays in the `ask-pgdata` volume |
| `docker compose down -v` | remove the container **and** the volume (all local data; `ask_test` is re-created on the next start) |
| `docker compose exec db psql -U ask -d ask` | open `psql` on the dev database |

## CI

The `backend-go` job in `../.github/workflows/ci.yml` runs on every pull request and on pushes to `main`, next to the v1 `backend` and `frontend` jobs. In `backend-go/` it checks, in order: `gofmt -l .` (fails and lists any unformatted file), `go mod tidy -diff` and `go mod verify`, `go vet ./...` (also with `-tags integration`), golangci-lint v2.15.0 with `.golangci.yml` and `--build-tags integration`, `sqlc diff` (fails if `internal/store/sqlc/` is stale — run `make generate`), `go test -race -count=1 ./...` (`-count=1` because the restored build cache also holds test results, and a cached pass would hide a flaky test), then `make test-integration` against a `postgres:18` service container on the same port as compose (55432). The job times out after 15 minutes. The Go version comes from `go.mod`. Run the same checks locally (with `docker compose up -d db`) with `test -z "$(gofmt -l .)" && go mod tidy -diff && go mod verify && go vet ./... && go vet -tags integration ./... && golangci-lint run --build-tags integration && sqlc diff && go test -race -count=1 ./... && make test-integration` (`gofmt -l` alone exits 0 even when it lists files).

`.golangci.yml` is pinned by the architecture (D-101). Do not add linters, exclusions or `//nolint` comments without a new row in `../_bmad-output/planning-artifacts/decision-log-v2.md`.

## Configuration

All configuration comes from environment variables, parsed once at startup by `internal/config`. For local development copy the example file: `cp .env.example .env`. `make run` (and `make migrate`) sources `.env` as a shell script, so its values replace the same variables set in your shell, and any line that fails (a syntax error, or an unquoted value with a space) stops `make` before Go starts. An unset or empty variable uses its default; a missing **required** variable or an invalid value stops the process with one log line that names the variable, for example:

```
{"time":"...","level":"ERROR","msg":"service failed","err":"config: PORT: must be an integer from 1 to 65535, got \"abc\""}
```

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8000` | HTTP port (1–65535) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated CORS origins, each exactly `http(s)://host[:port]` (no path, trailing slash, `*` or default port such as `:80`/`:443`) |
| `DATABASE_URL` | **required** | PostgreSQL URL for the app pool (Neon: the *pooled* endpoint). Pool: max 4 connections, min 0, idle 1 min, connect timeout 10 s, no server-side prepared statements |
| `DATABASE_URL_DIRECT` | **required** | PostgreSQL URL used only by migrations (Neon: the *unpooled* endpoint, because the migration lock lives in one session). Locally both URLs are the same |
| `MIGRATE_ON_START` | `true` | `true` or `false`: apply pending migrations before the server starts |
| `NEWS_RETENTION_DAYS` | `7` | Integer 1–3650: `GET /news/` lists articles published in the last N × 24 h |
| `SEED_DEMO_DATA` | `false` | `true` or `false`: at startup, write v1's five demo articles (`news-001`…`news-005`, with analyses) and v1's daily brief (dated by the UTC date of the start, like v1), timestamps relative to the start time; rerunning refreshes them (a brief written by the brief job is never overwritten). Dev only — production starts empty |
| `WEBHOOK_TOKEN` | *(unset)* | Bearer token of `POST /webhooks/*`; at least 32 visible ASCII characters, no spaces. Unset or blank: the webhook routes are not registered (404). Never commit one; generate a throwaway local value with `openssl rand -hex 32` |
| `INTERNAL_TOKEN` | *(unset)* | Bearer token of `/internal/*` (Epic 4), same rules, and it must differ from `WEBHOOK_TOKEN` (boot fails otherwise, D-221). Unset: those routes are not registered |
| `TRUSTED_PROXY_HEADER` | *(unset)* | Header the host's proxy writes the client IP into, used only by the machine-route rate limit: `Fly-Client-IP` on Fly.io, `X-Forwarded-For` on Render (the right-most entry is used). Unset, header missing or not an IP: the TCP peer address. Set it only behind such a proxy |

When the configuration is printed or logged, any variable whose name contains `TOKEN`, `KEY`, `PASSWORD` or `URL` is shown as `[REDACTED]`. Errors about those variables name the variable but never repeat its value (`config: DATABASE_URL: required, not set`, `config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)`, `store: DATABASE_URL_DIRECT: invalid connection string (value not shown)`).

## Logs

Every line is one JSON object on stdout, with `time` in UTC. The level comes from `LOG_LEVEL`, so `warn` hides the INFO lines below. Each request gets a `request_id`: the incoming `X-Request-ID` header if it is 1–64 characters of `A-Z a-z 0-9 . _ -`, otherwise a new UUID. It is sent back in the `X-Request-ID` response header and is on every line logged for that request.

| `msg` | Level | When | Fields |
|---|---|---|---|
| `service configured` | INFO | config loaded | `port`, `log_level` |
| `migrations applied` | INFO | after migrating (boot with `MIGRATE_ON_START=true`, or `ask migrate up`); `applied` = 0 when nothing was pending | `applied`, `db_version` |
| `migrations skipped` | INFO | boot with `MIGRATE_ON_START=false` | — |
| `migration` | INFO | `ask migrate status`, one per embedded migration | `migration` (file name), `state` (`applied`/`pending`) |
| `migration status` | INFO | `ask migrate status`, last line | `db_version`, `pending` |
| `demo data seeded` | INFO | boot with `SEED_DEMO_DATA=true`, after migrations and before listening | — |
| `webhook routes disabled: WEBHOOK_TOKEN not set` | INFO | boot without `WEBHOOK_TOKEN`: `/webhooks/*` answer 404 | — |
| `internal routes disabled: INTERNAL_TOKEN not set` | INFO | boot without `INTERNAL_TOKEN`: `/internal/*` answer 404 | — |
| `http server started` | INFO | listening | `addr` |
| `http request` | INFO | after each request | `request_id`, `method`, `path`, `status`, `duration_ms` |
| `auth rejected: no bearer token` | INFO | a machine route was called without exactly one `Authorization: Bearer <token>` header (missing, other scheme, no `Bearer ` prefix); the client got 401 `{"detail":"Unauthorized"}`. The header value is never logged | `request_id`, `client_ip` |
| `auth rejected: wrong token` | INFO | a machine route was called with a bearer token that is not the configured one; 401. Neither token is logged | `request_id`, `client_ip` |
| `rate limited` | INFO | a client IP went over 1 request/s (burst 10) on the machine routes; the client got 429 `{"detail":"Too Many Requests"}` with `Retry-After` (seconds) | `request_id`, `client_ip` |
| `news ingested` | INFO | `POST /webhooks/news-ingest` stored a new article (200 `created`). The headline and body are never logged | `request_id`, `news_id` |
| `news ingest duplicate: source_url` | INFO | the article's `source_url` is already stored; nothing changed (200 `duplicate` with the stored article's id) | `request_id`, `news_id` (the stored article) |
| `news ingest duplicate: content_hash` | INFO | another stored article has the same normalised content (HTML, case and spacing ignored); nothing changed (200 `duplicate`) | `request_id`, `news_id` (the stored article) |
| `news ingest failed` | ERROR | the ingest could not read or write the database; the client got 500 `{"detail":"Internal Server Error"}` (499 and `request cancelled` if the client had gone) | `request_id`, `err` |
| `news ingest read failed` | ERROR | the request body could not be read (other than being over 1 MiB, which is a 413 and not logged); 500, or 499 if the client had gone | `request_id`, `err` |
| `analysis attached` | INFO | `POST /webhooks/ai-analysis` stored the first analysis of an article (200 `attached`). The summary and payload are never logged | `request_id`, `news_id` |
| `analysis updated` | INFO | `POST /webhooks/ai-analysis` replaced an existing analysis (worker, seed or an earlier webhook) (200 `updated`) | `request_id`, `news_id` |
| `analysis attach failed` | ERROR | the attach could not read or write the database; 500 `{"detail":"Internal Server Error"}` (499 and `request cancelled` if the client had gone). An unknown article (404) and a 422 add no line; the access line has the status | `request_id`, `err` |
| `analysis attach read failed` | ERROR | the request body could not be read (other than being over 1 MiB: 413, not logged); 500, or 499 if the client had gone | `request_id`, `err` |
| `ready check failed` | WARN | `GET /ready` could not run `SELECT 1` within 3 s; the client got 503 `{"status":"unavailable"}` | `request_id`, `err` |
| `request cancelled` | INFO | the client closed the connection before a database-backed answer (`/news/`, `/news/{id}`, `/daily-brief/`, `/trends/`, `/trends/{id}`, `/market/snapshot`, `/market/sectors`, `/ready`, `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis`) was ready; nothing is sent, the access line shows status **499** (not a server error) | `request_id`, `err` |
| `list news failed` | ERROR | `GET /news/` could not read the database; the client got 500 `{"detail":"Internal Server Error"}` | `request_id`, `err` |
| `get news failed` | ERROR | `GET /news/{id}` could not read the database (an unknown id is a 404, not this); the client got 500 | `request_id`, `err` |
| `get daily brief failed` | ERROR | `GET /daily-brief/` could not read the database (no brief for today or yesterday is a 404 `No daily brief available`, not this); the client got 500 | `request_id`, `err` |
| `list themes failed` | ERROR | `GET /trends/` could not read the database; the client got 500 | `request_id`, `err` |
| `get theme failed` | ERROR | `GET /trends/{id}` could not read the database (an unknown id is a 404 `Theme not found`, an archived one a 410 `Theme archived`, not this); the client got 500 | `request_id`, `err` |
| `get market snapshot failed` | ERROR | `GET /market/snapshot` could not read the database, or the stored snapshot failed validation (non-finite number, unknown direction, direction against the sign of `change_pct`); no snapshot is a 404 `No market snapshot available`, not this; the client got 500 | `request_id`, `err` |
| `list sectors failed` | ERROR | `GET /market/sectors` could not read the database or a row failed validation; the client got 500 | `request_id`, `err` |
| `response encode failed` | ERROR | a response value could not be JSON-encoded (e.g. NaN in a float); the client got 500 `{"detail":"Internal Server Error"}` | `request_id`, `err` |
| `panic recovered` | ERROR | a handler panicked; the client got 500 `{"detail":"Internal Server Error"}` (if the response had already started, the connection is aborted instead) | `request_id`, `err`, `stack` |
| `shutting down` | INFO | SIGINT/SIGTERM received (a second signal force-quits) | — |
| `server stopped` | INFO | all requests finished; exit code 0 | — |
| `service failed` | ERROR | bad config or arguments, migration failure, port in use, or requests still running after 20 s; exit code 1 | `err` |

## Layout

```
cmd/ask/main.go        wiring only: args → config → logger → migrate (direct URL) → pool (pooled URL) → demo seed (SEED_DEMO_DATA) → services → HTTP server → signal
                       `ask migrate up|status` runs only the migration step
internal/config/       typed Config, Load(), validation, redaction
internal/clock/        Clock interface (System, Fixed) and clock.Bangkok (embedded tzdata)
internal/logx/         JSON logger, standard log keys, logger-in-context helpers (With, From)
internal/domain/       contract unions and catalogues (catalog.go), Timestamp/Date (pinned wire formats),
                       NewsItem/AIAnalysis/DailyBrief/Theme, MarketSnapshot/SectorPerformance + Validate (market.go),
                       NewArticle/IngestResult (types.go) + NewArticle.Validate (article.go),
                       AttachStatus (types.go) + AIAnalysis.Validate and the 3/5 list limits (analysis.go),
                       normalize.go = NormalizeContent/ContentHash (the only importer of golang.org/x/net/html),
                       sentinel errors, ValidationError
internal/httpapi/      routes, middleware (request id → access log → recover → CORS → body limit; machine routes add
                       per-IP rate limit → bearer auth in machine.go, registered only when their token is set),
                       JSON 404/405, 307 slash redirects, writeJSON/writeError/writeValidationError,
                       v1 contract DTOs (dto.go), server timeouts, graceful shutdown, /ready, /news/* (news.go), /daily-brief/ (brief.go), /trends/* (trends.go),
                       /market/* (market.go; legacy/*.json = v1's embedded legacy mock data, only with SEED_DEMO_DATA),
                       POST /webhooks/news-ingest and POST /webhooks/ai-analysis (webhooks.go: decode, 422 list, 413, one log line per success);
                       contract_test.go = structural parity harness against testdata/contract
                       (contract_integration_test.go replays the data-backed cases against the seeded test DB)
internal/service/      rules shared by HTTP and (later) jobs: news.go = the feed's retention window, get by id, sorted categories,
                       Ingest (validate → in one transaction: url lookup → hash lookup → insert ON CONFLICT DO NOTHING → re-read on a lost race);
                       AttachAnalysis (validate → in one transaction: lock the article → has it an analysis? → upsert as source 'webhook');
                       brief.go = Bangkok "today", yesterday fallback; themes.go = active set and the 48 h / superseded archive rule (410);
                       market.go = stored snapshot and sectors, Bangkok clock for the legacy overview
internal/market/       market-data Provider interface + "none" only — no provider, job or schedule until the owner chooses one (D-052)
internal/store/        the only package that imports pgx/sqlc/goose: pool (Open, Ready, Close),
                       WithTx + AfterCommit hooks, migrate.go (goose + advisory lock),
                       news.go (feed and by-id queries → domain.NewsItem; ingest lookups and insert inside a Tx),
                       analyses.go (attach: article lock + analysis check, webhook upsert — also used by the seed), brief.go (latest brief in a date range → domain.DailyBrief),
                       themes.go (active themes, one theme, its articles → domain.Theme / domain.NewsItem),
                       market.go (snapshot jsonb ↔ domain.MarketSnapshot, validated both ways; sectors),
                       seed.go (v1 demo articles, brief and market snapshot, dev only);
                       testhelpers_integration.go (build tag integration, never in the binary): InsertThemeForTest, InsertSectorsForTest
  migrations/          embedded goose SQL files (NNNNN_<verb>_<object>.sql): news_items, ai_analyses, daily_briefs, themes + theme_articles,
                       market_snapshot + sector_performance, 00006 = CHECK stock_impacts is a JSON array
  queries/             all SQL, one file per area → `make generate`
  sqlc/                GENERATED by sqlc — never edit
docker-compose.yml     local postgres:18 (port 55432); docker/initdb/ creates ask_test
sqlc.yaml              sqlc config (engine postgresql, pgx/v5, output internal/store/sqlc)
```

`internal/` packages cannot be imported from outside this module (the compiler enforces it).

## Debugging

See [`docs/debugging-guide-go.md`](../docs/debugging-guide-go.md): how to run, read the logs with `jq`, use Delve (`dlv debug ./cmd/ask`, `dlv test`), run single tests, read a stack trace, Go-vs-Java gotchas, and one chapter per epic with its log lines and common failures. `.vscode/launch.json` has two VS Code debug configurations: "Run server" (loads `.env`) and "Debug current test".

## Rules for contributors and AI agents

`../_bmad-output/project-context-v2-go.md` holds the coding rules for this module; `../_bmad-output/planning-artifacts/architecture-v2.md` wins if they disagree.
