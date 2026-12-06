package httpapi

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"slices"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

// NewsIngester stores an article unless it is a duplicate; *service.News
// implements it (D-226).
type NewsIngester interface {
	Ingest(ctx context.Context, a domain.NewArticle) (domain.IngestResult, error)
}

// ingestFieldOrder is v1's NewsIngestPayload declaration order: FastAPI lists
// the invalid fields in it.
var ingestFieldOrder = []string{"headline", "source", "source_url", "published_at", "category", "content", "summary", "featured"}

// handleNewsIngest is POST /webhooks/news-ingest. The machine guard (rate
// limit, then bearer token) has already run, so an unauthenticated body is
// never read.
func handleNewsIngest(ingest NewsIngester) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readWebhookBody(w, r, "news ingest read failed")
		if !ok {
			return
		}
		article, ve := decodeNewsIngest(body)
		if ve != nil {
			writeValidationError(w, r, locBody, ve)
			return
		}
		res, err := ingest.Ingest(r.Context(), article)
		if err != nil {
			var ve *domain.ValidationError
			if errors.As(err, &ve) {
				writeValidationError(w, r, locBody, ve)
				return
			}
			writeServiceError(w, r, "news ingest failed", err)
			return
		}
		// One line per ingest names the article and the key that matched
		// (D-228); never the headline or body.
		msg := "news ingested"
		if res.Status == domain.IngestDuplicate {
			msg = "news ingest duplicate: " + res.MatchedBy
		}
		logx.From(r.Context()).Info(msg, logx.KeyNewsID, res.ID)
		writeJSON(w, r, http.StatusOK, WebhookIngestResponse{EventID: res.ID, Status: res.Status})
	}
}

// readWebhookBody reads the whole body, or answers 413 over maxBodyBytes
// (declared Content-Length refused before reading; a streamed body stopped by
// limitBody) or 500/499 with readFailedMsg on another read error. ok is false
// when an answer has been written.
func readWebhookBody(w http.ResponseWriter, r *http.Request, readFailedMsg string) (body []byte, ok bool) {
	if r.ContentLength > maxBodyBytes {
		writeTooLarge(w, r)
		return nil, false
	}
	body, err := io.ReadAll(r.Body) // limitBody caps it at maxBodyBytes
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeTooLarge(w, r)
			return nil, false
		}
		writeServiceError(w, r, readFailedMsg, err)
		return nil, false
	}
	return body, true
}

// writeTooLarge answers a body over maxBodyBytes (D-227). The connection is
// closed because the rest of the body is left unread; net/http's own
// close-after-too-large does not trigger through our wrapped writer (DW-6).
func writeTooLarge(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Connection", "close")
	writeError(w, r, http.StatusRequestEntityTooLarge, http.StatusText(http.StatusRequestEntityTooLarge))
}

// AnalysisAttacher stores an analysis for an existing article; *service.News
// implements it (D-241).
type AnalysisAttacher interface {
	AttachAnalysis(ctx context.Context, newsID string, a domain.AIAnalysis) (domain.AttachStatus, error)
}

// analysisFieldOrder is v1's AIAnalysisPayload declaration order.
var analysisFieldOrder = []string{"news_id", "summary", "affected_sectors", "affected_stocks", "sentiment", "analysis_at"}

// handleAIAnalysis is POST /webhooks/ai-analysis: the owner attaches or
// corrects an article's analysis by hand, with no Claude call. Behind the same
// machine guard as news-ingest.
func handleAIAnalysis(attach AnalysisAttacher) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, ok := readWebhookBody(w, r, "analysis attach read failed")
		if !ok {
			return
		}
		newsID, a, ve := decodeAIAnalysis(body)
		if ve != nil {
			writeValidationError(w, r, locBody, ve)
			return
		}
		status, err := attach.AttachAnalysis(r.Context(), newsID, a)
		if err != nil {
			var ve *domain.ValidationError
			switch {
			case errors.As(err, &ve):
				writeValidationError(w, r, locBody, ve)
			case errors.Is(err, domain.ErrNotFound):
				// Not "News not found" (GET /news/{id}): v1's webhook string. The
				// caller's id is not logged; the access line has the 404 (D-242).
				writeError(w, r, http.StatusNotFound, "News item not found")
			default:
				writeServiceError(w, r, "analysis attach failed", err)
			}
			return
		}
		// One line per attach, never the summary or the payload (D-242).
		logx.From(r.Context()).Info("analysis "+string(status), logx.KeyNewsID, newsID)
		writeJSON(w, r, http.StatusOK, AIAnalysisResponse{Status: status})
	}
}

