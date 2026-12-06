package scheduler

import (
	"math/rand/v2"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
	"github.com/Suthidakhr/ASK/backend-go/internal/jobs"
)

// bkk builds a Bangkok wall-clock instant; every expectation below is also
// written as a UTC literal so the Bangkok ↔ UTC mapping is visible.
func bkk(y int, mo time.Month, d, h, mi, s int) time.Time {
	return time.Date(y, mo, d, h, mi, s, 0, clock.Bangkok)
}

func utc(t *testing.T, s string) time.Time {
	t.Helper()
	v, err := time.Parse(time.RFC3339, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustDaily(t *testing.T, h, m int) DailyAt {
	t.Helper()
	d, err := NewDailyAt(TimeOfDay{h, m})
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func mustEvery(t *testing.T, iv time.Duration) Every {
	t.Helper()
	e, err := NewEvery(iv)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

var weekdays = []time.Weekday{time.Monday, time.Tuesday, time.Wednesday, time.Thursday, time.Friday}

// mustWindow30 is the FR-N01 market-hours window: every 30 min, 09:00–18:30, Mon–Fri.
func mustWindow30(t *testing.T) IntervalInWindow {
	t.Helper()
	w, err := NewIntervalInWindow(30*time.Minute, TimeOfDay{9, 0}, TimeOfDay{18, 30}, weekdays...)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

type slotCase struct {
	name string
	in   time.Time
	want string // UTC
}

func runSlotCases(t *testing.T, s Schedule, recent, next []slotCase) {
	t.Helper()
	for _, tc := range recent {
		t.Run("MostRecentSlot/"+tc.name, func(t *testing.T) {
			t.Parallel()
			got := s.MostRecentSlot(tc.in)
			if want := utc(t, tc.want); !got.Equal(want) || got.Location() != time.UTC {
				t.Errorf("MostRecentSlot(%s) = %s, want %s (UTC)", tc.in, got, want)
			}
		})
	}
	for _, tc := range next {
		t.Run("Next/"+tc.name, func(t *testing.T) {
			t.Parallel()
			got := s.Next(tc.in)
			if want := utc(t, tc.want); !got.Equal(want) || got.Location() != time.UTC {
				t.Errorf("Next(%s) = %s, want %s (UTC)", tc.in, got, want)
			}
		})
	}
}

func TestDailyAt(t *testing.T) {
	t.Parallel()
	runSlotCases(t, mustDaily(t, 7, 0),
		[]slotCase{
			{"Mon 06:59:59 → Sun 07:00", bkk(2026, 6, 22, 6, 59, 59), "2026-06-21T00:00:00Z"},
			{"Mon 07:00:00 → Mon 07:00", bkk(2026, 6, 22, 7, 0, 0), "2026-06-22T00:00:00Z"},
			{"Mon 23:59 → Mon 07:00", bkk(2026, 6, 22, 23, 59, 0), "2026-06-22T00:00:00Z"},
		},
		[]slotCase{
			{"Mon 07:00 → Tue 07:00", bkk(2026, 6, 22, 7, 0, 0), "2026-06-23T00:00:00Z"},
			{"Mon 06:59 → Mon 07:00", bkk(2026, 6, 22, 6, 59, 0), "2026-06-22T00:00:00Z"},
		})
}

func TestDailyAtBangkokDateDiffersFromUTCDate(t *testing.T) {
	t.Parallel()
	slot := mustDaily(t, 3, 30).MostRecentSlot(bkk(2026, 6, 22, 10, 0, 0))
	if want := utc(t, "2026-06-21T20:30:00Z"); !slot.Equal(want) {
		t.Fatalf("slot = %s, want %s", slot, want)
	}
	if got := jobs.DateKey(slot); got != "date:2026-06-22" {
		t.Errorf("DateKey = %q, want date:2026-06-22 (the Bangkok date)", got)
	}
	if got := jobs.Housekeeping(slot).Key; got != "date:2026-06-22" {
		t.Errorf("Housekeeping key = %q, want date:2026-06-22", got)
	}
}

func TestEvery(t *testing.T) {
	t.Parallel()
	runSlotCases(t, mustEvery(t, 2*time.Hour),
		[]slotCase{
			{"Mon 00:00:00 = Bangkok midnight", bkk(2026, 6, 22, 0, 0, 0), "2026-06-21T17:00:00Z"},
			{"Mon 00:59", bkk(2026, 6, 22, 0, 59, 0), "2026-06-21T17:00:00Z"},
			{"Mon 01:00", bkk(2026, 6, 22, 1, 0, 0), "2026-06-21T17:00:00Z"},
			{"Mon 02:00", bkk(2026, 6, 22, 2, 0, 0), "2026-06-21T19:00:00Z"},
			{"Mon 23:59", bkk(2026, 6, 22, 23, 59, 0), "2026-06-22T15:00:00Z"},
		},
		[]slotCase{
			{"Mon 22:00 → Tue 00:00", bkk(2026, 6, 22, 22, 0, 0), "2026-06-22T17:00:00Z"},
			{"Mon 22:30 → Tue 00:00", bkk(2026, 6, 22, 22, 30, 0), "2026-06-22T17:00:00Z"},
		})
}

func TestIntervalInWindow(t *testing.T) {
	t.Parallel()
	runSlotCases(t, mustWindow30(t),
		[]slotCase{
			{"Mon 08:59:59 → Fri 18:30", bkk(2026, 6, 22, 8, 59, 59), "2026-06-19T11:30:00Z"},
			{"Mon 09:00:00", bkk(2026, 6, 22, 9, 0, 0), "2026-06-22T02:00:00Z"},
			{"Mon 09:29:59", bkk(2026, 6, 22, 9, 29, 59), "2026-06-22T02:00:00Z"},
			{"Mon 18:30:00 (end inclusive)", bkk(2026, 6, 22, 18, 30, 0), "2026-06-22T11:30:00Z"},
			{"Mon 18:31", bkk(2026, 6, 22, 18, 31, 0), "2026-06-22T11:30:00Z"},
			{"Mon 23:00", bkk(2026, 6, 22, 23, 0, 0), "2026-06-22T11:30:00Z"},
			{"Sat 12:00 → Fri 18:30", bkk(2026, 6, 20, 12, 0, 0), "2026-06-19T11:30:00Z"},
			{"Sun 23:59 → Fri 18:30", bkk(2026, 6, 21, 23, 59, 0), "2026-06-19T11:30:00Z"},
		},
		[]slotCase{
			{"Fri 18:30 → Mon 09:00", bkk(2026, 6, 19, 18, 30, 0), "2026-06-22T02:00:00Z"},
			{"Mon 08:00 → Mon 09:00", bkk(2026, 6, 22, 8, 0, 0), "2026-06-22T02:00:00Z"},
			{"Mon 09:00 → Mon 09:30", bkk(2026, 6, 22, 9, 0, 0), "2026-06-22T02:30:00Z"},
			{"Mon 18:30 → Tue 09:00", bkk(2026, 6, 22, 18, 30, 0), "2026-06-23T02:00:00Z"},
		})
}

func TestIntervalInWindowEndNotOnGrid(t *testing.T) {
	t.Parallel()
	w, err := NewIntervalInWindow(45*time.Minute, TimeOfDay{9, 0}, TimeOfDay{10, 0}, time.Monday)
	if err != nil {
		t.Fatal(err)
	}
	runSlotCases(t, w,
		[]slotCase{{"Mon 10:00 → Mon 09:45", bkk(2026, 6, 22, 10, 0, 0), "2026-06-22T02:45:00Z"}},
		[]slotCase{{"Mon 09:45 → next Mon 09:00", bkk(2026, 6, 22, 9, 45, 0), "2026-06-29T02:00:00Z"}})
}

func TestOverlappingSlotsShareTheKey(t *testing.T) {
	t.Parallel()
	now := bkk(2026, 6, 22, 10, 0, 0)
	a := mustWindow30(t).MostRecentSlot(now)
	b := mustEvery(t, 2*time.Hour).MostRecentSlot(now)
	if want := utc(t, "2026-06-22T03:00:00Z"); !a.Equal(want) || !b.Equal(want) {
		t.Fatalf("slots = %s, %s, want both %s", a, b, want)
	}
	ka, kb := jobs.IngestNews(a).Key, jobs.IngestNews(b).Key
	if ka != kb || ka != "slot:2026-06-22T03:00:00Z" {
		t.Errorf("keys = %q, %q, want both slot:2026-06-22T03:00:00Z", ka, kb)
	}
}

// Bangkok has no DST: 300 consecutive DailyAt slots across the 2026 US
// (03-08, 11-01) and EU (03-29, 10-25) change dates are exactly 24 h apart.
func TestBangkokHasNoDST(t *testing.T) {
	t.Parallel()
	d := mustDaily(t, 7, 0)
	prev := d.Next(utc(t, "2026-03-01T00:00:00Z"))
	for i := range 300 {
		next := d.Next(prev)
		if got := next.Sub(prev); got != 24*time.Hour {
			t.Fatalf("step %d: %s → %s is %s, want 24h", i, prev, next, got)
		}
		local := next.In(clock.Bangkok)
		if _, off := local.Zone(); local.Hour() != 7 || local.Minute() != 0 || off != 7*3600 {
			t.Fatalf("step %d: %s in Bangkok = %s (offset %d), want 07:00 +07:00", i, next, local, off)
		}
		prev = next
	}
}

func TestSlotsAreUTCWhateverTheInputLocation(t *testing.T) {
	t.Parallel()
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	instant := bkk(2026, 6, 22, 10, 7, 0)
	for name, s := range map[string]Schedule{
		"DailyAt":          mustDaily(t, 7, 0),
		"Every":            mustEvery(t, 2*time.Hour),
		"IntervalInWindow": mustWindow30(t),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for _, f := range []func(time.Time) time.Time{s.MostRecentSlot, s.Next} {
				a, b := f(instant.In(ny)), f(instant.UTC())
				if !a.Equal(b) || a.Location() != time.UTC || b.Location() != time.UTC {
					t.Errorf("New York input → %s, UTC input → %s, want the same UTC instant", a, b)
				}
			}
		})
	}
}

// MostRecentSlot(now) <= now < Next(now) == Next(MostRecentSlot(now)), at
// whole minutes, for one week in 7-minute steps plus every slot instant.
func TestSlotInvariants(t *testing.T) {
	t.Parallel()
	start := bkk(2026, 6, 15, 0, 0, 0)
	end := start.AddDate(0, 0, 7)
	for name, s := range map[string]Schedule{
		"DailyAt":          mustDaily(t, 7, 0),
		"Every":            mustEvery(t, 2*time.Hour),
		"IntervalInWindow": mustWindow30(t),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var instants []time.Time
			for now := start; now.Before(end); now = now.Add(7 * time.Minute) {
				instants = append(instants, now)
			}
			for slot := s.Next(start); slot.Before(end); slot = s.Next(slot) {
				instants = append(instants, slot)
			}
			for _, now := range instants {
				m, n := s.MostRecentSlot(now), s.Next(now)
				if m.After(now) || !n.After(now) || !s.Next(m).Equal(n) || m.Second() != 0 || m.Nanosecond() != 0 {
					t.Fatalf("now %s: MostRecentSlot %s, Next %s, Next(MostRecentSlot) %s", now, m, n, s.Next(m))
				}
			}
		})
	}
}

func TestScheduleValidation(t *testing.T) {
	t.Parallel()
	nineToSix := func(iv time.Duration, start, end TimeOfDay, days ...time.Weekday) error {
		_, err := NewIntervalInWindow(iv, start, end, days...)
		return err
	}
	every := func(iv time.Duration) error { _, err := NewEvery(iv); return err }
	daily := func(at TimeOfDay) error { _, err := NewDailyAt(at); return err }
	tests := []struct {
		name    string
		err     error
		wantErr bool
	}{
		{"every 0", every(0), true},
		{"every 90s", every(90 * time.Second), true},
		{"every 7h (does not divide 24h)", every(7 * time.Hour), true},
		{"every 25h", every(25 * time.Hour), true},
		{"every 30m", every(30 * time.Minute), false},
		{"every 2h", every(2 * time.Hour), false},
		{"every 24h", every(24 * time.Hour), false},
		{"daily 24:00", daily(TimeOfDay{24, 0}), true},
		{"daily 12:60", daily(TimeOfDay{12, 60}), true},
		{"daily -1:00", daily(TimeOfDay{-1, 0}), true},
		{"daily 03:30", daily(TimeOfDay{3, 30}), false},
		{"window start after end", nineToSix(30*time.Minute, TimeOfDay{18, 30}, TimeOfDay{9, 0}, time.Monday), true},
		{"window no days", nineToSix(30*time.Minute, TimeOfDay{9, 0}, TimeOfDay{18, 30}), true},
		{"window weekday 7", nineToSix(30*time.Minute, TimeOfDay{9, 0}, TimeOfDay{18, 30}, time.Weekday(7)), true},
		{"window interval 0", nineToSix(0, TimeOfDay{9, 0}, TimeOfDay{18, 30}, time.Monday), true},
		{"window bad start", nineToSix(30*time.Minute, TimeOfDay{9, 61}, TimeOfDay{18, 30}, time.Monday), true},
		{"window start == end (one slot a day)", nineToSix(30*time.Minute, TimeOfDay{9, 0}, TimeOfDay{9, 0}, time.Monday), false},
		{"zero Every", Every{}.validate(), true},
		{"zero IntervalInWindow", IntervalInWindow{}.validate(), true},
		{"zero DailyAt (00:00 daily)", DailyAt{}.validate(), false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if (tc.err != nil) != tc.wantErr {
				t.Errorf("err = %v, want error: %v", tc.err, tc.wantErr)
			}
		})
	}
}

