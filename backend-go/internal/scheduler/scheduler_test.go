package scheduler

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// fakeDB is an in-memory schedule_runs + jobs with commit/rollback, counting
// every call (the "counting fake": a call = a DB access in production).
type fakeDB struct {
	mu          sync.Mutex
	calls       int                  // ListScheduleRuns + WithTx + Enqueue + UpsertScheduleRun
	txs         int                  // WithTx calls only
	runs        map[string]time.Time // committed schedule_runs (name → last_slot)
	enqueuedAt  map[string]time.Time // committed schedule_runs.last_enqueued_at
	jobs        []jobs.Spec          // committed jobs, in order
	failEnqueue map[string]bool      // spec.Key → error
	failUpsert  map[string]bool      // schedule name → error
	failList    bool
	onEnqueue   func(ctx context.Context) // called inside Enqueue, outside f.mu
	// staged state of the open WithTx; committed when fn returns nil
	stagedJobs []jobs.Spec
	stagedRuns map[string][2]time.Time
}

func newFakeDB() *fakeDB {
	return &fakeDB{
		runs:        map[string]time.Time{},
		enqueuedAt:  map[string]time.Time{},
		failEnqueue: map[string]bool{},
		failUpsert:  map[string]bool{},
	}
}

var errFake = errors.New("fake db error")

func (f *fakeDB) ListScheduleRuns(context.Context) ([]store.ScheduleRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failList {
		return nil, errFake
	}
	runs := []store.ScheduleRun{}
	for name, slot := range f.runs {
		runs = append(runs, store.ScheduleRun{Name: name, LastSlot: slot, LastEnqueuedAt: f.enqueuedAt[name]})
	}
	slices.SortFunc(runs, func(a, b store.ScheduleRun) int { return strings.Compare(a.Name, b.Name) })
	return runs, nil
}

// WithTx passes a nil store.Tx: the type is sealed (only package store can
// implement it) and this fake's Enqueue/UpsertScheduleRun never use it.
func (f *fakeDB) WithTx(_ context.Context, fn func(tx store.Tx) error) error {
	f.mu.Lock()
	f.calls++
	f.txs++
	f.stagedJobs, f.stagedRuns = nil, map[string][2]time.Time{}
	f.mu.Unlock()

	err := fn(nil)

	f.mu.Lock()
	defer f.mu.Unlock()
	if err == nil {
		f.jobs = append(f.jobs, f.stagedJobs...)
		for name, v := range f.stagedRuns {
			f.runs[name], f.enqueuedAt[name] = v[0], v[1]
		}
	}
	f.stagedJobs, f.stagedRuns = nil, nil
	return err
}

func (f *fakeDB) Enqueue(ctx context.Context, _ store.Tx, spec jobs.Spec) (bool, error) {
	if f.onEnqueue != nil {
		f.onEnqueue(ctx)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failEnqueue[spec.Key] {
		return false, errFake
	}
	for _, j := range append(slices.Clone(f.jobs), f.stagedJobs...) {
		if j.Kind == spec.Kind && j.Key == spec.Key {
			return false, nil
		}
	}
	f.stagedJobs = append(f.stagedJobs, spec)
	return true, nil
}

func (f *fakeDB) UpsertScheduleRun(_ context.Context, _ store.Tx, name string, slot, now time.Time) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	if f.failUpsert[name] {
		return errFake
	}
	f.stagedRuns[name] = [2]time.Time{slot, now}
	return nil
}

func (f *fakeDB) callCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.calls
}

func (f *fakeDB) txCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.txs
}

func (f *fakeDB) committedJobs() []jobs.Spec {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.jobs)
}

func (f *fakeDB) setRun(name string, slot time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.runs[name], f.enqueuedAt[name] = slot, slot
}

func (f *fakeDB) run(name string) (slot, enqueuedAt time.Time, ok bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	slot, ok = f.runs[name]
	return slot, f.enqueuedAt[name], ok
}

