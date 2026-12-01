package linkedin

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

// PeopleSearchResults is one public people-search page.
type PeopleSearchResults struct {
	Query            string               `json:"query"`
	Items            []PersonSearchResult `json:"items"`
	Empty            bool                 `json:"empty"`
	Page             int                  `json:"page"`
	HasNext          bool                 `json:"has_next"`
	CurrentCompanyID string               `json:"current_company_id,omitempty"`
	GeoID            string               `json:"geo_id,omitempty"`
}

// CompanySearchResults is one public company-search page.
type CompanySearchResults struct {
	Query   string                `json:"query"`
	Items   []CompanySearchResult `json:"items"`
	Empty   bool                  `json:"empty"`
	Page    int                   `json:"page"`
	HasNext bool                  `json:"has_next"`
}

// PersonSearchResult contains only public identity fields linked from a result.
type PersonSearchResult struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

// CompanySearchResult contains only public identity fields linked from a result.
type CompanySearchResult struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

// ValidPublicSearchQuery validates query input for public people/company search.
func ValidPublicSearchQuery(query string) bool {
	return utf8.ValidString(query) && len(query) >= 1 && len(query) <= 240 &&
		strings.TrimSpace(query) == query && strings.IndexFunc(query, unicode.IsControl) == -1
}
