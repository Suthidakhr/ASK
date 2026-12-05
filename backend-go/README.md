# backend-go — ASK v2 API and workers

The Go rewrite of the ASK backend. It will serve the same HTTP contract as the v1 Python backend (`../backend/`, kept unchanged) to the unchanged Next.js frontend, store data in PostgreSQL and run the news pipeline in-process.

The module is being built story by story (see `../_bmad-output/planning-artifacts/epics-v2.md`). Right now it contains typed configuration, an injectable clock, JSON logging and an HTTP server that answers `GET /` and `GET /health` like v1. `make run` starts the server on `:8000` (the v1 port); stop it with Ctrl-C (SIGINT) or SIGTERM, which waits up to 20 s for requests still in progress.

```bash
curl -i localhost:8000/health                            # {"status":"healthy"}
curl -i -H 'X-Request-ID: my-id-1' localhost:8000/      # the id is echoed and appears in the log line
```

## Prerequisites

- Go 1.27 (`go version`)
- golangci-lint v2.15.0 (only for `make lint`)

## Commands

| Command | What it does |
|---|---|
| `make run` | Loads `.env` if it exists, then runs `go run ./cmd/ask` |
| `make test` | Runs every unit test with the race detector: `go test -race ./...` |
| `make lint` | Runs `golangci-lint run` with the pinned linter set in `.golangci.yml` |
| `make fixtures` | Re-records the v1 contract fixtures in `testdata/contract/` from the unmodified v1 app under a frozen clock (needs `python3.13` and PyPI access; not run in CI). See `testdata/contract/README.md` |

Run one package or one test: `go test ./internal/config -run TestLoadDefaultsAndOverrides -v`.

## CI

The `backend-go` job in `../.github/workflows/ci.yml` runs on every pull request and on pushes to `main`, next to the v1 `backend` and `frontend` jobs. In `backend-go/` it checks, in order: `gofmt -l .` (fails and lists any unformatted file), `go vet ./...`, golangci-lint v2.15.0 with `.golangci.yml`, and `go test -race -count=1 ./...` (`-count=1` because the restored build cache also holds test results, and a cached pass would hide a flaky test). The Go version comes from `go.mod`. Run the same checks locally with `test -z "$(gofmt -l .)" && go vet ./... && make lint && go test -race -count=1 ./...` (`gofmt -l` alone exits 0 even when it lists files).

`.golangci.yml` is pinned by the architecture (D-101). Do not add linters, exclusions or `//nolint` comments without a new row in `../_bmad-output/planning-artifacts/decision-log-v2.md`.

## Configuration

All configuration comes from environment variables, parsed once at startup by `internal/config`. For local development copy the example file: `cp .env.example .env`. `make run` sources `.env` as a shell script, so its values replace the same variables set in your shell, and a line it cannot parse stops `make run`. An unset or empty variable uses its default. An invalid value stops the process with one log line that names the variable, for example:

```
{"time":"...","level":"ERROR","msg":"service failed","err":"config: PORT: must be an integer from 1 to 65535, got \"abc\""}
```

| Variable | Default | Meaning |
|---|---|---|
| `PORT` | `8000` | HTTP port (1–65535) |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error` |
| `ALLOWED_ORIGINS` | `http://localhost:3000` | Comma-separated CORS origins, each exactly `http(s)://host[:port]` (no path, trailing slash, `*` or default port such as `:80`/`:443`) |

When the configuration is printed or logged, any variable whose name contains `TOKEN`, `KEY`, `PASSWORD` or `URL` is shown as `[REDACTED]`.

## Logs

Every line is one JSON object on stdout, with `time` in UTC. The level comes from `LOG_LEVEL`, so `warn` hides the INFO lines below. Each request gets a `request_id`: the incoming `X-Request-ID` header if it is 1–64 characters of `A-Z a-z 0-9 . _ -`, otherwise a new UUID. It is sent back in the `X-Request-ID` response header and is on every line logged for that request.

| `msg` | Level | When | Fields |
|---|---|---|---|
| `service configured` | INFO | config loaded | `port`, `log_level` |
| `http server started` | INFO | listening | `addr` |
| `http request` | INFO | after each request | `request_id`, `method`, `path`, `status`, `duration_ms` |
| `panic recovered` | ERROR | a handler panicked; the client got 500 `{"detail":"Internal Server Error"}` (if the response had already started, the connection is aborted instead) | `request_id`, `err`, `stack` |
| `shutting down` | INFO | SIGINT/SIGTERM received (a second signal force-quits) | — |
| `server stopped` | INFO | all requests finished; exit code 0 | — |
| `service failed` | ERROR | bad config, port in use, or requests still running after 20 s; exit code 1 | `err` |

## Layout

```
cmd/ask/main.go        wiring only: load config → build logger → HTTP server → wait for a signal
internal/config/       typed Config, Load(), validation, redaction
internal/clock/        Clock interface (System, Fixed) and clock.Bangkok (embedded tzdata)
internal/logx/         JSON logger, standard log keys, logger-in-context helpers (With, From)
internal/httpapi/      routes, middleware (request id → access log → recover → CORS → body limit),
                       JSON 404/405, writeJSON/writeError, server timeouts, graceful shutdown
```

`internal/` packages cannot be imported from outside this module (the compiler enforces it).

## Debugging

See [`docs/debugging-guide-go.md`](../docs/debugging-guide-go.md): how to run, read the logs with `jq`, use Delve (`dlv debug ./cmd/ask`, `dlv test`), run single tests, read a stack trace, Go-vs-Java gotchas, and one chapter per epic with its log lines and common failures. `.vscode/launch.json` has two VS Code debug configurations: "Run server" (loads `.env`) and "Debug current test".

## Rules for contributors and AI agents

`../_bmad-output/project-context-v2-go.md` holds the coding rules for this module; `../_bmad-output/planning-artifacts/architecture-v2.md` wins if they disagree.