// safeBuffer is a bytes.Buffer the loop goroutine and the test can share.
type safeBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *safeBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *safeBuffer) lines(t *testing.T) []map[string]any {
	t.Helper()
	b.mu.Lock()
	defer b.mu.Unlock()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimRight(b.buf.String(), "\n"), "\n") {
		if line == "" {
			continue
		}
		var e map[string]any
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			t.Fatalf("log line is not JSON: %v\n%s", err, line)
		}
		out = append(out, e)
	}
	return out
}

func linesWith(t *testing.T, b *safeBuffer, msg string) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, e := range b.lines(t) {
		if e["msg"] == msg {
			out = append(out, e)
		}
	}
	return out
}

func logCtx() (context.Context, *safeBuffer) {
	buf := &safeBuffer{}
	return logx.NewContext(context.Background(), logx.New(buf, slog.LevelDebug)), buf
}

func window30(t *testing.T) Schedule        { return mustWindow30(t) }
func every2h(t *testing.T) Schedule         { return mustEvery(t, 2*time.Hour) }
func daily(t *testing.T, h, m int) Schedule { return mustDaily(t, h, m) }

func newTestScheduler(t *testing.T, db *fakeDB, clk clock.Clock, ai bool, entries ...Entry) *Scheduler {
	t.Helper()
	s, err := New(db, db, clk, ai)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if err := s.Register(e); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func load(ctx context.Context, t *testing.T, s *Scheduler) {
	t.Helper()
	if err := s.Load(ctx); err != nil {
		t.Fatal(err)
	}
}

func dueCheck(ctx context.Context, t *testing.T, s *Scheduler, want int) {
	t.Helper()
	n, err := s.DueCheck(ctx)
	if err != nil || n != want {
		t.Fatalf("DueCheck() = (%d, %v), want (%d, nil)", n, err, want)
	}
}

func marketEntry(t *testing.T) Entry {
	return Entry{Name: "ingest_news_market", When: window30(t), Job: jobs.IngestNews}
}

func TestNewRefusesNilDependencies(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 0, 0))
	for name, build := range map[string]func() (*Scheduler, error){
		"store":    func() (*Scheduler, error) { return New(nil, db, clk, false) },
		"enqueuer": func() (*Scheduler, error) { return New(db, nil, clk, false) },
		"clock":    func() (*Scheduler, error) { return New(db, db, nil, false) },
	} {
		if s, err := build(); err == nil || s != nil {
			t.Errorf("New with nil %s = (%v, %v), want an error", name, s, err)
		}
	}
}

func TestRegisterValidation(t *testing.T) {
	t.Parallel()
	ok := marketEntry(t)
	tests := []struct {
		name  string
		entry Entry
	}{
		{"empty name", Entry{Name: "", When: ok.When, Job: ok.Job}},
		{"name with spaces and capitals", Entry{Name: "Ingest News", When: ok.When, Job: ok.Job}},
		{"name starting with a digit", Entry{Name: "1st", When: ok.When, Job: ok.Job}},
		{"duplicate name", ok},
		{"nil schedule", Entry{Name: "x", Job: ok.Job}},
		{"invalid schedule", Entry{Name: "x", When: Every{}, Job: ok.Job}},
		{"nil job", Entry{Name: "x", When: ok.When}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newTestScheduler(t, newFakeDB(), clock.NewSettable(bkk(2026, 6, 22, 10, 0, 0)), false, ok)
			if err := s.Register(tc.entry); err == nil || !strings.HasPrefix(err.Error(), "scheduler: register ") {
				t.Errorf("Register() = %v, want a scheduler: register error", err)
			}
			if s.Len() != 1 {
				t.Errorf("Len() = %d, want 1", s.Len())
			}
		})
	}
	t.Run("after load", func(t *testing.T) {
		t.Parallel()
		s := newTestScheduler(t, newFakeDB(), clock.NewSettable(bkk(2026, 6, 22, 10, 0, 0)), false)
		load(context.Background(), t, s)
		if err := s.Register(ok); err == nil {
			t.Error("Register after Load = nil, want an error")
		}
	})
}

