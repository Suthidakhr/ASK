package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"golang.org/x/net/html"
)

// NormalizeContent reduces an article body to the text the dedupe compares
// (D-049, D-225): markup removed, entities decoded, script/style text dropped,
// every tag boundary a space, whitespace collapsed, lowercased. Only the hash
// uses it; the stored content stays as the caller sent it.
func NormalizeContent(s string) string {
	z := html.NewTokenizer(strings.NewReader(s))
	var b strings.Builder
	inRawText := false
	for {
		switch z.Next() {
		case html.ErrorToken:
			// The reader is a strings.Reader, so the only error is io.EOF.
			return strings.ToLower(strings.Join(strings.Fields(b.String()), " "))
		case html.TextToken:
			if !inRawText {
				b.Write(z.Text())
			}
		case html.StartTagToken:
			b.WriteByte(' ')
			if isRawTextTag(z) {
				inRawText = true
			}
		case html.EndTagToken:
			b.WriteByte(' ')
			if isRawTextTag(z) {
				inRawText = false
			}
		case html.SelfClosingTagToken:
			b.WriteByte(' ')
		}
	}
}

// isRawTextTag reports a <script> or <style> tag, whose text is code, not
// article text. The tokenizer reads their content as one raw text token, so a
// tag inside them is never seen and a flag is enough (no nesting).
func isRawTextTag(z *html.Tokenizer) bool {
	name, _ := z.TagName()
	return string(name) == "script" || string(name) == "style"
}

// ContentHash is the lowercase hex SHA-256 of NormalizeContent(s): the
// content_hash column, unique per article.
func ContentHash(s string) string {
	sum := sha256.Sum256([]byte(NormalizeContent(s)))
	return hex.EncodeToString(sum[:])
}
