package pipeline

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type fakePurger struct {
	counts domain.PurgeCounts
	err    error
	gotCtx context.Context // the ctx the handler passed
}

func (f *fakePurger) Purge(ctx context.Context) (domain.PurgeCounts, error) {
	f.gotCtx = ctx
	return f.counts, f.err
}

func logLines(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var lines []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if l == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(l), &m); err != nil {
			t.Fatalf("log line is not JSON: %s", l)
		}
		lines = append(lines, m)
	}
	return lines
}

// handlerCtx is what the lane passes: a logger in the ctx and a deadline.
func handlerCtx(t *testing.T, buf *bytes.Buffer) context.Context {
	t.Helper()
	ctx, cancel := context.WithTimeout(logx.NewContext(context.Background(), logx.New(buf, slog.LevelDebug)), time.Minute)
	t.Cleanup(cancel)
	return ctx
}

func TestHousekeepingHandleRetriesOnError(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	wantErr := errors.New("service: housekeeping: purge news: boom")
	fp := &fakePurger{err: wantErr}

	got := NewHousekeeping(fp).Handle(handlerCtx(t, &buf), jobs.Job{ID: 1, Kind: jobs.KindHousekeeping})

	if !reflect.DeepEqual(got, jobs.Retry(wantErr)) {
		t.Errorf("result = %+v, want jobs.Retry(err) with the same error", got)
	}
	for _, l := range logLines(t, &buf) {
		if l["msg"] == "housekeeping purged" {
			t.Errorf("unexpected success line on error: %v", l)
		}
	}
}

func TestHousekeepingHandleLogsCountsAndSucceeds(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	fp := &fakePurger{counts: domain.PurgeCounts{Themes: 2, News: 30, Jobs: 14}}
	ctx := handlerCtx(t, &buf)

	got := NewHousekeeping(fp).Handle(ctx, jobs.Job{ID: 1, Kind: jobs.KindHousekeeping})

	if !reflect.DeepEqual(got, jobs.Done("purged")) {
		t.Errorf("result = %+v, want jobs.Done(\"purged\")", got)
	}
	if fp.gotCtx != ctx {
		t.Error("Purge did not receive the handler's ctx (deadline and logger must propagate)")
	}
	lines := logLines(t, &buf)
	if len(lines) != 1 {
		t.Fatalf("log lines = %d, want 1: %v", len(lines), lines)
	}
	l := lines[0]
	if l["level"] != "INFO" || l["msg"] != "housekeeping purged" {
		t.Errorf("line = %v, want INFO housekeeping purged", l)
	}
	// slog writes int64 as a JSON number; encoding/json decodes it as float64.
	for k, want := range map[string]float64{logx.KeyPurgedThemes: 2, logx.KeyPurgedNews: 30, logx.KeyPurgedJobs: 14} {
		if l[k] != want {
			t.Errorf("%s = %v, want %v", k, l[k], want)
		}
	}
}
