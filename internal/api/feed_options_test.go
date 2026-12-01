package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type feedOptionsStub struct {
	stub
	feedSort    string
	sortCalled  bool
	sortResults linkedin.FeedResults
}

func (s *feedOptionsStub) FeedWithOptions(_ context.Context, limit int, sort string) (linkedin.FeedResults, error) {
	s.calls++
	s.sortCalled = true
	s.feedLimit = limit
	s.feedSort = sort
	return s.sortResults, s.err
}

func TestFeedSortQueryAndOptionalInterface(t *testing.T) {
	svc := &feedOptionsStub{
		sortResults: linkedin.FeedResults{
			Items: []linkedin.Post{{
				ID:         "example1",
				ActivityID: "7312345678901234567",
				Text:       "Post",
				Content:    "Post",
			}},
			Sort:       "recent",
			LoadStatus: "limit_reached",
		},
	}
	apiHandler := New("local", svc)

	req := httptest.NewRequest(http.MethodGet, "/v1/feed?limit=5&sort=recent", nil)
	req.Header.Set("Authorization", "Bearer local")
	rec := httptest.NewRecorder()
	apiHandler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.sortCalled || svc.feedLimit != 5 || svc.feedSort != "recent" {
		t.Fatalf("FeedWithOptions not called properly: sortCalled=%t limit=%d sort=%q", svc.sortCalled, svc.feedLimit, svc.feedSort)
	}
	var got linkedin.FeedResults
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Sort != "recent" || len(got.Items) != 1 || got.Items[0].ActivityID != "7312345678901234567" {
		t.Fatalf("unexpected decoded feed response: %+v", got)
	}

	// Default request without sort still calls Service.Feed directly.
	svc.sortCalled = false
	req = httptest.NewRequest(http.MethodGet, "/v1/feed?limit=3", nil)
	req.Header.Set("Authorization", "Bearer local")
	rec = httptest.NewRecorder()
	apiHandler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || svc.sortCalled || svc.feedLimit != 3 {
		t.Fatalf("default Feed path regression: status=%d sortCalled=%t limit=%d", rec.Code, svc.sortCalled, svc.feedLimit)
	}

	// Validation errors.
	for _, path := range []string{
		"/v1/feed?sort=chronological",
		"/v1/feed?sort=",
		"/v1/feed?sort=top&sort=recent",
		"/v1/feed?limit=5&unknown=1",
	} {
		checkSvc := &feedOptionsStub{}
		r := httptest.NewRequest(http.MethodGet, path, nil)
		r.Header.Set("Authorization", "Bearer local")
		w := httptest.NewRecorder()
		New("local", checkSvc).ServeHTTP(w, r)
		if w.Code != http.StatusBadRequest || checkSvc.calls != 0 {
			t.Errorf("%s: status=%d calls=%d, want 400 / 0 calls (%s)", path, w.Code, checkSvc.calls, w.Body.String())
		}
	}

	// Plain Service without feedOptionsReader returns 503 when sort is requested.
	plainSvc := &stub{}
	r := httptest.NewRequest(http.MethodGet, "/v1/feed?sort=top", nil)
	r.Header.Set("Authorization", "Bearer local")
	w := httptest.NewRecorder()
	New("local", plainSvc).ServeHTTP(w, r)
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503 (%s)", w.Code, w.Body.String())
	}
}
