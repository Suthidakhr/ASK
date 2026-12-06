package domain

import (
	"strconv"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func validAnalysis() AIAnalysis {
	return AIAnalysis{
		Summary:         "กนง. คงดอกเบี้ย ส่งผลบวกต่อกลุ่มธนาคาร",
		AffectedSectors: []string{"Banking", "Finance"},
		AffectedStocks:  []string{"KBANK", "SCB"},
		Sentiment:       SentimentBullish,
		AnalysisAt:      time.Date(2026, 6, 21, 9, 5, 0, 0, time.UTC),
	}
}

// indexedFieldsOf is fieldsOf plus the element index, so "affected_stocks[1]:value_error".
func indexedFieldsOf(ve *ValidationError) []string {
	if ve == nil {
		return nil
	}
	out := make([]string, 0, len(ve.Fields))
	for _, f := range ve.Fields {
		name := f.Field
		if f.Index != nil {
			name += "[" + strconv.Itoa(*f.Index) + "]"
		}
		out = append(out, name+":"+f.Type)
	}
	return out
}

func TestAIAnalysisValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(a *AIAnalysis)
		want   []string
	}{
		{"4 sectors (D-047)", func(a *AIAnalysis) { a.AffectedSectors = []string{"a", "b", "c", "d"} }, []string{"affected_sectors:too_long"}},
		{"6 stocks (D-047)", func(a *AIAnalysis) { a.AffectedStocks = []string{"A", "B", "C", "D", "E", "F"} }, []string{"affected_stocks:too_long"}},
		{"too many: elements not checked", func(a *AIAnalysis) { a.AffectedSectors = []string{"\x00", "b", "c", "d"} }, []string{"affected_sectors:too_long"}},
		{"NUL in a sector at index 1", func(a *AIAnalysis) { a.AffectedSectors = []string{"ok", "a\x00"} }, []string{"affected_sectors[1]:value_error"}},
		{"NUL in two stocks: each index, in order", func(a *AIAnalysis) { a.AffectedStocks = []string{"\x00", "X", "\x00"} }, []string{"affected_stocks[0]:value_error", "affected_stocks[2]:value_error"}},
		{"empty summary", func(a *AIAnalysis) { a.Summary = "" }, []string{"summary:string_too_short"}},
		{"NUL in summary", func(a *AIAnalysis) { a.Summary = "x\x00" }, []string{"summary:value_error"}},
		{"sentiment in other case", func(a *AIAnalysis) { a.Sentiment = "Bullish" }, []string{"sentiment:literal_error"}},
		{"empty sentiment", func(a *AIAnalysis) { a.Sentiment = "" }, []string{"sentiment:literal_error"}},
		{"zero analysis_at", func(a *AIAnalysis) { a.AnalysisAt = time.Time{} }, []string{"analysis_at:missing"}},
		{
			"several at once: v1 order",
			func(a *AIAnalysis) {
				*a = AIAnalysis{AffectedSectors: []string{"a", "b", "c", "d"}, AffectedStocks: []string{"\x00"}, Sentiment: "up"}
			},
			[]string{"summary:string_too_short", "affected_sectors:too_long", "affected_stocks[0]:value_error", "sentiment:literal_error", "analysis_at:missing"},
		},
		{"exactly 3 sectors and 5 stocks accepted", func(a *AIAnalysis) {
			a.AffectedSectors = []string{"a", "b", "c"}
			a.AffectedStocks = []string{"A", "B", "C", "D", "E"}
		}, nil},
		{"empty lists accepted", func(a *AIAnalysis) { a.AffectedSectors, a.AffectedStocks = []string{}, nil }, nil},
		{"empty-string and duplicate elements accepted (v1)", func(a *AIAnalysis) { a.AffectedStocks = []string{"", "KBANK", "KBANK"} }, nil},
		{"whitespace summary accepted (v1 min_length=1)", func(a *AIAnalysis) { a.Summary = "   " }, nil},
		{"each sentiment accepted", func(a *AIAnalysis) { a.Sentiment = SentimentNeutral }, nil},
		{"valid", func(*AIAnalysis) {}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := validAnalysis()
			tc.mutate(&a)
			ve := a.Validate()
			if diff := cmp.Diff(tc.want, indexedFieldsOf(ve)); diff != "" {
				t.Errorf("fields (-want +got):\n%s", diff)
			}
			if tc.want == nil && ve != nil {
				t.Errorf("Validate() = %v, want nil", ve)
			}
		})
	}
}

func TestAnalysisMessages(t *testing.T) {
	t.Parallel()
	if got, want := TooLongMsg(MaxAffectedSectors, 4), "List should have at most 3 items after validation, not 4"; got != want {
		t.Errorf("TooLongMsg = %q, want %q", got, want)
	}
	if got, want := SentimentLiteralMsg(), "Input should be 'bullish', 'bearish' or 'neutral'"; got != want {
		t.Errorf("SentimentLiteralMsg = %q, want %q", got, want)
	}
}
