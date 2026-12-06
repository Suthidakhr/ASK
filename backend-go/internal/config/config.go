// Package config loads the service configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/textproto"
	"net/url"
	"os"
	"strconv"
	"strings"
)

const (
	envPort                = "PORT"
	envLogLevel            = "LOG_LEVEL"
	envAllowedOrigins      = "ALLOWED_ORIGINS"
	envDatabaseURL         = "DATABASE_URL"
	envDatabaseURLDirect   = "DATABASE_URL_DIRECT"
	envMigrateOnStart      = "MIGRATE_ON_START"
	envNewsRetentionDays   = "NEWS_RETENTION_DAYS"
	envSeedDemoData        = "SEED_DEMO_DATA"
	envWebhookAuth         = "WEBHOOK_TOKEN"
	envInternalAuth        = "INTERNAL_TOKEN"
	envTrustedProxy        = "TRUSTED_PROXY_HEADER"
	envJobMaxDeferrals     = "JOB_MAX_DEFERRALS"
	envAnalysisConcurrency = "ANALYSIS_CONCURRENCY"
	envSchedulerEnabled    = "SCHEDULER_ENABLED"
	envTickMaxJobs         = "TICK_MAX_JOBS"
	envTickMaxSeconds      = "TICK_MAX_SECONDS"

	defaultPort          = 8000
	defaultAllowedOrigin = "http://localhost:3000"
	defaultRetentionDays = 7
	// The 50th deferral of one job kills it (D-106).
	defaultJobMaxDeferrals = 50
	// Analysis-lane workers = Claude calls in parallel (D-066, D-300).
	defaultAnalysisConcurrency = 2
	minTokenLength             = 32

	// POST /internal/tick limits (D-045). The HTTP caller needs a timeout
	// >= TICK_MAX_SECONDS + 15 s, the tick's write-deadline margin (D-091).
	defaultTickMaxJobs    = 20
	defaultTickMaxSeconds = 240

	redacted = "[REDACTED]"
)

// The env tag names the variable a field comes from; a test checks it matches
// the name in fields(), which decides redaction.
type Config struct {
	Port           int        `env:"PORT"`
	LogLevel       slog.Level `env:"LOG_LEVEL"`
	AllowedOrigins []string   `env:"ALLOWED_ORIGINS"`
	// DatabaseURL is the pooled endpoint used by the app pool; DatabaseURLDirect
	// is the unpooled endpoint used only by migrations (D-048).
	DatabaseURL       string `env:"DATABASE_URL"`
	DatabaseURLDirect string `env:"DATABASE_URL_DIRECT"`
	MigrateOnStart    bool   `env:"MIGRATE_ON_START"`
	// NewsRetentionDays is how many days back GET /news/ lists (FR-N05).
	NewsRetentionDays int `env:"NEWS_RETENTION_DAYS"`
	// SeedDemoData writes v1's demo articles and daily brief at startup; dev only (D-025).
	SeedDemoData bool `env:"SEED_DEMO_DATA"`
	// WebhookToken and InternalToken are the bearer tokens of /webhooks/* and
	// /internal/*; empty means those routes are not registered (D-047).
	WebhookToken  string `env:"WEBHOOK_TOKEN"`
	InternalToken string `env:"INTERNAL_TOKEN"`
	// TrustedProxyHeader names the header the host's proxy puts the client IP
	// in, canonicalised; empty means RemoteAddr is the client (D-094).
	TrustedProxyHeader string `env:"TRUSTED_PROXY_HEADER"`
	// JobMaxDeferrals is the deferral count that kills a job: the deferral that
	// reaches it marks the job dead with outcome deferral_limit (D-106).
	JobMaxDeferrals int `env:"JOB_MAX_DEFERRALS"`
	// AnalysisConcurrency is the analysis lane's worker count (1–4); the
	// default lane always has one worker (D-066).
	AnalysisConcurrency int `env:"ANALYSIS_CONCURRENCY"`
	// SchedulerEnabled runs the minute loop; false = manual operation through
	// /internal/tick only (Story 4.6).
	SchedulerEnabled bool `env:"SCHEDULER_ENABLED"`
	// TickMaxJobs and TickMaxSeconds bound one POST /internal/tick: it waits
	// until both lanes are idle, that many results were written, or that many
	// seconds passed (D-045, D-352).
	TickMaxJobs    int `env:"TICK_MAX_JOBS"`
	TickMaxSeconds int `env:"TICK_MAX_SECONDS"`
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

	databaseURL, err := required(get(envDatabaseURL))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envDatabaseURL, err)
	}
	databaseURLDirect, err := required(get(envDatabaseURLDirect))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envDatabaseURLDirect, err)
	}
	migrateOnStart, err := parseBool(get(envMigrateOnStart), true)
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envMigrateOnStart, err)
	}
	retentionDays, err := parseRetentionDays(get(envNewsRetentionDays))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envNewsRetentionDays, err)
	}
	seedDemoData, err := parseBool(get(envSeedDemoData), false)
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envSeedDemoData, err)
	}

	webhookToken, err := parseToken(get(envWebhookAuth))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envWebhookAuth, err)
	}
	internalToken, err := parseToken(get(envInternalAuth))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envInternalAuth, err)
	}
	// Separate tokens are the point (D-218): a leaked webhook token must not
	// open the operator API.
	if internalToken != "" && internalToken == webhookToken {
		return Config{}, fmt.Errorf("config: %s: must differ from %s (value not shown)", envInternalAuth, envWebhookAuth)
	}
	trustedProxy, err := parseHeaderName(get(envTrustedProxy))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envTrustedProxy, err)
	}

	jobMaxDeferrals, err := parseJobMaxDeferrals(get(envJobMaxDeferrals))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envJobMaxDeferrals, err)
	}
	analysisConcurrency, err := parseAnalysisConcurrency(get(envAnalysisConcurrency))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envAnalysisConcurrency, err)
	}
	schedulerEnabled, err := parseBool(get(envSchedulerEnabled), true)
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envSchedulerEnabled, err)
	}
	tickMaxJobs, err := parseTickMaxJobs(get(envTickMaxJobs))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envTickMaxJobs, err)
	}
	tickMaxSeconds, err := parseTickMaxSeconds(get(envTickMaxSeconds))
	if err != nil {
		return Config{}, fmt.Errorf("config: %s: %w", envTickMaxSeconds, err)
	}

	return Config{
		Port:                port,
		LogLevel:            level,
		AllowedOrigins:      origins,
		DatabaseURL:         databaseURL,
		DatabaseURLDirect:   databaseURLDirect,
		MigrateOnStart:      migrateOnStart,
		NewsRetentionDays:   retentionDays,
		SeedDemoData:        seedDemoData,
		WebhookToken:        webhookToken,
		InternalToken:       internalToken,
		TrustedProxyHeader:  trustedProxy,
		JobMaxDeferrals:     jobMaxDeferrals,
		AnalysisConcurrency: analysisConcurrency,
		SchedulerEnabled:    schedulerEnabled,
		TickMaxJobs:         tickMaxJobs,
		TickMaxSeconds:      tickMaxSeconds,
	}, nil
}

