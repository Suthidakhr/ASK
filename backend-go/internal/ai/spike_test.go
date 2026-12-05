//go:build spike

// Package ai will hold the Claude integration (Epic 6). Until then it contains
// only the Story 1.4 structured-output spike (D-071, D-080): executable
// documentation of the request shape of the chosen path (Path A, JSON-schema
// output via output_config.format) and an owner-run live call.
//
// The file is compiled only with -tags spike, so `make test` and CI never
// build it. TestSpikeLive skips unless both ANTHROPIC_API_KEY and SPIKE_MODEL
// are set; it makes one real, billed call and must only be run by the owner:
//
//	ANTHROPIC_API_KEY=<test key> SPIKE_MODEL=<model id> \
//	  go test -tags spike -count=1 -v -run TestSpikeLive ./internal/ai
package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/google/go-cmp/cmp"
)

// fakeCredential is sent only to the local httptest server.
const fakeCredential = "spike-fake-key"

// spikeResult is the typed shape of the structured output.
type spikeResult struct {
	Sentiment string `json:"sentiment"`
	Summary   string `json:"summary"`
}

// spikeSchema follows the structured-output rules: every object has
// additionalProperties false, no length or range constraints.
func spikeSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"sentiment": map[string]any{
				"type": "string",
				"enum": []string{"positive", "neutral", "negative"},
			},
			"summary": map[string]any{"type": "string"},
		},
		"required":             []string{"sentiment", "summary"},
		"additionalProperties": false,
	}
}

// spikeParams builds the Path A request: JSON-schema output in
// OutputConfig.Format and the effort sent explicitly.
func spikeParams(model string, effort anthropic.OutputConfigEffort, maxTokens int64) anthropic.MessageNewParams {
	return anthropic.MessageNewParams{
		Model:     anthropic.Model(model),
		MaxTokens: maxTokens,
		Messages: []anthropic.MessageParam{
			anthropic.NewUserMessage(anthropic.NewTextBlock(
				`Classify the sentiment of this headline and summarise it in one short sentence: "SET index closes higher as bank shares rally."`)),
		},
		OutputConfig: anthropic.OutputConfigParam{
			Effort: effort,
			Format: anthropic.JSONOutputFormatParam{Schema: spikeSchema()},
		},
	}
}

// parseSpikeResult decodes the structured output strictly: unknown keys,
// missing keys, a sentiment outside the enum or an empty summary are errors,
// so a passing run shows the schema was actually enforced.
func parseSpikeResult(text string) (spikeResult, error) {
	var keys map[string]json.RawMessage
	if err := json.Unmarshal([]byte(text), &keys); err != nil {
		return spikeResult{}, fmt.Errorf("not a JSON object: %w", err)
	}
	for _, k := range []string{"sentiment", "summary"} {
		if _, ok := keys[k]; !ok {
			return spikeResult{}, fmt.Errorf("missing key %q", k)
		}
	}
	dec := json.NewDecoder(strings.NewReader(text))
	dec.DisallowUnknownFields()
	var got spikeResult
	if err := dec.Decode(&got); err != nil {
		return spikeResult{}, fmt.Errorf("does not match the schema: %w", err)
	}
	if !slices.Contains([]string{"positive", "neutral", "negative"}, got.Sentiment) {
		return spikeResult{}, fmt.Errorf("sentiment %q outside the enum", got.Sentiment)
	}
	if strings.TrimSpace(got.Summary) == "" {
		return spikeResult{}, fmt.Errorf("empty summary")
	}
	return got, nil
}

// newLiveClient is the construction TestSpikeLive uses and Epic 6 copies
// (D-138): no environment defaults, explicit key, SDK retries 0, so the SDK's
// production base URL is used and no shell variable can redirect the call.
func newLiveClient(key string, httpClient *http.Client) anthropic.Client {
	return anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithAPIKey(key),
		option.WithMaxRetries(0),
		option.WithHTTPClient(httpClient),
	)
}

// spikeText returns the first text block. Thinking blocks may come first
// (Opus 5.5 always thinks), so the block is found by type, not by index.
func spikeText(msg *anthropic.Message) (string, bool) {
	for _, block := range msg.Content {
		if block.Type == "text" {
			return block.AsText().Text, true
		}
	}
	return "", false
}

// onlyHostTransport fails the test for any request that is not addressed to
// the fake server, so a wrong base URL can never reach the real API.
type onlyHostTransport struct {
	t    *testing.T
	host string
	next http.RoundTripper
}

func (o onlyHostTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Host != o.host {
		o.t.Errorf("request to %q, want only the fake server %q", r.URL.Host, o.host)
		return nil, fmt.Errorf("spike: blocked request to %s", r.URL.Host)
	}
	return o.next.RoundTrip(r)
}

// recorded is one request as the fake server saw it.
type recorded struct {
	method, path, apiKey, authorization string
	body                                map[string]any
}

// fakeClaude is an httptest server that records every request and answers
// with a canned Message.
type fakeClaude struct {
	mu   sync.Mutex
	reqs []recorded
}

