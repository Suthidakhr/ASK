package domain

import "strconv"

// FR-A01 limits on one analysis. The webhook refuses more with a 422 (D-047);
// the Epic 6 worker drops the extra items instead (N2 rule) — same numbers.
const (
	MaxAffectedSectors = 3
	MaxAffectedStocks  = 5
)

// TooLongMsg is Pydantic's too_long message for a list of n items when at most
// max are allowed.
func TooLongMsg(maxItems, n int) string {
	return "List should have at most " + strconv.Itoa(maxItems) + " items after validation, not " + strconv.Itoa(n)
}

// Validate checks an analysis as v1's AIAnalysisPayload did, plus the D-047
// list limits and the D-224 NUL rule; every invalid field is listed once, in
// v1 field order, except that each bad list element gets its own error with
// its Index (D-239). It returns nil (never a typed nil inside an error) when
// valid. news_id is not part of the analysis; the service checks it.
func (a AIAnalysis) Validate() *ValidationError {
	var fields []FieldError
	add := func(field string, index *int, msg, typ string) {
		fields = append(fields, FieldError{Field: field, Index: index, Msg: msg, Type: typ})
	}

	// v1 min_length=1: whitespace-only is accepted.
	switch {
	case a.Summary == "":
		add("summary", nil, "String should have at least 1 character", "string_too_short")
	case hasNUL(a.Summary):
		add("summary", nil, nulMsg("summary"), "value_error")
	}
	list := func(field string, xs []string, maxItems int) {
		if len(xs) > maxItems {
			add(field, nil, TooLongMsg(maxItems, len(xs)), "too_long")
			return
		}
		for i, x := range xs {
			if hasNUL(x) {
				add(field, &i, nulMsg(field), "value_error")
			}
		}
	}
	list("affected_sectors", a.AffectedSectors, MaxAffectedSectors)
	list("affected_stocks", a.AffectedStocks, MaxAffectedStocks)
	if !a.Sentiment.Valid() {
		add("sentiment", nil, SentimentLiteralMsg(), "literal_error")
	}
	if a.AnalysisAt.IsZero() {
		add("analysis_at", nil, "Field required", "missing")
	}

	if len(fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: fields}
}
