//go:build integration

package service

import (
	"context"
	"errors"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/store"
)

// Ingest on the real database (D-226): dedupe order, the normalised hash and
// the two race proofs. No DB mocks: the fake store in news_ingest_test.go only
// checks call order.

var ingestClock = clock.Fixed{T: time.Date(2026, 6, 22, 3, 0, 0, 123456000, time.UTC)}

// ingestDB resets the schema, applies the real migrations and opens the app
// pool (MaxConns 4), as main does. Integration tests share one database, so
// they never run in parallel (D-099).
func ingestDB(t *testing.T) (*store.Store, *pgx.Conn) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL is not set; run `make test-integration` (see README)")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(context.Background()) })
	if _, err := conn.Exec(ctx, `DROP TABLE IF EXISTS sector_performance, market_snapshot, theme_articles, themes, daily_briefs, ai_analyses, news_items, goose_db_version CASCADE`); err != nil {
		t.Fatal(err)
	}
	m, err := store.NewMigrator(url)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	_ = m.Close()
	db, err := store.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db, conn
}

func article(url, content string) domain.NewArticle {
	return domain.NewArticle{
		Headline: "ธปท. คงดอกเบี้ย", Source: "Bangkok Post", SourceURL: url, Content: content,
		Category: domain.CategoryGlobalRates, PublishedAt: time.Date(2026, 6, 21, 9, 0, 0, 0, time.UTC),
	}
}

func countNews(t *testing.T, conn *pgx.Conn) int {
	t.Helper()
	var n int
	if err := conn.QueryRow(context.Background(), `SELECT count(*) FROM news_items`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mustIngest(t *testing.T, n *News, a domain.NewArticle) domain.IngestResult {
	t.Helper()
	res, err := n.Ingest(context.Background(), a)
	if err != nil {
		t.Fatalf("Ingest(%s) = %v", a.SourceURL, err)
	}
	return res
}

func TestIngestDedupeWithDatabase(t *testing.T) {
	t.Run("same url again is a duplicate with the same id (retry)", func(t *testing.T) {
		db, conn := ingestDB(t)
		n := NewNews(db, ingestClock, 7)
		first := mustIngest(t, n, article("https://x.test/a", "Fed holds rates"))
		if first.Status != domain.IngestCreated || first.MatchedBy != "" {
			t.Fatalf("first = %+v, want created", first)
		}
		again := mustIngest(t, n, article("https://x.test/a", "Fed holds rates"))
		want := domain.IngestResult{ID: first.ID, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL}
		if again != want {
			t.Errorf("second = %+v, want %+v", again, want)
		}
		if c := countNews(t, conn); c != 1 {
			t.Errorf("rows = %d, want 1", c)
		}
	})

	t.Run("new url, same text in other markup, case and spacing: duplicate by content_hash (D-049)", func(t *testing.T) {
		db, conn := ingestDB(t)
		n := NewNews(db, ingestClock, 7)
		first := mustIngest(t, n, article("https://x.test/a", "Fed holds rates"))
		again := mustIngest(t, n, article("https://y.test/b", "<p>FED</p>\n<p>holds&nbsp;  Rates</p>"))
		want := domain.IngestResult{ID: first.ID, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedByContentHash}
		if again != want {
			t.Errorf("markup variant = %+v, want %+v", again, want)
		}
		if c := countNews(t, conn); c != 1 {
			t.Errorf("rows = %d, want 1", c)
		}
	})

	t.Run("url match wins over a hash match of another row (D-062)", func(t *testing.T) {
		db, _ := ingestDB(t)
		n := NewNews(db, ingestClock, 7)
		a := mustIngest(t, n, article("https://x.test/a", "text of a"))
		mustIngest(t, n, article("https://x.test/b", "text of b"))
		got := mustIngest(t, n, article("https://x.test/a", "text of b"))
		want := domain.IngestResult{ID: a.ID, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL}
		if got != want {
			t.Errorf("got %+v, want the url row %+v", got, want)
		}
	})

	t.Run("a duplicate never changes the stored row", func(t *testing.T) {
		db, conn := ingestDB(t)
		n := NewNews(db, ingestClock, 7)
		mustIngest(t, n, article("https://x.test/a", "original"))
		changed := article("https://x.test/a", "changed")
		changed.Headline = "changed headline"
		mustIngest(t, n, changed)
		var headline, content string
		if err := conn.QueryRow(context.Background(), `SELECT headline, content FROM news_items`).Scan(&headline, &content); err != nil {
			t.Fatal(err)
		}
		if headline != "ธปท. คงดอกเบี้ย" || content != "original" {
			t.Errorf("stored row changed to %q / %q", headline, content)
		}
	})
}

// racingStore runs a competing ingest of the same article to completion, on
// its own connection and transaction, after the outer ingest's lookups missed
// and before its insert: the deterministic version of the race.
type racingStore struct {
	*store.Store
	rival       *News
	once        sync.Once
	rivalResult domain.IngestResult
	rivalErr    error
}

func (r *racingStore) InsertNews(ctx context.Context, tx store.Tx, id string, a domain.NewArticle, hash string, createdAt time.Time) (bool, error) {
	r.once.Do(func() { r.rivalResult, r.rivalErr = r.rival.Ingest(ctx, a) })
	return r.Store.InsertNews(ctx, tx, id, a, hash, createdAt)
}

func TestIngestLostRaceReadsTheWinner(t *testing.T) {
	db, conn := ingestDB(t)
	rs := &racingStore{Store: db, rival: NewNews(db, ingestClock, 7)}
	n := NewNews(rs, ingestClock, 7)

	got, err := n.Ingest(context.Background(), article("https://x.test/race", "same story"))
	if err != nil {
		t.Fatalf("outer Ingest = %v", err)
	}
	if rs.rivalErr != nil || rs.rivalResult.Status != domain.IngestCreated {
		t.Fatalf("rival = %+v, %v; want created", rs.rivalResult, rs.rivalErr)
	}
	want := domain.IngestResult{ID: rs.rivalResult.ID, Status: domain.IngestDuplicate, MatchedBy: domain.MatchedBySourceURL}
	if got != want {
		t.Errorf("outer = %+v, want the winner %+v", got, want)
	}
	if c := countNews(t, conn); c != 1 {
		t.Errorf("rows = %d, want 1", c)
	}
}

// Four ingests of one article released together (run with -race, pool
// MaxConns 4): exactly one created, the rest duplicates of it, one row.
func TestIngestConcurrentSameArticle(t *testing.T) {
	db, conn := ingestDB(t)
	n := NewNews(db, ingestClock, 7)
	const workers = 4
	start := make(chan struct{})
	results := make([]domain.IngestResult, workers)
	errs := make([]error, workers)
	var wg sync.WaitGroup
	for i := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results[i], errs[i] = n.Ingest(context.Background(), article("https://x.test/same", "<p>Same story</p>"))
		}()
	}
	close(start)
	wg.Wait()

	created, dup := 0, 0
	ids := map[string]bool{}
	for i := range workers {
		if errs[i] != nil {
			t.Fatalf("worker %d: %v", i, errs[i])
		}
		ids[results[i].ID] = true
		switch results[i].Status {
		case domain.IngestCreated:
			created++
		case domain.IngestDuplicate:
			dup++
		}
	}
	if created != 1 || dup != workers-1 || len(ids) != 1 {
		t.Errorf("results = %+v, want 1 created and %d duplicates, all one id", results, workers-1)
	}
	if c := countNews(t, conn); c != 1 {
		t.Errorf("rows = %d, want 1", c)
	}
}

