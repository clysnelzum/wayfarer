package linkedin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/url"
	"strconv"
	"strings"
)

const maxPublicSearchResults = 100

type wirePeopleSearch struct {
	Query            string              `json:"query"`
	Items            *[]wireSearchPerson `json:"people"`
	Empty            *bool               `json:"empty"`
	Page             int                 `json:"page"`
	Next             *bool               `json:"has_next"`
	CurrentCompanyID *string             `json:"current_company_id"`
	GeoID            *string             `json:"geo_id"`
}

type wireSearchPerson struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

type wireCompanySearch struct {
	Query string               `json:"query"`
	Items *[]wireSearchCompany `json:"companies"`
	Empty *bool                `json:"empty"`
	Page  int                  `json:"page"`
	Next  *bool                `json:"has_next"`
}

type wireSearchCompany struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
	URL  string `json:"url"`
}

func (w wirePeopleSearch) toDomain(query string, page int, baseURL string) (PeopleSearchResults, error) {
	return w.toDomainWithCurrentCompany(query, page, "", baseURL)
}

func (w wirePeopleSearch) toDomainWithCurrentCompany(query string, page int, companyID, baseURL string) (PeopleSearchResults, error) {
	return w.toDomainWithFilters(query, page, companyID, "", baseURL)
}

func (w wirePeopleSearch) toDomainWithFilters(query string, page int, companyID, geoID, baseURL string) (PeopleSearchResults, error) {
	const op = "people_search"
	if w.Query != query || w.Page != page {
		return PeopleSearchResults{}, contractError(op, "upstream query or page mismatch", nil)
	}
	if companyID != "" && (w.CurrentCompanyID == nil || *w.CurrentCompanyID != companyID) {
		return PeopleSearchResults{}, contractError(op, "upstream current company filter mismatch", nil)
	}
	if companyID == "" && w.CurrentCompanyID != nil && *w.CurrentCompanyID != "" {
		return PeopleSearchResults{}, contractError(op, "unexpected upstream current company filter", nil)
	}
	if geoID != "" && (w.GeoID == nil || *w.GeoID != geoID) {
		return PeopleSearchResults{}, contractError(op, "upstream geography filter mismatch", nil)
	}
	if geoID == "" && w.GeoID != nil && *w.GeoID != "" {
		return PeopleSearchResults{}, contractError(op, "unexpected upstream geography filter", nil)
	}
	if w.Items == nil || w.Empty == nil || w.Next == nil {
		return PeopleSearchResults{}, contractError(op, "missing items or search status", nil)
	}
	if len(*w.Items) > maxPublicSearchResults {
		return PeopleSearchResults{}, contractError(op, "too many people search results", nil)
	}
	if *w.Empty != (len(*w.Items) == 0) {
		return PeopleSearchResults{}, contractError(op, "inconsistent empty people search state", nil)
	}
	if page == MaxSearchPage && *w.Next {
		return PeopleSearchResults{}, contractError(op, "people search cannot continue past maximum page", nil)
	}
	items := make([]PersonSearchResult, len(*w.Items))
	seen := map[string]struct{}{}
	for i, raw := range *w.Items {
		if strings.TrimSpace(raw.Name) == "" || !ValidSlug(raw.Slug) ||
			raw.URL != baseURL+"/in/"+raw.Slug+"/" {
			return PeopleSearchResults{}, contractError(op, "invalid person search result", nil)
		}
		if _, ok := seen[strings.ToLower(raw.Slug)]; ok {
			return PeopleSearchResults{}, contractError(op, "duplicate person search result", nil)
		}
		seen[strings.ToLower(raw.Slug)] = struct{}{}
		items[i] = PersonSearchResult{Name: raw.Name, Slug: raw.Slug, URL: raw.URL}
	}
	return PeopleSearchResults{Query: query, Page: page, Items: items, Empty: *w.Empty, HasNext: *w.Next, CurrentCompanyID: companyID, GeoID: geoID}, nil
}

