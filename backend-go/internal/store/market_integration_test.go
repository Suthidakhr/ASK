//go:build integration

package store

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

const insertSector = `INSERT INTO sector_performance (sector_name, change_pct, direction, top_article_id, updated_at, position)
VALUES ($1, $2, $3, NULL, '2026-06-22T02:45:00Z', 0)`

// AC 1: the database refuses what the widgets must not show, by named constraint.
func TestMarketConstraints(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	tests := []struct {
		name, sql      string
		args           []any
		wantConstraint string
	}{
		{"second snapshot row", `INSERT INTO market_snapshot (id, payload, snapshot_at) VALUES (2, '{}', now())`, nil, "ck_market_snapshot_single_row"},
		{"unknown direction", insertSector, []any{"a", 1.0, "up"}, "ck_sector_performance_direction"},
		{"NaN", insertSector, []any{"b", math.NaN(), "neutral"}, "ck_sector_performance_change_pct_finite"},
		{"+Infinity", insertSector, []any{"c", math.Inf(1), "positive"}, "ck_sector_performance_change_pct_finite"},
		{"-Infinity", insertSector, []any{"d", math.Inf(-1), "negative"}, "ck_sector_performance_change_pct_finite"},
		{"positive with a fall", insertSector, []any{"e", -0.01, "positive"}, "ck_sector_performance_direction_sign"},
		{"negative with a rise", insertSector, []any{"f", 0.01, "negative"}, "ck_sector_performance_direction_sign"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var pgErr *pgconn.PgError
			_, err := s.pool.Exec(ctx, tc.sql, tc.args...)
			if !errors.As(err, &pgErr) || pgErr.ConstraintName != tc.wantConstraint {
				t.Errorf("error = %v, want constraint %s", err, tc.wantConstraint)
			}
		})
	}
	// Accepted: neutral with either sign, zero with any direction, a NULL top article.
	for i, row := range []struct {
		pct float64
		dir string
	}{{-0.08, "neutral"}, {2.5, "neutral"}, {0, "positive"}, {0, "negative"}, {0, "neutral"}} {
		if _, err := s.pool.Exec(ctx, insertSector, string(rune('p'+i)), row.pct, row.dir); err != nil {
			t.Errorf("%v %s refused: %v", row.pct, row.dir, err)
		}
	}
	if _, err := s.pool.Exec(ctx, `INSERT INTO market_snapshot (id, payload, snapshot_at) VALUES (1, '{}', now())`); err != nil {
		t.Errorf("row id 1 refused: %v", err)
	}
}

// AC 2: the seed writes v1's MARKET_SNAPSHOT_DATA with snapshot_at = now − 5 min;
// a second seed refreshes the single row.
func TestSeedDemoMarketSnapshot(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	if _, err := s.MarketSnapshot(ctx); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("empty table: error = %v, want ErrNotFound", err)
	}
	if err := s.SeedDemo(ctx, frozenNow); err != nil {
		t.Fatal(err)
	}
	later := frozenNow.Add(time.Hour)
	if err := s.SeedDemo(ctx, later); err != nil {
		t.Fatal(err)
	}
	if n := countRows(t, s, "market_snapshot"); n != 1 {
		t.Fatalf("%d snapshot rows after two seeds, want 1", n)
	}
	if n := countRows(t, s, "sector_performance"); n != 0 {
		t.Errorf("the seed wrote %d sector rows; v1 seeded none", n)
	}
	got, err := s.MarketSnapshot(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := demoSnapshot()
	want.SnapshotAt = later.Add(-5 * time.Minute)
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("snapshot (-want +got):\n%s", diff)
	}
	if got.SnapshotAt.Location() != time.UTC {
		t.Errorf("snapshot_at in %v, want UTC", got.SnapshotAt.Location())
	}
	if len(got.Indices) != 6 || len(got.Tickers) != 10 || got.Indices[3].Value != 38947 || got.Tickers[9].Symbol != "USD/THB" {
		t.Errorf("not v1's MARKET_SNAPSHOT_DATA: %+v", got)
	}
}

// AC 3: the read path refuses a stored payload that does not decode or that
// fails domain validation, instead of serving it.
func TestMarketSnapshotReadRejectsBadPayloads(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	for _, payload := range []string{
		`{"indices":[{"name":"x","value":1e400,"change_pct":0.1,"direction":"positive"}],"tickers":[],"market_open":true}`,
		`{"indices":[],"tickers":[{"symbol":"x","price":1,"change_pct":-0.1,"direction":"positive"}],"market_open":true}`,
		`{"indices":[],"tickers":[{"symbol":"x","price":1,"change_pct":0.1,"direction":"up"}],"market_open":true}`,
		`{"indices":[],"tickers":[],"market_open":true,"extra":1}`,
		`{"indices":[],"tickers":[]}`,
		`{"indices":null,"tickers":[],"market_open":false}`,
		// A missing or null item key must not be served as 0 or "".
		`{"indices":[{"name":"x","change_pct":0.1,"direction":"positive"}],"tickers":[],"market_open":true}`,
		`{"indices":[],"tickers":[{"symbol":"x","price":null,"change_pct":0.1,"direction":"positive"}],"market_open":true}`,
		`{"indices":[],"tickers":[{"price":1,"change_pct":0.1,"direction":"positive"}],"market_open":true}`,
		`{"indices":[],"tickers":[{"symbol":"x","price":1,"direction":"neutral"}],"market_open":true}`,
		`{"indices":[],"tickers":[{"symbol":"x","price":1,"change_pct":0.1}],"market_open":true}`,
		`{"indices":[{"name":"x","value":1,"price":1,"change_pct":0.1,"direction":"positive"}],"tickers":[],"market_open":true}`,
		`{"indices":[null],"tickers":[],"market_open":true}`,
		`[]`,
	} {
		exec(t, s, `DELETE FROM market_snapshot`)
		if _, err := s.pool.Exec(ctx, `INSERT INTO market_snapshot (id, payload, snapshot_at) VALUES (1, $1::text::jsonb, now())`, payload); err != nil {
			t.Fatal(err)
		}
		if _, err := s.MarketSnapshot(ctx); err == nil || errors.Is(err, domain.ErrNotFound) {
			t.Errorf("payload %s: error = %v, want a read error", payload, err)
		}
	}
}