func TestDueCheckBeforeLoadFails(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	n, err := s.DueCheck(context.Background())
	if n != 0 || err == nil || err.Error() != "scheduler: due-check before load" {
		t.Errorf("DueCheck() = (%d, %v), want scheduler: due-check before load", n, err)
	}
	if db.callCount() != 0 {
		t.Errorf("calls = %d, want 0", db.callCount())
	}
}

func TestLoadTwiceFails(t *testing.T) {
	t.Parallel()
	s := newTestScheduler(t, newFakeDB(), clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false)
	load(context.Background(), t, s)
	if err := s.Load(context.Background()); err == nil {
		t.Error("second Load = nil, want an error")
	}
}

func TestLoadWithNoEntriesMakesNoDBCall(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false)
	load(ctx, t, s)
	dueCheck(ctx, t, s, 0)
	if db.callCount() != 0 || len(buf.lines(t)) != 0 {
		t.Errorf("calls = %d, log lines = %d, want 0 and 0", db.callCount(), len(buf.lines(t)))
	}
}

func TestLoadErrorFailsAndNamesTheTable(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.failList = true
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	err := s.Load(context.Background())
	if err == nil || !strings.Contains(err.Error(), "scheduler: load schedule_runs") || !errors.Is(err, errFake) {
		t.Errorf("Load() = %v, want a wrapped scheduler: load schedule_runs error", err)
	}
	if _, err := s.DueCheck(context.Background()); err == nil {
		t.Error("DueCheck after a failed Load = nil, want an error (not loaded)")
	}
}

func TestFirstRunEnqueuesTheMostRecentSlot(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	loaded := linesWith(t, buf, "schedule loaded")
	if len(loaded) != 1 || loaded[0]["schedule"] != "ingest_news_market" || loaded[0]["job_kind"] != "ingest_news" ||
		loaded[0]["last_slot"] != nil || loaded[0]["next_slot"] != "2026-06-22T03:30:00Z" || loaded[0]["level"] != "INFO" {
		t.Errorf("schedule loaded lines = %v", loaded)
	}
	if _, present := loaded[0]["last_slot"]; !present {
		t.Error("last_slot missing, want JSON null")
	}

	dueCheck(ctx, t, s, 1)
	slot := utc(t, "2026-06-22T03:00:00Z")
	if diff := cmp.Diff([]jobs.Spec{jobs.IngestNews(slot)}, db.committedJobs()); diff != "" {
		t.Errorf("jobs (-want +got):\n%s", diff)
	}
	gotSlot, gotAt, ok := db.run("ingest_news_market")
	if !ok || !gotSlot.Equal(slot) || !gotAt.Equal(utc(t, "2026-06-22T03:05:00Z")) {
		t.Errorf("schedule_runs = %v, %v, %v; want 03:00Z, 03:05Z", gotSlot, gotAt, ok)
	}
	got := linesWith(t, buf, "schedule slot enqueued")
	if len(got) != 1 || got[0]["level"] != "INFO" || got[0]["schedule"] != "ingest_news_market" ||
		got[0]["slot"] != "2026-06-22T03:00:00Z" || got[0]["job_kind"] != "ingest_news" || got[0]["catch_up"] != false {
		t.Errorf("schedule slot enqueued lines = %v", got)
	}
}

