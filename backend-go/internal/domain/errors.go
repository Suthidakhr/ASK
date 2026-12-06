package domain

import (
	"errors"
	"strings"
)

// Sentinels, checked with errors.Is. store turns pgx.ErrNoRows into ErrNotFound,
// so no driver error leaves the store package.
var (
	ErrNotFound = errors.New("not found")
	ErrArchived = errors.New("archived")
	ErrConflict = errors.New("conflict")
)

// FieldError names one invalid input field by its contract (JSON) name. httpapi
// adds the "query"/"body" prefix of the FastAPI loc.
type FieldError struct {
	Field string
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
		parts = append(parts, f.Field+": "+f.Msg)
	}
	return "validation failed: " + strings.Join(parts, "; ")
}
