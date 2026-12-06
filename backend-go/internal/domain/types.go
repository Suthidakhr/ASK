package domain

import "time"

// The types below carry the v1 contract fields. Storage-only columns (model,
// prompt_version, superseded_at, …) are added by the stories that use them.
// Times are time.Time here; httpapi converts them to Timestamp at the edge.

type StockImpact struct {
	Symbol    string
	Direction Direction
	Reason    *string
}

type AIAnalysis struct {
	Summary         string
	AffectedSectors []string
	AffectedStocks  []string
	Sentiment       Sentiment
	AnalysisAt      time.Time
}

type NewsItem struct {
	ID           string
	Headline     string
	Summary      string
	SourceURL    string
	Content      string
	Category     Category
	PublishedAt  time.Time
	Source       string
	AIAnalysis   *AIAnalysis // nil while the analysis is pending
	StockImpacts []StockImpact
	Featured     bool
}

type DailyBrief struct {
	BriefDate        Date
	OverallSentiment Sentiment
	KeyDevelopments  []string
	Opportunities    []string
	Risks            []string
	GeneratedAt      time.Time
}

type Theme struct {
	ID               string
	Name             string
	Description      string
	OverallSentiment Sentiment
	ArticleCount     int
	LastArticleAt    time.Time
	CreatedAt        time.Time
	SupersededAt     *time.Time // storage only: set when a later themes run replaced this one (D-039)
}
