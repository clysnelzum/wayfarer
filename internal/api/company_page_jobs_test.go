package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type companyJobsTestService struct{ Service }

func (companyJobsTestService) CompanyPageJobs(_ context.Context, slug string, page int) (linkedin.CompanyPageJobs, error) {
	return linkedin.CompanyPageJobs{
		Source: "company_page", Partial: true, CompanyScopeGuaranteed: false, Page: page,
		Items: []linkedin.CompanyPageJob{{Title: "Public role"}},
	}, nil
}

func TestCompanyPageJobsHTTP(t *testing.T) {
	h, err := NewHandler("test-token", companyJobsTestService{})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		path   string
		status int
	}{
		{"/v1/companies/acme/jobs?page=2", http.StatusOK},
		{"/v1/companies/acme/jobs?page=0", http.StatusBadRequest},
		{"/v1/companies/acme/jobs?page=10", http.StatusBadRequest},
		{"/v1/companies/acme/jobs?page=1&page=2", http.StatusBadRequest},
		{"/v1/companies/acme/jobs?unknown=1", http.StatusBadRequest},
		{"/v1/companies/-a/jobs", http.StatusBadRequest},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Authorization", "Bearer test-token")
		res := httptest.NewRecorder()
		h.ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Errorf("%s status=%d, want %d (%s)", tc.path, res.Code, tc.status, res.Body.String())
		}
		if tc.status == http.StatusOK {
			for _, want := range []string{`"source":"company_page"`, `"partial":true`, `"company_scope_guaranteed":false`, `"title":"Public role"`} {
				if !strings.Contains(res.Body.String(), want) {
					t.Errorf("response missing %s: %s", want, res.Body.String())
				}
			}
		}
	}
}
