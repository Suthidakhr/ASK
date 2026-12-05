package httpapi

import "net/http"

const apiVersion = "2.0.0"

// Structs, not maps: encoding/json sorts map keys, and these bodies keep v1's key order.
type rootResponse struct {
	Service string `json:"service"`
	Version string `json:"version"`
	Status  string `json:"status"`
}

type healthResponse struct {
	Status string `json:"status"`
}

func handleRoot(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, rootResponse{Service: "ASK API", Version: apiVersion, Status: "ok"})
}

// No I/O on purpose: /health must never wake the database (D-068).
func handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, healthResponse{Status: "healthy"})
}