func TestNonDueMinutesMakeNoDBCall(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0))
	s := newTestScheduler(t, db, clk, false, marketEntry(t))
	load(ctx, t, s)
	dueCheck(ctx, t, s, 1)
	calls, txs, lines := db.callCount(), db.txCount(), len(buf.lines(t))
	for m := 6; m <= 29; m++ {
		clk.Set(bkk(2026, 6, 22, 10, m, 0))
		dueCheck(ctx, t, s, 0)
		if db.callCount() != calls || len(buf.lines(t)) != lines {
			t.Fatalf("10:%02d: calls %d → %d, log lines %d → %d; want no DB call and no line", m, calls, db.callCount(), lines, len(buf.lines(t)))
		}
	}
	clk.Set(bkk(2026, 6, 22, 10, 30, 0))
	dueCheck(ctx, t, s, 1)
	if db.txCount() != txs+1 {
		t.Errorf("transactions %d → %d, want exactly one more", txs, db.txCount())
	}
}

func TestRestartWithinTheSameSlotEnqueuesNothing(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.setRun("ingest_news_market", utc(t, "2026-06-22T03:00:00Z"))
	// A row of a schedule no longer registered is ignored (AC 4): no line, no job.
	db.setRun("retired_schedule", utc(t, "2026-06-01T03:00:00Z"))
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 20, 0)), false, marketEntry(t))
	load(ctx, t, s)
	dueCheck(ctx, t, s, 0)
	if db.callCount() != 1 {
		t.Errorf("calls = %d, want 1 (the boot list only)", db.callCount())
	}
	if l := linesWith(t, buf, "schedule loaded"); len(l) != 1 || l[0]["last_slot"] != "2026-06-22T03:00:00Z" {
		t.Errorf("schedule loaded = %v, want last_slot 2026-06-22T03:00:00Z", l)
	}
}

// D-342, DW-83 (b): a stored last_slot after now (clock ran ahead, restored
// DB, hand-edited row) silences the schedule until wall time passes it. Load
// makes it visible with a WARN; the behaviour is unchanged.
func TestLoadWarnsOnFutureLastSlot(t *testing.T) {
	t.Parallel()
	now := bkk(2026, 6, 22, 10, 20, 0) // 03:20Z
	db := newFakeDB()
	db.setRun("ingest_news_market", now.Add(24*time.Hour).Truncate(30*time.Minute))
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(now), false, marketEntry(t))
	load(ctx, t, s)
	warn := linesWith(t, buf, "schedule last_slot in future")
	if len(warn) != 1 {
		t.Fatalf("schedule last_slot in future lines = %d, want 1", len(warn))
	}
	w := warn[0]
	if w["level"] != "WARN" || w["schedule"] != "ingest_news_market" ||
		w["last_slot"] != "2026-06-23T03:00:00Z" || w["next_slot"] != "2026-06-22T03:30:00Z" {
		t.Errorf("warn line = %v", w)
	}
	dueCheck(ctx, t, s, 0) // unchanged: silent until a slot passes last_slot
	if n := len(db.committedJobs()); n != 0 {
		t.Errorf("committed jobs = %d, want 0", n)
	}

	// A last_slot in the past: no WARN.
	past := newFakeDB()
	past.setRun("ingest_news_market", utc(t, "2026-06-22T03:00:00Z"))
	ctx2, buf2 := logCtx()
	load(ctx2, t, newTestScheduler(t, past, clock.NewSettable(now), false, marketEntry(t)))
	if l := linesWith(t, buf2, "schedule last_slot in future"); len(l) != 0 {
		t.Errorf("unexpected WARN for a past last_slot: %v", l)
	}
}

func TestCatchUpAfterFiveHourGapEnqueuesExactlyOneSlot(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.setRun("ingest_news_market", utc(t, "2026-06-22T03:00:00Z")) // 10:00 Bangkok
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 15, 10, 0))
	s := newTestScheduler(t, db, clk, false, marketEntry(t))
	load(ctx, t, s)
	dueCheck(ctx, t, s, 1)
	got := db.committedJobs()
	if len(got) != 1 || got[0].Key != "slot:2026-06-22T08:00:00Z" {
		t.Fatalf("jobs = %v, want exactly slot:2026-06-22T08:00:00Z", got)
	}
	if l := linesWith(t, buf, "schedule slot enqueued"); len(l) != 1 || l[0]["catch_up"] != true {
		t.Errorf("schedule slot enqueued = %v, want catch_up true", l)
	}
	calls := db.callCount()
	clk.Set(bkk(2026, 6, 22, 15, 11, 0))
	dueCheck(ctx, t, s, 0)
	if db.callCount() != calls {
		t.Errorf("calls %d → %d at 15:11, want none", calls, db.callCount())
	}
}

