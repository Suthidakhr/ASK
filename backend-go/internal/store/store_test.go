package store

import (
	"context"
	"io/fs"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/jackc/pgx/v5"
)

func TestPoolConfigUsesTheFreeTierLimits(t *testing.T) {
	t.Parallel()
	cfg, err := poolConfig("postgres://ask:ask@db.example:5432/ask?sslmode=disable")
	if err != nil {
		t.Fatal(err)
	}
	if cfg.MaxConns != 4 || cfg.MinConns != 0 || cfg.MaxConnIdleTime != time.Minute {
		t.Errorf("pool limits = max %d, min %d, idle %v; want 4, 0, 1m", cfg.MaxConns, cfg.MinConns, cfg.MaxConnIdleTime)
	}
	if cfg.ConnConfig.ConnectTimeout != 10*time.Second {
		t.Errorf("connect timeout = %v, want 10s", cfg.ConnConfig.ConnectTimeout)
	}
	if cfg.ConnConfig.DefaultQueryExecMode != pgx.QueryExecModeExec {
		t.Errorf("exec mode = %v, want QueryExecModeExec (D-100)", cfg.ConnConfig.DefaultQueryExecMode)
	}
}

// The URL values carry passwords; no error may repeat them (DW-2).
func TestInvalidURLsAreNotEchoed(t *testing.T) {
	t.Parallel()
	const bad = "postgres://ask:s3cret@db.example:notaport/ask"
	_, err := poolConfig(bad)
	if err == nil || err.Error() != "store: DATABASE_URL: invalid connection string (value not shown)" {
		t.Errorf("poolConfig error = %v", err)
	}
	_, err = newMigrator(bad, os.DirFS("testdata/migrations"))
	if err == nil || err.Error() != "store: DATABASE_URL_DIRECT: invalid connection string (value not shown)" {
		t.Errorf("newMigrator error = %v", err)
	}
}

// Nothing listens on port 1: Up fails with a connect error that names the
// user and database but not the password.
func TestMigrateUpOnUnreachableDatabase(t *testing.T) {
	t.Parallel()
	m, err := newMigrator("postgres://ask:s3cret@127.0.0.1:1/ask?sslmode=disable", os.DirFS("testdata/migrations"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = m.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_, _, err = m.Up(ctx)
	if err == nil {
		t.Fatal("Up() error = nil, want a connect error")
	}
	if !strings.HasPrefix(err.Error(), "store: migrate up: ") || strings.Contains(err.Error(), "s3cret") {
		t.Errorf("Up() error = %q", err)
	}
}

// goose silently ignores a file without a numeric prefix, so a misnamed
// migration would never run (DW-28). Every embedded file must be named
// NNNNN_<verb>_<object>.sql, with versions contiguous from 1.
func TestEmbeddedMigrationFileNames(t *testing.T) {
	t.Parallel()
	entries, err := fs.ReadDir(embeddedMigrations, "migrations")
	if err != nil {
		t.Fatal(err)
	}
	want := 1
	for _, e := range entries {
		name := e.Name()
		if name == "README.md" {
			continue
		}
		m := migrationNameRe.FindStringSubmatch(name)
		if e.IsDir() || m == nil {
			t.Errorf("migrations/%s: want NNNNN_<verb>_<object>.sql (lowercase snake_case)", name)
			continue
		}
		if v, _ := strconv.Atoi(m[1]); v != want {
			t.Errorf("migrations/%s: version %d, want %d (contiguous from 1)", name, v, want)
		}
		want++
	}
	if want == 1 {
		t.Error("no migration embedded")
	}
}

var migrationNameRe = regexp.MustCompile(`^(\d{5})_[a-z]+(_[a-z0-9]+)+\.sql$`)

func TestMigrationNameRule(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{
		"00001_create_news_items.sql": true,
		"00012_add_x_y.sql":           true,
		"create_news_items.sql":       false,
		"1_create_news_items.sql":     false,
		"00001_Create_news.sql":       false,
		"00001_create.sql":            false,
		"00001_create_news.SQL":       false,
		"00001_create_news.sql.bak":   false,
	} {
		if got := migrationNameRe.MatchString(name); got != ok {
			t.Errorf("%s: match = %v, want %v", name, got, ok)
		}
	}
}

// An empty migration folder is a broken build now, not a silent no-op (DW-28).
func TestEmptyMigrationSetIsAnError(t *testing.T) {
	t.Parallel()
	_, err := newMigrator("postgres://ask:ask@127.0.0.1:1/ask?sslmode=disable", fstest.MapFS{"README.md": {Data: []byte("x")}})
	if err == nil || !strings.HasPrefix(err.Error(), "store: migrations: ") {
		t.Errorf("newMigrator(empty) error = %v, want a migrations error", err)
	}
}
