package linkedin

import (
	"context"
	"fmt"
	"net/url"
	"strings"
	"unicode/utf8"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

const (
	scriptCompanyPeople scripts.ScriptID = "company_people"

	maxCompanyPeopleInsights       = 20
	maxCompanyPeopleInsightEntries = 50
	maxCompanyPeopleCards          = 200
)

// CompanyPeopleResults holds member counts, demographic insights, and visible
// employee cards extracted from a LinkedIn company's People tab.
type CompanyPeopleResults struct {
	Slug                   string                 `json:"slug"`
	URL                    string                 `json:"url"`
	Query                  string                 `json:"query,omitempty"`
	AssociatedMembersCount *int64                 `json:"associated_members_count,omitempty"`
	AssociatedMembersLabel string                 `json:"associated_members_label,omitempty"`
	Insights               []CompanyPeopleInsight `json:"insights,omitempty"`
	People                 []CompanyPersonCard    `json:"people"`
}

// CompanyPersonCard represents a visible employee profile card on a company's People tab.
type CompanyPersonCard struct {
	Name       string `json:"name"`
	Headline   string `json:"headline,omitempty"`
	Slug       string `json:"slug"`
	ProfileURL string `json:"profile_url"`
	Location   string `json:"location,omitempty"`
}

// CompanyPeopleInsight represents one breakdown category (e.g. Where they live)
// with its observed count entries on a company's People tab.
type CompanyPeopleInsight struct {
	Category string                      `json:"category"`
	Entries  []CompanyPeopleInsightEntry `json:"entries,omitempty"`
}

// CompanyPeopleInsightEntry represents a single bar entry inside an insight category.
type CompanyPeopleInsightEntry struct {
	Label string `json:"label"`
	Count int64  `json:"count"`
}

type wireCompanyPeopleResults struct {
	Found                  *bool                      `json:"found"`
	NotFound               bool                       `json:"not_found"`
	Slug                   string                     `json:"slug"`
	URL                    string                     `json:"url"`
	Query                  string                     `json:"query"`
	AssociatedMembersCount *int64                     `json:"associated_members_count"`
	AssociatedMembersLabel string                     `json:"associated_members_label"`
	Insights               []wireCompanyPeopleInsight `json:"insights"`
	People                 *[]wireCompanyPersonCard   `json:"people"`
}

type wireCompanyPersonCard struct {
	Name       string `json:"name"`
	Headline   string `json:"headline"`
	Slug       string `json:"slug"`
	ProfileURL string `json:"profile_url"`
	Location   string `json:"location"`
}

type wireCompanyPeopleInsight struct {
	Category string                          `json:"category"`
	Entries  []wireCompanyPeopleInsightEntry `json:"entries"`
}

type wireCompanyPeopleInsightEntry struct {
	Label string `json:"label"`
	Count *int64 `json:"count"`
}

// CompanyPeople reads associated member insights and visible employee cards
// from a company's /company/{slug}/people/ page, optionally filtered by query.
func (c *Client) CompanyPeople(ctx context.Context, slug, query string) (CompanyPeopleResults, error) {
	if !ValidSlug(slug) {
		return CompanyPeopleResults{}, fmt.Errorf("%w: invalid company slug", ErrInvalidInput)
	}
	trimmedQuery := strings.TrimSpace(query)
	if trimmedQuery != "" && !ValidPublicSearchQuery(trimmedQuery) {
		return CompanyPeopleResults{}, fmt.Errorf("%w: invalid company people query", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return CompanyPeopleResults{}, err
	}
	inv, err := c.scripts.Build(scriptCompanyPeople)
	if err != nil {
		return CompanyPeopleResults{}, err
	}
	path := "/company/" + slug + "/people/"
	if trimmedQuery != "" {
		path += "?keywords=" + url.QueryEscape(trimmedQuery)
	}
	return readWireDomain(ctx, c, true, "company_people", path, inv.Expression, func(wire wireCompanyPeopleResults) (CompanyPeopleResults, error) {
		return wire.toDomain(slug, trimmedQuery, c.baseURL+path)
	})
}

func (w wireCompanyPeopleResults) toDomain(slug, query, expectedURL string) (CompanyPeopleResults, error) {
	const op = "company_people"
	if w.NotFound || (w.Found != nil && !*w.Found) {
		return CompanyPeopleResults{}, ErrCompanyNotFound
	}
	if w.Found == nil || !*w.Found {
		return CompanyPeopleResults{}, contractError(op, "missing found marker", nil)
	}
	if w.Slug != "" && !strings.EqualFold(w.Slug, slug) {
		return CompanyPeopleResults{}, contractError(op, "mismatched company slug", nil)
	}
	if w.People == nil {
		return CompanyPeopleResults{}, contractError(op, "missing people array", nil)
	}
	if len(*w.People) > maxCompanyPeopleCards {
		return CompanyPeopleResults{}, contractError(op, "people exceeds max items", nil)
	}
	if w.AssociatedMembersCount != nil && *w.AssociatedMembersCount < 0 {
		return CompanyPeopleResults{}, contractError(op, "negative associated_members_count", nil)
	}
	membersLabel, err := validateContactField(op, "associated_members_label", w.AssociatedMembersLabel, 200)
	if err != nil {
		return CompanyPeopleResults{}, err
	}

	resolvedURL := expectedURL
	if strings.TrimSpace(w.URL) != "" {
		resolvedURL = optionalHTTPURL(w.URL)
		if resolvedURL == "" {
			return CompanyPeopleResults{}, contractError(op, "invalid company people url", nil)
		}
	}

	if len(w.Insights) > maxCompanyPeopleInsights {
		return CompanyPeopleResults{}, contractError(op, "insights exceeds max categories", nil)
	}
	var insights []CompanyPeopleInsight
	if len(w.Insights) > 0 {
		insights = make([]CompanyPeopleInsight, len(w.Insights))
		for i, raw := range w.Insights {
			cat := strings.TrimSpace(raw.Category)
			if cat == "" || utf8.RuneCountInString(cat) > 200 || len(raw.Entries) > maxCompanyPeopleInsightEntries {
				return CompanyPeopleResults{}, contractError(op, "invalid insight category", nil)
			}
			var entries []CompanyPeopleInsightEntry
			if len(raw.Entries) > 0 {
				entries = make([]CompanyPeopleInsightEntry, len(raw.Entries))
				for j, e := range raw.Entries {
					label := strings.TrimSpace(e.Label)
					if label == "" || utf8.RuneCountInString(label) > 200 || e.Count == nil || *e.Count < 0 {
						return CompanyPeopleResults{}, contractError(op, "invalid insight entry", nil)
					}
					entries[j] = CompanyPeopleInsightEntry{Label: label, Count: *e.Count}
				}
			}
			insights[i] = CompanyPeopleInsight{Category: cat, Entries: entries}
		}
	}

	people := make([]CompanyPersonCard, len(*w.People))
	seenSlugs := make(map[string]struct{}, len(*w.People))
	for i, raw := range *w.People {
		name := strings.TrimSpace(raw.Name)
		if name == "" || utf8.RuneCountInString(name) > 300 {
			return CompanyPeopleResults{}, contractError(op, "invalid person name", nil)
		}
		if !ValidSlug(raw.Slug) {
			return CompanyPeopleResults{}, contractError(op, "invalid person slug", nil)
		}
		lowerSlug := strings.ToLower(raw.Slug)
		if _, dup := seenSlugs[lowerSlug]; dup {
			return CompanyPeopleResults{}, contractError(op, "duplicate person slug", nil)
		}
		seenSlugs[lowerSlug] = struct{}{}

		u, ok := parseHTTPURL(strings.TrimSpace(raw.ProfileURL))
		if !ok || !strings.HasPrefix(strings.ToLower(u.Path), "/in/"+lowerSlug) {
			return CompanyPeopleResults{}, contractError(op, "invalid person profile_url", nil)
		}
		headline, err := validateContactField(op, "headline", raw.Headline, 500)
		if err != nil {
			return CompanyPeopleResults{}, err
		}
		location, err := validateContactField(op, "location", raw.Location, 300)
		if err != nil {
			return CompanyPeopleResults{}, err
		}
		people[i] = CompanyPersonCard{
			Name:       name,
			Headline:   headline,
			Slug:       raw.Slug,
			ProfileURL: strings.TrimSpace(raw.ProfileURL),
			Location:   location,
		}
	}

	return CompanyPeopleResults{
		Slug:                   slug,
		URL:                    resolvedURL,
		Query:                  query,
		AssociatedMembersCount: w.AssociatedMembersCount,
		AssociatedMembersLabel: membersLabel,
		Insights:               insights,
		People:                 people,
	}, nil
}
