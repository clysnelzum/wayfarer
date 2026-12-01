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

type jobTrackerTestService struct {
	Service
	called bool
	stage  string
	page   int
	result linkedin.JobTrackerResults
	err    error
}

func (s *jobTrackerTestService) JobTracker(_ context.Context, stage string, page int) (linkedin.JobTrackerResults, error) {
	s.called = true
	s.stage = stage
	s.page = page
	return s.result, s.err
}

func newJobTrackerTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/jobs/tracker", h.handleJobTracker)
	return mux
}

func TestJobTrackerHTTPRoute(t *testing.T) {
	svc := &jobTrackerTestService{
		result: linkedin.JobTrackerResults{
			Stage: linkedin.JobTrackerStageApplied,
			Page:  2,
			URL:   "https://www.linkedin.com/jobs-tracker/?stage=applied&page=2",
			Empty: false,
			Items: []linkedin.JobTrackerItem{{
				ID:          "4123456789",
				Title:       "Staff Go Engineer",
				Company:     "Acme Corp",
				Location:    "Remote",
				StatusLabel: "Applied 3d ago",
				URL:         "https://www.linkedin.com/jobs/view/4123456789/",
			}},
		},
	}
	mux := newJobTrackerTestMux(svc)

	req := httptest.NewRequest(http.MethodGet, "/v1/jobs/tracker?stage=applied&page=2", nil)
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	if !svc.called || svc.stage != "applied" || svc.page != 2 {
		t.Fatalf("service not called as expected: called=%t stage=%q page=%d", svc.called, svc.stage, svc.page)
	}
	var got linkedin.JobTrackerResults
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Stage != linkedin.JobTrackerStageApplied || got.Page != 2 || len(got.Items) != 1 || got.Items[0].ID != "4123456789" {
		t.Fatalf("unexpected decoded response: %+v", got)
	}
}

func TestJobTrackerHTTPDefaultsAndValidation(t *testing.T) {
	svc := &jobTrackerTestService{
		result: linkedin.JobTrackerResults{Stage: linkedin.JobTrackerStageSaved, Page: 1, Empty: true, Items: []linkedin.JobTrackerItem{}},
	}
	rec := httptest.NewRecorder()
	newJobTrackerTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/jobs/tracker", nil))
	if rec.Code != http.StatusOK || svc.stage != "saved" || svc.page != 1 {
		t.Fatalf("defaults failed: status=%d stage=%q page=%d body=%s", rec.Code, svc.stage, svc.page, rec.Body.String())
	}

	for _, tc := range []struct {
		method string
		target string
		status int
	}{
		{http.MethodPost, "/v1/jobs/tracker", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/jobs/tracker?stage=bogus", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?stage=", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?stage=saved&stage=applied", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?page=0", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?page=21", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?page=1&page=2", http.StatusBadRequest},
		{http.MethodGet, "/v1/jobs/tracker?unknown=1", http.StatusBadRequest},
	} {
		checkSvc := &jobTrackerTestService{}
		req := httptest.NewRequest(tc.method, tc.target, nil)
		res := httptest.NewRecorder()
		newJobTrackerTestMux(checkSvc).ServeHTTP(res, req)
		if res.Code != tc.status {
			t.Errorf("%s %s: status = %d, want %d (body=%s)", tc.method, tc.target, res.Code, tc.status, res.Body.String())
		}
		if checkSvc.called {
			t.Errorf("%s %s: invalid request reached service", tc.method, tc.target)
		}
	}

	var plainSvc stub
	rec = httptest.NewRecorder()
	newJobTrackerTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/jobs/tracker", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("unavailable status = %d, want 503 (body=%s)", rec.Code, rec.Body.String())
	}
}
