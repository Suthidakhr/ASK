---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.3: Continuous integration job for backend-go

Status: done

<!-- ASK v2 story. Sprint key: v2-1-3-continuous-integration-job-for-backend-go (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner,
I want CI to vet, lint and test `backend-go/` on every push and pull request,
so that the architecture's patterns are enforced automatically before I review a story.

**Implements:** D-029, D-030, D-101 · **Requirements:** AR22 (partial) · **Epic:** 1 (Go service foundation, no owner gate — D-113) · **Watches:** DW-11 (`freePort` race — flakes become visible once CI runs)

## Acceptance Criteria

1. **CI job.** Given `.github/workflows/ci.yml`, when the story is complete, then a `backend-go` job exists alongside the **unchanged** v1 jobs (`backend`, `frontend`), using Go 1.27 with module caching and working directory `backend-go`.
2. **Steps.** The job runs `gofmt -l` (fails if any file is listed), `go vet ./...`, `golangci-lint` **v2.15.0** and `go test -race ./...`.
3. **Pinned linter config.** Given `backend-go/.golangci.yml`, when the linter runs, then its content is the architecture's pinned `.golangci.yml` (D-101): govet, staticcheck, errcheck, ineffassign, unused, gosec, revive (rule `exported` disabled), errorlint, contextcheck, bodyclose, sqlclosecheck, formatter gofmt; `golangci-lint config verify` passes.
4. **Clean code, no suppressions.** The current code passes the pinned config with **no `//nolint` directives**.
5. **Proof the job fails.** Given a deliberately unformatted file or a failing test on a branch, when CI runs, then the `backend-go` job fails — verified once by the dev agent locally (with `act` or by documented reasoning in this file); **no push is made by the agent**.

## Tasks / Subtasks

- [x] **Task 1 — pinned linter config (AC: 3, 4)**
  - [x] 1.1 Create `backend-go/.golangci.yml` with the architecture's pinned content **byte-for-byte** (section "`.golangci.yml` (pinned)" in architecture-v2.md). No extra linters, no `exclusions`, no `run:` block.
  - [x] 1.2 `cd backend-go && golangci-lint config verify` → exit 0.
  - [x] 1.3 `golangci-lint run` (now picks up the committed file automatically; this is also `make lint`) → `0 issues.`; `grep -rn "nolint" --include='*.go' .` → nothing.
- [x] **Task 2 — CI job (AC: 1, 2)**
  - [x] 2.1 Read `.github/workflows/ci.yml` fully. Add a third job `backend-go` **after** `frontend`; do not edit a single character of the `on:` block or the `backend`/`frontend` jobs.
  - [x] 2.2 Job shape: `name: Backend Go (vet + lint + race tests)`, `runs-on: ubuntu-latest`, job-level `permissions: contents: read`, `defaults.run.working-directory: backend-go`.
  - [x] 2.3 Steps, in this order: checkout → `actions/setup-go` with `go-version-file: backend-go/go.mod` and `cache-dependency-path: backend-go/go.sum` (caching is on by default; module cache + build cache) → gofmt check that **prints** the offending files and exits 1 → `go vet ./...` → `golangci/golangci-lint-action` with `version: v2.15.0`, `working-directory: backend-go` → `go test -race ./...`.
  - [x] 2.4 Action majors: see "Action versions" below (D-133). `uses:` paths take the repo root as reference; `go-version-file`/`cache-dependency-path` are **repo-root relative** (step `with:` inputs ignore `defaults.run.working-directory`), the lint action needs its own `working-directory` input.
- [x] **Task 3 — local verification (AC: 1, 2, 5)**
  - [x] 3.1 YAML parses: `ruby -ryaml -e 'y=YAML.load_file(".github/workflows/ci.yml"); p y["jobs"].keys'` → `["backend", "frontend", "backend-go"]`; `git diff .github/workflows/ci.yml` shows only added lines.
  - [x] 3.2 Run every `run:` step of the new job, extracted from the YAML (not retyped), in `backend-go/` → all exit 0 (plus `golangci-lint run` as the lint step's equivalent).
  - [x] 3.3 Negative proof (AC 5) in a **scratchpad copy** of `backend-go/` (never in the repo): (a) add an unformatted `.go` file → the gofmt step exits non-zero and lists it; (b) add a failing test → `go test -race ./...` exits non-zero. Record the commands and exit codes in the Debug Log.
  - [x] 3.4 Regression: `gofmt -l .` empty, `go build ./...`, `go vet ./...`, `go test -race -count=1 ./...` all green; v1 `backend/` and `frontend/` untouched (`git status --short backend frontend` empty).
- [x] **Task 4 — docs and tracking (AC: 1)**
  - [x] 4.1 `backend-go/README.md`: one short "CI" paragraph (job name, the four checks, that `.golangci.yml` is pinned by D-101 and changes need a decision-log row) and the `make lint` row says it uses `.golangci.yml`.
  - [x] 4.2 Decision-log rows (next free IDs after D-132): action versions (D-133), workflow triggers unchanged (D-134), anything else decided during dev.
  - [x] 4.3 Story file: Dev Agent Record, File List, Change Log; state clearly which parts are verified only locally.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor; reviewer re-ran all checks). 0 decision-needed, 2 patch, 4 defer, 15 dismissed.

- [x] [Review][Patch] CI `go test` served cached results — setup-go restores GOCACHE (holds test results, key = `go.sum` hash, saved once), so unchanged packages print `(cached)` and flakes (DW-11) never re-run; now `go test -race -count=1 ./...` (D-135) [.github/workflows/ci.yml:71-73]
- [x] [Review][Patch] README local recipe could not fail on unformatted files (`gofmt -l` exits 0) — now `test -z "$(gofmt -l .)"` and the CI test command [backend-go/README.md:29]
- [x] [Review][Defer] checkout keeps `GITHUB_TOKEN` in `.git/config` (`persist-credentials`) [.github/workflows/ci.yml:51] — deferred, DW-13 (repo-wide CI hardening, Epic 8)
- [x] [Review][Defer] no job `timeout-minutes` [.github/workflows/ci.yml:42] — deferred, DW-14 (Story 2.1 with the postgres service)
- [x] [Review][Defer] golangci-lint build Go vs `go.mod` `go` line on a future bump [backend-go/go.mod:3] — deferred, DW-15 (whoever bumps either)
- [x] [Review][Defer] no `go mod tidy`/`verify` check; gofmt step walks `testdata/` [.github/workflows/ci.yml:57] — deferred, DW-16 (Story 2.1 / first Go fixture)
- D-134 (triggers unchanged) reviewed and kept; row amended with the duplicate-run trade-off and the note that `feat/v2-go` is only checked once a (draft) PR is open.

## Dev Notes

### Scope guardrails (read first)

- **In scope:** `backend-go/.golangci.yml` (new), a `backend-go` job in `.github/workflows/ci.yml` (update), a README paragraph, decision rows.
- **Not in this story** (do not pull forward): `sqlc diff` and the `postgres:18` service + `go test -race -tags integration -p 1 ./...` step from D-030/D-099 — there is no `sqlc.yaml`, no SQL and no integration-tagged test yet; Story 2.1 (store foundation) adds both to this job. The `spike` build tag (1.4) is excluded simply by not passing `-tags`. Fixtures (1.5), debugging guide and `.vscode` (1.6), Dockerfile (8.x), `tick.yml` (deployment), govulncheck (not in the architecture).
- **v1 untouched:** no change to `backend/`, `frontend/`, or the v1 jobs. CLAUDE.md working agreement: never commit or push; no AI attribution anywhere.
- **No secrets.** The job needs none; `GITHUB_TOKEN` is used implicitly by the lint action with `contents: read`.

### Current state of the file this story updates — `.github/workflows/ci.yml`

- Today: workflow `CI`, triggers `push` to `main` and every `pull_request`; job `backend` (Python 3.13, pip cache, `pytest -q` in `backend/`), job `frontend` (Node 20, npm cache, `tsc --noEmit` + `npm test` in `frontend/`). Both use `actions/checkout@v4`.
- This story: **appends** the `backend-go` job. Nothing else changes.
- Must be preserved: the two v1 jobs exactly, including their action majors (`checkout@v4`, `setup-python@v5`, `setup-node@v4`) — upgrading them is a v1 change and out of scope.

### Triggers (D-134)

The epic says "every push and pull request". The existing `on:` block runs on pushes to `main` and on every pull request (any branch). Changing `on:` would also change when the v1 jobs run, which the brief forbids. Every story branch reaches `main` through a PR, so every change is checked before merge; a bare push to a feature branch without a PR is not checked. Keep `on:` as is and record it (D-134). If the owner wants feature-branch pushes checked, it is a one-line change (`push: branches: ['**']`) that affects all three jobs.

### Action versions (D-133)

The architecture pins golangci-lint **v2.15.0** but no action majors. Looked up on 2026-12-05 (GitHub releases API, latest): `actions/checkout` v7.0.1, `actions/setup-go` v7.1.0, `golangci/golangci-lint-action` v9.3.0. Use major tags `actions/checkout@v7`, `actions/setup-go@v7`, `golangci/golangci-lint-action@v9` (same major-tag style as the v1 jobs; node24 runtime). Checked from the v9/v7 `action.yml` files: lint action inputs `version` (binary install accepts `v2.15.0`), `working-directory`, `verify` (default `true` → runs the config JSON-schema check, i.e. `config verify`, on every run); setup-go inputs `go-version-file`, `cache` (default `true`), `cache-dependency-path`. The v1 jobs keep `checkout@v4`; two majors in one file is accepted (v1 must not change). SHA pinning is not used anywhere in the repo; not introduced here.

### Go version

`go-version-file: backend-go/go.mod` → setup-go reads `go 1.27` and installs the latest 1.27.x (go1.27.4 today), the same as the owner's machine. One source of truth: bumping `go.mod` bumps CI.

### The job (reference shape — adapt only with a reason)

```yaml
  backend-go:
    name: Backend Go (vet + lint + race tests)
    runs-on: ubuntu-latest
    permissions:
      contents: read
    defaults:
      run:
        working-directory: backend-go
    steps:
      - uses: actions/checkout@v7
      - uses: actions/setup-go@v7
        with:
          go-version-file: backend-go/go.mod
          cache-dependency-path: backend-go/go.sum
      - name: gofmt
        run: |
          unformatted="$(gofmt -l .)"
          if [ -n "$unformatted" ]; then
            echo "These files need gofmt:"
            echo "$unformatted"
            exit 1
          fi
      - run: go vet ./...
      - uses: golangci/golangci-lint-action@v9
        with:
          version: v2.15.0
          working-directory: backend-go
      - run: go test -race ./...
```

Why print instead of `test -z "$(gofmt -l .)"`: the owner sees *which* file failed in the log. `gofmt -l` itself exits 0 even when it lists files, so the explicit check is required. The race detector needs cgo; `ubuntu-latest` has gcc, so `-race` works without extra setup.

### `.golangci.yml` — copy exactly

From architecture-v2.md "`.golangci.yml` (pinned)" [D-101]: `version: "2"`, `linters.default: none`, the 11 linters, revive's explicit 22-rule default list minus `exported`, `formatters.enable: [gofmt]`. Do not add `run.timeout`, `issues.exclude*`, `exclusions` or extra linters — any change is a pattern change and needs a decision row. `make lint` (`golangci-lint run`) picks it up automatically from the module root.

### Previous story intelligence (1.1, 1.2)

- Both stories ran the pinned config from the scratchpad (`golangci-lint config verify` OK, `run -c <file>` → `0 issues.`). Fixes already made for it: package doc comments on every package (revive `package-comments`), no user:password URL in test data (gosec G101), contextcheck → named deferred `reportPanic`, gosec G102 in a test → `net.JoinHostPort("", "0")` with a why comment. So the committed config should pass with zero changes to Go code; if it does not, fix the code, never add `//nolint`.
- DW-11: `freePort` probe-then-bind race in `cmd/ask/main_test.go`. Not fixed here; if CI shows a flake, that is the trigger to fix it (let `run` accept port 0).
- Toolchain on the dev machine: go1.27.4, golangci-lint 2.15.0 (same version CI installs).

### Testing standards

No Go code changes are expected, so no new Go tests. Verification is: the full existing suite under `-race`, lint with the committed config, YAML parse, the job's `run:` steps executed locally, and the negative proof (Task 3.3). `act` is not installed on the dev machine; state that the GitHub run itself is unverified until the first push/PR.

### What stays unverified until the first GitHub run

Action resolution and download on GitHub's runner; setup-go reading `go.mod` and its cache keys; the lint action's binary download of v2.15.0 and its annotations; `-race` on the ubuntu runner; actual job timing.

### Project Structure Notes

Matches the architecture tree: `backend-go/.golangci.yml` and `.github/workflows/ci.yml  # UPDATE: backend-go job`. No variance.

### References

- [Source: _bmad-output/planning-artifacts/epics-v2.md#Story 1.3]
- [Source: _bmad-output/planning-artifacts/architecture-v2.md#Verified Versions (golangci-lint v2.15.0), #Infrastructure & Deployment → CI [D-030], #Enforcement and `.golangci.yml` (pinned) [D-101], #Complete Project Directory Structure]
- [Source: _bmad-output/project-context-v2-go.md#Code Quality (gofmt, vet, golangci-lint, pinned config)]
- [Source: _bmad-output/planning-artifacts/decision-log-v2.md D-029, D-030, D-099, D-101]
- [Source: _bmad-output/implementation-artifacts/deferred-work-v2.md DW-11]
- [Source: _bmad-output/implementation-artifacts/v2-1-2-http-server-skeleton-with-structured-logging-and-health.md#Debug Log References (forward lint check)]

## Dev Agent Record

### Agent Model Used

Claude Opus 5.5 (dev-story, autonomous mode)

### Debug Log References

- Action lookup (2026-12-05, GitHub releases API): `actions/checkout` v7.0.1, `actions/setup-go` v7.1.0, `golangci/golangci-lint-action` v9.3.0. `action.yml` of setup-go@v7 and golangci-lint-action@v9 read for the inputs used; both run on node24. setup-go@v7 docs: `go-version-file` is repo-root relative; `go 1.27` without a patch resolves to the latest available 1.27.x (runner tool cache first, then the manifest) → D-133.
- `.golangci.yml` extracted from architecture-v2.md with `awk` (the fenced block under "`.golangci.yml` (pinned)"), so it is byte-identical to the pinned text.
- `golangci-lint config verify` → exit 0. `golangci-lint run -v` → `Used config file .golangci.yml`, `Active 12 linters: [bodyclose contextcheck errcheck errorlint gofmt gosec govet ineffassign revive sqlclosecheck staticcheck unused]` (11 linters + gofmt formatter) → `0 issues.` with **no Go code changes**. `grep -rn nolint --include='*.go'` → no matches.
- YAML: `ruby -ryaml` loads `.github/workflows/ci.yml`; jobs `["backend", "frontend", "backend-go"]`; `on` = `{"push"=>{"branches"=>["main"]}, "pull_request"=>nil}` (unchanged). `git diff --stat` → 32 insertions, 0 deletions.
- Local job run: a scratchpad script (`ruby run_steps.rb`) loads the workflow, takes the `backend-go` job's steps **from the YAML** and runs each `run:` with bash `-e` in `backend-go/` (the lint action is replaced by its local equivalent `golangci-lint config verify && golangci-lint run`). Result: gofmt exit 0, go vet exit 0, golangci-lint `0 issues.` exit 0, `go test -race ./...` all 5 packages ok → ALL STEPS PASSED.
- Negative proof (AC 5), on scratchpad copies of `backend-go/` (deleted afterwards; repo untouched): (a) added `internal/clock/unformatted.go` (`func   badlyFormatted( ) int {return 1}`) → gofmt step prints `These files need gofmt: internal/clock/unformatted.go`, exit 1, job stops; (b) added `internal/clock/fail_test.go` with `t.Fatal` → gofmt, vet and lint pass, `go test -race ./...` prints `FAIL github.com/Suthidakhr/ASK/backend-go/internal/clock`, exit 1. On GitHub a non-zero step exit fails the job and skips later steps, so both cases fail the `backend-go` job.
- Final regression (2026-12-05): `gofmt -l .` empty; `go build ./...` ok; `go vet ./...` ok; `go test -race -count=1 ./...` ok for `cmd/ask`, `internal/clock`, `internal/config`, `internal/httpapi`, `internal/logx`; `golangci-lint run` `0 issues.`; `git status --short backend frontend` empty.

### Completion Notes List

- Ultimate context engine analysis completed - comprehensive developer guide created.
- `backend-go/.golangci.yml` added with the architecture's pinned content (D-101); config verifies and the existing code passes with 0 issues and no `//nolint` — the forward checks in Stories 1.1/1.2 had already fixed everything it flags. `make lint` now uses it.
- `.github/workflows/ci.yml`: new `backend-go` job appended after `frontend` (checkout@v7 → setup-go@v7 from `go.mod` with module/build cache → gofmt check that lists offending files → `go vet ./...` → golangci-lint-action@v9 with v2.15.0 → `go test -race ./...`), working directory `backend-go`, `permissions: contents: read`. The `on:` block and the v1 jobs are byte-for-byte unchanged (D-134).
- `backend-go/README.md`: new "CI" section; `make lint` row mentions `.golangci.yml`.
- Decisions D-133 (action versions, Go version from `go.mod`, permissions) and D-134 (triggers unchanged) logged.
- **Verified only locally** (no `act` on this machine, no push by the agent): YAML validity, the exact `run:` commands, the linter config, the pass case and both failure cases. **Unverified until the first GitHub run:** that the three actions resolve and run on `ubuntu-latest`; setup-go picking Go 1.27.x and restoring/saving its cache; the lint action downloading golangci-lint v2.15.0, its config verify and PR annotations; `-race` on the runner; timings. Note: `backend-go/` (including `go.sum`) is still untracked in git — the job can only pass once the owner commits it.
- Not done here by design: `sqlc diff` and the `postgres:18` integration-test step (D-030/D-099) — added by Story 2.1, when SQL and `integration`-tagged tests first exist. DW-11 (`freePort` race) stays deferred; CI is now where a flake would show.

### File List

- `.github/workflows/ci.yml` (modified — `backend-go` job appended)
- `backend-go/.golangci.yml` (new)
- `backend-go/README.md` (modified — CI section)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-133, D-134; D-135 and D-134 amendment from code review)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-13..DW-16 from code review)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — story status)
- `_bmad-output/implementation-artifacts/v2-1-3-continuous-integration-job-for-backend-go.md` (new — this file)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Implemented Story 1.3 (dev-story, autonomous mode): pinned `.golangci.yml`, `backend-go` CI job, README CI section; decisions D-133, D-134; verified locally (pass + two failure cases); status review |
| 2026-12-05 | Code review (autonomous): 2 patches (`-count=1` in CI test step — D-135; README local gofmt check), D-134 amended, DW-13..DW-16 deferred; checks re-run green; status done |