func TestCatchUpOverAWeekend(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.setRun("ingest_news_market", utc(t, "2026-06-19T11:30:00Z")) // Fri 18:30 Bangkok
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	dueCheck(ctx, t, s, 1)
	if got := db.committedJobs(); len(got) != 1 || got[0].Key != "slot:2026-06-22T03:00:00Z" {
		t.Errorf("jobs = %v, want exactly slot:2026-06-22T03:00:00Z", got)
	}
}

func TestOverlappingSchedulesCollapseIntoOneJob(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 0, 30)), false,
		marketEntry(t),
		Entry{Name: "ingest_news_off_hours", When: every2h(t), Job: jobs.IngestNews},
	)
	load(ctx, t, s)
	dueCheck(ctx, t, s, 1)
	if got := db.committedJobs(); len(got) != 1 || got[0].Key != "slot:2026-06-22T03:00:00Z" {
		t.Errorf("jobs = %v, want one slot:2026-06-22T03:00:00Z", got)
	}
	slot := utc(t, "2026-06-22T03:00:00Z")
	for _, name := range []string{"ingest_news_market", "ingest_news_off_hours"} {
		if got, _, ok := db.run(name); !ok || !got.Equal(slot) {
			t.Errorf("schedule_runs[%s] = %v, %v; want %s", name, got, ok, slot)
		}
	}
	if e, d := linesWith(t, buf, "schedule slot enqueued"), linesWith(t, buf, "schedule slot duplicate"); len(e) != 1 || len(d) != 1 ||
		d[0]["schedule"] != "ingest_news_off_hours" || d[0]["job_kind"] != "ingest_news" || d[0]["level"] != "INFO" {
		t.Errorf("enqueued = %v, duplicate = %v; want one of each", e, d)
	}
}

func TestAIGatedSlotPassesInMemoryWhenAIDisabled(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 7, 5, 0))
	s := newTestScheduler(t, db, clk, false, Entry{Name: "daily_brief", When: daily(t, 7, 0), Job: jobs.DailyBrief, AIGated: true})
	load(ctx, t, s)
	if db.callCount() != 1 {
		t.Fatalf("calls after Load = %d, want 1", db.callCount())
	}
	dueCheck(ctx, t, s, 0)
	skipped := linesWith(t, buf, "schedule slot skipped")
	if len(skipped) != 1 || skipped[0]["level"] != "DEBUG" || skipped[0]["schedule"] != "daily_brief" || skipped[0]["slot"] != "2026-06-22T00:00:00Z" {
		t.Errorf("schedule slot skipped = %v", skipped)
	}
	clk.Set(bkk(2026, 6, 22, 7, 6, 0))
	dueCheck(ctx, t, s, 0)
	if n := len(linesWith(t, buf, "schedule slot skipped")); n != 1 {
		t.Errorf("skipped lines at 07:06 = %d, want still 1", n)
	}
	clk.Set(bkk(2026, 6, 23, 7, 0, 0))
	dueCheck(ctx, t, s, 0)
	if n := len(linesWith(t, buf, "schedule slot skipped")); n != 2 {
		t.Errorf("skipped lines on Tue 07:00 = %d, want 2", n)
	}
	if _, _, ok := db.run("daily_brief"); db.callCount() != 1 || len(db.committedJobs()) != 0 || ok {
		t.Errorf("calls = %d, jobs = %v, row = %v; want 1 call, no job, no row", db.callCount(), db.committedJobs(), ok)
	}
}

