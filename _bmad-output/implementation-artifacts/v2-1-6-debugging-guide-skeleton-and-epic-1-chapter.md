---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.6: Debugging guide skeleton and Epic 1 chapter

Status: done

<!-- ASK v2 story. Sprint key: v2-1-6-debugging-guide-skeleton-and-epic-1-chapter (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner who must debug alone,
I want `docs/debugging-guide-go.md` started with the basics of running, logging and debugging Go,
so that from day one I can trace what the service does without help.

**Implements:** D-031 · **Requirements:** AR26 · **Epic:** 1 (Go service foundation, last story of the epic, no owner gate — D-113)

## Acceptance Criteria

1. **Guide sections.** Given `docs/debugging-guide-go.md` does not exist, when the story is complete, then it exists with these sections: (1) How to run (`make run`, env vars table, `.env`), (2) Reading logs (slog JSON fields, filtering with `jq` by `request_id` / `job_id` / `news_id`), (3) Delve (`dlv debug ./cmd/ask`, breakpoints, `print`, `goroutines`, `stack`; VS Code launch configs), (4) Running one test (`go test ./internal/x -run TestName -v`, `-count=1`, `-race`, `dlv test ./internal/service -- -test.run TestIngest`), (5) Reading a Go stack trace and a panic (goroutine header, file:line, `created by`), (6) Go-vs-Java gotchas (errors as values vs exceptions, nil interface vs nil pointer, `defer` order, goroutine leaks and `ctx`, loop-variable semantics since Go 1.22, `go test -race`), (7) one chapter per epic, **and** every Java comparison is one or two sentences (e.g. `ServeMux` pattern ≈ `@GetMapping`, middleware ≈ servlet `Filter`).
2. **VS Code.** Given `backend-go/.vscode/launch.json`, when the owner opens the folder in VS Code, then there are configs "Run server" (loads `.env`) and "Debug current test".
3. **Epic 1 chapter.** Given the Epic 1 chapter, when the owner reads it, then it explains: how a request flows through middleware (request id → logging → recover → CORS → handler), the exact log lines `/` and `/health` emit, how to provoke and read a recovered panic, how config errors look at boot, how to run the spike test (Story 1.4) and the fixture recorder (Story 1.5), and common failures (port 8000 in use, missing tzdata — explain why it cannot happen with the embed, freezegun install failure) with how to diagnose each.
4. **Accuracy (orchestrator brief).** Every command, log line and error message in the guide is real — produced by running the code and pasted (timestamps/ids may vary, trimming is stated); anything that could not be run is marked as not verified. The live spike test is never run and Anthropic is never called; `make fixtures` may be run but the fixtures must stay byte-identical.
5. **Links and hygiene.** The guide is linked from `docs/README.md` and `backend-go/README.md` (the existing link resolves); `.vscode/launch.json` is not git-ignored; Go checks stay green (gofmt, vet, `go test -race -count=1 ./...`, golangci-lint 0 issues); no change under `backend/` or `frontend/`.

## Tasks / Subtasks

- [x] **Task 1 — collect real outputs (AC: 3, 4)**
  - [x] 1.1 `make run` + curl `/`, `/health`, `/nope`, `POST /health`, `//health`, CORS (allowed, disallowed, preflight), invalid `X-Request-ID`; SIGINT and SIGTERM (exit 0).
  - [x] 1.2 Config errors: `PORT=abc|70000`, `LOG_LEVEL=verbose`, four bad `ALLOWED_ORIGINS`; via `go run` and `make run`; broken `.env` lines; `LOG_LEVEL=warn`, `.env` with `PORT=8001 LOG_LEVEL=debug`.
  - [x] 1.3 Port in use (second server instance) + `lsof`.
  - [x] 1.4 Recovered panic via a throwaway `internal/httpapi/scratch_panic_test.go` (deleted), plus a late-panic handler (curl and Go client view).
  - [x] 1.5 Scratch programs outside the repo: unrecovered goroutine panic (`created by`), nil interface vs nil pointer, `defer` order, loop variable, `-race` on a racy test, `LoadLocation` error text.
  - [x] 1.6 `jq` recipes run against the real log; live `make run | jq -R 'fromjson? …'` pipe.
- [x] **Task 2 — Delve (AC: 1, 4)**
  - [x] 2.1 Install `dlv` 1.27.2 with `go install …@latest`.
  - [x] 2.2 `dlv debug ./cmd/ask --headless` + `dlv connect --init`: `break` file:line and function, `print`, `locals`, `next`, `step`, `stack`, `goroutines [-with user]`, `clearall`, `continue` with a live curl; `.env` sourced into `dlv debug` (port 8002 seen).
  - [x] 2.3 `dlv test ./internal/config -- -test.run TestLoadRejectsInvalidValues -test.v` with `condition`.
  - [x] 2.4 Interactive `dlv debug` through a pseudo-terminal (`script`) to confirm the prompt mode works (pager observed).
- [x] **Task 3 — tests and tools (AC: 1, 3, 4)**
  - [x] 3.1 `go test -run` with subtests, `[no tests to run]`, `(cached)`, `-race -count=1`.
  - [x] 3.2 Spike: offline `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -race -count=1 -v -run 'TestSpike[^L]' ./internal/ai` (PASS ×3) and the keyless live command (SKIP); missing `-tags spike` error. Live call never run.
  - [x] 3.3 `make fixtures` (byte-identical, `diff -r`), plus failures: `PYTHON=no-such-python`, `PYTHON=python3` (3.14), unreachable index (`PIP_INDEX_URL=http://127.0.0.1:9/simple PIP_RETRIES=0`) → freezegun install error; fixtures unchanged, no venv left.
- [x] **Task 4 — write the guide (AC: 1, 3)** — `docs/debugging-guide-go.md`, sections 1–7 with the Epic 1 chapter.
- [x] **Task 5 — VS Code (AC: 2, 5)** — `backend-go/.vscode/launch.json`; `git check-ignore` → not ignored.
- [x] **Task 6 — links, records, checks (AC: 5)**
  - [x] 6.1 `docs/README.md` row; `backend-go/README.md` Debugging section updated (link resolves).
  - [x] 6.2 Decision rows D-143…D-146; DW-23.
  - [x] 6.3 gofmt, vet (also `-tags spike`), golangci-lint (also `--build-tags spike`), `go test -race -count=1 ./...`; `git status` of `backend/`, `frontend/` clean; no scratch file left.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter + Edge Case Hunter + Acceptance Auditor, plus ~30 guide commands re-run by the reviewer). All patches applied to `docs/debugging-guide-go.md`; no Go code changed.

