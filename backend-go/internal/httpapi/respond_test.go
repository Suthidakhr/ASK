package httpapi

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

func TestWriteJSONAndError(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name       string
		write      func(w http.ResponseWriter, r *http.Request)
		wantStatus int
		wantBody   string
	}{
		{
			name: "unencodable value becomes a generic 500",
			write: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, r, http.StatusOK, map[string]float64{"x": math.NaN()})
			},
			wantStatus: http.StatusInternalServerError,
			wantBody:   `{"detail":"Internal Server Error"}`,
		},
		{
			name:       "error body",
			write:      func(w http.ResponseWriter, r *http.Request) { writeError(w, r, http.StatusNotFound, "Not Found") },
			wantStatus: http.StatusNotFound,
			wantBody:   `{"detail":"Not Found"}`,
		},
		{
			name: "struct keeps field order and has no trailing newline",
			write: func(w http.ResponseWriter, r *http.Request) {
				writeJSON(w, r, http.StatusCreated, struct {
					B string `json:"b"`
					A string `json:"a"`
				}{"1", "2"})
			},
			wantStatus: http.StatusCreated,
			wantBody:   `{"b":"1","a":"2"}`,
		},
		{
			name: "query validation error",
			write: func(w http.ResponseWriter, r *http.Request) {
				writeValidationError(w, r, locQuery, &domain.ValidationError{Fields: []domain.FieldError{
					{Field: "limit", Msg: "Input should be greater than or equal to 1", Type: "greater_than_equal"},
				}})
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"detail":[{"loc":["query","limit"],"msg":"Input should be greater than or equal to 1","type":"greater_than_equal"}]}`,
		},
		{
			name: "body validation error lists every field in order",
			write: func(w http.ResponseWriter, r *http.Request) {
				writeValidationError(w, r, locBody, &domain.ValidationError{Fields: []domain.FieldError{
					{Field: "headline", Msg: "Field required", Type: "missing"},
					{Field: "source_url", Msg: "must be an http(s) URL", Type: "value_error"},
				}})
			},
			wantStatus: http.StatusUnprocessableEntity,
			wantBody: `{"detail":[{"loc":["body","headline"],"msg":"Field required","type":"missing"},` +
				`{"loc":["body","source_url"],"msg":"must be an http(s) URL","type":"value_error"}]}`,
		},
		{
			name:       "validation error without fields still encodes a list",
			write:      func(w http.ResponseWriter, r *http.Request) { writeValidationError(w, r, locBody, nil) },
			wantStatus: http.StatusUnprocessableEntity,
			wantBody:   `{"detail":[]}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			rec := httptest.NewRecorder()
			tc.write(rec, httptest.NewRequest(http.MethodGet, "/", nil))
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

func TestWriteJSONLogsEncodeFailure(t *testing.T) {
	t.Parallel()
	var buf bytes.Buffer
	logger := logx.New(&buf, slog.LevelDebug).With(logx.KeyRequestID, "req-1")
	r := httptest.NewRequest(http.MethodGet, "/", nil)
	r = r.WithContext(logx.NewContext(r.Context(), logger))

	writeJSON(httptest.NewRecorder(), r, http.StatusOK, map[string]float64{"x": math.Inf(1)})

	lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("want one log line, got %q", buf.String())
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatal(err)
	}
	if entry["level"] != "ERROR" || entry["msg"] != "response encode failed" || entry[logx.KeyRequestID] != "req-1" {
		t.Errorf("log line = %v", entry)
	}
	if errText, _ := entry[logx.KeyErr].(string); !strings.Contains(errText, "unsupported value") {
		t.Errorf("err = %q, want the json error", errText)
	}
}