func TestValidationErrorMessages(t *testing.T) {
	t.Parallel()
	_, errEvery := NewEvery(7 * time.Hour)
	_, errIv := NewEvery(90 * time.Second)
	_, errWindow := NewIntervalInWindow(30*time.Minute, TimeOfDay{18, 30}, TimeOfDay{9, 0}, time.Monday)
	_, errDays := NewIntervalInWindow(30*time.Minute, TimeOfDay{9, 0}, TimeOfDay{18, 30})
	_, errTime := NewDailyAt(TimeOfDay{24, 0})
	for got, want := range map[error]string{
		errEvery:  "scheduler: every 7h0m0s must divide 24h",
		errIv:     "scheduler: interval 1m30s must be a whole number of minutes >= 1m",
		errWindow: "scheduler: window start 18:30 after end 09:00",
		errDays:   "scheduler: window has no weekday",
		errTime:   "scheduler: time of day 24:00 out of range",
	} {
		if got == nil || got.Error() != want {
			t.Errorf("error = %v, want %q", got, want)
		}
	}
}

// isSlotByMinute is a brute-force oracle: is the Bangkok wall-clock minute of
// t a slot of sch? It knows nothing of the day arithmetic in schedule.go.
func isSlotByMinute(sch Schedule, t time.Time) bool {
	b := t.In(clock.Bangkok)
	m := time.Duration(b.Hour())*time.Hour + time.Duration(b.Minute())*time.Minute
	switch x := sch.(type) {
	case DailyAt:
		return m == x.at.offset()
	case Every:
		return m%x.iv == 0
	case IntervalInWindow:
		st, en := x.start.offset(), x.end.offset()
		return x.days[b.Weekday()] && m >= st && m <= en && (m-st)%x.iv == 0
	}
	panic("unknown schedule type")
}

