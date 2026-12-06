package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

// Status is a jobs.status value.
type Status string

const (
	StatusQueued    Status = "queued"
	StatusRunning   Status = "running"
	StatusSucceeded Status = "succeeded"
	StatusDead      Status = "dead"
)

const (
	OutcomeFailed        = "failed"         // Permanent, or Retry with attempts exhausted
	OutcomeDeferralLimit = "deferral_limit" // D-106
	// OutcomeInterrupted: re-queued by shutdown, no attempt used (D-093). Not a
	// Result: the lane writes it with Store.RequeueInterruptedJob.
	OutcomeInterrupted = "interrupted"
)

// maxErrorBytes bounds jobs.last_error (D-257).
const maxErrorBytes = 1024

// Handler runs one job. It reports what happened as a Result value instead of
// an exception; the queue turns the Result into the row update.
type Handler func(ctx context.Context, job Job) Result

type resultKind int

const (
	resultNone resultKind = iota // the zero Result: a handler bug
	resultDone
	resultRetry
	resultRetryWith
	resultDefer
	resultPermanent
)

// Result is what a handler returns. Build it with Done, Retry, RetryWith,
// Defer or Permanent; the fields are unexported so no other shape exists.
type Result struct {
	kind    resultKind
	outcome string
	err     error
	until   time.Time
	patch   map[string]any
}

// Done: the job succeeded; attempts are not changed.
func Done(outcome string) Result { return Result{kind: resultDone, outcome: outcome} }

// Retry: a transient failure; costs one attempt, runs again after a backoff.
func Retry(err error) Result { return Result{kind: resultRetry, err: err} }

// RetryWith is Retry plus keys merged into the payload, so the next attempt
// can behave differently (e.g. retry_with_more_tokens, Epic 6).
func RetryWith(err error, patch map[string]any) Result {
	return Result{kind: resultRetryWith, err: err, patch: patch}
}

// Defer: not a failure (Claude overloaded, budget spent); runs again at until
// without using an attempt. until must be a concrete future time.
func Defer(until time.Time, outcome string) Result {
	return Result{kind: resultDefer, until: until, outcome: outcome}
}

// Permanent: retrying cannot help; the job is dead.
func Permanent(err error) Result { return Result{kind: resultPermanent, err: err} }

func (r Result) isDone() bool { return r.kind == resultDone }

// orPermanent turns the zero Result into a Permanent failure.
func (r Result) orPermanent() Result {
	if r.kind == resultNone {
		return Permanent(errors.New("jobs: handler returned no result"))
	}
	return r
}

// Transition is the row state a result produces (also what the 4.2 loop logs).
type Transition struct {
	Status              Status
	Attempts, Deferrals int
	RunAt               time.Time
	Payload             json.RawMessage
	Outcome             string    // "" → NULL
	LastError           string    // "" → keep stored value
	FinishedAt          time.Time // zero → NULL
}

// next applies the "Result → row transition" table of Story 4.1 (D-072,
// D-106, D-255). It is pure, so every row of the table is unit-tested.
func next(job Job, r Result, now time.Time, maxDeferrals int, randN func(int64) int64) (Transition, error) {
	r = r.orPermanent()
	tr := Transition{
		Attempts:  job.Attempts,
		Deferrals: job.Deferrals,
		RunAt:     job.RunAt,
		Payload:   job.Payload,
	}
	switch r.kind {
	case resultDone:
		tr.Status = StatusSucceeded
		tr.Outcome = r.outcome
		tr.FinishedAt = now
	case resultRetry, resultRetryWith:
		if r.kind == resultRetryWith {
			merged, err := mergePayload(job.Payload, r.patch)
			if err != nil {
				return Transition{}, fmt.Errorf("jobs: job %d: retry patch: %w", job.ID, err)
			}
			tr.Payload = merged
		}
		tr.LastError = sanitizeError(r.err)
		attempts := job.Attempts + 1
		if attempts < job.MaxAttempts {
			tr.Status = StatusQueued
			tr.Attempts = attempts
			tr.RunAt = now.Add(backoff(attempts, randN))
			break
		}
		// min keeps attempts <= max_attempts (DB CHECK) for a job that was
		// re-queued by hand without resetting its attempts.
		tr.Status = StatusDead
		tr.Attempts = min(attempts, job.MaxAttempts)
		tr.Outcome = OutcomeFailed
		tr.FinishedAt = now
	case resultDefer:
		tr.Deferrals = job.Deferrals + 1
		if tr.Deferrals >= maxDeferrals {
			tr.Status = StatusDead
			tr.Outcome = OutcomeDeferralLimit
			tr.FinishedAt = now
			break
		}
		tr.Status = StatusQueued
		tr.RunAt = r.until
		tr.Outcome = r.outcome
	case resultPermanent:
		tr.Status = StatusDead
		tr.Attempts = min(job.Attempts+1, job.MaxAttempts)
		tr.Outcome = OutcomeFailed
		tr.LastError = sanitizeError(r.err)
		tr.FinishedAt = now
	}
	return tr, nil
}

// sanitizeError makes an error storable in a text column (D-257): valid
// UTF-8, no NUL byte (PostgreSQL rejects it), at most maxErrorBytes bytes
// cut on a character boundary.
func sanitizeError(err error) string {
	if err == nil {
		return "unspecified error"
	}
	s := strings.ToValidUTF8(err.Error(), "�")
	s = strings.ReplaceAll(s, "\x00", "")
	if s == "" {
		// "" would mean "keep the stored last_error" and show a stale error.
		return "unspecified error"
	}
	if len(s) <= maxErrorBytes {
		return s
	}
	n := maxErrorBytes
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n]
}

// mergePayload sets every patch key on the JSON object raw. Keys come out
// sorted (encoding/json sorts map keys), which jsonb ignores anyway.
func mergePayload(raw json.RawMessage, patch map[string]any) (json.RawMessage, error) {
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, fmt.Errorf("payload is not a JSON object: %w", err)
	}
	if obj == nil {
		return nil, errors.New("payload is not a JSON object: null")
	}
	for k, v := range patch {
		b, err := json.Marshal(v)
		if err != nil {
			return nil, fmt.Errorf("patch key %q: %w", k, err)
		}
		obj[k] = b
	}
	return json.Marshal(obj)
}
