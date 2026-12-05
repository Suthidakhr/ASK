---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.2: HTTP server skeleton with structured logging, `/` and `/health`

Status: done

<!-- ASK v2 story. Sprint key: v2-1-2-http-server-skeleton-with-structured-logging-and-health (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want the service to answer `GET /` and `GET /health` exactly like v1 with one JSON log line per request,
so that I can run v2 next to v1 and trace any request by its `request_id`.

**Implements:** D-008, D-051, D-068, D-095 · **Requirements:** AR3, AR4, AR19 (partial) · **Epic:** 1 (Go service foundation, no owner gate — D-113) · **Picks up:** DW-1 (`ALLOWED_ORIGINS` validation), D-122 (boot line vs `LOG_LEVEL`)

## Acceptance Criteria

1. **Logger.** Given `internal/logx`, when the service starts, then it logs JSON to stdout via `log/slog` at `LOG_LEVEL`, the logger is injected (no package-level logger), and helpers `logx.With(ctx, attrs…)` / `logx.From(ctx)` carry attributes in `ctx`; the standard key names from the architecture's Logging section are defined as constants in one place.
2. **Request id + access line.** Given a request with no `X-Request-ID` header, when it is served, then a new request id is generated, echoed in the `X-Request-ID` response header, attached to every log line of that request, and one INFO access line is written with `request_id`, `method`, `path`, `status`, `duration_ms`; a valid incoming `X-Request-ID` (≤ 64 chars, `[A-Za-z0-9._-]`) is reused; an invalid one is replaced.
3. **Root and health.** `GET /` → 200 `{"service":"ASK API","version":"2.0.0","status":"ok"}`; `GET /health` → 200 with exactly `{"status":"healthy"}` and performs no I/O.
4. **Router 404/405 (D-095).** An unknown path → 404 `{"detail":"Not Found"}`; a known path with a wrong method → 405 `{"detail":"Method Not Allowed"}` with ServeMux's `Allow` header kept; both `Content-Type: application/json`; the root route is registered as `GET /{$}` so it does not swallow unknown paths. `httptest` tests assert exact bodies, status codes and the `Allow` header (e.g. `POST /health`, `GET /no-such-path`). *(Mechanism: see Dev Notes "404/405 — why no catch-all `/` route" and decision D-123.)*
5. **Recover.** A handler that panics → 500 `{"detail":"Internal Server Error"}`, an ERROR line with `request_id` and the stack, and the server keeps running.
6. **Server hardening + CORS.** `ReadHeaderTimeout` 5 s, `ReadTimeout` 15 s, `WriteTimeout` 30 s, `IdleTimeout` 60 s; POST bodies wrapped in `http.MaxBytesReader` (1 MiB); CORS replicates v1 (origins from `ALLOWED_ORIGINS`, credentials allowed, all methods and headers) via `rs/cors`; responses are written only through `writeJSON(w, status, v)` / `writeError(w, status, detail)` in `internal/httpapi/respond.go`.
7. **Graceful shutdown.** On SIGTERM or SIGINT the process stops accepting connections, waits up to 20 s for in-flight requests, logs a shutdown line and exits 0.
8. **Tests.** `go test -race ./...` — `httptest` tests cover `/`, `/health` (exact body), router 404/405 JSON bodies, request-id generation/propagation/validation, panic recovery, and a CORS preflight from an allowed and a disallowed origin.

## Tasks / Subtasks

- [x] **Task 1 — `internal/logx` (AC: 1)** — red first
  - [x] 1.1 `logx_test.go`: `New(w, level)` writes one JSON object per line with `time` (UTC, `Z`), `level`, `msg`; a DEBUG line is dropped at INFO and kept at DEBUG; `With(ctx, "request_id", "abc")` then `From(ctx).Info(...)` carries `request_id`; `With` on a ctx that already has attrs keeps both; `From(context.Background())` returns a usable non-nil logger (fallback, never panics); `NewContext(ctx, l)` seeds the logger.
  - [x] 1.2 `logx.go`: `New(w io.Writer, level slog.Leveler) *slog.Logger` (JSON handler, `ReplaceAttr` converts the top-level `time` to UTC); `NewContext(ctx, *slog.Logger) context.Context`; `With(ctx, args ...any) context.Context` (= `NewContext(ctx, From(ctx).With(args...))`); `From(ctx) *slog.Logger` (fallback `slog.Default()` — D-127); unexported `ctxKey struct{}`.
  - [x] 1.3 Standard key constants, one block in `logx.go`: `KeyRequestID="request_id"`, `KeyJobID`, `KeyJobKind`, `KeyLane`, `KeyAttempt`, `KeyOutcome`, `KeySchedule`, `KeyNewsID`, `KeySource`, `KeyMethod`, `KeyPath`, `KeyStatus`, `KeyDurationMS="duration_ms"`, `KeyErr="err"`, `KeyModel`, `KeyInputTokens`, `KeyOutputTokens`, `KeyCostUSD="cost_usd"` (the exact 18 from the architecture) plus `KeyStack="stack"` (needed by AC 5, D-127). A test pins the string values.
- [x] **Task 2 — `ALLOWED_ORIGINS` validation, DW-1 (AC: 6)** — red first
  - [x] 2.1 Extend the `config_test.go` invalid-values table: `*`, `https://*.example.com`, `http://localhost:3000/` (trailing slash), `localhost:3000` (no scheme), `ftp://x.com`, `http://`, `http://a.com/path`, `http://a.com?x=1`, `http://user@a.com` → error naming `ALLOWED_ORIGINS`. Valid: `http://localhost:3000`, `https://ask.example.com`, `http://127.0.0.1:8080`, `https://A.example.com` (kept as given).
  - [x] 2.2 `parseOrigins` returns `([]string, error)`; each item is checked with `net/url`: scheme `http` or `https`, non-empty host, no `*`, and nothing else (`Path`, `RawQuery`, `Fragment`, `User`, `Opaque` all empty). Message: `config: ALLOWED_ORIGINS: "<item>" is not an origin (want http(s)://host[:port], no path, no trailing slash, no wildcard)`. Blank items still dropped; empty → default (v1 parity kept for the default). Decision D-125.
- [x] **Task 3 — `internal/httpapi/respond.go` (AC: 3, 4, 5, 6)** — red first
  - [x] 3.1 `respond_test.go`: `writeJSON` sets `Content-Type: application/json`, the status, and a compact body **without trailing newline** (byte-identical to FastAPI); `writeError(w, 404, "Not Found")` → `{"detail":"Not Found"}`; a value that cannot be encoded (e.g. `math.NaN()`) → 500 `{"detail":"Internal Server Error"}`.
  - [x] 3.2 Implement with `json.Marshal` + one `w.Write` (ignore the write error explicitly: `_, _ = w.Write(b)` — the client is gone; nothing to do). `errorBody struct{ Detail string \`json:"detail"\` }`.
- [x] **Task 4 — routes and router (AC: 3, 4)** — red first
  - [x] 4.1 `server_test.go` (table-driven over the full handler from `NewHandler`): `GET /` exact body; `GET /health` exact body; `HEAD /health` 200; `GET /no-such-path` 404 `{"detail":"Not Found"}`; `POST /health` 405 `{"detail":"Method Not Allowed"}` + `Allow: GET, HEAD`; `POST /` 405 + `Allow: GET, HEAD`; `GET /health/extra` 404; all with `Content-Type: application/json`.
  - [x] 4.2 `health.go`: `handleRoot`, `handleHealth` (constant bodies, no I/O, no dependencies). `const apiVersion = "2.0.0"`.
  - [x] 4.3 `server.go`: `routes() *http.ServeMux` registers `GET /{$}` and `GET /health` only; `router` type wraps the mux: `h, pattern := mux.Handler(r)`; `pattern != ""` → `mux.ServeHTTP(w, r)`; `pattern == ""` → run `h` against a tiny header/status capture writer, then `405` → copy `Allow` + `writeError(405, "Method Not Allowed")`, else `writeError(404, "Not Found")`. Decision D-123.
- [x] **Task 5 — middleware (AC: 2, 5, 6)** — red first
  - [x] 5.1 `middleware_test.go`: request id — no header → response `X-Request-ID` is a UUID (`uuid.Parse` ok) and equals the access line's `request_id`; valid header (`abc-123_X.y`, 64-char) reused; invalid (65 chars, `a b`, `a/b`, `ünï`, empty) replaced by a fresh UUID; a log line written by the handler via `logx.From(r.Context())` carries the same `request_id`. Access line: exactly one INFO line `msg="http request"` with `request_id`, `method`, `path`, `status`, `duration_ms` (number) — status recorded for an explicit `WriteHeader` and for an implicit 200 on first `Write`. Recover: a panicking handler → 500 exact body, one ERROR line `msg="panic recovered"` with `request_id`, `err` (panic value) and `stack` (contains `goroutine`), the access line has `status` 500, and a second request through the same handler chain still succeeds. Max body: a POST with 1 MiB + 1 bytes read by the inner handler yields `*http.MaxBytesError` (`errors.As`); exactly 1 MiB reads fine. CORS: preflight `OPTIONS /health` with `Origin: http://localhost:3000`, `Access-Control-Request-Method: GET`, `Access-Control-Request-Headers: X-Custom` → `Access-Control-Allow-Origin` = origin, `Access-Control-Allow-Credentials: true`, `Access-Control-Allow-Methods: GET`, `Access-Control-Allow-Headers` echoes the requested header; same preflight from `http://evil.example` → no `Access-Control-Allow-*` headers; a plain `GET /health` from the allowed origin carries ACAO + credentials.
  - [x] 5.2 `middleware.go`: `requestID(base *slog.Logger) func(http.Handler) http.Handler` (validate with a compiled `^[A-Za-z0-9._-]{1,64}$` regexp, else `uuid.New().String()` — stdlib `uuid`, D-124; set response header before calling next; seed ctx with `logx.NewContext(ctx, base.With(logx.KeyRequestID, id))`); `accessLog` (statusWriter; INFO `http request`; `duration_ms` from `time.Since` as integer ms — infrastructure timing, not business time, so no `clock.Clock`); `recoverPanic` (re-panic `http.ErrAbortHandler`; if nothing written yet → `writeError(500, "Internal Server Error")`; log ERROR with `KeyErr`, `KeyStack` from `debug.Stack()`); `corsMiddleware(origins)` via `cors.New(cors.Options{AllowedOrigins, AllowCredentials: true, AllowedMethods: [DELETE GET HEAD OPTIONS PATCH POST PUT], AllowedHeaders: ["*"]})` (D-126); `limitBody` (`http.MaxBytesReader(w, r.Body, 1<<20)` when `r.Body != nil`).
  - [x] 5.3 `statusWriter` keeps `status`, `wroteHeader` and implements `Unwrap() http.ResponseWriter` so `http.ResponseController` keeps working (needed by D-091 `/internal/tick` later).
  - [x] 5.4 `NewHandler(logger *slog.Logger, allowedOrigins []string) http.Handler` builds the chain in the architecture's order: request id → access log → recover → CORS → max body → router. An unexported `chain(logger, origins, h)` lets tests wrap a panicking/body-reading handler with the real chain.
- [x] **Task 6 — server + graceful shutdown (AC: 6, 7)** — red first
  - [x] 6.1 `server_test.go`: `NewServer(h, logger)` has the four timeouts exactly and a non-nil `ErrorLog`; `Serve(ctx, srv, ln, logger, timeout)` on a `127.0.0.1:0` listener: serves a request; after `cancel()` with a request in flight, the in-flight request completes with 200, `Serve` returns `nil`, and the log has `shutting down` and `server stopped`; with a 50 ms timeout and a handler that blocks past it, `Serve` returns an error wrapping `context.DeadlineExceeded` (`errors.Is`). No fixed sleeps: synchronise with channels.
  - [x] 6.2 `server.go`: `NewServer(h http.Handler, logger *slog.Logger) *http.Server` (timeouts; `ErrorLog: slog.NewLogLogger(logger.Handler(), slog.LevelWarn)` so net/http's own messages are JSON too); `Serve(ctx, srv, ln, logger, shutdownTimeout) error`: `go srv.Serve(ln)` → wait for `ctx.Done()` or a serve error → INFO `shutting down` → `srv.Shutdown(timeoutCtx)` (fresh `context.WithTimeout(context.Background(), shutdownTimeout)` — the root ctx is already cancelled) → on timeout `srv.Close()`, return `fmt.Errorf("httpapi: shutdown: %w", err)` → INFO `server stopped`. Ignore `http.ErrServerClosed`. Exported `const ShutdownTimeout = 20 * time.Second`.
- [x] **Task 7 — `cmd/ask/main.go` wiring (AC: 1, 7)**
  - [x] 7.1 `main`: `ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)`; `defer stop()`; `run(ctx, os.Stdout)`; on error log ERROR `service failed` with `err` and exit 1 (renamed from `startup failed` because shutdown errors now reach it too — D-129; update README); normal return → exit 0.
  - [x] 7.2 `run(ctx, stdout)`: `config.Load()` → `logx.New(stdout, cfg.LogLevel)` → INFO `service configured` (`port`, `log_level` — unchanged, D-122 kept) → `httpapi.NewHandler` → `httpapi.NewServer` → `net.Listen("tcp", net.JoinHostPort("", strconv.Itoa(cfg.Port)))` (wrap error `listen :%d: %w`) → INFO `http server started` with `addr` → `httpapi.Serve(ctx, srv, ln, logger, httpapi.ShutdownTimeout)`.
  - [x] 7.3 `main_test.go`: keep the invalid-config test (`run(context.Background(), …)` with `PORT=abc` → error naming `PORT`, no listener opened); replace the old one-line test with an end-to-end test: pick a free port (listen on `127.0.0.1:0`, close), `t.Setenv("PORT", …)`, start `run` in a goroutine, poll `GET /health` until 200 or a 5 s deadline, check `X-Request-ID` is set, cancel ctx, `run` returns nil within a deadline, the log contains `service configured`, `http server started`, one `http request` line for `/health`, `shutting down`, `server stopped` — every line valid JSON.
- [x] **Task 8 — dependency, docs, decisions (all)**
  - [x] 8.1 `go get github.com/rs/cors@v1.11.1` (pinned; first importer — D-119 rule). No other module (uuid is stdlib in Go 1.27).
  - [x] 8.2 `.env.example` + README: `ALLOWED_ORIGINS` format rule; README "what `make run` does now" (server on `:8000`, Ctrl-C to stop), layout adds `internal/logx/` and `internal/httpapi/`, log line examples (`service configured`, `http server started`, `http request`, `panic recovered`, `shutting down`, `server stopped`, `service failed`).
  - [x] 8.3 `decision-log-v2.md`: D-123 … D-129 (see Dev Notes "Decisions to record"). `deferred-work-v2.md`: mark DW-1 resolved by D-125.
- [x] **Task 9 — Verify**
  - [x] 9.1 `gofmt -l .` empty; `go build ./...`; `go vet ./...`; `go test -race -count=1 ./...`; `golangci-lint run` (built-in defaults — `.golangci.yml` is Story 1.3) `0 issues`; also run the architecture's pinned `.golangci.yml` from the scratchpad only (forward check for 1.3, not committed).
  - [x] 9.2 Manual: `make run`; `curl -i localhost:8000/`, `/health`, `/nope`, `-X POST /health`, `-H 'X-Request-ID: my-id-1'`; preflight with curl; Ctrl-C → `shutting down`, `server stopped`, exit 0; `kill -TERM` same; `ALLOWED_ORIGINS='http://localhost:3000/'` → one ERROR line naming the variable, exit 1; port already in use → `service failed` naming the address, exit 1.
  - [x] 9.3 `git status`: nothing under `backend/` or `frontend/`.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter + Edge Case Hunter + Acceptance Auditor; own re-verification of D-123 on go1.27.4).

- [x] [Review][Decision] Boot-line keys `port`, `log_level`, `addr` were string literals outside the standard key set — resolved by D-130: `logx.KeyPort`/`KeyLogLevel`/`KeyAddr` constants, project-context updated [backend-go/cmd/ask/main.go:41]
- [x] [Review][Decision] D-095 still described the catch-all 404 mechanism — D-095 marked revised by D-123 (verified: a method-less `/` catch-all turns `POST /health` into 404; a `GET /` catch-all keeps 405 but makes `POST /nope` a 405) [decision-log-v2.md]
- [x] [Review][Patch] Unclean paths (`//health`, `/./health`, `/a/../health`) got ServeMux's 307 `text/html` redirect, bypassing `writeError` — now 404 JSON (v1 parity), D-131 [backend-go/internal/httpapi/server.go:36]
- [x] [Review][Patch] Panic after the response started finished a truncated 2xx cleanly — now logged, then re-raised as `http.ErrAbortHandler` so the connection is aborted; test rewritten, D-131 [backend-go/internal/httpapi/middleware.go:102]
- [x] [Review][Patch] Recover's 500 reused the handler's `Content-Length`/`Content-Encoding` — dropped before writing, D-131 [backend-go/internal/httpapi/middleware.go:105]
- [x] [Review][Patch] Access line was skipped when a panic escaped recover (`ErrAbortHandler`) — now written from a `defer`, D-131 [backend-go/internal/httpapi/middleware.go:62]
- [x] [Review][Patch] `statusWriter` recorded 1xx (e.g. 103) as the final status — informational headers ignored, D-131 [backend-go/internal/httpapi/middleware.go:136]
- [x] [Review][Patch] A second SIGINT/SIGTERM during the 20 s drain was swallowed — `context.AfterFunc(ctx, stop)` restores default handling, D-132 [backend-go/cmd/ask/main.go:24]
- [x] [Review][Patch] `ALLOWED_ORIGINS` accepted `http://a.com:`, `http://:80`, out-of-range/leading-zero ports and default ports `:80`/`:443` (never sent by browsers) — rejected at boot, D-132; README/.env.example updated [backend-go/internal/config/config.go:181]
- [x] [Review][Patch] Test gaps: generated/replaced request id not checked on the access line; e2e test did not check the access line's `path`; CORS every-method test did not check `Access-Control-Allow-Methods`; no disallowed-method preflight test — all added [backend-go/internal/httpapi/middleware_test.go, backend-go/cmd/ask/main_test.go]
- [x] [Review][Defer] `GET /health/` → 404 vs v1 307 redirect [backend-go/internal/httpapi/server.go] — deferred, DW-4 (parity fixtures 1.5/2.2)
- [x] [Review][Defer] `writeJSON` encode failure not logged [backend-go/internal/httpapi/respond.go:19] — deferred, DW-5 (unreachable until DTOs)
- [x] [Review][Defer] No shared 413 JSON for oversized bodies; net/http's too-large hook hidden by `statusWriter` [backend-go/internal/httpapi/middleware.go] — deferred, DW-6 (first body-reading story)
- [x] [Review][Defer] In-flight request contexts not cancelled on shutdown [backend-go/internal/httpapi/server.go] — deferred, DW-7 (first long-running handler)
- [x] [Review][Defer] `statusWriter` hides `http.Flusher`/`io.ReaderFrom` from type assertions [backend-go/internal/httpapi/middleware.go] — deferred, DW-8 (streaming story)
- [x] [Review][Defer] `X-Request-ID` not exposed via CORS [backend-go/internal/httpapi/middleware.go] — deferred, DW-9 (not needed by frontend)
- [x] [Review][Defer] Effective origins not logged; empty origin list = allow-all in rs/cors [backend-go/cmd/ask/main.go] — deferred, DW-10 (config never returns empty)
- [x] [Review][Defer] `freePort` probe-then-bind race in `main_test.go` [backend-go/cmd/ask/main_test.go] — deferred, DW-11 (watch in CI, 1.3)
- [x] [Review][Defer] architecture-v2 text lags D-123/D-129/D-130 [architecture-v2.md] — deferred, DW-12 (next architecture revision)

Dismissed (8): `go.sum` "missing" (present; the whole `backend-go/` is untracked); config redaction deny-list (decided in D-120); integer `duration_ms` (specified by Task 5.2); failure logger at INFO level (ERROR line, harmless); `WithoutCancel(ctx)` instead of `Background()` (equivalent, lint-friendly); listen error left unwrapped (`net.OpError` already names the address); "POST bodies"/exit-1 wording (covered by D-129); Starlette 200/400 vs rs/cors 204 preflight (D-126).

## Dev Notes

### Scope guardrails (read first)

- **Creates:** `internal/logx/logx.go` (+ test), `internal/httpapi/{respond.go,health.go,server.go,middleware.go}` (+ tests). **Updates:** `cmd/ask/main.go` (+ test), `internal/config/config.go` (+ test, origins validation only), `go.mod`/`go.sum` (rs/cors), `.env.example`, `README.md`.
- **Not in this story** (do not pull forward): `/ready` and anything DB (Epic 2, Story 2.1); `dto.go`, `domain.Timestamp`, FastAPI 422 list shape (2.2+); 307 slash redirects for `/news`, `/daily-brief`, `/trends` (2.3b/2.4/2.5 — they register their own); bearer auth, per-IP rate limit, `TRUSTED_PROXY_HEADER` (3.1); `/internal/*` (4.6); `.golangci.yml` and the CI job (1.3); `docs/debugging-guide-go.md` and `.vscode/launch.json` (1.6); v1 fixtures and `contract_test.go` (1.5/2.2). `main.version` ldflags is for `/internal/stats` (4.6) — `GET /` returns the constant `"2.0.0"`.
- **Do not edit** `backend/`, `frontend/`, v1 docs or v1 planning files.
- New dependency = decision-log entry first. This story adds only `github.com/rs/cors v1.11.1`, which is already in the pinned list (D-119: the first importing story adds it).

### Current state of files this story updates (read before editing)

- `cmd/ask/main.go` — today: `main()` → `run(os.Stdout)`; `run` loads config, builds `slog.NewJSONHandler(stdout, Level: cfg.LogLevel)`, logs INFO `service configured` (`port`, `log_level` lower-case) and returns. On error `main` logs ERROR `startup failed` and exits 1. **Changes:** `run(ctx, stdout)` blocks serving until ctx is cancelled; logger comes from `logx.New`; message `startup failed` → `service failed`. **Preserve:** the `service configured` line and its fields; never log the whole `Config`; config error text `config: <VAR>: …`.
- `cmd/ask/main_test.go` — two tests use `t.Setenv` (not parallel). `TestRunLogsOneStartupLine` assumes `run` returns immediately — it must be replaced (Task 7.3).
- `internal/config/config.go` — `parseOrigins(raw) []string` (v1 parity: split, trim, drop blanks, default). **Changes:** return an error for non-origin items. **Preserve:** `env` tags, `fields()` guard, redaction, the default, blank-dropping, `load(lookup)` injection.
- `README.md` — says "`make run` loads the configuration, logs one line and exits; the HTTP server arrives in Story 1.2" and shows the `startup failed` example: both must be updated.

### Architecture and rules that apply here

- **Middleware order** (architecture + project-context): request id → logging → recover → CORS → *(machine routes later: rate limit + bearer auth)* → max body → mux. Logging wraps recover so the access line sees the 500 the recover wrote. CORS sits outside the router so preflights never reach the 405 path.
- **Responses** only through `writeJSON`/`writeError` (`respond.go`). Handlers never call `w.Write` or `json.NewEncoder(w)`. The 500 body is exactly `{"detail":"Internal Server Error"}`; details only in the log with `request_id`.
- **Logging** [D-051]: JSON on stdout, level from `LOG_LEVEL`, logger injected (constructor/ctx), never a package-level logger; `logx.From(ctx)` everywhere below the middleware. Standard keys exactly as listed; DEBUG internals, INFO one line per request, ERROR 5xx/startup failure. Never log secrets or the whole `Config`.
- **`/health`** [D-068]: exactly `{"status":"healthy"}`; never touches the DB (no dependencies at all in this story). `/` body: `{"service":"ASK API","version":"2.0.0","status":"ok"}` — v1 says `1.0.0`; v2 deliberately says `2.0.0` (epic AC). Key order matters for byte equality: use a struct with fields in v1 order (`service`, `version`, `status`), not a map (maps encode keys sorted).
- **Goroutines**: only main/HTTP server start them; `Serve` owns the `srv.Serve` goroutine and waits for it. No fire-and-forget goroutines in handlers.
- **Context**: `ctx` first parameter; the shutdown timeout ctx is created fresh (`context.Background()`), because the root ctx is already cancelled when shutdown starts. `contextcheck` may flag this; if it does, explain it in a one-line *why* comment rather than `//nolint` (Story 1.3 forbids `//nolint` for existing code) — or restructure.
- **Errors**: lowercase, package-prefixed (`httpapi: shutdown: …`), wrapped with `%w`; only `main` exits.
- **Comments**: none by default; only a non-obvious *why* (e.g. no catch-all route, fresh shutdown ctx, re-panicking `ErrAbortHandler`, struct-not-map for key order).
- **Package naming**: `logx`, `httpapi`; files snake_case; no `util`.
- **Java/Spring map for the owner**: middleware = servlet `Filter` chain; `ServeMux` pattern = `@GetMapping`; `recoverPanic` ≈ a catch-all `@ControllerAdvice` for `RuntimeException`; `context.Context` values ≈ MDC (but passed explicitly, not thread-local); `http.Server.Shutdown` ≈ Spring Boot `server.shutdown=graceful` with `timeout-per-shutdown-phase=20s`.

### 404/405 — why no catch-all `/` route (D-123)

The epic AC and D-095 describe "404 from a catch-all `/` handler" **and** "405 from a thin wrapper around the mux that replaces ServeMux's plain-text body". Verified on go1.27.4 (scratch program, 2026-12-05): once a method-less `/` pattern is registered, ServeMux matches it for `POST /health` (it matches every method and path), so ServeMux **never** produces a 405 and `POST /health` becomes 404. Both outcomes cannot come from that layout. Without the catch-all, `mux.Handler(r)` returns an empty pattern for both router-level cases, and the handler it returns writes 404, or 405 with the correct `Allow` (`GET, HEAD` for `/health`). So the wrapper:

```go
func (rt router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h, pattern := rt.mux.Handler(r)
	if pattern != "" {
		rt.mux.ServeHTTP(w, r) // sets r.Pattern and path values
		return
	}
	probe := &headerCapture{header: http.Header{}}
	h.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", probe.header.Get("Allow"))
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	writeError(w, http.StatusNotFound, "Not Found")
}
```

Root stays `GET /{$}` as the AC requires. The observable behaviour (bodies, codes, `Allow`, content type) is exactly what the AC and the future parity fixtures check. Record this as D-123 (implementation detail differing from the AC wording; behaviour unchanged).

### Request id (D-124)

- Valid incoming: `^[A-Za-z0-9._-]{1,64}$` (package-level compiled regexp is allowed). Empty header = absent.
- Generated: `uuid.New().String()` from the **stdlib `uuid` package added in Go 1.27** (`import "uuid"`; `New` is currently UUIDv4, crypto-random). 36 chars, fits the valid charset, and the same format later used for news ids. No third-party module.
- Set `X-Request-ID` on the response **before** calling the next handler (so it is present even on panics and preflights).
- Future: Story 4.x stores the request id on enqueued jobs; it can read it from the ctx logger or add a ctx accessor then. Do not add one now.

### CORS and DW-1 (D-125, D-126)

- v1: Starlette `CORSMiddleware(allow_origins=parse_allowed_origins(...), allow_credentials=True, allow_methods=["*"], allow_headers=["*"])`.
- rs/cors v1.11.1 facts (read from the module source): `AllowedHeaders: ["*"]` → all headers, echoes `Access-Control-Request-Headers`; **`AllowedMethods` has no `*` support** (exact match), so list Starlette's `ALL_METHODS`: `DELETE, GET, HEAD, OPTIONS, PATCH, POST, PUT`; preflight answers `204` (Starlette `200`) and a disallowed-origin preflight gets `204` with no `Access-Control-Allow-*` headers (Starlette `400`). Browser outcome is identical (allowed vs blocked); the frontend never sends preflights to these routes' contract fixtures. Log as D-126.
- rs/cors with `*` in origins + credentials answers `Access-Control-Allow-Origin: *`, which browsers reject for credentialed requests; Starlette reflects the origin instead. Origins with a trailing slash or no scheme never equal a browser `Origin` header. rs/cors also treats `*` inside an origin as a sub-domain wildcard (Starlette does not). **Decision D-125:** validate at boot and fail fast (one line naming `ALLOWED_ORIGINS`): each item must be `http(s)://host[:port]` with nothing else, no `*`. Rejecting is preferred over normalising because a silent rewrite hides an operator mistake. Keep v1's default and blank-item handling. Update DW-1 in `deferred-work-v2.md` as resolved.

### Logging details (D-127) and D-122

- `time` in UTC: `ReplaceAttr` for the top-level `slog.TimeKey` (`len(groups) == 0`) → `a.Value.Time().UTC()`. Matches "all output is UTC" and removes the local-offset note left by Story 1.1.
- `stack` key: the AC requires the stack on the panic line; it is not in the 18 standard keys, so it is added as `logx.KeyStack` in the same constant block and recorded in D-127.
- `logx.From` fallback: a ctx without a logger returns `slog.Default()` (stderr text) rather than a discard logger, so a wiring bug is visible instead of silent. The middleware always seeds the ctx, and the test proves it. No `slog.SetDefault` call anywhere (that would be a global).
- D-122 (boot line hidden at `warn`/`error`) re-examined here: keep it. `LOG_LEVEL=warn` means "fewer lines"; the INFO lines `service configured`/`http server started`/`http request`/`shutting down` are all filtered the same way. ERROR lines (`service failed`, `panic recovered`) still appear. Record as D-128 ("D-122 confirmed in 1.2").
- Access line message `http request`; panic line `panic recovered`; lifecycle `service configured`, `http server started` (`addr`), `shutting down`, `server stopped`, `service failed` (ERROR). These exact strings go into the README now and into the debugging guide in Story 1.6.

### Shutdown and exit codes (D-129)

- `signal.NotifyContext(ctx, os.Interrupt, syscall.SIGTERM)` in `main` (wiring). `Serve` sees `ctx.Done()`, logs `shutting down`, calls `srv.Shutdown` with a fresh 20 s ctx (stop accepting, wait for in-flight), logs `server stopped`, returns nil → exit 0.
- If the 20 s pass: `srv.Close()` cuts the remaining connections and `Serve` returns `httpapi: shutdown: context deadline exceeded` → `main` logs ERROR `service failed` and exits 1 (an unclean stop should be visible to the host). If `srv.Serve` fails on its own (not `ErrServerClosed`), return that error the same way.
- `main` message renamed `startup failed` → `service failed`, because errors after startup now reach it too. Config errors still name the variable.
- Max body: wrap every non-nil request body (a superset of "POST bodies"; a GET/HEAD body over 1 MiB is not a legitimate request either). 1 MiB = `1 << 20`.

### Decisions to record (decision-log-v2.md, after D-122)

| ID | Decision (short) |
|---|---|
| D-123 | Router 404/405 via a mux wrapper using `mux.Handler(r)`; no method-less catch-all `/` route (it suppresses ServeMux's 405 — verified); root stays `GET /{$}` |
| D-124 | Request id: validate `^[A-Za-z0-9._-]{1,64}$`, else generate with Go 1.27 stdlib `uuid.New()` (UUIDv4); echoed before the handler runs |
| D-125 | DW-1 resolved: `ALLOWED_ORIGINS` items must be `http(s)://host[:port]` (no path/trailing slash/query/userinfo/wildcard); invalid → boot fails naming the var; v1 default and blank-dropping kept |
| D-126 | CORS via rs/cors with Starlette's explicit method list (rs/cors has no method `*`), headers `*`, credentials; preflight 204 and silent rejection differ from Starlette's 200/400 — accepted, browser outcome identical |
| D-127 | logx: UTC `time`, `From` fallback `slog.Default()`, `stack` key added beside the 18 standard keys for panic lines; net/http `ErrorLog` routed into slog at WARN |
| D-128 | D-122 confirmed: lifecycle INFO lines follow `LOG_LEVEL` like every other line |
| D-129 | Shutdown: 20 s graceful; on timeout force-close and exit 1; `main`'s ERROR message renamed `service failed`; max-body wraps every request body |

### Testing standards

- stdlib `testing`, `net/http/httptest`, `go-cmp`; no testify. Table-driven with `t.Run` for routes, request-id validation, origin validation. Unit tests `t.Parallel()` (except `main_test.go`, which uses `t.Setenv`).
- Capture logs with `logx.New(&buf, slog.LevelDebug)` and decode each line with `encoding/json` — assert on fields, not on raw strings. Read the buffer only after the code under test has returned (or after `Serve` returned) to stay race-free.
- No fixed `time.Sleep`: use channels (`entered`, `release`) for the in-flight shutdown test and a deadline poll for the `main` end-to-end test.
- Do not test ServeMux/rs/cors internals; test our behaviour (codes, bodies, headers).
- Failure-mode tests first (invalid request id, 404/405, panic, oversized body, disallowed origin, invalid `ALLOWED_ORIGINS`, shutdown timeout), then the happy paths.

### Project Structure Notes

```
backend-go/
├── cmd/ask/main.go, main_test.go              (updated)
└── internal/
    ├── clock/                                  (unchanged)
    ├── config/config.go, config_test.go        (updated: origin validation)
    ├── logx/logx.go, logx_test.go              (new)
    └── httpapi/
        ├── respond.go, respond_test.go         (new)
        ├── health.go                           (new — `/` and `/health`)
        ├── server.go, server_test.go           (new — routes, router wrapper, NewServer, Serve)
        └── middleware.go, middleware_test.go   (new)
```

Matches the architecture tree (`logx/logx.go`, `httpapi/server.go`, `middleware.go`, `respond.go`, `health.go`). Variance: `NewHandler`/`chain` and `Serve` live in `server.go` (the tree lists "routes, timeouts" there; graceful-shutdown orchestration is HTTP-server lifecycle, so it belongs with it rather than in `main`, which stays wiring only). Test files beyond the tree are normal co-located tests.

### Library / version notes (latest-tech check)

- Go 1.27.4 installed. Go 1.27 stdlib has package `uuid` (`uuid.New`, `NewV4`, `NewV7`, `Parse`) — verified with `go doc uuid` on 2026-12-05. `slog.DiscardHandler` (1.24+), `crypto/rand.Text` (1.24+) also exist but are not needed.
- `github.com/rs/cors v1.11.1` (pinned, architecture *Verified Versions*): options `AllowedOrigins`, `AllowCredentials`, `AllowedMethods` (exact match, no `*`), `AllowedHeaders` (`*` supported), `OptionsSuccessStatus` default 204, `Logger` nil = silent. Origins are matched case-insensitively.
- ServeMux (Go 1.22+ patterns): `GET` patterns also match `HEAD`; `{$}` anchors the exact path; `mux.Handler(r)` returns `(handler, "")` for not-found and method-not-allowed; 405 `Allow` lists `GET, HEAD` for a GET route.
- `http.Server.Shutdown` closes listeners first, then waits for idle connections; it does not wait for hijacked connections (none here). `ErrServerClosed` is the normal `Serve` return after `Shutdown`.

### Previous story intelligence (Story 1.1)

- Patterns established: `load(lookup)` injection keeps config tests parallel; table tests with `cmp.Diff`; package doc comments on every package (revive `package-comments` is in the pinned 1.3 set — add `// Package logx …` and `// Package httpapi …`); no `//nolint`; one-line errors `config: <VAR>: …`.
- Review lessons (D-120…D-122): guard tests should compare names, not counts; test the rendered output end to end (here: decode the actual log lines and response bytes); document behaviour changes in the README in the same story.
- Forward check worked well: copy the architecture's pinned `.golangci.yml` to the scratchpad and run `golangci-lint run -c <file>` so Story 1.3 finds no surprises (gosec G101 and revive `package-comments` were the 1.1 findings). For this story expect gosec G112 (`ReadHeaderTimeout` — set, so fine) and G114 (no bare `http.ListenAndServe` — we use `srv.Serve`).
- Deferred items owned here: DW-1 (resolved by D-125). DW-2 (don't echo secret values in config errors) — origins are not secret, so echoing the bad item is fine; keep naming the var. DW-3 untouched.

### Git intelligence

- Recent commits are docs/chore only (`d2d23fe docs(v2): …`, `e45cc9e chore: …`); Story 1.1's Go code is uncommitted in the working tree (`backend-go/` untracked). Build on the working tree as is.

### References

- [Source: _bmad-output/planning-artifacts/epics-v2.md#Story 1.2]
- [Source: _bmad-output/planning-artifacts/architecture-v2.md#Authentication & Security (CORS, request hardening), #API & Communication Patterns (endpoint inventory, error format, D-095), #Communication Patterns → Logging, #Process Patterns, #Complete Project Directory Structure, #`.golangci.yml` (pinned)]
- [Source: _bmad-output/project-context-v2-go.md — Routing, HTTP contract, Config and logging, Goroutines, Testing Rules, Code Quality]
- [Source: _bmad-output/planning-artifacts/decision-log-v2.md — D-008, D-051, D-068, D-091, D-095, D-101, D-113, D-117, D-119, D-122]
- [Source: _bmad-output/implementation-artifacts/deferred-work-v2.md — DW-1, DW-2]
- [Source: backend/app/main.py — v1 `/`, `/health`, `CORSMiddleware` options, `parse_allowed_origins`]

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (claude-opus-5-5), dev-story workflow, autonomous mode

### Debug Log References

- Pre-check (create-story, scratch program on go1.27.4): with a method-less catch-all `/` registered, `POST /health` → 404 "catchall" (no 405 ever); without it, `mux.Handler(r)` returns pattern `""` and its handler writes 405 `Allow: GET, HEAD` or 404 → D-123.
- `go doc uuid` (Go 1.27): stdlib package `uuid` with `New()` (= `NewV4` today) → D-124. rs/cors v1.11.1 source read from the module cache: `AllowedMethods` is exact-match (no `*`), preflight 204, `*` origin + credentials answers `*` → D-125, D-126.
- Red phase observed per task: logx (undefined `New`), config (11 new invalid-origin cases failed), respond (undefined `writeJSON`), routes (undefined `NewHandler`), middleware (undefined `chain`/`statusWriter`), server (undefined `NewServer`/`Serve`), main (`run` signature).
- Lint round 1 (built-in defaults): errcheck on `defer ln.Close()` (test) and a bare `<-serveErr` after `srv.Close()`; the first fix (`_ = <-serveErr`) tripped staticcheck S1005, so the drain now joins a non-`ErrServerClosed` serve error into the shutdown error.
- Forward check for Story 1.3 (architecture's pinned `.golangci.yml` copied to the scratchpad only, `golangci-lint config verify` OK): contextcheck flagged the deferred closure in `recoverPanic` → refactored into a named deferred `reportPanic(sw, r)` (recover works because it is the deferred call itself); gosec G102 flagged `net.Listen("tcp", ":0")` in a test that must bind the same all-interfaces address as `run` → uses `net.JoinHostPort("", "0")` with a one-line why comment. Both configs then `0 issues.`
- Final (2026-12-05): `gofmt -l .` → empty; `go build ./...` OK; `go vet ./...` OK; `go test -race -count=1 ./...` → ok for `cmd/ask`, `internal/clock`, `internal/config`, `internal/httpapi`, `internal/logx`; `make lint` (golangci-lint 2.15.0, built-in defaults) → `0 issues.`; pinned config (scratchpad) → `0 issues.`; `-count=10` on `cmd/ask` and `internal/httpapi` → stable.
- Manual (built binary, PORT=8765): `GET /` → 200 exact v2 body; `GET /health` with `X-Request-ID: my-id-1` → echoed and in the log; `GET /nope` → 404 JSON; `POST /health` → 405 JSON + `Allow: GET, HEAD`; preflight from `http://localhost:3000` → 204 with ACAO/credentials/methods; from `http://evil.example` → 204, no `Access-Control-Allow-*`; one `http request` line per call; SIGTERM and SIGINT → `shutting down`, `server stopped`, exit 0; `ALLOWED_ORIGINS='http://localhost:3000/'` → `service failed` naming the variable, exit 1; port in use → `service failed` `listen tcp :8767: bind: address already in use`, exit 1.
- `git status`: no change under `backend/` or `frontend/`.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created
- `internal/logx`: `New(w, level)` (JSON, UTC `time`), `NewContext`, `With`, `From` (fallback `slog.Default()`), 18 standard key constants + `KeyStack` (D-127). No package-level logger; `main` builds it and passes it down.
- `internal/httpapi`: `respond.go` (`writeJSON` via `json.Marshal`, no trailing newline, unencodable value → generic 500; `writeError`); `health.go` (`/` → `2.0.0` body, `/health` → `{"status":"healthy"}`, structs for key order, no I/O); `server.go` (`routes()` with `GET /{$}` and `GET /health` only; `router` wrapper for JSON 404/405 — D-123; `NewHandler`; `NewServer` with the four timeouts and `ErrorLog` into slog; `Serve` with graceful shutdown and `ShutdownTimeout = 20s` — D-129); `middleware.go` (`chain` = request id → access log → recover → CORS → max body; request id D-124; access line `http request`; `reportPanic` re-panics `http.ErrAbortHandler`, otherwise ERROR `panic recovered` with `err` + `stack` and a 500 body only if nothing was written yet; CORS D-126; 1 MiB `MaxBytesReader` on every body; `statusWriter` with `Unwrap` for `http.ResponseController`).
- `internal/config`: DW-1 resolved — `ALLOWED_ORIGINS` items must be `http(s)://host[:port]` (D-125); default and blank dropping unchanged.
- `cmd/ask/main.go`: wiring only — `signal.NotifyContext(SIGINT, SIGTERM)` → `run(ctx, stdout)`: config → logger → handler → server → listen → `httpapi.Serve`. Error → ERROR `service failed`, exit 1 (renamed from `startup failed`, D-129). Deviation from Task 7.2: the listen error is returned unwrapped because `net.OpError` already reads `listen tcp :8000: bind: …` (wrapping printed "listen" twice).
- D-122 revisited and kept (D-128).
- Dependency: `github.com/rs/cors v1.11.1` (pinned, first importer). Request ids use the Go 1.27 stdlib `uuid` package, so no other module.
- Tests: `logx_test.go` (JSON/UTC, levels, ctx helpers, fallback, key names), `config_test.go` (+13 origin cases, valid IP/port/upper-case), `respond_test.go`, `server_test.go` (route table incl. 404/405/`Allow`/content type, HEAD, timeouts, in-flight drain on shutdown, shutdown timeout → `context.DeadlineExceeded`), `middleware_test.go` (request-id table incl. log-injection attempt, distinct generated ids, access-line status cases, panic → 500 + ERROR line + server keeps serving, panic after headers sent, `ErrAbortHandler` propagates, body limit at 1 MiB / 1 MiB + 1, CORS allowed/disallowed preflight and simple GET, every Starlette method in preflight, `Unwrap`), `main_test.go` (invalid config, port taken, end-to-end start → `/health` → cancel → clean exit with the five lifecycle/access lines). No fixed sleeps: channels, and a deadline poll in the `main` test.
- Note for reviewers: `writeJSON` cannot log an encode failure (its AC-fixed signature has no ctx); the client gets the generic 500 and the access line shows 500, but the cause is not logged. Non-finite numbers are rejected on input by later stories, so this branch should stay unreachable.
- The engineering journal (`docs/process/v2-engineering-journal.md`) is left to the orchestrator; the debugging-guide chapter is Story 1.6.

### File List

- `backend-go/go.mod` (modified — `github.com/rs/cors v1.11.1`)
- `backend-go/go.sum` (modified)
- `backend-go/.env.example` (modified — `ALLOWED_ORIGINS` format)
- `backend-go/README.md` (modified — server, logs table, layout, `service failed`)
- `backend-go/cmd/ask/main.go` (modified)
- `backend-go/cmd/ask/main_test.go` (modified)
- `backend-go/internal/config/config.go` (modified — origin validation)
- `backend-go/internal/config/config_test.go` (modified)
- `backend-go/internal/logx/logx.go` (new)
- `backend-go/internal/logx/logx_test.go` (new)
- `backend-go/internal/httpapi/respond.go` (new)
- `backend-go/internal/httpapi/respond_test.go` (new)
- `backend-go/internal/httpapi/health.go` (new)
- `backend-go/internal/httpapi/server.go` (new)
- `backend-go/internal/httpapi/server_test.go` (new)
- `backend-go/internal/httpapi/middleware.go` (new)
- `backend-go/internal/httpapi/middleware_test.go` (new)
- `_bmad-output/implementation-artifacts/v2-1-2-http-server-skeleton-with-structured-logging-and-health.md` (new — this story)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — story → review)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-1 resolved)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-123 … D-129; review: D-130 … D-132, D-095 marked revised)
- `_bmad-output/project-context-v2-go.md` (modified in review — standard key list, D-130)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story file created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Implemented Story 1.2 (dev-story, autonomous mode): `internal/logx`, `internal/httpapi` (routes, JSON 404/405, middleware chain, server timeouts, graceful shutdown), `ALLOWED_ORIGINS` validation (DW-1), signal-driven `main`, README/.env.example; rs/cors v1.11.1; decisions D-123 … D-129; status review |
| 2026-12-05 | Code review (autonomous): 8 patches applied (unclean-path 404, late-panic abort, stale headers on 500, deferred access line, 1xx status, second-signal force-quit, origin port rules, test gaps), 2 decisions (D-130, D-095 revised by D-123), 9 deferred (DW-4 … DW-12); D-130 … D-132; status done |
