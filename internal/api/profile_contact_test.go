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

type profileContactTestService struct {
	Service
	called bool
	slug   string
	result linkedin.ProfileContactInfo
	err    error
}

func (s *profileContactTestService) ProfileContactInfo(_ context.Context, slug string) (linkedin.ProfileContactInfo, error) {
	s.called = true
	s.slug = slug
	return s.result, s.err
}

func newProfileContactTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/profiles/{slug}/contact-info", h.handleProfileContactInfo)
	return mux
}

func TestProfileContactInfoHTTPRoute(t *testing.T) {
	svc := &profileContactTestService{
		result: linkedin.ProfileContactInfo{
			Slug:       "jane-doe",
			URL:        "https://www.linkedin.com/in/jane-doe/overlay/contact-info/",
			ProfileURL: "https://www.linkedin.com/in/jane-doe/",
			Email:      "jane@example.com",
			Websites:   []linkedin.ProfileContactLink{{URL: "https://janedoe.dev/", Label: "Personal"}},
			Handles:    []string{"@janedoe"},
		},
	}
	mux := newProfileContactTestMux(svc)

	req := httptest.NewRequest(http.MethodGet, "/v1/profiles/jane-doe/contact-info", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.called || svc.slug != "jane-doe" {
		t.Fatalf("service not called as expected: called=%t slug=%q", svc.called, svc.slug)
	}
	var got linkedin.ProfileContactInfo
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Email != "jane@example.com" || len(got.Websites) != 1 || len(got.Handles) != 1 {
		t.Fatalf("unexpected decoded response: %+v", got)
	}
}

func TestProfileContactInfoHTTPValidationAndErrors(t *testing.T) {
	for _, tc := range []struct {
		method string
		target string
		status int
	}{
		{http.MethodPost, "/v1/profiles/jane-doe/contact-info", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/profiles/bad%2Fslug/contact-info", http.StatusBadRequest},
		{http.MethodGet, "/v1/profiles/-bad/contact-info", http.StatusBadRequest},
		{http.MethodGet, "/v1/profiles/jane-doe/contact-info?unused=1", http.StatusBadRequest},
	} {
		svc := &profileContactTestService{}
		mux := newProfileContactTestMux(svc)
		req := httptest.NewRequest(tc.method, tc.target, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d (body=%s)", tc.method, tc.target, rec.Code, tc.status, rec.Body.String())
		}
		if svc.called {
			t.Errorf("%s %s: invalid request reached service", tc.method, tc.target)
		}
	}

	notFoundSvc := &profileContactTestService{err: linkedin.ErrProfileNotFound}
	rec := httptest.NewRecorder()
	newProfileContactTestMux(notFoundSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles/missing/contact-info", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not found status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}

	var plainSvc stub
	rec = httptest.NewRecorder()
	newProfileContactTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/profiles/jane-doe/contact-info", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
}