- [x] [Review][Patch] `VAR=x make run` never overrides `.env` copied from `.env.example` (it sets all three vars): the port-in-use fix `PORT=8001 make run` silently restarts on 8000 (reproduced) — rewrote §1 note, port-in-use fix, config-errors note and the `LOG_LEVEL=warn` check; use `.env` or `env VAR=x go run ./cmd/ask` [docs/debugging-guide-go.md:§1, §2 Levels, Epic 1 config errors / common failures]
- [x] [Review][Patch] "A line the shell cannot parse stops `make run`" is only true for syntax errors or a bad **last** line; an unquoted-space line elsewhere lets Go start with the variable unset (reproduced with the Makefile recipe) — described exactly; recipe quoted as in the Makefile [§1 How `.env` is loaded]
- [x] [Review][Patch] `make run | tee /tmp/ask.log` + Ctrl-C loses `shutting down`/`server stopped` (SIGPIPE; 3/3 runs) — now `tee -i` (3/3 lines kept, verified) with an explanation [§2 Filtering with jq]
- [x] [Review][Patch] Ctrl-C under `make run` also prints `make: *** [run] Error 1` (verified) — noted [§1 Stop the server]
- [x] [Review][Patch] VS Code spike tip could run `TestSpikeLive` with shell credentials (money rule D-080) — copy now also sets empty `ANTHROPIC_API_KEY`/`SPIKE_MODEL` (empty ⇒ skip, per `spike_test.go`) [§3 VS Code]
- [x] [Review][Patch] Nil-interface snippet printed a second line (`errors.As …`) it did not contain — snippet completed (re-run: identical output) [§6]
- [x] [Review][Patch] Race snippet put `go func` and `count++` on one line, contradicting "created at :13 / race at :15" — snippet in its real multi-line form (re-run: same lines) [§6 go test -race]
- [x] [Review][Patch] Late panic: "200 was already on the wire" was wrong (clients got nothing) — explained as buffered and discarded by the abort [Epic 1 recovered panic]
- [x] [Review][Patch] Subtest `-v` output silently trimmed (`=== RUN` lines) — full output; `[no tests to run]` warning lines are `-v` only [§4]
- [x] [Review][Patch] Inaccurate/over-long Java comparisons: checked-exception analogy (compiler does not enforce), `Future.cancel(true)` (it does interrupt), loop-var lambda (Java would not compile), §5 and Epic 1 comparisons over 2 sentences — reworded to ≤2 accurate sentences [§5, §6, Epic 1]
- [x] [Review][Patch] Smaller accuracy/clarity items: annotation inside the loop-var output block; `msg` "never variable" vs net/http WARN lines (now **Not verified**); `GOTRACEBACK=all` "for deadlocks" → added SIGQUIT dump (verified: dumps all goroutines, exit 2); Delve PORT 8002 vs curl 8000; missing `router` frame in scratch panic stack and `func1.1` vs `func1.func1` naming explained; `X-Request-Id` canonicalisation; VS Code test code lenses do not use `launch.json`; "15–25 s (14 s)" → "about 15 s"; recorder row literal `no-such-python`; `curl` prerequisite + its failure row; inconsistent "Not reproduced" → **Not verified**; golangci-lint v2.15.0 needed for the local CI one-liner; `dlv@latest` vs v1.27.2 outputs [various]
- [x] [Review][Defer] `make run` does not stop on a non-last bad `.env` line [backend-go/Makefile] — deferred as DW-24 (behaviour change outside a docs story; guide now documents it)

