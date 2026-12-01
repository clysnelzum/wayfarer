package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type companyPageJobsService interface {
	CompanyPageJobs(context.Context, string, int) (linkedin.CompanyPageJobs, error)
}

func (h *handler) handleCompanyPageJobs(w http.ResponseWriter, r *http.Request) {
	query, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(query) > 1 || (len(query) == 1 && (len(query["page"]) != 1 || query.Get("page") == "")) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Only one page parameter is supported.")
		return
	}
	page := 1
	if query.Has("page") {
		page, err = strconv.Atoi(query.Get("page"))
		if err != nil || page < 1 || page > linkedin.MaxCompanyJobsPage {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "page must be an integer from 1 to 9.")
			return
		}
	}
	slug := r.PathValue("slug")
	if !linkedin.ValidSlug(slug) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_slug", "Expected a LinkedIn company slug.")
		return
	}
	service, ok := h.service.(companyPageJobsService)
	if !ok {
		writeError(w, h.logger, http.StatusBadGateway, "upstream_error", "Company page jobs are unavailable.")
		return
	}
	result, err := service.CompanyPageJobs(r.Context(), slug, page)
	writeResult(w, h.logger, result, err)
}
