// Package httpapi is the HTTP layer: routes, middleware, response helpers and
// the server lifecycle.
package httpapi

import (
	"encoding/json"
	"net/http"
)

const internalErrorBody = `{"detail":"Internal Server Error"}`

type errorBody struct {
	Detail string `json:"detail"`
}

// json.Marshal rather than an Encoder: the body has no trailing newline, so it
// is byte-identical to FastAPI's.
func writeJSON(w http.ResponseWriter, status int, v any) {
	body, err := json.Marshal(v)
	if err != nil {
		status, body = http.StatusInternalServerError, []byte(internalErrorBody)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(body) // a write error means the client has gone; nothing left to do
}

func writeError(w http.ResponseWriter, status int, detail string) {
	writeJSON(w, status, errorBody{Detail: detail})
}