func TestAIGatedSlotIsEnqueuedWhenAIEnabled(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.setRun("daily_brief", utc(t, "2026-06-19T00:00:00Z")) // three days earlier
	ctx, buf := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 7, 5, 0)), true, Entry{Name: "daily_brief", When: daily(t, 7, 0), Job: jobs.DailyBrief, AIGated: true})
	load(ctx, t, s)
	dueCheck(ctx, t, s, 1)
	if got := db.committedJobs(); len(got) != 1 || got[0].Key != "date:2026-06-22" || got[0].Kind != jobs.KindDailyBrief {
		t.Errorf("jobs = %v, want one daily_brief date:2026-06-22", got)
	}
	if l := linesWith(t, buf, "schedule slot enqueued"); len(l) != 1 || l[0]["catch_up"] != true {
		t.Errorf("schedule slot enqueued = %v, want catch_up true", l)
	}
}

func TestEnqueueErrorIsIsolatedAndRetried(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.failEnqueue["slot:2026-06-22T03:00:00Z"] = true
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0))
	s := newTestScheduler(t, db, clk, false,
		marketEntry(t),
		Entry{Name: "housekeeping", When: daily(t, 3, 30), Job: jobs.Housekeeping},
	)
	load(ctx, t, s)
	n, err := s.DueCheck(ctx)
	if n != 1 || err == nil || !strings.Contains(err.Error(), "scheduler: ingest_news_market slot 2026-06-22T03:00:00Z") || !errors.Is(err, errFake) {
		t.Fatalf("DueCheck() = (%d, %v), want (1, ingest_news_market error)", n, err)
	}
	if got := db.committedJobs(); len(got) != 1 || got[0].Kind != jobs.KindHousekeeping {
		t.Errorf("jobs = %v, want only housekeeping", got)
	}
	if _, _, ok := db.run("ingest_news_market"); ok {
		t.Error("ingest_news_market has a schedule_runs row, want none")
	}
	if w := linesWith(t, buf, "schedule enqueue failed"); len(w) != 1 || w[0]["level"] != "WARN" ||
		w[0]["schedule"] != "ingest_news_market" || !strings.Contains(w[0]["err"].(string), errFake.Error()) {
		t.Errorf("schedule enqueue failed = %v", w)
	}

	db.mu.Lock()
	delete(db.failEnqueue, "slot:2026-06-22T03:00:00Z")
	db.mu.Unlock()
	clk.Advance(time.Minute)
	dueCheck(ctx, t, s, 1)
	if got := db.committedJobs(); len(got) != 2 || got[1].Key != "slot:2026-06-22T03:00:00Z" {
		t.Errorf("jobs = %v, want the market slot retried", got)
	}
}

func TestUpsertErrorRollsBackTheJob(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.failUpsert["ingest_news_market"] = true
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	n, err := s.DueCheck(ctx)
	if n != 0 || !errors.Is(err, errFake) {
		t.Fatalf("DueCheck() = (%d, %v), want (0, fake error)", n, err)
	}
	if _, _, ok := db.run("ingest_news_market"); len(db.committedJobs()) != 0 || ok {
		t.Errorf("jobs = %v, row = %v; want both rolled back", db.committedJobs(), ok)
	}
}

func TestCancelledContextStartsNoWrite(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	n, err := s.DueCheck(cctx)
	if n != 0 || !errors.Is(err, context.Canceled) {
		t.Fatalf("DueCheck(cancelled) = (%d, %v), want (0, context.Canceled)", n, err)
	}
	if db.txCount() != 0 {
		t.Errorf("transactions = %d, want 0", db.txCount())
	}
	dueCheck(ctx, t, s, 1) // last was not moved: the slot is still due
}

