package jobs

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/clock"
)

func TestKeys(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, got, want string
	}{
		{"slot key from a Bangkok time is UTC", SlotKey(time.Date(2026, 6, 22, 9, 30, 0, 0, clock.Bangkok)), "slot:2026-06-22T02:30:00Z"},
		{"news prompt key", NewsPromptKey("abc", "3"), "news:abc:prompt:3"},
		{"date key at Bangkok midnight", DateKey(time.Date(2026, 6, 21, 17, 30, 0, 0, time.UTC)), "date:2026-06-22"},
		{"date key one second before Bangkok midnight", DateKey(time.Date(2026, 6, 21, 16, 59, 59, 0, time.UTC)), "date:2026-06-21"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.got != tc.want {
				t.Errorf("got %q, want %q", tc.got, tc.want)
			}
		})
	}
}

func TestLaneOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind   Kind
		want   Lane
		wantOK bool
	}{
		{"unknown", "", false},
		{"", "", false},
		{KindAnalyzeArticle, LaneAnalysis, true},
		{KindIngestNews, LaneDefault, true},
		{KindDailyBrief, LaneDefault, true},
		{KindClusterThemes, LaneDefault, true},
		{KindHousekeeping, LaneDefault, true},
		{KindNoop, LaneDefault, true},
	}
	for _, tc := range tests {
		t.Run(string(tc.kind), func(t *testing.T) {
			t.Parallel()
			got, ok := LaneOf(tc.kind)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("LaneOf(%q) = (%q, %v), want (%q, %v)", tc.kind, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestTimeoutOf(t *testing.T) {
	t.Parallel()
	tests := []struct {
		kind   Kind
		want   time.Duration
		wantOK bool
	}{
		{KindIngestNews, 5 * time.Minute, true},
		{KindAnalyzeArticle, 90 * time.Second, true},
		{KindDailyBrief, 3 * time.Minute, true},
		{KindClusterThemes, 3 * time.Minute, true},
		{KindHousekeeping, 2 * time.Minute, true},
		{KindNoop, 2 * time.Minute, true},
		{"no_such_kind", 0, false},
	}
	for _, tc := range tests {
		t.Run(string(tc.kind), func(t *testing.T) {
			t.Parallel()
			got, ok := timeoutOf(tc.kind)
			if got != tc.want || ok != tc.wantOK {
				t.Errorf("timeoutOf(%q) = (%v, %v), want (%v, %v)", tc.kind, got, ok, tc.want, tc.wantOK)
			}
		})
	}
}

func TestSpecBuilders(t *testing.T) {
	t.Parallel()
	slot := time.Date(2026, 6, 22, 9, 30, 0, 0, clock.Bangkok) // 02:30Z
	slotUTC := slot.UTC()
	pub := time.Date(2026, 6, 22, 1, 0, 0, 0, time.UTC)
	slotJSON := `{"v":1,"slot":"2026-06-22T02:30:00Z"}`
	tests := []struct {
		name        string
		spec        Spec
		kind        Kind
		key         string
		maxAttempts int
		runAt       time.Time
		sortAt      time.Time
		payload     string
	}{
		{"ingest", IngestNews(slot), KindIngestNews, "slot:2026-06-22T02:30:00Z", 3, slotUTC, time.Time{}, slotJSON},
		{"analyze", AnalyzeArticle("n1", "3", pub), KindAnalyzeArticle, "news:n1:prompt:3", 5, time.Time{}, pub, `{"v":1,"news_id":"n1"}`},
		{"brief", DailyBrief(slot), KindDailyBrief, "date:2026-06-22", 5, slotUTC, time.Time{}, slotJSON},
		{"themes", ClusterThemes(slot), KindClusterThemes, "date:2026-06-22", 5, slotUTC, time.Time{}, slotJSON},
		{"housekeeping", Housekeeping(slot), KindHousekeeping, "date:2026-06-22", 3, slotUTC, time.Time{}, slotJSON},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := tc.spec
			if s.Kind != tc.kind || s.Key != tc.key || s.MaxAttempts != tc.maxAttempts {
				t.Errorf("spec = %s/%s max %d, want %s/%s max %d", s.Kind, s.Key, s.MaxAttempts, tc.kind, tc.key, tc.maxAttempts)
			}
			if !s.RunAt.Equal(tc.runAt) || !s.SortAt.Equal(tc.sortAt) {
				t.Errorf("RunAt/SortAt = %v/%v, want %v/%v", s.RunAt, s.SortAt, tc.runAt, tc.sortAt)
			}
			b, err := json.Marshal(s.Payload)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.payload {
				t.Errorf("payload = %s, want %s", b, tc.payload)
			}
		})
	}
}

// Overlapping FR-N01 schedules (every 30 min and every 2 h) firing at the same
// instant must collapse into one job (Story 4.4 relies on it).
func TestOverlappingIngestSlotsShareAKey(t *testing.T) {
	t.Parallel()
	inBangkok := time.Date(2026, 6, 22, 10, 0, 0, 0, clock.Bangkok)
	inUTC := time.Date(2026, 6, 22, 3, 0, 0, 0, time.UTC)
	if a, b := IngestNews(inBangkok).Key, IngestNews(inUTC).Key; a != b {
		t.Errorf("keys differ for the same instant: %q vs %q", a, b)
	}
}

func TestDecodeAnalyzeArticle(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		wantErr bool
	}{
		{"version 2", `{"v":2,"news_id":"n1"}`, true},
		{"missing version", `{"news_id":"n1"}`, true},
		{"empty id", `{"v":1,"news_id":""}`, true},
		{"not JSON", `nope`, true},
		{"valid", `{"v":1,"news_id":"n1","retry_with_more_tokens":true}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := DecodeAnalyzeArticle(Job{Kind: KindAnalyzeArticle, Payload: json.RawMessage(tc.payload)})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if !tc.wantErr && (p.V != 1 || p.NewsID != "n1") {
				t.Errorf("payload = %+v", p)
			}
		})
	}
}

func TestDecodeSlot(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		wantErr bool
	}{
		{"version 2", `{"v":2,"slot":"2026-06-22T02:30:00Z"}`, true},
		{"zero slot", `{"v":1,"slot":"0001-01-01T00:00:00Z"}`, true},
		{"missing slot", `{"v":1}`, true},
		{"valid", `{"v":1,"slot":"2026-06-22T09:30:00+07:00"}`, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := DecodeSlot(Job{Kind: KindIngestNews, Payload: json.RawMessage(tc.payload)})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			want := time.Date(2026, 6, 22, 2, 30, 0, 0, time.UTC)
			if !tc.wantErr && (!p.Slot.Equal(want) || p.Slot.Location() != time.UTC) {
				t.Errorf("slot = %v, want %v in UTC", p.Slot, want)
			}
		})
	}
}

func TestDecodeNoop(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name    string
		payload string
		want    NoopPayload
		wantErr bool
	}{
		{"done", `{"v":1,"mode":"done"}`, NoopPayload{V: 1, Mode: NoopModeDone}, false},
		{"retry", `{"v":1,"mode":"retry"}`, NoopPayload{V: 1, Mode: NoopModeRetry}, false},
		{"permanent", `{"v":1,"mode":"permanent"}`, NoopPayload{V: 1, Mode: NoopModePermanent}, false},
		{"sleep 0", `{"v":1,"mode":"done","sleep_ms":0}`, NoopPayload{V: 1, Mode: NoopModeDone}, false},
		{"sleep 60000", `{"v":1,"mode":"done","sleep_ms":60000}`, NoopPayload{V: 1, Mode: NoopModeDone, SleepMS: 60000}, false},
		{"extra key ignored", `{"v":1,"mode":"retry","extra":true}`, NoopPayload{V: 1, Mode: NoopModeRetry}, false},
		{"sleep -1", `{"v":1,"mode":"done","sleep_ms":-1}`, NoopPayload{}, true},
		{"sleep 60001", `{"v":1,"mode":"done","sleep_ms":60001}`, NoopPayload{}, true},
		{"sleep fractional", `{"v":1,"mode":"done","sleep_ms":1.5}`, NoopPayload{}, true},
		{"sleep a string", `{"v":1,"mode":"done","sleep_ms":"10"}`, NoopPayload{}, true},
		{"version 2", `{"v":2,"mode":"done"}`, NoopPayload{}, true},
		{"missing mode", `{"v":1}`, NoopPayload{}, true},
		{"empty mode", `{"v":1,"mode":""}`, NoopPayload{}, true},
		{"unknown mode", `{"v":1,"mode":"explode"}`, NoopPayload{}, true},
		{"not JSON", `nope`, NoopPayload{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p, err := DecodeNoop(Job{ID: 7, Kind: KindNoop, Payload: json.RawMessage(tc.payload)})
			if (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
			if p != tc.want {
				t.Errorf("payload = %+v, want %+v", p, tc.want)
			}
		})
	}
}
