package jobs

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// fakeStore records FinishJob calls. InsertJob is never reached by unit tests:
// store.Tx is sealed, so Enqueue is proven in queue_integration_test.go.
type fakeStore struct {
	updates    []store.JobUpdate
	finishErr  error
	requeues   []requeue
	requeueErr error
}

type requeue struct {
	id  int64
	now time.Time
}

func (f *fakeStore) RequeueInterruptedJob(_ context.Context, id int64, now time.Time) error {
	f.requeues = append(f.requeues, requeue{id, now})
	return f.requeueErr
}

func (f *fakeStore) InsertJob(context.Context, store.Tx, store.NewJob) (int64, bool, error) {
	return 0, false, errors.New("fakeStore: InsertJob not supported")
}

func (f *fakeStore) FinishJob(_ context.Context, u store.JobUpdate) error {
	f.updates = append(f.updates, u)
	return f.finishErr
}

func newTestQueue(s Store) *Queue {
	q, err := NewQueue(s, clock.Fixed{T: testNow}, 50)
	if err != nil {
		panic(err) // the arguments are constants
	}
	q.randN = highestDraw
	return q
}

type objPayload struct {
	V any `json:"v,omitempty"`
}

func TestPrepareRejects(t *testing.T) {
	t.Parallel()
	valid := AnalyzeArticle("n1", "3", testRunAt)
	tests := []struct {
		name   string
		mutate func(*Spec)
	}{
		{"unknown kind", func(s *Spec) { s.Kind = "no_such_kind" }},
		{"dev-only noop kind", func(s *Spec) {
			s.Kind, s.Key, s.Payload, s.MaxAttempts = KindNoop, "walkthrough:done", NoopPayload{V: 1, Mode: NoopModeDone}, 3
		}},
		{"empty key", func(s *Spec) { s.Key = "" }},
		{"max attempts 0", func(s *Spec) { s.MaxAttempts = 0 }},
		{"payload is an array", func(s *Spec) { s.Payload = []int{} }},
		{"payload is a string", func(s *Spec) { s.Payload = "x" }},
		{"payload is nil", func(s *Spec) { s.Payload = nil }},
		{"payload without v", func(s *Spec) { s.Payload = map[string]any{"news_id": "n1"} }},
		{"v is 0", func(s *Spec) { s.Payload = map[string]any{"v": 0} }},
		{"v is a string", func(s *Spec) { s.Payload = objPayload{V: "1"} }},
		{"v is fractional", func(s *Spec) { s.Payload = objPayload{V: 1.5} }},
		{"payload cannot be marshalled", func(s *Spec) { s.Payload = map[string]any{"v": 1, "c": make(chan int)} }},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			spec := valid
			tc.mutate(&spec)
			if _, _, err := newTestQueue(&fakeStore{}).prepare(context.Background(), spec); err == nil {
				t.Error("prepare() error = nil, want an error")
			}
		})
	}
}

