package api

import "github.com/clysnelzum/wayfarer/internal/linkedin"

// sanitizePublicJob removes viewer-specific fields from a job response.
// It copies pointer-backed and slice-backed fields before changing them so the
// adapter's shared results are never modified.
func sanitizePublicJob(job linkedin.Job) linkedin.Job {
	job.Saved = nil
	job.ViewerApplication = nil
	job.SimilarJobAlertEnabled = nil

	if job.RelatedJobs != nil {
		job.RelatedJobs = append(make([]linkedin.JobSummary, 0, len(job.RelatedJobs)), job.RelatedJobs...)
		for i := range job.RelatedJobs {
			sanitizePublicJobSummary(&job.RelatedJobs[i])
		}
	}
	return job
}

// sanitizePublicJobResults removes viewer-specific fields from job cards and
// search metadata while preserving public job publication content.
func sanitizePublicJobResults(results linkedin.JobResults) linkedin.JobResults {
	if results.Items != nil {
		results.Items = append(make([]linkedin.JobSummary, 0, len(results.Items)), results.Items...)
		for i := range results.Items {
			sanitizePublicJobSummary(&results.Items[i])
		}
	}
	if results.Search != nil {
		search := *results.Search
		search.AlertEnabled = nil
		results.Search = &search
	}
	return results
}

func sanitizePublicJobSummary(summary *linkedin.JobSummary) {
	summary.Saved = false
	summary.Viewed = false
	summary.NetworkLabel = ""
}