Dismissed (4): `Authorization: Bearer` claim (pinned by the offline spike test, D-138); module path `github.com/Suthidakhr/ASK` in outputs (public module path, not a local user name); `duration_ms 25` from a scripted pause; "with nothing selected every test runs" (already under the VS Code **Not verified** note / DW-23).

## Dev Notes

- **Scope:** documentation + one editor config. No Go code changes. Do not add a panic route, debug flag or tzdata import to production code (D-145, D-146).
- **Real behaviours the guide must describe** (from Stories 1.1–1.5): D-119 (empty = default), D-121 (`.env` sourced as shell, wins over the shell), D-122/D-128 (level filtering of boot lines), D-123 (no catch-all `/`, JSON 404/405 wrapper), D-124 (request-id rule), D-125/D-132 (origin validation), D-126 (rs/cors 204 preflight), D-127/D-130 (log keys, UTC time, `stack`), D-129/D-132 (shutdown 20 s, exit codes, second signal), D-131 (unclean path 404, abort after headers), D-135 (`-count=1`), D-136–D-138 (spike Path A, bearer key, `WithoutEnvironmentDefaults`), D-139–D-142 (fixture recorder).
- **Money rule:** never run `TestSpikeLive` with a key; every spike command uses `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL` [D-080].
- **Delve on macOS:** works through Apple's `debugserver`; `--log` prints harmless SME register errors on Apple silicon. Non-interactive runs need `--headless` + `dlv connect` (plain `dlv debug` with a non-tty stdin refuses or blocks).
- **Middleware order** (`internal/httpapi/middleware.go` `chain`): request id → access log → recover → CORS → max body → router → mux.

### References

- `_bmad-output/planning-artifacts/epics-v2.md` — Story 1.6
- `_bmad-output/planning-artifacts/architecture-v2.md` — "Debugging & Code-Tracing Guide Requirement [D-031]", "Logging [D-051]", project tree (`.vscode/launch.json`, `docs/debugging-guide-go.md`)
- `_bmad-output/project-context-v2-go.md` — debugging-guide rule
- Story files v2-1-1 … v2-1-5 (Dev Notes, Review Findings); `deferred-work-v2.md` DW-2, DW-18, DW-20, DW-22

## Dev Agent Record

### Agent Model Used

n/a

### Debug Log References

