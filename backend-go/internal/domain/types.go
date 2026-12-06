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

// NewArticle is an article to ingest, as the news-ingest webhook and the RSS
// job (Story 5.1) produce it. The id, stock_impacts and analysis are set by
// the server, never by the caller.
type NewArticle struct {
	Headline    string
	Summary     string
	Source      string
	SourceURL   string
	Content     string
	Category    Category
	PublishedAt time.Time
	Featured    bool
}

type IngestStatus string

const (
	IngestCreated   IngestStatus = "created"
	IngestDuplicate IngestStatus = "duplicate"
)

// AttachStatus is the outcome of POST /webhooks/ai-analysis (v1
// Literal["attached","updated"]): attached when the article had no analysis.
type AttachStatus string

const (
	AttachAttached AttachStatus = "attached"
	AttachUpdated  AttachStatus = "updated"
)

// Dedupe keys reported in IngestResult.MatchedBy (D-062 order: URL first).
const (
	MatchedBySourceURL   = "source_url"
	MatchedByContentHash = "content_hash"
)

// IngestResult is the outcome of one ingest. ID is the new article's id
// (created) or the matching stored article's id (duplicate); MatchedBy names
// the key that matched, "" when created (D-226).
type IngestResult struct {
	ID        string
	Status    IngestStatus
	MatchedBy string
}
