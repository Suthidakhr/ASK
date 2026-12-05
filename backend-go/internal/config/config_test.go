package config

import (
	"bytes"
	"log/slog"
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
		})
	}
}

func TestLoadDefaultsAndOverrides(t *testing.T) {
	t.Parallel()
	defaults := Config{
		Port:           8000,
		LogLevel:       slog.LevelInfo,
		AllowedOrigins: []string{"http://localhost:3000"},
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
				Port:           9000,
				LogLevel:       slog.LevelDebug,
				AllowedOrigins: []string{"https://a.example", "https://b.example"},
			},
		},
		{
			name: "origins with port, IP and upper-case host are kept as given",
			env:  map[string]string{"ALLOWED_ORIGINS": "http://127.0.0.1:8080,https://A.example.com"},
			want: Config{Port: 8000, LogLevel: slog.LevelInfo, AllowedOrigins: []string{"http://127.0.0.1:8080", "https://A.example.com"}},
		},
		{
			name: "warn level and max port",
			env:  map[string]string{"PORT": "65535", "LOG_LEVEL": "warn"},
			want: Config{Port: 65535, LogLevel: slog.LevelWarn, AllowedOrigins: defaults.AllowedOrigins},
		},
		{
			name: "error level",
			env:  map[string]string{"LOG_LEVEL": "Error"},
			want: Config{Port: 8000, LogLevel: slog.LevelError, AllowedOrigins: defaults.AllowedOrigins},
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := load(lookupFrom(tc.env))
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
		Port:           8000,
		LogLevel:       slog.LevelInfo,
		AllowedOrigins: []string{"http://localhost:3000", "https://ask.example"},
	}

	wantString := "PORT=8000 LOG_LEVEL=info ALLOWED_ORIGINS=http://localhost:3000,https://ask.example"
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
	wantJSON := `{"level":"INFO","msg":"cfg","config":{"PORT":"8000","LOG_LEVEL":"info","ALLOWED_ORIGINS":"http://localhost:3000,https://ask.example"}}` + "\n"
	if got := buf.String(); got != wantJSON {
		t.Errorf("LogValue JSON = %s, want %s", got, wantJSON)
	}
}
