package httpapi

import (
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestWriteJSONAndError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		write      func(w http.ResponseWriter)
		wantStatus int
		wantBody   string
	}{
		{
			name:       "unencodable value becomes a generic 500",
			write:      func(w http.ResponseWriter) { writeJSON(w, http.StatusOK, map[string]float64{"x": math.NaN()}) },
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"detail":"Internal Server Error"}`,
		},
		{
			name:       "error body",
			write:      func(w http.ResponseWriter) { writeError(w, http.StatusNotFound, "Not Found") },
			wantStatus: http.StatusNotFound,
			wantBody:   `{"detail":"Not Found"}`,
		},
		{
			name: "struct keeps field order and has no trailing newline",
			write: func(w http.ResponseWriter) {
				writeJSON(w, http.StatusCreated, struct {
					B string `json:"b"`
					A string `json:"a"`
				}{"1", "2"})
			},
			wantStatus: http.StatusCreated,
			wantBody:   `{"b":"1","a":"2"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			tc.write(rec)
			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}
			if got := rec.Body.String(); got != tc.wantBody {
				t.Errorf("body = %q, want %q", got, tc.wantBody)
			}
			if got := rec.Header().Get("Content-Type"); got != "application/json" {
				t.Errorf("Content-Type = %q, want application/json", got)
			}
		})
	}
}
