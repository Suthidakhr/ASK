// Package config loads the service configuration from environment variables.
package config

import (
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	envPort           = "PORT"
	envLogLevel       = "LOG_LEVEL"
	envAllowedOrigins = "ALLOWED_ORIGINS"

	defaultPort          = 8000
	defaultAllowedOrigin = "http://localhost:3000"

	redacted = "[REDACTED]"
)

// The env tag names the variable a field comes from; a test checks it matches
// the name in fields(), which decides redaction.
type Config struct {
	Port           int        `env:"PORT"`
	LogLevel       slog.Level `env:"LOG_LEVEL"`
	AllowedOrigins []string   `env:"ALLOWED_ORIGINS"`
}

func Load() (Config, error) {
	return load(os.LookupEnv)
}

func load(lookup func(string) (string, bool)) (Config, error) {
	get := func(name string) string {
		v, _ := lookup(name)
		return strings.TrimSpace(v)
	}

	port, err := parsePort(get(envPort))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envPort, err)
	}
	level, err := parseLogLevel(get(envLogLevel))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envLogLevel, err)
	}

	origins, err := parseOrigins(get(envAllowedOrigins))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envAllowedOrigins, err)
	}

	return Config{
		Port:           port,
		LogLevel:       level,
		AllowedOrigins: origins,
	}, nil
}

func parsePort(raw string) (int, error) {
	if raw == "" {
		return defaultPort, nil
	}
	port, err := strconv.Atoi(raw)
	if err != nil || port < 1 || port > 65535 {
		return 0, fmt.Errorf("must be an integer from 1 to 65535, got %q", raw)
	}
	return port, nil
}

func parseLogLevel(raw string) (slog.Level, error) {
	switch strings.ToLower(raw) {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("must be one of debug, info, warn, error, got %q", raw)
	}
}

// Same rule as v1 parse_allowed_origins: blank items are dropped and an empty
// result falls back to the local frontend. Unlike v1, each item must be a bare
// origin (D-125): a trailing slash or missing scheme never matches a browser
// Origin header, and "*" with credentials is unsafe.
func parseOrigins(raw string) ([]string, error) {
	var origins []string
	for _, o := range strings.Split(raw, ",") {
		o = strings.TrimSpace(o)
		if o == "" {
			continue
		}
		if !isOrigin(o) {
			return nil, fmt.Errorf("%q is not an origin (want http(s)://host[:port], no path, no trailing slash, no wildcard)", o)
		}
		origins = append(origins, o)
	}
	if len(origins) == 0 {
		return []string{defaultAllowedOrigin}, nil
	}
	return origins, nil
}

func isOrigin(s string) bool {
	if strings.Contains(s, "*") {
		return false
	}
	u, err := url.Parse(s)
	if err != nil {
		return false
	}
	if !browserPort(u) {
		return false
	}
	return (u.Scheme == "http" || u.Scheme == "https") &&
		u.Hostname() != "" && u.Opaque == "" && u.User == nil &&
		u.Path == "" && u.RawQuery == "" && u.Fragment == "" &&
		!u.ForceQuery && !strings.HasSuffix(s, "#")
}

type field struct {
	name  string
	value string
}

// Every Config field must be listed here (enforced by a test) so String and
// LogValue can never print a secret that skipped displayValue.
func (c Config) fields() []field {
	return []field{
		{envPort, strconv.Itoa(c.Port)},
		{envLogLevel, strings.ToLower(c.LogLevel.String())},
		{envAllowedOrigins, strings.Join(c.AllowedOrigins, ",")},
	}
}

func displayValue(name, value string) string {
	if value == "" {
		return ""
	}
	for _, marker := range []string{"TOKEN", "KEY", "PASSWORD", "URL"} {
		if strings.Contains(name, marker) {
			return redacted
		}
	}
	return value
}

func (c Config) String() string {
	return renderString(c.fields())
}

func (c Config) LogValue() slog.Value {
	return renderLogValue(c.fields())
}

func renderString(fs []field) string {
	parts := make([]string, 0, len(fs))
	for _, f := range fs {
		parts = append(parts, f.name+"="+displayValue(f.name, f.value))
	}
	return strings.Join(parts, " ")
}

func renderLogValue(fs []field) slog.Value {
	attrs := make([]slog.Attr, 0, len(fs))
	for _, f := range fs {
		attrs = append(attrs, slog.String(f.name, displayValue(f.name, f.value)))
	}
	return slog.GroupValue(attrs...)
}

// browserPort rejects ports a browser never sends in an Origin header: empty
// ("host:"), out of range, leading zeros, or the scheme's default port.
func browserPort(u *url.URL) bool {
	p := u.Port()
	if p == "" {
		return !strings.HasSuffix(u.Host, ":")
	}
	n, err := strconv.Atoi(p)
	if err != nil || n < 1 || n > 65535 || strconv.Itoa(n) != p {
		return false
	}
	defaultPort := (u.Scheme == "http" && n == 80) || (u.Scheme == "https" && n == 443)
	return !defaultPort
}
