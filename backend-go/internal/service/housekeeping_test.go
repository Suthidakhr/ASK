package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// fakePurgeStore records the call order and the cutoffs. The transaction
// itself (rollback of earlier DELETEs) is proved on the real database
// (housekeeping_integration_test.go).
type fakePurgeStore struct {
	calls []string
	txErr error
	errAt string // "themes", "news" or "jobs": that statement fails

	supersededBefore, lastArticleBefore, publishedBefore, finishedBefore time.Time
}

func (f *fakePurgeStore) WithTx(_ context.Context, fn func(store.Tx) error) error {
	f.calls = append(f.calls, "begin")
	if f.txErr != nil {
		return f.txErr
	}
	if err := fn(nil); err != nil { // store.Tx is sealed: the fake never uses it
		f.calls = append(f.calls, "rollback")
		return err
	}
	f.calls = append(f.calls, "commit")
	return nil
}

var errInjected = errors.New("injected")

func (f *fakePurgeStore) step(name string, n int64) (int64, error) {
	f.calls = append(f.calls, name)
	if f.errAt == name {
		return 0, errInjected
	}
	return n, nil
}

func (f *fakePurgeStore) DeleteExpiredThemes(_ context.Context, _ store.Tx, supersededBefore, lastArticleBefore time.Time) (int64, error) {
	f.supersededBefore, f.lastArticleBefore = supersededBefore, lastArticleBefore
	return f.step("themes", 3)
}

func (f *fakePurgeStore) DeleteExpiredNews(_ context.Context, _ store.Tx, publishedBefore time.Time) (int64, error) {
	f.publishedBefore = publishedBefore
	return f.step("news", 5)
}

func (f *fakePurgeStore) DeleteFinishedJobs(_ context.Context, _ store.Tx, finishedBefore time.Time) (int64, error) {
	f.finishedBefore = finishedBefore
	return f.step("jobs", 7)
}

var purgeNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

func TestPurgeStatementErrorRollsBackAndStops(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		errAt string
		want  []string
	}{
		{"themes", []string{"begin", "themes", "rollback"}},
		{"news", []string{"begin", "themes", "news", "rollback"}},
		{"jobs", []string{"begin", "themes", "news", "jobs", "rollback"}},
	} {
		t.Run(tc.errAt, func(t *testing.T) {
			t.Parallel()
			fs := &fakePurgeStore{errAt: tc.errAt}
			got, err := NewHousekeeping(fs, clock.Fixed{T: purgeNow}).Purge(context.Background())
			if !errors.Is(err, errInjected) {
				t.Fatalf("error = %v, want it to wrap the injected error", err)
			}
			if got != (domain.PurgeCounts{}) {
				t.Errorf("counts = %+v, want zero on error", got)
			}
			if diff := cmp.Diff(tc.want, fs.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestPurgeBeginErrorRunsNoStatement(t *testing.T) {
	t.Parallel()
	fs := &fakePurgeStore{txErr: errInjected}
	got, err := NewHousekeeping(fs, clock.Fixed{T: purgeNow}).Purge(context.Background())
	if !errors.Is(err, errInjected) {
		t.Fatalf("error = %v, want the BEGIN error", err)
	}
	if got != (domain.PurgeCounts{}) {
		t.Errorf("counts = %+v, want zero", got)
	}
	if diff := cmp.Diff([]string{"begin"}, fs.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
}

// D-336, D-337: one transaction, fixed order, cutoffs from the clock (a day is 24 h).
func TestPurgeOrderCutoffsAndCounts(t *testing.T) {
	t.Parallel()
	fs := &fakePurgeStore{}
	got, err := NewHousekeeping(fs, clock.Fixed{T: purgeNow}).Purge(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff([]string{"begin", "themes", "news", "jobs", "commit"}, fs.calls); diff != "" {
		t.Errorf("calls (-want +got):\n%s", diff)
	}
	if want := (domain.PurgeCounts{Themes: 3, News: 5, Jobs: 7}); got != want {
		t.Errorf("counts = %+v, want %+v", got, want)
	}
	for _, c := range []struct {
		name      string
		got, want time.Time
	}{
		{"superseded before", fs.supersededBefore, time.Date(2026, 6, 15, 3, 0, 0, 0, time.UTC)},
		{"last article before", fs.lastArticleBefore, time.Date(2026, 6, 13, 3, 0, 0, 0, time.UTC)},
		{"published before", fs.publishedBefore, time.Date(2026, 5, 23, 3, 0, 0, 0, time.UTC)},
		{"finished before", fs.finishedBefore, time.Date(2026, 6, 8, 3, 0, 0, 0, time.UTC)},
	} {
		if !c.got.Equal(c.want) {
			t.Errorf("%s = %s, want %s", c.name, c.got, c.want)
		}
	}
}
