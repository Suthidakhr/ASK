package config

import (
	"bytes"
	"log/slog"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"
)

func lookupFrom(env map[string]string) func(string) (string, bool) {
	return func(key string) (string, bool) {
		v, ok := env[key]
		return v, ok
	}
}

// Built at runtime rather than as literals: these are fake values whose
// password must never appear in an error (gosec G101 flags URL literals with a password).
var (
	testDatabaseURL       = testURL("s3cret-pooled")
	testDatabaseURLDirect = testURL("s3cret-direct")
	// Throwaway test values, built at runtime for the same reason; never real tokens.
	testWebhookToken  = strings.Repeat("s3cret-wh-", 4)
	testInternalToken = strings.Repeat("s3cret-in-", 4)
)

func testURL(password string) string {
	u := url.URL{Scheme: "postgres", User: url.UserPassword("ask", password), Host: "db.example:5432", Path: "/ask"}
	return u.String()
}

// withDB returns env plus the two required database URLs, unless env sets them itself.
func withDB(env map[string]string) map[string]string {
	out := map[string]string{
		"DATABASE_URL":        testDatabaseURL,
		"DATABASE_URL_DIRECT": testDatabaseURLDirect,
	}
	for k, v := range env {
		out[k] = v
	}
	return out
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		env     map[string]string
		wantVar string
	}{
		{name: "port not a number", env: map[string]string{"PORT": "abc"}, wantVar: "PORT"},
		{name: "port zero", env: map[string]string{"PORT": "0"}, wantVar: "PORT"},
		{name: "port too large", env: map[string]string{"PORT": "70000"}, wantVar: "PORT"},
		{name: "port negative", env: map[string]string{"PORT": "-1"}, wantVar: "PORT"},
		{name: "unknown log level", env: map[string]string{"LOG_LEVEL": "verbose"}, wantVar: "LOG_LEVEL"},
		{name: "numeric log level", env: map[string]string{"LOG_LEVEL": "INFO+2"}, wantVar: "LOG_LEVEL"},
		{name: "origin wildcard", env: map[string]string{"ALLOWED_ORIGINS": "*"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin subdomain wildcard", env: map[string]string{"ALLOWED_ORIGINS": "https://*.example.com"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin trailing slash", env: map[string]string{"ALLOWED_ORIGINS": "http://localhost:3000/"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin without scheme", env: map[string]string{"ALLOWED_ORIGINS": "localhost:3000"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with other scheme", env: map[string]string{"ALLOWED_ORIGINS": "ftp://x.example"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin without host", env: map[string]string{"ALLOWED_ORIGINS": "http://"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with path", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example/path"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with query", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example?x=1"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with fragment", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example#top"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with empty query", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example?"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with empty fragment", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example#"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with userinfo", env: map[string]string{"ALLOWED_ORIGINS": "http://user@a.example"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with empty port", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example:"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with empty host and port", env: map[string]string{"ALLOWED_ORIGINS": "http://:80"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with port out of range", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example:99999"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with port zero", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example:0"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with leading-zero port", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example:03000"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with default http port", env: map[string]string{"ALLOWED_ORIGINS": "http://a.example:80"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "origin with default https port", env: map[string]string{"ALLOWED_ORIGINS": "https://a.example:443"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "one bad origin among good ones", env: map[string]string{"ALLOWED_ORIGINS": "http://localhost:3000,http://a.example/"}, wantVar: "ALLOWED_ORIGINS"},
		{name: "database url missing", env: map[string]string{"DATABASE_URL_DIRECT": testDatabaseURLDirect}, wantVar: "DATABASE_URL"},
		{name: "database url blank", env: map[string]string{"DATABASE_URL": "  ", "DATABASE_URL_DIRECT": testDatabaseURLDirect}, wantVar: "DATABASE_URL"},
		{name: "direct database url missing", env: map[string]string{"DATABASE_URL": testDatabaseURL}, wantVar: "DATABASE_URL_DIRECT"},
		{name: "direct database url empty", env: map[string]string{"DATABASE_URL": testDatabaseURL, "DATABASE_URL_DIRECT": ""}, wantVar: "DATABASE_URL_DIRECT"},
		{name: "migrate on start not a bool", env: withDB(map[string]string{"MIGRATE_ON_START": "yes"}), wantVar: "MIGRATE_ON_START"},
		{name: "migrate on start numeric", env: withDB(map[string]string{"MIGRATE_ON_START": "1"}), wantVar: "MIGRATE_ON_START"},
		{name: "retention days zero", env: withDB(map[string]string{"NEWS_RETENTION_DAYS": "0"}), wantVar: "NEWS_RETENTION_DAYS"},
		{name: "retention days negative", env: withDB(map[string]string{"NEWS_RETENTION_DAYS": "-1"}), wantVar: "NEWS_RETENTION_DAYS"},
		{name: "retention days not a number", env: withDB(map[string]string{"NEWS_RETENTION_DAYS": "7d"}), wantVar: "NEWS_RETENTION_DAYS"},
		{name: "retention days too large", env: withDB(map[string]string{"NEWS_RETENTION_DAYS": "3651"}), wantVar: "NEWS_RETENTION_DAYS"},
		{name: "seed demo data not a bool", env: withDB(map[string]string{"SEED_DEMO_DATA": "yes"}), wantVar: "SEED_DEMO_DATA"},
		{name: "webhook token too short", env: withDB(map[string]string{"WEBHOOK_TOKEN": testWebhookToken[:31]}), wantVar: "WEBHOOK_TOKEN"},
		{name: "webhook token with a space", env: withDB(map[string]string{"WEBHOOK_TOKEN": testWebhookToken + " s3cret"}), wantVar: "WEBHOOK_TOKEN"},
		{name: "webhook token with a control character", env: withDB(map[string]string{"WEBHOOK_TOKEN": testWebhookToken + "\x01"}), wantVar: "WEBHOOK_TOKEN"},
		{name: "webhook token not ASCII", env: withDB(map[string]string{"WEBHOOK_TOKEN": testWebhookToken + "é"}), wantVar: "WEBHOOK_TOKEN"},
		{name: "internal token too short", env: withDB(map[string]string{"INTERNAL_TOKEN": "s3cret"}), wantVar: "INTERNAL_TOKEN"},
		{name: "internal token with a tab", env: withDB(map[string]string{"INTERNAL_TOKEN": testInternalToken + "\ts3cret"}), wantVar: "INTERNAL_TOKEN"},
		{name: "internal token equal to the webhook token", env: withDB(map[string]string{"WEBHOOK_TOKEN": testWebhookToken, "INTERNAL_TOKEN": testWebhookToken}), wantVar: "INTERNAL_TOKEN"},
		{name: "proxy header with a space", env: withDB(map[string]string{"TRUSTED_PROXY_HEADER": "Fly Client IP"}), wantVar: "TRUSTED_PROXY_HEADER"},
		{name: "proxy header with a colon", env: withDB(map[string]string{"TRUSTED_PROXY_HEADER": "X-Forwarded-For:"}), wantVar: "TRUSTED_PROXY_HEADER"},
		{name: "job max deferrals zero", env: withDB(map[string]string{"JOB_MAX_DEFERRALS": "0"}), wantVar: "JOB_MAX_DEFERRALS"},
		{name: "job max deferrals too large", env: withDB(map[string]string{"JOB_MAX_DEFERRALS": "1001"}), wantVar: "JOB_MAX_DEFERRALS"},
		{name: "job max deferrals not a number", env: withDB(map[string]string{"JOB_MAX_DEFERRALS": "abc"}), wantVar: "JOB_MAX_DEFERRALS"},
		{name: "analysis concurrency zero", env: withDB(map[string]string{"ANALYSIS_CONCURRENCY": "0"}), wantVar: "ANALYSIS_CONCURRENCY"},
		{name: "analysis concurrency too large", env: withDB(map[string]string{"ANALYSIS_CONCURRENCY": "5"}), wantVar: "ANALYSIS_CONCURRENCY"},
		{name: "analysis concurrency negative", env: withDB(map[string]string{"ANALYSIS_CONCURRENCY": "-1"}), wantVar: "ANALYSIS_CONCURRENCY"},
		{name: "analysis concurrency not a number", env: withDB(map[string]string{"ANALYSIS_CONCURRENCY": "abc"}), wantVar: "ANALYSIS_CONCURRENCY"},
		{name: "analysis concurrency fractional", env: withDB(map[string]string{"ANALYSIS_CONCURRENCY": "2.5"}), wantVar: "ANALYSIS_CONCURRENCY"},
		{name: "scheduler enabled not a bool", env: withDB(map[string]string{"SCHEDULER_ENABLED": "yes"}), wantVar: "SCHEDULER_ENABLED"},
		{name: "scheduler enabled numeric", env: withDB(map[string]string{"SCHEDULER_ENABLED": "1"}), wantVar: "SCHEDULER_ENABLED"},
		{name: "tick max jobs zero", env: withDB(map[string]string{"TICK_MAX_JOBS": "0"}), wantVar: "TICK_MAX_JOBS"},
		{name: "tick max jobs negative", env: withDB(map[string]string{"TICK_MAX_JOBS": "-1"}), wantVar: "TICK_MAX_JOBS"},
		{name: "tick max jobs too large", env: withDB(map[string]string{"TICK_MAX_JOBS": "1001"}), wantVar: "TICK_MAX_JOBS"},
		{name: "tick max jobs not a number", env: withDB(map[string]string{"TICK_MAX_JOBS": "abc"}), wantVar: "TICK_MAX_JOBS"},
		{name: "tick max seconds zero", env: withDB(map[string]string{"TICK_MAX_SECONDS": "0"}), wantVar: "TICK_MAX_SECONDS"},
		{name: "tick max seconds negative", env: withDB(map[string]string{"TICK_MAX_SECONDS": "-1"}), wantVar: "TICK_MAX_SECONDS"},
		{name: "tick max seconds too large", env: withDB(map[string]string{"TICK_MAX_SECONDS": "601"}), wantVar: "TICK_MAX_SECONDS"},
		{name: "tick max seconds not a number", env: withDB(map[string]string{"TICK_MAX_SECONDS": "abc"}), wantVar: "TICK_MAX_SECONDS"},
		{name: "proxy header not ASCII", env: withDB(map[string]string{"TRUSTED_PROXY_HEADER": "X-Clïent-IP"}), wantVar: "TRUSTED_PROXY_HEADER"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := load(lookupFrom(tc.env))
			if err == nil {
				t.Fatal("load() error = nil, want an error")
			}
			msg := err.Error()
			if !strings.HasPrefix(msg, "config: "+tc.wantVar+": ") {
				t.Errorf("error %q does not start with %q", msg, "config: "+tc.wantVar+": ")
			}
			if strings.Contains(msg, "\n") {
				t.Errorf("error %q spans more than one line", msg)
			}
			for _, secret := range []string{"s3cret", "db.example"} {
				if strings.Contains(msg, secret) {
					t.Errorf("error %q contains part of a database URL (%q)", msg, secret)
				}
			}
		})
	}
}

