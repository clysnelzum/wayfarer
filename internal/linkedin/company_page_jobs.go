package linkedin

import (
	"context"
	"strings"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const MaxCompanyJobsPage = 9

type CompanyPageJobs struct {
	Source                 string           `json:"source"`
	Partial                bool             `json:"partial"`
	CompanyScopeGuaranteed bool             `json:"company_scope_guaranteed"`
	Page                   int              `json:"page"`
	CardsWithoutID         int              `json:"cards_without_id,omitempty"`
	Items                  []CompanyPageJob `json:"items"`
}

type CompanyPageJob struct {
	ID       string `json:"id,omitempty"`
	URL      string `json:"url,omitempty"`
	Title    string `json:"title"`
	Company  string `json:"company,omitempty"`
	Location string `json:"location,omitempty"`
}

type wireCompanyPageJobs struct {
	Source                 string               `json:"source"`
	Partial                bool                 `json:"partial"`
	CompanyScopeGuaranteed *bool                `json:"company_scope_guaranteed"`
	Page                   int                  `json:"page"`
	CardsWithoutID         int                  `json:"cards_without_id"`
	Items                  []wireCompanyPageJob `json:"items"`
}

type wireCompanyPageJob struct {
	ID       string `json:"id"`
	URL      string `json:"url"`
	Title    string `json:"title"`
	Company  string `json:"company"`
	Location string `json:"location"`
}

func (c *Client) CompanyPageJobs(ctx context.Context, slug string, page int) (CompanyPageJobs, error) {
	if !ValidSlug(slug) || page < 1 || page > MaxCompanyJobsPage {
		return CompanyPageJobs{}, ErrInvalidInput
	}
	if err := c.ensureReady(); err != nil {
		return CompanyPageJobs{}, err
	}
	inv, err := c.scripts.Build(scripts.ScriptCompanyPageJobs, slug, page)
	if err != nil {
		return CompanyPageJobs{}, err
	}
	path := "/company/" + strings.ToLower(slug) + "/jobs/"
	return readWireDomain(ctx, c, true, "company_page_jobs", path, inv.Expression, func(w wireCompanyPageJobs) (CompanyPageJobs, error) {
		if w.Source != "company_page" || !w.Partial || w.CompanyScopeGuaranteed == nil || *w.CompanyScopeGuaranteed || w.Page != page ||
			w.CardsWithoutID < 0 || w.CardsWithoutID > 50 || len(w.Items) == 0 || len(w.Items) > 50 {
			return CompanyPageJobs{}, contractError("company_page_jobs", "invalid source, completeness, page, or item bounds", nil)
		}
		out := CompanyPageJobs{Source: w.Source, Partial: true, CompanyScopeGuaranteed: false, Page: w.Page, CardsWithoutID: w.CardsWithoutID, Items: make([]CompanyPageJob, len(w.Items))}
		for i, item := range w.Items {
			title := strings.TrimSpace(item.Title)
			if title == "" || utf8.RuneCountInString(title) > 500 {
				return CompanyPageJobs{}, contractError("company_page_jobs", "invalid item title", nil)
			}
			if item.ID == "" && item.URL != "" || item.ID != "" && (!ValidJobID(item.ID) || item.URL != "https://www.linkedin.com/jobs/view/"+item.ID+"/") {
				return CompanyPageJobs{}, contractError("company_page_jobs", "job ID and URL are not an exact pair", nil)
			}
			for _, text := range []string{item.Company, item.Location} {
				if utf8.RuneCountInString(text) > 300 {
					return CompanyPageJobs{}, contractError("company_page_jobs", "item text exceeds limit", nil)
				}
			}
			out.Items[i] = CompanyPageJob{ID: item.ID, URL: item.URL, Title: title, Company: strings.TrimSpace(item.Company), Location: strings.TrimSpace(item.Location)}
		}
		if out.CardsWithoutID != countCompanyJobsWithoutID(out.Items) {
			return CompanyPageJobs{}, contractError("company_page_jobs", "cards_without_id does not match item evidence", nil)
		}
		return out, nil
	})
}

func countCompanyJobsWithoutID(items []CompanyPageJob) int {
	n := 0
	for _, item := range items {
		if item.ID == "" {
			n++
		}
	}
	return n
}
