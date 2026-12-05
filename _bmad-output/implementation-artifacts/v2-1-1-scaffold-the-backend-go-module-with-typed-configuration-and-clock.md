---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.1: Scaffold the backend-go module with typed configuration and clock

Status: done

<!-- ASK v2 story. Sprint key: v2-1-1-scaffold-the-backend-go-module-with-typed-configuration-and-clock (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner (a Java engineer new to Go),
I want a hand-scaffolded `backend-go/` module with typed configuration and an injectable clock,
so that every later story builds on a layout I can read end to end, with no framework magic.

**Implements:** D-006, D-007, D-028, D-032, D-079 · **Requirements:** AR1, AR2 · **Epic:** 1 (Go service foundation, no owner gate — D-113)

## Acceptance Criteria

1. **Module and dependencies.** Given the repository root, when the story is complete, then `backend-go/` exists with `go.mod` declaring module `github.com/Suthidakhr/ASK/backend-go` and `go 1.27`, and the dependencies from the architecture's "Initialization commands" pinned to the listed versions (pgx v5.13.0, goose v3.30.2, anthropic-sdk-go/v2 v2.18.0, gofeed v1.5.0, rs/cors v1.11.1, x/time v0.16.0, x/net v0.63.0, go-cmp v0.7.0) — modules not yet imported may be added by the story that first imports them, at the same version.
2. **v1 untouched.** v1 `backend/` and `frontend/` are untouched.
3. **Makefile.** Given the module, when `make run`, `make test` and `make lint` are invoked, then they run `go run ./cmd/ask` (sourcing `.env` if present), `go test -race ./...` and `golangci-lint run` respectively.
4. **main is wiring only.** `cmd/ask/main.go` contains wiring only (load config → build logger → start components), no business logic.
5. **Typed config.** Given `internal/config`, when `config.Load()` reads the environment, then it returns a typed `Config` struct with `PORT` (default `8000`), `LOG_LEVEL` (default `info`), `ALLOWED_ORIGINS` (comma list, default `http://localhost:3000`), and the `Config` value's `String()`/`LogValue()` redacts every field whose name contains `TOKEN`, `KEY`, `PASSWORD` or `URL`.
6. **Fail fast.** An invalid value (e.g. `PORT=abc`) makes the process exit with a one-line message naming the variable.
7. **Config tests.** `config_test.go` covers defaults, invalid values and redaction (table-driven tests).
8. **Clock.** Given `internal/clock`, when business code needs the time, then it uses the `Clock` interface (`Now() time.Time`) with a `System` and a `Fixed` implementation, and `clock.Bangkok` is the `Asia/Bangkok` location loaded with `time/tzdata` embedded.
9. **Embedded tzdata test.** A unit test proves `Bangkok` resolves even when the OS has no zoneinfo (uses the embedded database).
10. **Docs.** Given `backend-go/.env.example` and `backend-go/README.md`, when a new developer reads them, then every variable introduced so far is documented with its default, and the README explains `make run`/`make test`/`make lint` and links to `docs/debugging-guide-go.md`.

## Tasks / Subtasks

- [x] **Task 1 — Create the module (AC: 1, 2)**
  - [x] 1.1 `mkdir backend-go`; `go mod init github.com/Suthidakhr/ASK/backend-go`; make sure `go.mod` says `go 1.27` (go1.27.4 is installed; `go mod init` writes `go 1.27.4` style lines on recent toolchains — edit to `go 1.27` if needed, no `toolchain` line needed).
  - [x] 1.2 Add only the modules this story imports: `github.com/google/go-cmp@v0.7.0` (tests). Do **not** add pgx/goose/SDK/gofeed/cors/x/time/x/net now — `go mod tidy` would remove them anyway because nothing imports them; AC 1 lets the first importing story add them at the pinned version.
  - [x] 1.3 Add `backend-go/.gitignore` with `.env` (root `.gitignore` only ignores `backend/.env`; do not edit v1 ignore rules).
- [x] **Task 2 — `internal/clock` (AC: 8, 9)** — red first
  - [x] 2.1 `clock_test.go` (table-driven where it branches): `Fixed` returns its instant; `System.Now()` is within a small window of real time and has a monotonic-independent UTC-able value; `Bangkok.String() == "Asia/Bangkok"`; a known UTC instant (`2026-06-22T03:00:00Z`) in `Bangkok` is `10:00` with offset `+07:00`; Bangkok-date edge (`2026-06-21T17:00:00Z` → `2026-06-22` in Bangkok, `16:59:59Z` → `2026-06-21`).
  - [x] 2.2 Embedded-tzdata guard test: assert `clock.go` blank-imports `time/tzdata` (parse the file with `go/parser`, `ImportsOnly`). See Dev Notes "Why the tzdata test looks like this".
  - [x] 2.3 Implement `clock.go`: `type Clock interface { Now() time.Time }`, `type System struct{}`, `type Fixed struct{ T time.Time }` (or `NewFixed(t)` — pick one, keep it obvious), `var Bangkok = mustLoad("Asia/Bangkok")`, `import _ "time/tzdata"`.
- [x] **Task 3 — `internal/config` (AC: 5, 6, 7)** — red first
  - [x] 3.1 `config_test.go` table-driven: defaults when nothing is set; defaults when set to empty string; valid overrides (`PORT=9000`, `LOG_LEVEL=DEBUG`/`warn`/`error`, `ALLOWED_ORIGINS=" https://a.com , ,https://b.com "` → `[https://a.com https://b.com]`); invalid values (`PORT=abc`, `PORT=0`, `PORT=70000`, `LOG_LEVEL=verbose`) return an error whose text names the variable; redaction table (`DATABASE_URL`, `ANTHROPIC_API_KEY`, `WEBHOOK_TOKEN`, `DB_PASSWORD` → redacted; `PORT`, `LOG_LEVEL`, `ALLOWED_ORIGINS` → shown); `String()` and `LogValue()` output for a known config; a guard test that every `Config` struct field appears in the field list used by `String()`/`LogValue()` (reflection in the test only), so a future secret field cannot skip redaction.
  - [x] 3.2 Implement `config.go`: `Load() (Config, error)` reads `os.LookupEnv`; an unexported `load(lookup func(string) (string, bool))` does the parsing so tests stay parallel-safe without `t.Setenv`. Errors are wrapped values, lowercase, no trailing punctuation, prefixed `config: <VAR>: ...`. `Config` implements `fmt.Stringer` and `slog.LogValuer`.
- [x] **Task 4 — `cmd/ask/main.go` wiring (AC: 4, 6)**
  - [x] 4.1 `main()` calls `run(stdout)`; on error it writes one JSON log line at ERROR (`msg="startup failed"`, `err=<message naming the var>`) and `os.Exit(1)`.
  - [x] 4.2 `run`: `config.Load()` → `slog.New(slog.NewJSONHandler(stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))` → log one INFO line `"service configured"` with `port`/`log_level` only (never the whole `Config`). No HTTP server yet (Story 1.2 adds it plus `internal/logx`, signals and graceful shutdown).
  - [x] 4.3 `main_test.go`: `run` with `PORT=abc` returns an error naming `PORT`; `run` with defaults writes exactly one JSON line at INFO. (Uses `t.Setenv`, so no `t.Parallel()` in these tests.)
- [x] **Task 5 — Makefile, `.env.example`, README (AC: 3, 10)**
  - [x] 5.1 `Makefile` with `run`, `test`, `lint` only (other targets — `generate`, `migrate`, `fixtures`, `docker`, `test-integration` — arrive with the stories that need them). `run` sources `.env` when present (`set -a; . ./.env; set +a`) and runs `go run ./cmd/ask`.
  - [x] 5.2 `.env.example`: `PORT`, `LOG_LEVEL`, `ALLOWED_ORIGINS` with defaults and one-line descriptions; no real values.
  - [x] 5.3 `README.md`: what the module is, prerequisites (Go 1.27, golangci-lint v2.15.0), `make run`/`make test`/`make lint`, env var table, layout so far, link to `../docs/debugging-guide-go.md` (created in Story 1.6 — say so).
- [x] **Task 6 — Verify (all ACs)**
  - [x] 6.1 `gofmt -l .` empty, `go build ./...`, `go vet ./...`, `go test -race ./...` (= `make test`), `make lint` (golangci-lint with its built-in defaults — the pinned `.golangci.yml` is Story 1.3's scope; nothing should need a `//nolint`).
  - [x] 6.2 Manual: `make run` prints the INFO line; `PORT=abc go run ./cmd/ask` prints one ERROR line naming `PORT` and exits 1.
  - [x] 6.3 `git status` shows no change under `backend/` or `frontend/`.

### Review Findings

Code review 2026-12-05 (bmad-code-review, autonomous; layers: Blind Hunter, Edge Case Hunter, Acceptance Auditor). 3 decided, 6 patched, 3 deferred, 21 dismissed.

- [x] [Review][Decision] Redaction is name-based, not marked on the field — kept as the AC states; the fields are now tied to their env names by tags and a guard test → D-120
- [x] [Review][Decision] `make run` lets `.env` override shell variables — kept as Task 5.1 specifies, documented in the README → D-121
- [x] [Review][Decision] `LOG_LEVEL=warn`/`error` hides the INFO boot line — kept, normal level filtering → D-122
- [x] [Review][Patch] Field-coverage guard compared counts only; now compares `fields()` names against new `env` struct tags [backend-go/internal/config/config.go:25, config_test.go:141]
- [x] [Review][Patch] No test proved `String()`/`LogValue()` redact; they now use `renderString`/`renderLogValue`, tested with secret names [backend-go/internal/config/config.go:125, config_test.go:162]
- [x] [Review][Patch] `make run` continued with defaults when `.env` failed to parse; now `|| exit 1` [backend-go/Makefile:4]
- [x] [Review][Patch] README did not state that `.env` overrides shell variables [backend-go/README.md:24]
- [x] [Review][Patch] Boot-line test did not check `msg` [backend-go/cmd/ask/main_test.go:38]
- [x] [Review][Patch] `.gitignore` missed `.env.*` variants (keeps `.env.example`) [backend-go/.gitignore]
- [x] [Review][Defer] `ALLOWED_ORIGINS` items not validated (trailing slash, no scheme, `*`) [backend-go/internal/config/config.go:85] — deferred to Story 1.2 (CORS); v1 parity per D-119
- [x] [Review][Defer] Config error messages echo the raw value; unsafe once secret vars are parsed [backend-go/internal/config/config.go:63] — deferred to Story 2.1 (first secret var)
- [x] [Review][Defer] `clock.Fixed` cannot be advanced [backend-go/internal/clock/clock.go:19] — deferred to the first story that needs a moving clock (Epic 4)

## Dev Notes

### Scope guardrails (read first)

- This story creates **only**: `go.mod`/`go.sum`, `.gitignore`, `Makefile`, `.env.example`, `README.md`, `cmd/ask/main.go` (+ test), `internal/config/` (+ test), `internal/clock/` (+ test).
- **Not in this story** (do not pull forward): `internal/logx`, HTTP server, `/` and `/health`, signal handling (1.2); `.golangci.yml` and the CI job (1.3 — `make lint` still works without it, golangci-lint falls back to its "standard" linter set); spike (1.4); fixtures script (1.5); `docs/debugging-guide-go.md` and `.vscode/launch.json` (1.6); `DATABASE_URL`, `MIGRATE_ON_START`, `SEED_DEMO_DATA`, AI vars, etc. (the stories that use them). AR1 lists `.golangci.yml` under the scaffold, but the epic assigns that file to Story 1.3 (D-101); follow the epic.
- New dependency = decision-log entry first. This story needs only `go-cmp v0.7.0`.

### Architecture and rules that apply here

- Module path `github.com/Suthidakhr/ASK/backend-go` [D-079]; directory `backend-go/` next to untouched `backend/` [D-032]; hand scaffold `cmd/` + `internal/` [D-007]; Go 1.27 [D-006]. [Source: architecture-v2.md#Starter Template Evaluation, #Complete Project Directory Structure]
- Config [D-028]: env vars parsed once at boot into a typed `config.Config` (stdlib only — no viper/godotenv); missing required infra vars → exit with clear message (none are required yet); secrets redacted (`slog.LogValuer` on `Config`). `os.Getenv`/`LookupEnv` only inside `internal/config`. Env names SCREAMING_SNAKE. [Source: project-context-v2-go.md#Config and logging; architecture-v2.md#Infrastructure & Deployment → Environment configuration]
- Never log the whole `Config` (anti-pattern list) — the redacting `LogValue()` is a safety net, not permission. main logs selected fields only.
- Clock: never `time.Now()` in business code; inject `clock.Clock`. `Asia/Bangkok` loaded once in `clock`, which imports `time/tzdata`. Never `time.Local`. [Source: project-context-v2-go.md#Time, #State and DI]
- Package-level vars only for constants, embedded files, compiled regexps. `clock.Bangkok` is a computed-once, read-only value like a compiled regexp, and the AC names it, so it is a package-level var created by a `mustLoad` helper (same pattern as `regexp.MustCompile`). No other package-level state.
- No `init()` that does work; no DI container; constructor injection in `main.go`.
- Errors: values, wrapped with `%w` when wrapping, lowercase, no trailing punctuation, prefixed by package (`config: PORT: ...`). Only `main` exits.
- Logging until Story 1.2: build a plain `slog.NewJSONHandler(stdout, ...)` in `main` at `cfg.LogLevel`. Use the standard key names where one exists (`err`); `port`/`log_level` are local to the boot line. Do not use `log.Printf`/`fmt.Println`.
- Comments: none by default; only a non-obvious *why* (e.g. why the tzdata import is blank, why empty string means "unset" for v1 parity).
- Package names short, singular (`config`, `clock`); files snake_case; no `util`/`common`.

### Behaviour decisions for config (pin these; they match v1)

| Var | Type in `Config` | Default | Parsing |
|---|---|---|---|
| `PORT` | `int` | `8000` | decimal integer 1–65535; otherwise error `config: PORT: ...` |
| `LOG_LEVEL` | `slog.Level` | `info` | case-insensitive `debug`/`info`/`warn`/`error`; otherwise error naming `LOG_LEVEL` |
| `ALLOWED_ORIGINS` | `[]string` | `["http://localhost:3000"]` | split on `,`, trim spaces, drop empty items; if nothing remains → default (exactly v1 `parse_allowed_origins` in `backend/app/main.py`) |

- Unset **or empty** → default for all three (v1 parity for `ALLOWED_ORIGINS`; same rule for the others keeps one mental model).
- Redaction: an env name containing `TOKEN`, `KEY`, `PASSWORD` or `URL` (upper-case match) shows `[REDACTED]` when non-empty, empty string when unset (useful for "is it set?" debugging without leaking it). No current field is secret; the rule is tested through the field-list helper and the struct-coverage guard so `DATABASE_URL` (Story 2.1) and the tokens/key (Stories 3.1, 6.x) are redacted automatically once added to the list.
- Report the first invalid variable (one-line message). Collecting several is not required by the AC.

### Why the tzdata test looks like this (AC 9)

Go's `time.LoadLocation` tries `$ZONEINFO`, then the OS directories (`/usr/share/zoneinfo`, …), then the embedded database registered by `import _ "time/tzdata"`. The OS directories are an unexported list inside the `time` package, so a unit test cannot hide them on a machine that has them (macOS dev box, ubuntu CI). The test therefore proves the two things that matter: `Bangkok` resolves to `Asia/Bangkok` at +07:00, and `clock.go` blank-imports `time/tzdata` so the fallback is linked into the binary (the distroless image in Story 8.1 has no OS zoneinfo to rely on). Record this reasoning in the Dev Agent Record and as a decision-log row.

### Testing standards

- stdlib `testing` + `go-cmp` (`cmp.Diff(want, got)`); no testify [D-029]. Table-driven with `t.Run(tc.name, …)` for every branching function. Unit tests parallel-safe (`t.Parallel()`), except tests that use `t.Setenv`.
- Run with `-race` (`make test`). Tests co-located (`foo_test.go`).
- Write the failure-mode tests (invalid values) before the happy path.

### Project Structure Notes

```
backend-go/
├── .env.example
├── .gitignore
├── Makefile
├── README.md
├── go.mod / go.sum
├── cmd/ask/main.go, main_test.go
└── internal/
    ├── clock/clock.go, clock_test.go
    └── config/config.go, config_test.go
```

Matches the architecture tree (`internal/config/config.go config_test.go`, `internal/clock/clock.go`). Variance: `cmd/ask/main_test.go` is not in the tree — it is added to test AC 6 (fail-fast message) without a subprocess.

### Library / version notes (latest-tech check)

- Versions were web-verified on 2026-12-05 in architecture-v2.md (*Verified Versions*); no re-check needed the same day. Toolchain installed locally: go1.27.4, golangci-lint 2.15.0, sqlc 1.31.1.
- Checked while scaffolding (rules ask for it): `anthropic-sdk-go/v2@v2.18.0` `go.mod` declares `go 1.25` (toolchain go1.25.8) — compatible with Go 1.27. Story 1.4 records it formally.
- Go ≥ 1.22 loop-variable semantics; `log/slog` (stdlib since 1.21); `slog.Level` and `slog.LogValuer` are stable.

### Previous story intelligence

First v2 story; no previous v2 story file. v1 story files in the same folder (`1-1-…` etc.) are Python/Next.js history and do not apply. Last commits are planning docs only (`d2d23fe docs(v2): …`, `e45cc9e chore: …`) — no Go code exists yet.

### References

- [Source: _bmad-output/planning-artifacts/epics-v2.md#Story 1.1]
- [Source: _bmad-output/planning-artifacts/architecture-v2.md#Starter Template Evaluation, #Implementation Patterns & Consistency Rules, #Complete Project Directory Structure, #Infrastructure & Deployment]
- [Source: _bmad-output/project-context-v2-go.md — Technology Stack, Language-Specific Rules, Config and logging, Testing Rules, Code Quality & Style Rules]
- [Source: _bmad-output/planning-artifacts/decision-log-v2.md — D-006, D-007, D-028, D-029, D-032, D-079, D-101, D-113, D-117]
- [Source: backend/app/main.py `parse_allowed_origins` — v1 default and parsing for ALLOWED_ORIGINS]

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (claude-opus-5-5), dev-story workflow, autonomous mode

### Debug Log References

- Red phase observed for every package: `clock` (no non-test files → build failed; then `TestClockEmbedsTZData` failed with the `time/tzdata` import missing, green after adding it), `config` (undefined `load`/`Config`), `cmd/ask` (undefined `run`).
- `go mod init` on go1.27.4 wrote `go 1.27.4`; changed to `go 1.27` with `go mod edit -go=1.27` (AC 1). No `toolchain` line.
- Final run (2026-12-05): `gofmt -l .` → empty; `go build ./...` OK; `go vet ./...` OK; `go test -race -count=1 ./...` → `ok cmd/ask`, `ok internal/clock`, `ok internal/config`; `make lint` (golangci-lint 2.15.0, built-in defaults) → `0 issues.`
- Forward check for Story 1.3: the architecture's pinned `.golangci.yml` (D-101) was copied to the scratchpad only (not into the repo) — `golangci-lint config verify` passes and `golangci-lint run -c <that file>` reports `0 issues.` after two fixes: package doc comments (revive `package-comments` is in the pinned rule list) and test data without a user:password URL (gosec G101).
- Manual: `make run` → one INFO JSON line `{"level":"INFO","msg":"service configured","port":8000,"log_level":"info"}`, exit 0. `PORT=abc go run ./cmd/ask` → one ERROR JSON line `"err":"config: PORT: must be an integer from 1 to 65535, got \"abc\""`, exit 1. `LOG_LEVEL=verbose` → same shape naming `LOG_LEVEL`, exit 1.
- `git status`: no changes under `backend/` or `frontend/`.
- Rules-file check while scaffolding: `anthropic-sdk-go/v2@v2.18.0` `go.mod` declares `go 1.25` (toolchain go1.25.8) — compatible with Go 1.27 (read from the module cache; the SDK is not added to `go.mod`). Story 1.4 records this formally.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created
- Module `github.com/Suthidakhr/ASK/backend-go`, `go 1.27`. Only `github.com/google/go-cmp v0.7.0` is required, because it is the only pinned module imported so far; pgx, goose, the Anthropic SDK, gofeed, rs/cors, x/time and x/net are added at their pinned versions by the first story that imports them (AC 1 allows this; D-119).
- `internal/clock`: `Clock` interface, `System{}`, `Fixed{T}`, `Bangkok` (package-level, created once by `mustLoad`, like `regexp.MustCompile`), blank import of `time/tzdata`. Tests: Fixed/System behaviour, location name, contract instant `2026-06-22T03:00:00Z` → `10:00+07:00`, Bangkok-midnight edges, and the tzdata import guard (why a guard and not an OS-less run: D-118).
- `internal/config`: `Load()` → `load(os.LookupEnv)` so tests inject a map and stay parallel-safe. `PORT` (8000, 1–65535), `LOG_LEVEL` (`slog.Level`, info; debug/info/warn/error), `ALLOWED_ORIGINS` (`[]string`, v1 parsing, default `http://localhost:3000`). Unset or empty → default. Errors: `config: <VAR>: …`, one line. `String()`/`LogValue()` go through one `fields()` list and `displayValue`, which redacts names containing TOKEN/KEY/PASSWORD/URL; a reflection-based test fails if a `Config` field is missing from `fields()`, so future secrets cannot bypass redaction (D-119).
- `cmd/ask/main.go`: wiring only — `config.Load()` → slog JSON logger at `LOG_LEVEL` → one INFO line with `port`/`log_level` (never the whole `Config`). No components to start yet; the HTTP server, `internal/logx` and signal handling are Story 1.2. On a config error `main` writes one ERROR JSON line and exits 1. `main_test.go` covers both paths through `run(io.Writer)` (uses `t.Setenv`, so not parallel).
- Makefile has only `run`, `test`, `lint` (other targets belong to later stories). `.env.example` and README document the three variables with defaults; README links to `docs/debugging-guide-go.md` (created in Story 1.6). `backend-go/.gitignore` ignores `.env` (root `.gitignore` only covers `backend/.env`).
- Package doc comments were added to the three packages: the pinned linter set for Story 1.3 enables revive `package-comments`, and Story 1.3 requires the current code to pass with no `//nolint`. These are the only comments besides two short *why* comments (tzdata fallback, v1 origins parity, the `fields()` redaction invariant).
- Note for reviewers: the log `time` field uses the machine's local offset (slog default). Logs are not API output, so this story leaves it; Story 1.2 (`internal/logx`) owns the logger setup.

### File List

- `backend-go/.env.example` (new)
- `backend-go/.gitignore` (new)
- `backend-go/Makefile` (new)
- `backend-go/README.md` (new)
- `backend-go/go.mod` (new)
- `backend-go/go.sum` (new)
- `backend-go/cmd/ask/main.go` (new)
- `backend-go/cmd/ask/main_test.go` (new)
- `backend-go/internal/clock/clock.go` (new)
- `backend-go/internal/clock/clock_test.go` (new)
- `backend-go/internal/config/config.go` (new)
- `backend-go/internal/config/config_test.go` (new)
- `_bmad-output/implementation-artifacts/v2-1-1-scaffold-the-backend-go-module-with-typed-configuration-and-clock.md` (new — this story)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — v2-epic-1 in-progress; story → review)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-118, D-119 appended; D-120–D-122 from code review)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (new — code review deferrals)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story file created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Implemented Story 1.1 (dev-story, autonomous mode): backend-go module scaffold, `internal/config`, `internal/clock`, wiring-only `main`, Makefile, `.env.example`, README; decisions D-118, D-119; status review |
| 2026-12-05 | Code review (autonomous): 6 patches applied (config field/env-tag guard, redaction render test, Makefile `.env` failure, README precedence note, boot-line `msg` check, `.gitignore`), decisions D-120–D-122, 3 items in `deferred-work-v2.md`; status done |
