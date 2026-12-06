package logx

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func decodeLines(t *testing.T, out string) []map[string]any {
	t.Helper()
	var entries []map[string]any
	for _, line := range strings.Split(strings.TrimRight(out, "\n"), "\n") {
		if line == "" {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		entries = append(entries, e)
	}
	return entries
}

func TestNewWritesJSONWithUTCTime(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	New(&buf, slog.LevelInfo).Info("hello", "k", "v")

	entries := decodeLines(t, buf.String())
	if len(entries) != 1 {
		t.Fatalf("got %d lines, want 1", len(entries))
	}
	e := entries[0]
	if e["level"] != "INFO" || e["msg"] != "hello" || e["k"] != "v" {
		t.Errorf("unexpected line: %v", e)
	}
	ts, ok := e["time"].(string)
	if !ok {
		t.Fatalf("time missing: %v", e)
	}
	parsed, err := time.Parse(time.RFC3339Nano, ts)
	if err != nil {
		t.Fatalf("time %q: %v", ts, err)
	}
	if !strings.HasSuffix(ts, "Z") || parsed.Location() != time.UTC {
		t.Errorf("time = %q, want UTC with Z suffix", ts)
	}
}

func TestNewRespectsLevel(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		level slog.Level
		want  int
	}{
		{"info drops debug", slog.LevelInfo, 0},
		{"debug keeps debug", slog.LevelDebug, 1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			New(&buf, tc.level).Debug("internals")
			if got := len(decodeLines(t, buf.String())); got != tc.want {
				t.Errorf("got %d lines, want %d", got, tc.want)
			}
		})
	}
}

func TestContextHelpers(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	ctx := NewContext(context.Background(), New(&buf, slog.LevelInfo))
	ctx = With(ctx, KeyRequestID, "req-1")
	ctx = With(ctx, KeyNewsID, "news-001")
	From(ctx).Info("step")

	entries := decodeLines(t, buf.String())
	if len(entries) != 1 {
		t.Fatalf("got %d lines, want 1", len(entries))
	}
	if entries[0][KeyRequestID] != "req-1" || entries[0][KeyNewsID] != "news-001" {
		t.Errorf("attrs not carried: %v", entries[0])
	}
}

func TestFromWithoutLoggerFallsBack(t *testing.T) {
	t.Parallel()
	if From(context.Background()) == nil {
		t.Fatal("From(ctx without logger) = nil")
	}
	if From(With(context.Background(), KeyRequestID, "x")) == nil {
		t.Fatal("With on an empty ctx produced a nil logger")
	}
}

func TestStandardKeys(t *testing.T) {
	t.Parallel()
	got := []string{
		KeyRequestID, KeyJobID, KeyJobKind, KeyLane, KeyAttempt, KeyOutcome,
		KeySchedule, KeyNewsID, KeySource, KeyMethod, KeyPath, KeyStatus,
		KeyDurationMS, KeyErr, KeyModel, KeyInputTokens, KeyOutputTokens, KeyCostUSD,
		KeyStack, KeyPort, KeyLogLevel, KeyAddr,
	}
	want := []string{
		"request_id", "job_id", "job_kind", "lane", "attempt", "outcome",
		"schedule", "news_id", "source", "method", "path", "status",
		"duration_ms", "err", "model", "input_tokens", "output_tokens", "cost_usd",
		"stack", "port", "log_level", "addr",
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("standard keys mismatch (-want +got):\n%s", diff)
	}
}

func TestRequestID(t *testing.T) {
	t.Parallel()
	if got := RequestID(context.Background()); got != "" {
		t.Errorf("RequestID(empty ctx) = %q, want \"\"", got)
	}
	if got := RequestID(WithRequestID(context.Background(), "req-1")); got != "req-1" {
		t.Errorf("RequestID() = %q, want req-1", got)
	}
}
