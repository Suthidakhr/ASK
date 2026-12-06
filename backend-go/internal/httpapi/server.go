package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"path"
	"strings"
	"time"
)

// Deps are the services the routes call, each through an interface defined
// here by the consumer, so httpapi never imports store or service.
type Deps struct {
	Ready  ReadyChecker
	News   NewsReader
	Brief  BriefReader
	Themes ThemeReader
	Market MarketReader
	// LegacyMarket serves v1's static /market/overview, /ticker and /indices
	// demo data; main sets it from SEED_DEMO_DATA (D-112 ⏳ OWNER default: off
	// in production, where they answer 404).
	LegacyMarket bool
	// Ingest is the article ingest behind POST /webhooks/news-ingest; main
	// passes the same *service.News as News.
	Ingest NewsIngester
	// Attach stores a hand-made analysis (POST /webhooks/ai-analysis); main
	// passes the same *service.News.
	Attach AnalysisAttacher
	// Tick and Stats are the operator routes POST /internal/tick and
	// GET /internal/stats (Story 4.6).
	Tick  TickRunner
	Stats StatsReader
	// Machine holds the webhook/operator tokens and the client-IP header.
	Machine MachineAuth
}

func NewHandler(logger *slog.Logger, allowedOrigins []string, deps Deps) http.Handler {
	// The limiter measures request spacing, infrastructure time like the access
	// log's, so it reads the wall clock rather than clock.Clock.
	return newHandler(logger, allowedOrigins, deps, time.Now)
}

func newHandler(logger *slog.Logger, allowedOrigins []string, deps Deps, now func() time.Time) http.Handler {
	return chain(logger, allowedOrigins, router{mux: routes(logger, deps, now)})
}

func routes(logger *slog.Logger, deps Deps, now func() time.Time) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", handleRoot)
	mux.HandleFunc("GET /health", handleHealth)
	mux.HandleFunc("GET /health/{$}", redirectTo("/health")) // v1 parity: FastAPI redirect_slashes (DW-4)
	mux.HandleFunc("GET /ready", handleReady(deps.Ready))
	mux.HandleFunc("GET /news", redirectTo("/news/")) // v1 parity: FastAPI redirect_slashes
	mux.HandleFunc("GET /news/{$}", handleListNews(deps.News))
	mux.HandleFunc("GET /news/categories", handleNewsCategories(deps.News)) // more specific than {id}: never an id
	mux.HandleFunc("GET /news/{id}", handleGetNews(deps.News))
	mux.HandleFunc("GET /news/{id}/{$}", redirectWithoutSlash)      // v1: /news/x/ → 307 /news/x
	mux.HandleFunc("GET /daily-brief", redirectTo("/daily-brief/")) // v1 parity: FastAPI redirect_slashes
	mux.HandleFunc("GET /daily-brief/{$}", handleGetDailyBrief(deps.Brief))
	mux.HandleFunc("GET /trends", redirectTo("/trends/")) // v1 parity: FastAPI redirect_slashes
	mux.HandleFunc("GET /trends/{$}", handleListThemes(deps.Themes))
	mux.HandleFunc("GET /trends/{id}", handleGetTheme(deps.Themes))
	mux.HandleFunc("GET /trends/{id}/{$}", redirectWithoutSlash) // v1: /trends/x/ → 307 /trends/x

	// Decoded at every start, flag on or off, so a malformed embedded file fails
	// at boot in production too (D-202); served only with the demo seed (D-112).
	d := mustLoadLegacy()
	var legacy *legacyData
	if deps.LegacyMarket {
		legacy = &d
	}
	market := map[string]http.HandlerFunc{
		"/market/snapshot": handleMarketSnapshot(deps.Market),
		"/market/sectors":  handleMarketSectors(deps.Market),
		"/market/overview": handleMarketOverview(deps.Market, legacy),
		"/market/ticker":   handleMarketTicker(legacy),
		"/market/indices":  handleMarketIndices(legacy),
	}
	for path, h := range market {
		mux.HandleFunc("GET "+path, h)
		mux.HandleFunc("GET "+path+"/{$}", redirectTo(path)) // v1: redirect_slashes, 307
	}

	// Only these two v1 webhooks exist in v2; daily-brief, themes,
	// market-snapshot and sector-performance are never registered (D-047).
	guard := newMachineGuard(deps.Machine.TrustedProxyHeader, now)
	registerMachine(mux, logger, guard, machineGroup{
		token:       deps.Machine.WebhookToken,
		disabledMsg: "webhook routes disabled: WEBHOOK_TOKEN not set",
		routes: []machineRoute{
			{"POST /webhooks/news-ingest", handleNewsIngest(deps.Ingest)},
			{"POST /webhooks/ai-analysis", handleAIAnalysis(deps.Attach)},
		},
	})
	registerMachine(mux, logger, guard, machineGroup{
		token:       deps.Machine.InternalToken,
		disabledMsg: "internal routes disabled: INTERNAL_TOKEN not set",
		routes: []machineRoute{
			{"POST /internal/tick", handleTick(deps.Tick, now)},
			{"GET /internal/stats", handleStats(deps.Stats)},
		},
	})
	return mux
}

