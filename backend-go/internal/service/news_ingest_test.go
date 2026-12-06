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

// fakeIngestStore records the call order and answers each lookup from a
// queue, so a test can say "miss first, hit after the conflict". Only call
// order is checked here; the dedupe and race proofs run on the real database
// (news_integration_test.go).
type fakeIngestStore struct {
	NewsStore // the read methods; never called here

	calls    []string
	byURL    []lookup // consumed in order; empty → not found
	byHash   []lookup
	inserted bool
	insErr   error
	txErr    error // returned by WithTx before fn runs (e.g. BEGIN failed)

	gotID        string
	gotArticle   domain.NewArticle
	gotHash      string
	gotCreatedAt time.Time
}

type lookup struct {
	id  string
	err error
}

func (f *fakeIngestStore) WithTx(_ context.Context, fn func(store.Tx) error) error {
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

func next(q *[]lookup) (string, error) {
	if len(*q) == 0 {
		return "", fmt.Errorf("fake: %w", domain.ErrNotFound)
	}
	l := (*q)[0]
	*q = (*q)[1:]
	if l.err != nil {
		return "", l.err
	}
	if l.id == "" {
		return "", fmt.Errorf("fake: %w", domain.ErrNotFound)
	}
	return l.id, nil
}

func (f *fakeIngestStore) NewsIDBySourceURL(_ context.Context, _ store.Tx, _ string) (string, error) {
	f.calls = append(f.calls, "url")
	return next(&f.byURL)
}

func (f *fakeIngestStore) NewsIDByContentHash(_ context.Context, _ store.Tx, _ string) (string, error) {
	f.calls = append(f.calls, "hash")
	return next(&f.byHash)
}

func (f *fakeIngestStore) InsertNews(_ context.Context, _ store.Tx, id string, a domain.NewArticle, hash string, createdAt time.Time) (bool, error) {
	f.calls = append(f.calls, "insert")
	f.gotID, f.gotArticle, f.gotHash, f.gotCreatedAt = id, a, hash, createdAt
	return f.inserted, f.insErr
}

var ingestNow = time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)

func newIngestService(fs *fakeIngestStore) *News {
	n := NewNews(fs, clock.Fixed{T: ingestNow}, 7)
	n.newID = func() string { return "new-id" }
	return n
}

func goodArticle() domain.NewArticle {
	return domain.NewArticle{
		Headline: "h", Source: "S", SourceURL: "https://x.test/a", Content: "<p>Hello World</p>",
		Category: domain.CategoryEnergy, PublishedAt: ingestNow.Add(-time.Hour),
	}
}

func TestIngestValidationErrorBeforeAnyStoreCall(t *testing.T) {
	t.Parallel()
	fs := &fakeIngestStore{}
	in := goodArticle()
	in.SourceURL = "ftp://x"
	_, err := newIngestService(fs).Ingest(context.Background(), in)
	var ve *domain.ValidationError
	if !errors.As(err, &ve) || len(ve.Fields) != 1 || ve.Fields[0].Field != "source_url" {
		t.Fatalf("Ingest() error = %v, want a ValidationError on source_url", err)
	}
	if len(fs.calls) != 0 {
		t.Errorf("store calls = %v, want none", fs.calls)
	}
}

