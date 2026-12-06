package jobs

import (
	"bytes"
	"context"
	"log/slog"
	"strings"
	"testing"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

func TestRegistry(t *testing.T) {
	t.Parallel()
	t.Run("register rejects", func(t *testing.T) {
		t.Parallel()
		tests := []struct {
			name string
			kind Kind
			h    Handler
		}{
			{"unknown kind", "no_such_kind", done("ok")},
			{"empty kind", "", done("ok")},
			{"nil handler", KindIngestNews, nil},
			{"duplicate", KindDailyBrief, done("again")},
		}
		g := NewRegistry()
		if err := g.Register(KindDailyBrief, done("first")); err != nil {
			t.Fatal(err)
		}
		for _, tc := range tests {
			if err := g.Register(tc.kind, tc.h); err == nil || !strings.HasPrefix(err.Error(), "jobs: register ") {
				t.Errorf("%s: Register() = %v, want a jobs: register error", tc.name, err)
			}
		}
		// The duplicate did not replace the first handler.
		if res := g.Handle(context.Background(), Job{Kind: KindDailyBrief}); !res.isDone() || res.outcome != "first" {
			t.Errorf("Handle(daily_brief) = %+v, want Done(first)", res)
		}
	})
	t.Run("register accepts the dev-only noop kind", func(t *testing.T) {
		t.Parallel()
		if err := NewRegistry().Register(KindNoop, done("noop")); err != nil {
			t.Errorf("Register(noop) = %v, want nil", err)
		}
	})
	t.Run("handle calls the kind's handler", func(t *testing.T) {
		t.Parallel()
		g := NewRegistry()
		for _, k := range []Kind{KindIngestNews, KindAnalyzeArticle} {
			if err := g.Register(k, done(string(k))); err != nil {
				t.Fatal(err)
			}
		}
		for _, k := range []Kind{KindIngestNews, KindAnalyzeArticle} {
			if res := g.Handle(context.Background(), Job{Kind: k}); !res.isDone() || res.outcome != string(k) {
				t.Errorf("Handle(%s) = %+v, want Done(%s)", k, res, k)
			}
		}
	})
	t.Run("unregistered kind is permanent, one ERROR line through Finish", func(t *testing.T) {
		t.Parallel()
		g := NewRegistry()
		job := testJob(0, 3, 0)
		job.Kind, job.Lane = KindIngestNews, LaneDefault
		res := g.Handle(context.Background(), job)
		const want = `jobs: no handler registered for kind "ingest_news"`
		if res.kind != resultPermanent || res.err == nil || res.err.Error() != want {
			t.Fatalf("Handle() = %+v, want Permanent(%s)", res, want)
		}
		fs := &fakeStore{}
		var buf bytes.Buffer
		ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
		if _, err := newTestQueue(fs).Finish(ctx, job, res); err != nil {
			t.Fatal(err)
		}
		if len(fs.updates) != 1 || fs.updates[0].Status != "dead" || fs.updates[0].Outcome != "failed" || fs.updates[0].LastError != want {
			t.Errorf("updates = %+v, want one dead/failed with the error", fs.updates)
		}
		lines := logLines(t, &buf)
		if len(lines) != 1 || lines[0]["level"] != "ERROR" || lines[0]["msg"] != "job dead" || lines[0][logx.KeyErr] != want {
			t.Errorf("lines = %v, want exactly one ERROR job dead", lines)
		}
	})
}
