package httpapi

import (
	"context"
	"errors"
	"math/big"
	"net/http"
	"regexp"
	"strings"
	"unicode/utf8"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// NewsReader is what the news routes need; *service.News implements it.
type NewsReader interface {
	List(ctx context.Context, category domain.Category, limit int) ([]domain.NewsItem, error)
	Get(ctx context.Context, id string) (domain.NewsItem, error)
	Categories() []domain.Category
}

const newsNotFound = "News not found"

const (
	defaultNewsLimit = 20
	minNewsLimit     = 1
	maxNewsLimit     = 50
)

// GET /news/ (v1 routers/news.py get_news).
func handleListNews(news NewsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		category, limit, ve := parseNewsQuery(r)
		if ve != nil {
			writeValidationError(w, r, locQuery, ve)
			return
		}
		items, err := news.List(r.Context(), category, limit)
		if err != nil {
			writeServiceError(w, r, "list news failed", err)
			return
		}
		writeJSON(w, r, http.StatusOK, newsListResponse(items))
	}
}

// GET /news/categories (v1 get_categories). No database call.
func handleNewsCategories(news NewsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, r, http.StatusOK, categoriesResponse(news.Categories()))
	}
}

func categoriesResponse(cats []domain.Category) CategoriesResponse {
	return CategoriesResponse{Categories: nonNil(cats)}
}

// GET /news/{id} (v1 get_news_by_id): any stored article, whatever its age.
func handleGetNews(news NewsReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id") // unescaped by ServeMux
		switch {
		case strings.Contains(id, "/"):
			// "/news/a%2Fb": Starlette routed the decoded path /news/a/b, which
			// matches no route, so v1 answered the router's 404, not "News not found".
			writeError(w, r, http.StatusNotFound, "Not Found")
			return
		case !utf8.ValidString(id) || strings.ContainsRune(id, 0):
			// No stored id can match ("%FF" was U+FFFD in v1), and PostgreSQL
			// refuses such text with an error, which would be a 500.
			writeError(w, r, http.StatusNotFound, newsNotFound)
			return
		}
		item, err := news.Get(r.Context(), id)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(w, r, http.StatusNotFound, newsNotFound)
		case err != nil:
			writeServiceError(w, r, "get news failed", err)
		default:
			writeJSON(w, r, http.StatusOK, newsItemDTO(item))
		}
	}
}

func newsListResponse(items []domain.NewsItem) NewsListResponse {
	resp := NewsListResponse{Items: nonNil(newsItemDTOs(items))}
	if len(items) > 0 {
		ts := domain.NewTimestamp(items[0].PublishedAt)
		resp.LastUpdated = &ts
	}
	return resp
}

// parseNewsQuery validates like FastAPI 0.115 / Pydantic 2.9 did for
// `category: NewsCategory | None = None, limit: int = Query(20, ge=1, le=50)`:
// a repeated key uses its last value (Starlette), an empty category is invalid
// (not "no filter"), and every invalid parameter is reported, category first.
func parseNewsQuery(r *http.Request) (domain.Category, int, *domain.ValidationError) {
	q := starletteQuery(r.URL.RawQuery)
	var fields []domain.FieldError

	var category domain.Category
	if vs, ok := q["category"]; ok {
		category = domain.Category(vs[len(vs)-1])
		if !category.Valid() {
			fields = append(fields, domain.FieldError{Field: "category", Msg: categoryLiteralMsg(), Type: "literal_error"})
		}
	}

	limit := defaultNewsLimit
	if vs, ok := q["limit"]; ok {
		n, fe := parseLimit(vs[len(vs)-1])
		if fe != nil {
			fields = append(fields, *fe)
		}
		limit = n
	}

	if len(fields) > 0 {
		return "", 0, &domain.ValidationError{Fields: fields}
	}
	return category, limit, nil
}

