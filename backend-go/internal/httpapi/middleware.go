package httpapi

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"runtime/debug"
	"time"
	"uuid"

	"github.com/rs/cors"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

const (
	headerRequestID = "X-Request-ID"
	maxBodyBytes    = 1 << 20
)

var validRequestID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Starlette's allow_methods=["*"] expands to this list; rs/cors has no "*" for methods.
var corsMethods = []string{
	http.MethodDelete, http.MethodGet, http.MethodHead, http.MethodOptions,
	http.MethodPatch, http.MethodPost, http.MethodPut,
}

// chain wraps h in the architecture's middleware order:
// request id → access log → recover → CORS → max body → h.
func chain(logger *slog.Logger, allowedOrigins []string, h http.Handler) http.Handler {
	h = limitBody(h)
	h = corsMiddleware(allowedOrigins)(h)
	h = recoverPanic(h)
	h = accessLog(h)
	return requestID(logger)(h)
}

func requestID(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := r.Header.Get(headerRequestID)
			if !validRequestID.MatchString(id) {
				id = uuid.New().String()
			}
			w.Header().Set(headerRequestID, id)
			ctx := logx.NewContext(r.Context(), base.With(logx.KeyRequestID, id))
			ctx = logx.WithRequestID(ctx, id)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// accessLog measures with time.Since: this is infrastructure timing, not
// business time, so it does not go through clock.Clock.
func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		// Deferred so a request aborted by a panic that escapes recover (http.ErrAbortHandler) is still logged.
		defer logAccess(sw, r, start)
		next.ServeHTTP(sw, r)
	})
}

func logAccess(sw *statusWriter, r *http.Request, start time.Time) {
	logx.From(r.Context()).Info("http request",
		logx.KeyMethod, r.Method,
		logx.KeyPath, r.URL.Path,
		logx.KeyStatus, sw.statusCode(),
		logx.KeyDurationMS, time.Since(start).Milliseconds(),
	)
}

func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sw := &statusWriter{ResponseWriter: w}
		defer reportPanic(sw, r)
		next.ServeHTTP(sw, r)
	})
}

// reportPanic must be the deferred function itself: recover only works when
// called directly by a deferred call.
func reportPanic(w *statusWriter, r *http.Request) {
	rec := recover()
	if rec == nil {
		return
	}
	// net/http uses ErrAbortHandler to abort a response on purpose; let it through.
	if err, ok := rec.(error); ok && errors.Is(err, http.ErrAbortHandler) {
		panic(rec)
	}
	logx.From(r.Context()).Error("panic recovered",
		logx.KeyErr, fmt.Sprint(rec),
		logx.KeyStack, string(debug.Stack()),
	)
	if w.wroteHeader {
		// The status line is already on the wire: abort the connection so the client
		// sees a failed response instead of a truncated success.
		panic(http.ErrAbortHandler)
	}
	// Headers the handler set for its own body would corrupt the 500 body.
	w.Header().Del("Content-Length")
	w.Header().Del("Content-Encoding")
	writeError(w, r, http.StatusInternalServerError, "Internal Server Error")
}

func corsMiddleware(allowedOrigins []string) func(http.Handler) http.Handler {
	return cors.New(cors.Options{
		AllowedOrigins:   allowedOrigins,
		AllowCredentials: true,
		AllowedMethods:   corsMethods,
		AllowedHeaders:   []string{"*"},
	}).Handler
}

func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Body != nil {
			r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
		}
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusWriter) WriteHeader(status int) {
	// 1xx informational headers (except 101) are not the final status.
	informational := status >= 100 && status < 200 && status != http.StatusSwitchingProtocols
	if !w.wroteHeader && !informational {
		w.status, w.wroteHeader = status, true
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer (deadlines, flush).
func (w *statusWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

func (w *statusWriter) statusCode() int {
	if !w.wroteHeader {
		return http.StatusOK
	}
	return w.status
}
