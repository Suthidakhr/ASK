package domain

import (
	"errors"
	"strconv"
	"strings"
)

// Sentinels, checked with errors.Is. store turns pgx.ErrNoRows into ErrNotFound,
// so no driver error leaves the store package.
var (
	ErrNotFound = errors.New("not found")
	ErrArchived = errors.New("archived")
	ErrConflict = errors.New("conflict")
	// ErrShuttingDown is returned by the scheduler and the lanes once shutdown
	// began; httpapi answers 503 (Story 4.6, D-356).
	ErrShuttingDown = errors.New("shutting down")
)

// FieldError names one invalid input field by its contract (JSON) name. httpapi
// adds the "query"/"body" prefix of the FastAPI loc. Index is the element of a
// list field (FastAPI's integer loc element, D-239); nil for the field itself.
type FieldError struct {
	Field string
	Index *int
	Msg   string
	Type  string
}

// ValidationError carries every invalid field at once (one 422 lists them all).
type ValidationError struct {
	Fields []FieldError
}

func (e *ValidationError) Error() string {
	parts := make([]string, 0, len(e.Fields))
	for _, f := range e.Fields {
		name := f.Field
		if f.Index != nil {
			name += "[" + strconv.Itoa(*f.Index) + "]"
		}
		parts = append(parts, name+": "+f.Msg)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}