// A stop that arrives while a slot is being written does not cut the write
// (AC 5, D-298): the write runs on a detached ctx bounded by slotWriteTimeout.
func TestSlotWriteIsDetachedAndBounded(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var writeErr error
	var deadline time.Time
	var hasDeadline bool
	db.onEnqueue = func(wctx context.Context) {
		cancel() // the stop arrives mid-write
		writeErr = wctx.Err()
		deadline, hasDeadline = wctx.Deadline()
	}
	start := time.Now()
	n, err := s.DueCheck(cctx)
	if n != 1 || err != nil {
		t.Fatalf("DueCheck = (%d, %v), want (1, nil): the in-flight write completes", n, err)
	}
	if writeErr != nil {
		t.Errorf("write ctx err = %v, want nil (detached from the caller's cancel)", writeErr)
	}
	if !hasDeadline || deadline.Sub(start) > slotWriteTimeout+time.Second {
		t.Errorf("write ctx deadline = %v (set %v), want within slotWriteTimeout of the call", deadline.Sub(start), hasDeadline)
	}
	if got := len(db.committedJobs()); got != 1 {
		t.Errorf("committed jobs = %d, want 1", got)
	}
}

func TestClockGoingBackwardsIsNotDue(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	db.setRun("ingest_news_market", utc(t, "2026-06-22T03:00:00Z"))
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 9, 40, 0)), false, marketEntry(t))
	load(ctx, t, s)
	dueCheck(ctx, t, s, 0)
	if db.callCount() != 1 {
		t.Errorf("calls = %d, want 1", db.callCount())
	}
}

func TestConcurrentDueChecksEnqueueOnce(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	var (
		wg    sync.WaitGroup
		mu    sync.Mutex
		total int
	)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			n, err := s.DueCheck(ctx)
			if err != nil {
				t.Error(err)
			}
			mu.Lock()
			total += n
			mu.Unlock()
		}()
	}
	wg.Wait()
	if total != 1 || len(db.committedJobs()) != 1 || db.txCount() != 1 {
		t.Errorf("enqueued %d, jobs %d, transactions %d; want 1, 1, 1", total, len(db.committedJobs()), db.txCount())
	}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(5 * time.Millisecond) // polling interval of the deadline loop
	}
}

func TestRunCatchesUpAtStartAndStopsOnCancel(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0))
	s := newTestScheduler(t, db, clk, false, marketEntry(t))
	s.tick = 10 * time.Millisecond
	load(ctx, t, s)
	rctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(rctx)
	}()
	waitFor(t, "the boot catch-up job", func() bool { return len(db.committedJobs()) == 1 })
	clk.Advance(30 * time.Minute)
	waitFor(t, "the 10:30 job", func() bool { return len(db.committedJobs()) == 2 })
	if got := db.committedJobs(); got[1].Key != "slot:2026-06-22T03:30:00Z" {
		t.Errorf("second job = %s, want slot:2026-06-22T03:30:00Z", got[1].Key)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run did not return within 1s of cancel")
	}
}

func TestRunWithCancelledContextDoesNothing(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	calls := db.callCount()
	cctx, cancel := context.WithCancel(ctx)
	cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		s.Run(cctx)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("Run(cancelled ctx) did not return at once")
	}
	if db.callCount() != calls {
		t.Errorf("calls %d → %d, want no due-check", calls, db.callCount())
	}
}

// blockWrites makes every Enqueue (inside the slot's WithTx) report entry on
// entered and wait for release: the scheduler lock is held meanwhile.
func blockWrites(db *fakeDB) (entered <-chan struct{}, release chan<- struct{}) {
	in := make(chan struct{}, 8)
	rel := make(chan struct{})
	db.onEnqueue = func(context.Context) {
		in <- struct{}{}
		<-rel
	}
	return in, rel
}

type dueResult struct {
	n   int
	err error
}

func dueCheckAsync(ctx context.Context, s *Scheduler) <-chan dueResult {
	out := make(chan dueResult, 1)
	go func() {
		n, err := s.DueCheck(ctx)
		out <- dueResult{n, err}
	}()
	return out
}