// decodeAIAnalysis turns the body into the article id and its analysis, or
// lists every invalid field in v1 order, list-element errors with their index
// (D-238, D-239). The service runs AIAnalysis.Validate again.
func decodeAIAnalysis(body []byte) (string, domain.AIAnalysis, *domain.ValidationError) {
	var p AIAnalysisPayload
	if ve := unmarshalPayload(body, &p); ve != nil {
		return "", domain.AIAnalysis{}, ve
	}

	failed := map[string][]domain.FieldError{}
	fail := func(field, msg, typ string) {
		failed[field] = []domain.FieldError{{Field: field, Msg: msg, Type: typ}}
	}
	requiredString := func(field string, raw json.RawMessage, dst *string) {
		if raw == nil {
			fail(field, "Field required", "missing")
			return
		}
		if !decodeString(raw, dst) {
			fail(field, "Input should be a valid string", "string_type")
		}
	}
	list := func(field string, raw json.RawMessage, maxItems int) []string {
		if raw == nil {
			fail(field, "Field required", "missing")
			return nil
		}
		var elems []json.RawMessage
		if bytes.Equal(raw, jsonNull) || json.Unmarshal(raw, &elems) != nil {
			fail(field, "Input should be a valid list", "list_type")
			return nil
		}
		// Checked here, not left to Validate: the elements are not decoded, so
		// Validate would see an empty list.
		if len(elems) > maxItems {
			fail(field, domain.TooLongMsg(maxItems, len(elems)), "too_long")
			return nil
		}
		// A failed element stays "" so Validate's indexes match the payload's.
		out := make([]string, len(elems))
		for i, e := range elems {
			if !decodeString(e, &out[i]) {
				failed[field] = append(failed[field], domain.FieldError{Field: field, Index: &i, Msg: "Input should be a valid string", Type: "string_type"})
			}
		}
		return out
	}

	var newsID string
	var a domain.AIAnalysis
	requiredString("news_id", p.NewsID, &newsID)
	requiredString("summary", p.Summary, &a.Summary)
	a.AffectedSectors = list("affected_sectors", p.AffectedSectors, domain.MaxAffectedSectors)
	a.AffectedStocks = list("affected_stocks", p.AffectedStocks, domain.MaxAffectedStocks)
	var sentiment string
	switch {
	case p.Sentiment == nil:
		fail("sentiment", "Field required", "missing")
	case !decodeString(p.Sentiment, &sentiment):
		// null or a number is still "not one of the three" for Pydantic's Literal.
		fail("sentiment", domain.SentimentLiteralMsg(), "literal_error")
	}
	a.Sentiment = domain.Sentiment(sentiment)
	if t, fe := decodeAwareDatetime("analysis_at", p.AnalysisAt); fe != nil {
		failed[fe.Field] = []domain.FieldError{*fe}
	} else {
		a.AnalysisAt = t
	}

	if ve := mergeValidation(failed, a.Validate(), analysisFieldOrder); ve != nil {
		return "", domain.AIAnalysis{}, ve
	}
	return newsID, a, nil
}

var jsonNull = []byte("null")

// decodeNewsIngest turns the body into an article, or lists every invalid
// field in v1 order (D-223). Type errors come from decoding; the rules shared
// with the RSS path come from NewArticle.Validate, which the service runs
// again — a field that already failed decoding is not reported twice.
func decodeNewsIngest(body []byte) (domain.NewArticle, *domain.ValidationError) {
	var p NewsIngestPayload
	if ve := unmarshalPayload(body, &p); ve != nil {
		return domain.NewArticle{}, ve
	}

	failed := map[string][]domain.FieldError{}
	fail := func(field, msg, typ string) {
		failed[field] = []domain.FieldError{{Field: field, Msg: msg, Type: typ}}
	}
	var a domain.NewArticle
	requiredString := func(field string, raw json.RawMessage, dst *string) {
		if raw == nil {
			fail(field, "Field required", "missing")
			return
		}
		if !decodeString(raw, dst) {
			fail(field, "Input should be a valid string", "string_type")
		}
	}

	requiredString("headline", p.Headline, &a.Headline)
	requiredString("source", p.Source, &a.Source)
	requiredString("source_url", p.SourceURL, &a.SourceURL)
	if t, fe := decodeAwareDatetime("published_at", p.PublishedAt); fe != nil {
		failed[fe.Field] = []domain.FieldError{*fe}
	} else {
		a.PublishedAt = t
	}
	var category string
	requiredString("category", p.Category, &category)
	a.Category = domain.Category(category)
	requiredString("content", p.Content, &a.Content)
	if p.Summary != nil && !decodeString(p.Summary, &a.Summary) {
		fail("summary", "Input should be a valid string", "string_type")
	}
	switch {
	case p.Featured == nil, bytes.Equal(p.Featured, []byte("false")):
	case bytes.Equal(p.Featured, []byte("true")):
		a.Featured = true
	default:
		// Only a JSON boolean; Pydantic's lax "true"/1 are not accepted (D-223).
		fail("featured", "Input should be a valid boolean", "bool_type")
	}

	if ve := mergeValidation(failed, a.Validate(), ingestFieldOrder); ve != nil {
		return domain.NewArticle{}, ve
	}
	return a, nil
}

