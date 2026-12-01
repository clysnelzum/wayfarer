package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

func TestPublicSearchClientValidatesRequestAndWire(t *testing.T) {
	for _, kind := range []string{"people", "companies"} {
		t.Run(kind, func(t *testing.T) {
			provider := &fakeScriptProvider{}
			var calls int
			c := mustNewClient(t, readerFunc(func(_ context.Context, raw, expression string) (json.RawMessage, error) {
				calls++
				u, err := url.Parse(raw)
				if err != nil {
					t.Fatal(err)
				}
				if u.Path != "/search/results/"+kind+"/" || u.Query().Get("keywords") != "fixture query" || u.Query().Get("page") != "2" || expression == "" {
					t.Fatalf("unexpected upstream request %q", raw)
				}
				if kind == "people" {
					return json.RawMessage(`{"query":"fixture query","page":2,"empty":false,"has_next":true,"people":[{"name":"Fixture Person","slug":"fixture-person","url":"https://www.linkedin.com/in/fixture-person/"}]}`), nil
				}
				return json.RawMessage(`{"query":"fixture query","page":2,"empty":false,"has_next":true,"companies":[{"name":"Fixture Org","slug":"fixture-org","url":"https://www.linkedin.com/company/fixture-org/"}]}`), nil
			}), WithScripts(provider))
			if kind == "people" {
				result, err := c.PeopleSearch(context.Background(), "fixture query", 2)
				if err != nil || result.Page != 2 || result.Query != "fixture query" || len(result.Items) != 1 || !result.HasNext {
					t.Fatalf("unexpected result %+v: %v", result, err)
				}
				if !reflectScriptCall(provider.calls, scripts.ScriptPeopleSearch, "fixture query", 2) {
					t.Fatalf("script call: %+v", provider.calls)
				}
			} else {
				result, err := c.CompanySearch(context.Background(), "fixture query", 2)
				if err != nil || result.Page != 2 || result.Query != "fixture query" || len(result.Items) != 1 || !result.HasNext {
					t.Fatalf("unexpected result %+v: %v", result, err)
				}
				if !reflectScriptCall(provider.calls, scripts.ScriptCompanySearch, "fixture query", 2) {
					t.Fatalf("script call: %+v", provider.calls)
				}
			}
			if calls != 1 {
				t.Fatalf("reader called %d times", calls)
			}
		})
	}
}

func reflectScriptCall(calls []scriptCall, id scripts.ScriptID, query string, page int) bool {
	return len(calls) == 1 && calls[0].id == id && len(calls[0].args) == 2 &&
		calls[0].args[0] == query && calls[0].args[1] == page
}

func TestPublicSearchRejectsMalformedOrUnprovenEmptyPayloads(t *testing.T) {
	payloads := []string{
		`{"query":"fixture","page":1,"empty":false,"has_next":false,"people":[]}`,
		`{"query":"other","page":1,"empty":true,"has_next":false,"people":[]}`,
		`{"query":"fixture","page":2,"empty":true,"has_next":false,"people":[]}`,
		`{"query":"fixture","page":1,"empty":true,"has_next":false,"people":[{"name":"X","slug":"x","url":"https://www.linkedin.com/in/x/"}]}`,
		`{"query":"fixture","page":1,"empty":true,"has_next":false,"people":[],"viewer_data":"must not pass"}`,
	}
	for _, payload := range payloads {
		c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		_, err := c.PeopleSearch(context.Background(), "fixture", 1)
		if !errors.Is(err, ErrUpstreamContract) {
			t.Fatalf("payload %s: want contract error, got %v", payload, err)
		}
	}
	for _, slug := range []string{strings.Repeat("a", 101)} {
		raw, _ := json.Marshal(map[string]any{"query": "fixture", "page": 1, "empty": false, "has_next": false,
			"people": []any{map[string]string{"name": "Fixture", "slug": slug, "url": "https://www.linkedin.com/in/" + slug + "/"}}})
		c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) { return raw, nil }))
		if _, err := c.PeopleSearch(context.Background(), "fixture", 1); !errors.Is(err, ErrUpstreamContract) {
			t.Fatalf("overlong slug accepted: %v", err)
		}
	}
}

func TestPublicSearchInputValidation(t *testing.T) {
	c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		t.Fatal("invalid input must not navigate")
		return nil, nil
	}))
	for _, page := range []int{0, MaxSearchPage + 1} {
		if _, err := c.PeopleSearch(context.Background(), "valid", page); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("page %d: got %v", page, err)
		}
	}
	if _, err := c.CompanySearch(context.Background(), "bad\nquery", 1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("control character accepted: %v", err)
	}
	for _, id := range []string{"", "0", "company", "01", strings.Repeat("1", 21)} {
		if _, err := c.PeopleSearchByCurrentCompany(context.Background(), "valid", 1, id); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("company ID %q accepted: %v", id, err)
		}
	}
}

