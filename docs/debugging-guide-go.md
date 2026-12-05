# Debugging guide — ASK v2 (Go backend)

This guide is for debugging `backend-go/` on your own. It assumes you know Java and Spring well and are new to Go. Sections 1–6 cover the basics that do not change. Section 7 has one chapter per v2 epic. The last story of each epic adds its chapter (D-031).

**How this guide was checked.** Every command, log line and error message below was produced by running it on 2026-12-05 (Go 1.27.4, macOS on Apple silicon, Delve 1.27.2) and pasted from the real output. Timestamps, generated request ids, temporary paths and memory addresses change on every run. Long local paths are shortened: `$GOROOT/src/` stands for the Go standard library, `$GOMODCACHE/` for the module cache, and `backend-go/…` for this repository; the local user name is replaced by `<user>`. Anything that could not be run is marked **Not verified**.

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

---

## 1. How to run

### Start the server

```bash
cd backend-go
cp .env.example .env      # once; .env is git-ignored
make run
```

`make run` loads `.env` (if it exists) and then runs `go run ./cmd/ask`. *Java comparison:* it is like `mvn spring-boot:run` with a profile file, except the settings come only from environment variables.

The server writes these two lines and waits for requests:

```
{"time":"2026-12-05T07:31:27.209319Z","level":"INFO","msg":"service configured","port":8000,"log_level":"info"}
{"time":"2026-12-05T07:31:27.210222Z","level":"INFO","msg":"http server started","addr":"[::]:8000"}
```

`[::]:8000` means "port 8000 on every network interface, IPv4 and IPv6".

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

