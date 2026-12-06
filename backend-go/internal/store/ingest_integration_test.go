//go:build integration

package store

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

func ingestArticle(url, content string) domain.NewArticle {
	return domain.NewArticle{
		Headline: "h", Source: "S", SourceURL: url, Content: content,
		Category: domain.CategoryEnergy, PublishedAt: frozenNow,
	}
}

// The ingest queries on their own: lookups answer ErrNotFound for no row, and
// an insert that conflicts on any unique key reports false without an error,
// leaving the transaction usable.
func TestIngestQueries(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	first := ingestArticle("https://x.test/a", "<p>Alpha</p>")
	err := s.WithTx(ctx, func(tx Tx) error {
		if _, err := s.NewsIDBySourceURL(ctx, tx, first.SourceURL); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("NewsIDBySourceURL on an empty table = %v, want ErrNotFound", err)
		}
		if _, err := s.NewsIDByContentHash(ctx, tx, domain.ContentHash(first.Content)); !errors.Is(err, domain.ErrNotFound) {
			t.Errorf("NewsIDByContentHash on an empty table = %v, want ErrNotFound", err)
		}
		inserted, err := s.InsertNews(ctx, tx, "id-a", first, domain.ContentHash(first.Content), frozenNow)
		if err != nil || !inserted {
			t.Fatalf("InsertNews = %v, %v; want true, nil", inserted, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	conflicts := []struct {
		name, id string
		a        domain.NewArticle
	}{
		{"same id", "id-a", ingestArticle("https://x.test/other", "other text")},
		{"same source_url", "id-b", ingestArticle(first.SourceURL, "other text")},
		{"same content_hash", "id-c", ingestArticle("https://x.test/c", "ALPHA")},
	}
	for _, tc := range conflicts {
		t.Run(tc.name, func(t *testing.T) {
			err := s.WithTx(ctx, func(tx Tx) error {
				inserted, err := s.InsertNews(ctx, tx, tc.id, tc.a, domain.ContentHash(tc.a.Content), frozenNow)
				if err != nil || inserted {
					t.Errorf("InsertNews = %v, %v; want false, nil", inserted, err)
				}
				// The transaction is still usable after DO NOTHING.
				id, err := s.NewsIDBySourceURL(ctx, tx, first.SourceURL)
				if err != nil || id != "id-a" {
					t.Errorf("lookup after the conflict = %q, %v; want id-a", id, err)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
		})
	}
	if n := countRows(t, s, "news_items"); n != 1 {
		t.Errorf("news_items rows = %d, want 1", n)
	}

	var impacts string
	var tracked bool
	var created time.Time
	if err := s.pool.QueryRow(ctx, `SELECT stock_impacts::text, analysis_tracked, created_at FROM news_items WHERE id = 'id-a'`).Scan(&impacts, &tracked, &created); err != nil {
		t.Fatal(err)
	}
	if impacts != "[]" || tracked || !created.Equal(frozenNow) {
		t.Errorf("stored row: stock_impacts %s, analysis_tracked %v, created_at %v; want [], false, %v", impacts, tracked, created, frozenNow)
	}
}

// DW-35: the seed stores the normalised hash, so ingest dedupe by content
// finds seed articles.
func TestSeedStoresNormalisedHash(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	rows, err := s.pool.Query(ctx, `SELECT id, content, content_hash FROM news_items ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	n := 0
	for rows.Next() {
		var id, content, hash string
		if err := rows.Scan(&id, &content, &hash); err != nil {
			t.Fatal(err)
		}
		n++
		if hash != domain.ContentHash(content) {
			t.Errorf("%s: content_hash %s, want domain.ContentHash(content) %s", id, hash, domain.ContentHash(content))
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if n == 0 {
		t.Fatal("no seed rows")
	}
}
