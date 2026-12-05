// Package clock provides an injectable time source and the Asia/Bangkok location.
package clock

import (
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

var Bangkok = mustLoad("Asia/Bangkok")

func mustLoad(name string) *time.Location {
	loc, err := time.LoadLocation(name)
	if err != nil {
		panic("clock: load location " + name + ": " + err.Error())
	}
	return loc
}