An unset or empty variable uses the default. An invalid value stops the process at boot with one line that names the variable (see [config errors](#config-errors-at-boot)). Later epics add more variables (database, Claude, tokens); their rows go into this table.

### How `.env` is loaded

`make run` runs `set -a; if [ -f .env ]; then . ./.env || exit 1; fi; set +a; go run ./cmd/ask` (see `Makefile`). This means:

- `.env` is read as a **shell script**. Its values replace variables with the same name that are already set in your shell.
- Write plain `NAME=value` lines. Put quotes around a value that contains spaces.
- A line with a shell **syntax error** stops `make run` before Go starts. A line that the shell runs as a command (for example a value with an unquoted space) prints an error, but it stops `make run` only when it is the **last** line of `.env`. Anywhere else, Go starts anyway and that variable is simply unset, so the default is used. Treat any `./.env: line N:` message as a bug in `.env`, even if the server starts. Two real examples (both with the bad line last):

```
# .env line 2: ALLOWED_ORIGINS=http://a.test http://b.test   (space, no quotes)
./.env: line 2: http://b.test: No such file or directory
make: *** [run] Error 1
```

```
# .env line 2: this is not shell (
./.env: line 2: syntax error near unexpected token `('
./.env: line 2: `this is not shell ('
make: *** [run] Error 1
```

**A variable in front of `make run` does not override `.env`.** `.env.example` sets all three Epic 1 variables, so after `cp .env.example .env`, `PORT=8001 make run` still starts on 8000. To change a value, edit `.env`. For a one-off run, bypass `.env` with `env PORT=8001 go run ./cmd/ask` (then every other variable comes from your shell or the defaults).

### Without `make`

```bash
go run ./cmd/ask                       # does NOT read .env
go build -o /tmp/ask ./cmd/ask && /tmp/ask
```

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
| `job_id`, `job_kind`, `lane`, `attempt`, `outcome`, `schedule` | Epic 4 (job queue) | one background job |
| `news_id`, `source` | Epic 5 (pipeline) | one news article as it moves through ingest → analysis |
| `model`, `input_tokens`, `output_tokens`, `cost_usd` | Epic 6 (Claude) | one Claude call |

*Java comparison:* `log/slog` is the standard library's SLF4J with a JSON encoder. The logger with `request_id` travels inside `context.Context` (`logx.From(ctx)`), which works like MDC but is passed explicitly instead of living in a thread-local.

### Levels

`LOG_LEVEL` is the minimum level written. At `warn`, a normal start and a healthy request write **nothing** (checked: `LOG_LEVEL=warn make run` with no `.env`, one request, stop → empty output; with a `.env` that sets `LOG_LEVEL`, change it there instead). Use `info` (the default) while debugging, or `debug` for internals once later epics add DEBUG lines.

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

From Epic 4/5 onward, follow a job or an article the same way. These keys do not appear in any log line yet:

```bash
jq -c 'select(.job_id == "<id>")' /tmp/ask.log
jq -c 'select(.news_id == "<id>")' /tmp/ask.log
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

### Build tags

Some test files compile only with a tag. The Story 1.4 spike starts with `//go:build spike`. Without `-tags spike`, Go sees no files in that package:

```
$ go test -count=1 ./internal/ai
# github.com/Suthidakhr/ASK/backend-go/internal/ai
package github.com/Suthidakhr/ASK/backend-go/internal/ai: build constraints exclude all Go files in …/backend-go/internal/ai
FAIL	github.com/Suthidakhr/ASK/backend-go/internal/ai [setup failed]
FAIL
```

From Epic 2, integration tests use `-tags integration`.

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

Later packages work the same way, for example `dlv test ./internal/service -- -test.run TestIngest` once `internal/service` exists (a later epic).

---

## 5. Reading a Go stack trace and a panic

A **panic** is Go's crash: a nil pointer, an index out of range, a write to a nil map, or an explicit `panic(...)`. What happens next depends on where it happens:

| Where | What happens |
|---|---|
| inside an HTTP handler (anything below the recover middleware) | recovered: one `panic recovered` ERROR line with the stack, the client gets 500, the server keeps running ([Epic 1 chapter](#provoke-and-read-a-recovered-panic)) |
| in any other goroutine (a background worker, a goroutine started by a handler, `main`) | **the whole process exits** with code 2 and prints the stack to stderr |

So every goroutine you start must handle its own panics. The job queue (Epic 4) will have its own recover wrapper.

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

A goroutine that waits forever (on a channel nobody writes, or a request with no timeout) is never collected. It keeps its memory and shows up in every goroutine dump. The rule in this code base: every I/O function takes `ctx context.Context` as its first parameter and returns when `ctx.Done()` closes, and only `main`/the server/the worker pool start goroutines. To find a leak, use `goroutines -with user` in Delve, or count goroutines before and after in a test. *Java comparison:* `ctx` is a cancellation signal plus a deadline, like a `Future` you can cancel; but unlike `cancel(true)` it never interrupts anything, so the callee must check `ctx.Done()` itself.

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
| `internal/clock` | injectable `Clock` and `clock.Bangkok` (not used by the server yet) |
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
ServeMux → handleRoot (GET /) or handleHealth (GET /health) → writeJSON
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

func handleBoom(w http.ResponseWriter, _ *http.Request) {
	var a *article // nil pointer
	writeJSON(w, http.StatusOK, a.Title)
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

An invalid value stops the process before it listens: one ERROR line, then exit code 1. The line names the variable and the bad value. Real output (`env <VAR>=<value> go run ./cmd/ask`; the `exit status 1` line comes from `go run`):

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

Diagnose and fix:

```bash
lsof -nP -iTCP:8000 -sTCP:LISTEN
```
```
COMMAND   PID             USER   FD   TYPE             DEVICE SIZE/OFF NODE NAME
ask     66282 <user>              5u  IPv6 0xf311c3f0ed37cfeb      0t0  TCP *:8000 (LISTEN)
```

Stop that process (`kill <PID>`; for our server this is a graceful stop), or use another port: change `PORT` in `.env`, or run `env PORT=8001 go run ./cmd/ask` (a `PORT=8001 make run` prefix does **not** win over `.env`). The v1 Python backend also uses 8000, so check whether `uvicorn` is still running. One macOS detail seen during this check: a program listening **only on IPv4** with `SO_REUSEADDR` (a small Python test listener) did **not** stop our server from starting on `[::]:8000`. **Not verified:** which of the two then answers `localhost:8000`. Use `lsof` to see every listener.

**Missing tzdata: why it cannot happen.** `internal/clock` loads `Asia/Bangkok` once at start-up and panics if the zone is missing. A small Docker image with no `/usr/share/zoneinfo` (the distroless image in Epic 8) would normally hit this. It cannot happen here because `clock.go` imports `_ "time/tzdata"`, which builds a copy of the zone database into every binary that imports the package. Go uses it whenever the OS has no zone files. A test (`TestClockEmbedsTZData` in `internal/clock/clock_test.go`) fails if someone removes that import.

- Today `cmd/ask` does **not** import `internal/clock`, because no Epic 1 code needs Bangkok time. So the server binary currently neither loads a zone nor contains the zone database. Both arrive automatically with the first story that wires `internal/clock` into the server (the first one that needs Bangkok dates). Check what the binary contains with:

```bash
go list -deps ./cmd/ask | grep time/tzdata        # empty today
go list -deps ./internal/clock | grep time/tzdata # time/tzdata
```

- If you ever see `panic: clock: load location Asia/Bangkok: unknown time zone Asia/Bangkok`, the import was removed or the zone name was mistyped. Go's own error text for an unknown zone is `unknown time zone <name>` (checked with a scratch program and a misspelled name).

**freezegun install failure.** See the recorder failures table above.

**`make run` stops with a shell error.** The problem is a `.env` line; see [How `.env` is loaded](#how-env-is-loaded).

**The server starts but the browser gets a CORS error.** The page's origin is not exactly one of `ALLOWED_ORIGINS`. Compare the browser's `Origin` header with the configured list, including scheme and port. Test with `curl -i -H 'Origin: <origin>' localhost:8000/health`: no `Access-Control-Allow-Origin` header means the origin is not allowed.

**A test passes locally but fails in CI.** Run what CI runs: `go test -race -count=1 ./...` (CI never uses cached results). Also run `test -z "$(gofmt -l .)"`, because `gofmt -l` lists unformatted files but still exits 0.

<!-- Next chapter: Epic 2 — written in the last story of Epic 2 (D-031). -->
