package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type verticalSearchTestService struct {
	Service
	called   string
	postOpts linkedin.PostSearchOptions
	query    string
	page     int
	result   linkedin.VerticalSearchResults
	err      error
}

func (s *verticalSearchTestService) SearchPosts(_ context.Context, opts linkedin.PostSearchOptions) (linkedin.VerticalSearchResults, error) {
	s.called = "posts"
	s.postOpts = opts
	return s.result, s.err
}

func (s *verticalSearchTestService) SearchSchools(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	s.called = "schools"
	s.query, s.page = query, page
	return s.result, s.err
}

func (s *verticalSearchTestService) SearchGroups(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	s.called = "groups"
	s.query, s.page = query, page
	return s.result, s.err
}

func (s *verticalSearchTestService) SearchEvents(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	s.called = "events"
	s.query, s.page = query, page
	return s.result, s.err
}

func (s *verticalSearchTestService) SearchAll(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	s.called = "all"
	s.query, s.page = query, page
	return s.result, s.err
}

func newVerticalSearchTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/search/posts", h.handleSearchPosts)
	mux.HandleFunc("/v1/search/schools", h.handleSearchSchools)
	mux.HandleFunc("/v1/search/groups", h.handleSearchGroups)
	mux.HandleFunc("/v1/search/events", h.handleSearchEvents)
	mux.HandleFunc("/v1/search/all", h.handleSearchAll)
	return mux
}

func TestVerticalSearchHTTPRoutes(t *testing.T) {
	t.Run("posts with filters", func(t *testing.T) {
		svc := &verticalSearchTestService{
			result: linkedin.VerticalSearchResults{
				Vertical: "posts",
				Query:    "golang",
				Page:     2,
				URL:      "https://www.linkedin.com/search/results/content/?keywords=golang&page=2",
				Items: []linkedin.VerticalSearchItem{{
					ID:         "123",
					EntityType: "post",
					AuthorName: "Jane Doe",
					Text:       "Go 1.24 release notes",
					URL:        "https://www.linkedin.com/feed/update/urn:li:activity:123/",
				}},
			},
		}
		mux := newVerticalSearchTestMux(svc)
		req := httptest.NewRequest(http.MethodGet, "/v1/search/posts?q=golang&page=2&sort=date&date_posted=past-week", nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
		}
		if svc.called != "posts" || svc.postOpts.Query != "golang" || svc.postOpts.Page != 2 ||
			svc.postOpts.Sort != "date" || svc.postOpts.DatePosted != "past-week" {
			t.Fatalf("unexpected service call: called=%q opts=%+v", svc.called, svc.postOpts)
		}
		var got linkedin.VerticalSearchResults
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Vertical != "posts" || len(got.Items) != 1 || got.Items[0].ID != "123" {
			t.Fatalf("unexpected decoded response: %+v", got)
		}
	})

	for _, tc := range []struct {
		vertical string
		path     string
	}{
		{"schools", "/v1/search/schools?q=stanford"},
		{"groups", "/v1/search/groups?q=golang&page=3"},
		{"events", "/v1/search/events?q=gophercon"},
		{"all", "/v1/search/all?q=systems&page=2"},
	} {
		t.Run(tc.vertical, func(t *testing.T) {
			svc := &verticalSearchTestService{
				result: linkedin.VerticalSearchResults{
					Vertical: tc.vertical,
					Query:    "test",
					Page:     1,
					Empty:    true,
					Items:    []linkedin.VerticalSearchItem{},
				},
			}
			mux := newVerticalSearchTestMux(svc)
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, req)

			if rec.Code != http.StatusOK {
				t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
			}
			if svc.called != tc.vertical {
				t.Fatalf("called = %q, want %q", svc.called, tc.vertical)
			}
		})
	}
}

func TestVerticalSearchHTTPValidationAndErrors(t *testing.T) {
	tooLong := strings.Repeat("a", linkedin.MaxVerticalSearchQueryRunes+1)
	cases := []struct {
		name   string
		method string
		target string
		status int
		code   string
	}{
		{"post method rejected", http.MethodPost, "/v1/search/posts?q=go", http.StatusMethodNotAllowed, "method_not_allowed"},
		{"missing q", http.MethodGet, "/v1/search/schools", http.StatusBadRequest, "invalid_query"},
		{"empty q", http.MethodGet, "/v1/search/groups?q=", http.StatusBadRequest, "invalid_query"},
		{"untrimmed q", http.MethodGet, "/v1/search/events?q=%20go", http.StatusBadRequest, "invalid_query"},
		{"too long q", http.MethodGet, "/v1/search/all?q=" + tooLong, http.StatusBadRequest, "invalid_query"},
		{"repeated q", http.MethodGet, "/v1/search/posts?q=a&q=b", http.StatusBadRequest, "invalid_query"},
		{"page zero", http.MethodGet, "/v1/search/schools?q=mit&page=0", http.StatusBadRequest, "invalid_query"},
		{"page over max", http.MethodGet, "/v1/search/schools?q=mit&page=101", http.StatusBadRequest, "invalid_query"},
		{"non-numeric page", http.MethodGet, "/v1/search/groups?q=go&page=abc", http.StatusBadRequest, "invalid_query"},
		{"unknown param on posts", http.MethodGet, "/v1/search/posts?q=go&unknown=1", http.StatusBadRequest, "invalid_query"},
		{"sort rejected on schools", http.MethodGet, "/v1/search/schools?q=mit&sort=date", http.StatusBadRequest, "invalid_query"},
		{"date_posted rejected on all", http.MethodGet, "/v1/search/all?q=mit&date_posted=past-24h", http.StatusBadRequest, "invalid_query"},
		{"invalid sort on posts", http.MethodGet, "/v1/search/posts?q=go&sort=top", http.StatusBadRequest, "invalid_query"},
		{"empty sort on posts", http.MethodGet, "/v1/search/posts?q=go&sort=", http.StatusBadRequest, "invalid_query"},
		{"invalid date_posted on posts", http.MethodGet, "/v1/search/posts?q=go&date_posted=past-year", http.StatusBadRequest, "invalid_query"},
		{"empty date_posted on posts", http.MethodGet, "/v1/search/posts?q=go&date_posted=", http.StatusBadRequest, "invalid_query"},
		{"malformed query", http.MethodGet, "/v1/search/posts?q=%ZZ", http.StatusBadRequest, "invalid_query"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &verticalSearchTestService{}
			mux := newVerticalSearchTestMux(svc)
			rec := httptest.NewRecorder()
			mux.ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
			if rec.Code != tc.status {
				t.Fatalf("status = %d, want %d (body=%s)", rec.Code, tc.status, rec.Body.String())
			}
			var errResp errorResponse
			if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
				t.Fatal(err)
			}
			if errResp.Error.Code != tc.code {
				t.Fatalf("error code = %q, want %q", errResp.Error.Code, tc.code)
			}
			if svc.called != "" {
				t.Fatalf("invalid request reached service: %q", svc.called)
			}
		})
	}

	t.Run("service unavailable", func(t *testing.T) {
		var plainSvc stub
		rec := httptest.NewRecorder()
		newVerticalSearchTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/search/posts?q=go", nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("upstream contract error maps to 502", func(t *testing.T) {
		svc := &verticalSearchTestService{err: linkedin.ErrUpstreamContract}
		rec := httptest.NewRecorder()
		newVerticalSearchTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/search/events?q=go", nil))
		if rec.Code != http.StatusBadGateway {
			t.Fatalf("status = %d, want 502 (body=%s)", rec.Code, rec.Body.String())
		}
	})
}