// AC 3: the write path refuses non-finite numbers and bad directions before SQL.
func TestEncodeSnapshotRejectsBadValues(t *testing.T) {
	for _, mutate := range []func(*domain.MarketSnapshot){
		func(s *domain.MarketSnapshot) { s.Indices[0].Value = math.NaN() },
		func(s *domain.MarketSnapshot) { s.Tickers[0].ChangePct = math.Inf(1) },
		func(s *domain.MarketSnapshot) { s.Tickers[1].Direction = domain.DirectionPositive }, // PTT −0.76
	} {
		snap := demoSnapshot()
		mutate(&snap)
		if _, err := encodeSnapshot(snap); err == nil {
			t.Errorf("encodeSnapshot accepted %+v", snap)
		}
	}
}

func TestListSectorPerformance(t *testing.T) {
	s := migratedStore(t)
	ctx := context.Background()
	got, err := s.ListSectorPerformance(ctx)
	if err != nil || got == nil || len(got) != 0 {
		t.Fatalf("empty table: %#v, %v; want a non-nil empty list", got, err)
	}
	top := "news-002"
	at := time.Date(2026, 6, 22, 9, 45, 0, 0, time.FixedZone("ICT", 7*3600))
	want := []domain.SectorPerformance{
		{SectorName: "พลังงาน", ChangePct: 1.25, Direction: domain.DirectionPositive, TopArticleID: &top, UpdatedAt: at.UTC()},
		{SectorName: "ธนาคาร", ChangePct: -0.4, Direction: domain.DirectionNegative, UpdatedAt: at.UTC()},
		{SectorName: "เทคโนโลยี", ChangePct: 0, Direction: domain.DirectionNeutral, UpdatedAt: at.UTC()},
	}
	in := make([]domain.SectorPerformance, len(want))
	copy(in, want)
	in[0].UpdatedAt = at // stored as an instant, read back in UTC
	if err := s.InsertSectorsForTest(ctx, in); err != nil {
		t.Fatal(err)
	}
	got, err = s.ListSectorPerformance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("sectors in insert order (-want +got):\n%s", diff)
	}
	if got[0].UpdatedAt.Location() != time.UTC {
		t.Errorf("updated_at in %v, want UTC", got[0].UpdatedAt.Location())
	}

	// position ties fall back to sector_name in code-point order (COLLATE "C"),
	// whatever the database's default collation: the local en_US.utf8 would put
	// "banking" first and order the Thai names เ < ธ < พ.
	exec(t, s, `DELETE FROM sector_performance`)
	for _, name := range []string{"พลังงาน", "Energy", "เทคโนโลยี", "banking", "ธนาคาร"} {
		if _, err := s.pool.Exec(ctx, insertSector, name, 0.0, "neutral"); err != nil {
			t.Fatal(err)
		}
	}
	got, err = s.ListSectorPerformance(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, sp := range got {
		names = append(names, sp.SectorName)
	}
	if diff := cmp.Diff([]string{"Energy", "banking", "ธนาคาร", "พลังงาน", "เทคโนโลยี"}, names); diff != "" {
		t.Errorf("tie order (-want +got):\n%s", diff)
	}

	// The helper validates before SQL and writes all rows or none.
	exec(t, s, `DELETE FROM sector_performance`)
	bad := []domain.SectorPerformance{want[0], {SectorName: "x", ChangePct: math.NaN(), Direction: domain.DirectionNeutral, UpdatedAt: at}}
	if err := s.InsertSectorsForTest(ctx, bad); err == nil {
		t.Error("InsertSectorsForTest accepted NaN")
	}
	dup := []domain.SectorPerformance{want[0], want[0]}
	var pgErr *pgconn.PgError
	if err := s.InsertSectorsForTest(ctx, dup); !errors.As(err, &pgErr) || pgErr.ConstraintName != "sector_performance_pkey" {
		t.Errorf("duplicate sector: error = %v, want sector_performance_pkey", err)
	}
	if n := countRows(t, s, "sector_performance"); n != 0 {
		t.Errorf("a refused list left %d rows (one transaction)", n)
	}
}
