package api

import (
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

func TestSanitizePublicJob(t *testing.T) {
	saved, alert := true, true
	job := linkedin.Job{
		ID: "42", Saved: &saved, SimilarJobAlertEnabled: &alert,
		ViewerApplication: &linkedin.JobViewerApplication{Status: "submitted"},
		RelatedJobs:       []linkedin.JobSummary{{ID: "17", Saved: true, Viewed: true, NetworkLabel: "1st degree"}},
	}

	got := sanitizePublicJob(job)
	if got.Saved != nil || got.ViewerApplication != nil || got.SimilarJobAlertEnabled != nil {
		t.Fatalf("private job fields retained: %+v", got)
	}
	if got.RelatedJobs[0].Saved || got.RelatedJobs[0].Viewed || got.RelatedJobs[0].NetworkLabel != "" {
		t.Fatalf("private related-job fields retained: %+v", got.RelatedJobs[0])
	}
	if job.Saved != &saved || job.SimilarJobAlertEnabled != &alert ||
		job.ViewerApplication == nil || job.RelatedJobs[0].Saved != true ||
		job.RelatedJobs[0].Viewed != true || job.RelatedJobs[0].NetworkLabel == "" {
		t.Fatal("sanitization mutated the input job")
	}
}

func TestSanitizePublicJobResults(t *testing.T) {
	alert := true
	results := linkedin.JobResults{
		Items:  []linkedin.JobSummary{{ID: "42", Saved: true, Viewed: true, NetworkLabel: "coworker"}},
		Search: &linkedin.JobSearchInfo{MatchMode: "results", AlertEnabled: &alert},
	}

	got := sanitizePublicJobResults(results)
	if got.Items[0].Saved || got.Items[0].Viewed || got.Items[0].NetworkLabel != "" {
		t.Fatalf("private item fields retained: %+v", got.Items[0])
	}
	if got.Search.AlertEnabled != nil || got.Search.MatchMode != "results" {
		t.Fatalf("search metadata not sanitized/preserved: %+v", got.Search)
	}
	if !results.Items[0].Saved || !results.Items[0].Viewed ||
		results.Items[0].NetworkLabel != "coworker" || results.Search.AlertEnabled != &alert {
		t.Fatal("sanitization mutated the input results")
	}
}

func TestSanitizePublicJobsPreservesEmptyArrays(t *testing.T) {
	results := sanitizePublicJobResults(linkedin.JobResults{Items: []linkedin.JobSummary{}})
	if results.Items == nil {
		t.Fatal("empty results must remain an array, not null")
	}
	job := sanitizePublicJob(linkedin.Job{RelatedJobs: []linkedin.JobSummary{}})
	if job.RelatedJobs == nil {
		t.Fatal("empty related jobs must remain non-nil")
	}
}
