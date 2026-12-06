package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// fakeAttachStore records the call order. The lock and the "exactly one
// attached" proof run on the real database (news_attach_integration_test.go).
type fakeAttachStore struct {
	NewsStore // the other methods; never called here

	calls   []string
	had     bool
	lockErr error
	upErr   error
	txErr   error

	gotID       string
	gotAnalysis domain.AIAnalysis
	gotNow      time.Time
}

func (f *fakeAttachStore) WithTx(_ context.Context, fn func(store.Tx) error) error {
	f.calls = append(f.calls, "begin")
	if f.txErr != nil {
		return f.txErr
	}
	if err := fn(nil); err != nil {
		f.calls = append(f.calls, "rollback")
		return err
	}
	f.calls = append(f.calls, "commit")
	return nil
}

func (f *fakeAttachStore) LockNewsForAnalysis(_ context.Context, _ store.Tx, id string) (bool, error) {
	f.calls = append(f.calls, "lock")
	f.gotID = id
	return f.had, f.lockErr
}

func (f *fakeAttachStore) UpsertWebhookAnalysis(_ context.Context, _ store.Tx, newsID string, a domain.AIAnalysis, now time.Time) error {
	f.calls = append(f.calls, "upsert")
	f.gotID, f.gotAnalysis, f.gotNow = newsID, a, now
	return f.upErr
}

var attachNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

func newAttachService(fs *fakeAttachStore) *News {
	return NewNews(fs, clock.Fixed{T: attachNow}, 7)
}

func goodAnalysis() domain.AIAnalysis {
	return domain.AIAnalysis{
		Summary:         "สรุป",
		AffectedSectors: []string{"Banking"},
		AffectedStocks:  []string{"KBANK"},
		Sentiment:       domain.SentimentBearish,
		// The caller's time, in another zone and in the past: kept as is (D-096).
		AnalysisAt: time.Date(2026, 6, 20, 16, 30, 0, 0, time.FixedZone("ICT", 7*3600)),
	}
}

func TestAttachValidationErrorBeforeAnyStoreCall(t *testing.T) {
	t.Parallel()
	fs := &fakeAttachStore{}
	a := goodAnalysis()
	a.AffectedSectors = []string{"a", "b", "c", "d"}
	_, err := newAttachService(fs).AttachAnalysis(context.Background(), "news-001", a)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Type != "too_long" {
		t.Fatalf("AttachAnalysis() error = %v, want a too_long ValidationError", err)
	}
	if len(fs.calls) != 0 {
		t.Errorf("store calls = %v, want none", fs.calls)
	}
}

func TestAttachNULIDIsNotFoundWithoutStoreCall(t *testing.T) {
	t.Parallel()
	fs := &fakeAttachStore{}
	_, err := newAttachService(fs).AttachAnalysis(context.Background(), "news\x00-001", goodAnalysis())
	if !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("AttachAnalysis() error = %v, want ErrNotFound", err)
	}
	if len(fs.calls) != 0 {
		t.Errorf("store calls = %v, want none", fs.calls)
	}
}

func TestAttachFailureModes(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := []struct {
		name      string
		fs        *fakeAttachStore
		wantIs    error
		wantCalls []string
	}{
		{"unknown article", &fakeAttachStore{lockErr: fmt.Errorf("store: %w", domain.ErrNotFound)}, domain.ErrNotFound, []string{"begin", "lock", "rollback"}},
		{"lock fails", &fakeAttachStore{lockErr: boom}, boom, []string{"begin", "lock", "rollback"}},
		{"upsert fails", &fakeAttachStore{upErr: boom}, boom, []string{"begin", "lock", "upsert", "rollback"}},
		{"begin fails", &fakeAttachStore{txErr: boom}, boom, []string{"begin"}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			status, err := newAttachService(tc.fs).AttachAnalysis(context.Background(), "news-001", goodAnalysis())
			if !errors.Is(err, tc.wantIs) {
				t.Errorf("error = %v, want %v", err, tc.wantIs)
			}
			if err != nil && !strings.HasPrefix(err.Error(), "service: attach analysis: ") {
				t.Errorf("error = %q, want the service prefix", err)
			}
			if status != "" {
				t.Errorf("status = %q, want empty on error", status)
			}
			if diff := cmp.Diff(tc.wantCalls, tc.fs.calls); diff != "" {
				t.Errorf("calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestAttachStatus(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		had  bool
		want domain.AttachStatus
	}{{false, domain.AttachAttached}, {true, domain.AttachUpdated}} {
		fs := &fakeAttachStore{had: tc.had}
		status, err := newAttachService(fs).AttachAnalysis(context.Background(), "news-001", goodAnalysis())
		if err != nil {
			t.Fatalf("had=%v: %v", tc.had, err)
		}
		if status != tc.want {
			t.Errorf("had=%v: status = %q, want %q", tc.had, status, tc.want)
		}
		if diff := cmp.Diff([]string{"begin", "lock", "upsert", "commit"}, fs.calls); diff != "" {
			t.Errorf("calls (-want +got):\n%s", diff)
		}
		if fs.gotID != "news-001" {
			t.Errorf("id = %q", fs.gotID)
		}
		if diff := cmp.Diff(goodAnalysis(), fs.gotAnalysis); diff != "" {
			t.Errorf("analysis passed to the store (-want +got):\n%s", diff)
		}
		if !fs.gotNow.Equal(attachNow) {
			t.Errorf("now = %v, want the clock's %v", fs.gotNow, attachNow)
		}
	}
}