func TestRequiredErrorNamesTheVariableOnly(t *testing.T) {
	t.Parallel()
	_, err := load(lookupFrom(map[string]string{"DATABASE_URL_DIRECT": testDatabaseURLDirect}))
	if err == nil || err.Error() != "config: DATABASE_URL: required, not set" {
		t.Errorf("load() error = %v, want %q", err, "config: DATABASE_URL: required, not set")
	}
}

func TestLoadDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	defaults := Config{
		Port:                8000,
		LogLevel:            slog.LevelInfo,
		AllowedOrigins:      []string{"http://localhost:3000"},
		DatabaseURL:         testDatabaseURL,
		DatabaseURLDirect:   testDatabaseURLDirect,
		MigrateOnStart:      true,
		NewsRetentionDays:   7,
		JobMaxDeferrals:     50,
		AnalysisConcurrency: 2,
		SchedulerEnabled:    true,
		TickMaxJobs:         20,
		TickMaxSeconds:      240,
	}
	tests := []struct {
		name string
		env  map[string]string
		want Config
	}{
		{name: "nothing set", env: map[string]string{}, want: defaults},
		{
			name: "empty strings mean unset",
			env:  map[string]string{"PORT": "", "LOG_LEVEL": "", "ALLOWED_ORIGINS": ""},
			want: defaults,
		},
		{
			name: "origins with only separators fall back to default",
			env:  map[string]string{"ALLOWED_ORIGINS": " , ,"},
			want: defaults,
		},
		{
			name: "overrides",
			env: map[string]string{
				"PORT":            "9000",
				"LOG_LEVEL":       "DEBUG",
				"ALLOWED_ORIGINS": " https://a.example , ,https://b.example ",
			},
			want: Config{
				Port:                9000,
				LogLevel:            slog.LevelDebug,
				AllowedOrigins:      []string{"https://a.example", "https://b.example"},
				DatabaseURL:         testDatabaseURL,
				DatabaseURLDirect:   testDatabaseURLDirect,
				MigrateOnStart:      true,
				NewsRetentionDays:   7,
				JobMaxDeferrals:     50,
				AnalysisConcurrency: 2,
				SchedulerEnabled:    true,
				TickMaxJobs:         20,
				TickMaxSeconds:      240,
			},
		},
		{
			name: "retention days and demo seed",
			env:  map[string]string{"NEWS_RETENTION_DAYS": " 30 ", "SEED_DEMO_DATA": "TRUE"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 30, JobMaxDeferrals: 50, SeedDemoData: true, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "demo seed false",
			env:  map[string]string{"NEWS_RETENTION_DAYS": "1", "SEED_DEMO_DATA": "false"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 1, JobMaxDeferrals: 50, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "migrate on start false, any case",
			env:  map[string]string{"MIGRATE_ON_START": "FALSE"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: false, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "migrate on start true, surrounding spaces",
			env:  map[string]string{"MIGRATE_ON_START": " True "},
			want: defaults,
		},
		{
			name: "database urls are trimmed",
			env:  map[string]string{"DATABASE_URL": " " + testDatabaseURL + " ", "DATABASE_URL_DIRECT": testDatabaseURLDirect + "\t"},
			want: defaults,
		},
		{
			name: "origins with port, IP and upper-case host are kept as given",
			env:  map[string]string{"ALLOWED_ORIGINS": "http://127.0.0.1:8080,https://A.example.com"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: []string{"http://127.0.0.1:8080", "https://A.example.com"}, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "warn level and max port",
			env:  map[string]string{"PORT": "65535", "LOG_LEVEL": "warn"},
			want: Config{SchedulerEnabled: true, Port: 65535, LogLevel: slog.LevelWarn, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "tokens and proxy header",
			env: map[string]string{
				"WEBHOOK_TOKEN":        " " + testWebhookToken + " ",
				"INTERNAL_TOKEN":       testInternalToken,
				"TRUSTED_PROXY_HEADER": "fly-client-ip",
			},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, WebhookToken: testWebhookToken, InternalToken: testInternalToken, TrustedProxyHeader: "Fly-Client-Ip", TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "blank tokens and header mean unset",
			env:  map[string]string{"WEBHOOK_TOKEN": "  ", "INTERNAL_TOKEN": "", "TRUSTED_PROXY_HEADER": " "},
			want: defaults,
		},
		{
			name: "X-Forwarded-For canonicalised, 32-character token",
			env:  map[string]string{"TRUSTED_PROXY_HEADER": "x-forwarded-for", "WEBHOOK_TOKEN": testWebhookToken[:32]},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, WebhookToken: testWebhookToken[:32], TrustedProxyHeader: "X-Forwarded-For", TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "job max deferrals lower bound, trimmed",
			env:  map[string]string{"JOB_MAX_DEFERRALS": " 1 "},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 1, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "job max deferrals upper bound",
			env:  map[string]string{"JOB_MAX_DEFERRALS": "1000"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 1000, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "analysis concurrency lower bound",
			env:  map[string]string{"ANALYSIS_CONCURRENCY": "1"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 1, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "analysis concurrency upper bound",
			env:  map[string]string{"ANALYSIS_CONCURRENCY": "4"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 4, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "scheduler disabled",
			env:  map[string]string{"SCHEDULER_ENABLED": "false"},
			want: Config{Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, SchedulerEnabled: false, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "scheduler disabled, any case",
			env:  map[string]string{"SCHEDULER_ENABLED": "FALSE"},
			want: Config{Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, SchedulerEnabled: false, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
		{
			name: "scheduler enabled explicitly",
			env:  map[string]string{"SCHEDULER_ENABLED": "true"},
			want: defaults,
		},
		{
			name: "error level",
			env:  map[string]string{"LOG_LEVEL": "Error"},
			want: Config{SchedulerEnabled: true, Port: 8000, LogLevel: slog.LevelError, AllowedOrigins: defaults.AllowedOrigins, DatabaseURL: testDatabaseURL, DatabaseURLDirect: testDatabaseURLDirect, MigrateOnStart: true, NewsRetentionDays: 7, JobMaxDeferrals: 50, AnalysisConcurrency: 2, TickMaxJobs: 20, TickMaxSeconds: 240},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := load(lookupFrom(withDB(tc.env)))
			if err != nil {
				t.Fatalf("load() error = %v", err)
			}
			if diff := cmp.Diff(tc.want, got); diff != "" {
				t.Errorf("load() mismatch (-want +got):\n%s", diff)
			}
		})
	}
}

func TestDisplayValueRedactsSecrets(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		value string
		want  string
	}{
		{name: "DATABASE_URL", value: "postgres://db.internal/ask", want: redacted},
		{name: "DATABASE_URL_DIRECT", value: "postgres://db.internal/ask", want: redacted},
		{name: "ANTHROPIC_API_KEY", value: "sk-test", want: redacted},
		{name: "WEBHOOK_TOKEN", value: "t0k3n", want: redacted},
		{name: "INTERNAL_TOKEN", value: "t0k3n", want: redacted},
		{name: "DB_PASSWORD", value: "hunter2", want: redacted},
		{name: "WEBHOOK_TOKEN", value: "", want: ""},
		{name: "PORT", value: "8000", want: "8000"},
		{name: "LOG_LEVEL", value: "info", want: "info"},
		{name: "ALLOWED_ORIGINS", value: "http://localhost:3000", want: "http://localhost:3000"},
	}
	for _, tc := range tests {
		t.Run(tc.name+"="+tc.value, func(t *testing.T) {
			t.Parallel()
			if got := displayValue(tc.name, tc.value); got != tc.want {
				t.Errorf("displayValue(%q, %q) = %q, want %q", tc.name, tc.value, got, tc.want)
			}
		})
	}
}

func TestEveryConfigFieldIsListed(t *testing.T) {
	t.Parallel()
	typ := reflect.TypeFor[Config]()
	var want []string
	for i := range typ.NumField() {
		sf := typ.Field(i)
		name := sf.Tag.Get("env")
		if name == "" {
			t.Fatalf("Config.%s has no env tag", sf.Name)
		}
		want = append(want, name)
	}
	var got []string
	for _, f := range (Config{}).fields() {
		got = append(got, f.name)
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("fields() names do not match Config env tags; list every field under its env name so it is redacted when needed (-tags +fields):\n%s", diff)
	}
}

func TestRenderRedactsSecrets(t *testing.T) {
	t.Parallel()
	fs := []field{
		{"PORT", "8000"},
		{"DATABASE_URL", "postgres://db.internal/ask"},
		{"ANTHROPIC_API_KEY", "sk-test"},
		{"WEBHOOK_TOKEN", ""},
	}

	wantString := "PORT=8000 DATABASE_URL=[REDACTED] ANTHROPIC_API_KEY=[REDACTED] WEBHOOK_TOKEN="
	if got := renderString(fs); got != wantString {
		t.Errorf("renderString() = %q, want %q", got, wantString)
	}

	want := map[string]string{
		"PORT":              "8000",
		"DATABASE_URL":      redacted,
		"ANTHROPIC_API_KEY": redacted,
		"WEBHOOK_TOKEN":     "",
	}
	got := map[string]string{}
	for _, a := range renderLogValue(fs).Group() {
		got[a.Key] = a.Value.String()
	}
	if diff := cmp.Diff(want, got); diff != "" {
		t.Errorf("renderLogValue() mismatch (-want +got):\n%s", diff)
	}
}

func TestStringAndLogValue(t *testing.T) {
	t.Parallel()
	cfg := Config{
		Port:                8000,
		LogLevel:            slog.LevelInfo,
		AllowedOrigins:      []string{"http://localhost:3000", "https://ask.example"},
		DatabaseURL:         testDatabaseURL,
		DatabaseURLDirect:   testDatabaseURLDirect,
		MigrateOnStart:      true,
		NewsRetentionDays:   7,
		SeedDemoData:        true,
		WebhookToken:        testWebhookToken,
		InternalToken:       testInternalToken,
		TrustedProxyHeader:  "Fly-Client-Ip",
		JobMaxDeferrals:     50,
		AnalysisConcurrency: 3,
		SchedulerEnabled:    true,
		TickMaxJobs:         20,
		TickMaxSeconds:      240,
	}

	wantString := "PORT=8000 LOG_LEVEL=info ALLOWED_ORIGINS=http://localhost:3000,https://ask.example DATABASE_URL=[REDACTED] DATABASE_URL_DIRECT=[REDACTED] MIGRATE_ON_START=true NEWS_RETENTION_DAYS=7 SEED_DEMO_DATA=true WEBHOOK_TOKEN=[REDACTED] INTERNAL_TOKEN=[REDACTED] TRUSTED_PROXY_HEADER=Fly-Client-Ip JOB_MAX_DEFERRALS=50 ANALYSIS_CONCURRENCY=3 SCHEDULER_ENABLED=true TICK_MAX_JOBS=20 TICK_MAX_SECONDS=240"
	if got := cfg.String(); got != wantString {
		t.Errorf("String() = %q, want %q", got, wantString)
	}

	var buf bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buf, &slog.HandlerOptions{
		ReplaceAttr: func(_ []string, a slog.Attr) slog.Attr {
			if a.Key == slog.TimeKey {
				return slog.Attr{}
			}
			return a
		},
	}))
	logger.Info("cfg", "config", cfg)
	wantJSON := `{"level":"INFO","msg":"cfg","config":{"PORT":"8000","LOG_LEVEL":"info","ALLOWED_ORIGINS":"http://localhost:3000,https://ask.example","DATABASE_URL":"[REDACTED]","DATABASE_URL_DIRECT":"[REDACTED]","MIGRATE_ON_START":"true","NEWS_RETENTION_DAYS":"7","SEED_DEMO_DATA":"true","WEBHOOK_TOKEN":"[REDACTED]","INTERNAL_TOKEN":"[REDACTED]","TRUSTED_PROXY_HEADER":"Fly-Client-Ip","JOB_MAX_DEFERRALS":"50","ANALYSIS_CONCURRENCY":"3","SCHEDULER_ENABLED":"true","TICK_MAX_JOBS":"20","TICK_MAX_SECONDS":"240"}}` + "\n"
	if got := buf.String(); got != wantJSON {
		t.Errorf("LogValue JSON = %s, want %s", got, wantJSON)
	}
}

func TestSchedulerEnabledErrorQuotesRawValue(t *testing.T) {
	t.Parallel()
	_, err := load(lookupFrom(withDB(map[string]string{"SCHEDULER_ENABLED": "yes"})))
	want := `config: SCHEDULER_ENABLED: must be true or false, got "yes"`
	if err == nil || err.Error() != want {
		t.Errorf("load() error = %v, want %q", err, want)
	}
}

func TestAnalysisConcurrencyErrorQuotesRawValue(t *testing.T) {
	t.Parallel()
	_, err := load(lookupFrom(withDB(map[string]string{"ANALYSIS_CONCURRENCY": "2.5"})))
	want := `config: ANALYSIS_CONCURRENCY: must be an integer from 1 to 4, got "2.5"`
	if err == nil || err.Error() != want {
		t.Errorf("load() error = %v, want %q", err, want)
	}
}

func TestTickLimitsBounds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, env, raw string
		wantJobs       int
		wantSeconds    int
		wantErr        string
	}{
		{name: "jobs lower bound", env: "TICK_MAX_JOBS", raw: "1", wantJobs: 1, wantSeconds: 240},
		{name: "jobs upper bound", env: "TICK_MAX_JOBS", raw: "1000", wantJobs: 1000, wantSeconds: 240},
		{name: "jobs zero", env: "TICK_MAX_JOBS", raw: "0", wantErr: `config: TICK_MAX_JOBS: must be an integer from 1 to 1000, got "0"`},
		{name: "jobs above", env: "TICK_MAX_JOBS", raw: "1001", wantErr: `config: TICK_MAX_JOBS: must be an integer from 1 to 1000, got "1001"`},
		{name: "jobs negative", env: "TICK_MAX_JOBS", raw: "-1", wantErr: `config: TICK_MAX_JOBS: must be an integer from 1 to 1000, got "-1"`},
		{name: "jobs garbage", env: "TICK_MAX_JOBS", raw: "abc", wantErr: `config: TICK_MAX_JOBS: must be an integer from 1 to 1000, got "abc"`},
		{name: "seconds lower bound", env: "TICK_MAX_SECONDS", raw: "1", wantJobs: 20, wantSeconds: 1},
		{name: "seconds upper bound", env: "TICK_MAX_SECONDS", raw: "600", wantJobs: 20, wantSeconds: 600},
		{name: "seconds zero", env: "TICK_MAX_SECONDS", raw: "0", wantErr: `config: TICK_MAX_SECONDS: must be an integer from 1 to 600, got "0"`},
		{name: "seconds above", env: "TICK_MAX_SECONDS", raw: "601", wantErr: `config: TICK_MAX_SECONDS: must be an integer from 1 to 600, got "601"`},
		{name: "seconds negative", env: "TICK_MAX_SECONDS", raw: "-1", wantErr: `config: TICK_MAX_SECONDS: must be an integer from 1 to 600, got "-1"`},
		{name: "seconds garbage", env: "TICK_MAX_SECONDS", raw: "abc", wantErr: `config: TICK_MAX_SECONDS: must be an integer from 1 to 600, got "abc"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg, err := load(lookupFrom(withDB(map[string]string{tc.env: tc.raw})))
			if tc.wantErr != "" {
				if err == nil || err.Error() != tc.wantErr {
					t.Fatalf("load() error = %v, want %q", err, tc.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("load() error = %v", err)
			}
			if cfg.TickMaxJobs != tc.wantJobs || cfg.TickMaxSeconds != tc.wantSeconds {
				t.Errorf("tick limits = %d jobs, %d s, want %d, %d", cfg.TickMaxJobs, cfg.TickMaxSeconds, tc.wantJobs, tc.wantSeconds)
			}
		})
	}
}
