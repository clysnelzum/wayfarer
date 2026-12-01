package linkedin

import (
	"context"
	"fmt"
)

// PeopleSearch reads one public people search result page.
func (c *Client) PeopleSearch(ctx context.Context, query string, page int) (PeopleSearchResults, error) {
	return c.peopleSearch(ctx, query, page, "")
}

// PeopleSearchByCurrentCompany reads one public people search result page
// filtered by LinkedIn's currentCompany facet.
func (c *Client) PeopleSearchByCurrentCompany(ctx context.Context, query string, page int, companyID string) (PeopleSearchResults, error) {
	if !ValidCompanyID(companyID) {
		return PeopleSearchResults{}, fmt.Errorf("%w: invalid current company ID", ErrInvalidInput)
	}
	return c.peopleSearch(ctx, query, page, companyID)
}

// PeopleSearchWithFilters reads one public result page with verified native facets.
func (c *Client) PeopleSearchWithFilters(ctx context.Context, query string, page int, companyID, geoID string) (PeopleSearchResults, error) {
	if (companyID != "" && !ValidCompanyID(companyID)) || (geoID != "" && !ValidGeoID(geoID)) {
		return PeopleSearchResults{}, fmt.Errorf("%w: invalid people search filter ID", ErrInvalidInput)
	}
	return c.peopleSearchWithFilters(ctx, query, page, companyID, geoID)
}

func (c *Client) peopleSearch(ctx context.Context, query string, page int, companyID string) (PeopleSearchResults, error) {
	return c.peopleSearchWithFilters(ctx, query, page, companyID, "")
}

func (c *Client) peopleSearchWithFilters(ctx context.Context, query string, page int, companyID, geoID string) (PeopleSearchResults, error) {
	if !ValidPublicSearchQuery(query) || page < 1 || page > MaxSearchPage {
		return PeopleSearchResults{}, fmt.Errorf("%w: invalid people search query or page", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return PeopleSearchResults{}, err
	}
	inv, err := c.scripts.PeopleSearch(query, page)
	if err != nil {
		return PeopleSearchResults{}, err
	}
	path := publicPeopleSearchPathWithFilters(query, page, companyID, geoID)
	return readPublicSearchWire(ctx, c, "people_search", path, inv.Expression, func(wire wirePeopleSearch) (PeopleSearchResults, error) {
		return wire.toDomainWithFilters(query, page, companyID, geoID, c.baseURL)
	})
}

// CompanySearch reads one public company search result page.
func (c *Client) CompanySearch(ctx context.Context, query string, page int) (CompanySearchResults, error) {
	if !ValidPublicSearchQuery(query) || page < 1 || page > MaxSearchPage {
		return CompanySearchResults{}, fmt.Errorf("%w: invalid company search query or page", ErrInvalidInput)
	}
	if err := c.ensureReady(); err != nil {
		return CompanySearchResults{}, err
	}
	inv, err := c.scripts.CompanySearch(query, page)
	if err != nil {
		return CompanySearchResults{}, err
	}
	path := publicSearchPath("companies", query, page)
	return readPublicSearchWire(ctx, c, "company_search", path, inv.Expression, func(wire wireCompanySearch) (CompanySearchResults, error) {
		return wire.toDomain(query, page, c.baseURL)
	})
}
