package api

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type verticalSearchService interface {
	SearchPosts(ctx context.Context, opts linkedin.PostSearchOptions) (linkedin.VerticalSearchResults, error)
	SearchSchools(ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error)
	SearchGroups(ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error)
	SearchEvents(ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error)
	SearchAll(ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error)
}

func (h *handler) handleSearchPosts(w http.ResponseWriter, r *http.Request) {
	if !requireGET(w, r, h.logger) {
		return
	}
	opts, ok := parseVerticalSearchQuery(w, r, h.logger, true)
	if !ok {
		return
	}
	svc, ok := h.requireVerticalSearchService(w)
	if !ok {
		return
	}
	result, err := svc.SearchPosts(r.Context(), opts)
	writeResult(w, h.logger, result, err)
}

func (h *handler) handleSearchSchools(w http.ResponseWriter, r *http.Request) {
	h.handleSimpleVerticalSearch(w, r, func(svc verticalSearchService, ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
		return svc.SearchSchools(ctx, query, page)
	})
}

func (h *handler) handleSearchGroups(w http.ResponseWriter, r *http.Request) {
	h.handleSimpleVerticalSearch(w, r, func(svc verticalSearchService, ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
		return svc.SearchGroups(ctx, query, page)
	})
}

func (h *handler) handleSearchEvents(w http.ResponseWriter, r *http.Request) {
	h.handleSimpleVerticalSearch(w, r, func(svc verticalSearchService, ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
		return svc.SearchEvents(ctx, query, page)
	})
}

func (h *handler) handleSearchAll(w http.ResponseWriter, r *http.Request) {
	h.handleSimpleVerticalSearch(w, r, func(svc verticalSearchService, ctx context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
		return svc.SearchAll(ctx, query, page)
	})
}

func (h *handler) handleSimpleVerticalSearch(
	w http.ResponseWriter,
	r *http.Request,
	call func(verticalSearchService, context.Context, string, int) (linkedin.VerticalSearchResults, error),
) {
	if !requireGET(w, r, h.logger) {
		return
	}
	opts, ok := parseVerticalSearchQuery(w, r, h.logger, false)
	if !ok {
		return
	}
	svc, ok := h.requireVerticalSearchService(w)
	if !ok {
		return
	}
	result, err := call(svc, r.Context(), opts.Query, opts.Page)
	writeResult(w, h.logger, result, err)
}

func (h *handler) requireVerticalSearchService(w http.ResponseWriter) (verticalSearchService, bool) {
	svc, ok := h.service.(verticalSearchService)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "vertical_search_unavailable", "Vertical search is unavailable.")
		return nil, false
	}
	return svc, true
}

func requireGET(w http.ResponseWriter, r *http.Request, logger *slog.Logger) bool {
	if r.Method != http.MethodGet {
		writeError(w, logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return false
	}
	return true
}

func parseVerticalSearchQuery(w http.ResponseWriter, r *http.Request, logger *slog.Logger, allowPostFilters bool) (linkedin.PostSearchOptions, bool) {
	values, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeError(w, logger, http.StatusBadRequest, "invalid_query", "Malformed search query parameters.")
		return linkedin.PostSearchOptions{}, false
	}
	for key, entries := range values {
		switch key {
		case "q", "page":
		case "sort", "date_posted":
			if !allowPostFilters {
				writeError(w, logger, http.StatusBadRequest, "invalid_query", "Unsupported search parameter.")
				return linkedin.PostSearchOptions{}, false
			}
		default:
			writeError(w, logger, http.StatusBadRequest, "invalid_query", "Unsupported search parameter.")
			return linkedin.PostSearchOptions{}, false
		}
		if len(entries) != 1 {
			writeError(w, logger, http.StatusBadRequest, "invalid_query", key+" must be supplied once.")
			return linkedin.PostSearchOptions{}, false
		}
	}

	q := values.Get("q")
	if !values.Has("q") || !linkedin.ValidVerticalSearchQuery(q) {
		writeError(w, logger, http.StatusBadRequest, "invalid_query", "q must contain 1 to 200 characters without leading/trailing whitespace or control characters.")
		return linkedin.PostSearchOptions{}, false
	}

	page := 1
	if values.Has("page") {
		rawPage := values.Get("page")
		parsed, err := strconv.Atoi(rawPage)
		if strings.TrimSpace(rawPage) != rawPage || err != nil || parsed < 1 || parsed > linkedin.MaxSearchPage {
			writeError(w, logger, http.StatusBadRequest, "invalid_query", "page must be an integer from 1 to "+strconv.Itoa(linkedin.MaxSearchPage)+".")
			return linkedin.PostSearchOptions{}, false
		}
		page = parsed
	}

	opts := linkedin.PostSearchOptions{
		Query: q,
		Page:  page,
	}
	if allowPostFilters {
		if values.Has("sort") {
			sort := values.Get("sort")
			if sort == "" || !linkedin.ValidPostSort(sort) {
				writeError(w, logger, http.StatusBadRequest, "invalid_query", "sort must be relevance or date.")
				return linkedin.PostSearchOptions{}, false
			}
			opts.Sort = sort
		}
		if values.Has("date_posted") {
			datePosted := values.Get("date_posted")
			if datePosted == "" || !linkedin.ValidPostDatePosted(datePosted) {
				writeError(w, logger, http.StatusBadRequest, "invalid_query", "date_posted must be past-24h, past-week, or past-month.")
				return linkedin.PostSearchOptions{}, false
			}
			opts.DatePosted = datePosted
		}
	}
	return opts, true
}
