// Package httpapi is the HTTP layer: routes, middleware, response helpers and
// the server lifecycle.
package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

const internalErrorBody = `{"detail":"Internal Server Error"}`

type errorBody struct {
	Detail string `json:"detail"`
}

// json.Marshal rather than an Encoder: the body has no trailing newline, so it
// is byte-identical to FastAPI's. r is only used to log an encode failure with
// the request's logger (DW-5); the client gets the generic 500 body.
func writeJSON(w http.ResponseWriter, r *http.Request, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		logx.From(r.Context()).Error("response encode failed", logx.KeyErr, err)
		status, body = http.StatusInternalServerError, []byte(internalErrorBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a write error means the client has gone; nothing left to do
}

func writeError(w http.ResponseWriter, r *http.Request, status int, detail string) {
	writeJSON(w, r, status, errorBody{Detail: detail})
}

// statusClientClosedRequest is nginx's non-standard 499: the client closed the
// connection before the answer was ready. Nobody receives it; it marks the
// access line so a disconnect is not counted as a server error (DW-40).
const statusClientClosedRequest = 499

// writeIfCancelled answers a failed call whose request was cancelled by the
// client: one INFO "request cancelled", status 499, no body. It reports false,
// and writes nothing, while the client is still there. A request context is
// cancelled by a client disconnect (or HTTP/2 stream reset); graceful shutdown
// does not cancel it (DW-7), but the forced srv.Close after the drain timeout
// does, so those aborts also log as "request cancelled" (Serve then returns an
// error). The handlers' own deadlines are on derived contexts, so they stay
// real failures. Any cause, related to the cancel or not, is reported this way
// once the client has gone (D-187); it is kept in err.
func writeIfCancelled(w http.ResponseWriter, r *http.Request, err error) bool {
	if !errors.Is(r.Context().Err(), context.Canceled) {
		return false
	}
	logx.From(r.Context()).Info("request cancelled", logx.KeyErr, err)
	w.WriteHeader(statusClientClosedRequest)
	return true
}

// writeServiceError answers a failed service call: 499 if the client went away
// (writeIfCancelled), otherwise one ERROR line msg with the cause and the
// generic 500 (the cause never reaches the client).
func writeServiceError(w http.ResponseWriter, r *http.Request, msg string, err error) {
	if writeIfCancelled(w, r, err) {
		return
	}
	logx.From(r.Context()).Error(msg, logx.KeyErr, err)
	writeError(w, r, http.StatusInternalServerError, "Internal Server Error")
}

// locSource is the first element of a FastAPI 422 loc (D-062).
type locSource string

const (
	locQuery locSource = "query"
	locBody  locSource = "body"
)

// Loc holds strings and, for a list element, its int index: FastAPI writes
// ["body","affected_sectors",1] with a JSON number (D-239).
type validationItem struct {
	Loc  []any  `json:"loc"`
	Msg  string `json:"msg"`
	Type string `json:"type"`
}

type validationBody struct {
	Detail []validationItem `json:"detail"`
}

// writeValidationError answers 422 in FastAPI's request-validation shape. Parity
// compares only loc; msg and type wording is not part of the contract. A field
// error without a field is about the whole source: loc ["body"] for a body
// that is not a JSON object (D-223).
func writeValidationError(w http.ResponseWriter, r *http.Request, src locSource, ve *domain.ValidationError) {
	items := []validationItem{}
	if ve != nil {
		for _, f := range ve.Fields {
			loc := []any{string(src)}
			if f.Field != "" {
				loc = append(loc, f.Field)
			}
			if f.Index != nil {
				loc = append(loc, *f.Index)
			}
			items = append(items, validationItem{Loc: loc, Msg: f.Msg, Type: f.Type})
		}
	}
	writeJSON(w, r, http.StatusUnprocessableEntity, validationBody{Detail: items})
}
