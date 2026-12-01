package api

import (
	"net/http"

	"github.com/clysnelzum/wayfarer/docs"
)

func (h *handler) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if !h.rejectQueryParams(w, r) {
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	if _, err := w.Write(docs.OpenAPISpec); err != nil && h.logger != nil {
		h.logger.Debug("write openapi spec", "error", err)
	}
}
