package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type publicJobsHTTPStub struct {
	stub
	results linkedin.JobResults
	job     linkedin.Job
}

func (s *publicJobsHTTPStub) Jobs(context.Context, linkedin.JobQuery) (linkedin.JobResults, error) {
	return s.results, nil
}

func (s *publicJobsHTTPStub) Job(context.Context, string) (linkedin.Job, error) {
	return s.job, nil
}

func TestPublicJobsHTTPPrivacy(t *testing.T) {
	saved, alert := true, true
	results := linkedin.JobResults{
		Items: []linkedin.JobSummary{
			{ID: "42", Title: "Engineer", Company: "Example", Location: "Remote", URL: "https://example.test/42", Saved: true, Viewed: true, NetworkLabel: "1st degree"},
			{ID: "43", Title: "Designer", Company: "Example", Location: "Remote", URL: "https://example.test/43", Saved: false, Viewed: false, NetworkLabel: "coworker"},
		},
		Search: &linkedin.JobSearchInfo{MatchMode: "results", AlertEnabled: &alert},
	}
	job := linkedin.Job{
		ID: "42", Title: "Engineer", Company: "Example", URL: "https://example.test/42", Description: "Public description",
		Saved: &saved, ViewerApplication: &linkedin.JobViewerApplication{Status: "submitted"},
		SimilarJobAlertEnabled: &alert,
		RelatedJobs: []linkedin.JobSummary{
			{ID: "43", Title: "Designer", Company: "Example", Location: "Remote", URL: "https://example.test/43", Saved: true, Viewed: true, NetworkLabel: "1st degree"},
			{ID: "44", Title: "Analyst", Company: "Example", Location: "Remote", URL: "https://example.test/44", Saved: false, Viewed: false, NetworkLabel: "coworker"},
		},
	}
	originalResults, _ := json.Marshal(results)
	originalJob, _ := json.Marshal(job)
	s := &publicJobsHTTPStub{results: results, job: job}
	h := New("local", s)

	for _, path := range []string{"/v1/jobs?q=Engineer", "/v1/jobs/42"} {
		t.Run(path, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Authorization", "Bearer local")
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				t.Fatalf("status %d: %s", rec.Code, rec.Body)
			}
			body := rec.Body.String()
			for _, private := range []string{`"saved":true`, `"saved":false`, `"viewed":true`, `"viewed":false`, `"network_label"`, `"alert_enabled"`, `"viewer_application"`, `"similar_job_alert_enabled"`} {
				if strings.Contains(body, private) {
					t.Errorf("response exposes private field %s: %s", private, body)
				}
			}
			var decoded map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &decoded); err != nil {
				t.Fatal(err)
			}
			if path == "/v1/jobs?q=Engineer" {
				if !strings.Contains(body, `"title":"Engineer"`) || !strings.Contains(body, `"match_mode":"results"`) ||
					!strings.Contains(body, `"id":"43"`) {
					t.Fatalf("public search fields missing: %s", body)
				}
			} else if !strings.Contains(body, `"description":"Public description"`) ||
				!strings.Contains(body, `"related_jobs"`) || !strings.Contains(body, `"title":"Analyst"`) {
				t.Fatalf("public detail fields missing: %s", body)
			}
		})
	}
	afterResults, _ := json.Marshal(s.results)
	afterJob, _ := json.Marshal(s.job)
	if !reflect.DeepEqual(afterResults, originalResults) || !reflect.DeepEqual(afterJob, originalJob) {
		t.Fatal("HTTP sanitization mutated the original service results")
	}
}

func TestPublicJobsHTTPPreservesEmptyArrays(t *testing.T) {
	s := &publicJobsHTTPStub{
		results: linkedin.JobResults{Items: []linkedin.JobSummary{}},
		job:     linkedin.Job{ID: "42", RelatedJobs: []linkedin.JobSummary{}},
	}
	h := New("local", s)
	for _, tc := range []struct{ path, key string }{
		{"/v1/jobs?q=Engineer", `"items":[]`},
	} {
		req := httptest.NewRequest(http.MethodGet, tc.path, nil)
		req.Header.Set("Authorization", "Bearer local")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tc.key) {
			t.Errorf("%s: got %d %s, wanted %s", tc.path, rec.Code, rec.Body, tc.key)
		}
	}
	req := httptest.NewRequest(http.MethodGet, "/v1/jobs/42", nil)
	req.Header.Set("Authorization", "Bearer local")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"related_jobs"`) {
		t.Errorf("empty optional related_jobs should be omitted: %d %s", rec.Code, rec.Body)
	}
}

func TestPublicJobHTTPOmitsFalseViewerFlags(t *testing.T) {
	value := false
	s := &publicJobsHTTPStub{job: linkedin.Job{ID: "42", Saved: &value, SimilarJobAlertEnabled: &value}}
	req := httptest.NewRequest(http.MethodGet, "/v1/jobs/42", nil)
	req.Header.Set("Authorization", "Bearer local")
	rec := httptest.NewRecorder()
	New("local", s).ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"saved"`) ||
		strings.Contains(rec.Body.String(), `"similar_job_alert_enabled"`) {
		t.Fatalf("private false flags exposed: %d %s", rec.Code, rec.Body)
	}
}