// AI disabled (before Epic 6): a created article writes only its row, with
// the column defaults and the caller's content byte for byte.
func TestIngestCreatedWritesOnlyTheArticle(t *testing.T) {
	db, conn := ingestDB(t)
	n := NewNews(db, ingestClock, 7)
	content := "  <p>Fed&nbsp;Holds</p>\n\tRates  "
	res := mustIngest(t, n, article("https://x.test/a", content))

	ctx := context.Background()
	var (
		stored, impacts string
		tracked         bool
		created         time.Time
		analyses        int
	)
	err := conn.QueryRow(ctx, `SELECT content, stock_impacts::text, analysis_tracked, created_at FROM news_items WHERE id = $1`, res.ID).
		Scan(&stored, &impacts, &tracked, &created)
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.QueryRow(ctx, `SELECT count(*) FROM ai_analyses`).Scan(&analyses); err != nil {
		t.Fatal(err)
	}
	if stored != content {
		t.Errorf("content = %q, want the input verbatim %q", stored, content)
	}
	if impacts != "[]" || tracked || analyses != 0 {
		t.Errorf("stock_impacts %s, analysis_tracked %v, analyses %d; want [], false, 0", impacts, tracked, analyses)
	}
	if want := ingestClock.T.Truncate(time.Microsecond); !created.Equal(want) {
		t.Errorf("created_at = %v, want the clock instant %v", created, want)
	}

	// DW-39: the database refuses a non-array stock_impacts.
	_, err = conn.Exec(ctx, `UPDATE news_items SET stock_impacts = '{}' WHERE id = $1`, res.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "ck_news_items_stock_impacts_array" {
		t.Errorf("UPDATE stock_impacts = '{}': %v, want ck_news_items_stock_impacts_array", err)
	}
}
