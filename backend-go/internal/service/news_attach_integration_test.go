//go:build integration

package service

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// Attach on the real database (D-236, D-237, D-244): row values, the
// replacement of a worker row, empty lists and the "exactly one attached"
// proofs. ingestDB (news_integration_test.go) resets and migrates.

type analysisRow struct {
	Summary            string
	Sectors, Stocks    []string
	Sentiment          string
	AnalysisAt         time.Time
	Source             string
	Model, Prompt      *string
	Truncated          bool
	OriginalChars      *int32
	CreatedAt, Updated time.Time
}

func readAnalysis(ctx context.Context, t *testing.T, conn *pgx.Conn, id string) analysisRow {
	t.Helper()
	var r analysisRow
	err := conn.QueryRow(ctx, `
		SELECT summary, affected_sectors, affected_stocks, sentiment, analysis_at, source,
		       model, prompt_version, input_truncated, input_original_chars, created_at, updated_at
		FROM ai_analyses WHERE news_id = $1`, id).
		Scan(&r.Summary, &r.Sectors, &r.Stocks, &r.Sentiment, &r.AnalysisAt, &r.Source,
			&r.Model, &r.Prompt, &r.Truncated, &r.OriginalChars, &r.CreatedAt, &r.Updated)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func countAnalyses(ctx context.Context, t *testing.T, conn *pgx.Conn) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_analyses`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func analysisFor(summary string, sentiment domain.Sentiment) domain.AIAnalysis {
	return domain.AIAnalysis{
		Summary:         summary,
		AffectedSectors: []string{"Banking", "Finance", "ธนาคาร"},
		AffectedStocks:  []string{"SCB", "KBANK", "BBL", "KTB", "TTB"}, // order kept, not sorted
		Sentiment:       sentiment,
		AnalysisAt:      time.Date(2026, 6, 21, 16, 5, 0, 0, time.FixedZone("ICT", 7*3600)),
	}
}

func mustAttach(ctx context.Context, t *testing.T, n *News, id string, a domain.AIAnalysis) domain.AttachStatus {
	t.Helper()
	status, err := n.AttachAnalysis(ctx, id, a)
	if err != nil {
		t.Fatalf("AttachAnalysis(%s) = %v", id, err)
	}
	return status
}

func TestAttachWithDatabase(t *testing.T) {
	db, conn := ingestDB(t)
	first := clock.Fixed{T: time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)}
	later := clock.Fixed{T: first.T.Add(90 * time.Minute)}
	ctx := context.Background()
	id := mustIngest(t, NewNews(db, first, 7), article("https://x.test/a", "story")).ID

	var before string
	if err := conn.QueryRow(ctx, `SELECT row_to_json(n)::text FROM news_items n WHERE id = $1`, id).Scan(&before); err != nil {
		t.Fatal(err)
	}

	t.Run("unknown article: ErrNotFound, nothing written", func(t *testing.T) {
		_, err := NewNews(db, first, 7).AttachAnalysis(ctx, "does-not-exist", analysisFor("x", domain.SentimentNeutral))
		if !errors.Is(err, domain.ErrNotFound) {
			t.Fatalf("error = %v, want ErrNotFound", err)
		}
		if c := countAnalyses(ctx, t, conn); c != 0 {
			t.Errorf("analyses = %d, want 0", c)
		}
	})

	t.Run("first attach: attached, exact row", func(t *testing.T) {
		a := analysisFor("ครั้งแรก", domain.SentimentBullish)
		if got := mustAttach(ctx, t, NewNews(db, first, 7), id, a); got != domain.AttachAttached {
			t.Fatalf("status = %q, want attached", got)
		}
		want := analysisRow{
			Summary: a.Summary, Sectors: a.AffectedSectors, Stocks: a.AffectedStocks, Sentiment: "bullish",
			AnalysisAt: a.AnalysisAt, Source: "webhook", CreatedAt: first.T, Updated: first.T,
		}
		if diff := cmp.Diff(want, readAnalysis(ctx, t, conn, id)); diff != "" {
			t.Errorf("row (-want +got):\n%s", diff)
		}
	})

	t.Run("second attach: updated, values replaced, created_at kept", func(t *testing.T) {
		a := domain.AIAnalysis{Summary: "แก้ไข", AffectedSectors: []string{"Energy"}, AffectedStocks: []string{"PTT"},
			Sentiment: domain.SentimentBearish, AnalysisAt: time.Date(2026, 6, 22, 1, 0, 0, 0, time.UTC)}
		if got := mustAttach(ctx, t, NewNews(db, later, 7), id, a); got != domain.AttachUpdated {
			t.Fatalf("status = %q, want updated", got)
		}
		want := analysisRow{
			Summary: "แก้ไข", Sectors: []string{"Energy"}, Stocks: []string{"PTT"}, Sentiment: "bearish",
			AnalysisAt: a.AnalysisAt, Source: "webhook", CreatedAt: first.T, Updated: later.T,
		}
		if diff := cmp.Diff(want, readAnalysis(ctx, t, conn, id)); diff != "" {
			t.Errorf("row (-want +got):\n%s", diff)
		}
		if c := countAnalyses(ctx, t, conn); c != 1 {
			t.Errorf("analyses = %d, want 1", c)
		}
	})

	t.Run("same payload twice: one row, same values (NFR-R01)", func(t *testing.T) {
		n := NewNews(db, later, 7)
		a := analysisFor("ซ้ำ", domain.SentimentNeutral)
		mustAttach(ctx, t, n, id, a)
		r1 := readAnalysis(ctx, t, conn, id)
		if got := mustAttach(ctx, t, n, id, a); got != domain.AttachUpdated {
			t.Errorf("second delivery = %q, want updated", got)
		}
		if diff := cmp.Diff(r1, readAnalysis(ctx, t, conn, id)); diff != "" {
			t.Errorf("row changed (-first +second):\n%s", diff)
		}
		if c := countAnalyses(ctx, t, conn); c != 1 {
			t.Errorf("analyses = %d, want 1", c)
		}
	})

	t.Run("news_items row untouched", func(t *testing.T) {
		var after string
		if err := conn.QueryRow(ctx, `SELECT row_to_json(n)::text FROM news_items n WHERE id = $1`, id).Scan(&after); err != nil {
			t.Fatal(err)
		}
		if after != before {
			t.Errorf("news_items row changed:\nbefore %s\nafter  %s", before, after)
		}
	})
}

// The owner's correction replaces a worker analysis and marks it webhook, so
// the Epic 6 worker skips the article (D-237).
func TestAttachOverWorkerRow(t *testing.T) {
	db, conn := ingestDB(t)
	ctx := context.Background()
	id := mustIngest(t, NewNews(db, ingestClock, 7), article("https://x.test/w", "story")).ID
	_, err := conn.Exec(ctx, `
		INSERT INTO ai_analyses (news_id, summary, affected_sectors, affected_stocks, sentiment, analysis_at,
		                         source, model, prompt_version, input_truncated, input_original_chars, created_at, updated_at)
		VALUES ($1, 'by worker', '{Energy}', '{PTT}', 'bullish', '2026-06-21T09:00:00Z',
		        'worker', 'some-model', 'analysis-v1', true, 20000, '2026-06-21T09:00:00Z', '2026-06-21T09:00:00Z')`, id)
	if err != nil {
		t.Fatal(err)
	}

	a := analysisFor("by owner", domain.SentimentBearish)
	if got := mustAttach(context.Background(), t, NewNews(db, ingestClock, 7), id, a); got != domain.AttachUpdated {
		t.Fatalf("status = %q, want updated", got)
	}
	want := analysisRow{
		Summary: "by owner", Sectors: a.AffectedSectors, Stocks: a.AffectedStocks, Sentiment: "bearish",
		AnalysisAt: a.AnalysisAt, Source: "webhook",
		CreatedAt: time.Date(2026, 6, 21, 9, 0, 0, 0, time.UTC), Updated: ingestClock.T.Truncate(time.Microsecond),
	}
	if diff := cmp.Diff(want, readAnalysis(context.Background(), t, conn, id)); diff != "" {
		t.Errorf("row (-want +got):\n%s", diff)
	}
}

// Empty lists are valid (v1) and must reach the NOT NULL columns as '{}', not
// NULL; the read path gives them back as [].
func TestAttachEmptyLists(t *testing.T) {
	db, conn := ingestDB(t)
	n := NewNews(db, ingestClock, 7)
	id := mustIngest(t, n, article("https://x.test/e", "story")).ID
	a := domain.AIAnalysis{Summary: "s", Sentiment: domain.SentimentNeutral, AnalysisAt: ingestClock.T} // nil slices
	if got := mustAttach(context.Background(), t, n, id, a); got != domain.AttachAttached {
		t.Fatalf("status = %q", got)
	}
	var sectors, stocks string
	if err := conn.QueryRow(context.Background(), `SELECT affected_sectors::text, affected_stocks::text FROM ai_analyses WHERE news_id = $1`, id).Scan(&sectors, &stocks); err != nil {
		t.Fatal(err)
	}
	if sectors != "{}" || stocks != "{}" {
		t.Errorf("stored %s / %s, want {} / {}", sectors, stocks)
	}
	item, err := n.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if item.AIAnalysis == nil || item.AIAnalysis.AffectedSectors == nil || len(item.AIAnalysis.AffectedSectors) != 0 || len(item.AIAnalysis.AffectedStocks) != 0 {
		t.Errorf("read back %+v, want empty non-nil lists", item.AIAnalysis)
	}
}

// blockingRivalStore starts a second attach of the same article on its own
// connection right after the outer attach took the lock and read "no
// analysis", and waits until that rival is blocked on the row lock. The outer
// attach then writes and commits; the rival must wake up, see the committed
// analysis and report "updated". This is the deterministic proof that the
// check runs after the lock wait (D-244): with the check inside the locking
// statement, the rival would report "attached".
type blockingRivalStore struct {
	*store.Store
	conn        *pgx.Conn
	rival       *News
	rivalA      domain.AIAnalysis
	once        sync.Once
	done        chan struct{}
	rivalStatus domain.AttachStatus
	rivalErr    error
	waitErr     error
}

func (b *blockingRivalStore) LockNewsForAnalysis(ctx context.Context, tx store.Tx, id string) (bool, error) {
	had, err := b.Store.LockNewsForAnalysis(ctx, tx, id)
	b.once.Do(func() {
		go func() {
			defer close(b.done)
			b.rivalStatus, b.rivalErr = b.rival.AttachAnalysis(context.WithoutCancel(ctx), id, b.rivalA)
		}()
		b.waitErr = waitForLockWaiter(ctx, b.conn)
	})
	return had, err
}

// waitForLockWaiter polls until a backend waits on a lock: the observable
// condition, with a deadline (no fixed sleep).
func waitForLockWaiter(ctx context.Context, conn *pgx.Conn) error {
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var waiting int
		if err := conn.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND datname = current_database()`).Scan(&waiting); err != nil {
			return err
		}
		if waiting > 0 {
			return nil
		}
		time.Sleep(5 * time.Millisecond)
	}
	return errors.New("rival attach never blocked on the article lock")
}