// unmarshalPayload decodes a webhook body into p, whose fields are all
// json.RawMessage, or returns the ["body"] error FastAPI gives (D-223).
func unmarshalPayload(body []byte, p any) *domain.ValidationError {
	// Unmarshal rather than a Decoder: trailing data after the object is invalid JSON.
	if err := json.Unmarshal(body, p); err != nil {
		var typeErr *json.UnmarshalTypeError
		if errors.As(err, &typeErr) {
			// Every field is RawMessage, so only a non-object body fails this way.
			return bodyError("Input should be a valid dictionary or object to extract fields from", "model_attributes_type")
		}
		return bodyError("JSON decode error", "json_invalid")
	}
	return nil
}

// mergeValidation lists the decode errors (failed, by field) and the Validate
// errors of what decoded fine — a field, or a list element, is never reported
// twice — in v1 field order, each list's element errors by ascending index
// after the field's own error. It returns nil (never a typed nil) when there
// is nothing to report.
func mergeValidation(failed map[string][]domain.FieldError, ve *domain.ValidationError, order []string) *domain.ValidationError {
	merged := map[string][]domain.FieldError{}
	for field, fs := range failed {
		merged[field] = slices.Clone(fs)
	}
	if ve != nil {
		for _, f := range ve.Fields {
			if !decodeFailed(failed[f.Field], f.Index) {
				merged[f.Field] = append(merged[f.Field], f)
			}
		}
	}
	if len(merged) == 0 {
		return nil
	}
	fields := make([]domain.FieldError, 0, len(merged))
	for _, name := range order {
		fs := merged[name]
		slices.SortStableFunc(fs, func(a, b domain.FieldError) int { return cmp.Compare(indexKey(a), indexKey(b)) })
		fields = append(fields, fs...)
	}
	return &domain.ValidationError{Fields: fields}
}

// decodeFailed reports whether decoding already failed the whole field, or
// the same list element.
func decodeFailed(fs []domain.FieldError, index *int) bool {
	for _, f := range fs {
		if f.Index == nil || (index != nil && *f.Index == *index) {
			return true
		}
	}
	return false
}

// indexKey orders a field's own error (no index) before its element errors.
func indexKey(f domain.FieldError) int {
	if f.Index == nil {
		return -1
	}
	return *f.Index
}

func bodyError(msg, typ string) *domain.ValidationError {
	return &domain.ValidationError{Fields: []domain.FieldError{{Field: "", Msg: msg, Type: typ}}}
}

// decodeString accepts only a JSON string: Unmarshal would silently leave dst
// unchanged for null.
func decodeString(raw json.RawMessage, dst *string) bool {
	if bytes.Equal(raw, jsonNull) {
		return false
	}
	return json.Unmarshal(raw, dst) == nil
}

// naiveLayouts recognise a date-time without an offset, so the 422 can say
// "timezone" (v1 AwareDatetime) rather than "not a date-time". When parsing,
// Go accepts a fractional second after the seconds even if the layout has none.
var naiveLayouts = []string{"2006-01-02T15:04:05", "2006-01-02 15:04:05"}

// decodeAwareDatetime decodes a required v1 AwareDatetime field; it accepts
// RFC 3339 with an offset only (D-223).
func decodeAwareDatetime(field string, raw json.RawMessage) (time.Time, *domain.FieldError) {
	if raw == nil {
		return time.Time{}, &domain.FieldError{Field: field, Msg: "Field required", Type: "missing"}
	}
	var s string
	if !decodeString(raw, &s) {
		return time.Time{}, &domain.FieldError{Field: field, Msg: "Input should be a valid datetime", Type: "datetime_type"}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t, nil
	}
	for _, layout := range naiveLayouts {
		if _, err := time.Parse(layout, s); err == nil {
			return time.Time{}, &domain.FieldError{Field: field, Msg: "Input should have timezone info", Type: "timezone_aware"}
		}
	}
	return time.Time{}, &domain.FieldError{Field: field, Msg: "Input should be a valid datetime", Type: "datetime_from_date_parsing"}
}
