package domain

import (
	"encoding/json"
	"testing"
	"time"
)

func TestTimestampEncodesPinnedUTCLayout(t *testing.T) {
	t.Parallel()
	bangkok := time.FixedZone("ICT", 7*60*60)
	tests := []struct {
		name string
		in   time.Time
		want string
	}{
		{"AC example: non-UTC instant with a half second", time.Date(2026, 6, 22, 10, 0, 0, 500_000_000, bangkok), `"2026-06-22T03:00:00.500000Z"`},
		{"whole second still has six digits", time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC), `"2026-06-22T03:00:00.000000Z"`},
		{"nanoseconds are truncated, not rounded", time.Date(2026, 6, 22, 3, 0, 0, 999_999_999, time.UTC), `"2026-06-22T03:00:00.999999Z"`},
		{"offset crossing midnight changes the date", time.Date(2026, 6, 22, 1, 30, 0, 0, bangkok), `"2026-06-21T18:30:00.000000Z"`},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := json.Marshal(NewTimestamp(tc.in))
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(got) != tc.want {
				t.Errorf("Marshal = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestTimestampZeroRefusesToEncode(t *testing.T) {
	t.Parallel()
	if got, err := json.Marshal(NewTimestamp(time.Time{})); err == nil {
		t.Errorf("Marshal(zero) = %s, want an error", got)
	}
	if got, err := json.Marshal(Timestamp{}); err == nil {
		t.Errorf("Marshal(Timestamp{}) = %s, want an error", got)
	}
}

func TestTimestampValueInsideAStruct(t *testing.T) {
	t.Parallel()
	in := time.Date(2026, 6, 22, 10, 0, 0, 500_000_000, time.FixedZone("ICT", 7*60*60))
	got, err := json.Marshal(struct {
		At  Timestamp  `json:"at"`
		Ptr *Timestamp `json:"ptr"`
	}{At: NewTimestamp(in)})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"at":"2026-06-22T03:00:00.500000Z","ptr":null}`; string(got) != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestTimestampDecode(t *testing.T) {
	t.Parallel()
	want := time.Date(2026, 6, 21, 9, 0, 0, 0, time.UTC)
	accepted := []string{
		`"2026-06-21T09:00:00Z"`,
		`"2026-06-21T16:00:00+07:00"`,
		`"2026-06-21T09:00:00.000000Z"`,
		`"2026-06-21T05:00:00-04:00"`,
		`"2026-06-21T09:00:00.0000000001Z"`, // below a microsecond: truncated
	}
	for _, in := range accepted {
		var ts Timestamp
		if err := json.Unmarshal([]byte(in), &ts); err != nil {
			t.Errorf("Unmarshal(%s): %v", in, err)
			continue
		}
		if !ts.Time().Equal(want) || ts.Time().Location() != time.UTC {
			t.Errorf("Unmarshal(%s) = %v, want %v in UTC", in, ts.Time(), want)
		}
	}
	rejected := []string{
		`"2026-06-21T09:00:00"`,        // naive
		`"2026-06-21T09:00:00.123456"`, // naive with fraction
		`"2026-06-21"`,                 // date only
		`"2026-06-21 09:00:00Z"`,       // space separator
		`""`,
		`"yesterday"`,
		`1750496400`,
		`true`,
	}
	for _, in := range rejected {
		var ts Timestamp
		if err := json.Unmarshal([]byte(in), &ts); err == nil {
			t.Errorf("Unmarshal(%s) = %v, want an error", in, ts.Time())
		}
	}
}

func TestTimestampDecodeNullKeepsValue(t *testing.T) {
	t.Parallel()
	orig := NewTimestamp(time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC))
	ts := orig
	if err := json.Unmarshal([]byte(`null`), &ts); err != nil {
		t.Fatal(err)
	}
	if !ts.Equal(orig) {
		t.Errorf("null changed the value to %v", ts)
	}
	var p *Timestamp
	if err := json.Unmarshal([]byte(`null`), &p); err != nil || p != nil {
		t.Errorf("null into *Timestamp = %v, %v; want nil, nil", p, err)
	}
}

func TestTimestampRoundTrip(t *testing.T) {
	t.Parallel()
	orig := NewTimestamp(time.Date(2026, 6, 22, 10, 0, 0, 123_456_789, time.FixedZone("ICT", 7*60*60)))
	data, err := json.Marshal(orig)
	if err != nil {
		t.Fatal(err)
	}
	var back Timestamp
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	if !back.Equal(orig) || back.Time() != orig.Time() {
		t.Errorf("round trip %v → %s → %v", orig, data, back)
	}
}

func TestDateEncodeDecode(t *testing.T) {
	t.Parallel()
	d, err := NewDate(2026, time.June, 2)
	if err != nil {
		t.Fatal(err)
	}
	got, err := json.Marshal(struct {
		BriefDate Date `json:"brief_date"`
	}{d})
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"brief_date":"2026-06-02"}`; string(got) != want {
		t.Errorf("Marshal = %s, want %s", got, want)
	}
	var back Date
	if err := json.Unmarshal([]byte(`"2026-06-02"`), &back); err != nil || back != d {
		t.Errorf("Unmarshal = %v, %v; want %v", back, err, d)
	}
	if back.Year() != 2026 || back.Month() != time.June || back.Day() != 2 {
		t.Errorf("fields = %d-%d-%d", back.Year(), back.Month(), back.Day())
	}
}

func TestDateRejects(t *testing.T) {
	t.Parallel()
	for _, in := range []string{`"2026-6-2"`, `"2026-06-22T00:00:00Z"`, `"2026-02-30"`, `"22/06/2026"`, `"0000-01-01"`, `""`, `20260622`} {
		var d Date
		if err := json.Unmarshal([]byte(in), &d); err == nil {
			t.Errorf("Unmarshal(%s) = %v, want an error", in, d)
		}
	}
	if _, err := NewDate(2026, time.February, 30); err == nil {
		t.Error("NewDate(2026-02-30) accepted")
	}
	if _, err := NewDate(0, time.January, 1); err == nil {
		t.Error("NewDate(0000-01-01) accepted")
	}
	if _, err := json.Marshal(Date{}); err == nil {
		t.Error("Marshal(zero Date) succeeded, want an error")
	}
}

func TestDateOfUsesTheTimesLocation(t *testing.T) {
	t.Parallel()
	bangkok, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Fatal(err)
	}
	instant := time.Date(2026, 6, 21, 18, 30, 0, 0, time.UTC) // 01:30 on 22 June in Bangkok
	if got := DateOf(instant.In(bangkok)).String(); got != "2026-06-22" {
		t.Errorf("Bangkok date = %s, want 2026-06-22", got)
	}
	if got := DateOf(instant).String(); got != "2026-06-21" {
		t.Errorf("UTC date = %s, want 2026-06-21", got)
	}
}

func TestDateAddDays(t *testing.T) {
	t.Parallel()
	tests := []struct {
		from string
		n    int
		want string
	}{
		{"2026-06-22", -1, "2026-06-21"},
		{"2026-06-22", 0, "2026-06-22"},
		{"2026-07-01", -1, "2026-06-30"},
		{"2026-01-01", -1, "2025-12-31"},
		{"2025-12-31", 1, "2026-01-01"},
		{"2028-03-01", -1, "2028-02-29"},
		{"2026-03-01", -1, "2026-02-28"},
		{"2026-06-22", 10, "2026-07-02"},
	}
	for _, tc := range tests {
		d, err := ParseDate(tc.from)
		if err != nil {
			t.Fatal(err)
		}
		if got := d.AddDays(tc.n).String(); got != tc.want {
			t.Errorf("%s.AddDays(%d) = %s, want %s", tc.from, tc.n, got, tc.want)
		}
	}
}
