package api

import (
	"context"
	"net/http"
	"strconv"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type postsReader interface {
	Post(ctx context.Context, id string) (linkedin.PostDetail, error)
	PostComments(ctx context.Context, id string, limit int) (linkedin.PostCommentsResult, error)
	ProfilePosts(ctx context.Context, slug string, limit int) (linkedin.EntityPostsResult, error)
	CompanyPosts(ctx context.Context, slug string, limit int) (linkedin.EntityPostsResult, error)
}

func (h *handler) handlePost(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	if !h.rejectQueryParams(w, r) {
		return
	}
	id := r.PathValue("id")
	if !linkedin.ValidPostID(id) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_post_id", "Expected a numeric post ID, LinkedIn post URN, or post slug.")
		return
	}
	reader, ok := h.service.(postsReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "posts_unavailable", "Post extraction is unavailable.")
		return
	}
	result, err := reader.Post(r.Context(), id)
	writeResult(w, h.logger, result, err)
}

func (h *handler) handlePostComments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	limit, ok := h.parseOptionalLimitQuery(w, r, linkedin.MaxPostCommentsLimit)
	if !ok {
		return
	}
	id := r.PathValue("id")
	if !linkedin.ValidPostID(id) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_post_id", "Expected a numeric post ID, LinkedIn post URN, or post slug.")
		return
	}
	reader, ok := h.service.(postsReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "posts_unavailable", "Post comments extraction is unavailable.")
		return
	}
	result, err := reader.PostComments(r.Context(), id, limit)
	writeResult(w, h.logger, result, err)
}

func (h *handler) handleProfilePosts(w http.ResponseWriter, r *http.Request) {
	h.handleEntityPosts(w, r, "Expected a LinkedIn profile slug.", func(reader postsReader, ctx context.Context, slug string, limit int) (linkedin.EntityPostsResult, error) {
		return reader.ProfilePosts(ctx, slug, limit)
	})
}

func (h *handler) handleCompanyPosts(w http.ResponseWriter, r *http.Request) {
	h.handleEntityPosts(w, r, "Expected a LinkedIn company slug.", func(reader postsReader, ctx context.Context, slug string, limit int) (linkedin.EntityPostsResult, error) {
		return reader.CompanyPosts(ctx, slug, limit)
	})
}

func (h *handler) handleEntityPosts(
	w http.ResponseWriter,
	r *http.Request,
	invalidSlugMessage string,
	fetch func(postsReader, context.Context, string, int) (linkedin.EntityPostsResult, error),
) {
	if r.Method != http.MethodGet {
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
		return
	}
	limit, ok := h.parseOptionalLimitQuery(w, r, linkedin.MaxEntityPostsLimit)
	if !ok {
		return
	}
	slug := r.PathValue("slug")
	if !linkedin.ValidSlug(slug) {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_slug", invalidSlugMessage)
		return
	}
	reader, ok := h.service.(postsReader)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "posts_unavailable", "Posts extraction is unavailable.")
		return
	}
	result, err := fetch(reader, r.Context(), slug, limit)
	writeResult(w, h.logger, result, err)
}

func (h *handler) parseOptionalLimitQuery(w http.ResponseWriter, r *http.Request, maxLimit int) (int, bool) {
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return 0, false
	}
	if len(query) == 0 {
		return 0, true
	}
	if len(query) != 1 || len(query["limit"]) != 1 {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Only one limit parameter is supported.")
		return 0, false
	}
	limit, err := strconv.Atoi(query.Get("limit"))
	if err != nil || limit < 1 || limit > maxLimit {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "limit must be an integer from 1 to "+strconv.Itoa(maxLimit)+".")
		return 0, false
	}
	return limit, true
}
