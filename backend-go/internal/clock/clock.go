// Package clock provides an injectable time source and the Asia/Bangkok location.
package clock

import (
	"sync"
	"time"

	// Fallback zone database for hosts without OS zoneinfo (the distroless image has none).
	_ "time/tzdata"
)

type Clock interface {
	Now() time.Time
}

type System struct{}

func (System) Now() time.Time { return time.Now() }

type Fixed struct {
	T time.Time
}

func (f Fixed) Now() time.Time { return f.T }

// Settable is a clock tests move by hand (Set, Advance). Safe for concurrent
// use: the code under test may read it from another goroutine. Production
// code uses System; pure functions use Fixed.
type Settable struct {
	mu sync.Mutex
	t  time.Time
}

func NewSettable(t time.Time) *Settable { return &Settable{t: t} }

func (s *Settable) Now() time.Time {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.t
}

func (s *Settable) Set(t time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.t = t
}

func (s *Settable) Advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.t = s.t.Add(d)
}

var Bangkok = mustLoad("Asia/Bangkok")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("clock: load location " + name + ": " + err.Error())
	}
	return loc
}
