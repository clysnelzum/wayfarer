package api

import (
	"context"
	"net/http"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type profileDetailsReader interface {
	ProfileDetails(ctx context.Context, slug, section string) (linkedin.ProfileDetails, error)
}

func (h *handler) handleProfileDetails(w http.ResponseWriter, r *http.Request) {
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
	section := r.PathValue("section")
	if !linkedin.ValidProfileDetailSection(section) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_profile_details_section", "Supported sections are experience, education, skills, certifications, projects, recommendations, interests, languages, volunteering, volunteering-experiences, publications, honors, courses, organizations, patents, test-scores, and causes.")
		return
	}
	reader, ok := h.service.(profileDetailsReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "profile_details_unavailable", "Profile details extraction is unavailable.")
		return
	}
	result, err := reader.ProfileDetails(r.Context(), slug, section)
	writeResult(w, h.logger, result, err)
}