func TestAttachWaitsForLockAndSeesCommittedAnalysis(t *testing.T) {
	db, conn := ingestDB(t)
	n := NewNews(db, ingestClock, 7)
	id := mustIngest(t, n, article("https://x.test/lock", "story")).ID

	b := &blockingRivalStore{
		Store: db, conn: conn, rival: NewNews(db, ingestClock, 7),
		rivalA: analysisFor("rival", domain.SentimentBearish), done: make(chan struct{}),
	}
	got, err := NewNews(b, ingestClock, 7).AttachAnalysis(context.Background(), id, analysisFor("outer", domain.SentimentBullish))
	<-b.done
	if b.waitErr != nil {
		t.Fatal(b.waitErr)
	}
	if err != nil || got != domain.AttachAttached {
		t.Fatalf("outer = %q, %v; want attached", got, err)
	}
	if b.rivalErr != nil || b.rivalStatus != domain.AttachUpdated {
		t.Errorf("rival = %q, %v; want updated (it waited for the outer commit)", b.rivalStatus, b.rivalErr)
	}
	if s := readAnalysis(context.Background(), t, conn, id).Summary; s != "rival" {
		t.Errorf("summary = %q, want the rival's (it wrote last)", s)
	}
	if c := countAnalyses(context.Background(), t, conn); c != 1 {
		t.Errorf("analyses = %d, want 1", c)
	}
}

// Four first deliveries released together (run with -race, pool MaxConns 4):
// exactly one attached, three updated, one row (NFR-R01).
func TestAttachConcurrentFirstDeliveries(t *testing.T) {
	db, conn := ingestDB(t)
	n := NewNews(db, ingestClock, 7)
	id := mustIngest(t, n, article("https://x.test/c", "story")).ID
	const workers = 4
	start := make(chan struct{})
	statuses := make([]domain.AttachStatus, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			statuses[i], errs[i] = n.AttachAnalysis(context.Background(), id, analysisFor("same", domain.SentimentNeutral))
		}()
	}
	close(start)
	wg.Wait()

	attached, updated := 0, 0
	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		switch statuses[i] {
		case domain.AttachAttached:
			attached++
		case domain.AttachUpdated:
			updated++
		}
	}
	if attached != 1 || updated != workers-1 {
		t.Errorf("statuses = %v, want 1 attached and %d updated", statuses, workers-1)
	}
	if c := countAnalyses(context.Background(), t, conn); c != 1 {
		t.Errorf("analyses = %d, want 1", c)
	}
}
