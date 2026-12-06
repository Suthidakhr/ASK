---
baseline_commit: 9f91b5756344c023fef2c23abe18fb92be8019f6
---

# Story 3.1: Machine-route protection — bearer token, per-IP rate limit, conditional registration

Status: done

<!-- ASK v2 story. Sprint key: v2-3-1-machine-route-protection-bearer-token-per-ip-rate-limit-conditional-registration (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want machine endpoints protected and absent when not configured,
so that the v1 unauthenticated-webhook hole (deferred D1) is closed and scrapers cannot burn the Neon budget.

**Implements:** D-017 🔁 D-047, D-020 🔁 D-050, D-094 · **Requirements:** AR13 · **Epic:** 3 (no owner gate to build and test — D-113; creating real `WEBHOOK_TOKEN` / `INTERNAL_TOKEN` values is ⏳ D-047, Epic 8) · **Targets deferred items:** DW-25 (`docs/api.md` v2 section)

## Acceptance Criteria

1. **Bearer auth.** A middleware chain for machine routes: a request to a registered `/webhooks/*` route requires `Authorization: Bearer <WEBHOOK_TOKEN>`, compared with `crypto/subtle.ConstantTimeCompare`; missing or wrong → 401 `{"detail":"Unauthorized"}`. The same chain with `INTERNAL_TOKEN` is ready for `/internal/*` routes (Epic 4 registers them). The token value — right or wrong — never appears in logs.
2. **Conditional registration.** When `WEBHOOK_TOKEN` (or `INTERNAL_TOKEN`) is unset, the corresponding routes are not registered (→ 404 `{"detail":"Not Found"}`) and one INFO line at start-up says so.
3. **Per-IP rate limit.** A per-IP limiter (`golang.org/x/time/rate` v0.16.0, 1 req/s, burst 10) on machine routes only: over the limit → 429 `{"detail":"Too Many Requests"}` with a `Retry-After` header. Public GET routes are never rate-limited. Idle limiter entries are evicted so memory stays bounded (test with many IPs).
4. **Client IP (`TRUSTED_PROXY_HEADER`, D-094).** Set to `Fly-Client-IP` (or any single-value header) → the IP is that header's value; set to `X-Forwarded-For` → the **right-most** entry; unset, header missing or not a valid IP → host part of `RemoteAddr`. Table tests: unset → `RemoteAddr`; `Fly-Client-IP` present; XFF `"1.1.1.1, 2.2.2.2"` → `2.2.2.2`; spoofed left-most XFF entry ignored; malformed header → `RemoteAddr`; two different client IPs behind the same proxy get separate buckets.
5. **Dropped webhooks.** `/webhooks/daily-brief`, `/themes`, `/market-snapshot`, `/sector-performance` return 404 (not registered), with or without a token configured.
6. **Docs.** `docs/api.md` gets a new "v2 backend (Go)" section documenting the bearer requirement, 401/429 responses and the four dropped webhooks; the v1 sections are left as they are.
7. **Scope.** No ingest service, normaliser or analysis attach (Stories 3.2/3.3), no `/internal/*` handlers (Epic 4), no Epic 3 debugging-guide chapter (Story 3.4). No change under `backend/` or `frontend/`. No real token anywhere: tests and local runs use generated throwaway values.

## Tasks / Subtasks

- [x] **Task 1 — config (AC 1, 2, 4)**
  - [x] 1.1 `WEBHOOK_TOKEN`, `INTERNAL_TOKEN` (optional; blank = unset), `TRUSTED_PROXY_HEADER` (optional header name) in `config.Config` with `env` tags and `fields()` rows; token names contain `TOKEN` → `[REDACTED]`.
  - [x] 1.2 Validation: tokens with a minimum length / header-safe characters; error names the variable and never the value. Header name must be a valid HTTP field name; stored canonical.
  - [x] 1.3 Tests: invalid values (no value echoed), defaults, redaction of the new fields in `String`/`LogValue`.
- [x] **Task 2 — machine middleware (AC 1, 3, 4)** in `internal/httpapi/machine.go`
  - [x] 2.1 `clientIP(r, header)` per AC 4.
  - [x] 2.2 Per-IP limiter map (`rate.Limiter` per key, injected `now`), 429 + `Retry-After`, bounded memory (eviction of full buckets + hard cap).
  - [x] 2.3 `requireBearer(token)` (constant-time), 401 + body; no token in any log line.
  - [x] 2.4 Registration helper: a group (env var name, token, routes); token empty → not registered + one INFO line.
- [x] **Task 3 — wiring (AC 2, 5)**: `Deps.Machine` (tokens, proxy header); webhook group = `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis` with a temporary 501 handler until 3.2/3.3; internal group empty until Epic 4; `main.go` passes config.
- [x] **Task 4 — tests (AC 1–5)**: table tests for client IP; limiter (burst, refill, Retry-After, separate buckets, eviction with many IPs, cap); auth (missing, wrong scheme, wrong token, right token, token never logged); registration (unset → 404 + INFO line, set → 401/501); dropped webhooks 404; public GETs never 429.
- [x] **Task 5 — docs and tracking (AC 6)**: `docs/api.md` v2 section; `.env.example`; README (config table, log table, layout); debugging guide §1 env table and §2 keys (Epic 3 chapter itself is Story 3.4); decision rows; DW items; story record; sprint status → review.

### Review Findings

Code review 2026-12-06 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor + raw-wire attack probes). No auth bypass found: header casing, duplicate `Authorization`, empty/whitespace/tab/no-space `Bearer`, prefix/suffix/Unicode tokens, path variants (`//`, `/./`, `%2f`, trailing slash, case) and absolute-form request targets all end in 401/404/405, never the handler.

