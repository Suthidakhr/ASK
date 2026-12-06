package httpapi

import (
	"context"
	"net/http"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

const apiVersion = "2.0.0"

// readyTimeout bounds the database check behind GET /ready.
const readyTimeout = 3 * time.Second

// ReadyChecker is what GET /ready needs from the database; *store.Store
// implements it. Defined here, by the consumer, so httpapi never imports store.
type ReadyChecker interface {
	Ready(ctx context.Context) error
}

// Structs, not maps: encoding/json sorts map keys, and these bodies keep v1's key order.
type rootResponse struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Status  string `json:"status"`
}

type healthResponse struct {
	Status string `json:"status"`
}

type readyResponse struct {
	Status string `json:"status"`
	AI     string `json:"ai"`
}

type unavailableResponse struct {
	Status string `json:"status"`
}

func handleRoot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusOK, rootResponse{Service: "ASK API", Version: apiVersion, Status: "ok"})
}

// No I/O on purpose: /health must never wake the database (D-068).
func handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, r, http.StatusOK, healthResponse{Status: "healthy"})
}

// GET /ready checks the database with a 3 s deadline. "ai" is always
// "disabled" until Epic 6 computes the flag.
func handleReady(rc ReadyChecker) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), readyTimeout)
		defer cancel()
		if err := rc.Ready(ctx); err != nil {
			if writeIfCancelled(w, r, err) {
				return
			}
			logx.From(r.Context()).Warn("ready check failed", logx.KeyErr, err)
			writeJSON(w, r, http.StatusServiceUnavailable, unavailableResponse{Status: "unavailable"})
			return
		}
		writeJSON(w, r, http.StatusOK, readyResponse{Status: "ready", AI: "disabled"})
	}
}