func TestPrepareBuildsTheRow(t *testing.T) {
	t.Parallel()
	pub := time.Date(2026, 6, 21, 23, 0, 0, 0, time.UTC)
	slot := time.Date(2026, 6, 22, 7, 0, 0, 0, clock.Bangkok)
	tests := []struct {
		name     string
		ctx      context.Context
		spec     Spec
		want     store.NewJob
		wantLane Lane
	}{
		{
			name: "analysis: run now, sort by published_at, request id from ctx",
			ctx:  logx.WithRequestID(context.Background(), "req-1"),
			spec: AnalyzeArticle("n1", "3", pub),
			want: store.NewJob{
				Kind: "analyze_article", Lane: "analysis", IdempotencyKey: "news:n1:prompt:3",
				Payload: []byte(`{"v":1,"news_id":"n1"}`), MaxAttempts: 5,
				RunAt: testNow, SortAt: pub, Now: testNow, RequestID: "req-1",
			},
			wantLane: LaneAnalysis,
		},
		{
			name: "scheduled: sort_at defaults to run_at, no request id",
			ctx:  context.Background(),
			spec: DailyBrief(slot),
			want: store.NewJob{
				Kind: "daily_brief", Lane: "default", IdempotencyKey: "date:2026-06-22",
				Payload: []byte(`{"v":1,"slot":"2026-06-22T00:00:00Z"}`), MaxAttempts: 5,
				RunAt: slot.UTC(), SortAt: slot.UTC(), Now: testNow,
			},
			wantLane: LaneDefault,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, lane, err := newTestQueue(&fakeStore{}).prepare(tc.ctx, tc.spec)
			if err != nil {
				t.Fatalf("prepare() error = %v", err)
			}
			if lane != tc.wantLane {
				t.Errorf("lane = %q, want %q", lane, tc.wantLane)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("prepare() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPrepareKeepsExplicitSortAt(t *testing.T) {
	t.Parallel()
	runAt := testNow.Add(time.Hour)
	sortAt := testNow.Add(-time.Hour)
	spec := Spec{Kind: KindIngestNews, Key: "k", Payload: map[string]any{"v": 1}, RunAt: runAt, SortAt: sortAt, MaxAttempts: 1}
	got, _, err := newTestQueue(&fakeStore{}).prepare(context.Background(), spec)
	if err != nil {
		t.Fatal(err)
	}
	if !got.RunAt.Equal(runAt) || !got.SortAt.Equal(sortAt) {
		t.Errorf("RunAt/SortAt = %v/%v, want %v/%v", got.RunAt, got.SortAt, runAt, sortAt)
	}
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

func TestFinish(t *testing.T) {
	t.Parallel()
	until := testNow.Add(time.Hour)
	tests := []struct {
		name      string
		job       Job
		result    Result
		want      store.JobUpdate
		wantLevel string
		wantMsg   string
		wantAttrs map[string]any
	}{
		{
			name: "permanent → dead, ERROR line", job: testJob(0, 5, 0), result: Permanent(errBoom),
			want:      store.JobUpdate{ID: 7, Status: "dead", Attempts: 1, RunAt: testRunAt, Payload: []byte(`{"v":1,"news_id":"n1"}`), Outcome: "failed", LastError: "boom", FinishedAt: testNow, Now: testNow},
			wantLevel: "ERROR", wantMsg: "job dead", wantAttrs: map[string]any{"outcome": "failed", "err": "boom"},
		},
		{
			name: "retry(nil) exhausted → dead, ERROR line with the stored err", job: testJob(4, 5, 0), result: Retry(nil),
			want:      store.JobUpdate{ID: 7, Status: "dead", Attempts: 5, RunAt: testRunAt, Payload: []byte(`{"v":1,"news_id":"n1"}`), Outcome: "failed", LastError: "unspecified error", FinishedAt: testNow, Now: testNow},
			wantLevel: "ERROR", wantMsg: "job dead", wantAttrs: map[string]any{"outcome": "failed", "err": "unspecified error"},
		},
		{
			name: "deferral limit → dead, ERROR line without err", job: testJob(0, 5, 49), result: Defer(until, "deferred_overloaded"),
			want:      store.JobUpdate{ID: 7, Status: "dead", Deferrals: 50, RunAt: testRunAt, Payload: []byte(`{"v":1,"news_id":"n1"}`), Outcome: "deferral_limit", FinishedAt: testNow, Now: testNow},
			wantLevel: "ERROR", wantMsg: "job dead", wantAttrs: map[string]any{"outcome": "deferral_limit"},
		},
		{
			name: "retry → queued, WARN line", job: testJob(0, 5, 0), result: Retry(errBoom),
			want:      store.JobUpdate{ID: 7, Status: "queued", Attempts: 1, RunAt: testNow.Add(30*time.Second - time.Nanosecond), Payload: []byte(`{"v":1,"news_id":"n1"}`), LastError: "boom", Now: testNow},
			wantLevel: "WARN", wantMsg: "job retry scheduled", wantAttrs: map[string]any{"err": "boom"},
		},
		{
			name: "defer → queued, WARN line", job: testJob(1, 5, 0), result: Defer(until, "deferred_overloaded"),
			want:      store.JobUpdate{ID: 7, Status: "queued", Attempts: 1, Deferrals: 1, RunAt: until, Payload: []byte(`{"v":1,"news_id":"n1"}`), Outcome: "deferred_overloaded", Now: testNow},
			wantLevel: "WARN", wantMsg: "job deferred", wantAttrs: map[string]any{"outcome": "deferred_overloaded"},
		},
		{
			name: "done → succeeded, no line", job: testJob(0, 5, 0), result: Done("analysed"),
			want: store.JobUpdate{ID: 7, Status: "succeeded", RunAt: testRunAt, Payload: []byte(`{"v":1,"news_id":"n1"}`), Outcome: "analysed", FinishedAt: testNow, Now: testNow},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := &fakeStore{}
			var buf bytes.Buffer
			ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
			if _, err := newTestQueue(fs).Finish(ctx, tc.job, tc.result); err != nil {
				t.Fatalf("Finish() error = %v", err)
			}
			if len(fs.updates) != 1 {
				t.Fatalf("FinishJob called %d times, want 1", len(fs.updates))
			}
			if diff := cmp.Diff(tc.want, fs.updates[0]); diff != "" {
				t.Errorf("JobUpdate mismatch (-want +got):\n%s", diff)
			}
			lines := logLines(t, &buf)
			if tc.wantMsg == "" {
				if len(lines) != 0 {
					t.Errorf("log lines = %v, want none", lines)
				}
				return
			}
			if len(lines) != 1 {
				t.Fatalf("log lines = %v, want 1", lines)
			}
			l := lines[0]
			if l["level"] != tc.wantLevel || l["msg"] != tc.wantMsg {
				t.Errorf("line = %v, want %s %q", l, tc.wantLevel, tc.wantMsg)
			}
			for _, k := range []string{logx.KeyOutcome, logx.KeyErr} {
				want, ok := tc.wantAttrs[k]
				if got, has := l[k]; has != ok || got != want {
					t.Errorf("%s = %v (present %v), want %v (present %v)", k, got, has, want, ok)
				}
			}
		})
	}
}

func TestFinishStoreError(t *testing.T) {
	t.Parallel()
	fs := &fakeStore{finishErr: errBoom}
	_, err := newTestQueue(fs).Finish(context.Background(), testJob(0, 5, 0), Done("analysed"))
	if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), "jobs: finish job 7: ") {
		t.Errorf("Finish() error = %v, want the store error wrapped", err)
	}
}

func TestFinishBadPatchIsPermanent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		patch   map[string]any
	}{
		{"payload is not an object", `[]`, map[string]any{"k": 1}},
		{"patch value cannot be marshalled", `{"v":1,"news_id":"n1"}`, map[string]any{"k": make(chan int)}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fs := &fakeStore{}
			var buf bytes.Buffer
			ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
			j := testJob(0, 5, 0)
			j.Payload = json.RawMessage(tc.payload)
			tr, err := newTestQueue(fs).Finish(ctx, j, RetryWith(errBoom, tc.patch))
			if err != nil {
				t.Fatalf("Finish() error = %v, want nil", err)
			}
			if len(fs.updates) != 1 {
				t.Fatalf("FinishJob called %d times, want 1", len(fs.updates))
			}
			u := fs.updates[0]
			if u.Status != "dead" || u.Outcome != OutcomeFailed || !strings.Contains(u.LastError, "retry patch") ||
				string(u.Payload) != tc.payload || u.FinishedAt.IsZero() {
				t.Errorf("JobUpdate = %+v, want dead/failed with the patch error and the payload unchanged", u)
			}
			if tr.Status != StatusDead {
				t.Errorf("transition status = %s, want dead", tr.Status)
			}
			lines := logLines(t, &buf)
			if len(lines) != 1 || lines[0]["msg"] != "job dead" || lines[0]["level"] != "ERROR" {
				t.Errorf("log lines = %v, want one ERROR job dead", lines)
			}
		})
	}
}