- [x] [Review][Patch] `INTERNAL_TOKEN` equal to `WEBHOOK_TOKEN` accepted, collapsing the two-token boundary (D-221) [backend-go/internal/config/config.go:115]
- [x] [Review][Patch] Limiter read the clock before taking its lock; a stale time could move a bucket back and refill it twice (D-221) [backend-go/internal/httpapi/machine.go:207]
- [x] [Review][Patch] No concurrent `-race` test of the guard — added `TestWebhookRateLimitConcurrent` (100 goroutines → exactly 10 × 501) [backend-go/internal/httpapi/machine_test.go]
- [x] [Review][Patch] Integration helper `do` sent a `{}` body on every GET, silently changing the earlier parity checks [backend-go/cmd/ask/main_integration_test.go:119]
- [x] [Review][Patch] `.env.example` did not warn that on Fly the right-most `X-Forwarded-For` entry is the app's own address [backend-go/.env.example]
- [x] [Review][Patch] Debugging guide "Config errors at boot" said every error shows the bad value (false for tokens/URLs) [docs/debugging-guide-go.md]
- [x] [Review][Patch] `docs/api.md` v2 section omitted the legacy market 404 without `SEED_DEMO_DATA` (D-112) [docs/api.md]
- [x] [Review][Patch] DW-25 resolution line had broken Markdown and a duplicated title [_bmad-output/implementation-artifacts/deferred-work-v2.md]
- [x] [Review][Defer] Overflow-bucket lockout of a legitimate caller by address rotation [backend-go/internal/httpapi/machine.go:211] — deferred, DW-60 (risk accepted in D-222)
- [x] [Review][Defer] Two unthrottled INFO lines per refused request [backend-go/internal/httpapi/machine.go:91] — deferred, DW-61
- [x] [Review][Defer] `TRUSTED_PROXY_HEADER` accepts `Host`/`Forwarded`; XFF entries with ports fall back to `RemoteAddr` [backend-go/internal/config/config.go] — deferred, DW-62
- [x] [Review][Defer] project-context/architecture lag: middleware order, guard file, CORS preflight before guard [_bmad-output/project-context-v2-go.md] — deferred, DW-63
- Accepted (D-222): 405 before the guard (DW-58b), trusted header without a proxy-CIDR check (Fly-only ingress).

## Dev Notes

### Current state of the files this story changes

