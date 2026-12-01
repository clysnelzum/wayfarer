package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type socialSurfacesReader interface {
	Notifications(ctx context.Context, limit int) (linkedin.NotificationsResult, error)
	Connections(ctx context.Context, limit int) (linkedin.ConnectionsResult, error)
	Invitations(ctx context.Context, direction string, limit int) (linkedin.InvitationsResult, error)
	Conversations(ctx context.Context, limit int) (linkedin.ConversationsResult, error)
	School(ctx context.Context, slug string) (linkedin.School, error)
}

func (h *handler) requireSocialSurfacesReader(w http.ResponseWriter, r *http.Request) (socialSurfacesReader, bool) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return nil, false
	}
	reader, ok := h.service.(socialSurfacesReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "social_surfaces_unavailable", "Social surface extraction is unavailable.")
		return nil, false
	}
	return reader, true
}

func parseSocialLimitParam(raw string) (int, error) {
	limit, err := strconv.Atoi(raw)
	if err != nil || limit < 1 || limit > linkedin.MaxSocialListLimit {
		return 0, errors.New("limit must be an integer from 1 to " + strconv.Itoa(linkedin.MaxSocialListLimit) + ".")
	}
	return limit, nil
}

func parseSocialListQuery(values url.Values) (int, error) {
	if len(values) == 0 {
		return 0, nil
	}
	if len(values) != 1 || len(values["limit"]) != 1 || strings.TrimSpace(values.Get("limit")) == "" {
		return 0, errors.New("Only one limit parameter is supported.")
	}
	return parseSocialLimitParam(values.Get("limit"))
}

func (h *handler) handleSocialList(
	w http.ResponseWriter,
	r *http.Request,
	call func(socialSurfacesReader, int) (any, error),
) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	limit, err := parseSocialListQuery(query)
	if err != nil {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", err.Error())
		return
	}
	reader, ok := h.requireSocialSurfacesReader(w, r)
	if !ok {
		return
	}
	result, err := call(reader, limit)
	writeResult(w, h.logger, result, err)
}

func (h *handler) handleNotifications(w http.ResponseWriter, r *http.Request) {
	h.handleSocialList(w, r, func(reader socialSurfacesReader, limit int) (any, error) {
		return reader.Notifications(r.Context(), limit)
	})
}

func (h *handler) handleConnections(w http.ResponseWriter, r *http.Request) {
	h.handleSocialList(w, r, func(reader socialSurfacesReader, limit int) (any, error) {
		return reader.Connections(r.Context(), limit)
	})
}

func (h *handler) handleConversations(w http.ResponseWriter, r *http.Request) {
	h.handleSocialList(w, r, func(reader socialSurfacesReader, limit int) (any, error) {
		return reader.Conversations(r.Context(), limit)
	})
}

func (h *handler) handleInvitations(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	for key, entries := range query {
		if key != "direction" && key != "limit" {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Unsupported invitation query parameter.")
			return
		}
		if len(entries) != 1 || strings.TrimSpace(entries[0]) == "" {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Invitation parameters must be supplied once and cannot be empty.")
			return
		}
	}

	direction := "received"
	if query.Has("direction") {
		direction = query.Get("direction")
		if direction != "received" && direction != "sent" {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "direction must be received or sent.")
			return
		}
	}

	limit := 0
	if query.Has("limit") {
		var err error
		limit, err = parseSocialLimitParam(query.Get("limit"))
		if err != nil {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", err.Error())
			return
		}
	}

	reader, ok := h.requireSocialSurfacesReader(w, r)
	if !ok {
		return
	}
	result, err := reader.Invitations(r.Context(), direction, limit)
	writeResult(w, h.logger, result, err)
}

func (h *handler) handleSchool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	if !h.rejectQueryParams(w, r) {
		return
	}
	slug := r.PathValue("slug")
	if !linkedin.ValidSlug(slug) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_slug", "Expected a LinkedIn school slug.")
		return
	}
	reader, ok := h.requireSocialSurfacesReader(w, r)
	if !ok {
		return
	}
	result, err := reader.School(r.Context(), slug)
	writeResult(w, h.logger, result, err)
}
