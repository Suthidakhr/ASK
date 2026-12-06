// Package domain holds the business types shared by every layer: the contract
// unions and catalogues, news items and analyses, briefs, themes, the
// market snapshot and sectors, the pinned timestamp format and the sentinel
// errors. It imports no other internal package.
package domain

import (
	"slices"
	"strings"
)

// Category values are the v1 contract (schemas.py NewsCategory, frontend
// types/index.ts). The English names in the PRD are display labels only (D-035).
type Category string

const (
	CategoryGlobalRates   Category = "ดอกเบี้ยโลก"
	CategoryEnergy        Category = "พลังงาน"
	CategoryThaiStocks    Category = "หุ้นไทย"
	CategoryTechnology    Category = "เทคโนโลยี"
	CategoryGlobalMarkets Category = "ตลาดโลก"
)

var categories = []Category{CategoryGlobalRates, CategoryEnergy, CategoryThaiStocks, CategoryTechnology, CategoryGlobalMarkets}

// Categories returns the five categories in v1 declaration order (a new slice each call).
func Categories() []Category { return slices.Clone(categories) }

func (c Category) Valid() bool { return slices.Contains(categories, c) }

// CategoryLiteralMsg is Pydantic's literal_error message for a category
// outside the five, used by every 422 that names the field.
func CategoryLiteralMsg() string {
	quoted := make([]string, 0, len(categories))
	for _, c := range categories {
		quoted = append(quoted, "'"+string(c)+"'")
	}
	return "Input should be " + strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

type Sentiment string

const (
	SentimentBullish Sentiment = "bullish"
	SentimentBearish Sentiment = "bearish"
	SentimentNeutral Sentiment = "neutral"
)

var sentiments = []Sentiment{SentimentBullish, SentimentBearish, SentimentNeutral}

func Sentiments() []Sentiment { return slices.Clone(sentiments) }

func (s Sentiment) Valid() bool { return slices.Contains(sentiments, s) }

// SentimentLiteralMsg is Pydantic's literal_error message for a sentiment
// outside the union.
func SentimentLiteralMsg() string {
	quoted := make([]string, 0, len(sentiments))
	for _, s := range sentiments {
		quoted = append(quoted, "'"+string(s)+"'")
	}
	return "Input should be " + strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

type Direction string

const (
	DirectionPositive Direction = "positive"
	DirectionNegative Direction = "negative"
	DirectionNeutral  Direction = "neutral"
)

var directions = []Direction{DirectionPositive, DirectionNegative, DirectionNeutral}

func Directions() []Direction { return slices.Clone(directions) }

func (d Direction) Valid() bool { return slices.Contains(directions, d) }

// Sector is the standardised label set from v1 backend/app/ai/prompts.py, used as
// the enum in the analysis output schema (N2 rule, D-069). Stored analyses keep
// []string: v1 seed data and the webhook path carry free-text (Thai) sector names.
type Sector string

const (
	SectorBanking    Sector = "Banking"
	SectorFinance    Sector = "Finance"
	SectorEnergy     Sector = "Energy"
	SectorTechnology Sector = "Technology"
	SectorMaterials  Sector = "Materials"
	SectorHealthcare Sector = "Healthcare"
	SectorConsumer   Sector = "Consumer"
	SectorIndustrial Sector = "Industrial"
	SectorRealEstate Sector = "Real Estate"
	SectorUtilities  Sector = "Utilities"
)

var sectors = []Sector{
	SectorBanking, SectorFinance, SectorEnergy, SectorTechnology, SectorMaterials,
	SectorHealthcare, SectorConsumer, SectorIndustrial, SectorRealEstate, SectorUtilities,
}

func Sectors() []Sector { return slices.Clone(sectors) }

func (s Sector) Valid() bool { return slices.Contains(sectors, s) }

// TickerReference is the list of known ticker symbols. Empty until the owner
// supplies one (PRD OQ-2); until then tickers are checked by format only (D-058).
func TickerReference() []string { return []string{} }
