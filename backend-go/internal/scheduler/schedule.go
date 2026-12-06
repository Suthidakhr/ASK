// Package scheduler turns typed Asia/Bangkok schedules into job rows: an in-memory due-check every minute, one transaction per due slot. It knows nothing about news (architecture boundaries).
package scheduler

import (
	"errors"
	"fmt"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
)

// Schedule is a typed schedule on the Bangkok calendar (D-012, D-314).
// The unexported method seals it (like store.Tx): only the types of this
// package — DailyAt, Every, IntervalInWindow — exist, so every schedule went
// through a validating constructor or fails validate at Register.
type Schedule interface {
	// MostRecentSlot is the latest slot s with s <= now (inclusive), in UTC.
	MostRecentSlot(now time.Time) time.Time
	// Next is the earliest slot s with s > after (strict), in UTC.
	Next(after time.Time) time.Time
	validate() error
}

// TimeOfDay is a Bangkok wall-clock time, whole minutes.
type TimeOfDay struct {
	Hour, Minute int
}

func (t TimeOfDay) String() string { return fmt.Sprintf("%02d:%02d", t.Hour, t.Minute) }

func (t TimeOfDay) validate() error {
	if t.Hour < 0 || t.Hour > 23 || t.Minute < 0 || t.Minute > 59 {
		return fmt.Errorf("scheduler: time of day %02d:%02d out of range", t.Hour, t.Minute)
	}
	return nil
}

func (t TimeOfDay) offset() time.Duration {
	return time.Duration(t.Hour)*time.Hour + time.Duration(t.Minute)*time.Minute
}

// bkkDay is Bangkok midnight of t's Bangkok date. Bangkok has no DST, so every
// Bangkok day is 24 h; days are still built with time.Date in the location, so
// the arithmetic stays correct by construction.
func bkkDay(t time.Time) time.Time {
	y, m, d := t.In(clock.Bangkok).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, clock.Bangkok)
}

func addDays(day time.Time, n int) time.Time { return day.AddDate(0, 0, n) }

func validateInterval(iv time.Duration) error {
	if iv < time.Minute || iv%time.Minute != 0 {
		return fmt.Errorf("scheduler: interval %s must be a whole number of minutes >= 1m", iv)
	}
	return nil
}

// DailyAt fires once per Bangkok day at a fixed time. The zero value (00:00
// daily) is valid.
type DailyAt struct {
	at TimeOfDay
}

func NewDailyAt(at TimeOfDay) (DailyAt, error) {
	d := DailyAt{at: at}
	if err := d.validate(); err != nil {
		return DailyAt{}, err
	}
	return d, nil
}

func (d DailyAt) validate() error { return d.at.validate() }

func (d DailyAt) MostRecentSlot(now time.Time) time.Time {
	day := bkkDay(now)
	s := day.Add(d.at.offset())
	if s.After(now) {
		s = addDays(day, -1).Add(d.at.offset())
	}
	return s.UTC()
}

func (d DailyAt) Next(after time.Time) time.Time {
	day := bkkDay(after)
	s := day.Add(d.at.offset())
	if !s.After(after) {
		s = addDays(day, 1).Add(d.at.offset())
	}
	return s.UTC()
}

// Every fires at Bangkok midnight + k × interval. The interval divides 24 h, so
// the grid is the same every day (2 h → 00:00, 02:00, …, 22:00).
type Every struct {
	iv time.Duration
}

func NewEvery(interval time.Duration) (Every, error) {
	e := Every{iv: interval}
	if err := e.validate(); err != nil {
		return Every{}, err
	}
	return e, nil
}

func (e Every) validate() error {
	if err := validateInterval(e.iv); err != nil {
		return err
	}
	if (24*time.Hour)%e.iv != 0 {
		return fmt.Errorf("scheduler: every %s must divide 24h", e.iv)
	}
	return nil
}

func (e Every) MostRecentSlot(now time.Time) time.Time {
	day := bkkDay(now)
	// Duration / Duration is an integer count (truncated): the floor here, as
	// both are non-negative.
	return day.Add(now.Sub(day) / e.iv * e.iv).UTC()
}

func (e Every) Next(after time.Time) time.Time {
	return e.MostRecentSlot(after).Add(e.iv)
}

// IntervalInWindow fires every interval from start up to and including end
// (when end is on the grid) on the given Bangkok weekdays. The window does not
// cross midnight.
type IntervalInWindow struct {
	iv         time.Duration
	start, end TimeOfDay
	days       [7]bool // indexed by time.Weekday
}

func NewIntervalInWindow(interval time.Duration, start, end TimeOfDay, days ...time.Weekday) (IntervalInWindow, error) {
	w := IntervalInWindow{iv: interval, start: start, end: end}
	for _, d := range days {
		if d < time.Sunday || d > time.Saturday {
			return IntervalInWindow{}, fmt.Errorf("scheduler: weekday %d out of range", int(d))
		}
		w.days[d] = true
	}
	if err := w.validate(); err != nil {
		return IntervalInWindow{}, err
	}
	return w, nil
}

func (w IntervalInWindow) validate() error {
	if err := validateInterval(w.iv); err != nil {
		return err
	}
	if err := w.start.validate(); err != nil {
		return err
	}
	if err := w.end.validate(); err != nil {
		return err
	}
	if w.start.offset() > w.end.offset() {
		return fmt.Errorf("scheduler: window start %s after end %s", w.start, w.end)
	}
	for _, on := range w.days {
		if on {
			return nil
		}
	}
	return errors.New("scheduler: window has no weekday")
}

// bounds returns the first and the last slot of the window on day.
func (w IntervalInWindow) bounds(day time.Time) (first, last time.Time) {
	first = day.Add(w.start.offset())
	span := w.end.offset() - w.start.offset()
	return first, first.Add(span / w.iv * w.iv)
}

// The weekday is the Bangkok one: Mon 06:00 Bangkok is still Sunday in UTC.
func (w IntervalInWindow) MostRecentSlot(now time.Time) time.Time {
	today := bkkDay(now)
	for i := range 8 {
		day := addDays(today, -i)
		if !w.days[day.Weekday()] {
			continue
		}
		first, last := w.bounds(day)
		if i > 0 {
			return last.UTC()
		}
		switch {
		case now.Before(first):
			continue
		case !now.Before(last):
			return last.UTC()
		default:
			return first.Add(now.Sub(first) / w.iv * w.iv).UTC()
		}
	}
	panic("scheduler: unreachable: validated window has no slot in 8 days")
}

func (w IntervalInWindow) Next(after time.Time) time.Time {
	today := bkkDay(after)
	for i := range 8 {
		day := addDays(today, i)
		if !w.days[day.Weekday()] {
			continue
		}
		first, last := w.bounds(day)
		if i > 0 {
			return first.UTC()
		}
		switch {
		case after.Before(first):
			return first.UTC()
		case !after.Before(last):
			continue
		default:
			return first.Add((after.Sub(first)/w.iv + 1) * w.iv).UTC()
		}
	}
	panic("scheduler: unreachable: validated window has no slot in 8 days")
}
