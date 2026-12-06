package clock_test

import (
	"go/parser"
	"go/token"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
)

var _ clock.Clock = clock.System{}
var _ clock.Clock = clock.Fixed{}
var _ clock.Clock = (*clock.Settable)(nil)

func TestFixedReturnsItsInstant(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	c := clock.Fixed{T: want}
	if got := c.Now(); !got.Equal(want) {
		t.Fatalf("Fixed.Now() = %v, want %v", got, want)
	}
}

func TestSettableMovesOnlyWhenTold(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	c := clock.NewSettable(start)
	if got := c.Now(); !got.Equal(start) {
		t.Fatalf("Now() = %v, want %v", got, start)
	}
	c.Advance(90 * time.Second)
	if got, want := c.Now(), start.Add(90*time.Second); !got.Equal(want) {
		t.Fatalf("after Advance(90s) Now() = %v, want %v", got, want)
	}
	later := time.Date(2026, 6, 23, 0, 0, 0, 0, time.UTC)
	c.Set(later)
	if got := c.Now(); !got.Equal(later) {
		t.Fatalf("after Set Now() = %v, want %v", got, later)
	}
}

// Run under -race: Advance and Now from two goroutines must not race.
func TestSettableIsSafeForConcurrentUse(t *testing.T) {
	t.Parallel()
	start := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	c := clock.NewSettable(start)
	const n = 1000
	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for range n {
			c.Advance(time.Second)
		}
	}()
	go func() {
		defer wg.Done()
		for range n {
			_ = c.Now()
		}
	}()
	wg.Wait()
	if got, want := c.Now(), start.Add(n*time.Second); !got.Equal(want) {
		t.Fatalf("Now() = %v, want %v", got, want)
	}
}

func TestSystemReturnsCurrentTime(t *testing.T) {
	t.Parallel()
	before := time.Now()
	got := clock.System{}.Now()
	after := time.Now()
	if got.Before(before) || got.After(after) {
		t.Fatalf("System.Now() = %v, want between %v and %v", got, before, after)
	}
}

func TestBangkokLocation(t *testing.T) {
	t.Parallel()
	if got := clock.Bangkok.String(); got != "Asia/Bangkok" {
		t.Fatalf("Bangkok.String() = %q, want %q", got, "Asia/Bangkok")
	}
}

func TestBangkokConversion(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name     string
		utc      time.Time
		wantTime string
		wantDate string
	}{
		{
			name:     "contract instant",
			utc:      time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC),
			wantTime: "2026-06-22T10:00:00+07:00",
			wantDate: "2026-06-22",
		},
		{
			name:     "Bangkok midnight",
			utc:      time.Date(2026, 6, 21, 17, 0, 0, 0, time.UTC),
			wantTime: "2026-06-22T00:00:00+07:00",
			wantDate: "2026-06-22",
		},
		{
			name:     "one second before Bangkok midnight",
			utc:      time.Date(2026, 6, 21, 16, 59, 59, 0, time.UTC),
			wantTime: "2026-06-21T23:59:59+07:00",
			wantDate: "2026-06-21",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			local := tc.utc.In(clock.Bangkok)
			if got := local.Format(time.RFC3339); got != tc.wantTime {
				t.Errorf("time = %s, want %s", got, tc.wantTime)
			}
			if got := local.Format(time.DateOnly); got != tc.wantDate {
				t.Errorf("date = %s, want %s", got, tc.wantDate)
			}
		})
	}
}

// The OS zoneinfo directories are an unexported list inside package time, so a
// test cannot hide them; instead it guards the blank import that links Go's
// embedded zone database as the fallback for hosts without zoneinfo.
func TestClockEmbedsTZData(t *testing.T) {
	t.Parallel()
	f, err := parser.ParseFile(token.NewFileSet(), "clock.go", nil, parser.ImportsOnly)
	if err != nil {
		t.Fatalf("parse clock.go: %v", err)
	}
	for _, imp := range f.Imports {
		path, err := strconv.Unquote(imp.Path.Value)
		if err != nil {
			t.Fatalf("unquote import %s: %v", imp.Path.Value, err)
		}
		if path == "time/tzdata" && imp.Name != nil && imp.Name.Name == "_" {
			return
		}
	}
	t.Fatal(`clock.go must blank-import "time/tzdata"`)
}