- `internal/config/config.go` — `load(lookup)` parses 8 vars; `required()` never echoes values (D-152); `fields()` must list every field under its env tag (test `TestEveryConfigFieldIsListed`), `displayValue` redacts names containing `TOKEN`/`KEY`/`PASSWORD`/`URL` (D-120). **Preserve** all of it; add fields at the end.
- `internal/httpapi/server.go` — `NewHandler(logger, origins, deps)` → `chain(logger, origins, router{mux: routes(deps)})`; `routes` registers every public route; `router` maps ServeMux 404/405 to JSON (D-095, D-123); `isCleanPath`. Dropped webhooks already 404 (tests in `server_test.go` `TestRoutes`). **Preserve**: no catch-all, method-specific patterns.
- `internal/httpapi/middleware.go` — global chain request id → access log → recover → CORS → max body. Machine middleware goes **inside** the route handler (after CORS), matching project-context "Middleware order: … → CORS → (machine routes) rate limit + bearer auth → max body" — `limitBody` stays global (it only wraps the body lazily, so its position is not observable; DW-6 413 mapping stays with Story 3.2, the first body reader).
- `internal/httpapi/respond.go` — `writeError(w, r, status, detail)` for 401/429 bodies.
- `internal/logx/logx.go` — standard keys; any new key needs a decision row (D-130/D-156 precedent).
- `cmd/ask/main.go` — builds `httpapi.Deps` from `cfg`.

### Architecture guardrails

- Tokens only from env, parsed in `config`; never logged; `.env.example` gets empty values with a comment (D-047 ⏳ OWNER creates real ones in Epic 8).
- `crypto/subtle.ConstantTimeCompare`; per-IP limiter only on machine routes (D-050: no public limiter); client IP per D-094.
- No goroutines outside main/server/scheduler/lanes → eviction must be inline (no janitor goroutine).
- No package-level mutable state; constructor injection.
- `golang.org/x/time` v0.16.0 is on the allowed list (project-context Technology Stack).
- Tests: stdlib `testing` + `httptest` + go-cmp; table-driven; `-race`; no sleeps (inject `now`).

### References