- `dlv` was not installed: `go install github.com/go-delve/delve/cmd/dlv@latest` (run from the scratchpad, `go.mod`/`go.sum` untouched) → `Delve Debugger Version: 1.27.2`. `~/go/bin` is not on `PATH`; the guide says to add it.
- First non-interactive attempts: `dlv debug … < /dev/null` → "Stdin is not a terminal …"; with `--allow-non-terminal-interactive=true` it blocked (no output, killed). `DevToolsSecurity -status` → "Developer mode is currently disabled", yet headless mode then worked; the guide keeps the developer-tools prompt as a **Not verified** hint only.
- Headless session on the server: breakpoint at `middleware.go:50` hit with `id = "dlv-demo-1"`; after `clearall`/`continue` curl got 200 and the access line showed `duration_ms 25`. A function breakpoint on `handleHealth` cannot `print r` (parameter is `_`), so the guide breaks in middleware.
- `dlv test` with `condition 1 raw == "abc"` stopped once in `parsePort` from `TestLoadRejectsInvalidValues.func1`.
- Port-in-use: a Python IPv4-only listener with `SO_REUSEADDR` on `0.0.0.0:8000` did **not** stop the Go server from binding `[::]:8000` on macOS (documented as an observation); a second Go server gives `listen tcp :8000: bind: address already in use`.
- Late panic: Go's `http.Client` retried the aborted GET, so one `request_id` produced two `panic recovered` lines; curl showed `(52) Empty reply from server`; access line status 200.
- `go list -deps ./cmd/ask | grep time/tzdata` → empty; `./internal/clock` → `time/tzdata` (D-145).
- `make fixtures` (13.8 s) → 49 fixtures, `diff -r` against a pre-run copy → identical; after the three provoked failures still identical, no `ask-v1-fixtures.*` left in `$TMPDIR`.
- Checks (backend-go, 2026-12-05): `gofmt -l .` → empty; `go vet ./...` ok; `go vet -tags spike ./...` ok; `golangci-lint run` → `0 issues.`; `golangci-lint run --build-tags spike` → `0 issues.`; `go test -race -count=1 ./...` → ok `cmd/ask`, `internal/clock`, `internal/config`, `internal/httpapi`, `internal/logx`. `git status --short backend frontend` → empty. Scratch test file deleted; no `.env`, `__debug_bin*` or debugger process left.

### Completion Notes List

- `docs/debugging-guide-go.md`: sections 1–6 plus §7 with the Epic 1 chapter (package map, request flow diagram, exact log lines and bodies for `/`, `/health`, 404, 405, unclean path, CORS; provoke-and-read a recovered panic incl. late panic; config error table; spike offline/live; fixture recorder and its failures; common failures: port in use, tzdata, freezegun, `.env`, CORS, CI-only failures). All outputs real; **Not verified** marks: 20 s drain timeout, breakpoint past `WriteTimeout`, VS Code configs (DW-23), macOS developer-tools prompt, live spike output, v1 start failure, README freezegun-mismatch message (verified in 1.5 review).
- `backend-go/.vscode/launch.json`: "Run server" (`envFile` `.env`), "Debug current test" (`${fileDirname}`, `-test.run ${selectedText}`). Not ignored by any `.gitignore`.
- Links: `docs/README.md` system-docs table; `backend-go/README.md` Debugging section.
- Decisions D-143 (verification method, Delve 1.27.2), D-144 (launch.json), D-145 (tzdata not yet in the server binary — explained, no code change), D-146 (panic demo via throwaway test). Deferred DW-23 (run the VS Code configs).
- Not changed: Go code, CI, `backend/`, `frontend/`, fixtures. Engineering-journal entry left to the orchestrator.

### File List

- `docs/debugging-guide-go.md` (new)
- `backend-go/.vscode/launch.json` (new)
- `docs/README.md` (modified — guide row)
- `backend-go/README.md` (modified — Debugging section)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-143…D-146)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-23)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 1.6 → review)
- `_bmad-output/implementation-artifacts/v2-1-6-debugging-guide-skeleton-and-epic-1-chapter.md` (this story)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Dev: guide (sections 1–7, Epic 1 chapter) from real runs, Delve 1.27.2 verified, `launch.json`, README links; D-143…D-146, DW-23; status review |
| 2026-12-05 | Code review (autonomous): 11 patch groups applied to the guide, DW-24 deferred, 4 dismissed; ~30 commands re-run and matched; status done |
