package main

import (
	"bytes"
	"context"
	"strings"
	"testing"
)

func TestRunFailsOnInvalidConfig(t *testing.T) {
	t.Setenv("PORT", "abc")
	var out bytes.Buffer
	err := run(context.Background(), nil, &out)
	if err == nil {
		t.Fatal("run() error = nil, want an error naming PORT")
	}
	if !strings.Contains(err.Error(), "PORT") {
		t.Errorf("run() error = %q, want it to name PORT", err)
	}
}

func TestRunRejectsUnknownArguments(t *testing.T) {
	t.Setenv("PORT", "abc") // proves the arguments are checked before the config
	for _, args := range [][]string{{"migrate"}, {"migrate", "down"}, {"serve"}, {"migrate", "up", "now"}, {""}, {"migrate up"}} {
		err := run(context.Background(), args, &bytes.Buffer{})
		if err == nil || err.Error() != usage {
			t.Errorf("run(%q) error = %v, want %q", args, err, usage)
		}
	}
}

func TestRunNeedsTheDatabaseURLs(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("DATABASE_URL", "")
	t.Setenv("DATABASE_URL_DIRECT", "postgres://ask@127.0.0.1:1/ask")
	err := run(context.Background(), nil, &bytes.Buffer{})
	if err == nil || err.Error() != "config: DATABASE_URL: required, not set" {
		t.Errorf("run() error = %v, want the DATABASE_URL config error", err)
	}
}

// A broken connection string stops the boot before the port is opened, and
// the error names the variable without echoing its value (DW-2).
func TestRunFailsOnUnparseableDatabaseURLs(t *testing.T) {
	const bad = "postgres://ask:s3cret@db.example:notaport/ask"
	const good = "postgres://ask@127.0.0.1:1/ask"
	tests := []struct {
		name, pooled, direct, args, migrateOnStart, wantVar string
	}{
		// MIGRATE_ON_START=false: once migrations are embedded (Story 2.3a), boot
		// would otherwise try to connect to the direct URL before parsing the pooled one.
		{"pooled", bad, good, "", "false", "DATABASE_URL"},
		{"direct, at boot", good, bad, "", "", "DATABASE_URL_DIRECT"},
		{"direct, migrate up", good, bad, "migrate up", "", "DATABASE_URL_DIRECT"},
		{"direct, migrate status", good, bad, "migrate status", "", "DATABASE_URL_DIRECT"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PORT", "")
			t.Setenv("LOG_LEVEL", "")
			t.Setenv("ALLOWED_ORIGINS", "")
			t.Setenv("MIGRATE_ON_START", tc.migrateOnStart)
			t.Setenv("DATABASE_URL", tc.pooled)
			t.Setenv("DATABASE_URL_DIRECT", tc.direct)
			var out bytes.Buffer
			err := run(context.Background(), strings.Fields(tc.args), &out)
			if err == nil {
				t.Fatal("run() error = nil, want an invalid connection string error")
			}
			want := "store: " + tc.wantVar + ": invalid connection string (value not shown)"
			if err.Error() != want {
				t.Errorf("run() error = %q, want %q", err, want)
			}
			if strings.Contains(out.String()+err.Error(), "s3cret") {
				t.Errorf("the password leaked into the error or the log:\n%v\n%s", err, out.String())
			}
			if strings.Contains(out.String(), "http server started") {
				t.Error("the server started listening despite the bad URL")
			}
		})
	}
}

// DW-28: with migrations embedded, boot connects to DATABASE_URL_DIRECT first;
// when nothing answers there, run fails before the port is opened and the
// error does not carry the password. Port 1 refuses at once, no database needed.
func TestRunStopsWhenMigrationsCannotConnect(t *testing.T) {
	t.Setenv("PORT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("ALLOWED_ORIGINS", "")
	t.Setenv("MIGRATE_ON_START", "")
	t.Setenv("SEED_DEMO_DATA", "")
	t.Setenv("NEWS_RETENTION_DAYS", "")
	t.Setenv("DATABASE_URL", "postgres://ask@127.0.0.1:1/ask?sslmode=disable")
	t.Setenv("DATABASE_URL_DIRECT", "postgres://ask:s3cret@127.0.0.1:1/ask?sslmode=disable")
	var out bytes.Buffer
	err := run(context.Background(), nil, &out)
	if err == nil || !strings.HasPrefix(err.Error(), "store: migrate up: ") {
		t.Fatalf("run() error = %v, want a migrate up error", err)
	}
	if strings.Contains(err.Error()+out.String(), "s3cret") {
		t.Errorf("the password leaked:\n%v\n%s", err, out.String())
	}
	if strings.Contains(out.String(), "http server started") || strings.Contains(out.String(), "migrations applied") {
		t.Errorf("boot went past the migrations:\n%s", out.String())
	}
}