// parseToken never puts the value in its error (D-152). A token is sent in an
// Authorization header, so it must be visible ASCII without spaces; the length
// floor refuses guessable values such as "test" in a deployed environment (D-217).
func parseToken(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	if len(raw) < minTokenLength {
		return "", fmt.Errorf("must be at least %d characters (value not shown)", minTokenLength)
	}
	for i := 0; i < len(raw); i++ {
		if raw[i] < 0x21 || raw[i] > 0x7e {
			return "", errors.New("must be visible ASCII characters without spaces (value not shown)")
		}
	}
	return raw, nil
}

// parseHeaderName accepts any HTTP field name (RFC 9110 token) and returns it
// in Go's canonical form, the form net/http stores request headers under.
func parseHeaderName(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	for i := 0; i < len(raw); i++ {
		if !isTokenChar(raw[i]) {
			return "", fmt.Errorf("must be an HTTP header name such as Fly-Client-IP or X-Forwarded-For, got %q", raw)
		}
	}
	return textproto.CanonicalMIMEHeaderKey(raw), nil
}

func isTokenChar(c byte) bool {
	switch {
	case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9':
		return true
	default:
		return strings.IndexByte("!#$%&'*+-.^_`|~", c) >= 0
	}
}

// required never puts the value in its error: required variables are
// connection strings and tokens, and the startup-failure line is not redacted (DW-2).
func required(raw string) (string, error) {
	if raw == "" {
		return "", errors.New("required, not set")
	}
	return raw, nil
}

func parseBool(raw string, def bool) (bool, error) {
	switch strings.ToLower(raw) {
	case "":
		return def, nil
	case "true":
		return true, nil
	case "false":
		return false, nil
	default:
		return false, fmt.Errorf("must be true or false, got %q", raw)
	}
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

// v1 clamped values below 1 to 1 and fell back to 7 on garbage, silently;
// v2 refuses both at boot, like every other variable (D-179).
func parseRetentionDays(raw string) (int, error) {
	if raw == "" {
		return defaultRetentionDays, nil
	}
	days, err := strconv.Atoi(raw)
	if err != nil || days < 1 || days > 3650 {
		return 0, fmt.Errorf("must be an integer from 1 to 3650, got %q", raw)
	}
	return days, nil
}

func parseJobMaxDeferrals(raw string) (int, error) {
	if raw == "" {
		return defaultJobMaxDeferrals, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 1000 {
		return 0, fmt.Errorf("must be an integer from 1 to 1000, got %q", raw)
	}
	return n, nil
}

func parseTickMaxJobs(raw string) (int, error) {
	if raw == "" {
		return defaultTickMaxJobs, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 1000 {
		return 0, fmt.Errorf("must be an integer from 1 to 1000, got %q", raw)
	}
	return n, nil
}

func parseTickMaxSeconds(raw string) (int, error) {
	if raw == "" {
		return defaultTickMaxSeconds, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 600 {
		return 0, fmt.Errorf("must be an integer from 1 to 600, got %q", raw)
	}
	return n, nil
}

func parseAnalysisConcurrency(raw string) (int, error) {
	if raw == "" {
		return defaultAnalysisConcurrency, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil || n < 1 || n > 4 {
		return 0, fmt.Errorf("must be an integer from 1 to 4, got %q", raw)
	}
	return n, nil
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
		{envDatabaseURL, c.DatabaseURL},
		{envDatabaseURLDirect, c.DatabaseURLDirect},
		{envMigrateOnStart, strconv.FormatBool(c.MigrateOnStart)},
		{envNewsRetentionDays, strconv.Itoa(c.NewsRetentionDays)},
		{envSeedDemoData, strconv.FormatBool(c.SeedDemoData)},
		{envWebhookAuth, c.WebhookToken},
		{envInternalAuth, c.InternalToken},
		{envTrustedProxy, c.TrustedProxyHeader},
		{envJobMaxDeferrals, strconv.Itoa(c.JobMaxDeferrals)},
		{envAnalysisConcurrency, strconv.Itoa(c.AnalysisConcurrency)},
		{envSchedulerEnabled, strconv.FormatBool(c.SchedulerEnabled)},
		{envTickMaxJobs, strconv.Itoa(c.TickMaxJobs)},
		{envTickMaxSeconds, strconv.Itoa(c.TickMaxSeconds)},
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