// TestSlotsMatchMinuteOracle compares MostRecentSlot/Next with a minute-by-
// minute walk for random windows (single weekdays, start == end, intervals
// longer than the window), Every and DailyAt grids, across a year end and with
// input in another location (review of 4.4).
func TestSlotsMatchMinuteOracle(t *testing.T) {
	t.Parallel()
	r := rand.New(rand.NewPCG(4, 4)) //nolint:gosec // G404: seeded test sample, not a secret
	var scheds []Schedule
	for _, iv := range []time.Duration{time.Minute, 7 * time.Minute, 30 * time.Minute, 45 * time.Minute, 5 * time.Hour} {
		for range 4 {
			sh, sm := r.IntN(24), r.IntN(60)
			eh := sh + r.IntN(24-sh)
			em := r.IntN(60)
			if eh == sh && em < sm {
				em = sm
			}
			var days []time.Weekday
			for d := range 7 {
				if r.IntN(3) == 0 {
					days = append(days, time.Weekday(d))
				}
			}
			if len(days) == 0 {
				days = []time.Weekday{time.Weekday(r.IntN(7))}
			}
			w, err := NewIntervalInWindow(iv, TimeOfDay{sh, sm}, TimeOfDay{eh, em}, days...)
			if err != nil {
				t.Fatal(err)
			}
			scheds = append(scheds, w)
		}
	}
	for _, iv := range []time.Duration{time.Minute, 90 * time.Minute, 2 * time.Hour, 24 * time.Hour} {
		scheds = append(scheds, mustEvery(t, iv))
	}
	for _, at := range [][2]int{{0, 0}, {3, 30}, {16, 59}, {17, 0}, {23, 59}} {
		scheds = append(scheds, mustDaily(t, at[0], at[1]))
	}
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	base := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) // the sample spans 2026-12-31 → 2027-01-01
	const limit = 8 * 24 * 60                             // minutes: a validated schedule has a slot every 8 days
	for _, sch := range scheds {
		for i := range 200 {
			now := base.Add(time.Duration(r.Int64N(int64(30 * 24 * time.Hour))))
			if i%3 == 0 {
				now = now.Truncate(time.Minute) // exactly on a minute, often on a slot
			}
			if i%5 == 0 {
				now = now.In(ny)
			}
			wantM, wantN := time.Time{}, time.Time{}
			for k, c := 0, now.Truncate(time.Minute); k < limit && wantM.IsZero(); k, c = k+1, c.Add(-time.Minute) {
				if isSlotByMinute(sch, c) {
					wantM = c.UTC()
				}
			}
			for k, c := 0, now.Truncate(time.Minute).Add(time.Minute); k < limit && wantN.IsZero(); k, c = k+1, c.Add(time.Minute) {
				if isSlotByMinute(sch, c) {
					wantN = c.UTC()
				}
			}
			if got := sch.MostRecentSlot(now); !got.Equal(wantM) || got.Location() != time.UTC {
				t.Fatalf("%#v MostRecentSlot(%v) = %v, want %v", sch, now, got, wantM)
			}
			if got := sch.Next(now); !got.Equal(wantN) || got.Location() != time.UTC {
				t.Fatalf("%#v Next(%v) = %v, want %v", sch, now, got, wantN)
			}
		}
	}
}
