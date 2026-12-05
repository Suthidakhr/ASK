---
baseline_commit: d2d23fe77d024f8e540d2f0b08bae4de90c10d20
---

# Story 1.4: Structured-output spike — choose Path A or Path B once

Status: done

<!-- ASK v2 story. Sprint key: v2-1-4-structured-output-spike-choose-path-a-or-path-b-once (D-117). -->
<!-- Tracking file: _bmad-output/implementation-artifacts/sprint-status-v2.yaml. Go rules: _bmad-output/project-context-v2-go.md. -->

## Story

As the owner who pays for Claude,
I want the structured-output mechanism of the Go SDK checked before any AI code is written,
so that only one code path is built and tested (D-071).

**Implements:** D-071, D-055 🔁 (outcome mapping context), D-080 · **Requirements:** AR5, FR-A01 (groundwork) · **Epic:** 1 (Go service foundation, no owner gate — D-113; the optional live call is owner-run, D-080, not a gate)

## Acceptance Criteria

1. **SDK inspection recorded.** Given `github.com/anthropics/anthropic-sdk-go/v2` v2.18.0 in the module cache, when the dev agent inspects `MessageNewParams` and related types, then this story file records whether a JSON-schema structured-output parameter (`output_config.format` or the SDK's equivalent field) exists, with the exact Go type names and the SDK source file/line inspected, **and** the SDK's minimum Go version from its `go.mod`.
2. **Request-shape test.** Given the inspection result, when a throwaway test (`backend-go/internal/ai/spike_test.go`, build tag `spike`) sends a request built with the candidate path to an `httptest` server, then the test asserts the serialized request body contains the JSON schema in the expected position (Path A: `output_config.format`) or a single tool with `strict: true` and `tool_choice: {"type":"auto"}` (Path B), **and** no network call to Anthropic is made by the default test run (the `spike` tag is excluded from `make test` and CI).
3. **Owner-run live confirmation.** Given the owner chooses to run the live confirmation, when the owner runs, from `backend-go/`, `ANTHROPIC_API_KEY=… SPIKE_MODEL=… go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai` (the epic's command plus `-count=1` so a cached pass is never shown and `-v` so the `t.Logf` result is printed; documented in this story file; the debugging guide gets it in Story 1.6, whose Epic 1 chapter must explain "how to run the spike test"), then one real call with a tiny input is made and the parsed structured result is printed; without both env vars the test is skipped, **and** the dev agent never runs it with a real key.
4. **Decision logged, file kept.** Given the outcome, when the story is complete, then a decision-log row is appended (next free D-ID after D-135) stating "Structured output: Path A|B", the evidence, and whether the live call was run (if not: status `⏳ OWNER: confirm with live call`), **and** the `spike` test file is kept (tagged) as executable documentation; **no production `ai` code** is written.

## Tasks / Subtasks

- [x] **Task 1 — add the SDK and inspect it (AC: 1)**
  - [x] 1.1 `cd backend-go && go get github.com/anthropics/anthropic-sdk-go/v2@v2.18.0` (pinned version from the architecture "Initialization commands"; AC 1 of Story 1.1 lets the first importing story add it).
  - [x] 1.2 In `$(go env GOMODCACHE)/github.com/anthropics/anthropic-sdk-go/v2@v2.18.0/` read: `go.mod` (min Go), `message.go` (`MessageNewParams`, `OutputConfigParam`, `JSONOutputFormatParam`, `Message`, `StopReason`, `Usage`, and the Path B types `ToolParam.Strict`, `ToolChoiceAutoParam` for comparison), `client.go` (`NewClient`, default env options), `option/requestoption.go` (`WithBaseURL`, `WithAPIKey`, `WithMaxRetries`, `WithHTTPClient`, `WithoutEnvironmentDefaults`).
  - [x] 1.3 Record every name with `file:line` in Dev Agent Record → "SDK evidence" (Dev Agent Record is a section dev-story may edit).
  - [x] 1.4 Check DW-15: after `go get`, `go.mod` still says `go 1.27` (the SDK needs only `go 1.25`, so no bump is expected).
- [x] **Task 2 — request-shape test against `httptest` (AC: 2)**
  - [x] 2.1 Create `backend-go/internal/ai/spike_test.go`, first line `//go:build spike`, then a `// Package ai …` doc comment (revive `package-comments` is enabled and this is the package's only file), `package ai`. Only the chosen path is built (D-071): Path A if `MessageNewParams` has the structured-output field, else Path B.
  - [x] 2.2 Client for the fake: `option.WithoutEnvironmentDefaults()` (no env key/base URL/profile can leak in), `option.WithBaseURL(srv.URL)`, `option.WithAPIKey("spike-fake-key")`, `option.WithMaxRetries(0)` (queue owns retries), `option.WithHTTPClient(...)` with an explicit `Timeout` and a transport that **fails the test** for any host other than the `httptest` server.
  - [x] 2.3 Assert on the decoded request body: method/path `POST /v1/messages`, `x-api-key` header, `model`, `max_tokens`, Path A → `output_config.format.type == "json_schema"` and `output_config.format.schema` equal (`cmp.Diff`) to the schema passed in, `output_config.effort` sent explicitly; no `tools`/`tool_choice` keys. Exactly one request received.
  - [x] 2.4 The fake answers a canned `Message` whose `content` is a `thinking` block **followed by** the text block with the JSON (Opus 5.5 always thinks, so the text block is not always `content[0]`), `stop_reason: end_turn`, usage — assert the SDK decodes `StopReason`, `Usage`, that the text is found by `block.Type == "text"` (not by index), and the JSON parses into a typed struct.
  - [x] 2.5 Also assert a zero `OutputConfig` is omitted from the body (`omitzero`), so a request without structured output carries no `output_config` key.
- [x] **Task 3 — owner-only live test (AC: 3)**
  - [x] 3.1 `TestSpikeLive` in the same file: `t.Skip` unless **both** `ANTHROPIC_API_KEY` and `SPIKE_MODEL` are non-empty. No default model (D-040). Client: `option.WithoutEnvironmentDefaults()` + `option.WithAPIKey(key)` (so a shell `ANTHROPIC_BASE_URL`, `ANTHROPIC_AUTH_TOKEN` or profile cannot redirect or re-authenticate the call; the SDK then uses its production base URL), `WithMaxRetries(0)`, `http.Client{Timeout: 60 * time.Second}`. One call, tiny input, `max_tokens` 1024 (thinking counts against it on Opus 5.5; the cap bounds cost), effort `low`, same schema as the fake test. Fail the test on `refusal` or `max_tokens` stop reasons or unparsable JSON; print the parsed result, stop reason and usage with `t.Logf`; never log the key.
  - [x] 3.2 Dev agent proves the skip with the key explicitly unset: `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai` → `SKIP`. **Never run it with a key.**
- [x] **Task 4 — default runs exclude the spike; module hygiene (AC: 2)**
  - [x] 4.1 `go test -race -count=1 ./...` (no tag) does not compile the spike file; `go vet ./...` and `go vet -tags spike ./...` clean; `golangci-lint run` and `golangci-lint run --build-tags spike` → 0 issues; `gofmt -l .` empty.
  - [x] 4.2 `env -u ANTHROPIC_API_KEY go test -tags spike -race -count=1 -run 'TestSpike[^L]' ./internal/ai` passes.
  - [x] 4.3 `go mod tidy`: decide how `go.mod` keeps the SDK while it is imported only under the `spike` tag; log the decision.
- [x] **Task 5 — record the outcome (AC: 1, 4)**
  - [x] 5.1 Decision-log rows (next free after D-135): the Path decision (status `⏳ OWNER: confirm with live call`), plus any other decision made during dev.
  - [x] 5.2 Update `_bmad-output/project-context-v2-go.md` (its own rule: "update it after the D-071 structured-output spike"): SDK min Go version and the chosen path.
  - [x] 5.3 Story file: SDK evidence, owner command and cost, Dev Agent Record, File List, Change Log; status `review` here and in `sprint-status-v2.yaml`.

### Review Findings

Code review 2026-12-05 (autonomous; Blind Hunter, Edge Case Hunter, Acceptance Auditor): 0 decision-needed, 5 patch (all applied), 0 defer, 12 dismissed.

- [x] [Review][Patch] Env-leak markers in `newFakeClient` could not fail (explicit `WithBaseURL`/`WithAPIKey` win anyway; mutation-confirmed), and the live client's no-base-URL construction was never exercised offline — added `newLiveClient` (shared with `TestSpikeLive`) and `TestSpikeClientIgnoresEnv`: env `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN`/`ANTHROPIC_CUSTOM_HEADERS` set, a transport that blocks every request, assert URL `https://api.anthropic.com/v1/messages`, bearer = explicit key, no env header; dropping `WithoutEnvironmentDefaults` makes it fail [backend-go/internal/ai/spike_test.go]
- [x] [Review][Patch] Live test accepted output that breaks the schema (`json.Unmarshal` accepts `{}`, extra keys, any sentiment) — `parseSpikeResult`: required keys, `DisallowUnknownFields`, sentiment in the enum, non-empty summary; used by the fake and live tests [backend-go/internal/ai/spike_test.go]
- [x] [Review][Patch] Live test passed on any stop reason except `refusal`/`max_tokens` — now requires `end_turn`; `max_tokens` gets its own message (cap hit, not a Path A rejection) [backend-go/internal/ai/spike_test.go]
- [x] [Review][Patch] Whitespace-only `ANTHROPIC_API_KEY`/`SPIKE_MODEL` opened the live gate — values are trimmed before the skip check [backend-go/internal/ai/spike_test.go]
- [x] [Review][Patch] D-138 overstated the env-leak proof and stated bearer auth as confirmed; DW-18 named only the 400 failure — D-138 reworded (test name, live confirmation pending), DW-18 adds "401 → revisit D-138 (1)" [decision-log-v2.md, deferred-work-v2.md]

Dismissed (with reason): effort `low` and `max_tokens` 1024 in the live test (Task 3.1 sets them for cost); Task 2.3 "`x-api-key`" wording (SDK sends bearer; documented in Debug Log and D-138); package doc comment in a tagged test file (Task 2.1 requires it; vet/lint clean); `anthropic-version` header and `messages` shape not asserted (not in the ACs); zero-`OutputConfig` test construction (clarity only; `CLAUDE_EFFORT` is validated by config in Epic 6); SDK line numbers in D-136 (pinned to v2.18.0); `go.sum` 43→141 count (not checkable from git, harmless); debugging-guide command (Story 1.6 epic AC already requires "how to run the spike test"); architecture still says "unverified" (already DW-17); transitive indirect modules in `go.mod` (SDK's own graph, D-137); diff contains Story 1.1–1.3 doc edits (not attributed to this story).

## Dev Notes

### Scope guardrails (read first)

- **Money rule:** the owner pays for Claude. The dev agent never makes a real call to Anthropic and never runs `TestSpikeLive` with a key, even if one exists in the environment — unset `ANTHROPIC_API_KEY` explicitly (`env -u ANTHROPIC_API_KEY …`) in every command that runs spike-tagged tests. The `httptest` test is the evidence [D-080, escalation list].
- **No production `ai` code.** `internal/ai/` contains only `spike_test.go`. The real `ai.Client` (prompts, outcome mapping D-072, budget hooks) is Epic 6. Do not create `client.go`, interfaces, or helpers "for later".
- **Build only the chosen path** [D-071]: the test exercises Path A **or** Path B, never both.
- No changes to `backend/`, `frontend/`, CI workflow (the tag is excluded simply by not passing `-tags`, Story 1.3 Dev Notes), Makefile.
- No secrets anywhere. The fake key is an obviously fake literal.

### SDK and API facts the test must respect

- `option.WithoutEnvironmentDefaults()` skips every env autoload (`ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_PROFILE`, `ANTHROPIC_BASE_URL`) but still applies the production base URL, so the fake test must also pass `option.WithBaseURL(srv.URL)`; user options are applied after the defaults.
- JSON-schema output rules (Claude API docs, structured outputs): every `object` needs `"additionalProperties": false`; no `minLength`/`maximum`-style constraints; no recursion. Use a tiny schema such as `{type: object, properties: {sentiment: {type: string, enum: [positive, neutral, negative]}, summary: {type: string}}, required: [sentiment, summary], additionalProperties: false}`.
- On Opus 5.5 thinking cannot be disabled — leave `Thinking` unset; depth is `OutputConfig.Effort`. Forced `tool_choice` returns 400 there (why Path B would need `auto`).
- `stop_reason: refusal` can return output that does not match the schema; `max_tokens` can truncate it (D-055 maps both).

### Owner live call — command and cost

Run from `backend-go/`, only if the owner chooses (D-080):

```sh
ANTHROPIC_API_KEY=<test key> SPIKE_MODEL=<model id, e.g. claude-haiku-5-5 or claude-opus-5-5> \
  go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai
```

Offline spike tests (no key, no network): `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -race -count=1 -v -run 'TestSpike[^L]' ./internal/ai`.

One request, roughly 150–250 input tokens, output capped at `max_tokens` = 1024 (thinking + JSON; typically far less at effort `low`). Upper bound per run at list prices in the Claude API docs (2026, verify on the pricing page): `claude-opus-5-5` ($4/$20 per MTok) ≈ 0.001 + 0.0205 ≈ **$0.02**; `claude-sonnet-5-5` ($2/$10) ≈ **$0.01**; `claude-haiku-5-5` ($0.10/$0.50) ≈ **$0.001**. Expected real cost is below these bounds.

### Architecture context

- SDK: `github.com/anthropics/anthropic-sdk-go/v2` **v2.18.0**, SDK retries = 0 (the queue owns retries) [architecture-v2 "AI Integration"].
- Structured output [D-071]: Path A = JSON-schema output (`output_config.format`); Path B = one `strict: true` tool, `tool_choice: auto` + instruction (forced `tool_choice` returns 400 on Opus 5.5 / Sonnet 5.5), missing tool call → `Retry`. Outcome `no_tool_call` in `ai_calls` exists **only if Path B** is chosen.
- `CLAUDE_EFFORT` (default `medium`) is sent explicitly.
- Every `http.Client` has an explicit `Timeout`; Claude 60 s per call [project-context-v2-go].
- Only `internal/ai` imports the Anthropic SDK [project-context-v2-go] — the spike lives there.
- Tests: stdlib `testing`, `httptest`, `go-cmp`; no testify, no mocks; "Use a fake Claude: an `httptest.Server`… Tests never make paid calls. The only real call is the manual D-071 spike" [project-context-v2-go, D-029].
- Model: no default, no hard-coded id [D-040 ⏳ OWNER] → the live test reads `SPIKE_MODEL`.

### Module hygiene

`go mod tidy` treats all build tags as enabled (except `ignore`), so a requirement imported only by a `//go:build spike` file stays in `go.mod`. Confirm empirically and log the decision (Task 4.3). Story 1.1 rule: new dependency = decision-log entry; the SDK is already on the allowed-modules list at this exact version.

### Previous story intelligence (1.1–1.3)

- Regression command is `go test -race -count=1 ./...` (D-135); lint config `.golangci.yml` is pinned (D-101), no `//nolint` (Story 1.3 AC 4).
- Story 1.1 already peeked at the SDK `go.mod`: `go 1.25` (toolchain go1.25.8) — this story records it formally.
- DW-15: a dependency's `go get` must not raise `go.mod`'s `go` line above 1.27 (golangci-lint build Go). Check after `go get`.
- DW-16: CI has no tidy check yet; keep `go.mod`/`go.sum` tidy by hand.

### Project Structure Notes

- New: `backend-go/internal/ai/spike_test.go` (package `ai`, test-only, tag `spike`). Updated: `backend-go/go.mod`, `backend-go/go.sum`.
- Package name `ai` per project-context naming list.

### References

- [Source: _bmad-output/planning-artifacts/epics-v2.md#Story 1.4]
- [Source: _bmad-output/planning-artifacts/architecture-v2.md#AI Integration (Claude)] and "Verified Versions" (SDK min Go unverified)
- [Source: _bmad-output/planning-artifacts/decision-log-v2.md D-055, D-071, D-080, D-040]
- [Source: _bmad-output/project-context-v2-go.md "Claude (anthropic-sdk-go v2)", "Testing"]
- [Source: _bmad-output/implementation-artifacts/v2-1-1-…md, v2-1-3-…md]

## Dev Agent Record

### Agent Model Used

n/a

### SDK evidence

Module `github.com/anthropics/anthropic-sdk-go/v2@v2.18.0` in `$(go env GOMODCACHE)`. Paths below are relative to that directory.

- **Minimum Go:** `go.mod` l.3 `go 1.25`, l.5 `toolchain go1.25.8`. Our `go.mod` stays `go 1.27` after `go get` (DW-15: no bump).
- **Structured-output field exists → Path A.**
  - `message.go:17980` `type MessageNewParams struct`; l.17994 `MaxTokens int64` `json:"max_tokens"`; l.18064 `Messages []MessageParam`; l.18069 `Model Model` `json:"model,omitzero"`; **l.18105 `OutputConfig OutputConfigParam` `json:"output_config,omitzero"`**; `ToolChoice ToolChoiceUnionParam` / `Tools []ToolUnionParam` (both `omitzero`).
  - `message.go:10865` `type OutputConfigParam struct`; l.10872 `Effort OutputConfigEffort` `json:"effort,omitzero"`; **l.10875 `Format JSONOutputFormatParam` `json:"format,omitzero"`**.
  - `message.go:10891` `type OutputConfigEffort string`; l.10894–10898 `OutputConfigEffortLow|Medium|High|Xhigh|Max`.
  - `message.go:8906` `type JSONOutputFormatParam struct`; l.8908 `Schema map[string]any` `json:"schema,omitzero" api:"required"`; l.8910 `Type constant.JSONSchema` `json:"type" default:"json_schema"` (zero value marshals as `"json_schema"`).
- **Path B types (comparison only, not built):** `message.go:13385` `type ToolParam struct`, l.13412 `Strict param.Opt[bool]` `json:"strict,omitzero"`; l.13599 `type ToolChoiceAutoParam struct`; l.13502 `type ToolChoiceUnionParam struct`.
- **Response:** `message.go:8954` `type Message struct`; l.8995 `Content []ContentBlockUnion`; l.9031 `StopReason StopReason`; l.9056 `Usage Usage`. l.6843 `type ContentBlockUnion struct` (l.6852 `Type string`, l.6847 `Text string`), l.6956 `func (u ContentBlockUnion) AsText() TextBlock`; l.12251 `type TextBlock struct` (`Text string`). l.12223 `type StopReason string`; l.12226 `StopReasonEndTurn`, l.12227 `StopReasonMaxTokens`, l.12231 `StopReasonRefusal`. l.16449 `type Usage struct`, l.16459 `InputTokens int64`, l.16461 `OutputTokens int64`.
- **Request helpers:** `message.go:96` `func (r *MessageService) New(ctx, params MessageNewParams, opts ...option.RequestOption) (*Message, error)`; l.10684 `NewUserMessage(blocks ...ContentBlockParamUnion) MessageParam`; l.7162 `NewTextBlock(text string) ContentBlockParamUnion`.
- **Client:** `client.go:25` `Messages MessageService` (field of `Client`); `client.go:242` `func NewClient(opts ...option.RequestOption) Client` — with `option.HasWithoutEnvironmentDefaults(opts)` the defaults are only `WithEnvironmentProduction()` (l.245–246), otherwise `DefaultClientOptions()` (l.61) reads `ANTHROPIC_BASE_URL` (l.72) and the credential chain; user options are applied after the defaults (l.253).
- **Options (`option/requestoption.go`):** l.152 `WithBaseURL`, l.186 `WithHTTPClient`, l.230 `WithMaxRetries` (panics on negative), l.503 `WithoutEnvironmentDefaults` (skips `ANTHROPIC_API_KEY`, `ANTHROPIC_AUTH_TOKEN`, `ANTHROPIC_PROFILE`, env federation, `ANTHROPIC_BASE_URL`; keeps the production base URL), l.596 `WithEnvironmentProduction` (`https://api.anthropic.com/`), **l.604–609 `WithAPIKey` sets header `authorization: Bearer <key>`** (no `x-api-key`).
- **Docs cross-check:** Claude API skill docs (`shared/tool-use-concepts.md` "Structured Outputs") — `output_config.format` is the canonical parameter; supported on Opus 5.5, Sonnet 5.5, Haiku 5.5 among others; every object needs `additionalProperties: false`.

### Debug Log References

- `go get github.com/anthropics/anthropic-sdk-go/v2@v2.18.0` (previous run) left the SDK `// indirect`; `go.mod` `go` line unchanged (`go 1.27`).
- First run of `TestSpikePathARequestShape` failed: `x-api-key = "", want the fake key` and `Authorization = "Bearer spike-fake-key"`. Source check (`option/requestoption.go:604–609`) showed v2.18.0 sends the API key as a bearer token; the assertion was changed to pin that (`Authorization == "Bearer spike-fake-key"`, no `x-api-key`) → D-138. Task 2.3's "`x-api-key` header" therefore reads "the API-key header the SDK actually sends".
- Mutation checks on a scratchpad copy (deleted afterwards): removing `OutputConfig.Format` → `output_config mismatch`, FAIL; base URL `http://blocked.invalid` → transport guard `request to "blocked.invalid", want only the fake server`, FAIL (no dial); text selection broken → `no text block in response`, FAIL. So each key assertion can fail.
- `go mod tidy`: first attempt failed on the network (`sum.golang.org … unexpected EOF`, go.mod untouched); `go mod tidy -diff` then showed the only `go.mod` change is moving the SDK into the direct `require` block, plus `go.sum` checksums; `go mod tidy` applied; `go mod tidy -diff` clean; `go mod verify` → `all modules verified` → D-137.
- Final checks (2026-12-05, `ANTHROPIC_API_KEY`/`SPIKE_MODEL` unset in every spike run):
  - `gofmt -l .` → empty
  - `go vet ./...` → ok; `go vet -tags spike ./...` → ok
  - `go test -race -count=1 ./...` → ok `cmd/ask`, `internal/clock`, `internal/config`, `internal/httpapi`, `internal/logx` (`internal/ai` not built without the tag)
  - `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -race -count=1 -v -run 'TestSpike[^L]' ./internal/ai` → PASS `TestSpikePathARequestShape`, `TestSpikeZeroOutputConfigOmitted`
  - `env -u ANTHROPIC_API_KEY -u SPIKE_MODEL go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai` → `SKIP` ("set both ANTHROPIC_API_KEY and SPIKE_MODEL …")
  - `golangci-lint run` → `0 issues.`; `golangci-lint run --build-tags spike` → `0 issues.` (v2.15.0 built with go1.27.2)

### Completion Notes List

- **Outcome: Path A** (D-136). The SDK has `MessageNewParams.OutputConfig.Format` (`JSONOutputFormatParam`); the request-shape test proves the schema lands at `output_config.format.schema` with `type: "json_schema"` and `effort` sent explicitly, with no `tools`/`tool_choice`. SDK minimum Go: 1.25.
- `backend-go/internal/ai/spike_test.go` (`//go:build spike`, package doc comment, `package ai`) is the only file in `internal/ai`; no production `ai` code. Tests: `TestSpikePathARequestShape`, `TestSpikeZeroOutputConfigOmitted` (fake server only; the transport fails the test for any other host; env leak markers for `ANTHROPIC_BASE_URL`/`ANTHROPIC_AUTH_TOKEN` are proven ignored), `TestSpikeLive` (owner-only, skips unless both env vars are set; `WithoutEnvironmentDefaults` + explicit key, retries 0, 60 s timeout, effort `low`, `max_tokens` 1024; fails on `refusal`/`max_tokens`).
- **The live call was not run** (money rule, D-080). D-136 stays `⏳ OWNER: confirm with live call`; DW-18 tracks it. Owner command and cost: Dev Notes → "Owner live call — command and cost".
- `go.mod`: SDK now a direct requirement, `go.sum` 43 → 141 lines (D-137). D-138 records SDK facts for Epic 6 (bearer header, no env autoload, select text by type). `project-context-v2-go.md` updated (SDK min Go, Path A, client construction). DW-17 (architecture text still says "unverified") and DW-18 (live call pending) added.
- Not changed: `backend/`, `frontend/`, CI workflow, Makefile, README. The debugging-guide entry "how to run the spike test" belongs to Story 1.6.

### File List

- `backend-go/internal/ai/spike_test.go` (new)
- `backend-go/go.mod` (modified — SDK direct requirement)
- `backend-go/go.sum` (modified — SDK checksums)
- `_bmad-output/implementation-artifacts/v2-1-4-structured-output-spike-choose-path-a-or-path-b-once.md` (this story)
- `_bmad-output/implementation-artifacts/sprint-status-v2.yaml` (modified — 1.4 → review)
- `_bmad-output/implementation-artifacts/deferred-work-v2.md` (modified — DW-17, DW-18)
- `_bmad-output/planning-artifacts/decision-log-v2.md` (modified — D-136, D-137, D-138)
- `_bmad-output/project-context-v2-go.md` (modified — Claude section, SDK min Go)

## Change Log

| Date | Change |
|---|---|
| 2026-12-05 | Story created (create-story, autonomous mode); status ready-for-dev |
| 2026-12-05 | Story validated against the create-story checklist: added SDK/API facts (thinking block first, schema rules, env-default behaviour), owner command with `-count=1 -v`, cost estimate, live-test client rules; SDK evidence moved to Dev Agent Record |
| 2026-12-05 | Dev: Path A chosen (D-136), spike test added, `go.mod` tidy (D-137), SDK facts pinned (D-138), project-context updated, DW-17/18 logged; status review |
| 2026-12-05 | Code review (autonomous): 5 patches applied (`TestSpikeClientIgnoresEnv` + shared `newLiveClient`, strict `parseSpikeResult`, live test requires `end_turn`, trimmed env gate, D-138/DW-18 wording); SDK evidence re-verified against v2.18.0 source; all checks green; status done (live call stays an owner item, DW-18) |
