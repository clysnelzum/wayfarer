package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type profileDetailsTestService struct {
	Service
	called  bool
	section string
	result  linkedin.ProfileDetails
	err     error
}

func (s *profileDetailsTestService) ProfileDetails(_ context.Context, slug, section string) (linkedin.ProfileDetails, error) {
	s.called = true
	s.section = section
	if slug != "third-party" {
		panic("unexpected profile detail slug")
	}
	if s.result.Section == "" {
		res := s.result
		res.Slug = slug
		res.Section = section
		res.Partial = true
		res.Completeness = "unknown"
		return res, s.err
	}
	return s.result, s.err
}

func TestProfileDetailsHTTPRouteAndPartialResponse(t *testing.T) {
	service := &profileDetailsTestService{result: linkedin.ProfileDetails{
		Slug: "third-party", Section: "experience", Entries: []linkedin.ProfileDetailEntry{{Text: "Sanitized row"}},
		Partial: true, Completeness: "unknown",
	}}
	handler, err := NewHandler("test-token", service)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/profiles/third-party/details/experience", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body: %s", rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body["partial"] != true || body["completeness"] != "unknown" || service.called != true {
		t.Fatalf("unexpected response %v (called=%t)", body, service.called)
	}
}

func TestProfileDetailsHTTPStrictValidation(t *testing.T) {
	for _, tc := range []struct {
		path   string
		query  string
		status int
	}{
		{path: "/v1/profiles/bad%2Fslug/details/experience", status: http.StatusBadRequest},
		{path: "/v1/profiles/third-party/details/unknown", status: http.StatusBadRequest},
		{path: "/v1/profiles/third-party/details/Experience", status: http.StatusBadRequest},
		{path: "/v1/profiles/third-party/details/experience", query: "?unused=1", status: http.StatusBadRequest},
	} {
		service := &profileDetailsTestService{}
		handler, err := NewHandler("test-token", service)
		if err != nil {
			t.Fatal(err)
		}
		req := httptest.NewRequest(http.MethodGet, tc.path+tc.query, nil)
		req.Header.Set("Authorization", "Bearer test-token")
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s%s: status=%d want=%d body=%s", tc.path, tc.query, rec.Code, tc.status, rec.Body)
		}
		if service.called {
			t.Errorf("%s%s: invalid request reached service", tc.path, tc.query)
		}
	}
}

func TestProfileDetailsHTTPUnknownSlugDoesNotLeakUpstreamError(t *testing.T) {
	service := &profileDetailsTestService{err: linkedin.ErrProfileNotFound}
	handler, err := NewHandler("test-token", service)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/profiles/third-party/details/experience", nil)
	req.Header.Set("Authorization", "Bearer test-token")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound || rec.Body.String() == "" {
		t.Fatalf("status=%d body=%s", rec.Code, rec.Body)
	}
}

func TestProfileDetailsHTTPExpandedSections(t *testing.T) {
	sections := []string{
		"languages", "volunteering", "volunteering-experiences", "publications",
		"honors", "courses", "organizations", "patents", "test-scores", "causes",
	}
	for _, section := range sections {
		t.Run(section, func(t *testing.T) {
			service := &profileDetailsTestService{result: linkedin.ProfileDetails{
				Slug: "third-party", Section: section,
				Entries: []linkedin.ProfileDetailEntry{{Text: "Sanitized entry"}},
				Partial: true, Completeness: "unknown",
			}}
			handler, err := NewHandler("test-token", service)
			if err != nil {
				t.Fatal(err)
			}
			req := httptest.NewRequest(http.MethodGet, "/v1/profiles/third-party/details/"+section, nil)
			req.Header.Set("Authorization", "Bearer test-token")
			rec := httptest.NewRecorder()
			handler.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("section %s: status=%d body=%s", section, rec.Code, rec.Body)
			}
			if !service.called || service.section != section {
				t.Fatalf("section %s not passed to service: called=%t got=%q", section, service.called, service.section)
			}
		})
	}
}
