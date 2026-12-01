package linkedin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const (
	scriptJobTracker scripts.ScriptID = "job_tracker"

	// MaxJobTrackerPage is the maximum supported page index for JobTracker.
	MaxJobTrackerPage  = 20
	maxJobTrackerItems = 100
)

// JobTrackerStage identifies a tracked-job pipeline tab on LinkedIn's job tracker.
type JobTrackerStage string

const (
	JobTrackerStageApplied   JobTrackerStage = "applied"
	JobTrackerStageSaved     JobTrackerStage = "saved"
	JobTrackerStageInterview JobTrackerStage = "interview"
	JobTrackerStageArchived  JobTrackerStage = "archived"
)

// ValidJobTrackerStage reports whether stage is a supported job tracker stage.
func ValidJobTrackerStage(stage string) bool {
	switch JobTrackerStage(stage) {
	case JobTrackerStageApplied, JobTrackerStageSaved, JobTrackerStageInterview, JobTrackerStageArchived:
		return true
	default:
		return false
	}
}

// JobTrackerResults holds tracked jobs extracted from LinkedIn's job tracker workspace.
type JobTrackerResults struct {
	Stage JobTrackerStage  `json:"stage"`
	Page  int              `json:"page"`
	URL   string           `json:"url"`
	Empty bool             `json:"empty"`
	Items []JobTrackerItem `json:"items"`
}

// JobTrackerItem represents one tracked job card in LinkedIn's job tracker.
type JobTrackerItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Company     string `json:"company,omitempty"`
	Location    string `json:"location,omitempty"`
	StatusLabel string `json:"status_label,omitempty"`
	URL         string `json:"url"`
}

type wireJobTrackerResults struct {
	Stage string                `json:"stage"`
	URL   string                `json:"url"`
	Empty *bool                 `json:"empty"`
	Items *[]wireJobTrackerItem `json:"items"`
}

type wireJobTrackerItem struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Company     string `json:"company"`
	Location    string `json:"location"`
	StatusLabel string `json:"status_label"`
	URL         string `json:"url"`
}

// JobTracker reads tracked job cards from LinkedIn's /jobs-tracker/ workspace.
// An empty stage defaults to "saved", and a page of 0 defaults to 1.
func (c *Client) JobTracker(ctx context.Context, stage string, page int) (JobTrackerResults, error) {
	if stage == "" {
		stage = string(JobTrackerStageSaved)
	}
	if !ValidJobTrackerStage(stage) {
		return JobTrackerResults{}, fmt.Errorf("%w: invalid job tracker stage", ErrInvalidInput)
	}
	if page == 0 {
		page = 1
	}
	if page < 1 || page > MaxJobTrackerPage {
		return JobTrackerResults{}, fmt.Errorf("%w: job tracker page must be between 1 and %d", ErrInvalidInput, MaxJobTrackerPage)
	}
	if err := c.ensureReady(); err != nil {
		return JobTrackerResults{}, err
	}
	inv, err := c.scripts.Build(scriptJobTracker)
	if err != nil {
		return JobTrackerResults{}, err
	}
	path := "/jobs-tracker/?stage=" + stage
	if page > 1 {
		path += "&page=" + strconv.Itoa(page)
	}
	return readWireDomain(ctx, c, true, "job_tracker", path, inv.Expression, func(wire wireJobTrackerResults) (JobTrackerResults, error) {
		return wire.toDomain(JobTrackerStage(stage), page, c.baseURL+path)
	})
}

func (w wireJobTrackerResults) toDomain(stage JobTrackerStage, page int, expectedURL string) (JobTrackerResults, error) {
	const op = "job_tracker"
	if w.Stage != string(stage) {
		return JobTrackerResults{}, contractError(op, "upstream job tracker stage mismatch", nil)
	}
	if w.Empty == nil || w.Items == nil {
		return JobTrackerResults{}, contractError(op, "missing empty flag or items array", nil)
	}
	if len(*w.Items) > maxJobTrackerItems {
		return JobTrackerResults{}, contractError(op, "items exceeds max bounds", nil)
	}
	if *w.Empty != (len(*w.Items) == 0) {
		return JobTrackerResults{}, contractError(op, "inconsistent empty job tracker state", nil)
	}

	resolvedURL := expectedURL
	if strings.TrimSpace(w.URL) != "" {
		resolvedURL = optionalHTTPURL(w.URL)
		if resolvedURL == "" {
			return JobTrackerResults{}, contractError(op, "invalid job tracker url", nil)
		}
	}

	items := make([]JobTrackerItem, len(*w.Items))
	seen := make(map[string]struct{}, len(*w.Items))
	for i, raw := range *w.Items {
		if !ValidJobID(raw.ID) {
			return JobTrackerResults{}, contractError(op, "invalid tracked job id", nil)
		}
		if _, dup := seen[raw.ID]; dup {
			return JobTrackerResults{}, contractError(op, "duplicate tracked job id", nil)
		}
		seen[raw.ID] = struct{}{}

		title := strings.TrimSpace(raw.Title)
		if title == "" || utf8.RuneCountInString(title) > 500 {
			return JobTrackerResults{}, contractError(op, "invalid tracked job title", nil)
		}
		company, err := validateContactField(op, "company", raw.Company, 300)
		if err != nil {
			return JobTrackerResults{}, err
		}
		location, err := validateContactField(op, "location", raw.Location, 300)
		if err != nil {
			return JobTrackerResults{}, err
		}
		statusLabel, err := validateContactField(op, "status_label", raw.StatusLabel, 300)
		if err != nil {
			return JobTrackerResults{}, err
		}
		u, ok := parseHTTPURL(strings.TrimSpace(raw.URL))
		if !ok || !strings.HasPrefix(u.Path, "/jobs/view/"+raw.ID) {
			return JobTrackerResults{}, contractError(op, "invalid tracked job url", nil)
		}

		items[i] = JobTrackerItem{
			ID:          raw.ID,
			Title:       title,
			Company:     company,
			Location:    location,
			StatusLabel: statusLabel,
			URL:         strings.TrimSpace(raw.URL),
		}
	}

	return JobTrackerResults{
		Stage: stage,
		Page:  page,
		URL:   resolvedURL,
		Empty: *w.Empty,
		Items: items,
	}, nil
}
