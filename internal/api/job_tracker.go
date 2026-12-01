package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type jobTrackerReader interface {
	JobTracker(ctx context.Context, stage string, page int) (linkedin.JobTrackerResults, error)
}

func (h *handler) handleJobTracker(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	stage, page, errMsg := parseJobTrackerQuery(query)
	if errMsg != "" {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", errMsg)
		return
	}
	reader, ok := h.service.(jobTrackerReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "job_tracker_unavailable", "Job tracker is unavailable.")
		return
	}
	result, err := reader.JobTracker(r.Context(), stage, page)
	writeResult(w, h.logger, result, err)
}

func parseJobTrackerQuery(values url.Values) (string, int, string) {
	for key, entries := range values {
		switch key {
		case "stage", "page":
		default:
			return "", 0, "Unsupported job tracker parameter."
		}
		if len(entries) != 1 || entries[0] == "" {
			return "", 0, "Job tracker parameters must be supplied once and cannot be empty."
		}
	}
	stage := string(linkedin.JobTrackerStageSaved)
	if values.Has("stage") {
		stage = values.Get("stage")
		if !linkedin.ValidJobTrackerStage(stage) {
			return "", 0, "stage must be one of applied, saved, interview, or archived."
		}
	}
	page := 1
	if values.Has("page") {
		parsed, err := strconv.Atoi(values.Get("page"))
		if err != nil || parsed < 1 || parsed > linkedin.MaxJobTrackerPage {
			return "", 0, "page must be an integer from 1 to " + strconv.Itoa(linkedin.MaxJobTrackerPage) + "."
		}
		page = parsed
	}
	return stage, page, ""
}
