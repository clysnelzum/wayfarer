package api

import (
	"context"
	"net/http"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type profileContactReader interface {
	ProfileContactInfo(ctx context.Context, slug string) (linkedin.ProfileContactInfo, error)
}

func (h *handler) handleProfileContactInfo(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	if !h.rejectQueryParams(w, r) {
		return
	}
	slug := r.PathValue("slug")
	if !linkedin.ValidSlug(slug) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_slug", "Expected a LinkedIn profile slug.")
		return
	}
	reader, ok := h.service.(profileContactReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "profile_contact_unavailable", "Profile contact info extraction is unavailable.")
		return
	}
	result, err := reader.ProfileContactInfo(r.Context(), slug)
	writeResult(w, h.logger, result, err)
}
