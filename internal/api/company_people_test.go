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

type companyPeopleTestService struct {
	Service
	called bool
	slug   string
	query  string
	result linkedin.CompanyPeopleResults
	err    error
}

func (s *companyPeopleTestService) CompanyPeople(_ context.Context, slug, query string) (linkedin.CompanyPeopleResults, error) {
	s.called = true
	s.slug = slug
	s.query = query
	return s.result, s.err
}

func newCompanyPeopleTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/companies/{slug}/people", h.handleCompanyPeople)
	return mux
}

func TestCompanyPeopleHTTPRoute(t *testing.T) {
	count := int64(12345)
	svc := &companyPeopleTestService{
		result: linkedin.CompanyPeopleResults{
			Slug:                   "acme",
			URL:                    "https://www.linkedin.com/company/acme/people/?keywords=engineer",
			Query:                  "engineer",
			AssociatedMembersCount: &count,
			AssociatedMembersLabel: "12,345 associated members",
			Insights: []linkedin.CompanyPeopleInsight{{
				Category: "Where they live",
				Entries:  []linkedin.CompanyPeopleInsightEntry{{Label: "United States", Count: 4000}},
			}},
			People: []linkedin.CompanyPersonCard{{
				Name:       "Ada Lovelace",
				Headline:   "Principal Engineer",
				Slug:       "ada-lovelace",
				ProfileURL: "https://www.linkedin.com/in/ada-lovelace/",
				Location:   "London, UK",
			}},
		},
	}
	mux := newCompanyPeopleTestMux(svc)

	req := httptest.NewRequest(http.MethodGet, "/v1/companies/acme/people?q=engineer", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.called || svc.slug != "acme" || svc.query != "engineer" {
		t.Fatalf("service not called as expected: called=%t slug=%q query=%q", svc.called, svc.slug, svc.query)
	}
	var got linkedin.CompanyPeopleResults
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.AssociatedMembersCount == nil || *got.AssociatedMembersCount != 12345 || len(got.People) != 1 || got.People[0].Slug != "ada-lovelace" {
		t.Fatalf("unexpected decoded response: %+v", got)
	}
}

func TestCompanyPeopleHTTPValidationAndErrors(t *testing.T) {
	svc := &companyPeopleTestService{
		result: linkedin.CompanyPeopleResults{Slug: "acme", People: []linkedin.CompanyPersonCard{}},
	}
	rec := httptest.NewRecorder()
	newCompanyPeopleTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/companies/acme/people", nil))
	if rec.Code != http.StatusOK || svc.query != "" {
		t.Fatalf("empty query failed: status=%d query=%q body=%s", rec.Code, svc.query, rec.Body.String())
	}

	for _, tc := range []struct {
		method string
		target string
		status int
	}{
		{http.MethodPost, "/v1/companies/acme/people", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/companies/-bad/people", http.StatusBadRequest},
		{http.MethodGet, "/v1/companies/bad%2Fslug/people", http.StatusBadRequest},
		{http.MethodGet, "/v1/companies/acme/people?q=", http.StatusBadRequest},
		{http.MethodGet, "/v1/companies/acme/people?q=a&q=b", http.StatusBadRequest},
		{http.MethodGet, "/v1/companies/acme/people?unknown=1", http.StatusBadRequest},
	} {
		checkSvc := &companyPeopleTestService{}
		req := httptest.NewRequest(tc.method, tc.target, nil)
		res := httptest.NewRecorder()
		newCompanyPeopleTestMux(checkSvc).ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d (body=%s)", tc.method, tc.target, res.Code, tc.status, res.Body.String())
		}
		if checkSvc.called {
			t.Errorf("%s %s: invalid request reached service", tc.method, tc.target)
		}
	}

	notFoundSvc := &companyPeopleTestService{err: linkedin.ErrCompanyNotFound}
	rec = httptest.NewRecorder()
	newCompanyPeopleTestMux(notFoundSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/companies/missing/people", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("not found status = %d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}

	var plainSvc stub
	rec = httptest.NewRecorder()
	newCompanyPeopleTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/companies/acme/people", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
}
