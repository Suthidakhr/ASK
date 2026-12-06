package httpapi

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// Key order of each v1 model, copied from backend/app/models/schemas.py.
func TestDTOFieldsMirrorV1Models(t *testing.T) {
	t.Parallel()
	tests := []struct {
		dto  any
		keys []string
	}{
		{StockImpactDTO{}, []string{"symbol", "direction", "reason"}},
		{AIAnalysisDTO{}, []string{"summary", "affected_sectors", "affected_stocks", "sentiment", "analysis_at"}},
		{NewsItemDTO{}, []string{"id", "headline", "summary", "source_url", "content", "category", "published_at", "source", "ai_analysis", "stock_impacts", "featured"}},
		{NewsListResponse{}, []string{"items", "last_updated"}},
		{CategoriesResponse{}, []string{"categories"}},
		{DailyBriefDTO{}, []string{"overall_sentiment", "key_developments", "opportunities", "risks", "generated_at", "brief_date", "is_fallback"}},
		{MarketThemeSummaryDTO{}, []string{"theme_id", "name", "description", "overall_sentiment", "article_count", "last_article_at", "created_at"}},
		{MarketThemeDTO{}, []string{"theme_id", "name", "description", "overall_sentiment", "article_count", "last_article_at", "created_at", "constituent_articles"}},
		{IndexItemDTO{}, []string{"name", "value", "change_pct", "direction"}},
		{TickerItemDTO{}, []string{"symbol", "price", "change_pct", "direction"}},
		{MarketSnapshotDTO{}, []string{"indices", "tickers", "market_open", "snapshot_at"}},
		{SectorPerformanceDTO{}, []string{"sector_name", "change_pct", "direction", "top_article_id", "updated_at"}},
		{WebhookIngestResponse{}, []string{"event_id", "status"}},
		{AIAnalysisResponse{}, []string{"status"}},
	}
	// v1 fields typed `X | None`: exactly these are pointers (null), no others.
	v1Nullable := map[string]bool{
		"StockImpactDTO.reason": true, "NewsItemDTO.ai_analysis": true,
		"NewsListResponse.last_updated": true, "SectorPerformanceDTO.top_article_id": true,
	}
	for _, tc := range tests {
		typ := reflect.TypeOf(tc.dto)
		t.Run(typ.Name(), func(t *testing.T) {
			t.Parallel()
			var got []string
			for f := range typ.Fields() {
				if f.Anonymous {
					t.Errorf("%s: embedded field %s hides the key order", typ.Name(), f.Name)
				}
				tag, ok := f.Tag.Lookup("json")
				if !ok {
					t.Errorf("%s.%s has no json tag", typ.Name(), f.Name)
					continue
				}
				name, opts, _ := strings.Cut(tag, ",")
				if opts != "" || name == "" || name == "-" {
					t.Errorf("%s.%s tag %q: want a plain snake_case name (no omitempty/string/-)", typ.Name(), f.Name, tag)
				}
				nullable := v1Nullable[typ.Name()+"."+name]
				if isPtr := f.Type.Kind() == reflect.Pointer; isPtr != nullable {
					t.Errorf("%s.%s: pointer=%v, v1 nullable=%v", typ.Name(), name, isPtr, nullable)
				}
				elem := f.Type
				for elem.Kind() == reflect.Pointer || elem.Kind() == reflect.Slice {
					elem = elem.Elem()
				}
				if elem.Kind() == reflect.Struct && elem.PkgPath() == "time" {
					t.Errorf("%s.%s is a raw time.Time; use domain.Timestamp or domain.Date", typ.Name(), f.Name)
				}
				got = append(got, name)
			}
			if diff := cmp.Diff(tc.keys, got); diff != "" {
				t.Errorf("%s keys (-v1 +dto):\n%s", typ.Name(), diff)
			}
		})
	}
}

