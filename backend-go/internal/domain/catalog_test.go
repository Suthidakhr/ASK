package domain

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestCatalogValues(t *testing.T) {
	t.Parallel()
	if diff := cmp.Diff([]Category{"ดอกเบี้ยโลก", "พลังงาน", "หุ้นไทย", "เทคโนโลยี", "ตลาดโลก"}, Categories()); diff != "" {
		t.Errorf("Categories() (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]Sentiment{"bullish", "bearish", "neutral"}, Sentiments()); diff != "" {
		t.Errorf("Sentiments() (-want +got):\n%s", diff)
	}
	if diff := cmp.Diff([]Direction{"positive", "negative", "neutral"}, Directions()); diff != "" {
		t.Errorf("Directions() (-want +got):\n%s", diff)
	}
	wantSectors := []Sector{
		"Banking", "Finance", "Energy", "Technology", "Materials",
		"Healthcare", "Consumer", "Industrial", "Real Estate", "Utilities",
	}
	if diff := cmp.Diff(wantSectors, Sectors()); diff != "" {
		t.Errorf("Sectors() (-want +got):\n%s", diff)
	}
	tickers := TickerReference()
	if tickers == nil || len(tickers) != 0 {
		t.Errorf("TickerReference() = %#v, want an empty non-nil slice", tickers)
	}
}

func TestCatalogAccessorsReturnCopies(t *testing.T) {
	t.Parallel()
	Categories()[0] = "changed"
	Sentiments()[0] = "changed"
	Directions()[0] = "changed"
	Sectors()[0] = "changed"
	if Categories()[0] != CategoryGlobalRates || Sentiments()[0] != SentimentBullish ||
		Directions()[0] != DirectionPositive || Sectors()[0] != SectorBanking {
		t.Error("mutating an accessor's result changed the catalogue")
	}
}

func TestUnionValid(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		valid bool
		want  bool
	}{
		{"category member", Category("หุ้นไทย").Valid(), true},
		{"category English label", Category("Thai Stocks").Valid(), false},
		{"category empty", Category("").Valid(), false},
		{"category with space", Category(" หุ้นไทย").Valid(), false},
		{"sentiment member", Sentiment("neutral").Valid(), true},
		{"sentiment upper case", Sentiment("Bullish").Valid(), false},
		{"sentiment unknown", Sentiment("very-bullish").Valid(), false},
		{"sentiment empty", Sentiment("").Valid(), false},
		{"direction member", Direction("negative").Valid(), true},
		{"direction sentiment word", Direction("bearish").Valid(), false},
		{"direction empty", Direction("").Valid(), false},
		{"sector member with space", Sector("Real Estate").Valid(), true},
		{"sector Thai label", Sector("ท่องเที่ยว").Valid(), false},
		{"sector lower case", Sector("banking").Valid(), false},
	}
	for _, tc := range tests {
		if tc.valid != tc.want {
			t.Errorf("%s: Valid() = %v, want %v", tc.name, tc.valid, tc.want)
		}
	}
	for _, c := range Categories() {
		if !c.Valid() {
			t.Errorf("Category %q not valid", c)
		}
	}
	for _, s := range Sentiments() {
		if !s.Valid() {
			t.Errorf("Sentiment %q not valid", s)
		}
	}
	for _, d := range Directions() {
		if !d.Valid() {
			t.Errorf("Direction %q not valid", d)
		}
	}
	for _, s := range Sectors() {
		if !s.Valid() {
			t.Errorf("Sector %q not valid", s)
		}
	}
}
