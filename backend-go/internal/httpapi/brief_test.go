package httpapi

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
	"github.com/Suthidakhr/ASK/backend-go/internal/logx"
)

type briefStub struct {
	mu       sync.Mutex
	calls    int
	brief    domain.DailyBrief
	fallback bool
	err      error
}

func (s *briefStub) Current(context.Context) (domain.DailyBrief, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	return s.brief, s.fallback, s.err
}

func briefHandler(stub *briefStub) (http.Handler, *bytes.Buffer) {
	var buf bytes.Buffer
	return NewHandler(logx.New(&buf, slog.LevelDebug), testOrigins, Deps{Ready: &readyStub{}, News: &newsStub{}, Brief: stub}), &buf
}

func sampleBrief(t *testing.T) domain.DailyBrief {
	t.Helper()
	d, err := domain.NewDate(2026, time.June, 22)
	if err != nil {
		t.Fatal(err)
	}
	return domain.DailyBrief{
		BriefDate:        d,
		OverallSentiment: domain.SentimentBearish,
		KeyDevelopments:  []string{"a", "b", "c"},
		Opportunities:    []string{"o"},
		Risks:            []string{"r1", "r2"},
		// A non-UTC instant with sub-microsecond digits: the wire form is UTC, 6 digits.
		GeneratedAt: time.Date(2026, 6, 22, 9, 30, 0, 123_456_789, time.FixedZone("ICT", 7*3600)),
	}
}

// Failure modes first: no brief for today or yesterday is an honest 404, not an error.
func TestDailyBriefNotFound(t *testing.T) {
	t.Parallel()
	h, logs := briefHandler(&briefStub{err: fmt.Errorf("service: daily brief: %w", domain.ErrNotFound)})
	rec := getNews(h, "/daily-brief/")
	if rec.Code != http.StatusNotFound || rec.Body.String() != `{"detail":"No daily brief available"}` {
		t.Errorf("GET /daily-brief/ = %d %s, want 404 No daily brief available", rec.Code, rec.Body.String())
	}
	if strings.Contains(logs.String(), `"level":"ERROR"`) {
		t.Errorf("a missing brief must not log an ERROR:\n%s", logs.String())
	}
}

func TestDailyBriefStoreFailureIs500(t *testing.T) {
	t.Parallel()
	h, logs := briefHandler(&briefStub{err: errors.New("db down")})
	rec := getNews(h, "/daily-brief/")
	if rec.Code != http.StatusInternalServerError || rec.Body.String() != `{"detail":"Internal Server Error"}` {
		t.Errorf("GET /daily-brief/ = %d %s, want the generic 500", rec.Code, rec.Body.String())
	}
	entries := logLines(t, logs)
	if got := linesWithMsg(entries, "get daily brief failed"); len(got) != 1 || got[0]["level"] != "ERROR" || got[0]["err"] != "db down" {
		t.Errorf("want one ERROR \"get daily brief failed\" with the cause, got %v", got)
	}
}

func TestDailyBriefBody(t *testing.T) {
	t.Parallel()
	for _, fallback := range []bool{false, true} {
		stub := &briefStub{brief: sampleBrief(t), fallback: fallback}
		h, _ := briefHandler(stub)
		rec := getNews(h, "/daily-brief/")
		want := `{"overall_sentiment":"bearish","key_developments":["a","b","c"],"opportunities":["o"],"risks":["r1","r2"],` +
			`"generated_at":"2026-06-22T02:30:00.123456Z","brief_date":"2026-06-22","is_fallback":` + fmt.Sprint(fallback) + `}`
		if rec.Code != http.StatusOK || rec.Body.String() != want {
			t.Errorf("fallback %v: GET /daily-brief/ = %d\n got %s\nwant %s", fallback, rec.Code, rec.Body.String(), want)
		}
		if stub.calls != 1 {
			t.Errorf("service called %d times, want 1", stub.calls)
		}
	}
}

// Lists are [] even if a brief arrives with nil slices (DW-33, brief part).
func TestDailyBriefNilListsEncodeAsEmpty(t *testing.T) {
	t.Parallel()
	b := sampleBrief(t)
	b.KeyDevelopments, b.Opportunities, b.Risks = nil, nil, nil
	h, _ := briefHandler(&briefStub{brief: b})
	rec := getNews(h, "/daily-brief/")
	if !strings.Contains(rec.Body.String(), `"key_developments":[],"opportunities":[],"risks":[]`) {
		t.Errorf("body = %s, want empty lists as []", rec.Body.String())
	}
}

// An unset brief_date must fail loudly (D-173), not reach the frontend as 0000-00-00.
func TestDailyBriefZeroDateIs500(t *testing.T) {
	t.Parallel()
	b := sampleBrief(t)
	b.BriefDate = domain.Date{}
	h, logs := briefHandler(&briefStub{brief: b})
	rec := getNews(h, "/daily-brief/")
	if rec.Code != http.StatusInternalServerError || !strings.Contains(logs.String(), `"msg":"response encode failed"`) {
		t.Errorf("status %d, log:\n%s", rec.Code, logs.String())
	}
}

// The redirect never calls the service.
func TestDailyBriefRedirectDoesNotRead(t *testing.T) {
	t.Parallel()
	stub := &briefStub{}
	h, _ := briefHandler(stub)
	rec := getNews(h, "/daily-brief")
	if rec.Code != http.StatusTemporaryRedirect || rec.Header().Get("Location") != "/daily-brief/" || stub.calls != 0 {
		t.Errorf("GET /daily-brief = %d Location %q, service calls %d", rec.Code, rec.Header().Get("Location"), stub.calls)
	}
}