func TestMappersEncodeEmptyListsAndNulls(t *testing.T) {
	t.Parallel()
	published := time.Date(2026, 6, 21, 16, 0, 0, 0, time.FixedZone("ICT", 7*60*60))
	pending := domain.NewsItem{
		ID: "news-x", Headline: "h", Summary: "", SourceURL: "https://example.com/a", Content: "c",
		Category: domain.CategoryEnergy, PublishedAt: published, Source: "s",
		// AIAnalysis nil (pending) and StockImpacts nil: must encode null and [].
	}
	analysed := pending
	analysed.AIAnalysis = &domain.AIAnalysis{Summary: "x", Sentiment: domain.SentimentNeutral, AnalysisAt: published}

	date, err := domain.NewDate(2026, time.June, 22)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name string
		v    any
		want string
	}{
		{
			"pending article",
			newsItemDTO(pending),
			`{"id":"news-x","headline":"h","summary":"","source_url":"https://example.com/a","content":"c","category":"พลังงาน",` +
				`"published_at":"2026-06-21T09:00:00.000000Z","source":"s","ai_analysis":null,"stock_impacts":[],"featured":false}`,
		},
		{
			"analysis with nil lists",
			newsItemDTO(analysed).AIAnalysis,
			`{"summary":"x","affected_sectors":[],"affected_stocks":[],"sentiment":"neutral","analysis_at":"2026-06-21T09:00:00.000000Z"}`,
		},
		{
			"stock impact with a null reason",
			newsItemDTO(domain.NewsItem{StockImpacts: []domain.StockImpact{{Symbol: "PTT", Direction: domain.DirectionPositive}}}).StockImpacts,
			`[{"symbol":"PTT","direction":"positive","reason":null}]`,
		},
		{
			"brief with nil lists",
			dailyBriefDTO(domain.DailyBrief{BriefDate: date, OverallSentiment: domain.SentimentBullish, GeneratedAt: published}, true),
			`{"overall_sentiment":"bullish","key_developments":[],"opportunities":[],"risks":[],` +
				`"generated_at":"2026-06-21T09:00:00.000000Z","brief_date":"2026-06-22","is_fallback":true}`,
		},
		{
			"theme without articles",
			themeDTO(domain.Theme{ID: "t", OverallSentiment: domain.SentimentBearish, ArticleCount: 0, LastArticleAt: published, CreatedAt: published}, nil),
			`{"theme_id":"t","name":"","description":"","overall_sentiment":"bearish","article_count":0,` +
				`"last_article_at":"2026-06-21T09:00:00.000000Z","created_at":"2026-06-21T09:00:00.000000Z","constituent_articles":[]}`,
		},
		{
			"empty news list",
			NewsListResponse{Items: newsItemDTOs(nil)},
			`{"items":[],"last_updated":null}`,
		},
		{
			"snapshot lists through nonNil",
			MarketSnapshotDTO{Indices: nonNil([]IndexItemDTO(nil)), Tickers: nonNil([]TickerItemDTO(nil)), SnapshotAt: domain.NewTimestamp(published)},
			`{"indices":[],"tickers":[],"market_open":false,"snapshot_at":"2026-06-21T09:00:00.000000Z"}`,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := json.Marshal(tc.v)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tc.want {
				t.Errorf("got  %s\nwant %s", got, tc.want)
			}
		})
	}
}

// Why nonNil exists: encoding/json writes a nil slice as null, which the frontend
// reads as "no list" and breaks on.
func TestNilSliceWithoutNonNilEncodesNull(t *testing.T) {
	t.Parallel()
	raw, err := json.Marshal(NewsListResponse{})
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != `{"items":null,"last_updated":null}` {
		t.Fatalf("got %s", raw)
	}
	fixed, err := json.Marshal(NewsListResponse{Items: nonNil([]NewsItemDTO(nil))})
	if err != nil {
		t.Fatal(err)
	}
	if string(fixed) != `{"items":[],"last_updated":null}` {
		t.Errorf("got %s", fixed)
	}
	keep := []string{"a"}
	if got := nonNil(keep); &got[0] != &keep[0] {
		t.Error("nonNil copied a non-nil slice")
	}
}