- `_bmad-output/planning-artifacts/epics-v2.md` → Epic 3, Story 3.1
- `_bmad-output/planning-artifacts/architecture-v2.md` → Authentication & Security (machine endpoints, D-047/D-050/D-094), Endpoint inventory (dropped webhooks), Process Patterns (error mapping 401/429)
- `_bmad-output/project-context-v2-go.md` → Routing (machine routes), Config and logging, HTTP contract (`"Unauthorized"`, `"Too Many Requests"` verbatim)
- `_bmad-output/planning-artifacts/decision-log-v2.md` → D-017, D-020, D-047, D-050, D-094, D-119, D-120, D-152, D-187
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` → DW-6 (413, stays 3.2), DW-25 (api.md v2 section)
- Prior stories: v2-1-1 (config redaction), v2-1-2 (middleware chain), v2-2-1 (required URLs, D-152), v2-2-3b (499, D-187)

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- Dependency: `go get golang.org/x/time@v0.16.0` (pinned version from project-context; go.sum previously held an unused v0.5.0 line, replaced). `go mod tidy -diff` clean.
- First lint run: gosec G101 on `envWebhookToken = "WEBHOOK_TOKEN"` (constant name containing "Token" with a string value). Renamed the constants to `envWebhookAuth` / `envInternalAuth` instead of adding `//nolint` (D-101, D-217).
- Mutation checks (each restored, `go test ./internal/httpapi/` or `./internal/config/`): XFF left-most instead of right-most → `TestClientIP` fails; constant-time check bypassed → `TestWebhookBearerAuth`, `TestInternalTokenIsNotTheWebhookToken`, `TestWebhookRateLimit` fail; sweep removed → `TestIPLimiterEvictsIdleEntries`; limiter bypassed → `TestWebhookRateLimit`, `TestRateLimitBehindProxy`; routes registered without token → `TestMachineRoutesAbsentWithoutToken`; refused request consumes a token (`CancelAt` removed) → `TestIPLimiterBurstRefillAndRetryAfter`, `TestWebhookRateLimit`; cap removed → `TestIPLimiterCapSharesOneBucket`; proxy header ignored → `TestClientIP`, `TestRateLimitBehindProxy`; no IPv4-mapped unmap → `TestClientIP`; presented token logged at DEBUG → `TestWebhookBearerAuth`; token value echoed in the config error → `TestLoadRejectsInvalidValues`; no minimum length → `TestLoadRejectsInvalidValues`.
- Real binary (`go build` into the session scratchpad, env vars passed with `env -i`, no `.env`; port 8765; compose DB on 55432; tokens generated with `openssl rand -hex 32`, never written to a file). Run 1 (`WEBHOOK_TOKEN` set, `TRUSTED_PROXY_HEADER=X-Forwarded-For`): no header → `401` + `Www-Authenticate: Bearer` + `{"detail":"Unauthorized"}`; token without `Bearer ` → 401; wrong token → 401; right token → 501 `{"detail":"Not Implemented"}` on both webhooks; the four dropped webhooks with the right token → 404 `{"detail":"Not Found"}`; 12 requests with `X-Forwarded-For: 9.9.9.<i>, 1.1.1.1` → `501 ×10, 429, 429`; next request `429 Too Many Requests`, `Retry-After: 1`, `{"detail":"Too Many Requests"}`; client `2.2.2.2` behind the same proxy → 501 (own bucket); 30 × `GET /health` → 30 × 200; boot showed `internal routes disabled: INTERNAL_TOKEN not set` only; log lines `auth rejected: no bearer token` ×2 / `auth rejected: wrong token` ×1 with `client_ip":"::1"`, `rate limited` with `client_ip":"1.1.1.1"`; `grep -c <token>` over the whole log = 0. Run 2 (no tokens): both webhooks and `/internal/tick` → 404; `webhook routes disabled: WEBHOOK_TOKEN not set` and `internal routes disabled: INTERNAL_TOKEN not set` once each. Run 3: a 16-character token → exit 1, `config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)`, value absent from the output; `TRUSTED_PROXY_HEADER='Fly Client IP'` → exit 1 with the header-name error. Binary and logs deleted afterwards.
- Final checks (go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1): `gofmt -l .` empty; `go vet ./...`, `-tags integration`, `-tags spike` ok; `go test -race -count=1 ./...` ok (9 packages); `make test-integration` green three times (once during development, twice in a row at the end); `sqlc diff` clean; `golangci-lint run` / `--build-tags integration` / `--build-tags spike` → `0 issues.`; `go mod tidy -diff` clean, `go mod verify` all verified. Port 55432 only (owner's 5432 untouched); `docker compose down -v` at the end; no `.env`, binary, server or container left.

### Completion Notes List

- **Config (D-217):** `WEBHOOK_TOKEN`, `INTERNAL_TOKEN` (optional; ≥ 32 visible ASCII characters; errors never show the value; redacted as `[REDACTED]` by the `TOKEN` marker) and `TRUSTED_PROXY_HEADER` (RFC 9110 field name, canonicalised). Tests for invalid values (the fake tokens contain `s3cret`, asserted absent from every error), defaults/trim/blank, redaction in `String()` and `LogValue()`.
- **Machine guard (`internal/httpapi/machine.go`):** `machineGuard.protect(token, h)` = per-IP limit → bearer check → handler; `clientIP` per D-094/D-220; `ipLimiter` (1 r/s, burst 10, `ReserveN`/`CancelAt`, `Retry-After` rounded up, lossless sweep every 10 s, 10 000-entry cap with a shared overflow bucket, injected `now`) (D-219); SHA-256 + `subtle.ConstantTimeCompare`, 401 with `WWW-Authenticate: Bearer`, fixed INFO lines with the new `client_ip` key and never a header value (D-218).
- **Registration (D-216):** `registerMachine` adds a group's routes behind the guard or logs one INFO `… routes disabled: <VAR> not set`. Webhook group: `POST /webhooks/news-ingest`, `POST /webhooks/ai-analysis` with a temporary 501 handler (Stories 3.2/3.3 swap in the real handlers); internal group: no routes until Epic 4. The four v1-only webhooks are never registered (404 with or without a token). `Deps.Machine` (`MachineAuth`) carries the config; `NewHandler` keeps its signature (`newHandler` takes `now` for tests); `main.go` passes the three values.
- **Tests:** `machine_test.go` — client-IP table (unset, Fly-Client-IP present/missing/malformed/list/port/duplicate line, XFF right-most, spoofed left-most, split lines, malformed or empty right-most entry, IPv6, mapped IPv4, zone), limiter burst/refill/no-consume/Retry-After rounding, eviction with 5 000 IPs, cap with 10 000 IPs, routes absent without token (+ INFO lines), bearer table (13 cases × 2 webhooks, token never in logs), internal token ≠ webhook token, a stand-in `/internal/probe` group, dropped webhooks 404, `GET` → 405, rate limit on the handler (429 body, header, `rate limited` line, access status 429, shared bucket across both webhooks, recovery after 1 s), public routes never 429, separate buckets behind one proxy. Integration (`cmd/ask`): the default boot logs both disabled lines and `POST /webhooks/news-ingest` is 404; a boot with a random token gives 401/401/501 and the token never appears in the output.
- **Docs:** `docs/api.md` new "v2 backend (Go)" section (`/ready`, bearer/401/429, `Retry-After`, client IP, 501 until 3.2/3.3, four dropped webhooks; v1 sections untouched) — closes DW-25; `backend-go/.env.example` (empty tokens with generation hint, proxy header); README (status, config table, log table, layout); debugging guide §1 (env table, boot lines with the two disabled lines from a real run) and §2 (`client_ip` key) — the Epic 3 chapter itself is Story 3.4; project-context key list (`client_ip`). Decisions D-216…D-220; DW-25 closed; DW-58, DW-59 added. Engineering-journal entry left to the orchestrator.
- **Not done (scope):** no ingest/attach logic, no 413 mapping (DW-6 stays with 3.2), no `/internal/*` handlers, no real tokens (D-047 ⏳ OWNER, Epic 8).

### File List

- `backend-go/internal/httpapi/machine.go` (new — guard, client IP, limiter, registration, 501 placeholder)
- `backend-go/internal/httpapi/machine_test.go` (new)
- `backend-go/internal/httpapi/server.go` (modified — `Deps.Machine`, `newHandler(…, now)`, machine groups in `routes`)
- `backend-go/internal/config/config.go`, `config_test.go` (modified — tokens, proxy header)
- `backend-go/internal/logx/logx.go` (modified — `KeyClientIP`)
- `backend-go/cmd/ask/main.go` (modified — passes `MachineAuth`), `main_integration_test.go` (modified — disabled lines, 404 without token, `TestRunProtectsWebhooksWithToken`)
- `backend-go/go.mod`, `go.sum` (modified — `golang.org/x/time` v0.16.0)
- `backend-go/.env.example`, `backend-go/README.md` (modified)
- `docs/api.md` (modified — v2 section appended)
- `docs/debugging-guide-go.md` (modified — §1 env table and boot lines, §2 keys)
- `_bmad-output/project-context-v2-go.md` (modified — `client_ip` in the key list)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-216…D-220)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-25 resolved, DW-58, DW-59 added)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — `v2-epic-3` in-progress, 3.1 → review)
- `_bmad-output/implementation-artifacts/v2-3-1-machine-route-protection-bearer-token-per-ip-rate-limit-conditional-registration.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-06 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-06 | Dev (autonomous): config for tokens and proxy header, machine guard (per-IP limit → bearer), conditional registration with 501 placeholders, `client_ip` log key, docs (`docs/api.md` v2 section, README, `.env.example`, guide §1/§2); D-216…D-220; DW-25 closed, DW-58/DW-59 added; status review |
| 2026-12-06 | Code review (autonomous): 8 patches applied (D-221 equal-token refusal, limiter clock under lock, concurrent `-race` test, integration GET body, docs/DW-25 fixes), 4 deferred (DW-60…DW-63), residual risks accepted in D-222; status done |