const cannedMessage = `{
  "id": "msg_spike",
  "type": "message",
  "role": "assistant",
  "model": "spike-model",
  "content": [
    {"type": "thinking", "thinking": "", "signature": "spike-signature"},
    {"type": "text", "text": "{\"sentiment\":\"positive\",\"summary\":\"Thai stocks rose, led by banks.\"}"}
  ],
  "stop_reason": "end_turn",
  "stop_sequence": null,
  "usage": {"input_tokens": 42, "output_tokens": 17}
}`

func (f *fakeClaude) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, err := io.ReadAll(r.Body)
	rec := recorded{
		method:        r.Method,
		path:          r.URL.Path,
		apiKey:        r.Header.Get("X-Api-Key"),
		authorization: r.Header.Get("Authorization"),
	}
	if err == nil {
		err = json.Unmarshal(raw, &rec.body)
	}
	f.mu.Lock()
	f.reqs = append(f.reqs, rec)
	f.mu.Unlock()
	if err != nil {
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"bad body"}}`, http.StatusBadRequest)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_, _ = io.WriteString(w, cannedMessage)
}

func (f *fakeClaude) requests() []recorded {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]recorded(nil), f.reqs...)
}

// newFakeClient starts the fake server and returns a client that can only
// talk to it. Environment isolation is proven separately by
// TestSpikeClientIgnoresEnv: here the explicit options would win anyway.
func newFakeClient(t *testing.T) (anthropic.Client, *fakeClaude) {
	t.Helper()
	fake := &fakeClaude{}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatalf("parse fake URL: %v", err)
	}
	httpClient := &http.Client{
		Timeout:   5 * time.Second,
		Transport: onlyHostTransport{t: t, host: u.Host, next: srv.Client().Transport},
	}
	client := anthropic.NewClient(
		option.WithoutEnvironmentDefaults(),
		option.WithBaseURL(srv.URL),
		option.WithAPIKey(fakeCredential),
		option.WithMaxRetries(0),
		option.WithHTTPClient(httpClient),
	)
	return client, fake
}

// roundTrip turns a Go value into its JSON-decoded form ([]string → []any).
func roundTrip(t *testing.T, v any) any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var out any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	return out
}

// TestSpikePathARequestShape pins where Path A puts the schema on the wire
// and that the SDK decodes the response we will rely on.
func TestSpikePathARequestShape(t *testing.T) {
	client, fake := newFakeClient(t)

	msg, err := client.Messages.New(t.Context(), spikeParams("spike-model", anthropic.OutputConfigEffortMedium, 256))
	if err != nil {
		t.Fatalf("Messages.New: %v", err)
	}

	reqs := fake.requests()
	if len(reqs) != 1 {
		t.Fatalf("fake server got %d requests, want exactly 1", len(reqs))
	}
	req := reqs[0]
	if req.method != http.MethodPost || req.path != "/v1/messages" {
		t.Errorf("request = %s %s, want POST /v1/messages", req.method, req.path)
	}
	// SDK v2.18.0: WithAPIKey sends the key as "Authorization: Bearer <key>"
	// (option/requestoption.go WithAPIKey), not as x-api-key.
	if want := "Bearer " + fakeCredential; req.authorization != want {
		t.Errorf("Authorization = %q, want %q", req.authorization, want)
	}
	if req.apiKey != "" {
		t.Errorf("x-api-key = %q, want none", req.apiKey)
	}

	body := req.body
	if got := body["model"]; got != "spike-model" {
		t.Errorf("model = %v, want spike-model", got)
	}
	if got := body["max_tokens"]; got != float64(256) {
		t.Errorf("max_tokens = %v, want 256", got)
	}
	for _, key := range []string{"tools", "tool_choice"} {
		if _, ok := body[key]; ok {
			t.Errorf("body has %q; Path A must not send tools", key)
		}
	}
	want := map[string]any{
		"effort": "medium",
		"format": map[string]any{
			"type":   "json_schema",
			"schema": roundTrip(t, spikeSchema()),
		},
	}
	if diff := cmp.Diff(want, body["output_config"]); diff != "" {
		t.Errorf("output_config mismatch (-want +got):\n%s", diff)
	}

	if msg.StopReason != anthropic.StopReasonEndTurn {
		t.Errorf("StopReason = %q, want end_turn", msg.StopReason)
	}
	if msg.Usage.InputTokens != 42 || msg.Usage.OutputTokens != 17 {
		t.Errorf("Usage = %d/%d, want 42/17", msg.Usage.InputTokens, msg.Usage.OutputTokens)
	}
	text, ok := spikeText(msg)
	if !ok {
		t.Fatal("no text block in response")
	}
	got, err := parseSpikeResult(text)
	if err != nil {
		t.Fatalf("structured output: %v (%q)", err, text)
	}
	wantResult := spikeResult{Sentiment: "positive", Summary: "Thai stocks rose, led by banks."}
	if diff := cmp.Diff(wantResult, got); diff != "" {
		t.Errorf("parsed result mismatch (-want +got):\n%s", diff)
	}
}

// TestSpikeZeroOutputConfigOmitted shows that a request without structured
// output carries no output_config key at all (omitzero).
func TestSpikeZeroOutputConfigOmitted(t *testing.T) {
	client, fake := newFakeClient(t)

	params := spikeParams("spike-model", "", 64)
	params.OutputConfig = anthropic.OutputConfigParam{}
	if _, err := client.Messages.New(t.Context(), params); err != nil {
		t.Fatalf("Messages.New: %v", err)
	}

	reqs := fake.requests()
	if len(reqs) != 1 {
		t.Fatalf("fake server got %d requests, want exactly 1", len(reqs))
	}
	if v, ok := reqs[0].body["output_config"]; ok {
		t.Errorf("output_config = %v, want the key omitted", v)
	}
}

// blockAllTransport records every request and sends none: nothing leaves the
// process.
type blockAllTransport struct {
	mu   sync.Mutex
	seen []*http.Request
}

func (b *blockAllTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b.mu.Lock()
	b.seen = append(b.seen, r)
	b.mu.Unlock()
	return nil, fmt.Errorf("spike: blocked request to %s", r.URL.Host)
}

// TestSpikeClientIgnoresEnv builds the client exactly like TestSpikeLive,
// with leak markers in the shell variables the SDK would normally read, and
// proves offline that WithoutEnvironmentDefaults ignores them: the request
// targets the production URL (blocked before any dial) and carries no env
// header. Mutation check: drop WithoutEnvironmentDefaults from newLiveClient
// and the URL and header assertions fail.
func TestSpikeClientIgnoresEnv(t *testing.T) {
	t.Setenv("ANTHROPIC_BASE_URL", "http://env-leak.invalid")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "env-leak-token")
	t.Setenv("ANTHROPIC_CUSTOM_HEADERS", "X-Env-Leak: 1")

	block := &blockAllTransport{}
	client := newLiveClient(fakeCredential, &http.Client{Timeout: 5 * time.Second, Transport: block})
	if _, err := client.Messages.New(t.Context(), spikeParams("spike-model", anthropic.OutputConfigEffortMedium, 64)); err == nil {
		t.Fatal("Messages.New succeeded, want the blocked-transport error")
	}

	block.mu.Lock()
	defer block.mu.Unlock()
	if len(block.seen) != 1 {
		t.Fatalf("transport saw %d requests, want exactly 1 (retries 0)", len(block.seen))
	}
	req := block.seen[0]
	if req.URL.Scheme != "https" || req.URL.Host != "api.anthropic.com" || req.URL.Path != "/v1/messages" {
		t.Errorf("request URL = %s, want https://api.anthropic.com/v1/messages", req.URL)
	}
	if want := "Bearer " + fakeCredential; req.Header.Get("Authorization") != want {
		t.Errorf("Authorization = %q, want %q", req.Header.Get("Authorization"), want)
	}
	if v := req.Header.Get("X-Env-Leak"); v != "" {
		t.Errorf("X-Env-Leak = %q: ANTHROPIC_CUSTOM_HEADERS leaked in", v)
	}
}

// TestSpikeLive makes ONE real, billed call. Owner only (D-080); skipped
// unless both ANTHROPIC_API_KEY and SPIKE_MODEL are set. There is no default
// model (D-040).
func TestSpikeLive(t *testing.T) {
	key, model := strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")), strings.TrimSpace(os.Getenv("SPIKE_MODEL"))
	if key == "" || model == "" {
		t.Skip("live spike skipped: set both ANTHROPIC_API_KEY and SPIKE_MODEL to make one real, billed call (owner only, D-080)")
	}

	// WithoutEnvironmentDefaults: a shell ANTHROPIC_BASE_URL, auth token or
	// profile cannot redirect or re-authenticate the call; the SDK uses its
	// production base URL and only the key given here.
	client := newLiveClient(key, &http.Client{Timeout: 60 * time.Second})
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()

	msg, err := client.Messages.New(ctx, spikeParams(model, anthropic.OutputConfigEffortLow, 1024))
	if err != nil {
		t.Fatalf("live call failed: %v", err)
	}
	t.Logf("model=%s stop_reason=%s input_tokens=%d output_tokens=%d",
		msg.Model, msg.StopReason, msg.Usage.InputTokens, msg.Usage.OutputTokens)
	switch msg.StopReason {
	case anthropic.StopReasonEndTurn:
	case anthropic.StopReasonMaxTokens:
		t.Fatalf("stop_reason max_tokens: the 1024-token cap was hit (thinking counts against it); this is not a Path A rejection (D-055)")
	default:
		t.Fatalf("stop_reason %q, want end_turn: output may not match the schema (D-055)", msg.StopReason)
	}
	text, ok := spikeText(msg)
	if !ok {
		t.Fatal("no text block in response")
	}
	got, err := parseSpikeResult(text)
	if err != nil {
		t.Fatalf("structured output: %v (%q)", err, text)
	}
	t.Logf("parsed structured result: %+v", got)
}