// starletteQuery parses a raw query string the way Starlette does
// (urllib.parse.parse_qsl(qs.decode("latin-1"), keep_blank_values=True)).
// url.ParseQuery differs on malformed input: it drops a pair containing ';' or
// a bad '%' escape, so "?limit=%zz" would silently mean the default (200)
// where v1 answers 422. Here only '&' separates pairs, a pair without '=' has
// the value "", '+' is a space, a bad escape stays literal, escaped bytes are
// UTF-8 (invalid → U+FFFD) and an unescaped byte is a Latin-1 character.
func starletteQuery(raw string) map[string][]string {
	q := make(map[string][]string)
	for _, pair := range strings.Split(raw, "&") {
		if pair == "" {
			continue
		}
		name, value, _ := strings.Cut(pair, "=")
		k := pyUnquotePlus(name)
		q[k] = append(q[k], pyUnquotePlus(value))
	}
	return q
}

// pyUnquotePlus is Python's urllib.parse.unquote_plus on a Latin-1 decoded string.
func pyUnquotePlus(s string) string {
	var out strings.Builder
	var esc []byte // a run of %XX bytes, decoded together as UTF-8
	flush := func() {
		if len(esc) > 0 {
			out.WriteString(strings.ToValidUTF8(string(esc), string(utf8.RuneError)))
			esc = esc[:0]
		}
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			esc = append(esc, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		flush()
		if c == '+' {
			c = ' '
		}
		out.WriteRune(rune(c)) // Latin-1: byte value = code point
	}
	flush()
	return out.String()
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c <= '9':
		return c - '0'
	case c <= 'F':
		return c - 'A' + 10
	default:
		return c - 'a' + 10
	}
}

func categoryLiteralMsg() string {
	cats := domain.Categories()
	quoted := make([]string, 0, len(cats))
	for _, c := range cats {
		quoted = append(quoted, "'"+string(c)+"'")
	}
	return "Input should be " + strings.Join(quoted[:len(quoted)-1], ", ") + " or " + quoted[len(quoted)-1]
}

// Pydantic's lax str → int: surrounding whitespace, a sign, leading zeros,
// single underscores between digits and a fraction of only zeros are accepted
// ("+05", "1_0", "5.00"); "5.5", "5.", "1e1", "0x5" are not (probed on 2.9.2).
var pydanticIntRe = regexp.MustCompile(`^[+-]?[0-9]+(_[0-9]+)*(\.0+)?$`)

// maxIntStringLen is pydantic-core's cap on a str → int input (after trimming
// whitespace); longer is int_parsing_size. It also bounds the math/big work.
const maxIntStringLen = 4300

func parseLimit(raw string) (int, *domain.FieldError) {
	s := strings.TrimSpace(raw)
	if len(s) > maxIntStringLen {
		return 0, &domain.FieldError{Field: "limit", Msg: "Unable to parse input string as an integer, exceeded maximum size", Type: "int_parsing_size"}
	}
	if !pydanticIntRe.MatchString(s) {
		return 0, &domain.FieldError{Field: "limit", Msg: "Input should be a valid integer, unable to parse string as an integer", Type: "int_parsing"}
	}
	if i := strings.IndexByte(s, '.'); i >= 0 {
		s = s[:i]
	}
	n, ok := new(big.Int).SetString(strings.ReplaceAll(s, "_", ""), 10)
	if !ok {
		return 0, &domain.FieldError{Field: "limit", Msg: "Input should be a valid integer, unable to parse string as an integer", Type: "int_parsing"}
	}
	switch {
	case n.Cmp(big.NewInt(minNewsLimit)) < 0:
		return 0, &domain.FieldError{Field: "limit", Msg: "Input should be greater than or equal to 1", Type: "greater_than_equal"}
	case n.Cmp(big.NewInt(maxNewsLimit)) > 0:
		return 0, &domain.FieldError{Field: "limit", Msg: "Input should be less than or equal to 50", Type: "less_than_equal"}
	}
	return int(n.Int64()), nil
}
