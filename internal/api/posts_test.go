package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type postsTestService struct {
	Service
	called      bool
	id          string
	slug        string
	limit       int
	postRes     linkedin.PostDetail
	commentsRes linkedin.PostCommentsResult
	entityRes   linkedin.EntityPostsResult
	err         error
}

func (s *postsTestService) Post(_ context.Context, id string) (linkedin.PostDetail, error) {
	s.called = true
	s.id = id
	return s.postRes, s.err
}

func (s *postsTestService) PostComments(_ context.Context, id string, limit int) (linkedin.PostCommentsResult, error) {
	s.called = true
	s.id = id
	s.limit = limit
	return s.commentsRes, s.err
}

func (s *postsTestService) ProfilePosts(_ context.Context, slug string, limit int) (linkedin.EntityPostsResult, error) {
	s.called = true
	s.slug = slug
	s.limit = limit
	return s.entityRes, s.err
}

func (s *postsTestService) CompanyPosts(_ context.Context, slug string, limit int) (linkedin.EntityPostsResult, error) {
	s.called = true
	s.slug = slug
	s.limit = limit
	return s.entityRes, s.err
}

func newPostsTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/posts/{id}/comments", h.handlePostComments)
	mux.HandleFunc("/v1/posts/{id}", h.handlePost)
	mux.HandleFunc("/v1/profiles/{slug}/posts", h.handleProfilePosts)
	mux.HandleFunc("/v1/companies/{slug}/posts", h.handleCompanyPosts)
	return mux
}

func TestPostHTTPRoute(t *testing.T) {
	svc := &postsTestService{
		postRes: linkedin.PostDetail{
			ID:             "7123456789",
			URN:            "urn:li:activity:7123456789",
			URL:            "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
			Text:           "Hello world",
			ReactionsCount: 10,
		},
	}
	mux := newPostsTestMux(svc)

	req := httptest.NewRequest(http.MethodGet, "/v1/posts/urn:li:activity:7123456789", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.called || svc.id != "urn:li:activity:7123456789" {
		t.Fatalf("unexpected service call: called=%t id=%q", svc.called, svc.id)
	}
	var got linkedin.PostDetail
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.ID != "7123456789" || got.Text != "Hello world" || got.ReactionsCount != 10 {
		t.Fatalf("unexpected decoded PostDetail: %+v", got)
	}
}

func TestPostCommentsHTTPRoute(t *testing.T) {
	svc := &postsTestService{
		commentsRes: linkedin.PostCommentsResult{
			PostID: "7123456789",
			URL:    "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
			Total:  1,
			Comments: []linkedin.PostComment{
				{ID: "c1", AuthorName: "Alex", Text: "Great!"},
			},
		},
	}
	mux := newPostsTestMux(svc)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/posts/7123456789/comments?limit=25", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.called || svc.id != "7123456789" || svc.limit != 25 {
		t.Fatalf("unexpected service call: called=%t id=%q limit=%d", svc.called, svc.id, svc.limit)
	}
	var got linkedin.PostCommentsResult
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Comments) != 1 || got.Comments[0].Text != "Great!" {
		t.Fatalf("unexpected decoded PostCommentsResult: %+v", got)
	}
}

func TestProfileAndCompanyPostsHTTPRoutes(t *testing.T) {
	svc := &postsTestService{
		entityRes: linkedin.EntityPostsResult{
			EntityType: "person",
			Slug:       "jane-doe",
			URL:        "https://www.linkedin.com/in/jane-doe/recent-activity/all/",
			Items:      []linkedin.EntityPostItem{{ID: "111", Text: "Update"}},
		},
	}
	mux := newPostsTestMux(svc)

	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles/jane-doe/posts", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("profile posts status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if svc.slug != "jane-doe" || svc.limit != 0 {
		t.Fatalf("unexpected profile posts call: slug=%q limit=%d", svc.slug, svc.limit)
	}

	svc.called = false
	svc.entityRes = linkedin.EntityPostsResult{
		EntityType: "company",
		Slug:       "acme-corp",
		URL:        "https://www.linkedin.com/company/acme-corp/posts/",
		Empty:      true,
		Items:      []linkedin.EntityPostItem{},
	}
	rec = httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/companies/acme-corp/posts?limit=12", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("company posts status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if svc.slug != "acme-corp" || svc.limit != 12 {
		t.Fatalf("unexpected company posts call: slug=%q limit=%d", svc.slug, svc.limit)
	}
}

func TestPostsHTTPValidationAndErrors(t *testing.T) {
	badRequests := []struct {
		method string
		target string
		status int
	}{
		{http.MethodPost, "/v1/posts/7123456789", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/posts/7123456789?unused=1", http.StatusBadRequest},
		{http.MethodGet, "/v1/posts/urn:li:bad:123", http.StatusBadRequest},
		{http.MethodPost, "/v1/posts/7123456789/comments", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/posts/7123456789/comments?limit=0", http.StatusBadRequest},
		{http.MethodGet, "/v1/posts/7123456789/comments?limit=51", http.StatusBadRequest},
		{http.MethodGet, "/v1/posts/7123456789/comments?limit=5&limit=6", http.StatusBadRequest},
		{http.MethodGet, "/v1/posts/7123456789/comments?foo=bar", http.StatusBadRequest},
		{http.MethodPost, "/v1/profiles/jane-doe/posts", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/profiles/-bad/posts", http.StatusBadRequest},
		{http.MethodGet, "/v1/profiles/jane-doe/posts?limit=31", http.StatusBadRequest},
		{http.MethodPost, "/v1/companies/acme-corp/posts", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/companies/bad%2Fslug/posts", http.StatusBadRequest},
		{http.MethodGet, "/v1/companies/acme-corp/posts?limit=abc", http.StatusBadRequest},
	}
	for _, tc := range badRequests {
		svc := &postsTestService{}
		mux := newPostsTestMux(svc)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
		if rec.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d (body=%s)", tc.method, tc.target, rec.Code, tc.status, rec.Body.String())
		}
		if svc.called {
			t.Errorf("%s %s: invalid request reached service", tc.method, tc.target)
		}
	}

	notFoundCases := []struct {
		target   string
		err      error
		wantCode string
	}{
		{"/v1/posts/999", linkedin.ErrPostNotFound, "post_not_found"},
		{"/v1/posts/999/comments", linkedin.ErrPostNotFound, "post_not_found"},
		{"/v1/profiles/missing/posts", linkedin.ErrProfileNotFound, "profile_not_found"},
		{"/v1/companies/missing/posts", linkedin.ErrCompanyNotFound, "company_not_found"},
	}
	for _, tc := range notFoundCases {
		rec := httptest.NewRecorder()
		newPostsTestMux(&postsTestService{err: tc.err}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.target, nil))
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s status = %d, want 404 (body=%s)", tc.target, rec.Code, rec.Body.String())
		}
		var errBody errorResponse
		if err := json.Unmarshal(rec.Body.Bytes(), &errBody); err != nil {
			t.Fatal(err)
		}
		if errBody.Error.Code != tc.wantCode {
			t.Fatalf("%s error code = %q, want %q", tc.target, errBody.Error.Code, tc.wantCode)
		}
	}

	var plainSvc stub
	for _, target := range []string{
		"/v1/posts/7123456789",
		"/v1/posts/7123456789/comments",
		"/v1/profiles/jane-doe/posts",
		"/v1/companies/acme-corp/posts",
	} {
		rec := httptest.NewRecorder()
		newPostsTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s unavailable status = %d, want 503 (body=%s)", target, rec.Code, rec.Body.String())
		}
	}
}