func (w wireCompanySearch) toDomain(query string, page int, baseURL string) (CompanySearchResults, error) {
	const op = "company_search"
	if w.Query != query || w.Page != page {
		return CompanySearchResults{}, contractError(op, "upstream query or page mismatch", nil)
	}
	if w.Items == nil || w.Empty == nil || w.Next == nil {
		return CompanySearchResults{}, contractError(op, "missing items or search status", nil)
	}
	if len(*w.Items) > maxPublicSearchResults {
		return CompanySearchResults{}, contractError(op, "too many company search results", nil)
	}
	if *w.Empty != (len(*w.Items) == 0) {
		return CompanySearchResults{}, contractError(op, "inconsistent empty company search state", nil)
	}
	if page == MaxSearchPage && *w.Next {
		return CompanySearchResults{}, contractError(op, "company search cannot continue past maximum page", nil)
	}
	items := make([]CompanySearchResult, len(*w.Items))
	seen := map[string]struct{}{}
	for i, raw := range *w.Items {
		if strings.TrimSpace(raw.Name) == "" || !ValidSlug(raw.Slug) ||
			raw.URL != baseURL+"/company/"+raw.Slug+"/" {
			return CompanySearchResults{}, contractError(op, "invalid company search result", nil)
		}
		if _, ok := seen[strings.ToLower(raw.Slug)]; ok {
			return CompanySearchResults{}, contractError(op, "duplicate company search result", nil)
		}
		seen[strings.ToLower(raw.Slug)] = struct{}{}
		items[i] = CompanySearchResult{Name: raw.Name, Slug: raw.Slug, URL: raw.URL}
	}
	return CompanySearchResults{Query: query, Page: page, Items: items, Empty: *w.Empty, HasNext: *w.Next}, nil
}

func publicSearchPath(kind, query string, page int) string {
	return fmt.Sprintf("/search/results/%s/?keywords=%s&page=%d", kind, url.QueryEscape(query), page)
}

func publicPeopleSearchPath(query string, page int, companyID string) string {
	return publicPeopleSearchPathWithFilters(query, page, companyID, "")
}

func publicPeopleSearchPathWithFilters(query string, page int, companyID, geoID string) string {
	if companyID == "" && geoID == "" {
		return publicSearchPath("people", query, page)
	}
	values := url.Values{}
	values.Set("keywords", query)
	values.Set("page", strconv.Itoa(page))
	values.Set("origin", "FACETED_SEARCH")
	if companyID != "" {
		encodedCompany, _ := json.Marshal([]string{companyID})
		values.Set("currentCompany", string(encodedCompany))
	}
	if geoID != "" {
		encodedGeo, _ := json.Marshal([]string{geoID})
		values.Set("geoUrn", string(encodedGeo))
	}
	return "/search/results/people/?" + values.Encode()
}

func readPublicSearchWire[Wire any, Domain any](
	ctx context.Context, c *Client, op, path, expression string,
	convert func(Wire) (Domain, error),
) (Domain, error) {
	var zero Domain
	body, err := c.readRaw(ctx, false, path, expression)
	if err != nil {
		return zero, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		err = contractError(op, "empty or null browser payload", nil)
		c.logContractError(op, err)
		return zero, err
	}
	var wire Wire
	decoder := json.NewDecoder(bytes.NewReader(trimmed))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&wire); err != nil {
		contract := contractError(op, "decode strict browser JSON", err)
		c.logContractError(op, contract)
		return zero, contract
	}
	if err := decoder.Decode(new(any)); err != io.EOF {
		contract := contractError(op, "trailing browser JSON", err)
		c.logContractError(op, contract)
		return zero, contract
	}
	value, err := convert(wire)
	if err != nil {
		c.logContractError(op, err)
		return zero, err
	}
	return value, nil
}
