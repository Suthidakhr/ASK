package domain

import (
	"errors"
	"fmt"
	"testing"
)

func TestSentinelsSurviveWrapping(t *testing.T) {
	t.Parallel()
	for _, sentinel := range []error{ErrNotFound, ErrArchived, ErrConflict} {
		wrapped := fmt.Errorf("service: get theme x: %w", fmt.Errorf("store: %w", sentinel))
		if !errors.Is(wrapped, sentinel) {
			t.Errorf("errors.Is(%v, %v) = false", wrapped, sentinel)
		}
	}
	if errors.Is(ErrNotFound, ErrArchived) {
		t.Error("ErrNotFound matches ErrArchived")
	}
}

func TestValidationError(t *testing.T) {
	t.Parallel()
	var err error = &ValidationError{Fields: []FieldError{
		{Field: "affected_sectors", Msg: "at most 3 items", Type: "too_long"},
		{Field: "sentiment", Msg: "must be bullish, bearish or neutral", Type: "literal_error"},
	}}
	wrapped := fmt.Errorf("service: attach analysis: %w", err)

	var ve *ValidationError
	if !errors.As(wrapped, &ve) {
		t.Fatal("errors.As did not find *ValidationError")
	}
	if len(ve.Fields) != 2 {
		t.Errorf("Fields = %v", ve.Fields)
	}
	want := "validation failed: affected_sectors: at most 3 items; sentiment: must be bullish, bearish or neutral"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}

func TestValidationErrorWithIndex(t *testing.T) {
	t.Parallel()
	i := 1
	err := &ValidationError{Fields: []FieldError{
		{Field: "affected_stocks", Index: &i, Msg: "Input should be a valid string", Type: "string_type"},
		{Field: "sentiment", Msg: "bad", Type: "literal_error"},
	}}
	want := "validation failed: affected_stocks[1]: Input should be a valid string; sentiment: bad"
	if got := err.Error(); got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
}
