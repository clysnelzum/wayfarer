package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

type companyPeopleTestScripts struct {
	*scripts.Registry
}

func (p companyPeopleTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	if id == scriptCompanyPeople {
		src, err := fs.ReadFile(scripts.FS, "company_people.js")
		if err != nil {
			return scripts.Invocation{}, err
		}
		return scripts.Invocation{ID: id, Expression: string(src)}, nil
	}
	return p.Registry.Build(id, args...)
}

func mustNewCompanyPeopleClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	client, err := NewClient(reader, WithScripts(companyPeopleTestScripts{Registry: scripts.DefaultRegistry()}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestCompanyPeopleReadsAndMapsFields(t *testing.T) {
	var requestedURL, expression string
	reader := readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"found": true,
			"slug": "acme",
			"url": "https://www.linkedin.com/company/acme/people/?keywords=staff+engineer",
			"query": "staff engineer",
			"associated_members_count": 12345,
			"associated_members_label": "12,345 associated members",
			"insights": [{
				"category": "Where they live",
				"entries": [{"label": "United States", "count": 4000}]
			}],
			"people": [{
				"name": "Ada Lovelace",
				"headline": "Principal Engineer",
				"slug": "ada-lovelace",
				"profile_url": "https://www.linkedin.com/in/ada-lovelace/",
				"location": "London, UK"
			}]
		}`), nil
	})
	client := mustNewCompanyPeopleClient(t, reader)
	got, err := client.CompanyPeople(context.Background(), "acme", "staff engineer")
	if err != nil {
		t.Fatal(err)
	}
	wantURL := defaultBaseURL + "/company/acme/people/?keywords=staff+engineer"
	if requestedURL != wantURL {
		t.Fatalf("requested URL = %q, want %q", requestedURL, wantURL)
	}
	if !strings.Contains(expression, "associated") {
		t.Fatalf("expected company_people.js expression, got %q", expression)
	}
	if got.Slug != "acme" || got.URL != wantURL || got.Query != "staff engineer" ||
		got.AssociatedMembersCount == nil || *got.AssociatedMembersCount != 12345 ||
		got.AssociatedMembersLabel != "12,345 associated members" ||
		len(got.Insights) != 1 || got.Insights[0].Category != "Where they live" ||
		len(got.Insights[0].Entries) != 1 || got.Insights[0].Entries[0].Count != 4000 ||
		len(got.People) != 1 || got.People[0].Slug != "ada-lovelace" || got.People[0].Location != "London, UK" {
		t.Fatalf("unexpected CompanyPeople: %+v", got)
	}
}

func TestCompanyPeopleWithoutQueryAndNotFound(t *testing.T) {
	var requestedURL string
	client := mustNewCompanyPeopleClient(t, readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
		requestedURL = pageURL
		return json.RawMessage(`{"found": false}`), nil
	}))
	_, err := client.CompanyPeople(context.Background(), "missing-co", "")
	if !errors.Is(err, ErrCompanyNotFound) {
		t.Fatalf("err = %v, want ErrCompanyNotFound", err)
	}
	if requestedURL != defaultBaseURL+"/company/missing-co/people/" {
		t.Fatalf("requested URL = %q", requestedURL)
	}
}

func TestCompanyPeopleRejectsInvalidInputsBeforeNavigation(t *testing.T) {
	navigated := false
	client := mustNewCompanyPeopleClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))
	for _, tc := range []struct {
		slug  string
		query string
	}{
		{"bad/slug", ""},
		{"-bad", ""},
		{"acme", "bad\x00query"},
		{"acme", strings.Repeat("a", 241)},
	} {
		if _, err := client.CompanyPeople(context.Background(), tc.slug, tc.query); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("slug=%q query=%q: err = %v, want ErrInvalidInput", tc.slug, tc.query, err)
		}
	}
	if navigated {
		t.Fatal("invalid inputs must not navigate")
	}
}

func TestCompanyPeopleRejectsContractViolations(t *testing.T) {
	cases := []string{
		`null`,
		`{}`,
		`{"found": true, "slug": "other-co", "people": []}`,
		`{"found": true, "slug": "acme"}`,
		`{"found": true, "slug": "acme", "associated_members_count": -1, "people": []}`,
		`{"found": true, "slug": "acme", "insights": [{"category": "", "entries": [{"label": "US", "count": 1}]}], "people": []}`,
		`{"found": true, "slug": "acme", "insights": [{"category": "Where", "entries": [{"label": "US", "count": -5}]}], "people": []}`,
		`{"found": true, "slug": "acme", "people": [{"name": "", "slug": "ada", "profile_url": "https://www.linkedin.com/in/ada/"}]}`,
		`{"found": true, "slug": "acme", "people": [{"name": "Ada", "slug": "ada", "profile_url": "https://www.linkedin.com/in/other/"}]}`,
		`{"found": true, "slug": "acme", "people": [{"name": "Ada", "slug": "ada", "profile_url": "https://www.linkedin.com/in/ada/"},{"name": "Ada 2", "slug": "ada", "profile_url": "https://www.linkedin.com/in/ada/"}]}`,
	}
	for _, payload := range cases {
		client := mustNewCompanyPeopleClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.CompanyPeople(context.Background(), "acme", ""); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("payload %s: err = %v, want ErrUpstreamContract", payload, err)
		}
	}
}

func TestCompanyPeopleRequiresInitializedClient(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.CompanyPeople(context.Background(), "acme", ""); err == nil {
		t.Fatal("expected error on nil client")
	}
	uninit := &Client{}
	if _, err := uninit.CompanyPeople(context.Background(), "acme", ""); err == nil {
		t.Fatal("expected error on uninitialized client")
	}
}
