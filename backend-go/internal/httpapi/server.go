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

func NewHandler(logger *slog.Logger, allowedOrigins []string) http.Handler {
	return chain(logger, allowedOrigins, router{mux: routes()})
}

func routes() *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", handleRoot)
	mux.HandleFunc("GET /health", handleHealth)
	return mux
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
		writeError(w, http.StatusNotFound, "Not Found")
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
		writeError(w, http.StatusMethodNotAllowed, "Method Not Allowed")
		return
	}
	writeError(w, http.StatusNotFound, "Not Found")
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
