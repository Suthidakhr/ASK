package domain

import (
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func validArticle() NewArticle {
	return NewArticle{
		Headline:    "ธปท. คงดอกเบี้ยนโยบายที่ 2.00%",
		Summary:     "กนง. คงดอกเบี้ยตามคาด",
		Source:      "Bangkok Post",
		SourceURL:   "https://www.bangkokpost.com/business/x",
		Content:     "<p>คณะกรรมการนโยบายการเงินมีมติคงอัตราดอกเบี้ย</p>",
		Category:    CategoryGlobalRates,
		PublishedAt: time.Date(2026, 6, 21, 9, 0, 0, 0, time.UTC),
	}
}

func fieldsOf(ve *ValidationError) []string {
	if ve == nil {
		return nil
	}
	out := make([]string, 0, len(ve.Fields))
	for _, f := range ve.Fields {
		out = append(out, f.Field+":"+f.Type)
	}
	return out
}

func TestNewArticleValidate(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		mutate func(a *NewArticle)
		want   []string
	}{
		{"empty headline", func(a *NewArticle) { a.Headline = "" }, []string{"headline:string_too_short"}},
		{"empty source", func(a *NewArticle) { a.Source = "" }, []string{"source:string_too_short"}},
		{"empty content", func(a *NewArticle) { a.Content = "" }, []string{"content:string_too_short"}},
		{"ftp url", func(a *NewArticle) { a.SourceURL = "ftp://x.test/a" }, []string{"source_url:value_error"}},
		{"url scheme in upper case (v1 is case-sensitive)", func(a *NewArticle) { a.SourceURL = "HTTPS://x.test/a" }, []string{"source_url:value_error"}},
		{"empty url", func(a *NewArticle) { a.SourceURL = "" }, []string{"source_url:value_error"}},
		{"zero published_at", func(a *NewArticle) { a.PublishedAt = time.Time{} }, []string{"published_at:missing"}},
		{"unknown category", func(a *NewArticle) { a.Category = "energy" }, []string{"category:literal_error"}},
		{"empty category", func(a *NewArticle) { a.Category = "" }, []string{"category:literal_error"}},
		{"content with no text after HTML (D-224)", func(a *NewArticle) { a.Content = "<p> </p>" }, []string{"content:value_error"}},
		{"content of spaces only (D-224)", func(a *NewArticle) { a.Content = "   " }, []string{"content:value_error"}},
		{"NUL in headline (D-224)", func(a *NewArticle) { a.Headline = "a\x00b" }, []string{"headline:value_error"}},
		{"NUL in summary", func(a *NewArticle) { a.Summary = "\x00" }, []string{"summary:value_error"}},
		{"NUL in source_url", func(a *NewArticle) { a.SourceURL = "https://x.test/\x00" }, []string{"source_url:value_error"}},
		{"NUL in content", func(a *NewArticle) { a.Content = "text\x00" }, []string{"content:value_error"}},
		{"NUL in source", func(a *NewArticle) { a.Source = "\x00" }, []string{"source:value_error"}},
		{
			"every field wrong: all listed, v1 order",
			func(a *NewArticle) {
				*a = NewArticle{SourceURL: "ftp://x", Category: "x", Summary: "\x00"}
			},
			[]string{"headline:string_too_short", "source:string_too_short", "source_url:value_error", "published_at:missing", "category:literal_error", "content:string_too_short", "summary:value_error"},
		},
		{"whitespace-only headline and source accepted (v1 min_length=1)", func(a *NewArticle) { a.Headline, a.Source = " ", "\t" }, nil},
		{"empty summary accepted", func(a *NewArticle) { a.Summary = "" }, nil},
		{"http url accepted", func(a *NewArticle) { a.SourceURL = "http://x.test" }, nil},
		{"valid", func(*NewArticle) {}, nil},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			a := validArticle()
			tc.mutate(&a)
			ve := a.Validate()
			if diff := cmp.Diff(tc.want, fieldsOf(ve)); diff != "" {
				t.Errorf("Validate() fields (-want +got):\n%s", diff)
			}
			if ve != nil {
				for _, f := range ve.Fields {
					if f.Msg == "" {
						t.Errorf("%s: empty msg", f.Field)
					}
				}
			}
		})
	}
}
