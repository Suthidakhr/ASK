package domain

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// TimestampLayout is the one wire format for every API timestamp (D-046): UTC,
// always six fraction digits, "Z". v1 (Pydantic) wrote the input's offset and a
// variable number of digits; parity tests therefore compare instants, not strings.
const TimestampLayout = "2006-01-02T15:04:05.000000Z"

// Timestamp is an instant that JSON-encodes in TimestampLayout.
type Timestamp struct {
	t time.Time
}

// NewTimestamp truncates to microseconds, the precision of PostgreSQL timestamptz,
// so a value read back from the database equals the one written.
func NewTimestamp(t time.Time) Timestamp {
	return Timestamp{t: t.UTC().Truncate(time.Microsecond)}
}

func (ts Timestamp) Time() time.Time { return ts.t }

func (ts Timestamp) Equal(other Timestamp) bool { return ts.t.Equal(other.t) }

func (ts Timestamp) String() string { return ts.t.UTC().Format(TimestampLayout) }

// MarshalJSON refuses the zero Timestamp, like Date: an unset time must surface
// as a logged 500 (writeJSON), not reach the frontend as year 1 (D-173).
func (ts Timestamp) MarshalJSON() ([]byte, error) {
	if ts.t.IsZero() {
		return nil, errors.New("domain: zero Timestamp cannot be encoded")
	}
	return []byte(`"` + ts.String() + `"`), nil
}

// UnmarshalJSON accepts RFC 3339 with an explicit offset; a naive datetime is
// rejected, as by v1's AwareDatetime. It is stricter than Pydantic on form (no
// space separator, lowercase t/z or Unix numbers) — DW-32 for Epic 3. JSON null leaves the value unchanged, as
// encoding/json does for its own types — required fields are pointers.
func (ts *Timestamp) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("domain: timestamp must be a string: %w", err)
	}
	t, err := time.Parse(time.RFC3339, s)
	if err != nil {
		return fmt.Errorf("domain: timestamp %q must be RFC 3339 with a time-zone offset", s)
	}
	*ts = NewTimestamp(t)
	return nil
}

// Date is a calendar date with no time zone (brief_date). It is never a time.Time,
// so no zone conversion can shift it.
type Date struct {
	year  int
	month time.Month
	day   int
}

const dateLayout = "2006-01-02"

func NewDate(year int, month time.Month, day int) (Date, error) {
	t := time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
	if t.Year() != year || t.Month() != month || t.Day() != day || year < 1 || year > 9999 {
		return Date{}, fmt.Errorf("domain: invalid date %04d-%02d-%02d", year, int(month), day)
	}
	return Date{year: year, month: month, day: day}, nil
}

// DateOf is the calendar date of t in t's own location; convert t first
// (e.g. t.In(clock.Bangkok)) to choose the zone.
func DateOf(t time.Time) Date {
	y, m, d := t.Date()
	return Date{year: y, month: m, day: d}
}

// ParseDate accepts exactly YYYY-MM-DD.
func ParseDate(s string) (Date, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil || t.Format(dateLayout) != s {
		return Date{}, fmt.Errorf("domain: date %q must be YYYY-MM-DD", s)
	}
	return NewDate(t.Year(), t.Month(), t.Day()) // same 0001–9999 range as NewDate
}

// AddDays is the calendar date n days later (earlier for a negative n), across
// month and year ends; computed at UTC noon, so no zone or DST can shift it.
func (d Date) AddDays(n int) Date {
	return DateOf(time.Date(d.year, d.month, d.day+n, 12, 0, 0, 0, time.UTC))
}

func (d Date) Year() int         { return d.year }
func (d Date) Month() time.Month { return d.month }
func (d Date) Day() int          { return d.day }
func (d Date) String() string    { return fmt.Sprintf("%04d-%02d-%02d", d.year, int(d.month), d.day) }

// MarshalJSON refuses the zero Date: "0000-00-00" is not a date, and a missing
// brief_date must surface as an error, not reach the frontend.
func (d Date) MarshalJSON() ([]byte, error) {
	if d == (Date{}) {
		return nil, errors.New("domain: zero Date cannot be encoded")
	}
	return []byte(`"` + d.String() + `"`), nil
}

func (d *Date) UnmarshalJSON(data []byte) error {
	if bytes.Equal(data, []byte("null")) {
		return nil
	}
	var s string
	if err := json.Unmarshal(data, &s); err != nil {
		return fmt.Errorf("domain: date must be a string: %w", err)
	}
	parsed, err := ParseDate(s)
	if err != nil {
		return err
	}
	*d = parsed
	return nil
}