func TestJobFromRow(t *testing.T) {
	t.Parallel()
	reqID := "req-1"
	row := store.Job{
		ID: 3, Kind: "analyze_article", Lane: "analysis", IdempotencyKey: "news:n1:prompt:3",
		Payload: []byte(`{"v": 1, "news_id": "n1"}`), Attempts: 1, MaxAttempts: 5, Deferrals: 2, RunAt: testRunAt,
	}
	t.Run("unknown kind", func(t *testing.T) {
		t.Parallel()
		r := row
		r.Kind = "no_such_kind"
		if _, err := JobFromRow(r); err == nil {
			t.Error("JobFromRow() error = nil, want an error")
		}
	})
	t.Run("unknown lane", func(t *testing.T) {
		t.Parallel()
		r := row
		r.Lane = "x"
		if _, err := JobFromRow(r); err == nil {
			t.Error("JobFromRow() error = nil, want an error")
		}
	})
	t.Run("lane does not match kind", func(t *testing.T) {
		t.Parallel()
		r := row
		r.Lane = "default"
		if _, err := JobFromRow(r); err == nil {
			t.Error("JobFromRow() error = nil, want an error")
		}
	})
	t.Run("NULL request id", func(t *testing.T) {
		t.Parallel()
		got, err := JobFromRow(row)
		if err != nil {
			t.Fatal(err)
		}
		want := Job{ID: 3, Kind: KindAnalyzeArticle, Lane: LaneAnalysis, Key: "news:n1:prompt:3", Payload: json.RawMessage(`{"v": 1, "news_id": "n1"}`), Attempts: 1, MaxAttempts: 5, Deferrals: 2, RunAt: testRunAt}
		if diff := cmp.Diff(want, got); diff != "" {
			t.Errorf("JobFromRow() mismatch (-want +got):\n%s", diff)
		}
	})
	t.Run("request id", func(t *testing.T) {
		t.Parallel()
		r := row
		r.RequestID = &reqID
		got, err := JobFromRow(r)
		if err != nil || got.RequestID != "req-1" {
			t.Errorf("JobFromRow() = %+v, %v, want request id req-1", got, err)
		}
	})
}

