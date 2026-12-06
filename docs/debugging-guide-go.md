# Debugging guide — ASK v2 (Go backend)

This guide is for debugging `backend-go/` on your own. It assumes you know Java and Spring well and are new to Go. Sections 1–6 cover the basics that do not change. Section 7 has one chapter per v2 epic. The last story of each epic adds its chapter (D-031).

**How this guide was checked.** Every command, log line and error message below was produced by running it on 2026-12-05 (sections 1–6 and Epic 1) or 2026-12-06 (the Epic 2, Epic 3 and Epic 4 chapters, against the `postgres:18` compose database — Epic 4 on scratch databases, see its own note; the few earlier runs the Epic 2 chapter quotes from Stories 2.1–2.6 are labelled with their date where they appear) with Go 1.27.4 on macOS on Apple silicon and Delve 1.27.2, and pasted from the real output. Timestamps, generated request ids, temporary paths and memory addresses change on every run. Long local paths are shortened: `$GOROOT/src/` stands for the Go standard library, `$GOMODCACHE/` for the module cache, and `backend-go/…` for this repository; the local user name is replaced by `<user>`. Anything that could not be run is marked **Not verified**.

All commands run from `backend-go/` unless a step says otherwise.

## Contents

1. [How to run](#1-how-to-run)
2. [Reading logs](#2-reading-logs)
3. [Delve, the Go debugger](#3-delve-the-go-debugger)
4. [Running one test](#4-running-one-test)
5. [Reading a Go stack trace and a panic](#5-reading-a-go-stack-trace-and-a-panic)
6. [Go-vs-Java gotchas](#6-go-vs-java-gotchas)
7. [Epic chapters](#7-epic-chapters)
   - [Epic 1 — Go service foundation](#epic-1--go-service-foundation)
   - [Epic 2 — Read path and database](#epic-2--read-path-and-database)
   - [Epic 3 — Webhooks](#epic-3--webhooks)
   - [Epic 4 — Job queue and scheduler](#epic-4--job-queue-and-scheduler)

---

## 1. How to run

### Start the server

```bash
cd backend-go
docker compose up -d --wait db   # local PostgreSQL 18 on localhost:55432; returns once it accepts connections
cp .env.example .env             # once; .env is git-ignored
make run
```

`make run` loads `.env` (if it exists) and then runs `go run ./cmd/ask`. *Java comparison:* it is like `mvn spring-boot:run` with a profile file, except the settings come only from environment variables.

The server writes these lines and waits for requests. Migrations run before the server listens; `applied` is the number of migrations that were pending (5 on a fresh database since Story 2.6, 0 afterwards). `demo data seeded` appears only with `SEED_DEMO_DATA=true` (`.env.example` sets it), after the migrations and before listening (recorded from two real runs of the built binary with `PORT=8767` on an empty database, Story 2.6 — the first without the seed, the second with it):

```
{"time":"2026-12-05T13:13:40.373623Z","level":"INFO","msg":"service configured","port":8767,"log_level":"info"}
{"time":"2026-12-05T13:13:40.402767Z","level":"INFO","msg":"migrations applied","applied":5,"db_version":5}
{"time":"2026-12-05T13:13:40.403051Z","level":"INFO","msg":"http server started","addr":"[::]:8767"}
…
{"time":"2026-12-05T13:13:49.33957Z","level":"INFO","msg":"service configured","port":8767,"log_level":"info"}
{"time":"2026-12-05T13:13:49.34563Z","level":"INFO","msg":"migrations applied","applied":0,"db_version":5}
{"time":"2026-12-05T13:13:49.353852Z","level":"INFO","msg":"demo data seeded"}
{"time":"2026-12-05T13:13:49.354048Z","level":"INFO","msg":"http server started","addr":"[::]:8767"}
```

Since Story 3.1 a boot without `WEBHOOK_TOKEN` / `INTERNAL_TOKEN` (the default: `.env.example` leaves both empty) writes two more INFO lines just before `http server started`; the webhook and `/internal/*` routes then answer 404 (real run of the built binary, Story 3.1). With a token set, its line is absent and its routes require `Authorization: Bearer <token>` (how to call and debug them: the [Epic 3 chapter](#epic-3--webhooks)):

```
{"time":"2026-12-06T00:55:29.196462Z","level":"INFO","msg":"webhook routes disabled: WEBHOOK_TOKEN not set"}
{"time":"2026-12-06T00:55:29.196471Z","level":"INFO","msg":"internal routes disabled: INTERNAL_TOKEN not set"}
```

What the database, the migrations and the demo seed do, and what to check when a page is empty, is in the [Epic 2 chapter](#epic-2--read-path-and-database).

`[::]:8767` means "port 8767 on every network interface, IPv4 and IPv6" (with the default `PORT`, `[::]:8000`).

Check it from a second terminal:

```bash
curl -i localhost:8000/health
```

```
HTTP/1.1 200 OK
Content-Type: application/json
Vary: Origin
X-Request-Id: 4e99302d-6b41-4031-a173-407810261d5b
Date: Sat, 05 Dec 2026 07:31:27 GMT
Content-Length: 20

{"status":"healthy"}
```

### Stop the server

Press **Ctrl-C** (SIGINT) or send SIGTERM. The server stops accepting new connections, waits up to 20 seconds for requests that are still running, and exits with code 0:

```
{"time":"2026-12-05T07:42:29.701242Z","level":"INFO","msg":"shutting down"}
{"time":"2026-12-05T07:42:29.701692Z","level":"INFO","msg":"server stopped"}
```

Under `make run`, Ctrl-C also reaches `make` itself, so a clean stop is followed by `make: *** [run] Error 1`. That line comes from `make`, not from the server; the `server stopped` line is what tells you the stop was clean.

A second Ctrl-C during those 20 seconds kills the process immediately. If requests are still running after 20 seconds, the server closes them and exits with code 1 and a `service failed` line whose `err` is `httpapi: shutdown: context deadline exceeded`. **Not verified by hand:** the 20-second case was not reproduced manually. It comes from `internal/httpapi/server.go` and is covered by `TestServeShutdownTimeout`.

*Java comparison:* this is Spring Boot's `server.shutdown=graceful` with `spring.lifecycle.timeout-per-shutdown-phase=20s`.

### Environment variables

| Variable | Default | Allowed values |
|---|---|---|
| `PORT` | `8000` | an integer from 1 to 65535 |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, `error` (any letter case) |
| `ALLOWED_ORIGINS` | `http://localhost:3000` | comma-separated origins, each exactly `http(s)://host[:port]`: no path, no trailing slash, no `*`, no default port (`:80` for http, `:443` for https) |
| `DATABASE_URL` | **required** | PostgreSQL URL of the app pool (Neon: pooled endpoint). `.env.example` points at the compose database `ask` on port 55432 |
| `DATABASE_URL_DIRECT` | **required** | PostgreSQL URL used only by migrations (Neon: unpooled endpoint). Locally the same as `DATABASE_URL` |
| `MIGRATE_ON_START` | `true` | `true` or `false` (any letter case) |
| `NEWS_RETENTION_DAYS` | `7` | an integer from 1 to 3650 (days of 24 h that `GET /news/` looks back) |
| `SEED_DEMO_DATA` | `false` | `true` or `false` (any letter case); `true` writes the demo articles at every start and registers the dev-only `noop` job kind (Story 4.7) |
| `WEBHOOK_TOKEN` | *(unset)* | unset/blank, or at least 32 visible ASCII characters without spaces; unset → the two webhooks are not registered (404). Local tests: a throwaway `openssl rand -hex 32`, never committed |
| `INTERNAL_TOKEN` | *(unset)* | same rules, for `/internal/*` (Epic 4) |
| `TRUSTED_PROXY_HEADER` | *(unset)* | an HTTP header name (stored in canonical form, e.g. `fly-client-ip` → `Fly-Client-Ip`); `X-Forwarded-For` uses its right-most entry. Unset → the TCP peer address is the client IP of the machine-route rate limit |
| `JOB_MAX_DEFERRALS` | `50` | an integer from 1 to 1000; the deferral that reaches this count (by default the 50th) marks the job `dead`, outcome `deferral_limit` (Epic 4) |
| `ANALYSIS_CONCURRENCY` | `2` | an integer from 1 to 4: analysis-lane workers = Claude calls in parallel (the default lane always has 1 worker); anything else fails the boot (Epic 4) |
| `SCHEDULER_ENABLED` | `true` | `true` or `false` (any letter case): run the scheduler's minute loop; `false` = no schedule fires, operate manually through `POST /internal/tick` (Story 4.6); anything else fails the boot (Epic 4) |
| `TICK_MAX_JOBS` | `20` | Integer 1–1000: `POST /internal/tick` stops waiting after this many job results (`stopped_by: max_jobs`); anything else fails the boot (Epic 4) |
| `TICK_MAX_SECONDS` | `240` | Integer 1–600: `POST /internal/tick` stops waiting after this many seconds (`stopped_by: max_seconds`); callers need an HTTP timeout ≥ this + 15 s; anything else fails the boot (Epic 4) |

An unset or empty variable uses the default; a missing required variable stops the process (`config: DATABASE_URL: required, not set`). An invalid value stops the process at boot with one line that names the variable (see [config errors](#config-errors-at-boot)); for the database URLs the value itself is never printed. The token errors never print the value either (`config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)`). Later epics add more variables (Claude); their rows go into this table.

### How `.env` is loaded

`make run` runs `set -a; if [ -f .env ]; then set -e; . ./.env; set +e; fi; set +a; go run ./cmd/ask` (see `LOAD_ENV` in the `Makefile`; `make migrate` and `make migrate-status` load `.env` the same way). This means:

- `.env` is read as a **shell script**. Its values replace variables with the same name that are already set in your shell.
- Write plain `NAME=value` lines. Put quotes around a value that contains spaces.
- **Any** line that fails stops `make run` before Go starts, wherever it is in the file (`set -e`, since Story 2.1): a shell syntax error, or a line the shell runs as a command (for example a value with an unquoted space). Two real examples:

```
# .env line 1 of 2: ALLOWED_ORIGINS=http://a.test http://b.test   (space, no quotes)
./.env: line 1: http://b.test: No such file or directory
make: *** [run] Error 1
```

```
# .env line 2: this is not shell (
./.env: line 2: syntax error near unexpected token `('
make: *** [run] Error 2
```

**A variable in front of `make run` does not override `.env`.** `.env.example` sets all eight variables (`PORT`, `LOG_LEVEL`, `ALLOWED_ORIGINS`, `DATABASE_URL`, `DATABASE_URL_DIRECT`, `MIGRATE_ON_START`, `NEWS_RETENTION_DAYS`, `SEED_DEMO_DATA`), so after `cp .env.example .env`, `PORT=8001 make run` still starts on 8000. To change a value, edit `.env`. For a one-off run, load `.env` yourself and put the override on the `go run` line: `(set -a; . ./.env; set +a; PORT=8001 go run ./cmd/ask)` (checked: `"port":8001`).

### Without `make`

```bash
go run ./cmd/ask                       # does NOT read .env: the URLs must be set in your shell
go build -o /tmp/ask ./cmd/ask && /tmp/ask
go run ./cmd/ask migrate up            # only the migrations, then exit (same as make migrate, without .env)
go run ./cmd/ask migrate status
```

Without `.env` and with nothing exported in the shell, the service stops at once: `{"level":"ERROR","msg":"service failed","err":"config: DATABASE_URL: required, not set"}`.

When `go run` fails, it adds its own line `exit status 1`, and `make` adds `make: *** [run] Error 1` (exit code 2). These two lines come from the tools, not from the service.

---

## 2. Reading logs

### Format

The service writes **one JSON object per line on stdout**. Lines on stderr come from `go`/`make` themselves (or, only after a wiring bug, from Go's default logger when a context carries no logger). `time` is always UTC.

| Field | Meaning |
|---|---|
| `time` | when the line was written (UTC, RFC 3339 with fractions) |
| `level` | `DEBUG`, `INFO`, `WARN` or `ERROR` |
| `msg` | a fixed message, e.g. `http request`. Search by it; our own lines never put variable data in it (net/http's own WARN lines are the exception, see the Epic 1 chapter) |
| other keys | the standard keys below |

Standard keys (defined once in `internal/logx/logx.go`; always use the constants, never string literals):

| Key | Used from | Meaning |
|---|---|---|
| `request_id` | Epic 1 | id of one HTTP request, also returned in the `X-Request-ID` response header |
| `method`, `path`, `status`, `duration_ms` | Epic 1 | the access line of each request |
| `err` | Epic 1 | error text |
| `stack` | Epic 1 | goroutine stack, only on `panic recovered` |
| `port`, `log_level`, `addr` | Epic 1 | boot lines only |
| `applied`, `db_version`, `migration`, `state`, `pending` | Epic 2 | migration lines at boot and from `ask migrate up` / `status` ([Epic 2 chapter](#migrations)) |
| `client_ip` | Epic 3 (machine routes) | the rate-limit key of a request refused on a machine route (`auth rejected: …`, `rate limited`): the IP from `TRUSTED_PROXY_HEADER`, else the TCP peer |
| `job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `schedule` | Epic 4 (job queue) | one background job; `job_id` is a JSON **number**; `attempt` is the run number (`attempts + 1`), except at boot recovery ([Epic 4 log lines](#the-log-lines-1)) |
| `workers`, `next_run_at` | Epic 4 (job queue) | `lane started` (workers of the lane); `lane timer armed` (when the lane timer fires, UTC) |
| `slot`, `last_slot`, `next_slot`, `catch_up`, `schedules` | Epic 4 (scheduler) | a schedule's slot in UTC; `last_slot` `null` = never ran; `catch_up` `true` = earlier missed slots were skipped; `schedules` = how many are registered |
| `purged_themes`, `purged_news`, `purged_jobs` | Epic 4 (housekeeping) | rows deleted by the daily purge, per table |
| `news_id` | Epic 3 (webhooks), Epic 5 (pipeline) | one news article: the article a webhook created, matched as a duplicate or attached an analysis to; later its way through ingest → analysis |
| `source` | Epic 5 (pipeline) | the source of an article or analysis in pipeline lines |
| `model`, `input_tokens`, `output_tokens`, `cost_usd` | Epic 6 (Claude) | one Claude call |

*Java comparison:* `log/slog` is the standard library's SLF4J with a JSON encoder. The logger with `request_id` travels inside `context.Context` (`logx.From(ctx)`), which works like MDC but is passed explicitly instead of living in a thread-local.

### Levels

`LOG_LEVEL` is the minimum level written. At `warn`, a normal start and a healthy request write **nothing** (checked: `LOG_LEVEL=warn` in `.env`, `make run`, one request, stop → empty output; a `LOG_LEVEL=warn make run` prefix loses to the `LOG_LEVEL` line in `.env`). Use `info` (the default) while debugging, or `debug` for internals once later epics add DEBUG lines.

### Filtering with `jq`

Save the output while you work. `make run` errors go to stderr, so stdout stays pure JSON:

```bash
make run | tee -i /tmp/ask.log
```

Use `tee -i` (ignore Ctrl-C). With a plain `tee`, Ctrl-C stops `tee` together with the server, the server's last lines then go to a closed pipe, and Go kills it with SIGPIPE before it can drain: in this check, `shutting down` and `server stopped` were missing from the file in 3 of 3 runs. With `tee -i` they were there every time. The same applies to the `make run 2>&1 | jq …` pipe below: stop the server with `kill <PID>` from another terminal if you need the shutdown lines.

Then, in another terminal:

```bash
# Everything one request did
jq -c 'select(.request_id == "my-id-1")' /tmp/ask.log
```
```
{"time":"2026-12-05T07:31:27.740629Z","level":"INFO","msg":"http request","request_id":"my-id-1","method":"GET","path":"/","status":200,"duration_ms":0}
```

```bash
# Only problems
jq -c 'select(.level == "ERROR" or .level == "WARN")' /tmp/ask.log

# Failed requests, short form
jq -c 'select(.status >= 400) | {time, request_id, method, path, status}' /tmp/ask.log
```
```
{"time":"2026-12-05T07:31:27.748976Z","request_id":"13c7d626-6509-478e-9994-415f66c2a11b","method":"GET","path":"/nope","status":404}
{"time":"2026-12-05T07:31:27.755345Z","request_id":"60234ae5-d6a9-4130-bb74-6ca58350a363","method":"POST","path":"/health","status":405}
{"time":"2026-12-05T07:31:27.761335Z","request_id":"6a46238a-9d60-4d5d-b289-a38ee3e42d47","method":"GET","path":"//health","status":404}
```

A status of **499** means the client gave up before a database-backed answer was ready; see [the read path's log lines](#log-lines-of-ready-and-the-read-endpoints) in the Epic 2 chapter.

```bash
# A readable table: time, level, message, request id, path, status
jq -r '[.time, .level, .msg, (.request_id // "-"), (.path // "-"), (.status // "-" | tostring)] | @tsv' /tmp/ask.log
```
```
2026-12-05T07:31:27.209319Z	INFO	service configured	-	-	-
2026-12-05T07:31:27.210222Z	INFO	http server started	-	-	-
2026-12-05T07:31:27.740629Z	INFO	http request	my-id-1	/	200
2026-12-05T07:31:27.748976Z	INFO	http request	13c7d626-6509-478e-9994-415f66c2a11b	/nope	404
2026-12-05T07:31:27.77776Z	INFO	shutting down	-	-	-
```
(Some rows removed.)

```bash
# Print a recovered panic's stack as normal text
jq -r 'select(.msg == "panic recovered") | .stack' /tmp/ask.log
```

Follow an article the same way with `news_id` (since Epic 3, [webhook lines](#following-one-request_id)), and a job with `job_id` (since Epic 4, [following one job](#following-one-job)). `news_id` is a string, `job_id` a **number** — `select(.job_id == "5")` matches nothing:

```bash
jq -c 'select(.news_id == "<id>")' /tmp/ask.log
jq -c 'select(.job_id == 5)' /tmp/ask.log
```

If the input mixes JSON with other lines (for example `make run 2>&1`), make `jq` skip the non-JSON lines:

```bash
make run 2>&1 | jq -cR 'fromjson? // empty | select(.msg == "http request") | {request_id, path, status}'
```
```
{"request_id":"pipe-1","path":"/health","status":200}
```

Send your own request id to find a request quickly: `curl -H 'X-Request-ID: my-id-1' localhost:8000/`. (curl shows the response header as `X-Request-Id`: Go normalises header names, and HTTP header names are case-insensitive, so both spellings are the same header.) The id is used only if it is 1–64 characters of `A-Z a-z 0-9 . _ -`; otherwise (for example `has space`) the server generates a UUID and returns that instead.

---

## 3. Delve, the Go debugger

Delve (`dlv`) is the Go debugger. VS Code's Go extension uses it too. *Java comparison:* it does what the IntelliJ debugger does over JDWP, but from a command line.

### Install

```bash
go install github.com/go-delve/delve/cmd/dlv@latest   # the outputs below are from v1.27.2
export PATH="$PATH:$(go env GOPATH)/bin"     # add this to ~/.zshrc; go install puts dlv there
dlv version
```
```
Delve Debugger
Version: 1.27.2
Build: $Id: 360e7b2181d3da54115aaee4f569954bca95cfe3 $
```

On macOS, Delve uses Apple's `debugserver`. In this check it worked without extra setup, although `DevToolsSecurity -status` reported "Developer mode is currently disabled". **Not verified:** if `dlv` stops at start-up and seems to hang, macOS may be waiting for a password prompt for developer-tools access. `sudo DevToolsSecurity -enable` turns that prompt off.

### Debug the server

`dlv` does not read `.env`. Load it into the shell first, the same way `make run` does:

```bash
set -a; . ./.env; set +a
dlv debug ./cmd/ask
```

`dlv debug` builds the program without optimisations, starts it paused, and shows a `(dlv)` prompt. Set breakpoints, then `continue`. Checked: with `PORT=8002` in `.env`, the debugged server logged `"port":8002`. The sessions below ran on the default port 8000.

A real session follows. It breaks in the request-id middleware while `curl -H 'X-Request-ID: dlv-demo-1' localhost:8000/health` waits:

```
(dlv) break internal/httpapi/middleware.go:50
Breakpoint 1 set at 0x104e25d0c for github.com/Suthidakhr/ASK/backend-go/internal/httpapi.requestID.func1.1() ./internal/httpapi/middleware.go:50
(dlv) continue
> [Breakpoint 1] github.com/Suthidakhr/ASK/backend-go/internal/httpapi.requestID.func1.1() ./internal/httpapi/middleware.go:50 (hits goroutine(6):1 total:1) (PC: 0x104e25d0c)
    45:				if !validRequestID.MatchString(id) {
    46:					id = uuid.New().String()
    47:				}
    48:				w.Header().Set(headerRequestID, id)
    49:				ctx := logx.NewContext(r.Context(), base.With(logx.KeyRequestID, id))
=>  50:				next.ServeHTTP(w, r.WithContext(ctx))
    51:			})
    52:		}
    53:	}
(dlv) print id
"dlv-demo-1"
(dlv) print r.Method
"GET"
(dlv) print r.URL.Path
"/health"
(dlv) locals
base = ("*log/slog.Logger")(0x76a6346be090)
next = net/http.Handler(net/http.HandlerFunc) github.com/Suthidakhr/ASK/backend-go/internal/httpapi.accessLog.func1
id = "dlv-demo-1"
ctx = context.Context(*context.valueCtx) 0x76a634765460
(dlv) clearall
Breakpoint 1 cleared at 0x104e25d0c for github.com/Suthidakhr/ASK/backend-go/internal/httpapi.requestID.func1.1() ./internal/httpapi/middleware.go:50
(dlv) continue
```

After the last `continue`, curl received its `200 {"status":"healthy"}`, and the access line showed the pause: `"duration_ms":25`.

You can also break on a function by name. `stack` then shows the whole middleware chain (real output, cut after frame 12):

```
(dlv) break httpapi.handleHealth
Breakpoint 1 set at 0x102a939fc for github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleHealth() ./internal/httpapi/health.go:23
(dlv) continue
> [Breakpoint 1] github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleHealth() ./internal/httpapi/health.go:23 (hits goroutine(36):1 total:1) (PC: 0x102a939fc)
(dlv) stack
 0  0x0000000102a939fc in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleHealth
    at ./internal/httpapi/health.go:23
 1  0x0000000102a56670 in net/http.HandlerFunc.ServeHTTP
    at $GOROOT/src/net/http/server.go:2362
 2  0x0000000102a58d50 in net/http.(*ServeMux).ServeHTTP
    at $GOROOT/src/net/http/server.go:2927
 3  0x0000000102a94e40 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.router.ServeHTTP
    at ./internal/httpapi/server.go:42
 4  0x0000000102a96258 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.limitBody.func1
    at ./internal/httpapi/middleware.go:124
 6  0x0000000102a933d4 in github.com/rs/cors.(*Cors).Handler.func1
    at $GOMODCACHE/github.com/rs/cors@v1.11.1/cors.go:289
 8  0x0000000102a960f0 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.recoverPanic.func1
    at ./internal/httpapi/middleware.go:80
10  0x0000000102a95efc in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.accessLog.func1
    at ./internal/httpapi/middleware.go:63
12  0x0000000102a95d48 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.requestID.func1.1
    at ./internal/httpapi/middleware.go:50
(source listing after the breakpoint line, the `net/http.HandlerFunc.ServeHTTP` frames 5, 7, 9, 11 and frames 13–17 removed)
(dlv) goroutines -with user
  Goroutine 1 - User: ./internal/httpapi/server.go:95 github.com/Suthidakhr/ASK/backend-go/internal/httpapi.Serve (0x102a95550) [select]
  Goroutine 33 - User: $GOROOT/src/runtime/sigqueue.go:149 os/signal.signal_recv (0x10277e240) (thread 3417310)
  Goroutine 34 - User: $GOROOT/src/os/signal/signal.go:304 os/signal.NotifyContext.func1 (0x102903fb4) [select]
  Goroutine 35 - User: $GOROOT/src/net/fd_unix.go:149 net.(*netFD).accept (0x1028dc538) [IO wait]
* Goroutine 36 - User: ./internal/httpapi/health.go:23 github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleHealth (0x102a939fc) (thread 3417309)
  Goroutine 37 - User: $GOROOT/src/net/fd_posix.go:68 net.(*netFD).Read (0x1028db52c) (thread 3417308)
[6 goroutines]
```

Read the goroutine list like a thread dump. Goroutine 1 is `main`, waiting in `Serve`. Goroutine 35 is the listener waiting in `accept`. `*` marks the goroutine you are stopped in, which is one goroutine per connection.

`handleHealth`'s parameters are named `_` (unused), so there is nothing to `print` there. Break in the middleware when you want to see the request.

### Commands you will use

| Command | What it does | IntelliJ equivalent |
|---|---|---|
| `break <file>:<line>` / `break <pkg>.<Func>` (short `b`) | set a breakpoint, e.g. `b internal/httpapi/middleware.go:50`, `b httpapi.handleHealth` | click the gutter |
| `condition <n> <expr>` | stop only when `expr` is true, e.g. `condition 1 raw == "abc"` | conditional breakpoint |
| `breakpoints` (`bp`), `clear <n>`, `clearall` | list / remove breakpoints | Breakpoints view |
| `continue` (`c`) | run to the next breakpoint | Resume (F9) |
| `next` (`n`), `step` (`s`), `stepout` (`so`) | step over / into / out | F8 / F7 / Shift-F8 |
| `print <expr>` (`p`) | evaluate, e.g. `p r.URL.Path`, `p len(origins)` | Evaluate expression |
| `locals`, `args` | local variables / function arguments | Variables view |
| `stack` (`bt`) | call stack of the current goroutine | Frames |
| `goroutines`, `goroutines -with user`, `goroutine <n>` | list goroutines / only ours / switch to one | Threads view, thread dump |
| `restart` (`r`), `exit` (`q`) | rebuild-free restart / quit (asks whether to kill the program) | Rerun / Stop |

In a terminal, Delve sends long output (for example a big `print`) to a pager. Press `q` to return to the prompt.

**A paused server is still a server.** While you sit on a breakpoint, the client waits. `http.Server` has `WriteTimeout: 30s`, so a request paused longer than about 30 seconds may lose its response even after you continue. **Not verified:** the 30-second case was not tried; it follows from `internal/httpapi/server.go`.

### Headless mode (a second terminal, or an IDE)

This is how the sessions above were recorded. Delve runs the program and listens, and a client connects:

```bash
# terminal 1 (after loading .env)
dlv debug ./cmd/ask --headless --listen=127.0.0.1:2345 --api-version=2 --accept-multiclient
# terminal 2
dlv connect 127.0.0.1:2345
```

Add `--continue` to terminal 1 to start running at once instead of paused. `dlv connect --init cmds.txt` runs a file of Delve commands first.

On Apple silicon, `--log` prints many `Could not read register z0 … protocol error E97` lines. They are harmless (registers Delve cannot read) and do not appear without `--log`.

### VS Code

`backend-go/.vscode/launch.json` has two configurations. Open the **`backend-go` folder** (not the repo root) in VS Code with the Go extension installed, then use Run and Debug (Ctrl-Shift-D / Cmd-Shift-D):

| Configuration | What it does |
|---|---|
| **Run server** | Debugs `./cmd/ask` with the variables from `backend-go/.env` (`envFile`). Create `.env` first (`cp .env.example .env`). |
| **Debug current test** | Debugs the tests of the package of the file that is open. Select the test function's name (for example `TestRoutes`) before starting, so only that test runs (`-test.run <selection>`). With nothing selected, every test in that package runs. |

Set breakpoints by clicking the gutter, as in IntelliJ. VS Code also shows "debug test" links above every `func TestXxx`; those links use the Go extension's own settings (`go.testFlags`, `go.testEnvFile`), not the configurations in `launch.json`.

Differences from `make run`: `envFile` reads plain `NAME=value` lines and is not run as a shell script, so keep `.env` simple. To debug the offline spike tests, add `"buildFlags": "-tags=spike"` **and** `"env": {"ANTHROPIC_API_KEY": "", "SPIKE_MODEL": ""}` to a copy of "Debug current test". VS Code inherits your shell's environment, and with nothing selected every test in the package runs, including `TestSpikeLive`; the empty values make it skip instead of making a billed call (D-080).

**Not verified:** VS Code was not available where this guide was checked. The JSON is valid, and the same Delve features work from the command line as shown above. The two configurations themselves were not run. If VS Code reports that it cannot load the env file, `.env` is missing. (Tracked as DW-23 until the owner has run both.)

---

## 4. Running one test

```bash
go test ./internal/config -run TestLoadDefaultsAndOverrides -v
```

- `./internal/config` is the package (a directory). `./...` means every package below the current directory.
- `-run` takes a **regular expression** matched against test names. Subtests use `Parent/child`, and spaces in subtest names become `_`:

```bash
go test ./internal/config -run 'TestLoadRejectsInvalidValues/port_not_a_number' -v -count=1
```
```
=== RUN   TestLoadRejectsInvalidValues
=== PAUSE TestLoadRejectsInvalidValues
=== CONT  TestLoadRejectsInvalidValues
=== RUN   TestLoadRejectsInvalidValues/port_not_a_number
=== PAUSE TestLoadRejectsInvalidValues/port_not_a_number
=== CONT  TestLoadRejectsInvalidValues/port_not_a_number
--- PASS: TestLoadRejectsInvalidValues (0.00s)
    --- PASS: TestLoadRejectsInvalidValues/port_not_a_number (0.00s)
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/config	0.198s
```

- A pattern that matches nothing is **not** an error. Watch for `[no tests to run]` (with `-v` you also get the first two lines):

```
testing: warning: no tests to run
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/httpapi	0.382s [no tests to run]
```

- `-count=1` turns off the test-result cache. Without it, an unchanged package prints `(cached)` and does not run again:

```
ok  	github.com/Suthidakhr/ASK/backend-go/internal/config	0.757s
ok  	github.com/Suthidakhr/ASK/backend-go/internal/config	(cached)
```

- `-race` adds the data-race detector (see [section 6](#go-test--race)). CI always uses it.
- `-v` prints each test's name and its `t.Log` output.

The exact CI checks, locally (`make lint` needs golangci-lint **v2.15.0**, the version CI pins; see `backend-go/README.md`):

```bash
test -z "$(gofmt -l .)" && go vet ./... && make lint && go test -race -count=1 ./...
```

*Java comparison:* `-run` is Maven's `-Dtest=Class#method`, and the package plays the role of the test class.

### Parity tests

The parity tests (`TestContractParity`, `TestContractParityWithDatabase`) compare v2 with the recorded v1 responses. How they work and how to read a failure is in the Epic 2 chapter, [Parity tests: reading a failure](#parity-tests-reading-a-failure).

### Build tags

Some test files compile only with a tag. The Story 1.4 spike starts with `//go:build spike`. Without `-tags spike`, Go sees no files in that package:

```
$ go test -count=1 ./internal/ai
# github.com/Suthidakhr/ASK/backend-go/internal/ai
package github.com/Suthidakhr/ASK/backend-go/internal/ai: build constraints exclude all Go files in …/backend-go/internal/ai
FAIL	github.com/Suthidakhr/ASK/backend-go/internal/ai [setup failed]
FAIL
```

From Epic 2, integration tests use `-tags integration` and need PostgreSQL (`docker compose up -d --wait db`) plus `TEST_DATABASE_URL`. `make test-integration` sets it to the compose test database and runs everything one package at a time; for one test:

```bash
TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_test?sslmode=disable' \
  go test -tags integration -count=1 ./internal/store -run TestWithTx -v
```

Without `TEST_DATABASE_URL`, an integration test fails instead of skipping, so a missing database is never mistaken for a pass:

```
--- FAIL: TestWithTxRollsBackOnError (0.00s)
    tx_test.go:68: TEST_DATABASE_URL is not set; run `make test-integration` (see README)
```

### Debug one test with Delve

Arguments after `--` go to the test binary, so `-run` becomes `-test.run`:

```bash
dlv test ./internal/config -- -test.run TestLoadRejectsInvalidValues -test.v
```

Real session with a conditional breakpoint:

```
(dlv) break config.parsePort
Breakpoint 1 set at 0x103064560 for github.com/Suthidakhr/ASK/backend-go/internal/config.parsePort() ./internal/config/config.go:63
(dlv) condition 1 raw == "abc"
(dlv) continue
> [Breakpoint 1] github.com/Suthidakhr/ASK/backend-go/internal/config.parsePort() ./internal/config/config.go:63 (hits goroutine(37):1 total:1) (PC: 0x103064560)
=>  63:	func parsePort(raw string) (int, error) {
(source listing shortened)
(dlv) print raw
"abc"
(dlv) stack
0  0x0000000103064560 in github.com/Suthidakhr/ASK/backend-go/internal/config.parsePort
   at ./internal/config/config.go:63
1  0x0000000103064054 in github.com/Suthidakhr/ASK/backend-go/internal/config.load
   at ./internal/config/config.go:42
2  0x00000001030699a4 in github.com/Suthidakhr/ASK/backend-go/internal/config.TestLoadRejectsInvalidValues.func1
   at ./internal/config/config_test.go:57
3  0x0000000102ed0a70 in testing.tRunner
   at $GOROOT/src/testing/testing.go:2195
```

Other packages work the same way, for example `dlv test ./internal/service -- -test.run 'TestBriefTodayIsTheBangkokDate/2026-06-21T18:30:00Z'` with `break service.bangkokDate` (session in the [Epic 2 chapter](#how-a-read-request-flows-handler--service--store--sql)).

---

## 5. Reading a Go stack trace and a panic

A **panic** is Go's crash: a nil pointer, an index out of range, a write to a nil map, or an explicit `panic(...)`. What happens next depends on where it happens:

| Where | What happens |
|---|---|
| inside an HTTP handler (anything below the recover middleware) | recovered: one `panic recovered` ERROR line with the stack, the client gets 500, the server keeps running ([Epic 1 chapter](#provoke-and-read-a-recovered-panic)) |
| in any other goroutine (a background worker, a goroutine started by a handler, `main`) | **the whole process exits** with code 2 and prints the stack to stderr |

So every goroutine you start must handle its own panics. The job queue has its own recover wrapper around each job (`jobs.(*Runner).call`): a panicking handler logs ERROR `job handler panicked` with its `stack`, and the job is retried ([the worker loop](#the-worker-loop)).

### An unrecovered panic

A real crash. This is a scratch program, not repository code: a goroutine writes to a nil map.

```go
type job struct{ payload map[string]string }

func worker(j *job) {
	j.payload["status"] = "done"          // line 11
}

func main() {
	var j job
	go worker(&j)                         // line 16
	time.Sleep(time.Second)
}
```

```
panic: assignment to entry in nil map

goroutine 19 [running]:
main.worker(...)
	/…/crash/main.go:11
created by main.main in goroutine 1
	/…/crash/main.go:16 +0x78
exit status 2
```

How to read it:

1. **`panic: …`**: the cause. A nil pointer reads `panic: runtime error: invalid memory address or nil pointer dereference`.
2. **`goroutine 19 [running]:`**: the goroutine that panicked and its state. Other states you will see in dumps include `[select]`, `[IO wait]`, `[chan receive]` and `[sleep]`.
3. **Frames, newest first.** Each frame is two lines: the function, then `file:line +0xNN`. The `+0xNN` is the byte offset in the compiled function and can be ignored. `(...)` means the function was inlined. Hex values in parentheses are argument words; ignore them.
4. **`created by main.main in goroutine 1`**: which code started this goroutine, and where. This line is the way back to the caller, because each goroutine has its own stack and the parent's frames are not in it.
5. Find the **first frame in our module** (`github.com/Suthidakhr/ASK/backend-go/…` or a path under `backend-go/`). Frames in `runtime/`, `net/http/` and other libraries are usually just the route to your code.

*Java comparison:* a stack trace is the same idea, but per goroutine. There is no `Caused by:` chain; the cause chain lives in the error text (`config: PORT: …`), built with `fmt.Errorf("…: %w", err)`.

### A recovered panic's `stack` field

The `stack` in a `panic recovered` line is printed by `runtime/debug.Stack()` from inside the recover middleware. It therefore starts with three frames that are not the bug: `runtime/debug.Stack`, `httpapi.reportPanic` and `panic(...)`. The fourth frame is where the panic happened. See the [Epic 1 chapter](#provoke-and-read-a-recovered-panic) for a full example.

`GOTRACEBACK=all` (an environment variable) makes a crash print every goroutine, not only the one that panicked. For a process that **hangs** instead of crashing, send SIGQUIT (`kill -QUIT <PID>`, or Ctrl-\ in its terminal): Go prints every goroutine's stack to stderr, like `jstack`, but then exits with code 2 (checked with a scratch program), so do it only when you are ready to restart.

---

## 6. Go-vs-Java gotchas

The outputs in this section come from small scratch programs run with Go 1.27.4.

### Errors are values, not exceptions

A function that can fail returns `(result, error)`, and the caller checks `if err != nil` right there. Nothing is thrown, so a forgotten check fails silently (the `errcheck` linter catches most of these). Add context with `fmt.Errorf("store: insert news %s: %w", id, err)` and test with `errors.Is` / `errors.As`. *Java comparison:* it is like every method declaring a checked exception, except that the compiler does not force you to handle it; `%w` wrapping is the `cause` chain.

`panic` is not a substitute for `throw`. It is for bugs, and only the HTTP middleware (and later the job runner) recovers it.

### A nil pointer inside an interface is not nil

```go
type NotFoundError struct{ ID string }
func (e *NotFoundError) Error() string { return "not found: " + e.ID }

func find(id string) error {
	var err *NotFoundError       // a nil pointer
	if id == "x" { err = &NotFoundError{ID: id} }
	return err                   // BUG: an interface holding (type=*NotFoundError, value=nil)
}

err := find("ok")
fmt.Println("err == nil:", err == nil)
var nf *NotFoundError
fmt.Println("errors.As:", errors.As(err, &nf), "nf == nil:", nf == nil)
```
```
err == nil: false
errors.As: true nf == nil: true
```

The caller sees a non-nil error that holds a nil pointer. The fix is to `return nil` explicitly on success, and never to return a typed nil pointer as an `error`. *Java comparison:* Java has one kind of `null`. In Go, an interface is a (type, value) pair, and it is nil only when both parts are nil.

### `defer` runs at function exit, last-in first-out

```go
for i := 1; i <= 3; i++ { defer fmt.Println("defer", i) }
fmt.Println("body done")
```
```
body done
defer 3
defer 2
defer 1
```

`defer` runs when the **function** returns, not at the end of a block or a loop iteration. A `defer rows.Close()` inside a loop therefore keeps every result set open until the function ends. *Java comparison:* like nested `try/finally` blocks that close in reverse order, but scoped to the whole function.

### Goroutine leaks and `context.Context`

A goroutine that waits forever (on a channel nobody writes, or a request with no timeout) is never collected. It keeps its memory and shows up in every goroutine dump. The rule in this code base: every I/O function takes `ctx context.Context` as its first parameter and returns when `ctx.Done()` closes, and only `main`/the server/the worker pool start goroutines. To find a leak, use `goroutines -with user` in Delve, or count goroutines before and after in a test; the Epic 4 chapter has a real [goroutine inventory and a before/after check](#goroutine-dumps-sigquit-and-delve). *Java comparison:* `ctx` is a cancellation signal plus a deadline, like a `Future` you can cancel; but unlike `cancel(true)` it never interrupts anything, so the callee must check `ctx.Done()` itself.

### Loop variables are per-iteration since Go 1.22

```go
var prints []func()
for i := 0; i < 3; i++ {
	prints = append(prints, func() { fmt.Print(i, " ") })
}
for _, p := range prints { p() }
```
```
0 1 2
```

Each closure has its own `i` (Go 1.22+). Before Go 1.22 this printed `3 3 3`, and older blog posts and Stack Overflow answers still "fix" it with `i := i`. That line is no longer needed (`go.mod` says `go 1.27`). *Java comparison:* Java would not compile this (a lambda cannot capture the changing `i`); Go 1.22+ behaves as if you had copied `i` into an effectively-final local inside the loop.

### `go test -race`

```go
func TestCounter(t *testing.T) {
	count := 0
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() { // line 13
			defer wg.Done()
			count++ // line 15
		}()
	}
	wg.Wait()
	if count != 2 { t.Fatalf("count = %d", count) }
}
```

Without `-race` this test **passed** (`ok example.com/gotchas 0.403s`). With `-race`:

```
==================
WARNING: DATA RACE
Read at 0x00c000196178 by goroutine 8:
  example.com/gotchas.TestCounter.func1()
      <dir>/race_test.go:15 +0x68

Previous write at 0x00c000196178 by goroutine 9:
  example.com/gotchas.TestCounter.func1()
      <dir>/race_test.go:15 +0x78

Goroutine 8 (running) created at:
  example.com/gotchas.TestCounter()
      <dir>/race_test.go:13 +0x70
…
==================
--- FAIL: TestCounter (0.00s)
    testing.go:1867: race detected during execution of test
FAIL
```

Read it as: two goroutines touched the same memory at `race_test.go:15`, and both were started at line 13. Fix it with a `sync.Mutex`, an atomic, or a channel. The detector only finds races that actually happen during the run, which is why CI always uses `-race`. *Java comparison:* Java has no built-in equivalent; it is like running the tests under a thread-sanitizer that reports unsynchronised access to shared fields.

---

## 7. Epic chapters

One chapter per v2 epic, written in the last story of that epic. Each chapter covers the new code paths, the log lines they write, and common failures with how to diagnose them.

### Epic 1 — Go service foundation

**What exists after Epic 1** (`backend-go/`):

| Package | Role |
|---|---|
| `cmd/ask` | `main`: load config → build logger → listen → serve until a signal. Wiring only |
| `internal/config` | reads and checks `PORT`, `LOG_LEVEL`, `ALLOWED_ORIGINS`; redacts secret-looking names when printed |
| `internal/logx` | the JSON logger, the standard log keys, logger-in-context (`With`, `From`) |
| `internal/httpapi` | routes (`GET /`, `GET /health`), middleware, JSON responses, server timeouts, graceful shutdown |
| `internal/clock` | injectable `Clock` and `clock.Bangkok` (not used by the server until Epic 2) |
| `internal/ai` | only the Story 1.4 spike test (`-tags spike`) |
| `scripts/`, `testdata/contract/` | the Story 1.5 v1 fixture recorder and its 49 recorded responses |

#### How a request flows

`NewHandler` in `internal/httpapi/server.go` wraps the router in the middleware chain from `internal/httpapi/middleware.go`. A request passes through each layer in this order:

```
client
  │
  ▼
requestID     reads/creates X-Request-ID, sets it on the response, puts a logger with request_id into ctx
  ▼
accessLog     starts a timer; after the handler returns (deferred, so also after a panic) writes the "http request" line
  ▼
recoverPanic  turns a panic below it into one "panic recovered" line + 500 {"detail":"Internal Server Error"}
  ▼
CORS          rs/cors: adds Access-Control-* headers for allowed origins, answers preflight OPTIONS with 204
  ▼
limitBody     caps any request body at 1 MiB
  ▼
router        unclean path (//health, /a/../health) → 404 JSON; unknown path → 404 JSON; wrong method → 405 JSON + Allow
  ▼
ServeMux → handleRoot (GET /), handleHealth (GET /health) or redirectTo (GET /health/ → 307 /health) → writeJSON
```

*Java comparisons:* the chain is a servlet `Filter` chain (`chain()` is the `FilterRegistrationBean` order), and `mux.HandleFunc("GET /health", …)` is `@GetMapping("/health")`. `recoverPanic` is a catch-all `@ControllerAdvice` for `RuntimeException`.

Order matters. `accessLog` sits outside `recoverPanic`, so the access line sees the 500 that recover wrote. CORS sits outside the router, so a preflight never reaches the 405 logic. `GET` routes also answer `HEAD`. There is deliberately **no catch-all `/` route**, because one would stop ServeMux from ever answering 405 (D-123).

Where to put a breakpoint: `internal/httpapi/middleware.go:50` (every request, with `id` and `r` in scope; see [section 3](#debug-the-server)), `server.go` `router.ServeHTTP` (404/405 decisions), or the handler in `health.go`.

#### The exact log lines for `/` and `/health`

Each request writes **one** INFO line after it finishes. Real output from `make run` and these curl calls:

```bash
curl -i localhost:8000/health
curl -i -H 'X-Request-ID: my-id-1' localhost:8000/
curl -i localhost:8000/nope
curl -i -X POST localhost:8000/health
curl -i localhost:8000//health
```

```
{"time":"2026-12-05T07:31:27.731077Z","level":"INFO","msg":"http request","request_id":"4e99302d-6b41-4031-a173-407810261d5b","method":"GET","path":"/health","status":200,"duration_ms":0}
{"time":"2026-12-05T07:31:27.740629Z","level":"INFO","msg":"http request","request_id":"my-id-1","method":"GET","path":"/","status":200,"duration_ms":0}
{"time":"2026-12-05T07:31:27.748976Z","level":"INFO","msg":"http request","request_id":"13c7d626-6509-478e-9994-415f66c2a11b","method":"GET","path":"/nope","status":404,"duration_ms":0}
{"time":"2026-12-05T07:31:27.755345Z","level":"INFO","msg":"http request","request_id":"60234ae5-d6a9-4130-bb74-6ca58350a363","method":"POST","path":"/health","status":405,"duration_ms":0}
{"time":"2026-12-05T07:31:27.761335Z","level":"INFO","msg":"http request","request_id":"6a46238a-9d60-4d5d-b289-a38ee3e42d47","method":"GET","path":"//health","status":404,"duration_ms":0}
```

The response bodies, in the same order: `{"status":"healthy"}`, `{"service":"ASK API","version":"2.0.0","status":"ok"}`, `{"detail":"Not Found"}`, `{"detail":"Method Not Allowed"}` with header `Allow: GET, HEAD`, and `{"detail":"Not Found"}`. Every response carries `X-Request-Id`, the same value as `request_id` in the log line. `duration_ms` is whole milliseconds, so fast requests show `0`.

CORS, from the same run:

```bash
curl -i -H 'Origin: http://localhost:3000' localhost:8000/health
```
```
HTTP/1.1 200 OK
Access-Control-Allow-Credentials: true
Access-Control-Allow-Origin: http://localhost:3000
Content-Type: application/json
Vary: Origin
…
```

With `Origin: http://evil.test`, the response is the same 200 but without the `Access-Control-*` headers, and the browser blocks it. A preflight (`curl -i -X OPTIONS -H 'Origin: http://localhost:3000' -H 'Access-Control-Request-Method: GET' localhost:8000/health`) gets `204 No Content` with `Access-Control-Allow-Methods: GET`, and its log line shows `"method":"OPTIONS","path":"/health","status":204`.

All Epic 1 lines:

| `msg` | Level | When | Keys |
|---|---|---|---|
| `service configured` | INFO | config loaded | `port`, `log_level` |
| `http server started` | INFO | listening | `addr` |
| `http request` | INFO | after every request | `request_id`, `method`, `path`, `status`, `duration_ms` |
| `response encode failed` | ERROR | a response value could not be JSON-encoded (e.g. NaN); the client got the generic 500 (Story 2.2, DW-5) | `request_id`, `err` |
| `panic recovered` | ERROR | a handler panicked | `request_id`, `err`, `stack` |
| `shutting down` | INFO | SIGINT/SIGTERM received | — |
| `server stopped` | INFO | clean stop, exit 0 | — |
| `service failed` | ERROR | bad config, port in use, or drain over 20 s; exit 1 | `err` |

Net/http's own internal errors (for example a malformed request on a connection) also go through the logger at WARN, with net/http's free-text `msg` (`ErrorLog` in `internal/httpapi/server.go`). **Not verified:** no such line was provoked.

#### Provoke and read a recovered panic

There is no panic route in the code, and there must not be one. To see a recovered panic, create a **throwaway** test file, run it, then **delete it**. Save this as `internal/httpapi/scratch_panic_test.go`:

```go
package httpapi

import (
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type article struct{ Title string }

func handleBoom(w http.ResponseWriter, r *http.Request) {
	var a *article // nil pointer
	writeJSON(w, r, http.StatusOK, a.Title)
}

func TestScratchPanic(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /boom", handleBoom)
	h := chain(logx.New(os.Stdout, slog.LevelInfo), []string{"http://localhost:3000"}, mux)
	srv := httptest.NewServer(h)
	defer srv.Close()

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/boom", nil)
	req.Header.Set("X-Request-ID", "panic-demo-1")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	fmt.Println("client got:", resp.Status, string(body))
}
```

```bash
go test ./internal/httpapi -run TestScratchPanic -count=1 -v
rm internal/httpapi/scratch_panic_test.go
```

Output (the `stack` value is shortened here and shown in full below):

```
=== RUN   TestScratchPanic
{"time":"2026-12-05T07:40:41.037117Z","level":"ERROR","msg":"panic recovered","request_id":"panic-demo-1","err":"runtime error: invalid memory address or nil pointer dereference","stack":"goroutine 39 [running]:\nruntime/debug.Stack()\n\t…"}
{"time":"2026-12-05T07:40:41.037509Z","level":"INFO","msg":"http request","request_id":"panic-demo-1","method":"GET","path":"/boom","status":500,"duration_ms":0}
client got: 500 Internal Server Error {"detail":"Internal Server Error"}
--- PASS: TestScratchPanic (0.00s)
PASS
```

The stack, printed with `jq -r .stack`:

```
goroutine 39 [running]:
runtime/debug.Stack()
	$GOROOT/src/runtime/debug/stack.go:26 +0x64
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.reportPanic(0x6d71a1f14040, 0x6d71a1f4e000)
	backend-go/internal/httpapi/middleware.go:97 +0x114
panic({0x104b2e770?, 0x104be0fa0?})
	$GOROOT/src/runtime/panic.go:859 +0x120
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleBoom({0x104b8cfe8, 0x6d71a1f14040}, 0x1046a4582?)
	backend-go/internal/httpapi/scratch_panic_test.go:19 +0x24
net/http.HandlerFunc.ServeHTTP(0x6d71a1fd00c0?, {0x104b8cfe8?, 0x6d71a1f14040?}, 0x1046477ac?)
	$GOROOT/src/net/http/server.go:2362 +0x38
net/http.(*ServeMux).ServeHTTP(0x104b8cfe8?, {0x104b8cfe8, 0x6d71a1f14040}, 0x6d71a1f4e000)
	$GOROOT/src/net/http/server.go:2927 +0x194
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.limitBody.func1({0x104b8cfe8?, 0x6d71a1f14040?}, 0x6d71a1f4e000?)
	backend-go/internal/httpapi/middleware.go:124 +0x9c
…
github.com/rs/cors.(*Cors).Handler.func1({0x104b8cfe8, 0x6d71a1f14040}, 0x6d71a1f4e000)
	$GOMODCACHE/github.com/rs/cors@v1.11.1/cors.go:289 +0x15c
…
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.recoverPanic.func1({0x104b8cfe8, 0x6d71a1f14020}, 0x6d71a1f4e000)
	backend-go/internal/httpapi/middleware.go:80 +0xb8
…
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.accessLog.func1({0x104b8d288, 0x6d71a1f3a000}, 0x6d71a1f4e000)
	backend-go/internal/httpapi/middleware.go:63 +0xdc
…
github.com/Suthidakhr/ASK/backend-go/internal/httpapi.requestID.func1.func1({0x104b8d288, 0x6d71a1f3a000}, 0x6d71a20088c0)
	backend-go/internal/httpapi/middleware.go:50 +0x164
…
net/http.(*conn).serve(0x6d71a1fe2510, {0x104b8e2a0, 0x6d71a1ea2120})
	$GOROOT/src/net/http/server.go:2161 +0x5a0
created by net/http.(*Server).Serve in goroutine 37
	$GOROOT/src/net/http/server.go:3608 +0x3e8
```

(`…` marks removed `net/http.HandlerFunc.ServeHTTP` frames, which sit between every pair of middleware layers.)

Reading it:

- Skip the first three frames (`debug.Stack`, `reportPanic`, `panic`). They are the recovery itself.
- Frame 4 is the bug: `handleBoom` at `scratch_panic_test.go:19`, the `a.Title` line. The `err` field says why: a nil pointer.
- Below it, the middleware chain appears **in reverse order** (innermost first): `limitBody` → CORS → `recoverPanic` → `accessLog` → `requestID`. This matches the diagram above. There is no `router` frame only because the scratch test passes its own `mux` to `chain()`; in the real server (Delve `stack` in section 3) `router.ServeHTTP` sits between `limitBody` and `ServeMux`. The same closure is named `requestID.func1.func1` here and `requestID.func1.1` in Delve; both mean "the function inside the function inside `requestID`".
- `created by net/http.(*Server).Serve` shows that the goroutine is net/http's goroutine for this one connection.
- Join the ERROR line and the `http request` line on `request_id`. In production, the client's `X-Request-Id` response header gives you that id.

**A panic after the response has started.** If a handler has already sent the status line (for example `w.WriteHeader(200)` and part of the body) and then panics, a clean 500 is impossible. The middleware logs `panic recovered` and then **aborts the connection** (D-131). This was checked with a second throwaway handler that wrote `{"partial":` and then called `panic("late failure")`:

- curl: `curl: (52) Empty reply from server`
- Go's `http.Client`: `Get "http://127.0.0.1:61111/late": EOF`
- the log: `panic recovered` with `"err":"late failure"`, then the access line with **`"status":200`**, because the handler had already called `WriteHeader(200)`. net/http had only buffered that response; the abort threw it away, which is why the clients received nothing at all. A 200 next to a `panic recovered` with the same `request_id` means "aborted mid-response".
- Go's `http.Client` retried the GET once by itself, so the same `request_id` appeared in **two** `panic recovered` lines. Duplicate lines for one id can be a client retry, not a server loop.

#### Config errors at boot

An invalid value stops the process before it listens: one ERROR line, then exit code 1. The line names the variable and the bad value — except for secrets, whose errors name only the variable: `DATABASE_URL` and `DATABASE_URL_DIRECT` can only fail as `required, not set`, and the `WEBHOOK_TOKEN` / `INTERNAL_TOKEN` errors end with `(value not shown)` (D-152, D-217). Real output (`env <VAR>=<value> go run ./cmd/ask`; the `exit status 1` line comes from `go run`):

| Input | Line |
|---|---|
| `PORT=abc` | `{"time":"…","level":"ERROR","msg":"service failed","err":"config: PORT: must be an integer from 1 to 65535, got \"abc\""}` |
| `PORT=70000` | `… "err":"config: PORT: must be an integer from 1 to 65535, got \"70000\""}` |
| `LOG_LEVEL=verbose` | `… "err":"config: LOG_LEVEL: must be one of debug, info, warn, error, got \"verbose\""}` |
| `ALLOWED_ORIGINS=http://localhost:3000/` | `… "err":"config: ALLOWED_ORIGINS: \"http://localhost:3000/\" is not an origin (want http(s)://host[:port], no path, no trailing slash, no wildcard)"}` |
| `ALLOWED_ORIGINS=*` | `… "err":"config: ALLOWED_ORIGINS: \"*\" is not an origin (…)"}` |
| `ALLOWED_ORIGINS=localhost:3000` | `… "err":"config: ALLOWED_ORIGINS: \"localhost:3000\" is not an origin (…)"}` |
| `ALLOWED_ORIGINS=http://localhost:80` | `… "err":"config: ALLOWED_ORIGINS: \"http://localhost:80\" is not an origin (…)"}` |

Through `make run`, the same line is followed by `exit status 1` and `make: *** [run] Error 1`. To provoke it that way, put the bad value in `.env`: a `PORT=abc make run` prefix is overridden by the `PORT` line in `.env`.

How to diagnose: the text after `config:` is the variable name. Check it in `.env` **and** in your shell (`echo "$PORT"`), because `.env` wins over the shell for names it sets. There is no `service configured` line before the error, because config is checked first.

#### Run the spike test (Story 1.4)

`internal/ai/spike_test.go` documents the chosen Claude structured-output request shape (Path A, D-136). It compiles only with `-tags spike`, so `make test` and CI never build it.

**Offline tests: free, no key, no network.** They use a local fake server. Unset the key variables so that a key in your shell can never be used:

```bash
env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -race -count=1 -v -run 'TestSpike[^L]' ./internal/ai
```
```
=== RUN   TestSpikePathARequestShape
--- PASS: TestSpikePathARequestShape (0.01s)
=== RUN   TestSpikeZeroOutputConfigOmitted
--- PASS: TestSpikeZeroOutputConfigOmitted (0.00s)
=== RUN   TestSpikeClientIgnoresEnv
--- PASS: TestSpikeClientIgnoresEnv (0.00s)
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/ai	1.518s
```

Without both variables, the live test skips:

```bash
env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai
```
```
=== RUN   TestSpikeLive
    spike_test.go:385: live spike skipped: set both ANTHROPIC_API_KEY and SPIKE_MODEL to make one real, billed call (owner only, D-080)
--- SKIP: TestSpikeLive (0.00s)
PASS
```

**Live test: owner only, makes one real, billed Claude call** (a tiny prompt, `max_tokens` 1024, no retries, 60 s timeout):

```bash
ANTHROPIC_API_KEY=<test key> SPIKE_MODEL=<model id> \
  go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai
```

**Not verified:** the live call has never been run (DW-18). According to the code, a pass prints two `t.Logf` lines, `model=… stop_reason=end_turn input_tokens=… output_tokens=…` and `parsed structured result: {Sentiment:… Summary:…}`. Failures and what they mean:

| Failure text | Meaning |
|---|---|
| `live call failed: …` with HTTP 400 mentioning `output_config` | the API refused Path A: revisit D-136 before any Epic 6 code |
| `live call failed: …` with HTTP 401 | key problem; the SDK sends the key as `Authorization: Bearer` (D-138): check the key, then D-138 |
| `stop_reason max_tokens: …` | the 1024-token cap was hit (thinking counts against it); not a Path A rejection |
| `stop_reason "…", want end_turn` | for example a refusal; the output may not match the schema |
| `structured output: …` | the JSON did not decode strictly (unknown or missing key, sentiment outside the enum, empty summary) |
| `build constraints exclude all Go files` | `-tags spike` is missing |

#### Run the fixture recorder (Story 1.5)

`make fixtures` re-records the v1 responses in `testdata/contract/` from the unmodified v1 app (`../backend/`) with the clock frozen at `2026-06-22T03:00:00Z`. It needs `python3.13`, `curl` and PyPI access, takes about 15 s (14 s in this check), and is not run in CI. It is free and local. Details are in `backend-go/testdata/contract/README.md`.

```bash
make fixtures
```
```
./scripts/record_v1_fixtures.sh
==> virtualenv in $TMPDIR/ask-v1-fixtures.uEE1Kg (deleted on exit)
==> starting v1 on http://127.0.0.1:61384 with the clock frozen at 2026-06-22T03:00:00Z
==> recording
recorded 49 fixtures
==> wrote 49 fixtures to testdata/contract/
    freezegun 1.5.5, fastapi 0.115.0, starlette 0.38.6, pydantic 2.9.2
```

A re-run must change nothing. Check with `git status --short testdata/contract` (once the fixtures are committed). This run was compared with `diff -r` against a copy made before the run, and the files were identical.

Recorder failures:

| Output | Cause and fix |
|---|---|
| `record_v1_fixtures: <name> not found.` + install hint (real run: `PYTHON=no-such-python` → `no-such-python not found.`) | `python3.13` (or `$PYTHON`) missing: `brew install python@3.13` or `PYTHON=/path/to/python3.13 make fixtures` |
| `record_v1_fixtures: python3 is Python 3.14, need 3.13.` | `PYTHON` points at 3.14; v1's `pydantic==2.9.2` does not install there |
| `ERROR: Could not find a version that satisfies the requirement freezegun==1.5.5 (from versions: none)` / `ERROR: No matching distribution found for freezegun==1.5.5` / `make: *** [fixtures] Error 1` | **freezegun install failure.** "from versions: none" means pip could not reach the package index: check the network, proxy and `pip config list` (a `PIP_INDEX_URL` pointing elsewhere). This output was produced by simulating an unreachable index (`PIP_INDEX_URL=http://127.0.0.1:9/simple PIP_RETRIES=0`); with default settings pip first prints `Retrying` warnings. If the index is reachable but the version is really gone, the same message appears with a non-empty version list. Then pick a new version, change `FREEZEGUN_VERSION` in the script and the README table, re-record, and log a decision row |
| `record_v1_fixtures: installed freezegun X is not the version in testdata/contract/README.md; update the README.` | the script's pin and the README table disagree. Message from the script; checked in the Story 1.5 review, **Not verified** here |
| `record_v1_fixtures: v1 server exited during startup.` / `did not answer /health within 20 s` | the v1 app failed. The script prints `last lines of the v1 server log:`, so read the Python traceback there. **Not verified:** not reproduced |
| `record_v1_fixtures: curl not found (used to wait for the v1 server).` | install curl. Message from the script; **Not verified:** not reproduced |
| `git diff` shows changed fixtures after a re-run | dependency drift (DW-20/DW-22): compare the versions printed on the last line with the README table first |

Each failure removes the temporary virtualenv and leaves the existing fixtures untouched. After the failures above, `diff -r` showed the fixtures unchanged and no `ask-v1-fixtures.*` directory was left in `$TMPDIR`.

#### Common failures

**Port 8000 already in use.** Real output when a second server was started:

```
{"time":"2026-12-05T07:32:52.818701Z","level":"INFO","msg":"service configured","port":8000,"log_level":"info"}
{"time":"2026-12-05T07:32:52.818981Z","level":"ERROR","msg":"service failed","err":"listen tcp :8000: bind: address already in use"}
exit status 1
make: *** [run] Error 1
```

(Recorded in Epic 1. Since Story 2.1 a `migrations applied` line appears between the two lines, because migrations run before the port is opened.)

Diagnose and fix:

```bash
lsof -nP -iTCP:8000 -sTCP:LISTEN
```
```
COMMAND   PID             USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
ask     66282 <user>              5u  IPv6 0xf311c3f0ed37cfeb      0t0  TCP *:8000 (LISTEN)
```

Stop that process (`kill <PID>`; for our server this is a graceful stop), or use another port: change `PORT` in `.env`, or run `(set -a; . ./.env; set +a; PORT=8001 go run ./cmd/ask)` (a `PORT=8001 make run` prefix does **not** win over `.env`). The v1 Python backend also uses 8000, so check whether `uvicorn` is still running. One macOS detail seen during this check: a program listening **only on IPv4** with `SO_REUSEADDR` (a small Python test listener) did **not** stop our server from starting on `[::]:8000`. **Not verified:** which of the two then answers `localhost:8000`. Use `lsof` to see every listener.

**Missing tzdata: why it cannot happen.** `internal/clock` loads `Asia/Bangkok` once at start-up and panics if the zone is missing. A small Docker image with no `/usr/share/zoneinfo` (the distroless image in Epic 8) would normally hit this. It cannot happen here because `clock.go` imports `_ "time/tzdata"`, which builds a copy of the zone database into every binary that imports the package. Go uses it whenever the OS has no zone files. A test (`TestClockEmbedsTZData` in `internal/clock/clock_test.go`) fails if someone removes that import.

- At the end of Epic 1, `cmd/ask` did not import `internal/clock` yet, so the server binary had no zone database. Since Epic 2 (the daily brief's Bangkok date, Story 2.4) it does. Check what the binary contains with (re-checked 2026-12-06):

```bash
go list -deps ./cmd/ask | grep time/tzdata        # time/tzdata (it was empty at the end of Epic 1)
```

- If you ever see `panic: clock: load location Asia/Bangkok: unknown time zone Asia/Bangkok`, the import was removed or the zone name was mistyped. Go's own error text for an unknown zone is `unknown time zone <name>` (checked with a scratch program and a misspelled name).

**freezegun install failure.** See the recorder failures table above.

**`make run` stops with a shell error.** The problem is a `.env` line; see [How `.env` is loaded](#how-env-is-loaded).

**The server starts but the browser gets a CORS error.** The page's origin is not exactly one of `ALLOWED_ORIGINS`. Compare the browser's `Origin` header with the configured list, including scheme and port. Test with `curl -i -H 'Origin: <origin>' localhost:8000/health`: no `Access-Control-Allow-Origin` header means the origin is not allowed.

**A test passes locally but fails in CI.** Run what CI runs: `go test -race -count=1 ./...` (CI never uses cached results). Also run `test -z "$(gofmt -l .)"`, because `gofmt -l` lists unformatted files but still exits 0.

### Epic 2 — Read path and database

Epic 2 put every page the frontend reads on PostgreSQL. This chapter is the one to open when **"the page shows nothing"**: start at [Triage: a page shows nothing](#triage-a-page-shows-nothing), then follow the links.

All runs below used the compose database (`docker compose up -d --wait db`, host port **55432**) and the server started with environment variables only, the same values as `.env.example` (`SEED_DEMO_DATA=true`). Timestamps, request ids and process ids change on every run; readable ids such as `down-ready` or `slow-2` were sent by the client with `curl -H 'X-Request-ID: …'`, which the service keeps instead of generating one. The dev database had five demo articles, one article without analysis and three hand-made themes added with the SQL in [Inspecting the data with psql](#inspecting-the-data-with-psql).

**What exists after Epic 2** (new since Epic 1):

| Package / file | Role |
|---|---|
| `internal/domain` | plain types (`NewsItem`, `DailyBrief`, `Theme`, …), the catalogue (categories, sentiments), `Timestamp`/`Date` with the pinned wire format, `ErrNotFound`, `ValidationError`. Imports nothing internal |
| `internal/service` | the rules: retention window (`news.go`), Bangkok "today" and the fallback (`brief.go`), the 48 h theme rule (`themes.go`), the market clock fields (`market.go`). Reads the clock once per call |
| `internal/store` | everything PostgreSQL: the pool (`store.go`), `WithTx`/`AfterCommit` (`tx.go`), migrations (`migrate.go`, `migrations/*.sql`), the demo seed (`seed.go`), one file per table group (`news.go`, `brief.go`, `themes.go`, `market.go`) |
| `internal/store/queries/*.sql` → `internal/store/sqlc/` | the SQL, and the Go code `sqlc` generates from it (`make generate`; never edit `sqlc/` by hand) |
| `internal/httpapi` | new handlers (`news.go`, `brief.go`, `trends.go`, `market.go`), the DTOs (`dto.go`), `/ready` (`health.go`), the parity tests (`contract_*test.go`) |
| `internal/market` | the market-data `Provider` interface and its `none` stub; nothing calls it yet (D-052) |
| `docker-compose.yml` | local PostgreSQL 18: databases `ask` (dev) and `ask_test` (integration tests) |

#### Start the database and the server

```bash
cd backend-go
docker compose up -d --wait db
```
```
 Container backend-go-db-1 Started
 Container backend-go-db-1 Waiting
 Container backend-go-db-1 Healthy
```

The database listens on `localhost:55432`, never 5432, so it cannot collide with a PostgreSQL already installed on the machine. `docker compose down` keeps the data (volume `ask-pgdata`); `docker compose down -v` deletes it, including `ask_test`.

`main` (`cmd/ask/main.go`, function `serve`) starts in this order. Each step must succeed before the next one runs:

```
config → logger → migrations (DATABASE_URL_DIRECT) → pool (DATABASE_URL) → demo seed (SEED_DEMO_DATA=true only) → services → listen
```

So a migration problem stops the process **before** the port opens (`service failed`, exit 1), and a database that is down at boot is found by the migration step (with `MIGRATE_ON_START=false`: by the job queue's boot recovery, which runs before the seed — since Story 4.3, D-297 — see [database down](#the-database-is-down-or-unreachable)). With `MIGRATE_ON_START=false` the line `migrations applied` becomes `migrations skipped`. Real boot with migrations skipped and the seed on:

```
{"time":"2026-12-06T00:13:33.924198Z","level":"INFO","msg":"service configured","port":8000,"log_level":"info"}
{"time":"2026-12-06T00:13:33.924271Z","level":"INFO","msg":"migrations skipped"}
{"time":"2026-12-06T00:13:33.939517Z","level":"INFO","msg":"demo data seeded"}
{"time":"2026-12-06T00:13:33.939821Z","level":"INFO","msg":"http server started","addr":"[::]:8000"}
```

(The boot with migrations is in [section 1](#start-the-server).)

**The pool is lazy.** `store.Open` builds the connection pool but connects to nothing (`MinConns=0`); the first query does. Limits (`internal/store/store.go`), chosen for the Neon free tier: at most **4** connections, an idle connection is closed after 1 minute, a new connection may take **10 s** (a Neon database that was asleep needs a few seconds to wake up), and no server-side prepared statements (`QueryExecModeExec`, safe behind Neon's pooler, D-100). *Java comparison:* this is HikariCP with `maximumPoolSize=4`, `minimumIdle=0`, `idleTimeout=60s`; but the 10 s limits only *opening* a new connection, unlike Hikari's `connectionTimeout` — there is no limit on waiting for a free one, so a request waits as long as its context allows (see [Pool exhausted](#pool-exhausted-slow-or-stuck-queries)).

**`/health` vs `/ready`.**

| | `GET /health` | `GET /ready` |
|---|---|---|
| What it checks | nothing: the process answers | the database: `SELECT 1` (`queries/health.sql` `Ping`) with a **3 s** deadline |
| Healthy | 200 `{"status":"healthy"}` | 200 `{"status":"ready","ai":"disabled"}` (`ai` stays `"disabled"` until Epic 6) |
| Unhealthy | (the process is gone: no answer) | 503 `{"status":"unavailable"}` + WARN `ready check failed` |
| Use it for | the host's liveness check | your own check that the database is reachable |

`/health` never touches the database on purpose: on Neon, a check every few seconds that runs a query would keep the database awake all day and use up the free compute hours. So `/ready` must **not** be the hosting platform's health check (DW-27, decided in Epic 8). *Java comparison:* the Spring Boot Actuator `liveness` and `readiness` groups, except that here readiness is only for people.

#### How a read request flows: handler → service → store → SQL

Every read endpoint has the same four layers. `GET /news/` as the example:

```
httpapi  handleListNews       (news.go)     parse ?category=&limit= → 422 on bad input; map domain → DTO; write JSON
  ▼
service  (*News).List         (service/news.go)   the rule: since = now − NEWS_RETENTION_DAYS × 24 h
  ▼
store    (*Store).ListNews    (store/news.go)     build sqlc params; convert rows → domain.NewsItem
  ▼
sqlc     (*Queries).ListNews  (store/sqlc/news.sql.go, generated)   runs the SQL below
  ▼
SQL      -- name: ListNews :many   (store/queries/news.sql)
```

*Java comparison:* `@RestController` → `@Service` → `@Repository`, where the repository is generated from SQL by `sqlc` instead of from method names by Spring Data. `httpapi` never imports `store`: each handler depends on a small interface (`NewsReader`) that the service satisfies, like injecting an interface rather than the implementation class.

**Finding the query from an error.** Each layer wraps the error with its own prefix (`fmt.Errorf("…: %w", err)`), so the text reads outside-in, like a Java `Caused by:` chain on one line. A real line with the database stopped:

```
"msg":"list news failed","err":"service: list news: store: list news: failed to connect to `user=ask database=ask`: …"
```

(trimmed; the full line is under [The database is down or unreachable](#the-database-is-down-or-unreachable))

Read it left to right:

1. `msg` `list news failed` → the handler (`grep -rn '"list news failed"' internal/httpapi` → `news.go`).
2. `service: list news` → `service.(*News).List`.
3. `store: list news` → `store.(*Store).ListNews`, which calls the sqlc query `-- name: ListNews` in `internal/store/queries/news.sql` (usually the same name; the table below lists every one). To be sure: `grep -rn 'store: list news' internal/store` shows the line, and the call next to it (`s.q.ListNews`).
4. The rest is the cause, from pgx or PostgreSQL. A PostgreSQL error ends with `(SQLSTATE xxxxx)`; look the code up in the PostgreSQL manual's "Error Codes" appendix (for example `23502` not-null violation, `57014` query cancelled, `53300` too many connections).

The prefixes for every read path:

| `msg` (handler) | error prefix | store method → sqlc query (`queries/*.sql`) |
|---|---|---|
| `list news failed` | `service: list news: store: list news:` | `ListNews` → `ListNews` |
| `get news failed` | `service: get news: store: get news:` | `GetNews` → `GetNews` |
| `get daily brief failed` | `service: daily brief: store: daily brief:` | `LatestDailyBrief` → `GetLatestDailyBrief` |
| `list themes failed` | `service: list themes: store: list active themes:` | `ListActiveThemes` → `ListActiveThemes` |
| `get theme failed` | `service: get theme: store: get theme:` or `service: get theme articles: store: list theme articles:` | `GetTheme` → `GetTheme`, `ListThemeArticles` → `ListThemeArticles` |
| `get market snapshot failed` | `service: market snapshot: store: market snapshot:` | `MarketSnapshot` → `GetMarketSnapshot` |
| `list sectors failed` | `service: list sectors: store: list sector performance:` | `ListSectorPerformance` → `ListSectorPerformance` |
| `ready check failed` (WARN) | `store: ping:` | `Ready` → `Ping` |

These prefixes are for a failed **query**. When the query worked but a stored row is bad, the store names the row instead of the query: `service: list news: store: news <id>: decode stock_impacts: …` (also after `get news` / `get theme articles`) or `service: list sectors: store: sector performance "<name>": …`. Then fix the data, not the SQL.

The query name is also visible **inside PostgreSQL**: sqlc keeps the `-- name: ListNews :many` comment at the top of the SQL it sends, so `pg_stat_activity` shows which query is running or stuck (see [Slow or stuck queries](#slow-or-stuck-queries)).

**Stepping through it with Delve.** Break on the service and the store method, then send a request. Real session (headless server on port 8003 started as in [section 3](#headless-mode-a-second-terminal-or-an-ide), with `MIGRATE_ON_START=false`; colours and source listings removed; this session was started from the repository root, so paths begin with `./backend-go/` — started from `backend-go/` they begin with `./internal/`):

```
(dlv) break store.(*Store).ListNews
Breakpoint 1 set at 0x10466bd10 for github.com/Suthidakhr/ASK/backend-go/internal/store.(*Store).ListNews() ./backend-go/internal/store/news.go:29
(dlv) break service.(*News).List
Breakpoint 2 set at 0x1043fc5c0 for github.com/Suthidakhr/ASK/backend-go/internal/service.(*News).List() ./backend-go/internal/service/news.go:35
(dlv) continue
```

Then `curl 'localhost:8003/news/?category=%E0%B8%9E%E0%B8%A5%E0%B8%B1%E0%B8%87%E0%B8%87%E0%B8%B2%E0%B8%99&limit=3'` (the category พลังงาน, URL-encoded) in a second terminal:

```
> [Breakpoint 2] github.com/Suthidakhr/ASK/backend-go/internal/service.(*News).List() ./backend-go/internal/service/news.go:35 (hits goroutine(26):1 total:1) (PC: 0x1043fc5c0)
(dlv) args
n = ("*github.com/Suthidakhr/ASK/backend-go/internal/service.News")(0x4ea26c058e70)
ctx = context.Context(*context.valueCtx) 0xbeef000000000108
category = "พลังงาน"
limit = 3
~r0 = []github.com/Suthidakhr/ASK/backend-go/internal/domain.NewsItem len: 1, cap: 72339069014638592, [...]
~r1 = (unreadable could not resolve interface type)
(dlv) print n.retentionDays
7
(dlv) continue
> [Breakpoint 1] github.com/Suthidakhr/ASK/backend-go/internal/store.(*Store).ListNews() ./backend-go/internal/store/news.go:29 (hits goroutine(26):1 total:1) (PC: 0x10466bd10)
(dlv) print since
time.Time(2026-11-29T00:17:18Z, -604795958223165){
	wall: 14031802070448541720,
	…
(dlv) print limit
3
(dlv) stack
 0  0x000000010466bd10 in github.com/Suthidakhr/ASK/backend-go/internal/store.(*Store).ListNews
    at ./backend-go/internal/store/news.go:29
 1  0x00000001043fc6b0 in github.com/Suthidakhr/ASK/backend-go/internal/service.(*News).List
    at ./backend-go/internal/service/news.go:39
 2  0x00000001043f9fc8 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.handleListNews.func1
    at ./backend-go/internal/httpapi/news.go:38
 3  0x00000001043ab930 in net/http.HandlerFunc.ServeHTTP
    …
 5  0x00000001043f7c20 in github.com/Suthidakhr/ASK/backend-go/internal/httpapi.router.ServeHTTP
    at ./backend-go/internal/httpapi/server.go:117
(frames 6–19, the middleware chain from section 3, removed)
```

- `~r0`, `~r1` in `args` are the **return values**, not filled in yet at the first line: ignore their garbage. `since` is the retention cutoff the service computed (now − 7 × 24 h).
- `print since` shows `time.Time`'s internals; the readable instant is the part in brackets, `2026-11-29T00:17:18Z`.
- `stepout` (`so`) runs to the end of the function and prints `Values returned:`, the easiest way to see what a store or service call produced. Real, from `dlv test ./internal/service -- -test.run 'TestBriefTodayIsTheBangkokDate/2026-06-21T18:30:00Z'` with `break service.bangkokDate`:

```
(dlv) print t
time.Time(2026-06-21T18:30:00Z){
	wall: 0,
	ext: 63917663400,
	loc: *time.Location nil,}
(dlv) stepout
> github.com/Suthidakhr/ASK/backend-go/internal/service.(*Brief).Current() ./internal/service/brief.go:31 (PC: 0x10069cd9c)
Values returned:
	~r0: github.com/Suthidakhr/ASK/backend-go/internal/domain.Date {year: 2026, month: June (6), day: 22}
```

  18:30 UTC on 21 June is already 22 June in Bangkok: that is the brief's "today".

#### Transactions: `store.WithTx` and `AfterCommit`

Reads use single statements and need no transaction. Writes that must happen together use `store.WithTx` (`internal/store/tx.go`):

```go
err := s.WithTx(ctx, func(tx store.Tx) error {
    // queries on tx …; return an error → ROLLBACK
    tx.AfterCommit(func() { /* runs only after a successful COMMIT */ })
    return nil // → COMMIT, then the AfterCommit functions run, in order
})
```

- `fn` returns `nil` → COMMIT, then every function registered with `AfterCommit` runs, in registration order, on the same goroutine.
- `fn` returns an error or panics → ROLLBACK, **no** `AfterCommit` function runs; a panic is re-raised after the rollback.
- The rollback is sent with a context that ignores cancellation, so a client that disconnects mid-transaction cannot leave it open.
- Hooks run after the data is committed, so a hook must be tiny and must not fail the request (Epic 4 uses one to wake a worker lane). A hook that panics is **not** recovered by `WithTx`: the panic reaches the caller although the data is already committed. A hook registered after COMMIT (from inside a hook, or through a `Tx` kept after `WithTx` returned) never runs, and `AfterCommit` must be called only on `WithTx`'s goroutine.

*Java comparison:* `WithTx` is `TransactionTemplate.execute(…)`, and `AfterCommit` is `TransactionSynchronization.afterCommit()` registered through `TransactionSynchronizationManager.registerSynchronization` — the hook runs only if the commit succeeded, never on rollback.

`WithTx` is used by the demo seed (`SeedDemo`: news, analyses, brief and snapshot in one transaction), the webhooks (Epic 3), the scheduler's slot write and the housekeeping purge (Epic 4). Since Epic 4 one caller registers an `AfterCommit` hook: `jobs.(*Queue).Enqueue`, which wakes the job's lane after COMMIT ([post-commit notify](#post-commit-notify-why-a-lane-wakes-only-after-commit); when it does not fire: [post-commit hook not firing](#post-commit-hook-not-firing)). The tests `TestWithTx*` (`internal/store/tx_test.go`, tag `integration`) show commit, rollback, panic and hook order. COMMIT and ROLLBACK run on a context detached from the caller's cancellation, bounded by 10 s (D-260, `TestWithTxCommitsAfterCallerCancel`); never call `WithTx` inside `fn` (the pool has 4 connections).

#### Migrations

- SQL files in `internal/store/migrations/` (`00001_create_news_items.sql` …), run by **goose** and **embedded in the binary** (`//go:embed`): the deployed binary carries its own migrations. Rules for new files are in that folder's `README.md` (never edit an applied migration; add a new one).
- They run over **`DATABASE_URL_DIRECT`**, not the pooled `DATABASE_URL`. On Neon the pooled endpoint is PgBouncer in transaction mode, which cannot hold the session lock below; locally both URLs are the same.
- Only one process migrates at a time: goose takes a PostgreSQL **session advisory lock** (id `4097083626`, goose's default) and keeps trying every second for up to **5 minutes**. A second instance starting at the same time waits, then sees nothing pending.
- Each migration runs in its own transaction. A failing migration is rolled back completely, the version stays at the last good one, and the process stops.
- goose records progress in the table **`goose_db_version`** (one row per applied version).
- `MIGRATE_ON_START=true` (default): every start runs `migrate up` first. With `false`, run them yourself.

*Java comparison:* Flyway with `spring.flyway.enabled=true`: versioned SQL files, a history table (`flyway_schema_history` ≈ `goose_db_version`), and a database lock so that two instances do not migrate at once.

Commands (`make migrate` / `make migrate-status` load `.env` first; without `make`, the URLs must be in your environment):

```bash
go run ./cmd/ask migrate status    # or: make migrate-status
go run ./cmd/ask migrate up        # or: make migrate
```

`migrate status` on a fresh database (real output):

```
{"time":"2026-12-06T00:13:12.096259Z","level":"INFO","msg":"migration","migration":"00001_create_news_items.sql","state":"pending"}
{"time":"2026-12-06T00:13:12.096358Z","level":"INFO","msg":"migration","migration":"00002_create_ai_analyses.sql","state":"pending"}
{"time":"2026-12-06T00:13:12.096365Z","level":"INFO","msg":"migration","migration":"00003_create_daily_briefs.sql","state":"pending"}
{"time":"2026-12-06T00:13:12.096369Z","level":"INFO","msg":"migration","migration":"00004_create_themes.sql","state":"pending"}
{"time":"2026-12-06T00:13:12.096372Z","level":"INFO","msg":"migration","migration":"00005_create_market_tables.sql","state":"pending"}
{"time":"2026-12-06T00:13:12.096376Z","level":"INFO","msg":"migration status","db_version":0,"pending":5}
```

`migrate up` while another session held the lock for 6 seconds: it waited, then applied all five (`time` reported `6.044 total`):

```
{"time":"2026-12-06T00:13:26.191413Z","level":"INFO","msg":"migrations applied","applied":5,"db_version":5}
```

After that, `migrate status` shows `"state":"applied"` on every line and `"db_version":5,"pending":0`. To look at the version table, see [the psql section](#inspecting-the-data-with-psql). Failure cases: [a migration fails](#a-migration-fails) and [the migration lock is held](#the-migration-lock-is-held).

#### Log lines of `/ready` and the read endpoints

Every request still writes the one `http request` access line from Epic 1. The `path` in it has **no query string**: `GET /news/?limit=2` is logged as `"path":"/news/"`, so a 422 cannot be told apart from a 200 by its path, only by `status`. Real lines, one per endpoint:

```
{"time":"2026-12-06T00:13:39.059867Z","level":"INFO","msg":"http request","request_id":"7d763ef9-636d-490d-8825-99598637fed3","method":"GET","path":"/ready","status":200,"duration_ms":1}
{"time":"2026-12-06T00:13:39.077611Z","level":"INFO","msg":"http request","request_id":"b5e1634d-3534-417f-93aa-998e1b673a90","method":"GET","path":"/news/","status":200,"duration_ms":2}
{"time":"2026-12-06T00:13:39.086572Z","level":"INFO","msg":"http request","request_id":"7a8b8e33-08c1-4dc4-8f4e-53e8c7b39324","method":"GET","path":"/news/news-001","status":200,"duration_ms":1}
{"time":"2026-12-06T00:13:39.094423Z","level":"INFO","msg":"http request","request_id":"2625047e-572c-4820-9c6a-4dd88b185513","method":"GET","path":"/news/nope","status":404,"duration_ms":1}
{"time":"2026-12-06T00:13:39.109374Z","level":"INFO","msg":"http request","request_id":"f76b0f8a-33f7-44bf-819a-f8cf0890a83f","method":"GET","path":"/daily-brief/","status":200,"duration_ms":1}
{"time":"2026-12-06T00:13:39.125387Z","level":"INFO","msg":"http request","request_id":"5bd6e5b9-4cfd-4564-9dc6-a00ff378eb2f","method":"GET","path":"/trends/nope","status":404,"duration_ms":0}
{"time":"2026-12-06T00:13:39.134122Z","level":"INFO","msg":"http request","request_id":"f46ecf2c-c3ab-42f4-b846-9c3b007e2b68","method":"GET","path":"/market/snapshot","status":200,"duration_ms":2}
{"time":"2026-12-06T00:13:39.149399Z","level":"INFO","msg":"http request","request_id":"555e32fa-20ef-4f03-a45b-08f10552a2f5","method":"GET","path":"/news/","status":422,"duration_ms":0}
```

(Same run also: `/health`, `/news/categories`, `/trends/`, `/market/sectors`, all 200.) The last line is `?limit=0`: its body was `{"detail":[{"loc":["query","limit"],"msg":"Input should be greater than or equal to 1","type":"greater_than_equal"}]}`.

**What is logged besides the access line:**

| Situation | Extra line | Status the client gets |
|---|---|---|
| Normal answer, empty answer (`[]`), 404 (`News not found`, `Theme not found`, `No daily brief available`, `No market snapshot available`), 410 `Theme archived`, 422 | **none** — these are normal states, not server errors | 200 / 404 / 410 / 422 |
| The database call failed (down, timeout, bad row) | ERROR `<handler msg>` with the wrapped error in `err` (table above) | 500 `{"detail":"Internal Server Error"}`: the cause is **never** sent to the client |
| The client went away while waiting | INFO `request cancelled` with the cause in `err` | 499 (nobody receives it) |
| `/ready` failed | WARN `ready check failed` | 503 `{"status":"unavailable"}` |
| Boot | `migrations applied` (`applied`, `db_version`) or `migrations skipped`; `demo data seeded` | — |
| `ask migrate status` | one `migration` line per file (`migration`, `state`), then `migration status` (`db_version`, `pending`) | — |

**499** is nginx's code for "client closed request". It is not an error of ours: a browser tab closed, a `curl` stopped with Ctrl-C, or Next.js aborting a fetch. Nothing is sent; the handler writes one INFO `request cancelled` line (D-187). Many 499s together usually mean the database got slow enough for clients to give up; read them next to the `duration_ms` of the 200s (a real example is in [Pool exhausted](#pool-exhausted-slow-or-stuck-queries)):

```bash
jq -c 'select(.status == 499 or .msg == "request cancelled") | {time, request_id, msg, path, status, err}' /tmp/ask.log
```

The read handlers have no deadline of their own (only `/ready` has its 3 s), so a stuck query waits until the client gives up; that is recorded as DW-43.

#### The demo seed (`SEED_DEMO_DATA=true`)

With `SEED_DEMO_DATA=true` (as in `.env.example`; the default is `false`), every start writes v1's demo data in one transaction, after the migrations and before the port opens (`demo data seeded`):

- **News:** v1's five `mock_data.py` articles `news-001` … `news-005` with their analyses, timestamps computed from the start time like v1 (`news-001` = start − 6 h, …). Each start refreshes them, so the feed never ages out of the 7-day window. Articles you added yourself are kept.
- **Daily brief:** v1's `DAILY_BRIEF_DATA`, `brief_date` = the **UTC** date of the start (v1 did the same), `generated_at` = start − 30 min. Started between 00:00 and 07:00 Bangkok time (17:00–24:00 UTC), that date is already "yesterday" in Bangkok, so `GET /daily-brief/` serves it with `"is_fallback":true` — expected. A brief written by the brief job (`model` set) is never overwritten.
- **Market:** v1's snapshot (`snapshot_at` = start − 5 min). **No sector performance** (v1 had none until n8n pushed it), so `/market/sectors` is `[]`. The legacy `/market/overview`, `/ticker`, `/indices` answer only when the process started with the seed; otherwise 404.
- **No themes** (v1 seeded none), so `GET /trends/` is `[]` until the themes job (Epic 7) runs. Insert one by hand to test (SQL in [Tracing `/trends/`](#tracing-get-trends-and-get-trendsid)).

If the seed is on where it should not be, see [`SEED_DEMO_DATA` accidentally true](#seed_demo_data-accidentally-true).

#### Inspecting the data with psql

Open a shell in the compose database (no local `psql` needed):

```bash
docker compose exec db psql -U ask -d ask          # interactive; \q to quit
docker compose exec -T db psql -U ask -d ask -c "SELECT 1"   # one statement (-T: no terminal, for scripts and pipes)
```

With a local `psql` the URL works too: `psql 'postgres://ask:ask@localhost:55432/ask?sslmode=disable'`. Use `-d ask_test` for the integration-test database (the tests drop and recreate its tables). `now()` in these queries is the **database's** clock; the service uses its own (`clock.System`), which on one machine is the same.

All queries below ran against the dev database on 2026-12-06 at about 00:14 UTC (07:14 Bangkok), with the demo seed plus one article without analysis (`dbg-no-analysis`) and three themes inserted by hand:

```sql
INSERT INTO news_items (id, headline, source, source_url, content, content_hash, category, published_at)
VALUES ('dbg-no-analysis', 'Debug article without analysis', 'Debug', 'https://example.test/dbg-1', 'body', repeat('a', 64), 'หุ้นไทย', now() - interval '10 minutes');
```

**1. Latest news, with or without analysis** (what `GET /news/` lists, before the retention window):

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT n.id, n.category, n.published_at, a.news_id IS NOT NULL AS has_analysis, a.source AS analysis_source, a.sentiment FROM news_items n LEFT JOIN ai_analyses a ON a.news_id = n.id ORDER BY n.published_at DESC, n.id LIMIT 10"
```
```
       id        | category  |         published_at          | has_analysis | analysis_source | sentiment
-----------------+-----------+-------------------------------+--------------+-----------------+-----------
 dbg-no-analysis | หุ้นไทย     | 2026-12-06 00:03:45.768847+00 | f            |                 |
 news-005        | ตลาดโลก   | 2026-12-05 23:13:33.924342+00 | t            | webhook         | bullish
 news-004        | เทคโนโลยี  | 2026-12-05 21:13:33.924342+00 | t            | webhook         | bullish
 news-003        | หุ้นไทย     | 2026-12-05 20:13:33.924342+00 | t            | webhook         | bullish
 news-002        | พลังงาน    | 2026-12-05 19:13:33.924342+00 | t            | webhook         | neutral
 news-001        | ดอกเบี้ยโลก | 2026-12-05 18:13:33.924342+00 | t            | webhook         | bullish
(6 rows)
```

Only the articles still waiting for an analysis (the frontend shows "Analysis in progress" for those younger than 24 h):

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT n.id, n.headline, n.published_at, now() - n.published_at AS age FROM news_items n WHERE NOT EXISTS (SELECT 1 FROM ai_analyses a WHERE a.news_id = n.id) ORDER BY n.published_at DESC LIMIT 10"
```
```
       id        |            headline            |         published_at          |       age
-----------------+--------------------------------+-------------------------------+-----------------
 dbg-no-analysis | Debug article without analysis | 2026-12-06 00:03:45.768847+00 | 00:10:18.870156
(1 row)
```

The seed's analyses have `source = webhook` (an analysis our worker did not produce); the AI worker of Epic 6 writes `worker` with `model` and `prompt_version`.

**2. Items inside the retention window, per category.** Set `days` to `NEWS_RETENTION_DAYS` (default 7). The window is a fixed 24 h × days back from now, like v1 (not calendar days, hence `hours => 24 * :days`). psql substitutes `-v` variables in SQL read from standard input or `-f file`, not in `-c`, hence the here-document:

```bash
docker compose exec -T db psql -U ask -d ask -v days=7 <<'SQL'
SELECT category,
       count(*) FILTER (WHERE published_at >= now() - make_interval(hours => 24 * :days)) AS in_window,
       count(*) FILTER (WHERE published_at <  now() - make_interval(hours => 24 * :days)) AS too_old,
       max(published_at) AS newest
FROM news_items
GROUP BY category
ORDER BY category COLLATE "C";
SQL
```
```
 category  | in_window | too_old |            newest
-----------+-----------+---------+-------------------------------
 ดอกเบี้ยโลก |         1 |       0 | 2026-12-05 18:13:33.924342+00
 ตลาดโลก   |         1 |       0 | 2026-12-05 23:13:33.924342+00
 พลังงาน    |         1 |       0 | 2026-12-05 19:13:33.924342+00
 หุ้นไทย     |         2 |       0 | 2026-12-06 00:03:45.768847+00
 เทคโนโลยี  |         1 |       0 | 2026-12-05 21:13:33.924342+00
(5 rows)
```

(`-c "…:days…"` fails with `ERROR:  syntax error at or near ":"`: psql does not substitute variables in `-c`.) A category page that is empty while `too_old` is not 0 means the articles aged out; `GET /news/{id}` still opens them, because it has no retention window.

**3. Today's and yesterday's brief by Bangkok date** (what `GET /daily-brief/` chooses from):

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
SELECT now() AS db_now_utc,
       (now() AT TIME ZONE 'Asia/Bangkok')::date AS bangkok_today,
       (now() AT TIME ZONE 'UTC')::date          AS utc_today;
WITH d AS (SELECT (now() AT TIME ZONE 'Asia/Bangkok')::date AS today)
SELECT b.brief_date,
       CASE WHEN b.brief_date = d.today THEN 'today' ELSE 'yesterday -> is_fallback=true' END AS served_as,
       b.overall_sentiment, b.generated_at, b.model
FROM daily_briefs b, d
WHERE b.brief_date BETWEEN d.today - 1 AND d.today
ORDER BY b.brief_date DESC;
SQL
```
```
          db_now_utc          | bangkok_today | utc_today
------------------------------+---------------+------------
 2026-12-06 00:14:18.67153+00 | 2026-12-06    | 2026-12-06
(1 row)

 brief_date | served_as | overall_sentiment |         generated_at          | model
------------+-----------+-------------------+-------------------------------+-------
 2026-12-06 | today     | bullish           | 2026-12-05 23:43:33.924342+00 | 
(1 row)
```

The endpoint serves the **first** row (the newest date). No row → 404 `No daily brief available`. Between 00:00 and 07:00 Bangkok time `bangkok_today` and `utc_today` differ by one day; that is where date bugs show up. An empty `model` means a seed row.

**4. Active vs archived themes (the 48 h rule).** A theme is **active** when `superseded_at` is NULL **and** `last_article_at` is **after** now − 48 h; anything else answers 410 `Theme archived`. Exactly 48 h old is archived.

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
SELECT t.theme_id, t.last_article_at, t.superseded_at,
       date_trunc('second', now() - t.last_article_at) AS age,
       CASE WHEN t.superseded_at IS NULL AND t.last_article_at > now() - interval '48 hours'
            THEN 'active' ELSE 'archived (410)' END AS state,
       (SELECT count(*) FROM theme_articles ta WHERE ta.theme_id = t.theme_id) AS links
FROM themes t
ORDER BY t.last_article_at DESC, t.theme_id;
SQL
```
```
   theme_id   |        last_article_at        |         superseded_at         |       age       |     state      | links
--------------+-------------------------------+-------------------------------+-----------------+----------------+-------
 t-active     | 2026-12-05 23:13:45.769495+00 |                               | 01:00:32        | active         |     2
 t-superseded | 2026-12-05 22:13:45.769495+00 | 2026-12-05 23:43:45.769841+00 | 02:00:32        | archived (410) |     1
 t-old        | 2026-12-04 00:13:44.769495+00 |                               | 2 days 00:00:33 | archived (410) |     1
(3 rows)
```

The API agreed: `GET /trends/` → `["t-active"]` (theme ids only, via `jq -c '[.[].theme_id]'`), `GET /trends/t-active` 200, `t-superseded` and `t-old` 410.

**5. The goose version table:**

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT id, version_id, is_applied, tstamp FROM goose_db_version ORDER BY id"
```
```
 id | version_id | is_applied |           tstamp
----+------------+------------+----------------------------
  1 |          0 | t          | 2026-12-06 00:13:12.082989
  2 |          1 | t          | 2026-12-06 00:13:26.166621
  3 |          2 | t          | 2026-12-06 00:13:26.171933
  4 |          3 | t          | 2026-12-06 00:13:26.175157
  5 |          4 | t          | 2026-12-06 00:13:26.177491
  6 |          5 | t          | 2026-12-06 00:13:26.180633
(6 rows)
```

Version 0 is goose's own first row, created when the table is (here by `migrate status`). The highest `version_id` is the `db_version` in the logs; it must equal the number of the last file in `internal/store/migrations/`. `tstamp` has no time zone (the server's, UTC in the container).

**Is the feed query using its index?** Run the query with `EXPLAIN (ANALYZE, BUFFERS)`. The parameters are written as literals here, so the plan is close to, not identical with, the one the app gets for its bound values:

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF)
SELECT n.id, n.published_at, a.sentiment
FROM news_items n
LEFT JOIN ai_analyses a ON a.news_id = n.id
WHERE n.published_at >= now() - interval '7 days'
  AND (NULL::text IS NULL OR n.category = NULL::text)
ORDER BY n.published_at DESC, n.id
LIMIT 20;
SQL
```
```
 Limit (actual time=0.032..0.033 rows=6.00 loops=1)
   Buffers: shared hit=23
   ->  Incremental Sort (actual time=0.031..0.032 rows=6.00 loops=1)
         Sort Key: n.published_at DESC, n.id
         Presorted Key: n.published_at
         …
         ->  Nested Loop Left Join (actual time=0.009..0.016 rows=6.00 loops=1)
               ->  Index Scan using idx_news_items_published_at on news_items n (actual time=0.004..0.005 rows=6.00 loops=1)
                     Index Cond: (published_at >= (now() - '7 days'::interval))
               ->  Index Scan using ai_analyses_pkey on ai_analyses a (actual time=0.001..0.001 rows=0.83 loops=6)
                     Index Cond: (news_id = n.id)
 Planning Time: 0.243 ms
 Execution Time: 0.052 ms
```

(Some `Buffers`/`Index Searches` lines removed.) What to look for: `Index Scan using idx_news_items_published_at` (with a category: `idx_news_items_category_published_at`), one index lookup per article for the analysis (`loops=6`), and an execution time far below the request's `duration_ms`. With only six rows PostgreSQL may choose a `Seq Scan` instead: that is correct for a tiny table, not a problem (`SET enable_seqscan = off;` before `EXPLAIN` makes sequential scans so expensive for the planner that it shows the index plan it would use for a big table). If `Execution Time` is small but `duration_ms` is large, the time went into waiting for a connection or a lock, not into the query: see the next part.

#### Slow or stuck queries

`pg_stat_activity` lists what every connection is doing. Because sqlc keeps the `-- name:` comment, you can see which query is waiting. Real output while a `psql` session held `LOCK TABLE news_items IN ACCESS EXCLUSIVE MODE` and five `GET /news/` requests were waiting:

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT pid, application_name AS app, state, wait_event_type, wait_event, date_trunc('second', now() - query_start) AS waiting, left(query, 45) AS query FROM pg_stat_activity WHERE datname = 'ask' AND pid <> pg_backend_pid() ORDER BY query_start"
```
```
 pid | app  | state  | wait_event_type | wait_event | waiting  |              query
-----+------+--------+-----------------+------------+----------+---------------------------------
 549 | psql | active | Timeout         | PgSleep    | 00:00:06 | SELECT pg_sleep(25)
 225 |      | active | Lock            | relation   | 00:00:05 | -- name: ListNews :many        +
     |      |        |                 |            |          | SELECT                         +
     |      |        |                 |            |          |     n.id,                      +
 550 |      | active | Lock            | relation   | 00:00:05 | -- name: ListNews :many        +
 …
(two more ListNews rows and two unrelated rows removed)
```

- `app` empty = our service (pgx sets no application name); `psql` = a manual session.
- `wait_event_type` `Lock` = waiting for another session's lock; `Client`/`ClientRead` + `idle` = an idle pooled connection, normal.
- Find who blocks whom (real, a second run with one `GET /news/` waiting behind a `psql` session's table lock):

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT pid, mode, granted, relation::regclass FROM pg_locks WHERE relation = 'news_items'::regclass" -c "SELECT pid, pg_blocking_pids(pid) AS blocked_by, left(query, 25) AS query FROM pg_stat_activity WHERE cardinality(pg_blocking_pids(pid)) > 0"
```
```
 pid |        mode         | granted |  relation
-----+---------------------+---------+------------
 462 | AccessExclusiveLock | t       | news_items
 211 | AccessShareLock     | f       | news_items
(2 rows)

 pid | blocked_by |          query
-----+------------+-------------------------
 211 | {462}      | -- name: ListNews :many+
     |            | S
(1 row)
```

  `granted = f` is the waiter (our `ListNews`), `blocked_by` names the holder (462).
- Cancel the waiting **query**: `SELECT pg_cancel_backend(211);` → `t`. The request fails at once with a 500 and the SQLSTATE for "cancelled" (real):

```
{"time":"2026-12-06T00:27:02.862287Z","level":"ERROR","msg":"list news failed","request_id":"blocked-1","err":"service: list news: store: list news: ERROR: canceling statement due to user request (SQLSTATE 57014)"}
```

- Close the **holder's session**: `SELECT pg_terminate_backend(462);` → `t`; its `psql` printed `FATAL:  terminating connection due to administrator command`, its transaction rolled back and the lock was gone. Terminate a session you know (a forgotten `psql`, a stuck migration); terminating one of the service's own connections only fails the request that was using it.

What the service and the clients saw is under [Pool exhausted](#pool-exhausted-slow-or-stuck-queries).

#### Tracing each endpoint

The four layers are the same everywhere; these are the rules and surprises per endpoint.

##### Tracing `GET /news/` and `GET /news/{id}`

- Routes (`internal/httpapi/server.go`): `GET /news` → 307 `/news/` (query kept); `GET /news/` → `handleListNews`; `GET /news/categories` (a literal segment beats `{id}` in ServeMux, so "categories" is never looked up as an id); `GET /news/{id}`; `GET /news/{id}/` → 307 `/news/{id}` (v1's `redirect_slashes`). Every redirect sends a relative `Location` and no body.
- List: `service.News.List` computes `since = now − NEWS_RETENTION_DAYS × 24 h`; `store.ListNews` runs **one** query with the analysis `LEFT JOIN`ed (never one query per article), newest first, `id` breaking ties. The query string is parsed like v1's Starlette (D-182): `limit` 1–50 (default 20), `category` one of the five Thai categories; anything else is a 422 with `loc ["query", …]`, decided before the database is asked.
- Detail: `handleGetNews` → `service.News.Get` → `store.GetNews` (`GetNews`: one row, analysis joined). **No retention window**, like v1: an article too old for the feed still opens by id. `pgx.ErrNoRows` becomes `domain.ErrNotFound` in the store; the handler answers 404 `{"detail":"News not found"}` without logging.
- Ids answered without a query: invalid UTF-8 or a NUL byte (`/news/%FF`, `/news/a%00b`) → 404 `News not found` (PostgreSQL would reject such text with an error, i.e. a 500); an escaped slash (`/news/a%2Fb`) → 404 `Not Found`, as v1's router did.
- `GET /news/categories` never touches the database: `service.News.Categories()` sorts `domain.Categories()` by code point, the order v1's `sorted(set)` produced.
- Check by hand: `curl -s 'localhost:8000/news/?limit=1' | jq -c '.items[0] | {id, ai_analysis}'` (real: `{"id":"dbg-no-analysis","ai_analysis":null}` — an article without analysis has `"ai_analysis":null`, never a missing key), `curl -s localhost:8000/news/categories`, `curl -si 'localhost:8000/news?limit=2' | grep -i location`.

##### Tracing `GET /daily-brief/`

- Routes: `GET /daily-brief` → 307 `/daily-brief/`; `GET /daily-brief/` → `handleGetDailyBrief` (`brief.go`). `POST /webhooks/daily-brief` is 404 on purpose (v1-only webhook, D-047).
- `service.Brief.Current` reads the clock **once**, takes the **Bangkok** calendar date as "today" and asks `store.LatestDailyBrief` (`GetLatestDailyBrief`) for the newest brief dated *yesterday … today*: one query answers "today, else yesterday". `is_fallback` is simply "the brief's date is not today". A brief dated after today is never served. Nothing older than yesterday is a fallback (D-054 default, ⏳ OWNER): after two days without a brief the answer is 404.
- Answers: 200 `DailyBrief`; 404 `{"detail":"No daily brief available"}` (not logged: production starts with no brief until the brief job of Story 7.1 runs); ERROR `get daily brief failed` + 500; INFO `request cancelled` + 499.
- `brief_date` is a `date` column read into `domain.Date` from year/month/day: no time zone can shift it (`TestDailyBriefDateIgnoresTheSessionTimeZone`). If the frontend shows the wrong day, check the clock's instant and the Bangkok conversion, not the column ([UTC vs Bangkok](#the-brief-shows-the-wrong-day-utc-vs-bangkok)).
- Two experiments on the dev database (they change data; restart with the seed to restore): `UPDATE daily_briefs SET brief_date = brief_date - 1` turns today's brief into the fallback (`"is_fallback":true`); a second one makes the endpoint 404 (Story 2.4 run on 2026-12-05: first `"brief_date":"2026-12-04"`, `"is_fallback":true`, then `HTTP/1.1 404 Not Found` `{"detail":"No daily brief available"}`).
- Tests: `go test ./internal/service -run 'TestBrief' -v`; on the database, `TestDailyBriefFallbackWithDatabase` (tag `integration`) walks the seed's brief from "today" to "fallback" to 404.

##### Tracing `GET /trends/` and `GET /trends/{id}`

- Routes: `GET /trends` → 307 `/trends/`; `GET /trends/` → `handleListThemes`; `GET /trends/{id}` → `handleGetTheme` (`trends.go`); `GET /trends/{id}/` → 307 `/trends/{id}`. `POST /webhooks/themes` is 404 on purpose (D-047): themes come from the themes job (Epic 7, Story 7.2).
- The 48 h rule lives in `service.Themes` (`internal/service/themes.go`), clock read once per request.
  - List: `service.Themes.Active` passes the cutoff (now − 48 h) to `ListActiveThemes` (one query, newest `last_article_at` first, `theme_id` breaks ties). Nothing active → `[]`.
  - One theme: `GetTheme` (any theme, active or not) → unknown: 404 `{"detail":"Theme not found"}`; superseded or 48 h old: 410 `{"detail":"Theme archived"}` (the frontend shows its "archived" state); otherwise `ListThemeArticles` (second query: the constituents through `theme_articles`, analysis joined, newest first). 404 and 410 are not logged. Failures: ERROR `list themes failed` / `get theme failed` + 500.
  - Same id guards as news: `/trends/%FF`, `/trends/a%00b` → 404 `Theme not found` without a query; `/trends/a%2Fb` → 404 `Not Found`.
- A theme that should be listed but is not: check `superseded_at` and `age` in [query 4](#inspecting-the-data-with-psql) (≥ 48 h = archived), and that the server clock is right.
- A theme with fewer constituents than `article_count`: articles were purged (the `theme_articles` rows go with them, `ON DELETE CASCADE`); `article_count` is stored, not recounted.
- Insert test themes by hand (they stay until you delete them or `docker compose down -v`). This is the SQL used for query 4 above:

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
INSERT INTO themes (theme_id, name, description, overall_sentiment, article_count, last_article_at, created_at, run_date)
VALUES ('t-active','A','d','bullish',2, now() - interval '1 hour', now() - interval '2 hours', current_date),
       ('t-old','O','d','neutral',1, now() - interval '48 hours 1 second', now() - interval '3 days', current_date - 3),
       ('t-superseded','S','d','bearish',1, now() - interval '2 hours', now() - interval '1 day', current_date - 1);
UPDATE themes SET superseded_at = now() - interval '30 minutes' WHERE theme_id = 't-superseded';
INSERT INTO theme_articles VALUES ('t-active','news-001'),('t-active','news-002'),('t-old','news-003'),('t-superseded','news-004');
SQL
```
```
INSERT 0 3
UPDATE 1
INSERT 0 4
```

- Tests: `go test ./internal/service -run TestThemesGetArchiveRule -v` (the 48 h boundary, fake store); with the database, `TestListActiveThemes`, `TestListThemeArticles`, `TestThemeConstraints`, `TestThemeArticlesCascade` (`./internal/store`) and `TestTrendsArchiveWithDatabase` (`./internal/httpapi`).

##### Tracing `/market/*`

- Routes (`market.go`): `GET /market/snapshot`, `/market/sectors`, `/market/overview`, `/market/ticker`, `/market/indices`; each with a trailing slash → 307 to the path without it. `/market`, `/market/` and anything else under it → 404. `POST /webhooks/market-snapshot` and `/webhooks/sector-performance` are 404 on purpose (D-047).
- **Nothing fetches market data.** `internal/market/provider.go` holds only the `Provider` interface and the `none` stub; no job calls it until the owner chooses a provider (D-052 ⏳ OWNER). In production the snapshot is 404 and the sectors `[]` — "unavailable" states the widgets already handle.
- `GET /market/snapshot` → `service.Market.Snapshot` → `store.MarketSnapshot` (`GetMarketSnapshot`: the single row `id = 1`). The store decodes the `payload` jsonb and runs `domain.MarketSnapshot.Validate`: a non-finite number, a direction outside `positive|negative|neutral`, or a direction against the sign of `change_pct` (positive below 0, negative above 0) makes the request a 500 with ERROR `get market snapshot failed`, so the widget shows "unavailable" instead of a misleading number. No row → 404 `{"detail":"No market snapshot available"}`, not logged.
- `GET /market/sectors` → `ListSectorPerformance` (`ORDER BY position, sector_name COLLATE "C"`: ties in code-point order on every server, D-206; the other tie-breaks still use the database collation, DW-53). The table enforces the same rules with CHECK constraints, so a bad row cannot even be inserted. Empty → `[]`.
- `GET /market/overview`, `/ticker`, `/indices` serve v1's static values from `internal/httpapi/legacy/*.json` **only when the process started with `SEED_DEMO_DATA=true`** (`Deps.LegacyMarket`); otherwise 404 `No market overview available` / `No ticker data available` / `No index data available` (D-112 ⏳ OWNER default; the frontend's `/stocks` page then hides its overview block). In the overview, `last_updated` (`HH:MM`) and `ai_summary.date` (`DD Mon YYYY`) are the **Bangkok** time of the request (`service.Market.BangkokNow`; v1 used the server's local time); `news_count` is always 5 (v1's `len(NEWS_DATA)`).
- Two surprises: a database seeded once keeps its snapshot after a restart **without** the seed (it is stored data; only the legacy endpoints follow the flag) — `DELETE FROM market_snapshot` to see the 404; and `"S\u0026P 500"` in a raw response is Go's JSON escaping of `&`, the same string after parsing (DW-52).
- Look at what is stored:

```bash
docker compose exec -T db psql -U ask -d ask -c \
  "SELECT snapshot_at, jsonb_array_length(payload->'indices') AS indices, jsonb_array_length(payload->'tickers') AS tickers, payload->'market_open' AS open FROM market_snapshot"
docker compose exec -T db psql -U ask -d ask -c "SELECT position, sector_name, change_pct, direction, top_article_id, updated_at FROM sector_performance ORDER BY position"
```

- A bad row by hand (Story 2.6 run on 2026-12-05): a ticker direction flipped with `jsonb_set` answered `{"detail":"Internal Server Error"}` with this log line, and a NaN sector row was refused by the database:

```bash
docker compose exec -T db psql -U ask -d ask -c "UPDATE market_snapshot SET payload = jsonb_set(payload, '{tickers,0,direction}', '\"negative\"')"
curl -s localhost:8000/market/snapshot
docker compose exec -T db psql -U ask -d ask -c "INSERT INTO sector_performance VALUES ('Energy', 'NaN', 'neutral', NULL, now(), 0)"
```
```
{"time":"2026-12-05T13:13:51.509315Z","level":"ERROR","msg":"get market snapshot failed","request_id":"c5afa215-171d-4101-bcd6-01362a193056","err":"service: market snapshot: store: market snapshot: tickers[0] \"SET\": direction negative contradicts change_pct 0.6"}
ERROR:  new row for relation "sector_performance" violates check constraint "ck_sector_performance_change_pct_finite"
```

  Restart with `SEED_DEMO_DATA=true` to restore the snapshot.
- Tests: `go test ./internal/domain -run 'TestMarketSnapshotValidate|TestSectorPerformanceValidate' -v`, `go test ./internal/httpapi -run 'TestMarket|TestLegacy' -v`; with the database, `TestMarketConstraints`, `TestSeedDemoMarketSnapshot`, `TestMarketSnapshotReadRejectsBadPayloads`, `TestListSectorPerformance` (`./internal/store`) and `TestMarketSnapshotBadDataWithDatabase` (`./internal/httpapi`).

#### Parity tests: reading a failure

The parity tests replay each recorded v1 request (`testdata/contract/<case>.json`, recorded with the clock frozen at `2026-06-22T03:00:00Z`) against v2 and compare the answers **structurally**. The rules are at the top of `internal/httpapi/contract_test.go`; in short: same keys at every level, same JSON kind (`null` vs `[]` fails), timestamps in the pinned layout with the same instant, arrays position by position, every other scalar exactly, a 422 compared on `loc` only, and `content-type`/`location`/`allow` headers. Accepted differences live only in `caseExceptions`, each with its reason; an exception whose path never matches fails as `exception never applied`.

| Test | Where | Needs the database |
|---|---|---|
| `TestContractParity` | `contract_test.go` | no: the cases that need no data (`/`, `/health`, 404/405, redirects, the `GET /news/` 422 cases, the legacy market endpoints) |
| `TestContractParityWithDatabase` | `contract_integration_test.go` (tag `integration`) | yes: news, brief, trends, market against the real store → service → handler |
| `TestContractFixtureInventory` | `contract_test.go` | no: fails when a fixture is neither replayed nor assigned to a later story |

```bash
go test ./internal/httpapi -run 'TestContract' -v -count=1
TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_test?sslmode=disable' \
  go test -tags integration ./internal/httpapi -run TestContractParityWithDatabase -v -count=1
```

**How the database run works.** It drops the application tables (and `goose_db_version`) in `ask_test`, migrates, seeds v1's demo data at the recording instant and wires the real store → service → handler with `clock.Fixed` at that instant. Order matters, and the test refuses to run in a wrong order:

- `news-item-pending` runs **last**: `insertPendingArticle` inserts the fixture's article without an analysis under a fresh UUIDv4 (ingest arrives in Story 3.2), and the replay swaps the fixture's id for that one, so the answer must carry exactly the new id (D-174). Put a new DB case before it, or the list cases would see a sixth article.
- `trends-list-empty` runs on the seed alone; just before `trends-list`, `insertFixtureThemes` writes the two themes v1 received through `POST /webhooks/themes`, through the test-only `store.InsertThemeForTest` (build tag `integration`, so it is never in the binary).
- Market: `market-sectors-empty` runs on the seed alone; just before `market-sectors`, `insertFixtureSectors` writes the three sectors of the `webhook-sector-performance` request through `store.InsertSectorsForTest`.

**Reading the harness output.** The parity harness prints its **own** format, one line per difference, with a JSON path (`$` is the body root, `$.items[0].published_at` a field inside the first item). It is not go-cmp output. Real failure (from the nil-slice check below):

```
--- FAIL: TestContractParityWithDatabase (0.08s)
    --- FAIL: TestContractParityWithDatabase/trends-list-empty (0.00s)
        contract_integration_test.go:116: trends-list-empty: v2 differs from v1 (GET /trends/):
              $: JSON type null, v1 has array
    contract_integration_test.go:120: handler log:
        {"time":"2026-12-06T00:16:00.309008Z","level":"INFO","msg":"http request","request_id":"7d5db99b-68f3-4dda-836c-91a98b9be5dc","method":"GET","path":"/news/","status":200,"duration_ms":1}
        …
```

- Line 1–2: the failing case (`trends-list-empty`, the fixture file name without `.json`).
- Line 3: the request that was replayed (`GET /trends/`).
- Then one line per difference: `<path>: <what v2 sent>, v1 <what v1 sent>`. The kinds of line you will see:

| Line | Meaning |
|---|---|
| `status: got 404, v1 307` | wrong status (often a missing route or redirect) |
| `header location: missing, v1 "http://localhost:8000/health"` / `header content-type: got "application/json", v1 sends none` | header differs |
| `$: key "ai_analysis" missing (v1 has it)` / `$: extra key "x" (v1 has no such key)` | a field is missing or extra (the path is the object that holds the key) |
| `$: JSON type null, v1 has array` | a nil slice reached the JSON encoder ([nil slice](#an-empty-list-is-sent-as-null)) |
| `$.published_at: timestamp "…" is not in the pinned layout …` | a timestamp was not written as `domain.Timestamp` ([timestamp](#timestamp-format-mismatch)) |
| `$.items[4].published_at: instant 2026-06-21T20:00:00.000000Z, v1 2026-06-21T21:00:00Z` | right format, wrong moment: the data or the clock |
| `$.risks[2]: got "…", v1 "…"` | a value differs |
| `$.constituent_articles[0].ai_analysis.sentiment: got "bullish", v1 "neutral"` and several more lines on the **same index** | usually wrong **order** (the whole element is another one), not wrong values |
| `$.detail[0].loc[0]: got "body", v1 "query"` | 422 `loc` ([422](#422-loc-mismatch)) |
| `$.event_id: got "…", want "…" (the id v2 generated for v1's "…")` | a generated id that is not the one v2 created |
| `<path>: exception never applied (<reason>)` | a `caseExceptions` path is stale or misspelt |

- `handler log:` after a failure prints every log line the test server wrote during the run, so an ERROR (`list news failed` and its `err`) appears right there.

Earlier real failures, for comparison (Stories 2.2–2.6, each from a deliberate one-line break): the `GET /health/` redirect route removed (`status: got 404, v1 307` + the two header lines above); the seed's `news-001` offset changed from 6 h to 7 h (`$.items[4].published_at: instant 2026-06-21T20:00:00.000000Z, v1 2026-06-21T21:00:00Z`); the categories left unsorted (`$.categories[1]: got "พลังงาน", v1 "ตลาดโลก"`); `news-item-pending` without the id swap (`status: got 404, v1 200`); the brief's `generated_at` one minute off (`$.generated_at: instant 2026-06-22T02:29:00.000000Z, v1 2026-06-22T02:30:00Z`); theme constituents ordered oldest first (four lines on `$.constituent_articles[0]…`); sectors ordered `position DESC` (three lines on `$[0]`); `top_article_id` dropped in the DTO (`$[0].top_article_id: JSON type null, v1 has string`). `market-overview` failing on `$.last_updated` with "want a value matching `^([01]\d|2[0-3]):[0-5]\d$`" means the clock format changed (only `HH:MM` is accepted, D-142); any other overview path means the embedded `legacy/overview.json` no longer matches v1. In the DB run, a wrong instant on every seed item usually means the seed was not written with the frozen clock, a missing item the retention window or the category filter, and `trends-list-empty` failing with one theme that the themes were inserted too early.

**go-cmp output (the other tests).** Unit tests such as `news_test.go`, `dto_test.go` and `config_test.go` compare with `cmp.Diff(want, got)` from `github.com/google/go-cmp`. Its output is marked **`(-want +got)`**: a line starting with `-` is what the test expected, `+` is what the code produced, and lines without a sign are equal context. For long strings it shows the string split into pieces (`strings.Join({…}, "")`) and marks only the pieces that differ. Real output (from the 422 check below):

```
--- FAIL: TestListNewsValidationErrors (0.01s)
    news_test.go:190: GET /news/?limit=0 body (-want +got):
          strings.Join({
          	`{"detail":[{"loc":["`,
        - 	"quer",
        + 	"bod",
          	`y","limit"],"msg":"Input should be greater than or equal to 1","`,
          	`type":"greater_than_equal"}]}`,
          }, "")
```

Read: expected `"query"`, got `"body"` — the shared `y` is printed once as context. *Java comparison:* like AssertJ's "expected / but was" diff, but per piece rather than per whole value.

Some passing tests provoke an error on purpose and print it, for example `2026/12/06 07:15:58 ERROR response encode failed err="json: unsupported value: NaN"` (Go's default text logger, local time) in `go test ./internal/httpapi`. It is not the failure; look for `--- FAIL`.

#### Failure catalogue

Each entry: **symptom** → **diagnosis** → **fix**. Every output was produced on purpose on 2026-12-06 — the code breaks with a throwaway one-line change that was reverted afterwards (the change is shown), the database states with Docker and `psql`.

##### Triage: a page shows nothing

1. Is v2 up? `curl -s localhost:8000/health` → `{"status":"healthy"}`. No answer: the process is down; read its last `service failed` line.
2. Is the database reachable? `curl -s localhost:8000/ready` → `{"status":"ready",…}`. 503: [the database is down or unreachable](#the-database-is-down-or-unreachable).
3. What did the page's endpoint answer? Find its access line: `jq -c 'select(.msg == "http request" and .status >= 400)' /tmp/ask.log`. 500 → read the ERROR line with the same `request_id` and [find the query](#how-a-read-request-flows-handler--service--store--sql). 404/`[]` → the data is not there: check it with [psql](#inspecting-the-data-with-psql) (retention window, Bangkok date, 48 h rule, seed).
4. The endpoint answers 200 with data, but the page is still empty or old: the frontend caches fetches for 60 s, on disk, across restarts. Stop the frontend, delete `frontend/.next/cache/fetch-cache`, start it again (details in `docs/development.md`, "Run the frontend against backend-go"). A widget that shows "unavailable" got a non-2xx answer; one that shows nothing at all may have received `[]` (the sector heatmap renders nothing for `[]`).
5. Still unclear: compare with v1 — run the parity tests; a structural difference shows up there first.

##### The database is down or unreachable

- **Symptom:** every page shows "unavailable" or an error; `/health` still answers 200; `/ready` answers 503. Real, with the server running and the database stopped (`docker compose stop db`):

```
/health        -> {"status":"healthy"} 200
/ready         -> {"status":"unavailable"} 503
/news/?limit=1 -> {"detail":"Internal Server Error"} 500
/daily-brief/  -> {"detail":"Internal Server Error"} 500
```
```
{"time":"2026-12-06T00:24:46.250455Z","level":"WARN","msg":"ready check failed","request_id":"down-ready","err":"store: ping: failed to connect to `user=ask database=ask`:\n\t[::1]:55432 (localhost): dial error: dial tcp [::1]:55432: connect: connection refused\n\t127.0.0.1:55432 (localhost): dial error: dial tcp 127.0.0.1:55432: connect: connection refused"}
{"time":"2026-12-06T00:24:46.250518Z","level":"INFO","msg":"http request","request_id":"down-ready","method":"GET","path":"/ready","status":503,"duration_ms":0}
{"time":"2026-12-06T00:24:46.261022Z","level":"ERROR","msg":"list news failed","request_id":"down-newslimi","err":"service: list news: store: list news: failed to connect to `user=ask database=ask`:\n\t[::1]:55432 (localhost): dial error: dial tcp [::1]:55432: connect: connection refused\n\t127.0.0.1:55432 (localhost): dial error: dial tcp 127.0.0.1:55432: connect: connection refused"}
{"time":"2026-12-06T00:24:46.261054Z","level":"INFO","msg":"http request","request_id":"down-newslimi","method":"GET","path":"/news/","status":500,"duration_ms":0}
{"time":"2026-12-06T00:24:46.270772Z","level":"ERROR","msg":"get daily brief failed","request_id":"down-dailybri","err":"service: daily brief: store: daily brief: failed to connect to `user=ask database=ask`:\n\t…(same cause)"}
```

  The `\n\t` in `err` are line breaks inside pgx's message: it tried every address `localhost` resolves to (IPv6 `[::1]` first, then IPv4). Print them as real line breaks with `jq -r 'select(.level != "INFO") | .err' /tmp/ask.log`. The password is never in these messages (pgx prints `user=` and `database=` only).
- **At boot**, a database that is down stops the process in the first step that needs it. Real, with the database stopped:

```
{"time":"2026-12-06T00:24:49.847079Z","level":"INFO","msg":"service configured","port":8004,"log_level":"info"}
{"time":"2026-12-06T00:24:49.848784Z","level":"ERROR","msg":"service failed","err":"store: migrate up: failed to initialize: failed to connect to `user=ask database=ask`:\n\t[::1]:55432 (localhost): dial error: dial tcp [::1]:55432: connect: connection refused\n\t…"}
```

  With `MIGRATE_ON_START=false` the job queue's boot recovery is the first to connect (Story 4.3, D-297), seed on or off: `"err":"jobs: boot recovery: store: recover running jobs: failed to connect to …"`, exit 1, no listener. A database that goes away **after** boot is shown by `/ready` 503 and the read endpoints.
- **Diagnosis:** the cause after the last prefix tells which: `connection refused` = nothing listens on that host/port (database stopped, wrong port: is it 55432?); `timeout` / `context deadline exceeded` = something accepts the connection but does not answer (database frozen, waking up, or a firewall); `password authentication failed` or `database "…" does not exist` = wrong URL (**Not verified**: these two were not provoked). Check the container: `docker compose ps db` (`Up … (healthy)`), and connect yourself with [psql](#inspecting-the-data-with-psql).
- **Fix:** `docker compose up -d --wait db`. The running server recovers by itself; no restart is needed (checked: after `docker compose start db`, the next `/ready` was 200 and `/news/` 200 again), because the pool opens new connections on demand.

##### An empty list is sent as `null`

- **Symptom:** a parity failure `$: JSON type null, v1 has array` (or `$.items: …`, `$.risks: …`); in the browser, a widget crashes or shows "unavailable" because the frontend expects an array.
- **Diagnosis:** Go has two empty slices: `nil` (encoded as `null`) and `[]T{}` (encoded as `[]`). A store that found no rows, or a mapper that started with `var out []T`, produces `nil`. Real check — `themeSummaryDTOs` changed from `out := make([]MarketThemeSummaryDTO, 0, len(themes))` to `var out []MarketThemeSummaryDTO`:

```
--- FAIL: TestListThemesEmpty (0.00s)
    trends_test.go:71: GET /trends/ with []domain.Theme(nil) = 200 null, want 200 []
    trends_test.go:71: GET /trends/ with []domain.Theme{} = 200 null, want 200 []
```
```
    --- FAIL: TestContractParityWithDatabase/trends-list-empty (0.00s)
        contract_integration_test.go:116: trends-list-empty: v2 differs from v1 (GET /trends/):
              $: JSON type null, v1 has array
```

- **Fix:** every list that goes into a DTO passes through `nonNil(…)` (`internal/httpapi/dto.go`) or is built with `make([]T, 0, n)`. `TestMappersEncodeEmptyListsAndNulls` and `TestNilSliceWithoutNonNilEncodesNull` (`dto_test.go`) guard it. *Java comparison:* Jackson writes `null` for a null `List` and `[]` for an empty one; Go's surprise is that the zero value of a slice is the null one.

##### Timestamp format mismatch

- **Symptom:** parity lines `timestamp "2026-06-22T02:00:00Z" is not in the pinned layout …`; the frontend may parse the date but shows a different precision or zone.
- **Diagnosis:** every API timestamp must be written as `domain.Timestamp` in the one pinned layout `2006-01-02T15:04:05.000000Z` (UTC, always six fraction digits, D-046). A DTO field typed `time.Time`, or a changed layout, writes Go's default RFC 3339 instead. Real check — `TimestampLayout` changed to `time.RFC3339` in `internal/domain/timestamp.go` (the message prints the layout currently in the code, here the broken one):

```
    --- FAIL: TestContractParityWithDatabase/news-list-default (0.00s)
        contract_integration_test.go:116: news-list-default: v2 differs from v1 (GET /news/):
              $.items[0].ai_analysis.analysis_at: timestamp "2026-06-22T02:15:00Z" is not in the pinned layout 2006-01-02T15:04:05Z07:00
              $.items[0].published_at: timestamp "2026-06-22T02:00:00Z" is not in the pinned layout 2006-01-02T15:04:05Z07:00
              …
              $.last_updated: timestamp "2026-06-22T02:00:00Z" is not in the pinned layout 2006-01-02T15:04:05Z07:00
```
```
--- FAIL: TestTimestampEncodesPinnedUTCLayout (0.00s)
    --- FAIL: TestTimestampEncodesPinnedUTCLayout/whole_second_still_has_six_digits (0.00s)
    …
        timestamp_test.go:30: Marshal = "2026-06-22T03:00:00Z", want "2026-06-22T03:00:00.500000Z"
```

  When the format is right but the **instant** differs (`instant 2026-06-22T02:29:00.000000Z, v1 2026-06-22T02:30:00Z`), the clock or the data is wrong, not the format.
- **Fix:** DTO fields are `domain.Timestamp` (`domain.NewTimestamp(t)`), never `time.Time`; `TestDTOFieldsMirrorV1Models` (`dto_test.go`) refuses `time.Time` fields. Never change `TimestampLayout`.

##### The brief shows the wrong day (UTC vs Bangkok)

- **Symptom:** between 00:00 and 07:00 Bangkok time (17:00–24:00 UTC) the home page shows yesterday's brief as "today" (no fallback label), or "No daily brief available" although today's brief exists; after 07:00 everything looks right again. The parity test does **not** catch it: the fixtures were recorded at 10:00 Bangkok, when both dates agree.
- **Diagnosis:** "today" must be the Bangkok calendar date of the clock's instant (`service/brief.go` `bangkokDate`). Compare `bangkok_today` and `utc_today` in [query 3](#inspecting-the-data-with-psql), and the `brief_date`/`is_fallback` the endpoint returns: `curl -s localhost:8000/daily-brief/ | jq '{brief_date, is_fallback}'`. Real check — `bangkokDate` changed to `domain.DateOf(t.In(time.UTC))`:

```
--- FAIL: TestBriefTodayIsTheBangkokDate (0.00s)
    --- FAIL: TestBriefTodayIsTheBangkokDate/2026-06-21T18:30:00Z (0.00s)
        brief_test.go:76: store asked for 2026-06-20..2026-06-21, want 2026-06-21..2026-06-22
        brief_test.go:79: service: daily brief: fake: not found
--- FAIL: TestDailyBriefFallbackWithDatabase (0.20s)
    --- FAIL: TestDailyBriefFallbackWithDatabase/01:30_Bangkok,_still_21_June_in_UTC:_today (0.03s)
        contract_integration_test.go:332: GET /daily-brief/ = 404 {"detail":"No daily brief available"}, want 200 …"brief_date":"2026-06-22","is_fallback":false}
```

  To see the value live, break on `service.bangkokDate` and `stepout` (the Delve session in [How a read request flows](#how-a-read-request-flows-handler--service--store--sql)).
- **Fix:** convert with `t.In(clock.Bangkok)` before taking the date; never use `time.Now()` or `.UTC()` for a calendar date. The tests above cover 17:00 UTC (Bangkok midnight), 18:30 UTC and the year change. Note that the **demo seed** dates its brief with the UTC date on purpose (v1 did), so with the seed a fallback before 07:00 Bangkok is expected, not this bug.

##### 422 `loc` mismatch

- **Symptom:** a parity line `$.detail[0].loc[0]: got "body", v1 "query"` (or a different second element, `loc[1]`, the field name). The frontend does not read 422 bodies, so the page looks normal; the difference matters for any other API client.
- **Diagnosis:** v1 (FastAPI) puts where the bad input was in `loc`: `["query", "limit"]` for a query parameter, `["body", …]` for a JSON body. The parity harness compares a 422 on `loc` only (the `msg` wording may differ). v2 builds it in `writeValidationError(w, r, locQuery, ve)` (`respond.go`), called by each handler. Real check — `handleListNews` changed to pass `locBody`:

```
    --- FAIL: TestContractParityWithDatabase/news-list-limit-0 (0.00s)
        contract_integration_test.go:116: news-list-limit-0: v2 differs from v1 (GET /news/?limit=0):
              $.detail[0].loc[0]: got "body", v1 "query"
```

  plus the go-cmp failure of `TestListNewsValidationErrors` shown in [Parity tests](#parity-tests-reading-a-failure). 422s are not logged; find them by `"status":422` in the access lines.
- **Fix:** pass `locQuery` for query parameters and `locBody` for request bodies (Epic 3 webhooks), with the field name exactly as v1 spells it (`domain.ValidationError` field names). How to read a webhook 422, including list-element `loc`s, is in [the Epic 3 chapter](#reading-a-422-loc).

##### A migration fails

goose has no "dirty" state (unlike Flyway's failed row or golang-migrate's `dirty` flag): each migration runs in a transaction, so a failing one leaves **nothing** behind and the version stays at the last good one. A migration that cannot run in a transaction (for example `CREATE INDEX CONCURRENTLY`, marked `-- +goose NO TRANSACTION`) could leave partial changes; there is none today. **Not verified:** that case was not run.

- **Symptom:** the process stops at boot right after `service configured`, exit code 1, the port never opens. Real (a scratch `00006_add_dbg_note.sql` with `ALTER TABLE news_items ADD COLUMN dbg_note text NOT NULL;`, built into a temporary binary and deleted):

```
{"time":"2026-12-06T00:19:04.658039Z","level":"INFO","msg":"service configured","port":8004,"log_level":"info"}
{"time":"2026-12-06T00:19:04.671484Z","level":"ERROR","msg":"service failed","err":"store: migrate up: partial migration error (type:sql,version:6): ERROR: column \"dbg_note\" of relation \"news_items\" contains null values (SQLSTATE 23502)"}
```

- **Diagnosis:** the `err` names the migration (`version:6`) and PostgreSQL's reason with its SQLSTATE. `partial migration error` means "migrations before this one may have been applied in this run"; this one was not. Confirm:

```
$ <scratch binary> migrate status          (right after the failed start; last two lines)
{"time":"2026-12-06T00:36:04.579675Z","level":"INFO","msg":"migration","migration":"00006_add_dbg_note.sql","state":"pending"}
{"time":"2026-12-06T00:36:04.579677Z","level":"INFO","msg":"migration status","db_version":5,"pending":1}
```

  (With your own build: `go run ./cmd/ask migrate status`.) In psql, `SELECT max(version_id) FROM goose_db_version WHERE is_applied` → `5`, and the column is absent from `information_schema.columns` (`count` 0).
- **Fix:** correct the migration file (it was never applied, so changing it is allowed) and start again. Here: add a default or fill the column first, e.g. `ADD COLUMN dbg_note text NOT NULL DEFAULT ''`. Test a new migration with `make test-integration` (it runs up → down → up on `ask_test`) before starting the dev server. If a migration was applied somewhere and is wrong, never edit it: add a new one.

##### The migration lock is held

- **Symptom:** the start hangs after `service configured` with no further line (`ask migrate up` / `status` print nothing at all while they wait: they never log `service configured`), and after **5 minutes** stops:

```
{"time":"2026-12-06T00:24:11.314685Z","level":"ERROR","msg":"service failed","err":"store: migrate up: failed to initialize: failed to acquire lock"}
```

  (`ask migrate up` with one migration pending while a `psql` session held the lock; `time` reported `5:01.92 total`, exit code 1.) With nothing pending the wait is the same but the text is `"err":"store: migrate version: failed to acquire lock"` (also real, `5:00.66 total`): goose found nothing to apply, and the version read that follows needs the lock too.

- **Diagnosis:** another session holds goose's advisory lock `4097083626`: usually a second instance migrating at the same moment (then the wait ends by itself within seconds), or a crashed/hung migration whose connection is still open. See who holds it:

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT l.pid, a.application_name, a.state, now() - a.query_start AS running_for, left(a.query, 40) AS query FROM pg_locks l JOIN pg_stat_activity a USING (pid) WHERE l.locktype = 'advisory' AND l.granted"
```
```
 pid | application_name | state  |   running_for   |       query
-----+------------------+--------+-----------------+--------------------
 150 | psql             | active | 00:00:04.029373 | SELECT pg_sleep(6)
(1 row)
```

  (Here a `psql` session that ran `SELECT pg_advisory_lock(4097083626)` to simulate it.) The waiting migrator shows up in `pg_stat_activity` as an idle connection whose last query is `SELECT pg_try_advisory_lock($1)`: goose polls once a second rather than queueing.
- **Fix:** wait for the other migration to finish. If the holder is a dead or stuck session, end it with `SELECT pg_terminate_backend(<pid>);` ([shown above](#slow-or-stuck-queries) on a table-lock holder). The advisory lock is a **session** lock, so it disappears with the session: in this run, when the holding `psql` session ended, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory'` dropped to `0`. On Neon, check that migrations use the direct URL (`DATABASE_URL_DIRECT`): through the pooler a session lock may be held by a pooled server connection that outlives the client (**Not verified**, DW-56 / Epic 8 runbook).

##### Pool exhausted, slow or stuck queries

- **Symptom:** requests take seconds, then the browser gives up; the log shows `/ready` 503 with `context deadline exceeded` and many 499s, while the database itself is up. Real (a `psql` session held `LOCK TABLE news_items IN ACCESS EXCLUSIVE MODE` for 25 s; five `curl --max-time 15 'localhost:8000/news/?limit=1'` requests and one `/ready` were sent):

```
{"time":"2026-12-06T00:14:46.502884Z","level":"WARN","msg":"ready check failed","request_id":"ready-busy","err":"store: ping: context deadline exceeded"}
{"time":"2026-12-06T00:14:46.503009Z","level":"INFO","msg":"http request","request_id":"ready-busy","method":"GET","path":"/ready","status":503,"duration_ms":3001}
{"time":"2026-12-06T00:14:56.49588Z","level":"INFO","msg":"request cancelled","request_id":"slow-2","err":"service: list news: store: list news: context canceled"}
{"time":"2026-12-06T00:14:56.495933Z","level":"INFO","msg":"http request","request_id":"slow-2","method":"GET","path":"/news/","status":499,"duration_ms":15001}
…(the same pair for slow-1, -3, -4, -5)
```

- **Diagnosis:** four requests took all **4** pool connections and waited on the table lock; the fifth request and `/ready` waited for a free connection. `/ready` gave up after its 3 s (`store: ping: context deadline exceeded` — it was still waiting for a free connection); the others waited until curl gave up at 15 s (499, `context canceled`), because read handlers have no deadline of their own (DW-43). Distinguish:
  - `Lock` in `wait_event_type` for `-- name: …` rows in [`pg_stat_activity`](#slow-or-stuck-queries) → blocked by another session's lock: find and end the blocker.
  - Long `active` rows without a lock wait → a slow query: `EXPLAIN (ANALYZE)` it ([psql section](#inspecting-the-data-with-psql)).
  - Few or no rows for our service but requests still waiting → connections are held somewhere in Go (a long transaction, or a `rows` not closed); use Delve's `goroutines -with user` to find handlers stuck in `pgxpool` (**Not verified**: no such leak exists to reproduce).
- **Fix:** end the blocker (`pg_cancel_backend` / `pg_terminate_backend`), fix the slow query, or keep transactions short. Do not just raise `maxConns`: Neon's free tier has a small connection limit, and 4 was chosen for it (D-022, D-048).

##### Neon cold start timeout

Neon suspends an idle database; the first connection then waits a few seconds while it wakes. The pool's `ConnectTimeout` is **10 s** to cover that, while `/ready` gives up after **3 s**.

- **Symptom (expected):** the first `/ready` after a quiet period answers 503 with `context deadline exceeded`, and the next one 200; the first page load is slow but succeeds. A boot that hits a sleeping database waits up to 10 s per connection attempt in the migration step.
- **Simulation (local, real):** `docker compose pause db` freezes the database so connections hang like a sleeping one:

```
{"time":"2026-12-06T00:25:03.724053Z","level":"WARN","msg":"ready check failed","request_id":"paused-ready","err":"store: ping: timeout: context deadline exceeded"}
{"time":"2026-12-06T00:25:03.724117Z","level":"INFO","msg":"http request","request_id":"paused-ready","method":"GET","path":"/ready","status":503,"duration_ms":3001}
{"time":"2026-12-06T00:25:13.733559Z","level":"ERROR","msg":"list news failed","request_id":"paused-news","err":"service: list news: store: list news: failed to connect to `user=ask database=ask`:\n\t[::1]:55432 (localhost): dial error: dial tcp [::1]:55432: connect: connection refused\n\t127.0.0.1:55432 (localhost): failed to receive message: timeout: context deadline exceeded"}
{"time":"2026-12-06T00:25:13.733608Z","level":"INFO","msg":"http request","request_id":"paused-news","method":"GET","path":"/news/","status":500,"duration_ms":10001}
{"time":"2026-12-06T00:25:13.797508Z","level":"INFO","msg":"http request","request_id":"unpaused-ready","method":"GET","path":"/ready","status":200,"duration_ms":4}
```

  `/ready` gave up after its own 3 s (`duration_ms` 3001; in another run the text was `store: ping: context deadline exceeded`, without `timeout:` — it depends on which step pgx was in when the 3 s ran out); `GET /news/` waited the full **10 s** connect timeout (`duration_ms` 10001, `failed to receive message: timeout`) and answered 500. After `docker compose unpause db`, the next `/ready` was 200 in 4 ms. If Neon wakes up within 10 s, the page request succeeds slowly while `/ready` may already have reported 503 (**Not verified** on Neon).

- **Diagnosis:** a 503 or 500 whose cause ends in `timeout` / `context deadline exceeded` (not `connection refused`) while the database is otherwise fine, and only after a quiet period; the next request succeeds.
- **Fix / what to do:** retry `/ready` once; a single 503 right after idle is normal, a steady one is not (then see [database down](#the-database-is-down-or-unreachable)). Never point the hosting health check at `/ready` (it would keep Neon awake, DW-27). **Not verified:** real Neon wake-up times and messages; Neon is set up in Epic 8 (Story 8.2), and its runbook will add the real lines (DW-56).

##### `SEED_DEMO_DATA` accidentally true

- **Symptom:** the feed shows v1's five demo articles (`news-001` … `news-005`, "เฟดส่งสัญญาณลดดอกเบี้ย…") on top, with fresh timestamps after every restart; the brief is v1's demo brief; `/market/overview` answers 200 where it should be 404. The dev-only `noop` job kind is also registered (Story 4.7), so a `noop` row inserted by hand in production would **run** instead of dying with `jobs: no handler registered for kind "noop"`.
- **Diagnosis:** the boot log has the line (real):

```bash
jq -c 'select(.msg == "demo data seeded")' /tmp/ask.log
```
```
{"time":"2026-12-06T00:13:33.939517Z","level":"INFO","msg":"demo data seeded"}
```

  and the rows are there:

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
SELECT 'news_items' AS tbl, count(*) FROM news_items WHERE id IN ('news-001','news-002','news-003','news-004','news-005')
UNION ALL SELECT 'ai_analyses (seed)', count(*) FROM ai_analyses WHERE news_id IN ('news-001','news-002','news-003','news-004','news-005')
UNION ALL SELECT 'daily_briefs (model IS NULL)', count(*) FROM daily_briefs WHERE model IS NULL
UNION ALL SELECT 'market_snapshot', count(*) FROM market_snapshot;
SQL
```
```
             tbl              | count
------------------------------+-------
 news_items                   |     5
 ai_analyses (seed)           |     5
 daily_briefs (model IS NULL) |     1
 market_snapshot              |     1
(4 rows)
```

  Check where the value comes from: `.env` (which `make run` reads and which wins over the shell) and `echo "$SEED_DEMO_DATA"`. The default is `false`, so in production it can only come from the host's settings.
- **Fix:** set `SEED_DEMO_DATA=false` (or remove it), restart, then delete the demo rows — they are not removed by turning the flag off:

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
BEGIN;
DELETE FROM news_items WHERE id IN ('news-001','news-002','news-003','news-004','news-005');
DELETE FROM daily_briefs WHERE model IS NULL;
DELETE FROM market_snapshot WHERE id = 1;
COMMIT;
SQL
```
```
BEGIN
DELETE 5
DELETE 1
DELETE 1
COMMIT
```

  Their analyses and theme links go with the articles (`ON DELETE CASCADE`). `daily_briefs WHERE model IS NULL` matches only seed rows because v2 has no brief webhook (D-047) and the brief job always sets `model`; `market_snapshot` is only written by the seed until a provider exists. After the restart without the seed and this delete (real): the boot log had no `demo data seeded` line, `/news/` listed only `["dbg-no-analysis"]`, `/daily-brief/` and `/market/snapshot` answered 404 (`No daily brief available`, `No market snapshot available`), and `/market/overview` 404 `No market overview available`.

  The seed only ever writes the ids `news-001` … `news-005` (production ids are UUIDs), so it cannot overwrite real articles (D-183); the snapshot row it writes is shared, and no provider writes it yet (DW-50).

##### A parity test fails

Symptom, diagnosis and fix are in [Parity tests: reading a failure](#parity-tests-reading-a-failure): how to read the harness lines and a go-cmp `(-want +got)` diff, with the line-to-cause table.

##### Database tests fail with `TEST_DATABASE_URL is not set`

Start the compose database and run `make test-integration`, or set the variable as in [section 4](#build-tags). The test database is `ask_test`; the integration tests drop and recreate its tables, never touch `ask`.

### Epic 3 — Webhooks

Epic 3 added the only two write endpoints v2 keeps from v1, for manual backfills: `POST /webhooks/news-ingest` (store an article) and `POST /webhooks/ai-analysis` (attach or correct an article's analysis by hand, no Claude call). Both sit behind a bearer token and a per-IP rate limit. Open this chapter when a backfill call answers something you did not expect, or an article you sent is "missing" or "a duplicate".

All runs below were done on 2026-12-06 against the compose database (`ask`, host port 55432) with the binary built by `go build -o <scratch>/ask ./cmd/ask` and started with environment variables only (the `.env.example` values, `SEED_DEMO_DATA=false`, **`PORT=8765`**; the commands below use the default `localhost:8000`). The token was a throwaway `openssl rand -hex 32` value that never touched a repository file. Readable request ids such as `ingest-3` were sent with `curl -H 'X-Request-ID: …'`. Article ids are UUIDs generated by the service and change on every run. The test articles were deleted afterwards ([clean-up](#clean-up-after-a-test)).

**What exists after Epic 3** (new since Epic 2):

| Package / file | Role |
|---|---|
| `internal/httpapi/machine.go` | the machine-route guard: per-IP rate limit, then bearer token (`machineGuard.protect`); conditional registration (`registerMachine`); client IP (`clientIP`) |
| `internal/httpapi/webhooks.go` | the two handlers: read the body (`readWebhookBody`, 413), decode and list every invalid field (`decodeNewsIngest`, `decodeAIAnalysis`, 422), call the service, write one INFO line |
| `internal/domain/article.go`, `analysis.go`, `normalize.go` | `NewArticle.Validate`, `AIAnalysis.Validate` (the rules shared with the Epic 5/6 workers) and `NormalizeContent` / `ContentHash` (the dedupe key) |
| `internal/service/news.go` | `Ingest` (dedupe, then insert, in one transaction) and `AttachAnalysis` (lock the article, check, upsert, in one transaction) |
| `internal/store/news.go`, `analyses.go` + `queries/news.sql`, `queries/analyses.sql` | the lookups, the insert and the analysis upsert |
| `internal/config` | `WEBHOOK_TOKEN`, `INTERNAL_TOKEN`, `TRUSTED_PROXY_HEADER` ([section 1](#environment-variables)) |

#### Turn the webhooks on

Without `WEBHOOK_TOKEN` the two routes **do not exist**: they answer 404 like any unknown path, and the boot log says so once (D-047). Real boot without the token:

```
{"time":"2026-12-06T02:21:31.585781Z","level":"INFO","msg":"service configured","port":8765,"log_level":"info"}
{"time":"2026-12-06T02:21:31.602163Z","level":"INFO","msg":"migrations applied","applied":0,"db_version":6}
{"time":"2026-12-06T02:21:31.602929Z","level":"INFO","msg":"webhook routes disabled: WEBHOOK_TOKEN not set"}
{"time":"2026-12-06T02:21:31.602962Z","level":"INFO","msg":"internal routes disabled: INTERNAL_TOKEN not set"}
{"time":"2026-12-06T02:21:31.60306Z","level":"INFO","msg":"http server started","addr":"[::]:8765"}
```

With the token, the `webhook routes disabled` line is absent (the `internal routes disabled` line stays until you set `INTERNAL_TOKEN`, [Epic 4](#operator-endpoints-internaltick-and-internalstats)).

Set a local throwaway token in `.env` (git-ignored; never commit a token, and never reuse a deployed one locally), then give the **same** value to your shell for `curl`:

```bash
sed -i '' "s/^WEBHOOK_TOKEN=.*/WEBHOOK_TOKEN=$(openssl rand -hex 32)/" .env   # macOS sed; once
export WEBHOOK_TOKEN="$(sed -n 's/^WEBHOOK_TOKEN=//p' .env)"                  # in every terminal that calls curl
make run
```

(Checked on a scratch copy of `.env.example`: one `WEBHOOK_TOKEN=` line with 64 hex characters, and a 64-character shell variable.) The token must be at least 32 visible ASCII characters without spaces, or the process stops at boot with `config: WEBHOOK_TOKEN: must be at least 32 characters (value not shown)` ([config errors](#config-errors-at-boot)). After changing the token in `.env`, restart the server: it reads the token once at boot.

#### How a webhook request flows

The Epic 1 middleware chain runs first; the machine guard is wrapped around each webhook handler only, at registration:

```
requestID → accessLog → recoverPanic → CORS → limitBody (1 MiB) → router (404 / 405)
  ▼
machineGuard.protect   (machine.go)
  1. rate limit per client IP: 1 request/s, burst 10   → 429 + Retry-After, INFO "rate limited"
  2. exactly one "Authorization: Bearer <token>"       → 401, INFO "auth rejected: no bearer token"
  3. token equal to WEBHOOK_TOKEN (constant time)       → 401, INFO "auth rejected: wrong token"
  ▼
handleNewsIngest / handleAIAnalysis   (webhooks.go)
  readWebhookBody   Content-Length > 1 MiB, or more than 1 MiB read → 413 (no extra line)
  decode…           every invalid field at once → 422 (no extra line)
  ▼
service.News.Ingest / AttachAnalysis   (service/news.go)  Validate again → one transaction
  ▼
store → sqlc → SQL   (queries/news.sql, queries/analyses.sql)
  ▼
INFO "news ingested" / "news ingest duplicate: <key>" / "analysis attached" / "analysis updated" → 200
```

*Java comparisons:* the guard is a Spring Security filter chain for one path pattern (a `OncePerRequestFilter` that checks a static bearer token), with a Bucket4j-style token bucket in front of it. The handler's decode step is `@Valid @RequestBody` plus a `MethodArgumentNotValidException` handler that returns every field error at once. `AttachAnalysis` is a `@Transactional` method that starts with a pessimistic row lock (JPA `LockModeType.PESSIMISTIC_WRITE`, i.e. `SELECT … FOR UPDATE`).

What the order means in practice:

- **The limit runs before the token check.** Every call counts against the bucket, also one with a wrong or missing token, so guessing tokens is throttled too. A 401 therefore uses up the bucket as fast as a 200.
- **An unauthenticated body is never read.** A 2 MiB body without a token gets 401, not 413 (real: `big-noauth 401`).
- **The router decides 404/405 before the guard.** With the token set, `GET /webhooks/news-ingest` answers 405 `{"detail":"Method Not Allowed"}` with `Allow: POST` and no auth check. A typo (`/webhooks/news_ingest`), a trailing slash (`/webhooks/news-ingest/`) and v1's dropped webhooks (`/webhooks/daily-brief`, …) answer 404 `{"detail":"Not Found"}` even with a valid token (all three real).
- **One bucket per client IP for all machine routes:** both webhooks share it, and so do `/internal/tick` and `/internal/stats` ([Epic 4](#operator-endpoints-internaltick-and-internalstats)). `Content-Type` is not checked: a body sent with curl's default form type is decoded as JSON all the same.

Where to put a breakpoint ([Delve](#debug-the-server)): `internal/httpapi/machine.go:89` (`ip := clientIP(…)`, first line of the guard, every machine call) for 401/429; `internal/httpapi/webhooks.go:37` (news-ingest) or `:111` (ai-analysis), the decode call, for 422; `service.(*News).Ingest` / `service.(*News).AttachAnalysis` for the database part. **Not verified:** these breakpoints were not run in Delve for this chapter (the line numbers are from the code on 2026-12-06 and move when the file changes).

#### Calling `POST /webhooks/news-ingest`

```bash
curl -si -H "Authorization: Bearer $WEBHOOK_TOKEN" -H 'Content-Type: application/json' \
  -H 'X-Request-ID: ingest-1' localhost:8000/webhooks/news-ingest -d '{
  "headline": "SET index closes higher",
  "source": "Debug",
  "source_url": "https://example.test/dbg34/set-closes-higher",
  "published_at": "2026-12-06T09:00:00+07:00",
  "category": "หุ้นไทย",
  "content": "<p>The SET index   closed <b>higher</b> today.</p>"
}'
```
```
HTTP/1.1 200 OK
Content-Type: application/json
Vary: Origin
X-Request-Id: ingest-1
Date: Sun, 06 Dec 2026 02:21:46 GMT
Content-Length: 70

{"event_id":"faf918c8-d4df-44a0-8e17-4a0682426975","status":"created"}
```

Required: `headline`, `source`, `source_url` (`http://` or `https://`), `published_at` (RFC 3339 **with** an offset), `category` (one of the five Thai categories), `content`. Optional: `summary` (string), `featured` (JSON `true`/`false` only). `event_id` is the article id (`GET /news/{event_id}` opens it).

The same call again (`ingest-2`) answers `{"event_id":"faf918c8-d4df-44a0-8e17-4a0682426975","status":"duplicate"}`: same id, nothing changed. A different URL with the same text in other markup, case and spacing is a duplicate too (`ingest-3`):

```bash
curl -s -H "Authorization: Bearer $WEBHOOK_TOKEN" -H 'Content-Type: application/json' \
  -H 'X-Request-ID: ingest-3' localhost:8000/webhooks/news-ingest -d '{
  "headline": "SET closes higher (syndicated copy)",
  "source": "Other wire",
  "source_url": "https://other.example.test/news/12345",
  "published_at": "2026-12-06T09:05:00+07:00",
  "category": "หุ้นไทย",
  "content": "The SET Index closed HIGHER\n today."
}'
```
```
{"event_id":"faf918c8-d4df-44a0-8e17-4a0682426975","status":"duplicate"}
```

How the service decides (`service.(*News).Ingest`, one transaction, D-062 order): look up `source_url` exactly → if no row, look up `content_hash` → if no row, insert (`InsertNews … ON CONFLICT DO NOTHING`); if a concurrent call inserted the same article between the lookups and the insert, the insert returns no row and the lookups run again (D-226). A duplicate answer **never updates** the stored article: to change one, delete it and send it again. Whether the duplicate came from the URL or the content is only in the log line (below), not in the response (v1 parity).

#### Calling `POST /webhooks/ai-analysis`

```bash
curl -si -H "Authorization: Bearer $WEBHOOK_TOKEN" -H 'Content-Type: application/json' \
  -H 'X-Request-ID: analysis-1' localhost:8000/webhooks/ai-analysis -d '{
  "news_id": "faf918c8-d4df-44a0-8e17-4a0682426975",
  "summary": "SET closed higher on foreign buying.",
  "affected_sectors": ["Banking"],
  "affected_stocks": ["KBANK", "SCB"],
  "sentiment": "bullish",
  "analysis_at": "2026-12-06T09:30:00+07:00"
}'
```

| Call (real) | Status | Body |
|---|---|---|
| first analysis of the article (`analysis-1`) | 200 | `{"status":"attached"}` |
| the same call again (`analysis-2`) | 200 | `{"status":"updated"}` |
| `"news_id":"no-such-id"` with a valid body (`analysis-404`) | 404 | `{"detail":"News item not found"}` |

All six fields are required; `affected_sectors` at most 3 items and `affected_stocks` at most 5 (more is a 422, a change from v1); `sentiment` is `bullish`, `bearish` or `neutral`; `analysis_at` is stored as sent (D-096). The analysis is stored with `source = 'webhook'` and no `model`, and it **replaces** whatever analysis the article had (seed, worker or an earlier webhook). The body is validated **before** the article is looked up: an invalid body for an unknown id gets 422, not 404. Note the 404 text: `News item not found` here, `News not found` on `GET /news/{id}` (both are v1's strings).

#### The log lines

Every webhook call writes the Epic 1 access line `http request` (with `status`). A call that reached a decision writes **one more** INFO line before it, with the same `request_id`. Real lines from the calls above:

```
{"time":"2026-12-06T02:21:46.023038Z","level":"INFO","msg":"news ingested","request_id":"ingest-1","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:46.023077Z","level":"INFO","msg":"http request","request_id":"ingest-1","method":"POST","path":"/webhooks/news-ingest","status":200,"duration_ms":5}
{"time":"2026-12-06T02:21:46.029631Z","level":"INFO","msg":"news ingest duplicate: source_url","request_id":"ingest-2","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:46.029651Z","level":"INFO","msg":"http request","request_id":"ingest-2","method":"POST","path":"/webhooks/news-ingest","status":200,"duration_ms":0}
{"time":"2026-12-06T02:21:46.036207Z","level":"INFO","msg":"news ingest duplicate: content_hash","request_id":"ingest-3","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:46.036226Z","level":"INFO","msg":"http request","request_id":"ingest-3","method":"POST","path":"/webhooks/news-ingest","status":200,"duration_ms":1}
{"time":"2026-12-06T02:21:56.732438Z","level":"INFO","msg":"analysis attached","request_id":"analysis-1","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:56.732512Z","level":"INFO","msg":"http request","request_id":"analysis-1","method":"POST","path":"/webhooks/ai-analysis","status":200,"duration_ms":6}
{"time":"2026-12-06T02:21:56.749218Z","level":"INFO","msg":"analysis updated","request_id":"analysis-2","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:56.749243Z","level":"INFO","msg":"http request","request_id":"analysis-2","method":"POST","path":"/webhooks/ai-analysis","status":200,"duration_ms":4}
{"time":"2026-12-06T02:21:56.758488Z","level":"INFO","msg":"http request","request_id":"analysis-404","method":"POST","path":"/webhooks/ai-analysis","status":404,"duration_ms":1}
```

For a duplicate, `news_id` is the **stored** article's id (the one in the response), and the key that matched is part of `msg`. The headline, content, summary and token are never logged.

All Epic 3 lines (the full table, with the boot lines, is in `backend-go/README.md`, *Logs*):

| `msg` | Level | When | Status the client gets | Keys |
|---|---|---|---|---|
| `webhook routes disabled: WEBHOOK_TOKEN not set` | INFO | boot without the token | (later calls: 404) | — |
| `rate limited` | INFO | over 1 request/s (burst 10) from one IP | 429 + `Retry-After` | `request_id`, `client_ip` |
| `auth rejected: no bearer token` | INFO | no `Authorization` header, more than one, another scheme, or no token after `Bearer ` | 401 | `request_id`, `client_ip` |
| `auth rejected: wrong token` | INFO | a bearer token that is not `WEBHOOK_TOKEN` | 401 | `request_id`, `client_ip` |
| `news ingested` | INFO | new article stored | 200 `created` | `request_id`, `news_id` |
| `news ingest duplicate: source_url` / `news ingest duplicate: content_hash` | INFO | an article with that URL / that normalised content exists | 200 `duplicate` | `request_id`, `news_id` (stored article) |
| `analysis attached` / `analysis updated` | INFO | the article had no analysis / had one | 200 | `request_id`, `news_id` |
| `news ingest failed` / `analysis attach failed` | ERROR | the database call failed | 500 | `request_id`, `err` |
| `news ingest read failed` / `analysis attach read failed` | ERROR | the body could not be read **and** the request was not cancelled (not reproduced, see [Body read errors](#body-read-errors-and-499)) | 500 | `request_id`, `err` |
| `request cancelled` | INFO | the client went away, or the body read failed in a way that cancelled the request | 499 | `request_id`, `err` |
| *(none, access line only)* | — | 404 (route not registered, unknown article), 405, 413, 422 | 404 / 405 / 413 / 422 | — |

A refused call (401/429) therefore writes **two** INFO lines; a flood of bad calls doubles the log volume. That is expected (D-218), and DW-61 records it for Epic 8.

#### Following one `request_id`

Save the log as in [section 2](#filtering-with-jq) (`make run | tee -i /tmp/ask.log`). When you did not set `X-Request-ID`, read the generated one from the response header (`curl -si … | grep -i '^x-request-id'`). Then (all four run on the log of this chapter's calls):

```bash
# 1. Everything one call did
jq -c 'select(.request_id == "ingest-3")' /tmp/ask.log
```
```
{"time":"2026-12-06T02:21:46.036207Z","level":"INFO","msg":"news ingest duplicate: content_hash","request_id":"ingest-3","news_id":"faf918c8-d4df-44a0-8e17-4a0682426975"}
{"time":"2026-12-06T02:21:46.036226Z","level":"INFO","msg":"http request","request_id":"ingest-3","method":"POST","path":"/webhooks/news-ingest","status":200,"duration_ms":1}
```

```bash
# 2. Everything that happened to one article, across calls
jq -c 'select(.news_id == "faf918c8-d4df-44a0-8e17-4a0682426975") | {time, msg, request_id}' /tmp/ask.log
```
```
{"time":"2026-12-06T02:21:46.023038Z","msg":"news ingested","request_id":"ingest-1"}
{"time":"2026-12-06T02:21:46.029631Z","msg":"news ingest duplicate: source_url","request_id":"ingest-2"}
{"time":"2026-12-06T02:21:46.036207Z","msg":"news ingest duplicate: content_hash","request_id":"ingest-3"}
{"time":"2026-12-06T02:21:56.732438Z","msg":"analysis attached","request_id":"analysis-1"}
{"time":"2026-12-06T02:21:56.749218Z","msg":"analysis updated","request_id":"analysis-2"}
```

```bash
# 3. Every webhook call and its status
jq -c 'select(.msg == "http request" and (.path | startswith("/webhooks/"))) | {request_id, path, status}' /tmp/ask.log

# 4. What each call decided: the non-access line, with the article id, client IP or error
jq -r 'select(.request_id and .msg != "http request") | [.request_id, .msg, (.news_id // .client_ip // .err // "-")] | @tsv' /tmp/ask.log
```
```
ingest-1	news ingested	faf918c8-d4df-44a0-8e17-4a0682426975
ingest-2	news ingest duplicate: source_url	faf918c8-d4df-44a0-8e17-4a0682426975
ingest-3	news ingest duplicate: content_hash	faf918c8-d4df-44a0-8e17-4a0682426975
analysis-1	analysis attached	faf918c8-d4df-44a0-8e17-4a0682426975
analysis-2	analysis updated	faf918c8-d4df-44a0-8e17-4a0682426975
auth-none	auth rejected: no bearer token	::1
auth-wrong	auth rejected: wrong token	::1
…
rl-11	rate limited	::1
```

(query 4 trimmed). A request id that appears **only** in an access line with 404, 405, 413 or 422 was refused before the service; read the response body (422) or the failure catalogue below.

#### SQL for webhooks

Open psql as in [the Epic 2 chapter](#inspecting-the-data-with-psql). These ran against the dev database while the test articles existed.

**Find an article by URL** (the comparison is exact, like the service's: scheme, trailing slash and query string all count):

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
SELECT id, headline, source_url, content_hash, created_at
FROM news_items
WHERE source_url = 'https://example.test/dbg34/set-closes-higher';
SQL
```
```
                  id                  |        headline         |                  source_url                  |                           content_hash                           |          created_at
--------------------------------------+-------------------------+----------------------------------------------+------------------------------------------------------------------+-------------------------------
 faf918c8-d4df-44a0-8e17-4a0682426975 | SET index closes higher | https://example.test/dbg34/set-closes-higher | 4400177e932150cce769ef713bef7af9a72b8e411f7287b2a1c0632dcc955b5f | 2026-12-06 02:21:46.018167+00
(1 row)
```

**Find an article by content hash:**

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT id, source_url, published_at FROM news_items WHERE content_hash = '4400177e932150cce769ef713bef7af9a72b8e411f7287b2a1c0632dcc955b5f'"
```
```
                  id                  |                  source_url                  |      published_at
--------------------------------------+----------------------------------------------+------------------------
 faf918c8-d4df-44a0-8e17-4a0682426975 | https://example.test/dbg34/set-closes-higher | 2026-12-06 02:00:00+00
(1 row)
```

**Which key would match a payload** — give the payload's URL and its normalised hash (next part); the service checks the URL first, so if `url_matches` is true on any row, the answer is `duplicate: source_url`:

```bash
docker compose exec -T db psql -U ask -d ask \
  -v url='https://other.example.test/news/12345' \
  -v hash='4400177e932150cce769ef713bef7af9a72b8e411f7287b2a1c0632dcc955b5f' <<'SQL'
SELECT id,
       source_url = :'url'    AS url_matches,
       content_hash = :'hash' AS hash_matches,
       source_url, published_at, created_at
FROM news_items
WHERE source_url = :'url' OR content_hash = :'hash';
SQL
```
```
                  id                  | url_matches | hash_matches |                  source_url                  |      published_at      |          created_at
--------------------------------------+-------------+--------------+----------------------------------------------+------------------------+-------------------------------
 faf918c8-d4df-44a0-8e17-4a0682426975 | f           | t            | https://example.test/dbg34/set-closes-higher | 2026-12-06 02:00:00+00 | 2026-12-06 02:21:46.018167+00
(1 row)
```

(`:'url'` makes psql insert the variable as a quoted SQL literal; as in Epic 2, `-v` works with a here-document, not with `-c`.)

**Compute the normalised hash of a suspected duplicate.** `content_hash` is `domain.ContentHash(content)`: the lowercase hex SHA-256 of `domain.NormalizeContent(content)`, which (D-049, D-225):

1. reads the content with Go's HTML tokenizer (`golang.org/x/net/html`), keeps the text, decodes entities (`&amp;` → `&`) and drops the text inside `<script>` and `<style>`;
2. turns every tag boundary into a space;
3. splits on Unicode white space (`strings.Fields`: spaces, tabs, new lines, and also non-breaking spaces U+00A0) and joins with one space;
4. lowercases (`strings.ToLower`, Unicode-aware).

There is no command for it, and **PostgreSQL cannot reproduce it in general** (no HTML tokenizer). Use Go itself with a throwaway test file — same pattern as the [scratch panic test](#provoke-and-read-a-recovered-panic) in Epic 1. A program outside the module cannot do it: `go run /some/dir/main.go` that imports `internal/domain` fails with `use of internal package github.com/Suthidakhr/ASK/backend-go/internal/domain not allowed` (real). Save as `internal/domain/scratch_hash_test.go`:

```go
package domain

import (
	"os"
	"testing"
)

func TestScratchHash(t *testing.T) {
	b, err := os.ReadFile(os.Getenv("HASH_INPUT"))
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("normalised:   %q", NormalizeContent(string(b)))
	t.Logf("content_hash: %s", ContentHash(string(b)))
}
```

Put the content in a file **outside** the repository (the exact `content` string, not the JSON; from a payload file: `jq -j .content payload.json > /tmp/suspect.txt`; from the database: `docker compose exec -T db psql -U ask -d ask -At -c "SELECT content FROM news_items WHERE id = '<id>'" > /tmp/stored.txt` — the new line psql adds at the end does not change the hash, step 3 drops it), then:

```bash
printf '%s' 'The SET Index closed HIGHER
 today.' > /tmp/suspect.txt
HASH_INPUT=/tmp/suspect.txt go test ./internal/domain -run TestScratchHash -count=1 -v
rm internal/domain/scratch_hash_test.go
```
```
=== RUN   TestScratchHash
    scratch_hash_test.go:13: normalised:   "the set index closed higher today."
    scratch_hash_test.go:14: content_hash: 4400177e932150cce769ef713bef7af9a72b8e411f7287b2a1c0632dcc955b5f
--- PASS: TestScratchHash (0.00s)
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/domain	0.550s
```

The stored article's content (`<p>The SET index   closed <b>higher</b> today.</p>`, read back with the psql command above) gave the same `normalised` and `content_hash` lines, which is why `ingest-3` was a duplicate. Delete the scratch file afterwards; `git status` must not list it.

*A SQL shortcut, only for plain text.* For content with **no** markup, **no** entities and only ASCII white space, this expression gives the same value:

```sql
SELECT encode(sha256(convert_to(lower(btrim(regexp_replace(<content>, '\s+', ' ', 'g'))), 'UTF8')), 'hex');
```

Compared with the Go helper on the dev database (`en_US.utf8`):

| Content | Go `content_hash` | SQL expression | Same? |
|---|---|---|---|
| `The SET Index closed HIGHER\n today.` | `4400177e…` | `4400177e…` | yes |
| `ตลาดหุ้นไทย  ปิดบวก\tวันนี้` (Thai, double space, tab) | `ba0bcb39…` | `ba0bcb39…` | yes |
| `<p>The SET index   closed <b>higher</b> today.</p>` | `4400177e…` | `2c4cfd0f…` | **no** (markup) |
| `The SET Index closed` + U+00A0 + `HIGHER today.` | `4400177e…` | `e91bd69b…` | **no** (`\s` does not match a non-breaking space) |
| `S&amp;P 500 rose` | `a7c7f91a…` | `ade92924…` | **no** (entity not decoded) |

So use the SQL shortcut only to rule things in quickly; when it does not match, trust the Go helper.

**List analyses by source** (`webhook` = sent by hand or by the demo seed; `worker` = written by the Epic 6 AI worker, with `model` and `prompt_version`):

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
SELECT source, count(*) AS analyses, count(model) AS with_model, max(updated_at) AS last_written
FROM ai_analyses GROUP BY source ORDER BY source;
SELECT a.news_id, left(n.headline, 30) AS headline, a.source, a.sentiment, a.analysis_at, a.created_at, a.updated_at, a.model
FROM ai_analyses a JOIN news_items n ON n.id = a.news_id
WHERE a.source = 'webhook'
ORDER BY a.updated_at DESC
LIMIT 10;
SQL
```
```
 source  | analyses | with_model |         last_written
---------+----------+------------+-------------------------------
 webhook |        6 |          0 | 2026-12-06 02:21:56.745135+00
(1 row)

               news_id                |          headline           | source  | sentiment |          analysis_at          |          created_at           |          updated_at           | model
--------------------------------------+-----------------------------+---------+-----------+-------------------------------+-------------------------------+-------------------------------+-------
 faf918c8-d4df-44a0-8e17-4a0682426975 | SET index closes higher     | webhook | bullish   | 2026-12-06 02:30:00+00        | 2026-12-06 02:21:56.726208+00 | 2026-12-06 02:21:56.745135+00 |
 news-001                             | เฟดส่งสัญญาณลดดอกเบี้ย 2 ครั้ง    | webhook | bullish   | 2026-12-05 19:57:06.014768+00 | 2026-12-06 01:42:06.014768+00 | 2026-12-06 01:42:06.014768+00 |
 …
(6 rows)
```

No `worker` row exists until Epic 6. `created_at` is the first attach, `updated_at` the last one: `created_at < updated_at` means the analysis was replaced at least once (here by `analysis-2`). `analysis_at` is whatever the caller sent (09:30 +07:00 = 02:30 UTC), not the time of the call.

#### Concurrent attaches for one article

`AttachAnalysis` runs, in one transaction: `LockNewsForAnalysis` (`SELECT id FROM news_items WHERE id = $1 FOR UPDATE`), then `NewsHasAnalysis` (a **separate** `SELECT EXISTS (…)`), then `UpsertWebhookAnalysis`. A second attach for the same article waits at the lock until the first commits; its check then runs as a new statement and sees the committed analysis. So two simultaneous first deliveries give exactly one `attached` and one `updated`, never two `attached` (D-236, D-244). *Why two statements:* under READ COMMITTED each statement takes a new snapshot; doing the check inside the `SELECT … FOR UPDATE` statement would have used the snapshot from before the wait and missed the other commit.

Real run: a psql session held the row lock (`BEGIN; SELECT id FROM news_items WHERE id = '<id>' FOR UPDATE; SELECT pg_sleep(6); COMMIT`) while two identical attaches (`lock-a`, `lock-b`) were sent. During the wait:

```bash
docker compose exec -T db psql -U ask -d ask -c "SELECT pid, application_name AS app, state, wait_event_type, wait_event, left(query, 40) AS query, pg_blocking_pids(pid) AS blocked_by FROM pg_stat_activity WHERE datname = 'ask' AND pid <> pg_backend_pid() AND state <> 'idle' ORDER BY query_start"
```
```
  pid  | app  | state  | wait_event_type |  wait_event   |               query               | blocked_by
-------+------+--------+-----------------+---------------+-----------------------------------+------------
 10922 | psql | active | Timeout         | PgSleep       | SELECT pg_sleep(6)                | {}
 10915 |      | active | Lock            | transactionid | -- name: LockNewsForAnalysis :one+| {10922}
       |      |        |                 |               | SELECT                            |
 10931 |      | active | Lock            | tuple         | -- name: LockNewsForAnalysis :one+| {10915}
       |      |        |                 |               | SELECT                            |
(3 rows)
```

Then both answered after about 5 s: one `{"status":"attached"}`, the other `{"status":"updated"}`:

```
{"time":"2026-12-06T02:24:47.293451Z","level":"INFO","msg":"analysis attached","request_id":"lock-a","news_id":"7ab631e5-6d5d-428d-bf92-ea68ffe068a6"}
{"time":"2026-12-06T02:24:47.293479Z","level":"INFO","msg":"http request","request_id":"lock-a","method":"POST","path":"/webhooks/ai-analysis","status":200,"duration_ms":5068}
{"time":"2026-12-06T02:24:47.295139Z","level":"INFO","msg":"analysis updated","request_id":"lock-b","news_id":"7ab631e5-6d5d-428d-bf92-ea68ffe068a6"}
{"time":"2026-12-06T02:24:47.295157Z","level":"INFO","msg":"http request","request_id":"lock-b","method":"POST","path":"/webhooks/ai-analysis","status":200,"duration_ms":5069}
```

Which of the two gets `attached` is not fixed; only "exactly one" is. Reading `pg_stat_activity`: the first waiter waits for the holder's transaction (`transactionid`), the second for the first waiter (`tuple`); `blocked_by` names the blocker. An attach that waits has no deadline of its own (like the read handlers, DW-43): it waits until the lock is released or the client gives up (499). End a stuck holder as in [Slow or stuck queries](#slow-or-stuck-queries).

**Known limit (DW-68):** the lock only serialises writers that take it. Today the webhook is the only writer of `ai_analyses` (plus the demo seed at boot). When the Epic 6 AI worker writes analyses, it must take the same lock first. Otherwise a worker could commit its analysis between the webhook's check and its upsert: the webhook would still overwrite it (correct), but answer `attached` instead of `updated`.

#### Failure catalogue

Each entry: **symptom** → **diagnosis** → **fix**. All outputs are real (2026-12-06) unless marked otherwise.

##### 404 on a webhook: the route is not registered

- **Symptom:** `POST /webhooks/news-ingest` or `/webhooks/ai-analysis` answers 404 `{"detail":"Not Found"}`, with or without an `Authorization` header; the log has only the access line (`"status":404`).
- **Diagnosis:** look for the boot line `webhook routes disabled: WEBHOOK_TOKEN not set` (`jq -c 'select(.msg | startswith("webhook routes"))' /tmp/ask.log`). It means the **server** started without the token: `.env` has `WEBHOOK_TOKEN=` empty, or the server was started without `.env` (`go run ./cmd/ask` and the built binary do not read it). If the line is absent, check the path: a typo, a trailing slash, and v1's dropped webhooks (`/webhooks/daily-brief`, `/webhooks/themes`, `/webhooks/market-snapshot`, `/webhooks/sector-performance`) are 404 even with the token. A 405 with `Allow: POST` means the route exists and you used another method.
- **Fix:** set the token in `.env` ([Turn the webhooks on](#turn-the-webhooks-on)) and restart; or correct the path.

##### 401 `{"detail":"Unauthorized"}`

The response always carries `Www-Authenticate: Bearer` and never says which check failed; the INFO line before the access line does (the token itself is never logged). Real calls:

| What the client sent | Log line | Status |
|---|---|---|
| no `Authorization` header | `auth rejected: no bearer token` | 401 |
| `Authorization: <token>` (prefix `Bearer ` missing) | `auth rejected: no bearer token` | 401 |
| `Authorization: Basic <token>` (other scheme) | `auth rejected: no bearer token` | 401 |
| `Authorization: Bearer $UNSET_VAR` (the shell variable is empty; curl then sends just `Bearer`) | `auth rejected: no bearer token` | 401 |
| `Authorization: Bearer not-the-token` | `auth rejected: wrong token` | 401 |
| `Authorization: Bearer  <token>` (two spaces: the second is part of the token) | `auth rejected: wrong token` | 401 |
| `Authorization: bearer <token>` (lower case) | — (accepted: the scheme is case-insensitive) | 200 / 422 … |

```
{"time":"2026-12-06T02:22:13.360413Z","level":"INFO","msg":"auth rejected: no bearer token","request_id":"auth-none","client_ip":"::1"}
{"time":"2026-12-06T02:22:13.360495Z","level":"INFO","msg":"http request","request_id":"auth-none","method":"POST","path":"/webhooks/news-ingest","status":401,"duration_ms":0}
{"time":"2026-12-06T02:22:13.370688Z","level":"INFO","msg":"auth rejected: wrong token","request_id":"auth-wrong","client_ip":"::1"}
{"time":"2026-12-06T02:22:13.370736Z","level":"INFO","msg":"http request","request_id":"auth-wrong","method":"POST","path":"/webhooks/news-ingest","status":401,"duration_ms":0}
```

- **Diagnosis:** `no bearer token` → look at how the header is built: `echo "$WEBHOOK_TOKEN" | wc -c` (65 for a 64-character token plus the new line; `1` means the variable is empty in this terminal), and that the header reads `Bearer <token>` with exactly one space. `wrong token` → the server and your shell hold different values: the token in `.env` was changed after the server started, or the shell exported a different one. Compare without printing them: `[ "$WEBHOOK_TOKEN" = "$(sed -n 's/^WEBHOOK_TOKEN=//p' .env)" ] && echo same`. "Token unset" is **not** a 401: without a server token the route is a 404 (previous entry).
- **Fix:** re-export the variable from `.env`, or restart the server after editing `.env`.

##### 429 `{"detail":"Too Many Requests"}` and `Retry-After`

- **Symptom:** after a burst of calls, 429. Real (12 calls in a row from one terminal, after a 10 s pause; the body `{}` gives 422 when allowed):

```bash
for i in $(seq 1 12); do curl -s -o /dev/null -w "rl-$i %{http_code} retry-after=%header{retry-after}\n" \
  -H "Authorization: Bearer $WEBHOOK_TOKEN" -H "X-Request-ID: rl-$i" -d '{}' localhost:8000/webhooks/news-ingest; done
```
```
rl-1 422 retry-after=
…
rl-10 422 retry-after=
rl-11 429 retry-after=1
rl-12 429 retry-after=1
```
```
{"time":"2026-12-06T02:22:31.738457Z","level":"INFO","msg":"rate limited","request_id":"rl-11","client_ip":"::1"}
{"time":"2026-12-06T02:22:31.738469Z","level":"INFO","msg":"http request","request_id":"rl-11","method":"POST","path":"/webhooks/news-ingest","status":429,"duration_ms":0}
```

  A 13th call to the **other** webhook (`rl-13`, `/webhooks/ai-analysis`) was also 429 (`Retry-After: 1`): one bucket per IP for all machine routes. One second later a call was allowed again.
- **Diagnosis:** each client IP has a token bucket of 10 that refills at 1 per second (D-050). `Retry-After` is the wait in whole seconds, rounded up, at least 1. From the code: a refused (429) call does not use up a token; every other call does, 401s and 422s included. `client_ip` in the line is the bucket key: the TCP peer address, unless `TRUSTED_PROXY_HEADER` is set (then the IP from that header; for `X-Forwarded-For` its right-most entry). Locally, `localhost` and `127.0.0.1` are **different** clients (`::1` vs `127.0.0.1`; real: with the `::1` bucket empty, a call to `127.0.0.1:…` got 422), and `X-Forwarded-For` is ignored while `TRUSTED_PROXY_HEADER` is unset (real: still 429). In production, many 429s with the **same** `client_ip` for different callers mean the proxy header is wrong and every caller shares the proxy's bucket (DW-62).
- **Fix:** wait `Retry-After` seconds and retry; space a backfill script at one call per second (`sleep 1` between calls) after the first 10. The limit is not configurable (no env var).

##### Reading a 422 `loc`

Every invalid field is listed at once, in v1's field order. A 422 writes no extra log line; the access line has `"status":422`. `loc` says where: `["body", "<field>"]` for a field, `["body"]` for the whole body, and `["body", "<list field>", <index>]` — with the index as a JSON **number**, counted from 0 — for one element of a list (D-239). The parity harness compares only `loc`; `msg` and `type` are for you.

news-ingest with five bad fields (`source_url` `ftp://x`, `published_at` without offset, `category` `Stocks`, `content` `<p> </p>`, `featured` `"true"`):

```
{"detail":[{"loc":["body","source_url"],"msg":"Value error, source_url must be a valid HTTP or HTTPS URL","type":"value_error"},{"loc":["body","published_at"],"msg":"Input should have timezone info","type":"timezone_aware"},{"loc":["body","category"],"msg":"Input should be 'ดอกเบี้ยโลก', 'พลังงาน', 'หุ้นไทย', 'เทคโนโลยี' or 'ตลาดโลก'","type":"literal_error"},{"loc":["body","content"],"msg":"Value error, content has no text once HTML is removed","type":"value_error"},{"loc":["body","featured"],"msg":"Input should be a valid boolean","type":"bool_type"}]}
```

ai-analysis with list-element errors (`"affected_sectors":["Banking",42,null]`, `"affected_stocks":"KBANK"`, `"sentiment":"positive"`, `"analysis_at":"2026-12-06"`):

```
{"detail":[{"loc":["body","affected_sectors",1],"msg":"Input should be a valid string","type":"string_type"},{"loc":["body","affected_sectors",2],"msg":"Input should be a valid string","type":"string_type"},{"loc":["body","affected_stocks"],"msg":"Input should be a valid list","type":"list_type"},{"loc":["body","sentiment"],"msg":"Input should be 'bullish', 'bearish' or 'neutral'","type":"literal_error"},{"loc":["body","analysis_at"],"msg":"Input should be a valid datetime","type":"datetime_from_date_parsing"}]}
```

`["body","affected_sectors",1]` is the second element (`42`): element 0 (`"Banking"`) is fine. Shorten long bodies with `jq -c '.detail[] | {loc, msg}'`.

| `loc` / `type` (real) | Meaning | Fix |
|---|---|---|
| `["body"]`, `json_invalid` (`JSON decode error`) | not valid JSON (cut off, a trailing comma, shell quoting broke it) | check the body with `jq . payload.json` |
| `["body"]`, `model_attributes_type` | valid JSON but not an object (e.g. `[1,2]`) | send one object |
| `["body","<field>"]`, `missing` | field absent (`{}` lists every required field) | add it |
| `…,"published_at"]` / `…,"analysis_at"]`, `timezone_aware` | date-time without offset (`2026-12-06T09:00:00`) | add `+07:00` or `Z` |
| `…,"analysis_at"]`, `datetime_from_date_parsing` | not a date-time (`2026-12-06`) | full RFC 3339 |
| `…,"category"]`, `literal_error` | not one of the five Thai category names | copy the name from `GET /news/categories` |
| `…,"content"]`, `value_error` "no text once HTML is removed" | only markup or white space | send real text (D-224) |
| `…,"affected_sectors"]`, `too_long` ("at most 3 items … not 4"); `affected_stocks` at most 5 | list too long (a v2 rule, D-047) | shorten the list |
| `…,"featured"]`, `bool_type` | `"true"` or `1` instead of `true` | a JSON boolean |

An explicit `0001-01-01T00:00:00Z` is reported as `missing`, not accepted (DW-69; no real caller sends year 1). **Not verified by a run:** the NUL-character rule (`must not contain a NUL character`, `value_error`) — it is in `domain/article.go` and `analysis.go` and covered by their tests.

##### An unexpected `duplicate`

- **Symptom:** you sent a new article and got `"status":"duplicate"` with an `event_id` you do not recognise; the article is not added and nothing was updated.
- **Diagnosis:** the INFO line names the key that matched (`news ingest duplicate: source_url` or `… content_hash`), and its `news_id` is the article that was already there. Then:
  - `source_url` → an article with **exactly** this URL exists ([find by URL](#sql-for-webhooks)). Usually the same story sent twice, or a feed that reuses one URL for updates (the second version is dropped: the ingest never updates).
  - `content_hash` → another article (any URL) has the same **normalised** text. Compute the hash of your content with the [Go helper](#sql-for-webhooks) and look it up; then compare the two `normalised` strings. Typical causes: the same story syndicated under two URLs (correct); boilerplate content ("Read the full story at …") shared by many articles; text that only differs in markup, case or spacing (by design). Known gaps of the normaliser (DW-65, Epic 5): text with `<` directly before a letter is read as a tag and dropped — real: `SET<b and x>3 rose` and `SET 3 rose` both normalise to `"set 3 rose"` and get the same hash `ff6fa160…`; the inner text of `<noscript>`, `<iframe>`, `<textarea>`, `<title>` etc. is kept as literal text.
  - **No** duplicate when you expected one: a URL that differs in scheme, trailing slash or query string is a different URL, and different text is a different hash.
- **Fix:** nothing to fix if the match is right. To replace a stored article, delete it and send it again: `DELETE FROM news_items WHERE id = '<id>'`. **Destructive and not undoable:** `ON DELETE CASCADE` also deletes the article's analysis and removes it from every theme (`theme_articles`), so it disappears from Trends too. Run the `SELECT` by id first, check you have the right row, and never run it against production (Neon) without a backup of the row. For boilerplate content, send the real article text.

##### Body over 1 MiB → 413

- **Symptom:** `HTTP/1.1 413 Request Entity Too Large`, body `{"detail":"Request Entity Too Large"}`, header `Connection: close`; only the access line in the log (`"status":413`). Real, with a 1 048 770-byte JSON body (content of 1 MiB), once with `Content-Length` (`big-declared`) and once sent chunked (`-H 'Transfer-Encoding: chunked'`, `big-chunked`): both 413.
- **Diagnosis:** the limit is the **whole body**, 1 MiB = 1 048 576 bytes (`maxBodyBytes`), not the `content` field. A declared `Content-Length` over the limit is refused before reading; a chunked body is read up to the limit and then refused (D-227). The connection is closed because the rest of the body is not read. Without a valid token the answer is 401, not 413 (the guard runs first).
- **Fix:** no news article needs 1 MiB; strip embedded images/base64 or page chrome from `content` and send the article text.

##### Body read errors and 499

The handler reads the body only after the guard. If reading fails for another reason than the size, it answers through the same path as a failed database call (DW-67 a): **499 and INFO `request cancelled`** if the request context was cancelled, otherwise **500 and ERROR `news ingest read failed`** (`analysis attach read failed`). Real, with a raw socket that sent the headers with `Content-Length: 100` and only 13 bytes of body:

```
{"time":"2026-12-06T02:23:13.479981Z","level":"INFO","msg":"request cancelled","request_id":"partial-close","err":"unexpected EOF"}
{"time":"2026-12-06T02:23:13.480242Z","level":"INFO","msg":"http request","request_id":"partial-close","method":"POST","path":"/webhooks/news-ingest","status":499,"duration_ms":510}
{"time":"2026-12-06T02:23:29.531828Z","level":"INFO","msg":"request cancelled","request_id":"partial-stall","err":"read tcp 127.0.0.1:8765->127.0.0.1:56069: i/o timeout"}
{"time":"2026-12-06T02:23:29.531904Z","level":"INFO","msg":"http request","request_id":"partial-stall","method":"POST","path":"/webhooks/news-ingest","status":499,"duration_ms":15002}
```

- `partial-close`: the client closed the connection mid-body → `unexpected EOF`, 499.
- `partial-stall`: the client kept the connection open and sent nothing more → after the server's **15 s** `ReadTimeout` (`internal/httpapi/server.go`) the read failed with `i/o timeout`, also 499. net/http cancels the request context when a read on the connection fails, so both were classified as "client went away". Unlike a real disconnect, the stalled client **did receive** the answer: `HTTP/1.1 499 status code 499` with an empty body (DW-70).
- The ERROR `… read failed` + 500 path was **not reproduced**: with net/http, every read error seen here also cancelled the context. Treat such a line, if it ever appears, as a broken or very slow uploader, not a server fault.
- **Fix:** none on the server; the caller must send the whole body within 15 s. A `duration_ms` near 15000 with 499 on a webhook means a stalled upload.

##### 500 `{"detail":"Internal Server Error"}`

- **Symptom:** 500 with ERROR `news ingest failed` or `analysis attach failed`. Real (a psql session held `LOCK TABLE news_items IN ACCESS EXCLUSIVE MODE` and the waiting lookup was ended with `pg_cancel_backend`):

```
{"time":"2026-12-06T02:25:56.295251Z","level":"ERROR","msg":"news ingest failed","request_id":"ingest-cancelled-by-dba","err":"service: ingest: store: news by source_url: ERROR: canceling statement due to user request (SQLSTATE 57014)"}
{"time":"2026-12-06T02:25:56.295312Z","level":"INFO","msg":"http request","request_id":"ingest-cancelled-by-dba","method":"POST","path":"/webhooks/news-ingest","status":500,"duration_ms":1107}
```

- **Diagnosis:** read `err` outside-in as in [Epic 2](#how-a-read-request-flows-handler--service--store--sql). The store prefix names the query (all from the code):

| Prefix in `err` | Store method → sqlc query |
|---|---|
| `store: news by source_url:` | `NewsIDBySourceURL` |
| `store: news by content_hash:` | `NewsIDByContentHash` |
| `store: insert news <id>:` | `InsertNews` |
| `service: ingest: insert conflicted but no matching row: conflict` | the insert lost to a concurrent ingest, and the re-read found no matching row (should not happen; **Not verified**) |
| `store: lock news for analysis:` | `LockNewsForAnalysis` |
| `store: news has analysis:` | `NewsHasAnalysis` |
| `store: upsert webhook analysis <id>:` | `UpsertWebhookAnalysis` |
| `store: begin:` / `store: commit:` | the transaction itself (`store.WithTx`) |

  A database that is down gives `failed to connect to …` after the prefix, as on the read path ([database down](#the-database-is-down-or-unreachable)). A 500 is **retry-safe** for both webhooks: the transaction rolled back, an ingest retry is deduplicated, an attach retry replaces the analysis.
- **Fix:** as for the cause (database, lock, query); then send the call again.

#### Clean up after a test

The test articles of this chapter used URLs under `https://example.test/dbg34/`. Remove them (their analyses go with them):

```bash
docker compose exec -T db psql -U ask -d ask <<'SQL'
BEGIN;
SELECT n.id, n.source_url, a.source AS analysis_source
FROM news_items n LEFT JOIN ai_analyses a ON a.news_id = n.id
WHERE n.source_url LIKE 'https://example.test/dbg34/%';
DELETE FROM news_items WHERE source_url LIKE 'https://example.test/dbg34/%';
COMMIT;
SQL
```
```
BEGIN
                  id                  |                  source_url                  | analysis_source
--------------------------------------+----------------------------------------------+-----------------
 faf918c8-d4df-44a0-8e17-4a0682426975 | https://example.test/dbg34/set-closes-higher | webhook
 7ab631e5-6d5d-428d-bf92-ea68ffe068a6 | https://example.test/dbg34/lock-demo         | webhook
(2 rows)

DELETE 2
COMMIT
```

Afterwards `SELECT count(*) FROM ai_analyses WHERE news_id NOT LIKE 'news-%'` returned `0`: the analyses were deleted by the cascade. Use your own URL prefix for test data so that one `LIKE` finds all of it; never run this kind of delete against production without the `SELECT` first.

### Epic 4 — Job queue and scheduler

Epic 4 added the background half of the service: a durable job queue stored in PostgreSQL (the `jobs` table), two worker lanes (`default` and `analysis`), an in-process scheduler with Bangkok-time schedules (`schedule_runs`), the daily `housekeeping` purge, the operator endpoints `POST /internal/tick` and `GET /internal/stats`, and the dev-only `noop` job kind. Open this chapter when a job did not run, ran twice, is stuck, or when an article vanished. The question it answers is **"why didn't this job run?"**: the [triage](#triage-why-didnt-this-job-run) at the start of the failure catalogue is the shortest path.

**How this chapter was checked.** Every command, log line, status, body, SQL result and goroutine dump below comes from runs on 2026-12-06 with Go 1.27.4 and Delve 1.27.2 on macOS (Apple silicon), against the compose `postgres:18` (host port 55432). Everything that writes, locks, kills or purges ran on the **scratch** database `ask_walkthrough` created by [README walkthrough step 0](../backend-go/README.md#queue-walkthrough-dev-only-story-47), with the built binary on **port 8765** and `LOG_LEVEL=debug`, `SEED_DEMO_DATA=true`, `SCHEDULER_ENABLED=false` (unless a step says otherwise); raw `curl` commands are shown with your dev server's `localhost:8000`. The integration-test example ran on a second scratch database, `ask_guide48_test`. Your dev database `ask` was not touched (its row counts were the same before and after). `INTERNAL_TOKEN` and `WEBHOOK_TOKEN` were throwaway `openssl rand -hex 32` values that lived only in the shell of each run. Job ids, request ids, times and the random retry delays change on every run. Long paths are shortened as in the rest of this guide (`$GOROOT/src/`, `$GOMODCACHE/`, `<user>`). Anything that could not be run is marked **Not verified**.

The README walkthrough (`backend-go/README.md`, *Queue walkthrough*) shows the queue's patterns step by step — schedule → job → retry → dead → re-queue, a crash and its recovery. This chapter does not repeat it: it explains how the parts work and how to find out what went wrong.

#### What exists after Epic 4

New since Epic 3:

| Package / file | Role |
|---|---|
| `cmd/ask/main.go` | wiring: boot order (migrate → pool → **boot recovery** → seed → handler registry → lane runners → scheduler load → HTTP → workers → scheduler loop) and the shutdown sequence, steps (1)–(4) in comments |
| `internal/jobs/queue.go` | `Queue`: `Enqueue` (insert in the caller's transaction, wake the lane after COMMIT), `Finish` (write a handler's result), `Recover` (boot recovery), `Notify` / `Notified` |
| `internal/jobs/lane.go` | `Runner`: the workers of one lane (`work` → `drain` → `runJob` → `call` → `finish`), the broadcast `notifier`, the DB-armed `laneTimer`, the shutdown grace |
| `internal/jobs/drain.go` | `NotifyAll`, `WaitIdle` and `Finished`: how `POST /internal/tick` knows the lanes are idle without polling the database |
| `internal/jobs/result.go`, `backoff.go` | the result values (`Done`, `Retry`, `RetryWith`, `Defer`, `Permanent`), the transition table to the row, full-jitter backoff (30 s doubling, cap 30 min) |
| `internal/jobs/payloads.go`, `registry.go` | job kinds, lanes, timeouts, max attempts, idempotency keys, payloads; the kind → handler map |
| `internal/scheduler/schedule.go`, `scheduler.go` | typed Bangkok schedules (`DailyAt`, `Every`, `IntervalInWindow`); `Load`, `DueCheck` (one transaction per due slot), the minute loop `Run`, `Stop` |
| `internal/pipeline/housekeeping.go`, `noop.go` | the job handlers: the daily purge; the dev-only `noop` (registered only with `SEED_DEMO_DATA=true`) |
| `internal/service/tick.go`, `stats.go`, `housekeeping.go` | the tick (due-check → wake both lanes → wait), the stats figures, the purge in one transaction |
| `internal/httpapi/internal.go` | the two operator handlers behind the machine guard (same rate limit and bearer check as the webhooks, with `INTERNAL_TOKEN`) |
| `internal/store/jobs.go`, `schedule_runs.go`, `housekeeping.go`, `stats.go` + `queries/jobs.sql`, `schedule_runs.sql`, `housekeeping.sql` | the SQL: claim, next `run_at`, finish, recover, interrupt, stats; migration `00007_create_jobs_and_schedule_runs.sql` |
| `internal/config` | `JOB_MAX_DEFERRALS`, `ANALYSIS_CONCURRENCY`, `SCHEDULER_ENABLED`, `TICK_MAX_JOBS`, `TICK_MAX_SECONDS` ([section 1](#environment-variables)) |

The job kinds (`internal/jobs/payloads.go`):

| Kind | Lane | Handler timeout | Max attempts | Idempotency key | Handler registered |
|---|---|---|---|---|---|
| `housekeeping` | `default` | 2 min | 3 | `date:<Bangkok date of the slot>` | yes (Story 4.5), schedule daily 03:30 Bangkok |
| `noop` | `default` | 2 min | set by the hand-written row | set by the row (`walkthrough:<name>` in the README) | only with `SEED_DEMO_DATA=true`; `Enqueue` refuses it |
| `ingest_news` | `default` | 5 min | 3 | `slot:<slot in RFC 3339 UTC>` | later (Story 5.3) |
| `analyze_article` | `analysis` | 90 s | 5 | `news:<news_id>:prompt:<version>` | later (Story 6.4) |
| `daily_brief`, `cluster_themes` | `default` | 3 min | 5 | `date:<Bangkok date of the slot>` | later (Stories 7.1, 7.2) |

A row of a kind whose handler is not registered yet is claimed and dies at once with `jobs: no handler registered for kind "…"` ([dead jobs](#a-job-is-dead)).

#### Start a server for this chapter

Two ways, depending on what you do:

- **Looking** (logs, SQL, stats): your dev server, `make run | tee -i /tmp/ask.log` on `localhost:8000` with the `ask` database. Put `LOG_LEVEL=debug` in `.env` while you debug the queue (four of its lines are DEBUG, [below](#the-log-lines-1)) and an `INTERNAL_TOKEN` (a throwaway `openssl rand -hex 32`, like `WEBHOOK_TOKEN` in [Epic 3](#turn-the-webhooks-on)) if you want the operator endpoints. `GET /internal/stats` only reads. A `POST /internal/tick` on `ask` is **not** read-only: its due-check enqueues today's housekeeping slot, which purges articles published more than 30 days ago ([my article disappeared](#my-article-disappeared)). The demo seed is dated relative to now, so this is harmless for seeded data, but it deletes old articles you backfilled.
- **Reproducing** (anything that writes, locks tables, kills the server or purges): **never on `ask`** — the first tick runs the housekeeping purge, and the reproductions below lock tables and kill the process. Run [README walkthrough step 0](../backend-go/README.md#queue-walkthrough-dev-only-story-47) **verbatim** in one terminal: it creates the scratch database `ask_walkthrough`, builds the binary into `$WT`, exports explicit variables (port 8765, `LOG_LEVEL=debug`, `SEED_DEMO_DATA=true`, `SCHEDULER_ENABLED=false`, a throwaway `INTERNAL_TOKEN`) and defines the helpers `start`, `stopsrv`, `tick`, `stats`, `logs`, `jobrows`; step 2 defines `noop` (insert a dev-only job row). For the reproductions that call a webhook, also run `export WEBHOOK_TOKEN="$(openssl rand -hex 32)"` **before** `start`.

Every SQL command of this chapter goes through one helper, so the same text works on both databases:

```bash
ASKDB=ask_walkthrough   # the reproductions' scratch database; set ASKDB=ask only in a terminal where you just look
qsql() { docker compose exec -T db psql -U ask -d "$ASKDB" -X -P pager=off "$@"; }
```

Check `echo $ASKDB` before any command below that deletes, updates or locks: every one of them is meant for `ask_walkthrough`, never for `ask`.

`qsql -c "…"` runs one statement; `qsql <<'SQL' … SQL` runs several, and only that form accepts `-v name=value` variables (`-v` does not work with `-c`, as in [Epic 2](#inspecting-the-data-with-psql)). There is no `-q`, so you see `UPDATE 1` / `UPDATE 0`. The reproductions also used two small helpers to show only the log lines a step wrote:

```bash
mark()  { L=$(wc -l < "$WT/ask.log"); }          # remember where the log ends now
since() { tail -n +$((L+1)) "$WT/ask.log"; }     # print what was written after the mark
```

On Neon the same SQL runs through `psql "$DATABASE_URL_DIRECT"`. **Not verified:** no Neon database exists until Epic 8.

#### The worker loop

Each lane runs a fixed number of worker goroutines, started by `Runner.Run` right after `http server started`: `default` has 1 (`default-1`), `analysis` has `ANALYSIS_CONCURRENCY` (default 2: `analysis-1`, `analysis-2`). The name is what `jobs.locked_by` shows. Every worker runs this loop (`internal/jobs/lane.go`):

```
work(ctx, abort, "default-1")                                     one goroutine per worker
  ┌─▶ ch := q.Notified(lane)          take the channel BEFORE looking for work (no lost wake-up)
  │   drain:
  │     while ctx alive:
  │       [Budget.Reserve]             analysis lane only, Epic 6 (nil today)
  │       ClaimJob  UPDATE jobs SET status='running', locked_at, locked_by
  │                 WHERE id = (SELECT … WHERE status='queued' AND lane=$1 AND run_at <= $now
  │                             ORDER BY … LIMIT 1 FOR UPDATE SKIP LOCKED) RETURNING *
  │          error → WARN "job claim failed", arm timer now+30 s, stop draining
  │          none  → leave the loop
  │       runJob: JobFromRow → timeout per kind → INFO "job started" → handler (panic → Retry)
  │               → Queue.Finish (result table) → INFO "job finished"
  │     NextJobRunAt  SELECT min(run_at) … WHERE status='queued' AND lane=$1
  │          a time → DEBUG "lane timer armed" (earliest wins, ≥ now+1 s)   NULL → DEBUG "lane idle"
  │   park(ch)                         counted for /internal/tick's idle detection
  │   select { <-ctx.Done(): return    ← shutdown: stop claiming
  └── <-ch }                           ← zero DB calls while waiting here
Who closes ch (Notify, a broadcast to every worker of the lane):
  Enqueue's AfterCommit hook · the lane timer (time.AfterFunc) · POST /internal/tick (NotifyAll) · boot (main)
```

What the loop means in practice:

- **Claim order.** The default lane takes the oldest `run_at` first (`ORDER BY j.run_at, j.id`); the analysis lane the newest article first (`ORDER BY j.sort_at DESC, j.id`, `sort_at` = the article's `published_at`). `FOR UPDATE SKIP LOCKED` lets two workers claim **different** rows at the same time instead of waiting for each other. The claim's "now" is the Go clock, not the database's `now()` ([why it matters](#the-db-armed-timer)).
- **Timeout.** The handler's context gets the kind's timeout ([kinds table](#what-exists-after-epic-4)), created **after** the claim, so time spent waiting in the queue does not count.
- **A panic** in a handler is recovered around that one job (`Runner.call`): ERROR `job handler panicked` (with `stack`), and the job is retried like `Retry`. **Not verified** by a run (no handler panics on purpose); the unit test `TestRunnerPanicIsRetry` (`internal/jobs/lane_test.go`) shows it.
- **A row the queue cannot run** — an unknown kind, or a kind on the wrong lane (a hand-edited row) — is written `dead` without calling the handler: ERROR `job dead` with no `job started` and no `job finished` before it (`runJob`, D-281). **Not verified** by a run. A kind with **no registered handler** is different: it is claimed and started, and `Registry.Handle` returns `Permanent` (README walkthrough step 9 shows the real lines).

The life of one job, real (the first tick on a fresh `ask_walkthrough`, sent with `-H 'X-Request-ID: dbg48-tick-1'`; all lines with that request id or `job_id` 1):

```
{"time":"2026-12-06T12:58:28.140789Z","level":"DEBUG","msg":"job enqueued","request_id":"dbg48-tick-1","job_id":1,"job_kind":"housekeeping","lane":"default"}
{"time":"2026-12-06T12:58:28.140826Z","level":"INFO","msg":"schedule slot enqueued","request_id":"dbg48-tick-1","schedule":"housekeeping","slot":"2026-12-05T20:30:00Z","job_kind":"housekeeping","catch_up":false}
{"time":"2026-12-06T12:58:28.143275Z","level":"INFO","msg":"job started","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1"}
{"time":"2026-12-06T12:58:28.146159Z","level":"INFO","msg":"housekeeping purged","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1","purged_themes":0,"purged_news":1,"purged_jobs":0}
{"time":"2026-12-06T12:58:28.146878Z","level":"INFO","msg":"job finished","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1","outcome":"purged","duration_ms":3}
{"time":"2026-12-06T12:58:28.151682Z","level":"INFO","msg":"http request","request_id":"dbg48-tick-1","method":"POST","path":"/internal/tick","status":200,"duration_ms":14}
```

The job carries the `request_id` of the request that enqueued it: `Enqueue` stores it in `jobs.request_id` (`SELECT request_id FROM jobs WHERE id = 1` → `dbg48-tick-1`), and every line the worker logs for the job repeats it. A job enqueued by the scheduler's own minute loop has none.

**Where to break** ([Delve](#3-delve-the-go-debugger)): `jobs.(*Runner).runJob` (every claimed row, before the handler; prints `row.ID`, `row.Attempts`, `row.Kind`), a handler such as `pipeline.HandleNoop` or `pipeline.(*Housekeeping).Handle`, and `jobs.(*Queue).Finish` (the result being written). A real stop in a handler, on the scratch server started under Delve ([how](#goroutine-dumps-sigquit-and-delve)) while `noop dlv '{"v":1,"mode":"done"}' 3` and `tick 5` ran in another terminal (colours removed, source listing cut):

```
(dlv) break pipeline.HandleNoop
Breakpoint 2 set at 0x102d1e1d0 for github.com/Suthidakhr/ASK/backend-go/internal/pipeline.HandleNoop() ./internal/pipeline/noop.go:27
(dlv) continue
> [Breakpoint 2] github.com/Suthidakhr/ASK/backend-go/internal/pipeline.HandleNoop() ./internal/pipeline/noop.go:27 (hits goroutine(27):1 total:1) (PC: 0x102d1e1d0)
=>  27:	func HandleNoop(ctx context.Context, job jobs.Job) jobs.Result {
(dlv) print job.ID
9
(dlv) print job.Attempts
0
(dlv) print job.Kind
"noop"
(dlv) stack
0  0x0000000102d1e1d0 in github.com/Suthidakhr/ASK/backend-go/internal/pipeline.HandleNoop
   at ./internal/pipeline/noop.go:27
1  0x0000000102d1bb9c in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Registry).Handle
   at ./internal/jobs/registry.go:41
2  0x0000000102d2bc28 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Registry).Handle-fm
   at <autogenerated>:1
3  0x0000000102d149d0 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).call
   at ./internal/jobs/lane.go:432
4  0x0000000102d14390 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).runJob
   at ./internal/jobs/lane.go:396
5  0x0000000102d13594 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).drain
   at ./internal/jobs/lane.go:317
6  0x0000000102d12dd4 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work
   at ./internal/jobs/lane.go:256
7  0x0000000102d1d248 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run.func1
   at ./internal/jobs/lane.go:222
8  0x0000000102713ae4 in runtime.goexit
   at $GOROOT/src/runtime/asm_arm64.s:1039
```

`job.Attempts` is the `attempts` column (attempts used so far), so the log's `attempt` for this run is 1. Delve stops the **whole process** at a breakpoint: the HTTP server, the other workers and the tick waiting for this job all pause, and the job's 2-minute handler timeout keeps counting in wall time. The session above was fed from a `dlv connect --init` command file, so the stop lasted only 68 ms (`"duration_ms":68` in `job finished`) and `tick 5` still answered `{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`. If you type the commands by hand, the stop lasts as long as you look: `tick 5` then gives up after 5 s with no output (curl's `--max-time`), and the job still finishes when you `continue`.

*Java comparison:* a worker is a consumer thread blocked on a `Condition`: `lock.lock(); try { while (!hasDueJob()) cond.awaitNanos(nanosUntilNextRunAt); } finally { lock.unlock(); }`. `Notify` closing the channel is `cond.signalAll()`; taking the channel **before** draining is checking the predicate while holding the lock, so a signal between "found nothing" and "wait" is not lost. Two differences: `select` waits on the notify, the timer and shutdown at once; and the predicate lives in PostgreSQL, so the "lock" that keeps two workers off one job is the row lock of `FOR UPDATE SKIP LOCKED`, not a JVM monitor. The lane's shutdown is `ExecutorService.shutdown()` → `awaitTermination(20 s)` → `shutdownNow()` ([below](#leases-boot-recovery-and-shutdown)).

#### Post-commit notify: why a lane wakes only after COMMIT

`Queue.Enqueue` inserts the job **inside the caller's transaction** (a slot's `schedule_runs` row, later an article and its analysis job): the job exists if and only if the caller's data commits (transactional outbox, D-014). It wakes the lane through `tx.AfterCommit(…)`, which `store.WithTx` runs only after a successful COMMIT ([Epic 2: transactions](#transactions-storewithtx-and-aftercommit)). The hook does two things: `Notify(lane)` and the DEBUG line `job enqueued`. It is registered **only when a row was inserted**: a duplicate (same kind + key, `ON CONFLICT DO NOTHING`) registers nothing and logs nothing.

Why not wake the worker right after the INSERT? Under READ COMMITTED another connection cannot see the row until COMMIT:

```
enqueuing transaction                      woken worker (its own connection)
BEGIN
INSERT INTO jobs …          ── wake ──▶   ClaimJob: the row is not visible → nothing claimed
                                           NextJobRunAt: min(run_at) is NULL → DEBUG "lane idle"
                                           park, wait on the notify channel
COMMIT                                     (nobody wakes it again)
                                           the job waits for an unrelated enqueue, a tick or a restart
```

That is the "stranded job" the post-commit hook prevents. In the log, `job enqueued` (the hook, right after COMMIT, on the due-check's goroutine) always comes before `schedule slot enqueued` (logged by `DueCheck` after `WithTx` returned). `job started` comes from the woken worker on another goroutine. It usually comes last, as in the lines above (37 µs and 2.4 ms apart), but nothing orders it against the other two. `job started` before `schedule slot enqueued` is normal, not a pre-commit wake-up.

*Java comparison:* `TransactionSynchronization.afterCommit()` registered through `TransactionSynchronizationManager.registerSynchronization`: runs only after a successful COMMIT, never on rollback. Publishing the "new job" event inside the `@Transactional` method, or in `beforeCommit()`, is exactly the strand bug above.

The tests that prove it: `TestLaneRunsJobAfterCommit` and `TestLaneNeverRunsRolledBackJob` (`internal/jobs`), `TestLaneNotifiedOnlyAfterCommit` (`internal/scheduler`); [run one](#running-one-queue-integration-test). When the hook does **not** fire, see [post-commit hook not firing](#post-commit-hook-not-firing).

#### The DB-armed timer

A job that is not due yet (a retry after its backoff, a deferral, a scheduled `run_at`) needs something to wake its lane at the right time. That is the **lane timer** (`laneTimer`, one per lane, a `time.AfterFunc` that calls the lane's `Notify` when it fires). Rules:

- After **every** drain the worker reads the lane's earliest queued `run_at` from the database (`NextJobRunAt`, `SELECT min(run_at) … WHERE status = 'queued' AND lane = $1`) and arms the timer for it. The next `run_at` is never kept only in memory, so a restart, a hand-written row or another worker's retry are all seen.
- **Earliest wins:** a later target does not replace an earlier one that is still pending. A target that is not in the future becomes **now + 1 s** (another worker is claiming that row; look again shortly instead of spinning). `lane timer armed` is logged only when the deadline **changes**. A drain that keeps an earlier pending deadline writes no line.
- After a database error (`job claim failed` or `lane timer lookup failed`, WARN) the timer is armed for **now + 30 s**, so due jobs are not stranded by a short outage ([idle with remaining](#tick-says-idle-but-remaining--0)).
- `NULL` (no queued job in the lane) arms nothing and logs DEBUG `lane idle`. An idle lane makes **zero** database calls until something notifies it.
- The timer is not cancelled when the job runs earlier (a tick, an enqueue). When it fires anyway, the workers drain, find nothing due and park again — harmless.

Real (`noop timer '{"v":1,"mode":"retry"}' 3`, then `tick`): the job asked for a retry, and right after the tick the next `run_at` in the database and the armed timer were the same instant to the microsecond:

```bash
qsql <<'SQL'
SELECT lane, min(run_at) AS next_run_at, date_trunc('second', min(run_at) - now()) AS due_in,
       count(*) FILTER (WHERE run_at <= now()) AS due_now
FROM jobs WHERE status = 'queued' GROUP BY lane ORDER BY lane;
SQL
```
```
  lane   |          next_run_at          |  due_in  | due_now 
---------+-------------------------------+----------+---------
 default | 2026-12-06 12:59:34.516492+00 | 00:00:21 |       0
(1 row)

```
```
{"time":"2026-12-06T12:59:12.690772Z","level":"DEBUG","msg":"lane timer armed","lane":"default","next_run_at":"2026-12-06T12:59:34.516492Z"}
```

No request was made after that tick. The timer alone ran attempt 2 at 12:59:34.521 (5 ms after `next_run_at`), which asked for another retry (backoff ceiling 60 s for attempt 2, drawn: 55.6 s); the timer ran attempt 3 at 13:00:30.096, and the job died (`max_attempts` 3):

```
{"time":"2026-12-06T12:59:34.521411Z","level":"INFO","msg":"job started","job_id":6,"attempt":2,"lane":"default"}
{"time":"2026-12-06T12:59:34.522752Z","level":"DEBUG","msg":"lane timer armed","lane":"default","next_run_at":"2026-12-06T13:00:30.086166Z"}
{"time":"2026-12-06T13:00:30.096187Z","level":"INFO","msg":"job started","job_id":6,"attempt":3,"lane":"default"}
{"time":"2026-12-06T13:00:30.097372Z","level":"ERROR","msg":"job dead","job_id":6,"attempt":3,"outcome":"failed","err":"pipeline: noop: retry requested by the payload","lane":"default"}
```

(lines selected and keys trimmed with `jq`, which also changed the key order; the only `http request` line between 12:59:12 and 13:00:30 was the tick itself.)

**Two clocks.** The claim compares `run_at` with the **Go** clock (`run_at <= $now`, D-274), while hand-written SQL uses the **database's** `now()`. If the Go clock is **behind** the database's, a row you insert "for now" is "not due yet" for the worker. The timer is armed for that `run_at`, so the row starts late by the **whole** skew (seconds or minutes, however large). The now + 1 s floor applies only to targets that are already due. README walkthrough step 0 prints both clocks side by side; compare them when a hand-written row starts late.

*Java comparison (Quartz JDBC JobStore):* Quartz's scheduler thread acquires the next triggers from `QRTZ_TRIGGERS`, serialised across nodes by a row lock on `QRTZ_LOCKS` (`SELECT … FOR UPDATE`), then sleeps until the next fire time — and it wakes every `idleWaitTime` (30 s by default) even when nothing is scheduled. Here `SKIP LOCKED` lets workers claim different rows concurrently instead of queueing on one lock row, and an idle lane makes no database call at all (Neon free tier, D-037).

#### Leases, boot recovery and shutdown

A claimed row is `running` with a **lease**: `locked_at` (Go clock at the claim) and `locked_by` (the worker name). There is no lease expiry: the service runs as a single instance, so a `running` row is either being worked on by this process or was left behind by a previous one. Real, while a 30 s `noop` ran:

```bash
qsql <<'SQL'
SELECT id, kind, lane, locked_by, locked_at, date_trunc('second', now() - locked_at) AS running_for, attempts, max_attempts
FROM jobs WHERE status = 'running' ORDER BY locked_at;
SQL
```
```
 id | kind |  lane   | locked_by |           locked_at           | running_for | attempts | max_attempts 
----+------+---------+-----------+-------------------------------+-------------+----------+--------------
  8 | noop | default | default-1 | 2026-12-06 13:01:19.057828+00 | 00:00:03    |        0 |            3
(1 row)

```

**`locked_by` cannot tell a live lease from a stale one:** every process names its workers `default-1`, `analysis-1`, …, so after a restart the same name means a different worker (DW-91 b). Use this rule instead: a `running` row is **stale** when no server is running, or — with a server up — when it has been running longer than its kind's timeout + 5 s (the handler's context has expired and the result write has its own 5 s bound).

**Boot recovery** (`Queue.Recover`, D-092, D-296) runs before any worker claims and before the port opens: one `UPDATE` re-queues **every** `running` row (the previous process is gone), counts the lost run as **one attempt**, and marks the row `dead` (outcome `failed`) if that reaches `max_attempts` — so a job that crashes the process cannot crash-loop it forever. The real boot after the process above was killed with SIGQUIT ([goroutine dumps](#goroutine-dumps-sigquit-and-delve)):

```
{"time":"2026-12-06T13:01:22.409814Z","level":"INFO","msg":"service configured"}
{"time":"2026-12-06T13:01:22.41769Z","level":"INFO","msg":"migrations applied"}
{"time":"2026-12-06T13:01:22.422178Z","level":"WARN","msg":"job recovered","job_id":8,"attempt":1}
{"time":"2026-12-06T13:01:22.427162Z","level":"INFO","msg":"demo data seeded"}
{"time":"2026-12-06T13:01:22.427181Z","level":"INFO","msg":"lane started"}
{"time":"2026-12-06T13:01:22.427187Z","level":"INFO","msg":"lane started"}
{"time":"2026-12-06T13:01:22.427543Z","level":"INFO","msg":"schedule loaded"}
{"time":"2026-12-06T13:01:22.427946Z","level":"INFO","msg":"http server started"}
{"time":"2026-12-06T13:01:22.427973Z","level":"INFO","msg":"scheduler disabled"}
{"time":"2026-12-06T13:01:22.429224Z","level":"INFO","msg":"job started","job_id":8,"attempt":2}
```

(keys trimmed). The full recovery line is `{"time":"2026-12-06T13:01:22.422178Z","level":"WARN","msg":"job recovered","job_id":8,"job_kind":"noop","lane":"default","attempt":1}`: here `attempt` is the attempt **lost**, not the next run. The row just after the boot (recovery had re-queued it, and the new worker had already claimed it again, so it is `running` with `attempts` 1), and after the rerun:

```
 id | status  | attempts | outcome |                              last_error                              
----+---------+----------+---------+----------------------------------------------------------------------
  8 | running |        1 |         | jobs: the process stopped while this job was running (boot recovery)
(1 row)

 id |  status   | attempts | outcome |                              last_error                              
----+-----------+----------+---------+----------------------------------------------------------------------
  8 | succeeded |        1 | noop    | jobs: the process stopped while this job was running (boot recovery)
(1 row)
```

Counting the lost run is D-296, and it is **still open for the owner** (⏳ D-313): if it is reverted, recovery re-queues with `attempts` unchanged and the row above would show `attempts` 0. A recovered row that reaches `max_attempts` logs ERROR `job dead` instead of `job recovered`, with `err` `jobs: the process stopped while this job was running (boot recovery)`.

**Graceful shutdown** (SIGTERM or Ctrl-C, `main.go` steps (1)–(4)): (1) stop the scheduler loop and refuse every later due-check (`scheduler stopped`, only when `SCHEDULER_ENABLED=true`); (2) the workers stop claiming, running handlers get **20 s** (`jobs.ShutdownGrace`), then the lane cancels them (`lane shutdown grace expired`) and re-queues their jobs as `interrupted` — `run_at` = now, **no attempt used** (D-093) — then `workers stopped`; (3) wait for the HTTP drain; (4) close the pool. The HTTP server drains **in parallel** on its own goroutine (`httpapi.Serve` logs `shutting down` and `server stopped`). So only the order *within* each pair is fixed: `scheduler stopped` before `workers stopped`, and `shutting down` before `server stopped`. The two pairs interleave in any order (D-375). Real, with a 30 s `noop` running and a tick waiting for it when SIGTERM came:

```
{"time":"2026-12-06T13:04:44.067729Z","level":"INFO","msg":"shutting down"}
{"time":"2026-12-06T13:04:44.067807Z","level":"INFO","msg":"tick refused: shutting down","request_id":"dbg48-tick-503"}
{"time":"2026-12-06T13:04:44.070784Z","level":"INFO","msg":"http request","request_id":"dbg48-tick-503","path":"/internal/tick","status":503}
{"time":"2026-12-06T13:04:44.071575Z","level":"INFO","msg":"server stopped"}
{"time":"2026-12-06T13:05:04.06978Z","level":"WARN","msg":"lane shutdown grace expired"}
{"time":"2026-12-06T13:05:04.073737Z","level":"WARN","msg":"job interrupted","job_id":11,"attempt":1,"outcome":"interrupted"}
{"time":"2026-12-06T13:05:04.073781Z","level":"INFO","msg":"job finished","job_id":11,"attempt":1,"outcome":"interrupted"}
{"time":"2026-12-06T13:05:04.073813Z","level":"INFO","msg":"workers stopped"}
```

(keys trimmed). Afterwards the row was `queued`, `attempts` 0, outcome `interrupted`; the next start ran it at once. With the scheduler loop on and nothing running, two shutdowns in a row both wrote `scheduler stopped` to the file **before** `shutting down` — whose own timestamp is 13 µs earlier (`…50.661833Z` vs `…50.66182Z`): the two goroutines log independently, so neither the line order nor the timestamps tell you which step "came first" across the pairs.

```
{"time":"2026-12-06T13:06:50.661833Z","level":"INFO","msg":"scheduler stopped"}
{"time":"2026-12-06T13:06:50.66182Z","level":"INFO","msg":"shutting down"}
{"time":"2026-12-06T13:06:50.661889Z","level":"INFO","msg":"workers stopped"}
{"time":"2026-12-06T13:06:50.661946Z","level":"INFO","msg":"server stopped"}
```

A handler that ignores its context keeps `Run` waiting after the grace; a **second** SIGTERM/Ctrl-C force-quits (no `interrupted` write: the row stays `running` and costs an attempt at the next boot; from `main.go`, **Not verified** by a run). The deterministic test of the step (1)/(2) order is deferred to Story 8.3 (DW-84).

*Java comparison:* boot recovery is Quartz's `requestsRecovery` (re-firing the jobs recorded in `QRTZ_FIRED_TRIGGERS` at start-up). The shutdown is `ExecutorService.shutdown()` → `awaitTermination(20 s)` → `shutdownNow()`, with a cancelled `ctx` as Go's cooperative `Thread.interrupt()`; `Scheduler.Stop()` is `shutdown()` rejecting later submissions (`RejectedExecutionException` → 503 on a tick).

#### The scheduler

Schedules are evaluated in **`Asia/Bangkok`** and stored and logged in **UTC**. The only one registered today is `housekeeping`, daily at **03:30 Bangkok = 20:30:00Z the previous UTC day**. Each schedule's last handled slot lives in `schedule_runs` and in memory; at boot `Scheduler.Load` reads it (one query) and logs it:

```
{"time":"2026-12-06T12:58:28.012597Z","level":"INFO","msg":"schedule loaded","schedule":"housekeeping","job_kind":"housekeeping","last_slot":null,"next_slot":"2026-12-06T20:30:00Z"}
```

`last_slot` `null` = the schedule never ran: its **most recent** slot (here 2026-12-05T20:30:00Z, i.e. 03:30 Bangkok on the 6th) is enqueued at the first due-check. So a fresh database runs the purge at the first tick, or **at boot** when the minute loop is on, because the loop's first due-check runs at once (D-318, D-340). Convert a UTC slot to Bangkok time in SQL (real):

```bash
qsql -c "SELECT timestamptz '2026-12-06T20:30:00Z' AT TIME ZONE 'Asia/Bangkok' AS next_slot_bangkok"
```
```
  next_slot_bangkok  
---------------------
 2026-12-07 03:30:00
(1 row)
```

How a slot becomes a job:

- **The due-check** (`DueCheck`): for each schedule, the most recent slot at "now"; if it is not after the last handled slot, nothing happens — **no database call, no log line**. With `SCHEDULER_ENABLED=true` the minute loop (`Run`) runs one due-check at once at boot, then one per minute; a real 65 s with the loop on and nothing due wrote **0** log lines. With `false` only `POST /internal/tick` runs it.
- **One transaction per due slot** (`writeSlot`): `Enqueue` the job (key `date:<Bangkok date>` for daily kinds, `slot:<RFC 3339 UTC>` for ingest) **and** upsert the `schedule_runs` row, then COMMIT; the lane wakes after COMMIT. Outcomes: INFO `schedule slot enqueued` (`catch_up` `true` when earlier missed slots were skipped), INFO `schedule slot duplicate` (the job of that key already existed — the slot counts as handled), WARN `schedule enqueue failed` (rolled back: no job, no row; retried at the next due-check).
- **Catch-up** enqueues only the **most recent** missed slot, never one job per missed slot. A real `catch_up: true` was not produced here (it needs a `last_slot` at least two days old with no job for today's key); **Not verified** by a run — the unit tests `TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot` and `TestCatchUpOverAWeekend` (`internal/scheduler`) show it.
- **AI-gated schedules** (Epic 7's brief and themes) skip their slot in memory while AI is disabled: DEBUG `schedule slot skipped`, no job, no database call. None is registered yet: **Not verified**.

Boot with the loop on (`SCHEDULER_ENABLED=true`), nothing due (today's slot already handled):

```
{"time":"2026-12-06T13:05:14.698426Z","level":"INFO","msg":"schedule loaded","schedule":"housekeeping","last_slot":"2026-12-05T20:30:00Z","next_slot":"2026-12-06T20:30:00Z"}
{"time":"2026-12-06T13:05:14.698621Z","level":"INFO","msg":"http server started"}
{"time":"2026-12-06T13:05:14.698633Z","level":"INFO","msg":"scheduler started","schedules":1}
```

(keys trimmed). With `SCHEDULER_ENABLED=false` the last line is `{"time":"2026-12-06T12:58:28.013502Z","level":"INFO","msg":"scheduler disabled","schedules":1}` (real, first boot) and no slot fires on its own.

*Java comparison:* the minute loop is `ScheduledExecutorService.scheduleAtFixedRate` with an initial delay of 0; `schedule_runs.last_slot` plays the role of a Quartz trigger's `PREV_FIRE_TIME`, and catch-up of only the most recent missed slot is Quartz's `MISFIRE_INSTRUCTION_FIRE_ONCE_NOW`.

#### The log lines

The complete list, with every key, is the README's [*Logs* table](../backend-go/README.md#logs); here are the Epic 4 lines grouped by when you see them. Four of them are **DEBUG** — `job enqueued`, `lane timer armed`, `lane idle`, `schedule slot skipped` — so run with `LOG_LEVEL=debug` when you debug the queue; at the default `info` you cannot tell "the hook fired" from "it did not".

| Situation | `msg` | Level | Keys (besides `time`, `level`, `msg`) |
|---|---|---|---|
| boot | `job recovered` / `job dead` | WARN / ERROR | `job_id`, `job_kind`, `lane`, `attempt` (the attempt **lost**); `job dead` adds `outcome`, `err` |
| boot | `lane started` | INFO | `lane`, `workers` |
| boot | `schedule loaded`, `schedule last_slot in future` | INFO, WARN | `schedule`, `job_kind` (loaded only), `last_slot`, `next_slot` |
| boot | `scheduler started` / `scheduler disabled` | INFO | `schedules` |
| boot | `internal routes disabled: INTERNAL_TOKEN not set` | INFO | — |
| one job | `job enqueued` | DEBUG | `job_id`, `job_kind`, `lane` |
| one job | `job started` | INFO | `job_id`, `job_kind`, `lane`, `attempt` |
| one job | `housekeeping purged` | INFO | job keys + `purged_themes`, `purged_news`, `purged_jobs` |
| one job | `job finished` | INFO | job keys + `outcome`, `duration_ms` |
| retry / dead | `job retry scheduled`, `job deferred` | WARN | job keys + `err` / `outcome` |
| retry / dead | `job dead` | ERROR | job keys + `outcome` (`failed` or `deferral_limit`), `err` (absent for `deferral_limit`) |
| retry / dead | `job handler panicked` | ERROR | job keys + `err`, `stack` |
| retry / dead | `job finish failed` | ERROR | job keys + `err` |
| timer | `lane timer armed` | DEBUG | `lane`, `next_run_at` |
| timer | `lane idle` | DEBUG | `lane` |
| timer | `job claim failed`, `lane timer lookup failed` | WARN | `lane`, `err` |
| shutdown | `scheduler stopped`, `workers stopped` (and the HTTP pair `shutting down`, `server stopped`) | INFO | — |
| shutdown | `lane shutdown grace expired` | WARN | `lane` |
| shutdown | `job interrupted` / `job interrupt failed` | WARN / ERROR | job keys + `outcome` / `err` |
| scheduler | `schedule slot enqueued` | INFO | `schedule`, `slot`, `job_kind`, `catch_up` |
| scheduler | `schedule slot duplicate` | INFO | `schedule`, `slot`, `job_kind` |
| scheduler | `schedule slot skipped` | DEBUG | `schedule`, `slot` |
| scheduler | `schedule enqueue failed` | WARN | `schedule`, `slot`, `err` |
| operator | `tick refused: shutting down` | INFO | `request_id` (client got 503) |
| operator | `tick failed`, `stats failed` | ERROR | `request_id`, `err` (client got 500) |
| operator | `tick write deadline not extended` | WARN | `request_id`, `err` |

"Job keys" = `job_id`, `job_kind`, `lane`, `attempt`, plus `request_id` when the job was enqueued by a request. Scheduler lines written during a tick carry the tick's `request_id` too. **`attempt` is the run number** (`attempts + 1`): the first run of a job logs `attempt` 1 while the row's `attempts` is still 0. The exceptions are `job recovered` and the recovery `job dead` at boot, where `attempt` is the attempt that was lost (the row's new `attempts`).

#### Following one job

`job_id` is a JSON **number**, so compare it with a number:

```bash
jq -c 'select(.job_id == 1)' "$WT/ask.log"      # on your dev server: /tmp/ask.log
```
```
{"time":"2026-12-06T12:58:28.140789Z","level":"DEBUG","msg":"job enqueued","request_id":"dbg48-tick-1","job_id":1,"job_kind":"housekeeping","lane":"default"}
{"time":"2026-12-06T12:58:28.143275Z","level":"INFO","msg":"job started","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1"}
{"time":"2026-12-06T12:58:28.146159Z","level":"INFO","msg":"housekeeping purged","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1","purged_themes":0,"purged_news":1,"purged_jobs":0}
{"time":"2026-12-06T12:58:28.146878Z","level":"INFO","msg":"job finished","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1","outcome":"purged","duration_ms":3}
```

`jq -c 'select(.job_id == "1")' "$WT/ask.log" | wc -l` printed `0`: a string never equals a number in `jq`. (These two ran before the SIGQUIT below; on a log that also holds a dump, use the `-R` form at the end of this section.)

A timeline of one job (job 6, the retry job of [the timer section](#the-db-armed-timer), after it was re-queued and fixed in [the SQL section](#sql-for-the-queue)):

```bash
jq -rR 'fromjson? // empty | select(.job_id == 6) | [.time[11:23], .level, .msg, (.attempt // "-" | tostring), (.outcome // "-"), (.err // "-")] | @tsv' "$WT/ask.log"
```
```
12:59:12.689	INFO	job started	1	-	-
12:59:12.690	WARN	job retry scheduled	1	-	pipeline: noop: retry requested by the payload
12:59:12.690	INFO	job finished	1	retry	-
12:59:34.521	INFO	job started	2	-	-
12:59:34.522	WARN	job retry scheduled	2	-	pipeline: noop: retry requested by the payload
12:59:34.522	INFO	job finished	2	retry	-
13:00:30.096	INFO	job started	3	-	-
13:00:30.097	ERROR	job dead	3	failed	pipeline: noop: retry requested by the payload
13:00:30.097	INFO	job finished	3	failed	-
13:02:30.503	INFO	job started	1	-	-
13:02:30.504	INFO	job finished	1	noop	-
```

The last two lines are the run after the re-queue: `attempts` was reset to 0, so the run number starts at 1 again. Every job that died, and the request that enqueued a job:

```bash
jq -cR 'fromjson? // empty | select(.msg == "job dead") | {time, job_id, job_kind, attempt, outcome, err}' "$WT/ask.log"
jq -cR --arg r dbg48-tick-1 'fromjson? // empty | select(.request_id == $r) | {time, level, msg, job_id, status} | with_entries(select(.value != null))' "$WT/ask.log"
```
```
{"time":"2026-12-06T13:00:30.097372Z","job_id":6,"job_kind":"noop","attempt":3,"outcome":"failed","err":"pipeline: noop: retry requested by the payload"}
```
```
{"time":"2026-12-06T12:58:28.140789Z","level":"DEBUG","msg":"job enqueued","job_id":1}
{"time":"2026-12-06T12:58:28.140826Z","level":"INFO","msg":"schedule slot enqueued"}
{"time":"2026-12-06T12:58:28.143275Z","level":"INFO","msg":"job started","job_id":1}
{"time":"2026-12-06T12:58:28.146159Z","level":"INFO","msg":"housekeeping purged","job_id":1}
{"time":"2026-12-06T12:58:28.146878Z","level":"INFO","msg":"job finished","job_id":1}
{"time":"2026-12-06T12:58:28.151682Z","level":"INFO","msg":"http request","status":200}
```

To go from a job to its request, read `jobs.request_id` (`qsql -c "SELECT id, kind, idempotency_key, request_id FROM jobs WHERE id = 1"` → `dbg48-tick-1`), then filter by that request id as above. A job enqueued by the minute loop or written by hand has no `request_id`.

**A log that is not pure JSON.** `jq` stops at the first line that is not JSON: after a [SIGQUIT dump](#goroutine-dumps-sigquit-and-delve) in `$WT/ask.log`, plain `jq -c 'select(.job_id == 1)' "$WT/ask.log"` printed `jq: parse error: Invalid numeric literal at line 146, column 8` (exit 5), and so did the walkthrough's `logs` helper. Read such a file with `jq -cR 'fromjson? // empty | …'`, as in the three commands above that use it (§2 uses the same form for `make run 2>&1`).

#### Operator endpoints: `/internal/tick` and `/internal/stats`

Both need `INTERNAL_TOKEN` on the server and the same value in your shell; both share the machine-route rate limit with the webhooks ([Epic 3](#how-a-webhook-request-flows)). Contract: [`docs/api.md`, *Operator endpoints*](api.md#operator-endpoints-internal).

```bash
curl -s -X POST --max-time 270 -H "Authorization: Bearer $INTERNAL_TOKEN" -H 'X-Request-ID: dbg48-tick-2' localhost:8000/internal/tick; echo
curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" -H 'X-Request-ID: dbg48-stats-1' localhost:8000/internal/stats | jq .
```
```
{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}
{
  "version": "2.0.0",
  "ai": "disabled",
  "generated_at": "2026-12-06T13:04:33.349313Z",
  "queue": {
    "lanes": {
      "analysis": {
        "queued": 0,
        "running": 0,
        "dead": 0,
        "deferred": 0
      },
      "default": {
        "queued": 0,
        "running": 0,
        "dead": 0,
        "deferred": 0
      }
    },
    "oldest_queued_age_seconds": null,
    "deferred_by_outcome": {
      "deferred_budget": 0,
      "deferred_overloaded": 0
    }
  },
  "schedules": {
    "housekeeping": {
      "last_slot": "2026-12-05T20:30:00.000000Z",
      "last_success_at": "2026-12-06T12:58:58.921305Z"
    }
  },
  "articles": {
    "ingested_24h": 0,
    "analysed_24h": 0,
    "analysed_within_5m_pct_24h": null,
    "analysed_within_5m_pct_7d": null
  },
  "claude": {
    "budget_usd": null,
    "spent_today_usd": 0,
    "reserved_usd": 0,
    "analysis_spent_today_usd": 0,
    "analysis_share": 0
  }
}
```

**The tick** runs the scheduler's due-check (catch-up included), wakes every worker of both lanes, and waits — without polling the database — until all workers are parked, or a limit is hit. The body:

| Field | Meaning |
|---|---|
| `enqueued` | jobs newly inserted by this tick's due-check (a `schedule slot duplicate` is not counted) |
| `processed` | job results written while the tick waited: **any** result (done, retry, deferral, dead), including jobs that started before the tick and jobs woken by a **concurrent** tick — two overlapping ticks can both count the same result (D-355). Not counted: an `interrupted` re-queue, a failed write |
| `remaining` | queued jobs **due now**, both lanes, counted when the tick ends; a retry waiting for its backoff is not counted |
| `stopped_by` | `idle` (every worker parked), `max_jobs` (at least `TICK_MAX_JOBS` results written while some worker was still busy, default 20), `max_seconds` (`TICK_MAX_SECONDS` passed, default 240) |

A real `max_seconds` (server restarted with `TICK_MAX_SECONDS=2`, a `noop` that sleeps 5 s; `noop` prints the new job's id, cut from the output):

```bash
stopsrv TERM; export TICK_MAX_SECONDS=2; start
noop slow '{"v":1,"mode":"done","sleep_ms":5000}' 3; time tick
# afterwards: unset TICK_MAX_SECONDS; stopsrv TERM; start
```
```
{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"max_seconds"}

real	0m2.014s
```

`remaining` is 0 because the job was `running` (not queued) when the tick gave up; it finished `succeeded` 3 s later on its own. A tick blocks for about `TICK_MAX_SECONDS`, plus the due-check's slot writes and the final `remaining` count (bounded by 5 s). The server extends that request's write deadline to `TICK_MAX_SECONDS` + 15 s, so give `curl` a `--max-time` above that (the 270 above). Without `INTERNAL_TOKEN` the routes do not exist. Real boot line, then a tick with any token (`curl -s -w ' %{http_code}\n' -X POST -H 'Authorization: Bearer x' localhost:8000/internal/tick`):

```
{"time":"2026-12-06T13:04:41.446763Z","level":"INFO","msg":"internal routes disabled: INTERNAL_TOKEN not set"}
{"detail":"Not Found"} 404
```

During a graceful shutdown a tick answers **503** `{"detail":"Service Unavailable"}` with INFO `tick refused: shutting down` (real lines in [shutdown](#leases-boot-recovery-and-shutdown)).

**The stats** (`GET /internal/stats`) are three aggregate queries; each call wakes the database, so never point a health check at it. `queue.lanes.<lane>` counts `queued` / `running` / `dead` rows (succeeded rows are not counted; `deferred` is a subset of `queued`). `oldest_queued_age_seconds` is the age of the oldest queued job that is **due** (`null` when none is due — a job waiting for its backoff does not count, D-358). `schedules.<name>.last_slot` comes from `schedule_runs`; `last_success_at` is the newest `finished_at` of a succeeded job **of that schedule's job kind** — a hand-enqueued job of the same kind, or a second schedule of the same kind, moves it too (DW-90). `articles` and `claude` are placeholders until Epics 5–6. A compact view:

```bash
curl -s -H "Authorization: Bearer $INTERNAL_TOKEN" localhost:8000/internal/stats \
  | jq -c '{lanes: .queue.lanes, oldest_due_s: .queue.oldest_queued_age_seconds, schedules}'
```
```
{"lanes":{"analysis":{"queued":0,"running":0,"dead":0,"deferred":0},"default":{"queued":0,"running":0,"dead":0,"deferred":0}},"oldest_due_s":null,"schedules":{"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T12:58:58.921305Z"}}}
```

#### SQL for the queue

Run these through `qsql` ([set-up](#start-a-server-for-this-chapter)). All outputs are from `ask_walkthrough` during the reproductions of this chapter. Each was taken at the moment its text describes, not all at one point in time: Q1 and Q2 show job 6 before its re-queue, and Q8 shows a later state.

**Q1 — queued, running and dead jobs by lane and kind, and the rows themselves:**

```bash
qsql <<'SQL'
SELECT lane, kind, status, count(*) AS jobs, min(run_at) AS oldest_run_at, max(updated_at) AS last_change
FROM jobs WHERE status IN ('queued', 'running', 'dead')
GROUP BY lane, kind, status ORDER BY lane, kind, status;
SELECT id, lane, kind, status, attempts AS att, max_attempts AS max, outcome, run_at, locked_by, left(last_error, 60) AS last_error
FROM jobs WHERE status <> 'succeeded' ORDER BY lane, status, run_at LIMIT 50;
SQL
```
```
  lane   | kind | status | jobs |         oldest_run_at         |          last_change          
---------+------+--------+------+-------------------------------+-------------------------------
 default | noop | dead   |    1 | 2026-12-06 13:00:30.086166+00 | 2026-12-06 13:00:30.096254+00
(1 row)

 id |  lane   | kind | status | att | max | outcome |            run_at             | locked_by |                   last_error                   
----+---------+------+--------+-----+-----+---------+-------------------------------+-----------+------------------------------------------------
  6 | default | noop | dead   |   3 |   3 | failed  | 2026-12-06 13:00:30.086166+00 |           | pipeline: noop: retry requested by the payload
(1 row)

```

**Q2 — one job's full row** (then its log lines with `jq -c 'select(.job_id == 6)'`, [above](#following-one-job)):

```bash
qsql -v id=6 <<'SQL'
\x on
SELECT * FROM jobs WHERE id = :id;
SQL
```
```
Expanded display is on.
-[ RECORD 1 ]---+-----------------------------------------------
id              | 6
kind            | noop
lane            | default
payload         | {"v": 1, "mode": "retry"}
idempotency_key | walkthrough:timer
status          | dead
attempts        | 3
max_attempts    | 3
deferrals       | 0
run_at          | 2026-12-06 13:00:30.086166+00
sort_at         | 2026-12-06 12:59:12.667136+00
locked_at       | 
locked_by       | 
last_error      | pipeline: noop: retry requested by the payload
outcome         | failed
request_id      | 
created_at      | 2026-12-06 12:59:12.667136+00
updated_at      | 2026-12-06 13:00:30.096254+00
finished_at     | 2026-12-06 13:00:30.096254+00

```

`request_id` is empty: this row was written by hand (the walkthrough's `noop`), not by `Enqueue` during a request.

**Q3 — the next `run_at` per lane** (what the lane timer is armed for; real output in [the timer section](#the-db-armed-timer)). `due_now` > 0 with nothing running means the lane was not woken ([stuck queued](#a-job-is-stuck-queued)):

```bash
qsql <<'SQL'
SELECT lane, min(run_at) AS next_run_at, date_trunc('second', min(run_at) - now()) AS due_in,
       count(*) FILTER (WHERE run_at <= now()) AS due_now
FROM jobs WHERE status = 'queued' GROUP BY lane ORDER BY lane;
SQL
```

**Q4 — re-queue a dead job.** Fix the cause first (here the payload asked for a retry every time), then:

```bash
qsql -c "UPDATE jobs SET payload = jsonb_set(payload, '{mode}', '\"done\"') WHERE id = 6"
qsql -v id=6 <<'SQL'
UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=:id AND status='dead';
SQL
```
```
UPDATE 1
UPDATE 1
```

This is the re-queue query of the epic and the architecture plus two additions (D-383): `AND status='dead'` — aimed by mistake at a `running` row, the unguarded query would create a second claimable copy while the first run is still going (a double run; from Epic 6 a double paid Claude call) — and `updated_at=now()`, so "last change" queries stay true. On a row that is not dead it changes nothing (job 8, `succeeded`):

```bash
qsql -c "UPDATE jobs SET status='queued', run_at=now(), attempts=0, updated_at=now() WHERE id=8 AND status='dead'"
```
```
UPDATE 0
```

`attempts=0` gives the job its full `max_attempts` again. Left at `max_attempts`, the very next failure would make it `dead` at once (the transition caps `attempts` at `max_attempts`, so `ck_jobs_attempts`, `attempts <= max_attempts`, holds either way). Q4 does **not** reset `deferrals`. For a job that died with outcome `deferral_limit`, add `deferrals=0` (`SET status='queued', run_at=now(), attempts=0, deferrals=0, updated_at=now()`), or its next deferral kills it again at once (**Not verified**: nothing defers before Epic 6).

**A hand `UPDATE` wakes no lane** (no `Enqueue`, no after-commit hook): two seconds later the row was still `queued`; a tick ran it:

```
 id | status | attempts | outcome |            run_at             |          updated_at           
----+--------+----------+---------+-------------------------------+-------------------------------
  6 | queued |        0 | failed  | 2026-12-06 13:02:28.339304+00 | 2026-12-06 13:02:28.339304+00
(1 row)

{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}
 id |  status   | attempts | outcome |                   last_error                   
----+-----------+----------+---------+------------------------------------------------
  6 | succeeded |        0 | noop    | pipeline: noop: retry requested by the payload
(1 row)
```

A re-queued row keeps its old `outcome`, `finished_at` and `last_error` until its next result, and `Done` does not clear `last_error` (D-371, D-255): harmless, every query here filters by `status`.

**Q5 — `schedule_runs`, with the slot in Bangkok time:**

```bash
qsql <<'SQL'
SELECT schedule_name, last_slot, last_slot AT TIME ZONE 'Asia/Bangkok' AS last_slot_bangkok, last_enqueued_at
FROM schedule_runs ORDER BY schedule_name;
SQL
```
```
 schedule_name |       last_slot        |  last_slot_bangkok  |       last_enqueued_at        
---------------+------------------------+---------------------+-------------------------------
 housekeeping  | 2026-12-05 20:30:00+00 | 2026-12-06 03:30:00 | 2026-12-06 12:58:59.299951+00
(1 row)

```

No row = the schedule never enqueued (`schedule loaded` shows `last_slot` `null`).

**Q6 — jobs by outcome over the last 24 h:**

```bash
qsql <<'SQL'
SELECT kind, status, coalesce(outcome, '-') AS outcome, count(*) AS jobs
FROM jobs WHERE updated_at >= now() - interval '24 hours'
GROUP BY kind, status, outcome ORDER BY kind, status, outcome;
SQL
```
```
     kind     |  status   | outcome | jobs 
--------------+-----------+---------+------
 housekeeping | succeeded | purged  |    1
 noop         | succeeded | noop    |    4
(2 rows)

```

**Q7 — running jobs and their lease age** (real output in [leases](#leases-boot-recovery-and-shutdown); stale when no server runs, or older than the kind's timeout + 5 s):

```bash
qsql <<'SQL'
SELECT id, kind, lane, locked_by, locked_at, date_trunc('second', now() - locked_at) AS running_for, attempts, max_attempts
FROM jobs WHERE status = 'running' ORDER BY locked_at;
SQL
```

**Q8 — what the next housekeeping run would delete.** The same predicates as `queries/housekeeping.sql`: themes superseded more than 7 days ago or whose newest article is more than 9 days old (archived 48 h after it, kept 7 days), articles **published** more than 30 days ago (`published_at`, not `created_at`; their analyses and theme links go by cascade), and succeeded or dead jobs finished more than 14 days ago. It uses the database's `now()`; the purge uses the Go clock, so a row right at a boundary can differ. Real, with an article dated 35 days back waiting for tomorrow's purge (today's slot had already run):

```bash
qsql <<'SQL'
SELECT (SELECT count(*) FROM themes WHERE superseded_at < now() - interval '7 days'
                                       OR last_article_at < now() - interval '9 days') AS themes,
       (SELECT count(*) FROM news_items WHERE published_at < now() - interval '30 days') AS news,
       (SELECT count(*) FROM jobs WHERE status IN ('succeeded', 'dead')
                                    AND finished_at < now() - interval '14 days') AS jobs;
SQL
qsql -c "SELECT id, source_url, published_at, created_at FROM news_items WHERE published_at < now() - interval '30 days'"
```
```
 themes | news | jobs 
--------+------+------
      0 |    1 |    0
(1 row)

                  id                  |                source_url                |      published_at      |          created_at           
--------------------------------------+------------------------------------------+------------------------+-------------------------------
 43fbdce2-e8f2-489a-bbd6-1533bc7e00ad | https://example.test/dbg48/old-article-2 | 2026-11-01 13:04:33+00 | 2026-12-06 13:04:33.380101+00
(1 row)

```

**Q9 — the keys of one kind** (two rows for one slot would mean two different keys):

```bash
qsql <<'SQL'
SELECT id, kind, idempotency_key, status, created_at FROM jobs WHERE kind = 'housekeeping' ORDER BY created_at DESC LIMIT 10;
SQL
```
```
 id |     kind     | idempotency_key |  status   |          created_at           
----+--------------+-----------------+-----------+-------------------------------
  4 | housekeeping | date:2026-12-06 | succeeded | 2026-12-06 12:58:58.915019+00
(1 row)

```

Job ids have gaps (here 3 and 5 are missing): a rolled-back `INSERT` and a duplicate `INSERT … ON CONFLICT DO NOTHING` both use up a `bigserial` value (id 3 and id 5 went to cases (c) and (b) of [post-commit hook not firing](#post-commit-hook-not-firing)).

#### Running one queue integration test

The integration tests are the executable specification of each queue pattern; run one when you doubt a behaviour. They need the build tag **`integration`** and **`TEST_DATABASE_URL`**, and they **reset the tables of that database** — never point it at data you keep. The commands use the README's `ask_test` database; this chapter's run used a second scratch database, `ask_guide48_test`, with the same commands otherwise.

```bash
export TEST_DATABASE_URL='postgres://ask:ask@localhost:55432/ask_test?sslmode=disable'
go test -race -count=1 -tags integration ./internal/jobs -run '^TestLaneTimerPicksUpRetry$' -v
go test -race -count=1 -tags integration ./internal/scheduler -run '^TestLaneNotifiedOnlyAfterCommit$' -v
```
```
=== RUN   TestLaneTimerPicksUpRetry
--- PASS: TestLaneTimerPicksUpRetry (0.43s)
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/jobs	2.012s
=== RUN   TestLaneNotifiedOnlyAfterCommit
--- PASS: TestLaneNotifiedOnlyAfterCommit (0.31s)
PASS
ok  	github.com/Suthidakhr/ASK/backend-go/internal/scheduler	1.821s
```

- **Anchor the pattern** (`'^…$'`): `-run` is a regular expression, and `go test -tags integration -list 'TestLane' ./internal/jobs` lists nine tests — `TestLaneWithoutRunnerCountsAsIdle`, `TestLaneRunsJobAfterCommit`, `TestLaneNeverRunsRolledBackJob`, `TestLaneTimerPicksUpRetry`, `TestLaneTimerRunsFutureJob`, `TestLaneNoJobRunsTwice`, `TestLaneIdleMakesNoDBCalls`, `TestLaneTimerArm`, `TestLaneOf` — unit and integration tests mixed.
- **Find names with `-list`**: `go test -tags integration -list '.*' ./internal/jobs` prints every test name of the package without running anything (it worked with `TEST_DATABASE_URL` unset).
- **`-count=1`**: the database is not part of Go's test cache key, so a cached `ok` could hide a changed database.
- **`-race`**: the queue is concurrent by nature; CI runs every test with it.
- **The tag is required**: without `-tags integration` the same command printed `testing: warning: no tests to run` and `ok … [no tests to run]` (the file is not compiled). A misspelt name gives the same, e.g. `-run '^TestNoSuch$'`. With the tag but **without** `TEST_DATABASE_URL` the test fails, it does not skip:

```
=== RUN   TestLaneTimerPicksUpRetry
    lane_integration_test.go:184: TEST_DATABASE_URL is not set; run `make test-integration` (see README)
--- FAIL: TestLaneTimerPicksUpRetry (0.00s)
```

- Several packages at once: `-p 1` (as `make test-integration` does, D-099), because the packages share the database.

Which test shows which pattern (all `-tags integration` unless marked "unit"):

| Concept | Test (package) |
|---|---|
| a committed enqueue wakes a waiting worker | `TestLaneRunsJobAfterCommit` (`internal/jobs`) |
| a rolled-back enqueue never runs and notifies nobody | `TestLaneNeverRunsRolledBackJob`, `TestEnqueueRollbackLeavesNoRowAndNoNotify` (`internal/jobs`) |
| the scheduler's slot wakes the lane only after COMMIT | `TestLaneNotifiedOnlyAfterCommit` (`internal/scheduler`) |
| the DB-armed timer picks up a retry / a future job | `TestLaneTimerPicksUpRetry`, `TestLaneTimerRunsFutureJob` (`internal/jobs`) |
| two workers never run one job (`SKIP LOCKED`) | `TestLaneNoJobRunsTwice` (`internal/jobs`), `TestClaimJobSkipsLockedRow` (`internal/store`) |
| an idle lane makes zero database calls | `TestLaneIdleMakesNoDBCalls` (`internal/jobs`) |
| boot recovery; a crashing job cannot crash-loop | `TestBootRecoveryThenLaneRunsJob` (`internal/jobs`), `TestRecoverRunningJobsBoundsACrashLoop` (`internal/store`) |
| shutdown re-queues `interrupted`; a failed interrupt write is recovered at boot | `TestShutdownRequeuesInterruptedJob`, `TestShutdownInterruptWriteFailureIsRecoveredAtBoot` (`internal/jobs`) |
| a restart within a slot enqueues nothing; the job and its `schedule_runs` row commit together | `TestRestartWithinTheSameSlotDoesNotEnqueueTwice`, `TestSlotJobAndScheduleRunCommitTogether` (`internal/scheduler`) |
| catch-up enqueues one slot | `TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot`, `TestCatchUpOverAWeekend` (`internal/scheduler`, unit) |
| a handler panic becomes a retry | `TestRunnerPanicIsRetry` (`internal/jobs`, unit) |
| the whole process: recovery, tick and stats, the `noop` guard | `TestRunRecoversRunningJobsAndStopsWorkers`, `TestRunTickAndStats`, `TestRunNoopIsDevOnly` (`cmd/ask`) |

**Debug one test with Delve** (as in [section 4](#debug-one-test-with-delve), plus the tag). Real, with a command file holding `break jobs.(*Runner).runJob`, `continue`, `print row.ID`, `print row.Attempts`, `print row.Kind`, `clearall`, `continue`:

```bash
dlv test ./internal/jobs --build-flags='-tags=integration' -- -test.run '^TestLaneTimerPicksUpRetry$' -test.v
```
```
Breakpoint 1 set at 0x1014784c0 for github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).runJob() ./internal/jobs/lane.go:348
=== RUN   TestLaneTimerPicksUpRetry
> [Breakpoint 1] github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).runJob() ./internal/jobs/lane.go:348 (hits goroutine(22):1 total:1) (PC: 0x1014784c0)
1
0
"analyze_article"
Breakpoint 1 cleared at 0x1014784c0 for github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).runJob() ./internal/jobs/lane.go:348
--- PASS: TestLaneTimerPicksUpRetry (0.43s)
PASS
```

(source listing removed). The three printed values are the claimed row's id, attempts and kind: the test uses an `analyze_article` row. `TEST_DATABASE_URL` must be exported in the shell that runs `dlv`. `dlv test` left no `__debug_bin` file in the repository.

#### Goroutine dumps: SIGQUIT and Delve

A goroutine dump is Go's thread dump: every goroutine, its state and its stack. Two ways to get one.

**SIGQUIT — destructive.** `kill -QUIT <pid>` (or Ctrl-\ in the server's terminal) makes the Go runtime print `SIGQUIT: quit` and every goroutine's stack to **stderr**, then **exit with status 2**. The service does not handle SIGQUIT (`signal.NotifyContext` only takes SIGINT and SIGTERM), so **no shutdown sequence runs**: a job that is running stays `running`, and the next boot's recovery **counts an attempt** for it (D-296, [leases](#leases-boot-recovery-and-shutdown)). It is `jstack` that also kills the JVM. Real, on the scratch server while a 30 s `noop` ran:

```bash
noop quit '{"v":1,"mode":"done","sleep_ms":30000}' 3; tick 3     # the job is running now; curl gives up after 3 s
kill -QUIT "$(cat "$WT/ask.pid")"
wait "$(cat "$WT/ask.pid")"; echo "exit $?"
grep -n 'SIGQUIT' "$WT/ask.log"
```
```
exit 2
146:SIGQUIT: quit
```

(output of the last two commands).

The walkthrough's `start` appends the server's stdout **and** stderr to `$WT/ask.log`, so the dump follows the JSON lines (483 lines here); with `make run | tee -i /tmp/ask.log` stderr goes to the terminal, not the file. `wait` works because `start` launched the binary from the same shell. Two goroutines of that dump (trimmed: `…` marks removed frames; paths shortened, the `gp=`/`fp=`/`sp=`/`pc=` addresses kept as printed):

```
goroutine 21 gp=0x6e975bb85680 m=nil [select]:
runtime.gopark(0x6e975ba8f260?, 0x2?, 0x8?, 0xf0?, 0x6e975ba8f1a4?)
	$GOROOT/src/runtime/proc.go:474 +0xb8 fp=0x6e975ba8efc0 sp=0x6e975ba8efa0 pc=0x10075d548
runtime.selectgo(0x6e975ba8f260, 0x6e975ba8f1a0, 0x4?, 0x0, 0x7?, 0x1)
	$GOROOT/src/runtime/select.go:351 +0x838 fp=0x6e975ba8f100 sp=0x6e975ba8efc0 pc=0x10073a4e8
github.com/Suthidakhr/ASK/backend-go/internal/pipeline.HandleNoop({0x101201658, 0x6e975bea0460}, {0x8, {0x6e975bb976bc, 0x4}, {0x100b90468, 0x7}, {0x6e975bb97700, 0x10}, {0x6e975bbbeed0, ...}, ...})
	backend-go/internal/pipeline/noop.go:35 +0x110 fp=0x6e975ba8f2a0 sp=0x6e975ba8f100 pc=0x100b2f8a0
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Registry).Handle(0x6e975bb234b8?, {0x101201658, 0x6e975bea0460}, {0x8, {0x6e975bb976bc, 0x4}, {0x100b90468, 0x7}, {0x6e975bb97700, 0x10}, ...})
	backend-go/internal/jobs/registry.go:41 +0x180 fp=0x6e975ba8f3f0 sp=0x6e975ba8f2a0 pc=0x100b2e0a0
…
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).runJob(_, {_, _}, {_, _}, {_, _}, {0x8, {0x6e975bb976bc, 0x4}, ...}, ...)
	backend-go/internal/jobs/lane.go:396 +0x678 fp=0x6e975ba8fa60 sp=0x6e975ba8f6b0 pc=0x100b29ca8
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).drain(0x6e975bb907e0, {0x101201620, 0x6e975bcdf3b0}, {0x101201620, 0x6e975bc2c4b0}, {0x6e975bb974d0, 0x9})
	backend-go/internal/jobs/lane.go:317 +0xa0 fp=0x6e975ba8fee0 sp=0x6e975ba8fa60 pc=0x100b28e70
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work(0x6e975bb907e0, {0x101201620, 0x6e975bcdf3b0}, {0x101201620, 0x6e975bc2c4b0}, {0x6e975bb974d0, 0x9})
	backend-go/internal/jobs/lane.go:256 +0x8c fp=0x6e975ba8ff60 sp=0x6e975ba8fee0 pc=0x100b28d3c
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run.func1()
	backend-go/internal/jobs/lane.go:222 +0x50 fp=0x6e975ba8ffd0 sp=0x6e975ba8ff60 pc=0x100b2eee0
runtime.goexit({})
	$GOROOT/src/runtime/asm_arm64.s:1039 +0x4 fp=0x6e975ba8ffd0 sp=0x6e975ba8ffd0 pc=0x1007644b4
created by github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run in goroutine 37
	backend-go/internal/jobs/lane.go:220 +0xbc

goroutine 14 gp=0x6e975ba3dc20 m=nil [select]:
…
github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work(0x6e975bb90840, {0x101201620, 0x6e975bcdf3b0}, {0x101201620, 0x6e975ba94960}, {0x6e975ba4a9c0, 0xa})
	backend-go/internal/jobs/lane.go:258 +0xe4 fp=0x6e975bbc1f60 sp=0x6e975bbc1ee0 pc=0x100b28d94
…
```

Read it like a thread dump: `goroutine 21 … [select]` is the id and state; the first frame from `github.com/Suthidakhr/ASK/backend-go/…` is ours. Goroutine 21 is the `default-1` worker inside the job: `HandleNoop` waits in `select` on its sleep timer (`noop.go:35`), called through `runJob` → `drain` → `work` (`lane.go:256`, the drain call). Goroutine 14 is an analysis worker **parked** at `lane.go:258` (the `select` on the notify channel). The last argument of `work` is the worker name as a Go string (pointer, length): length `0x9` = `default-1`, `0xa` = `analysis-1`/`-2`. **Not verified:** Go appends the wait time to the state (`[select, 2 minutes]`) only after a goroutine has waited at least a minute; none had in this dump. The dump ends with the CPU registers (`r0` … `fault`), which you can ignore. Read it after the process exited with `jq -cR 'fromjson? // empty | …'` for the JSON part ([following one job](#following-one-job)), or `sed -n '146,$p' "$WT/ask.log"` for the dump.

**Delve — non-destructive.** `dlv attach <pid>` pauses the running process (HTTP and the workers stop while you look), and leaving with `exit` → answer **`n`** lets it continue. On this Mac the attach worked without extra set-up. Real, on the idle scratch server: three short attaches fed from command files (no terminal) — the list, then `goroutine 11 bt`, then `exit` answered `n` — shown as one session with the `(dlv)` prompts added ([section 3](#3-delve-the-go-debugger) has the basics):

```bash
dlv attach "$(cat "$WT/ask.pid")"
```
```
(dlv) goroutines -with user
  Goroutine 1 - User: ./cmd/ask/main.go:271 main.serve (0x104fbf4c8) [select]
  Goroutine 5 - User: $GOROOT/src/os/signal/signal.go:304 os/signal.NotifyContext.func1 (0x104ce7104) [select]
  Goroutine 11 - User: ./internal/jobs/lane.go:258 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work (0x104fb0d94) [select]
  Goroutine 12 - User: ./internal/jobs/lane.go:258 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work (0x104fb0d94) [select]
  Goroutine 13 - User: $GOROOT/src/runtime/sema.go:114 sync.runtime_SemacquireWaitGroup (0x104be6ad8) [sync.WaitGroup.Wait]
  Goroutine 21 - User: ./internal/jobs/lane.go:258 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work (0x104fb0d94) [select]
  Goroutine 22 - User: $GOROOT/src/runtime/sema.go:114 sync.runtime_SemacquireWaitGroup (0x104be6ad8) [sync.WaitGroup.Wait]
  Goroutine 33 - User: $GOROOT/src/runtime/sigqueue.go:149 os/signal.signal_recv (0x104be7704) (thread 7077952)
  Goroutine 35 - User: $GOMODCACHE/github.com/jackc/pgx/v5@v5.13.0/pgxpool/pool.go:523 github.com/jackc/pgx/v5/pgxpool.(*Pool).backgroundHealthCheck (0x104f70e00) [select]
  Goroutine 40 - User: ./internal/jobs/lane.go:232 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run (0x104fb0b38) [chan receive]
  Goroutine 41 - User: ./internal/jobs/lane.go:232 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run (0x104fb0b38) [chan receive]
  Goroutine 42 - User: ./internal/httpapi/server.go:208 github.com/Suthidakhr/ASK/backend-go/internal/httpapi.Serve (0x104e073ac) [select]
  Goroutine 43 - User: $GOROOT/src/net/fd_unix.go:149 net.(*netFD).accept (0x104ccf718) [IO wait]
[13 goroutines]
(dlv) goroutine 11 bt
0  0x0000000104be5548 in runtime.gopark
   at $GOROOT/src/runtime/proc.go:475
1  0x0000000104bc24e8 in runtime.selectgo
   at $GOROOT/src/runtime/select.go:351
2  0x0000000104fb0d94 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work
   at ./internal/jobs/lane.go:258
3  0x0000000104fb6ee0 in github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run.func1
   at ./internal/jobs/lane.go:222
4  0x0000000104bec4b4 in runtime.goexit
   at $GOROOT/src/runtime/asm_arm64.s:1039
(dlv) exit
Would you like to kill the process? [Y/n] n
```

After `exit` → `n` the server kept running (`/health` answered 200; a later SIGTERM shut it down gracefully). Answering `Y` (the default) kills the server (not tried here). `quit -c` (continue and detach) is only for headless sessions: on a plain attach Delve answered `not connected to an --accept-multiclient server`.

**Delve with breakpoints in the job path** (the [worker-loop](#the-worker-loop) stop): stop the scratch server, build a binary without optimisations and run it under a headless Delve with the walkthrough's exported variables, then connect from a second terminal:

```bash
stopsrv TERM
go build -gcflags='all=-N -l' -o "$WT/ask-debug" ./cmd/ask     # optimisations off: every variable printable
dlv exec "$WT/ask-debug" --headless --listen=127.0.0.1:2345 --api-version=2 --accept-multiclient
# second terminal:
dlv connect 127.0.0.1:2345        # break pipeline.HandleNoop, continue; then noop + tick in a third terminal
```

The program starts paused; `continue` runs it. This server was not started by `start`: its logs go to the `dlv exec` terminal, not to `$WT/ask.log`, and `$WT/ask.pid` still holds the old, stopped server's pid. So `stopsrv`, `logs`, `inv` and `kill … "$(cat "$WT/ask.pid")"` do not apply to it. After you quit Delve, run `start` again before you use them. To stop, `quit` in the client and answer `y` to `Would you like to kill the headless instance? [Y/n]`: it kills the debugged server (no `shutting down` line; a job that was running stays `running`, as after SIGQUIT). In this run a `kill -TERM` aimed at the debugged server through `pgrep -f "$WT/ask-debug"` hit another process with the binary's path in its command line (one of Delve's, not the server), no `shutting down` line was written, and Delve ended with `could not detach process …: broken pipe`; stop it with the client's `quit` instead.

**Goroutine inventory at idle** (`ANALYSIS_CONCURRENCY=2`, scheduler off — the attach above):

| Count | Top user frame | State | What it is |
|---|---|---|---|
| 1 | `main.serve` (`main.go:271`) | select | `main`: waits for a signal or the HTTP server to end |
| 3 | `jobs.(*Runner).work` (`lane.go:258`) | select | the workers `default-1`, `analysis-1`, `analysis-2`, parked |
| 2 | `jobs.(*Runner).Run` (`lane.go:232`) | chan receive | one per lane: waits for "stop claiming" |
| 2 | `sync.runtime_SemacquireWaitGroup` (from `Run.func2`, `lane.go:228`) | sync.WaitGroup.Wait | one per lane: reports when all its workers returned |
| 1 | `httpapi.Serve` (`server.go:208`) | select | waits for the signal to start the HTTP drain |
| 1 | `net.(*netFD).accept` | IO wait | net/http's accept loop |
| 1 | `os/signal.NotifyContext.func1` | select | turns SIGINT/SIGTERM into a cancelled context |
| 1 | `os/signal.signal_recv` | (on a thread) | Go's signal receiver |
| 1 | `pgxpool.(*Pool).backgroundHealthCheck` | select | the pgx pool's health check |

13 in total. On top of that: one goroutine per open HTTP connection (`net.(*netFD).Read`) and per request in a handler (a waiting tick shows `jobs.(*Queue).WaitIdle`, `drain.go:73`); during a job, the handler's frames under the worker (goroutine 21 above). With `SCHEDULER_ENABLED=true` one more, `scheduler.(*Scheduler).Run` — **Not verified** (every dump here ran with the loop off). The lane timer is a runtime timer, not a goroutine; its callback runs briefly on a new goroutine only when it fires.

#### Failure catalogue

Each entry: **symptom** → **diagnosis** → **fix**. All outputs are real (2026-12-06, on `ask_walkthrough`) unless marked otherwise.

##### Triage: why didn't this job run?

Go down the list; each step names the query or log filter.

1. **Is there a row?** Q1 / Q2 ([SQL](#sql-for-the-queue)), or Q9 for a scheduled kind. No row → the enqueue never committed ([hook not firing, c](#post-commit-hook-not-firing)), it was never due (scheduler, [not firing](#the-scheduler-does-not-fire)), or housekeeping purged it (succeeded/dead jobs after 14 days).
2. **`status`?** `running` → [stuck running](#a-job-is-stuck-running). `dead` → [dead](#a-job-is-dead). `succeeded` → it ran: `jq -c 'select(.job_id == N)'`.
3. **`queued`: is `run_at` in the future?** Q3's `due_in` > 0 → it waits for its backoff or deferral; the timer is armed for it ([stuck queued, a](#a-job-is-stuck-queued)).
4. **Due but not running?** Q3's `due_now` > 0 and no `job started`. First check Q7: is a job of the same lane `running`? Then the worker is busy ([stuck queued, f](#a-job-is-stuck-queued)). Only if nothing in the lane is running was the lane not woken ([stuck queued, b–e](#a-job-is-stuck-queued)); a `tick` wakes it.
5. **Is a worker alive?** `lane started` at boot, and no `workers stopped` after it; with the scheduler on, the process is still running. A worker stuck in a handler shows in a [goroutine dump](#goroutine-dumps-sigquit-and-delve).
6. **Is a handler registered?** A job that started and died at once with `jobs: no handler registered for kind "…"` → [dead](#a-job-is-dead).

##### A job is stuck `queued`

- **Symptom:** the row stays `queued`; no `job started` for its `job_id`.
- **Diagnosis:**
  - (a) **`run_at` in the future** (Q3 `due_in` > 0): a retry waits for its full-jitter backoff (ceiling 30 s × 2^(n−1), cap 30 min; WARN `job retry scheduled` before it), a deferral for its `until`. Expected; the [lane timer](#the-db-armed-timer) will run it.
  - (b) **Due, but nothing woke the lane:** a row written or changed by hand (`INSERT`, a [re-queue](#sql-for-the-queue)) has no after-commit hook. Real ([hook not firing, a](#post-commit-hook-not-firing)): a hand row stayed `queued` with `oldest_due_s` growing until a tick.
  - (c) **Is the timer armed?** At `LOG_LEVEL=debug` the last `lane timer armed` for the lane normally matches Q3's `next_run_at` (real example in [the timer section](#the-db-armed-timer)). The line is written only when the deadline changes. If an earlier deadline is still pending, it is kept (earliest wins) and nothing is logged, so the last line can be **earlier** than Q3's `next_run_at`. The timer fires at that earlier time, drains and re-arms. If no line appeared after the row became due, the lane has not drained since: tick.
  - (d) **Clock skew** for hand-written rows: the claim uses the Go clock, `now()` in SQL the database's (walkthrough step 0 prints both).
  - (e) **A database error** re-arms the timer 30 s later: WARN `job claim failed` / `lane timer lookup failed` ([idle with remaining](#tick-says-idle-but-remaining--0)).
  - (f) **The lane's workers are busy.** Q7 shows a `running` job of the same lane. The `default` lane has **one** worker (`default-1`), so one long job (up to its kind's timeout, e.g. 5 min for `ingest_news`) delays every other due `default` job. A tick does not help: it waits for the busy worker, up to `TICK_MAX_SECONDS`. The `analysis` lane claims the **newest** article first (`sort_at DESC`), so an older due job waits while newer ones keep arriving.
- **Fix:** `tick` (or wait for the timer); for (d) fix the clock; for (e) fix the database, the job runs within ≈ 30 s; for (f) wait for the running job, or see [stuck running](#a-job-is-stuck-running) if it never ends.

##### Post-commit hook not firing

The lane wakes through the after-commit hook of `Enqueue` (DEBUG `job enqueued`, [why](#post-commit-notify-why-a-lane-wakes-only-after-commit)). At `LOG_LEVEL=debug` the signature is simple: every `schedule slot enqueued` must have a `job enqueued` line (same `request_id`, if any) just **before** it. If it has none, no hook ran. Four causes, three reproduced:

- **(a) A row written outside `Enqueue`** (hand SQL, the walkthrough's `noop`, a re-queue). No hook exists, so no `job enqueued` and no wake-up:

```bash
mark; H=$(noop handrow '{"v":1,"mode":"done"}' 3); echo "id $H"; sleep 5; stats
since | jq -c '{t: .time[11:23], level, msg, job_id, path, status}'
```
```
id 2
{"default":{"queued":1,"running":0,"dead":0,"deferred":0},"oldest_due_s":5,"housekeeping":{"last_slot":"2026-12-05T20:30:00.000000Z","last_success_at":"2026-12-06T12:58:28.146193Z"}}
{"t":"12:58:33.447","level":"INFO","msg":"http request","job_id":null,"path":"/internal/stats","status":200}
```

  Five seconds after the INSERT the only new log line was the `stats` request; Q3 showed `due_in` `-00:00:05`, `due_now` 1. A `tick` ran it at once (`{"enqueued":0,"processed":1,"remaining":0,"stopped_by":"idle"}`, then `job started` / `job finished` for job 2).

- **(b) A duplicate enqueue** (same kind + key) inserts nothing and **by design** registers no hook (D-253). Real: with the `schedule_runs` row deleted while today's housekeeping job existed, a restart and a tick gave `{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}` and

```
{"time":"2026-12-06T12:58:59.304406Z","level":"INFO","msg":"schedule slot duplicate","request_id":"02f02391-cab8-4946-adf8-6d8d2560c4ff","schedule":"housekeeping","slot":"2026-12-05T20:30:00Z","job_kind":"housekeeping"}
```

  with no `job enqueued`. Correct: the job of that slot already exists (Q9 shows one row for `date:2026-12-06`), and the `schedule_runs` row was written again.

- **(c) The transaction rolled back** — no job, no row, no hook. Real: a psql session held a lock on `schedule_runs` while a tick ran the due-check of a never-run schedule:

```bash
stopsrv TERM; qsql -c "DELETE FROM jobs WHERE kind='housekeeping'"; qsql -c "DELETE FROM schedule_runs"; start
qsql -c "BEGIN; LOCK TABLE schedule_runs IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(10); COMMIT;" >/dev/null &
sleep 1; time tick
```
```
{"enqueued":0,"processed":0,"remaining":0,"stopped_by":"idle"}

real	0m5.023s
```
```
{"time":"2026-12-06T12:58:54.776026Z","level":"WARN","msg":"schedule enqueue failed","request_id":"5b5064e2-1214-489d-aa28-ffe3161d5fe8","schedule":"housekeeping","slot":"2026-12-05T20:30:00Z","err":"store: upsert schedule run housekeeping: timeout: context deadline exceeded\nstore: rollback: conn closed"}
```

  During the wait, from another terminal:

```bash
qsql -c "SELECT pid, application_name AS app, state, wait_event_type, wait_event, left(query, 40) AS query, pg_blocking_pids(pid) AS blocked_by FROM pg_stat_activity WHERE datname = current_database() AND pid <> pg_backend_pid() AND state <> 'idle' ORDER BY query_start"
```
```
  pid  | app  | state  | wait_event_type | wait_event |                  query                   | blocked_by 
-------+------+--------+-----------------+------------+------------------------------------------+------------
 18432 | psql | active | Timeout         | PgSleep    | BEGIN; LOCK TABLE schedule_runs IN ACCES | {}
 18424 |      | active | Lock            | relation   | -- name: UpsertScheduleRun :exec        +| {18432}
       |      |        |                 |            | INSERT                                   | 
(2 rows)
```

  The slot's job INSERT had succeeded; the `schedule_runs` upsert waited for the lock until the slot write's 5 s deadline (`slotWriteTimeout`). pgx then closed that connection, so the explicit ROLLBACK found it closed (`store: rollback: conn closed`); PostgreSQL rolls back the transaction of a closed connection, and `SELECT count(*) FROM jobs WHERE kind='housekeeping'` returned `0`: the INSERT went with it. No `job enqueued`. The scheduler keeps the slot as not handled, so the next due-check retried it: after the lock ended, `tick` → `{"enqueued":1,"processed":1,"remaining":0,"stopped_by":"idle"}` with `job enqueued` (`job_id` 4 — id 3 was used up by the rolled-back INSERT) and `schedule slot enqueued`. With the minute loop on, a failing slot logs `schedule enqueue failed` once a minute until it succeeds.

- **(d) An earlier hook panicked.** Hooks run in registration order after COMMIT; a panicking hook is not recovered by `WithTx`, so the hooks after it are skipped and the panic reaches the caller although the data committed (`internal/store/tx.go`, doc of `WithTx`). Today each transaction registers at most one hook (`Enqueue`'s), so this needs a future caller with several. **Not verified** by a run (it would need a code change).
- **Fix:** (a) tick after any hand write; (b) nothing — correct; (c) find the blocker (`pg_stat_activity` above; end it as in [slow or stuck queries](#slow-or-stuck-queries)), then the next due-check or a tick enqueues the slot; (d) find the panic's stack in the caller's error.

##### A job is stuck `running`

- **Symptom:** Q7 shows a `running` row; no `job finished` for it.
- **Diagnosis:** apply the stale rule ([leases](#leases-boot-recovery-and-shutdown)). **No server running** → stale: the process died without a shutdown (crash, out of memory, `kill -9`, SIGQUIT, a second Ctrl-C). Real: after SIGQUIT, Q7 still showed job 8 `running`, `locked_by` `default-1`, while `curl localhost:8765/health` got no answer. **Server up and running longer than the kind's timeout + 5 s** → look for ERROR `job finish failed` or `job interrupt failed` (the result could not be written; the row stays `running` until the next boot) — **Not verified** by a run — or a WARN `job claim failed` with `context deadline exceeded` close to the row's `locked_at` (the claim `UPDATE` may have committed in the database after the worker's 5 s bound expired; no worker runs that row; the same risk the comment in `Runner.drain` gives for not cancelling a claim at shutdown, here at the 5 s timeout; **Not verified**), or a handler that ignores its context: a [goroutine dump](#goroutine-dumps-sigquit-and-delve) shows it under `jobs.(*Runner).runJob`. `locked_by` cannot tell you which process holds it (DW-91 b).
- **Fix:** start (or restart) the server: boot recovery re-queues every `running` row and counts one attempt (D-296; ⏳ D-313). Do not hand-`UPDATE` a `running` row while a server is up — the [re-queue query](#sql-for-the-queue) refuses it on purpose.

##### A recovered job lost an attempt, or died at boot

- **Symptom:** WARN `job recovered` (or ERROR `job dead` at boot, before `http server started`); `attempts` went up without a failure of the job itself; `last_error` is `jobs: the process stopped while this job was running (boot recovery)`.
- **Diagnosis:** the previous process stopped **without** a graceful shutdown while the job ran: crash, out of memory, `kill -9`, SIGQUIT, a second Ctrl-C ([leases](#leases-boot-recovery-and-shutdown) shows the real boot). Or the job's result could not be written: ERROR `job finish failed` or `job interrupt failed` in the previous log leaves the row `running`, even if the shutdown lines after it look clean (D-296; integration test `TestShutdownInterruptWriteFailureIsRecoveredAtBoot`). Compare a graceful SIGTERM: the job is re-queued as `interrupted` with **no** attempt used (README walkthrough step 8; [shutdown](#leases-boot-recovery-and-shutdown)). A job that dies at boot reached `max_attempts` through lost runs — it may itself be the crash (a job that kills the process every time stops after `max_attempts` boots).
- **Fix:** find why the process stopped or the write failed. Look at the end of the previous log for a `panic:` text, for missing shutdown lines, or for those two ERROR lines. Then re-queue the dead job with Q4 if it should run.

##### Duplicate slot runs

- **Symptom:** a scheduled job ran twice for one slot.
- **Diagnosis:** Q9. `uq_jobs_kind_idempotency_key` allows **one row per kind + key**, so two rows for one slot means two **different** keys: a key builder producing a non-UTC `slot:` or a non-Bangkok `date:` (the builders are unit-tested in `internal/jobs/payloads_test.go`: `TestKeys`, `TestOverlappingIngestSlotsShareAKey`), or two schedules of one kind on different grids. `schedule slot duplicate` is **not** this problem: it is the correct outcome when the job already exists (e.g. a lost `schedule_runs` row, [hook not firing, b](#post-commit-hook-not-firing)).
- **Fix:** a key bug is a code fix in `payloads.go` (new story). The extra run itself is harmless for housekeeping (a second purge deletes nothing).

##### The scheduler does not fire

- **Symptom:** a slot time passed and no `schedule slot enqueued`.
- **Diagnosis:**
  - **`scheduler disabled`** at boot: `SCHEDULER_ENABLED=false` → only `POST /internal/tick` runs due-checks.
  - **Bangkok vs UTC:** `next_slot` in `schedule loaded` is UTC (`2026-12-06T20:30:00Z` = 03:30 Bangkok on the 7th); convert with the [SQL above](#the-scheduler).
  - **`schedule last_slot in future`** (WARN at boot): the stored slot is later than now (a clock that ran ahead, a restored database, a hand edit), so the schedule stays silent until wall time passes it. Real, after `qsql -c "UPDATE schedule_runs SET last_slot = last_slot + interval '2 days'"` and a restart:

```
{"time":"2026-12-06T13:06:50.079184Z","level":"INFO","msg":"schedule loaded","schedule":"housekeeping","job_kind":"housekeeping","last_slot":"2026-12-07T20:30:00Z","next_slot":"2026-12-06T20:30:00Z"}
{"time":"2026-12-06T13:06:50.079197Z","level":"WARN","msg":"schedule last_slot in future","schedule":"housekeeping","last_slot":"2026-12-07T20:30:00Z","next_slot":"2026-12-06T20:30:00Z"}
```

  - **AI-gated** schedules skip in memory while AI is disabled (DEBUG `schedule slot skipped`); none is registered until Epic 7 — **Not verified**.
  - **`schedule enqueue failed`** every minute: the slot's transaction keeps failing ([hook not firing, c](#post-commit-hook-not-firing)).
- **Fix:** set `SCHEDULER_ENABLED=true` or tick; for a future `last_slot`, set it back to the real last slot and restart (real: `qsql -c "UPDATE schedule_runs SET last_slot = last_slot - interval '2 days'"` → `UPDATE 1`, the next boot had no WARN); deleting the row also works (the most recent slot is then enqueued, or logged as a duplicate if its job exists).

##### A job is `dead`

- **Symptom:** `status` `dead`; ERROR `job dead`; `queue.lanes.<lane>.dead` > 0 in stats.
- **Diagnosis:** read `outcome` and `last_error` (Q2) and, for `failed`, the `job dead` line's `err`. A `deferral_limit` death logs no `err`, and its `last_error` may be left over from an earlier retry:
  - **`failed`**: attempts exhausted by retries (`job retry scheduled` before it; real: job 6, three runs, [timeline](#following-one-job)); a `Permanent` failure (README walkthrough step 5); **no handler registered** for the kind (`jobs: no handler registered for kind "noop"` with `SEED_DEMO_DATA=false`, walkthrough step 9; also every Epic 5–7 kind until its story registers it); an unknown kind or a row on the wrong lane (no `job started`, **Not verified**); a `RetryWith` patch that cannot be merged into the payload (**Not verified**); a job lost to process stops ([recovered](#a-recovered-job-lost-an-attempt-or-died-at-boot)).
  - **`deferral_limit`**: the `JOB_MAX_DEFERRALS`-th deferral (default 50). Nothing defers before Epic 6 (budget, Claude overload), so this was **Not verified** by a run; the unit test `TestNextTransitions` ("50th deferral is dead", `internal/jobs/result_test.go`) shows it. Find them with `qsql -c "SELECT id, kind, attempts, deferrals, finished_at FROM jobs WHERE outcome = 'deferral_limit'"` (real: `(0 rows)`).
- **Fix:** fix the cause first (the payload, the handler, the configuration), then re-queue with [Q4](#sql-for-the-queue) and tick. For a `deferral_limit` death, also reset `deferrals` (see the note under Q4).

##### Tick says `idle` but `remaining` > 0

- **Symptom:** `{"enqueued":0,"processed":0,"remaining":1,"stopped_by":"idle"}` (DW-89).
- **Diagnosis:** two causes. (1) **No WARN:** a job became due between the moment every worker parked and the tick's final count. Examples are a retry whose jittered delay was short, or a row written by hand during the tick. Its timer is armed and it runs on its own; tick again or wait (from `service/tick.go`, **Not verified** by a run). (2) A worker hit a database error, armed its timer for 30 s later and parked; parked counts as idle. Look for WARN `job claim failed` / `lane timer lookup failed`. Real, for (2): a psql session held `LOCK TABLE jobs IN ACCESS EXCLUSIVE MODE` for 7 s while a due `noop` row waited and a tick ran:

```bash
LK=$(noop locked '{"v":1,"mode":"done"}' 3)
qsql -c "BEGIN; LOCK TABLE jobs IN ACCESS EXCLUSIVE MODE; SELECT pg_sleep(7); COMMIT;" >/dev/null &
sleep 0.5; time tick
```
```
{"enqueued":0,"processed":0,"remaining":1,"stopped_by":"idle"}

real	0m6.595s
```
```
{"time":"2026-12-06T13:00:35.953376Z","level":"WARN","msg":"job claim failed","lane":"analysis","err":"store: claim job on lane analysis: timeout: context deadline exceeded"}
{"time":"2026-12-06T13:00:35.953463Z","level":"WARN","msg":"job claim failed","lane":"analysis","err":"store: claim job on lane analysis: timeout: context deadline exceeded"}
{"time":"2026-12-06T13:00:35.953403Z","level":"WARN","msg":"job claim failed","lane":"default","err":"store: claim job on lane default: timeout: context deadline exceeded"}
{"time":"2026-12-06T13:00:35.953533Z","level":"DEBUG","msg":"lane timer armed","lane":"default","next_run_at":"2026-12-06T13:01:05.95353Z"}
{"time":"2026-12-06T13:00:35.953527Z","level":"DEBUG","msg":"lane timer armed","lane":"analysis","next_run_at":"2026-12-06T13:01:05.953496Z"}
```

  Every woken worker (the tick wakes both lanes) waited for the lock up to the claim's 5 s bound, failed, and armed now + 30 s. The tick's final count waited for the lock too, so it answered when the lock ended. With no further request, the timer ran the job 30 s later: `{"time":"2026-12-06T13:01:05.962687Z","level":"INFO","msg":"job started","job_id":7,"job_kind":"noop","lane":"default","attempt":1}`. A lock longer than about 10 s would also make the count time out: the tick then answers 500 with ERROR `tick failed` — **Not verified**.
- **Fix:** none needed if the error was short; otherwise fix the database (lock, outage) — the jobs run within ≈ 30 s after it recovers, or tick.

##### Tick 404, 503, `max_seconds` or slow

- **404** `{"detail":"Not Found"}`: the server started without `INTERNAL_TOKEN` — boot line `internal routes disabled: INTERNAL_TOKEN not set` ([operator endpoints](#operator-endpoints-internaltick-and-internalstats)). 401/429 work as for the webhooks ([Epic 3](#401-detailunauthorized)).
- **503** `{"detail":"Service Unavailable"}` + INFO `tick refused: shutting down`: the server is in a graceful shutdown; retry after it restarted.
- **`stopped_by: max_seconds`**: jobs were still running when `TICK_MAX_SECONDS` passed (real example in [operator endpoints](#operator-endpoints-internaltick-and-internalstats)); they finish on their own — check with Q1/Q7 or tick again. **`max_jobs`**: at least `TICK_MAX_JOBS` results were written while some worker was still busy; tick again.
- **`processed` higher than you expect**: it counts every result written while the tick waited, also from a concurrent tick or a job started earlier (D-355).
- **Slow**: a tick lasts about `TICK_MAX_SECONDS`, plus the due-check's slot writes (≤ ≈ 15 s each when the database stalls) and the final count (≤ 5 s). A database that stalls at the wrong moment can therefore push the answer past `TICK_MAX_SECONDS` + 15 s (the client sees a dropped connection; the work is durable) and delay a shutdown's 503 (DW-90) — **Not verified**.

##### My article disappeared

- **Symptom:** an article you sent (webhook backfill, test data) is gone: `GET /news/<id>` answers 404 `{"detail":"News not found"}` (DW-86).
- **Diagnosis:** the housekeeping purge deletes articles **published** more than 30 days ago — by `published_at`, not by when you sent it — with their analyses and theme links. A fresh database runs the purge at its first tick, or at boot when `SCHEDULER_ENABLED=true` (catch-up). Real: an article with `published_at` 40 days back was accepted and readable (`GET /news/d16451f7-…` → 200), then the first tick purged it:

```
{"time":"2026-12-06T12:58:28.146159Z","level":"INFO","msg":"housekeeping purged","job_id":1,"job_kind":"housekeeping","lane":"default","attempt":1,"request_id":"dbg48-tick-1","purged_themes":0,"purged_news":1,"purged_jobs":0}
```

  and `GET /news/d16451f7-9184-4d9f-8bc8-9948340e69f6` answered `{"detail":"News not found"}` with 404. Look for `housekeeping purged` with `purged_news` > 0 (`jq -cR 'fromjson? // empty | select(.msg == "housekeeping purged")'`), and preview the next purge with [Q8](#sql-for-the-queue).
- **Fix:** date test and backfill data **relative to now** (e.g. `date -u -v-2d +%Y-%m-%dT%H:%M:%SZ` on macOS); the 30-day window is the product's retention (D-044), not configurable.

##### Housekeeping dead or slow

- **Symptom:** the `housekeeping` job is `dead`, or its `job finished` line shows a large `duration_ms` (DW-87 a).
- **Diagnosis:** the purge runs its three `DELETE`s in **one** transaction, unbatched, under the kind's **2-minute** timeout; a timeout rolls back everything, so each retry starts over. Real at today's size: `"duration_ms":3`. Compare `duration_ms` with 120000, and count what is waiting with [Q8](#sql-for-the-queue) (a huge `news` count after a long outage or a bulk backfill of old articles is the risk). A slow purge was **Not verified** (no volume exists).
- **Fix:** if it ever comes near the timeout, delete the backlog by hand in smaller batches (the predicates of Q8; **Not verified**), then re-queue with Q4; batching in the code is deferred until that is seen (DW-87 a).

##### Goroutine leak

- **Symptom:** memory grows over days; a goroutine dump grows.
- **Diagnosis:** compare the [inventory](#goroutine-dumps-sigquit-and-delve) at idle before and after a workload; a function whose count grows is the leak. A helper that attaches, counts goroutines by their top user function and detaches (answering `n`):

```bash
inv() { printf 'goroutines -with user\nexit\nn\n' | dlv attach "$(cat "$WT/ask.pid")" --allow-non-terminal-interactive=true 2>&1 \
        | grep -E 'Goroutine [0-9]+ - User|goroutines\]' | sed -E 's/.* - User: [^ ]+ ([^ ]+) .*/\1/' | sort | uniq -c; }
inv; for i in $(seq 1 20); do noop "leak$i" '{"v":1,"mode":"done"}' 3 >/dev/null; tick >/dev/null; sleep 1; done; inv
```

  Real, on a fresh `ask_walkthrough` (21 jobs succeeded in between: the first tick's housekeeping and the 20 `noop` jobs) — both counts were identical:

```
   1 [13 goroutines]
   1 github.com/jackc/pgx/v5/pgxpool.(*Pool).backgroundHealthCheck
   1 github.com/Suthidakhr/ASK/backend-go/internal/httpapi.Serve
   2 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).Run
   3 github.com/Suthidakhr/ASK/backend-go/internal/jobs.(*Runner).work
   1 main.serve
   1 net.(*netFD).accept
   1 os/signal.NotifyContext.func1
   1 os/signal.signal_recv
   2 sync.runtime_SemacquireWaitGroup
```

  The `sleep 1` matters: the machine routes allow 1 request/s with a burst of 10; in a first attempt without it only 11 of the 20 jobs had run by the second count (the ticks' answers were not captured, so the 429s are inferred). See also [section 6](#goroutine-leaks-and-contextcontext).
- **Fix:** the leaking goroutine is usually waiting on a channel nobody closes or an I/O call without `ctx`; give it a way to return.

##### Database down at boot

`jobs: boot recovery: …` in `service failed` (exit 1, no listener) when the database is unreachable and `MIGRATE_ON_START=false`: boot recovery is the first query. See [the Epic 2 entry](#the-database-is-down-or-unreachable).

#### Clean up after the reproductions

Stop the scratch server, drop the scratch database, delete the work directory:

```bash
stopsrv TERM
docker compose exec -T db dropdb -U ask --force ask_walkthrough
rm -r "$WT"
unset DATABASE_URL DATABASE_URL_DIRECT PORT LOG_LEVEL MIGRATE_ON_START SEED_DEMO_DATA SCHEDULER_ENABLED INTERNAL_TOKEN WEBHOOK_TOKEN TICK_MAX_SECONDS ASKDB
```

The `unset` matters if you keep using this terminal: `make run` reads `.env`, but a variable that `.env` does not set keeps the walkthrough's value (for example `SEED_DEMO_DATA=true` or `SCHEDULER_ENABLED=false`). Closing the terminal does the same.

`--force` (PostgreSQL 13+) closes other connections first. Without it, `dropdb` fails while a server from an earlier, aborted run is still connected; stop that server first or use `--force` (DW-91 c) — the failing case was **Not verified** here. The run of this chapter also dropped `ask_guide48_test` the same way; `docker compose exec -T db psql -U ask -l` then listed only `ask`, `ask_test`, `postgres` and the templates. Leave the compose database running (`docker compose stop db` keeps the data; never `down -v` unless you mean to delete everything).

<!-- Next chapter: Epic 5 — written in the last story of Epic 5 (D-031). -->
