package api

import (
	"context"
	"net/http"
	"net/url"
	"strings"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type companyPeopleReader interface {
	CompanyPeople(ctx context.Context, slug, query string) (linkedin.CompanyPeopleResults, error)
}

func (h *handler) handleCompanyPeople(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	q, errMsg := parseCompanyPeopleQuery(query)
	if errMsg != "" {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", errMsg)
		return
	}
	slug := r.PathValue("slug")
	if !linkedin.ValidSlug(slug) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_slug", "Expected a LinkedIn company slug.")
		return
	}
	reader, ok := h.service.(companyPeopleReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "company_people_unavailable", "Company people extraction is unavailable.")
		return
	}
	result, err := reader.CompanyPeople(r.Context(), slug, q)
	writeResult(w, h.logger, result, err)
}

func parseCompanyPeopleQuery(values url.Values) (string, string) {
	if len(values) == 0 {
		return "", ""
	}
	if len(values) != 1 || len(values["q"]) != 1 {
		return "", "Only one optional q parameter is supported."
	}
	q := values.Get("q")
	if strings.TrimSpace(q) != q || !linkedin.ValidPublicSearchQuery(q) {
		return "", "q must contain 1 to 240 UTF-8 bytes."
	}
	return q, ""
}