func TestNotifyAndNotifiedLanes(t *testing.T) {
	t.Parallel()
	q := newTestQueue(&fakeStore{})
	if q.Notified("x") != nil {
		t.Error("Notified(unknown lane) != nil")
	}
	q.Notify("x") // no-op, no panic
	analysis, def := q.Notified(LaneAnalysis), q.Notified(LaneDefault)
	q.Notify(LaneAnalysis)
	if !isClosed(analysis) || isClosed(def) {
		t.Errorf("after Notify(analysis): analysis closed %v, default closed %v; want true, false", isClosed(analysis), isClosed(def))
	}
}

func TestLogContext(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		requestID string
	}{
		{"without request id", ""},
		{"with request id", "req-1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var buf bytes.Buffer
			ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelInfo))
			j := testJob(2, 5, 0)
			j.RequestID = tc.requestID
			logx.From(logContext(ctx, j)).Info("x")
			l := logLines(t, &buf)[0]
			if l[logx.KeyJobID] != float64(7) || l[logx.KeyJobKind] != "analyze_article" || l[logx.KeyLane] != "analysis" || l[logx.KeyAttempt] != float64(3) {
				t.Errorf("job attributes = %v", l)
			}
			got, has := l[logx.KeyRequestID]
			if (tc.requestID != "") != has || (has && got != tc.requestID) {
				t.Errorf("request_id = %v (present %v), want %q", got, has, tc.requestID)
			}
		})
	}
}

func TestNewQueueRejects(t *testing.T) {
	t.Parallel()
	c := clock.Fixed{T: testNow}
	tests := []struct {
		name         string
		store        Store
		maxDeferrals int
	}{
		{"nil store", nil, 50},
		{"max deferrals 0", &fakeStore{}, 0},
		{"max deferrals -1", &fakeStore{}, -1},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if q, err := NewQueue(tc.store, c, tc.maxDeferrals); err == nil || q != nil || !strings.HasPrefix(err.Error(), "jobs: new queue: ") {
				t.Errorf("NewQueue() = (%v, %v), want a jobs: new queue error", q, err)
			}
		})
	}
	if _, err := NewQueue(&fakeStore{}, c, 1); err != nil {
		t.Errorf("NewQueue(max deferrals 1) = %v", err)
	}
}

// fakeRecoveryStore returns rows (or err) and records the now it was given.
type fakeRecoveryStore struct {
	rows []store.Job
	err  error
	now  []time.Time
}

func (f *fakeRecoveryStore) RecoverRunningJobs(_ context.Context, now time.Time) ([]store.Job, error) {
	f.now = append(f.now, now)
	return f.rows, f.err
}