func TestDueCheckGivesUpWaitingForTheLock(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, _ := logCtx()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false, marketEntry(t))
	load(ctx, t, s)
	entered, release := blockWrites(db)
	first := dueCheckAsync(ctx, s)
	<-entered
	calls := db.callCount()

	wctx, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	var r dueResult
	select {
	case r = <-dueCheckAsync(wctx, s):
	case <-time.After(2 * time.Second):
		close(release) // let the stuck due-check finish before failing
		t.Fatal("DueCheck kept waiting for the lock after its ctx expired")
	}
	if r.n != 0 || r.err != context.DeadlineExceeded { //nolint:errorlint // ctx.Err() is returned as is
		t.Errorf("DueCheck(waiting for the lock) = (%d, %v), want (0, context.DeadlineExceeded)", r.n, r.err)
	}
	if got := db.callCount(); got != calls {
		t.Errorf("store calls while waiting = %d, want 0", got-calls)
	}

	close(release)
	select {
	case r := <-first:
		if r.n != 1 || r.err != nil {
			t.Errorf("first DueCheck = (%d, %v), want (1, nil)", r.n, r.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("first DueCheck did not complete after the write was released")
	}
}

func TestStopWaitsForAnInFlightDueCheckThenRefuses(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	ctx, buf := logCtx()
	clk := clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0))
	s := newTestScheduler(t, db, clk, false, marketEntry(t))
	load(ctx, t, s)
	entered, release := blockWrites(db)
	first := dueCheckAsync(ctx, s)
	<-entered

	stopped := make(chan struct{})
	go func() {
		s.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
		t.Fatal("Stop returned while a slot write held the lock")
	case <-time.After(50 * time.Millisecond): // asserts an absence: Stop must still be waiting
	}
	close(release)
	select {
	case <-stopped:
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not return after the write was released")
	}
	if r := <-first; r.n != 1 || r.err != nil {
		t.Errorf("in-flight DueCheck = (%d, %v), want (1, nil): Stop must not cut it", r.n, r.err)
	}

	clk.Advance(30 * time.Minute) // the next slot is due: only Stop keeps it out
	calls, lines := db.callCount(), len(buf.lines(t))
	n, err := s.DueCheck(ctx)
	if n != 0 || !errors.Is(err, domain.ErrShuttingDown) {
		t.Errorf("DueCheck after Stop = (%d, %v), want (0, ErrShuttingDown)", n, err)
	}
	if got := db.callCount(); got != calls {
		t.Errorf("store calls after Stop = %d, want 0", got-calls)
	}
	if got := len(buf.lines(t)); got != lines {
		t.Errorf("log lines after Stop = %d, want 0", got-lines)
	}
}

func TestSchedulesListsRegisteredEntries(t *testing.T) {
	t.Parallel()
	db := newFakeDB()
	s := newTestScheduler(t, db, clock.NewSettable(bkk(2026, 6, 22, 10, 5, 0)), false,
		Entry{Name: "housekeeping", When: daily(t, 3, 30), Job: jobs.Housekeeping},
		marketEntry(t),
		Entry{Name: "daily_brief", When: daily(t, 7, 0), Job: jobs.DailyBrief, AIGated: true},
	)
	want := []domain.ScheduleRef{
		{Name: "housekeeping", Kind: string(jobs.KindHousekeeping)},
		{Name: "ingest_news_market", Kind: string(jobs.KindIngestNews)},
		{Name: "daily_brief", Kind: string(jobs.KindDailyBrief)},
	}
	if diff := cmp.Diff(want, s.Schedules()); diff != "" {
		t.Errorf("Schedules() mismatch (-want +got):\n%s", diff)
	}
	if db.callCount() != 0 {
		t.Errorf("store calls = %d, want 0", db.callCount())
	}
}