func TestIngestFailureModes(t *testing.T) {
	t.Parallel()
	boom := errors.New("boom")
	tests := []struct {
		name      string
		fs        *fakeIngestStore
		wantErr   error
		wantCalls []string
	}{
		{"begin fails", &fakeIngestStore{txErr: boom}, boom, []string{"begin"}},
		{"url lookup fails", &fakeIngestStore{byURL: []lookup{{err: boom}}}, boom, []string{"begin", "url", "rollback"}},
		{"hash lookup fails", &fakeIngestStore{byHash: []lookup{{err: boom}}}, boom, []string{"begin", "url", "hash", "rollback"}},
		{"insert fails", &fakeIngestStore{insErr: boom}, boom, []string{"begin", "url", "hash", "insert", "rollback"}},
		{"re-read after the conflict fails", &fakeIngestStore{byURL: []lookup{{}, {err: boom}}}, boom, []string{"begin", "url", "hash", "insert", "url", "rollback"}},
		{
			"conflict but no matching row",
			&fakeIngestStore{},
			domain.ErrConflict,
			[]string{"begin", "url", "hash", "insert", "url", "hash", "rollback"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res, err := newIngestService(tc.fs).Ingest(context.Background(), goodArticle())
			if !errors.Is(err, tc.wantErr) {
				t.Errorf("Ingest() error = %v, want it to wrap %v", err, tc.wantErr)
			}
			if err != nil && !strings.HasPrefix(err.Error(), "service: ingest: ") {
				t.Errorf("error %q is not prefixed \"service: ingest: \"", err)
			}
			if res != (domain.IngestResult{}) {
				t.Errorf("result = %+v, want zero on error", res)
			}
			if diff := cmp.Diff(tc.wantCalls, tc.fs.calls); diff != "" {
				t.Errorf("store calls (-want +got):\n%s", diff)
			}
		})
	}
}

func TestIngestDedupeOrder(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		fs        *fakeIngestStore
		want      domain.IngestResult
		wantCalls []string
	}{
		{
			// URL wins even when the hash would match another row: the hash is never asked.
			"url match wins over a hash match",
			&fakeIngestStore{byURL: []lookup{{id: "url-row"}}, byHash: []lookup{{id: "hash-row"}}},
			domain.IngestResult{ID: "url-row", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL},
			[]string{"begin", "url", "commit"},
		},
		{
			"hash match",
			&fakeIngestStore{byHash: []lookup{{id: "hash-row"}}},
			domain.IngestResult{ID: "hash-row", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedByContentHash},
			[]string{"begin", "url", "hash", "commit"},
		},
		{
			"created",
			&fakeIngestStore{inserted: true},
			domain.IngestResult{ID: "new-id", Status: domain.IngestCreated},
			[]string{"begin", "url", "hash", "insert", "commit"},
		},
		{
			"lost race: the winner is found by url on the re-read",
			&fakeIngestStore{byURL: []lookup{{}, {id: "winner"}}},
			domain.IngestResult{ID: "winner", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL},
			[]string{"begin", "url", "hash", "insert", "url", "commit"},
		},
		{
			"lost race: the winner is found by hash on the re-read",
			&fakeIngestStore{byHash: []lookup{{}, {id: "winner"}}},
			domain.IngestResult{ID: "winner", Status: domain.IngestDuplicate, MatchedBy: domain.MatchedByContentHash},
			[]string{"begin", "url", "hash", "insert", "url", "hash", "commit"},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := newIngestService(tc.fs).Ingest(context.Background(), goodArticle())
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Ingest() = %+v, want %+v", got, tc.want)
			}
			if diff := cmp.Diff(tc.wantCalls, tc.fs.calls); diff != "" {
				t.Errorf("store calls (-want +got):\n%s", diff)
			}
		})
	}
}

// The insert gets the generated id, the normalised hash, the article as given
// (content verbatim) and created_at from the service clock.
func TestIngestPassesIDHashAndClockToInsert(t *testing.T) {
	t.Parallel()
	fs := &fakeIngestStore{inserted: true}
	in := goodArticle()
	if _, err := newIngestService(fs).Ingest(context.Background(), in); err != nil {
		t.Fatal(err)
	}
	if fs.gotID != "new-id" || fs.gotHash != domain.ContentHash(in.Content) || !fs.gotCreatedAt.Equal(ingestNow) {
		t.Errorf("InsertNews got id %q hash %q createdAt %v", fs.gotID, fs.gotHash, fs.gotCreatedAt)
	}
	if diff := cmp.Diff(in, fs.gotArticle); diff != "" {
		t.Errorf("InsertNews article (-want +got):\n%s", diff)
	}
}

func TestNewNewsGeneratesUUIDv4(t *testing.T) {
	t.Parallel()
	n := NewNews(nil, nil, 7)
	a, b := n.newID(), n.newID()
	if len(a) != 36 || a[14] != '4' || a == b {
		t.Errorf("newID() = %q, %q; want two distinct UUIDv4 strings", a, b)
	}
}