func TestQueueRecover(t *testing.T) {
	t.Parallel()
	const recoveryErr = "jobs: the process stopped while this job was running (boot recovery)"
	strp := func(s string) *string { return &s }
	t.Run("logs each row", func(t *testing.T) {
		t.Parallel()
		rs := &fakeRecoveryStore{rows: []store.Job{
			{ID: 3, Kind: "analyze_article", Lane: "analysis", Status: "queued", Attempts: 1, MaxAttempts: 5, RequestID: strp("req-9"), LastError: strp(recoveryErr)},
			{ID: 4, Kind: "ingest_news", Lane: "default", Status: "dead", Attempts: 3, MaxAttempts: 3, Outcome: strp("failed"), LastError: strp(recoveryErr)},
		}}
		var buf bytes.Buffer
		ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
		n, err := newTestQueue(&fakeStore{}).Recover(ctx, rs)
		if err != nil || n != 2 {
			t.Fatalf("Recover() = (%d, %v), want (2, nil)", n, err)
		}
		if len(rs.now) != 1 || !rs.now[0].Equal(testNow) {
			t.Errorf("now passed = %v, want [%v] (the queue clock)", rs.now, testNow)
		}
		lines := logLines(t, &buf)
		if len(lines) != 2 {
			t.Fatalf("log lines = %v, want 2", lines)
		}
		want := []map[string]any{
			{"level": "WARN", "msg": "job recovered", "job_id": float64(3), "job_kind": "analyze_article", "lane": "analysis", "attempt": float64(1), "request_id": "req-9"},
			{"level": "ERROR", "msg": "job dead", "job_id": float64(4), "job_kind": "ingest_news", "lane": "default", "attempt": float64(3), "outcome": "failed", "err": recoveryErr},
		}
		for i := range want {
			delete(lines[i], "time")
			if diff := cmp.Diff(want[i], lines[i]); diff != "" {
				t.Errorf("line %d mismatch (-want +got):\n%s", i, diff)
			}
		}
	})
	t.Run("store error fails the boot, no log", func(t *testing.T) {
		t.Parallel()
		var buf bytes.Buffer
		ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
		n, err := newTestQueue(&fakeStore{}).Recover(ctx, &fakeRecoveryStore{err: errBoom})
		if n != 0 || !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), "jobs: boot recovery: ") {
			t.Errorf("Recover() = (%d, %v), want (0, jobs: boot recovery wrapping boom)", n, err)
		}
		if buf.Len() != 0 {
			t.Errorf("logged %q, want nothing (main logs the returned error)", buf.String())
		}
	})
}

func TestQueueInterrupt(t *testing.T) {
	t.Parallel()
	t.Run("re-queues and logs", func(t *testing.T) {
		t.Parallel()
		fs := &fakeStore{}
		var buf bytes.Buffer
		job := testJob(1, 5, 0)
		ctx := logContext(logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug)), job)
		if err := newTestQueue(fs).interrupt(ctx, job); err != nil {
			t.Fatalf("interrupt() = %v", err)
		}
		if diff := cmp.Diff([]requeue{{7, testNow}}, fs.requeues, cmp.AllowUnexported(requeue{})); diff != "" {
			t.Errorf("requeues mismatch (-want +got):\n%s", diff)
		}
		if len(fs.updates) != 0 {
			t.Errorf("FinishJob called: %+v", fs.updates)
		}
		lines := logLines(t, &buf)
		if len(lines) != 1 || lines[0]["level"] != "WARN" || lines[0]["msg"] != "job interrupted" ||
			lines[0][logx.KeyOutcome] != "interrupted" || lines[0][logx.KeyJobID] != float64(7) || lines[0][logx.KeyAttempt] != float64(2) {
			t.Errorf("lines = %v, want one WARN job interrupted with the job keys", lines)
		}
	})
	t.Run("store error is wrapped, no log", func(t *testing.T) {
		t.Parallel()
		fs := &fakeStore{requeueErr: errBoom}
		var buf bytes.Buffer
		ctx := logx.NewContext(context.Background(), logx.New(&buf, slog.LevelDebug))
		err := newTestQueue(fs).interrupt(ctx, testJob(0, 5, 0))
		if !errors.Is(err, errBoom) || !strings.HasPrefix(err.Error(), "jobs: interrupt job 7: ") {
			t.Errorf("interrupt() = %v, want the store error wrapped", err)
		}
		if buf.Len() != 0 {
			t.Errorf("logged %q, want nothing (the lane logs the failure)", buf.String())
		}
	})
}
