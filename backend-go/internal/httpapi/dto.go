package httpapi

import (
	"encoding/json"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// DTOs are the frozen v1 contract (backend/app/models/schemas.py): one per v1
// response model that v2 serves, same JSON names in the same order, never
// omitempty. Nullable fields are pointers and encode as null; slices go through
// nonNil so an empty list encodes as [] (a nil slice would encode as null).
// Inbound payloads (webhooks) are raw JSON per field; the legacy market
// endpoints decode embedded v1 JSON into their own structs (market.go).

func nonNil[T any](xs []T) []T {
	if xs == nil {
		return []T{}
	}
	return xs
}

type StockImpactDTO struct {
	Symbol    string           `json:"symbol"`
	Direction domain.Direction `json:"direction"`
	Reason    *string          `json:"reason"`
}

type AIAnalysisDTO struct {
	Summary         string           `json:"summary"`
	AffectedSectors []string         `json:"affected_sectors"`
	AffectedStocks  []string         `json:"affected_stocks"`
	Sentiment       domain.Sentiment `json:"sentiment"`
	AnalysisAt      domain.Timestamp `json:"analysis_at"`
}

type NewsItemDTO struct {
	ID           string           `json:"id"`
	Headline     string           `json:"headline"`
	Summary      string           `json:"summary"`
	SourceURL    string           `json:"source_url"`
	Content      string           `json:"content"`
	Category     domain.Category  `json:"category"`
	PublishedAt  domain.Timestamp `json:"published_at"`
	Source       string           `json:"source"`
	AIAnalysis   *AIAnalysisDTO   `json:"ai_analysis"`
	StockImpacts []StockImpactDTO `json:"stock_impacts"`
	Featured     bool             `json:"featured"`
}

type NewsListResponse struct {
	Items       []NewsItemDTO     `json:"items"`
	LastUpdated *domain.Timestamp `json:"last_updated"`
}

// CategoriesResponse is GET /news/categories; v1 returns a plain dict there, not a model.
type CategoriesResponse struct {
	Categories []domain.Category `json:"categories"`
}

type DailyBriefDTO struct {
	OverallSentiment domain.Sentiment `json:"overall_sentiment"`
	KeyDevelopments  []string         `json:"key_developments"`
	Opportunities    []string         `json:"opportunities"`
	Risks            []string         `json:"risks"`
	GeneratedAt      domain.Timestamp `json:"generated_at"`
	BriefDate        domain.Date      `json:"brief_date"`
	IsFallback       bool             `json:"is_fallback"`
}

type MarketThemeSummaryDTO struct {
	ThemeID          string           `json:"theme_id"`
	Name             string           `json:"name"`
	Description      string           `json:"description"`
	OverallSentiment domain.Sentiment `json:"overall_sentiment"`
	ArticleCount     int              `json:"article_count"`
	LastArticleAt    domain.Timestamp `json:"last_article_at"`
	CreatedAt        domain.Timestamp `json:"created_at"`
}

// MarketThemeDTO repeats the summary fields instead of embedding the summary
// struct, so the full key order is visible in one place (v1: MarketTheme(MarketThemeSummary)).
type MarketThemeDTO struct {
	ThemeID             string           `json:"theme_id"`
	Name                string           `json:"name"`
	Description         string           `json:"description"`
	OverallSentiment    domain.Sentiment `json:"overall_sentiment"`
	ArticleCount        int              `json:"article_count"`
	LastArticleAt       domain.Timestamp `json:"last_article_at"`
	CreatedAt           domain.Timestamp `json:"created_at"`
	ConstituentArticles []NewsItemDTO    `json:"constituent_articles"`
}

type IndexItemDTO struct {
	Name      string           `json:"name"`
	Value     float64          `json:"value"`
	ChangePct float64          `json:"change_pct"`
	Direction domain.Direction `json:"direction"`
}

type TickerItemDTO struct {
	Symbol    string           `json:"symbol"`
	Price     float64          `json:"price"`
	ChangePct float64          `json:"change_pct"`
	Direction domain.Direction `json:"direction"`
}

type MarketSnapshotDTO struct {
	Indices    []IndexItemDTO   `json:"indices"`
	Tickers    []TickerItemDTO  `json:"tickers"`
	MarketOpen bool             `json:"market_open"`
	SnapshotAt domain.Timestamp `json:"snapshot_at"`
}

type SectorPerformanceDTO struct {
	SectorName   string           `json:"sector_name"`
	ChangePct    float64          `json:"change_pct"`
	Direction    domain.Direction `json:"direction"`
	TopArticleID *string          `json:"top_article_id"`
	UpdatedAt    domain.Timestamp `json:"updated_at"`
}

// NewsIngestPayload is v1's NewsIngestPayload (POST /webhooks/news-ingest).
// Every field stays raw JSON so the handler can tell missing (nil) from null
// from a value and list every invalid field at once, as FastAPI does; a struct
// of typed fields would stop at the first type mismatch (D-223).
type NewsIngestPayload struct {
	Headline    json.RawMessage `json:"headline"`
	Source      json.RawMessage `json:"source"`
	SourceURL   json.RawMessage `json:"source_url"`
	PublishedAt json.RawMessage `json:"published_at"`
	Category    json.RawMessage `json:"category"`
	Content     json.RawMessage `json:"content"`
	Summary     json.RawMessage `json:"summary"`
	Featured    json.RawMessage `json:"featured"`
}

type WebhookIngestResponse struct {
	EventID string              `json:"event_id"`
	Status  domain.IngestStatus `json:"status"` // v1 Literal["created", "duplicate"] (DW-33)
}

// AIAnalysisPayload is v1's AIAnalysisPayload (POST /webhooks/ai-analysis),
// every field raw JSON for the same reason as NewsIngestPayload (D-238).
type AIAnalysisPayload struct {
	NewsID          json.RawMessage `json:"news_id"`
	Summary         json.RawMessage `json:"summary"`
	AffectedSectors json.RawMessage `json:"affected_sectors"`
	AffectedStocks  json.RawMessage `json:"affected_stocks"`
	Sentiment       json.RawMessage `json:"sentiment"`
	AnalysisAt      json.RawMessage `json:"analysis_at"`
}

type AIAnalysisResponse struct {
	Status domain.AttachStatus `json:"status"`
}

func aiAnalysisDTO(a *domain.AIAnalysis) *AIAnalysisDTO {
	if a == nil {
		return nil
	}
	return &AIAnalysisDTO{
		Summary:         a.Summary,
		AffectedSectors: nonNil(a.AffectedSectors),
		AffectedStocks:  nonNil(a.AffectedStocks),
		Sentiment:       a.Sentiment,
		AnalysisAt:      domain.NewTimestamp(a.AnalysisAt),
	}
}

func newsItemDTO(n domain.NewsItem) NewsItemDTO {
	impacts := make([]StockImpactDTO, 0, len(n.StockImpacts))
	for _, si := range n.StockImpacts {
		impacts = append(impacts, StockImpactDTO{Symbol: si.Symbol, Direction: si.Direction, Reason: si.Reason})
	}
	return NewsItemDTO{
		ID:           n.ID,
		Headline:     n.Headline,
		Summary:      n.Summary,
		SourceURL:    n.SourceURL,
		Content:      n.Content,
		Category:     n.Category,
		PublishedAt:  domain.NewTimestamp(n.PublishedAt),
		Source:       n.Source,
		AIAnalysis:   aiAnalysisDTO(n.AIAnalysis),
		StockImpacts: impacts,
		Featured:     n.Featured,
	}
}

func newsItemDTOs(items []domain.NewsItem) []NewsItemDTO {
	out := make([]NewsItemDTO, 0, len(items))
	for _, n := range items {
		out = append(out, newsItemDTO(n))
	}
	return out
}

func dailyBriefDTO(b domain.DailyBrief, isFallback bool) DailyBriefDTO {
	return DailyBriefDTO{
		OverallSentiment: b.OverallSentiment,
		KeyDevelopments:  nonNil(b.KeyDevelopments),
		Opportunities:    nonNil(b.Opportunities),
		Risks:            nonNil(b.Risks),
		GeneratedAt:      domain.NewTimestamp(b.GeneratedAt),
		BriefDate:        b.BriefDate,
		IsFallback:       isFallback,
	}
}

func themeSummaryDTO(th domain.Theme) MarketThemeSummaryDTO {
	return MarketThemeSummaryDTO{
		ThemeID:          th.ID,
		Name:             th.Name,
		Description:      th.Description,
		OverallSentiment: th.OverallSentiment,
		ArticleCount:     th.ArticleCount,
		LastArticleAt:    domain.NewTimestamp(th.LastArticleAt),
		CreatedAt:        domain.NewTimestamp(th.CreatedAt),
	}
}

// themeSummaryDTOs is GET /trends/: never nil, so no themes encodes as [] (DW-33).
func themeSummaryDTOs(themes []domain.Theme) []MarketThemeSummaryDTO {
	out := make([]MarketThemeSummaryDTO, 0, len(themes))
	for _, th := range themes {
		out = append(out, themeSummaryDTO(th))
	}
	return out
}

func themeDTO(th domain.Theme, articles []domain.NewsItem) MarketThemeDTO {
	s := themeSummaryDTO(th)
	return MarketThemeDTO{
		ThemeID:             s.ThemeID,
		Name:                s.Name,
		Description:         s.Description,
		OverallSentiment:    s.OverallSentiment,
		ArticleCount:        s.ArticleCount,
		LastArticleAt:       s.LastArticleAt,
		CreatedAt:           s.CreatedAt,
		ConstituentArticles: newsItemDTOs(articles),
	}
}

// marketSnapshotDTO: both lists never nil (DW-33).
func marketSnapshotDTO(s domain.MarketSnapshot) MarketSnapshotDTO {
	indices := make([]IndexItemDTO, 0, len(s.Indices))
	for _, q := range s.Indices {
		indices = append(indices, IndexItemDTO{Name: q.Name, Value: q.Value, ChangePct: q.ChangePct, Direction: q.Direction})
	}
	tickers := make([]TickerItemDTO, 0, len(s.Tickers))
	for _, q := range s.Tickers {
		tickers = append(tickers, TickerItemDTO{Symbol: q.Symbol, Price: q.Price, ChangePct: q.ChangePct, Direction: q.Direction})
	}
	return MarketSnapshotDTO{
		Indices:    indices,
		Tickers:    tickers,
		MarketOpen: s.MarketOpen,
		SnapshotAt: domain.NewTimestamp(s.SnapshotAt),
	}
}

// sectorPerformanceDTOs is GET /market/sectors: never nil, so none encodes as [] (DW-33).
func sectorPerformanceDTOs(sectors []domain.SectorPerformance) []SectorPerformanceDTO {
	out := make([]SectorPerformanceDTO, 0, len(sectors))
	for _, sp := range sectors {
		out = append(out, SectorPerformanceDTO{
			SectorName:   sp.SectorName,
			ChangePct:    sp.ChangePct,
			Direction:    sp.Direction,
			TopArticleID: sp.TopArticleID,
			UpdatedAt:    domain.NewTimestamp(sp.UpdatedAt),
		})
	}
	return out
}

// Operator bodies (D-098), not part of the v1 contract: POST /internal/tick
// and GET /internal/stats. Same rules: snake_case, no omitempty, null pointers.

type tickResponse struct {
	Enqueued  int    `json:"enqueued"`
	Processed int    `json:"processed"`
	Remaining int    `json:"remaining"`
	StoppedBy string `json:"stopped_by"`
}

type statsResponse struct {
	Version     string           `json:"version"`
	AI          string           `json:"ai"`
	GeneratedAt domain.Timestamp `json:"generated_at"`
	Queue       statsQueue       `json:"queue"`
	// A map: the keys are schedule names (data, D-098); encoding/json sorts them.
	Schedules map[string]scheduleDTO `json:"schedules"`
	Articles  articlesDTO            `json:"articles"`
	Claude    claudeDTO              `json:"claude"`
}

type statsQueue struct {
	Lanes                  statsLanes  `json:"lanes"`
	OldestQueuedAgeSeconds *int64      `json:"oldest_queued_age_seconds"`
	DeferredByOutcome      deferredDTO `json:"deferred_by_outcome"`
}

type statsLanes struct {
	Analysis laneCountsDTO `json:"analysis"`
	Default  laneCountsDTO `json:"default"`
}

type laneCountsDTO struct {
	Queued   int64 `json:"queued"`
	Running  int64 `json:"running"`
	Dead     int64 `json:"dead"`
	Deferred int64 `json:"deferred"`
}

type deferredDTO struct {
	DeferredBudget     int64 `json:"deferred_budget"`
	DeferredOverloaded int64 `json:"deferred_overloaded"`
}

type scheduleDTO struct {
	LastSlot      *domain.Timestamp `json:"last_slot"`
	LastSuccessAt *domain.Timestamp `json:"last_success_at"`
}

type articlesDTO struct {
	Ingested24h            int64    `json:"ingested_24h"`
	Analysed24h            int64    `json:"analysed_24h"`
	AnalysedWithin5mPct24h *float64 `json:"analysed_within_5m_pct_24h"`
	AnalysedWithin5mPct7d  *float64 `json:"analysed_within_5m_pct_7d"`
}

type claudeDTO struct {
	BudgetUSD             *float64 `json:"budget_usd"`
	SpentTodayUSD         float64  `json:"spent_today_usd"`
	ReservedUSD           float64  `json:"reserved_usd"`
	AnalysisSpentTodayUSD float64  `json:"analysis_spent_today_usd"`
	AnalysisShare         float64  `json:"analysis_share"`
}
