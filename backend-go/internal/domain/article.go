package domain

import "strings"

// Validate checks the article as v1's NewsIngestPayload did, plus the two
// v2-only rules of D-224; every invalid field is listed once, in v1 field
// order. It returns nil (never a typed nil inside an error) when valid.
// The webhook and the RSS job both call it through service.News.Ingest.
func (a NewArticle) Validate() *ValidationError {
	var fields []FieldError
	add := func(field, msg, typ string) {
		fields = append(fields, FieldError{Field: field, Msg: msg, Type: typ})
	}
	// v1 min_length=1: whitespace-only is accepted (D-223).
	required := func(field, v string) {
		switch {
		case v == "":
			add(field, "String should have at least 1 character", "string_too_short")
		case hasNUL(v):
			add(field, nulMsg(field), "value_error")
		}
	}

	required("headline", a.Headline)
	required("source", a.Source)
	switch {
	case !strings.HasPrefix(a.SourceURL, "http://") && !strings.HasPrefix(a.SourceURL, "https://"):
		add("source_url", "Value error, source_url must be a valid HTTP or HTTPS URL", "value_error")
	case hasNUL(a.SourceURL):
		add("source_url", nulMsg("source_url"), "value_error")
	}
	if a.PublishedAt.IsZero() {
		add("published_at", "Field required", "missing")
	}
	if !a.Category.Valid() {
		add("category", CategoryLiteralMsg(), "literal_error")
	}
	switch {
	case a.Content == "":
		add("content", "String should have at least 1 character", "string_too_short")
	case hasNUL(a.Content):
		add("content", nulMsg("content"), "value_error")
	case NormalizeContent(a.Content) == "":
		// Would hash to SHA-256("") and be reported as a duplicate of any other
		// such article (D-224).
		add("content", "Value error, content has no text once HTML is removed", "value_error")
	}
	if hasNUL(a.Summary) {
		add("summary", nulMsg("summary"), "value_error")
	}

	if len(fields) == 0 {
		return nil
	}
	return &ValidationError{Fields: fields}
}

// PostgreSQL text cannot store NUL; refusing it here turns a 500 into a 422 (D-224).
func hasNUL(s string) bool { return strings.IndexByte(s, 0) >= 0 }

func nulMsg(field string) string {
	return "Value error, " + field + " must not contain a NUL character"
}
