package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"testing"
)

func TestNormalizeContent(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, in, want string
	}{
		{"entity NBSP inside a tag", "<p>Hello&nbsp;World</p>", "hello world"},
		{"plain text with runs of spaces", "hello   world", "hello world"},
		{"block tags are word boundaries", "<p>Hello</p><p>World</p>", "hello world"},
		{"case folded", "Fed", "fed"},
		{"entities decoded", "A &amp; B", "a & b"},
		{"script text dropped", "<script>x()</script>Hi", "hi"},
		{"style text dropped", "<style>p{color:red}</style><p>Hi</p>", "hi"},
		{"upper-case script tag", "<SCRIPT>x()</SCRIPT>Hi", "hi"},
		{"stray end tag keeps the text", "</script>Hi", "hi"},
		{"comment dropped", "<!-- note -->Hi", "hi"},
		{"thai text unchanged", "ธปท. คงดอกเบี้ยนโยบายที่ 2.00%", "ธปท. คงดอกเบี้ยนโยบายที่ 2.00%"},
		{"tabs, newlines and a raw NBSP collapse", "a\tb\nc d  \r\n e", "a b c d e"},
		{"self-closing tag is a boundary", "line<br/>next", "line next"},
		{"empty", "", ""},
		{"only spaces", "   ", ""},
		{"only an empty paragraph", "<p></p>", ""},
		{"paragraph with a space", "<p> </p>", ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := NormalizeContent(tc.in); got != tc.want {
				t.Errorf("NormalizeContent(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}

func TestContentHash(t *testing.T) {
	t.Parallel()
	hexRe := regexp.MustCompile(`^[0-9a-f]{64}$`)

	t.Run("markup, case and whitespace variants hash equally", func(t *testing.T) {
		t.Parallel()
		pairs := [][2]string{
			{"<p>Hello&nbsp;World</p>", "hello   world"},
			{"<p>Hello</p><p>World</p>", "hello world"},
			{"Fed", "fed"},
		}
		for _, p := range pairs {
			if a, b := ContentHash(p[0]), ContentHash(p[1]); a != b {
				t.Errorf("ContentHash(%q) = %s, ContentHash(%q) = %s, want equal", p[0], a, p[1], b)
			}
		}
	})
	t.Run("different words hash differently", func(t *testing.T) {
		t.Parallel()
		if ContentHash("hello world") == ContentHash("hello there") {
			t.Error("different texts gave the same hash")
		}
	})
	t.Run("64 lowercase hex characters", func(t *testing.T) {
		t.Parallel()
		for _, s := range []string{"", "x", "ธปท. คงดอกเบี้ย", "<p>A</p>"} {
			if h := ContentHash(s); !hexRe.MatchString(h) {
				t.Errorf("ContentHash(%q) = %q, want 64 lowercase hex chars", s, h)
			}
		}
	})
	t.Run("known vector", func(t *testing.T) {
		t.Parallel()
		const want = "b94d27b9934d3e08a52e52d7da7dabfac484efe37a5380ee9088f7ace2efcde9"
		sum := sha256.Sum256([]byte("hello world"))
		if hex.EncodeToString(sum[:]) != want {
			t.Fatal("test vector is wrong")
		}
		if got := ContentHash("<b>Hello</b>  World"); got != want {
			t.Errorf("ContentHash = %s, want SHA-256(\"hello world\") %s", got, want)
		}
	})
}