func TestPeopleSearchCurrentCompanyPathAndFinalURLEvidence(t *testing.T) {
	const companyID = "12345"
	for _, tc := range []struct {
		name, finalID string
		wantErr       bool
	}{
		{name: "matching filter", finalID: companyID},
		{name: "upstream dropped filter", finalID: "", wantErr: true},
		{name: "upstream changed filter", finalID: "67890", wantErr: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			provider := &fakeScriptProvider{}
			c := mustNewClient(t, readerFunc(func(_ context.Context, raw, expression string) (json.RawMessage, error) {
				u, err := url.Parse(raw)
				if err != nil {
					t.Fatal(err)
				}
				values := u.Query()
				wantCurrent, _ := json.Marshal([]string{companyID})
				if u.Path != "/search/results/people/" || values.Get("keywords") != "fixture query" ||
					values.Get("page") != "2" || values.Get("origin") != "FACETED_SEARCH" ||
					values.Get("currentCompany") != string(wantCurrent) || expression == "" {
					t.Fatalf("unexpected upstream request %q", raw)
				}
				payload, _ := json.Marshal(map[string]any{
					"query": "fixture query", "page": 2, "empty": true, "has_next": false,
					"people": []any{}, "current_company_id": tc.finalID,
				})
				return payload, nil
			}), WithScripts(provider))
			result, err := c.PeopleSearchByCurrentCompany(context.Background(), "fixture query", 2, companyID)
			if tc.wantErr {
				if !errors.Is(err, ErrUpstreamContract) {
					t.Fatalf("expected upstream contract error, got %+v, %v", result, err)
				}
			} else if err != nil || result.CurrentCompanyID != companyID || result.Page != 2 {
				t.Fatalf("unexpected filtered result %+v: %v", result, err)
			}
			if !reflectScriptCall(provider.calls, scripts.ScriptPeopleSearch, "fixture query", 2) {
				t.Fatalf("script call: %+v", provider.calls)
			}
		})
	}
}

func TestPeopleSearchGeoAndCombinedFilterPathAndEvidence(t *testing.T) {
	const companyID, geoID = "12345", "90009870"
	provider := &fakeScriptProvider{}
	c := mustNewClient(t, readerFunc(func(_ context.Context, raw, expression string) (json.RawMessage, error) {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		values := u.Query()
		wantCompany, _ := json.Marshal([]string{companyID})
		wantGeo, _ := json.Marshal([]string{geoID})
		if values.Get("currentCompany") != string(wantCompany) || values.Get("geoUrn") != string(wantGeo) ||
			values.Get("page") != "2" || expression == "" {
			t.Fatalf("unexpected combined filter URL: %q", raw)
		}
		return json.RawMessage(`{"query":"fixture query","page":2,"empty":true,"has_next":false,"people":[],"current_company_id":"12345","geo_id":"90009870"}`), nil
	}), WithScripts(provider))
	result, err := c.PeopleSearchWithFilters(context.Background(), "fixture query", 2, companyID, geoID)
	if err != nil || result.CurrentCompanyID != companyID || result.GeoID != geoID || result.Page != 2 {
		t.Fatalf("unexpected filtered result %+v: %v", result, err)
	}
}

func TestSearchWireSlugAndFinalPageBounds(t *testing.T) {
	slug100 := "a" + strings.Repeat("b", 99)
	people := []wireSearchPerson{{Name: "Fixture", Slug: slug100, URL: "https://www.linkedin.com/in/" + slug100 + "/"}}
	companies := []wireSearchCompany{{Name: "Fixture", Slug: slug100, URL: "https://www.linkedin.com/company/" + slug100 + "/"}}
	empty := false
	next := false
	if _, err := (wirePeopleSearch{Query: "q", Items: &people, Empty: &empty, Page: 1, Next: &next}).toDomain("q", 1, "https://www.linkedin.com"); err != nil {
		t.Fatalf("100-character profile slug rejected: %v", err)
	}
	if _, err := (wireCompanySearch{Query: "q", Items: &companies, Empty: &empty, Page: 1, Next: &next}).toDomain("q", 1, "https://www.linkedin.com"); err != nil {
		t.Fatalf("100-character company slug rejected: %v", err)
	}
	next = true
	if _, err := (wirePeopleSearch{Query: "q", Items: &people, Empty: &empty, Page: MaxSearchPage, Next: &next}).toDomain("q", MaxSearchPage, "https://www.linkedin.com"); !errors.Is(err, ErrUpstreamContract) {
		t.Fatalf("people page %d advertised next: %v", MaxSearchPage, err)
	}
	if _, err := (wireCompanySearch{Query: "q", Items: &companies, Empty: &empty, Page: MaxSearchPage, Next: &next}).toDomain("q", MaxSearchPage, "https://www.linkedin.com"); !errors.Is(err, ErrUpstreamContract) {
		t.Fatalf("company page %d advertised next: %v", MaxSearchPage, err)
	}
}
