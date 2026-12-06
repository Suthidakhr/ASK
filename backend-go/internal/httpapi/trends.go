package httpapi

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/Suthidakhr/ASK/backend-go/internal/domain"
)

// ThemeReader is what the trends routes need; *service.Themes implements it.
type ThemeReader interface {
	Active(ctx context.Context) ([]domain.Theme, error)
	Get(ctx context.Context, id string) (domain.Theme, []domain.NewsItem, error)
}

const (
	themeNotFound = "Theme not found"
	themeArchived = "Theme archived"
)

// GET /trends/ (v1 routers/trends.py get_themes): the active themes, newest
// article first; [] when there are none.
func handleListThemes(themes ThemeReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		list, err := themes.Active(r.Context())
		if err != nil {
			writeServiceError(w, r, "list themes failed", err)
			return
		}
		writeJSON(w, r, http.StatusOK, themeSummaryDTOs(list))
	}
}

// GET /trends/{id} (v1 get_theme): an active theme with its constituents,
// 404 for an unknown id, 410 for a superseded or archived theme (FR-T04).
func handleGetTheme(themes ThemeReader) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id") // unescaped by ServeMux
		switch {
		case strings.Contains(id, "/"):
			// Same as GET /news/{id}: Starlette routed the decoded path, no route matched.
			writeError(w, r, http.StatusNotFound, "Not Found")
			return
		case !utf8.ValidString(id) || strings.ContainsRune(id, 0):
			// No stored id can match, and PostgreSQL would refuse such text (500).
			writeError(w, r, http.StatusNotFound, themeNotFound)
			return
		}
		th, articles, err := themes.Get(r.Context(), id)
		switch {
		case errors.Is(err, domain.ErrNotFound):
			writeError(w, r, http.StatusNotFound, themeNotFound)
		case errors.Is(err, domain.ErrArchived):
			writeError(w, r, http.StatusGone, themeArchived)
		case err != nil:
			writeServiceError(w, r, "get theme failed", err)
		default:
			writeJSON(w, r, http.StatusOK, themeDTO(th, articles))
		}
	}
}