// redirectTo answers like FastAPI's redirect_slashes: 307 (not ServeMux's 301),
// the query string kept, no body. The Location is relative, so it stays correct
// behind a TLS-terminating proxy; parity resolves it against the request URL.
func redirectTo(target string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		loc := target
		if r.URL.RawQuery != "" {
			loc += "?" + r.URL.RawQuery
		}
		w.Header().Set("Location", loc)
		w.WriteHeader(http.StatusTemporaryRedirect)
	}
}

// redirectWithoutSlash is FastAPI's redirect_slashes in the other direction:
// a path with one trailing slash too many → 307 to the path without it, still
// escaped as the client sent it, query kept. The router has already refused
// unclean paths, so the Location always starts with one "/" followed by the
// first segment ("/news/…", "/trends/…" or its escaped form), never "//" or "/\":
// it cannot point at another host. An escaped slash in the id ("/news/a%2Fb/") is 404:
// Starlette saw /news/a/b/ and /news/a/b, neither a route, so v1 never redirected.
func redirectWithoutSlash(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.PathValue("id"), "/") {
		writeError(w, r, http.StatusNotFound, "Not Found")
		return
	}
	redirectTo(strings.TrimSuffix(r.URL.EscapedPath(), "/"))(w, r)
}

// router turns ServeMux's plain-text 404/405 into the FastAPI JSON bodies (D-095).
// There is deliberately no method-less catch-all "/" route: it would match every
// method, so ServeMux would never answer 405 (D-123).
type router struct {
	mux *http.ServeMux
}

func (rt router) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// ServeMux would answer an unclean path (//health, /a/../health) with a 307 and
	// an HTML body; v1 (Starlette) answers 404, so keep the JSON contract.
	if !isCleanPath(r.URL.Path) {
		writeError(w, r, http.StatusNotFound, "Not Found")
		return
	}
	h, pattern := rt.mux.Handler(r)
	if pattern != "" {
		rt.mux.ServeHTTP(w, r)
		return
	}
	probe := &headerCapture{header: http.Header{}}
	h.ServeHTTP(probe, r)
	if probe.status == http.StatusMethodNotAllowed {
		w.Header().Set("Allow", probe.header.Get("Allow"))
		writeError(w, r, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	writeError(w, r, http.StatusNotFound, "Not Found")
}

func isCleanPath(p string) bool {
	c := path.Clean(p)
	if strings.HasSuffix(p, "/") && c != "/" {
		c += "/"
	}
	return c == p
}

// headerCapture records what ServeMux's own 404/405 handler would send, and discards the body.
type headerCapture struct {
	header http.Header
	status int
}

func (c *headerCapture) Header() http.Header         { return c.header }
func (c *headerCapture) WriteHeader(status int)      { c.status = status }
func (c *headerCapture) Write(b []byte) (int, error) { return len(b), nil }

// ShutdownTimeout is how long Serve waits for in-flight requests after the root
// context is cancelled (SIGTERM/SIGINT).
const ShutdownTimeout = 20 * time.Second

func NewServer(h http.Handler, logger *slog.Logger) *http.Server {
	return &http.Server{
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelWarn),
	}
}

// Serve runs srv on ln until ctx is cancelled, then shuts down gracefully:
// stop accepting, wait up to shutdownTimeout for in-flight requests, then
// force-close whatever is left and report it as an error.
func Serve(ctx context.Context, srv *http.Server, ln net.Listener, logger *slog.Logger, shutdownTimeout time.Duration) error {
	serveErr := make(chan error, 1)
	go func() { serveErr <- srv.Serve(ln) }()

	select {
	case err := <-serveErr:
		return fmt.Errorf("httpapi: serve: %w", err)
	case <-ctx.Done():
	}

	logger.Info("shutting down")
	// A fresh context: ctx is already cancelled, and the drain needs its own deadline.
	shutdownCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), shutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		_ = srv.Close() // Shutdown already closed the listener; Close cuts the connections still open
		if serr := <-serveErr; !errors.Is(serr, http.ErrServerClosed) {
			err = errors.Join(err, serr)
		}
		return fmt.Errorf("httpapi: shutdown: %w", err)
	}
	if err := <-serveErr; err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("httpapi: serve: %w", err)
	}
	logger.Info("server stopped")
	return nil
}
