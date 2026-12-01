package linkedin

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func companyWithResources(resources ...wireCompanyCommitmentResource) wireCompanyResponse {
	return wireCompanyResponse{Company: &wireCompany{
		Slug: "acme",
		Name: "Acme",
		Commitments: []wireCompanyCommitment{{
			Title:     "Sustainability",
			Resources: resources,
		}},
	}}
}

func TestCompanyCommitmentResourcesConvertAndTrim(t *testing.T) {
	raw := companyWithResources(
		wireCompanyCommitmentResource{
			Title:       "  Carbon pledge ",
			URL:         " https://example.org/pledge ",
			Description: "  Public commitment details  ",
		},
		wireCompanyCommitmentResource{
			Title: "HTTP resource",
			URL:   "http://example.org/report",
		},
	)
	got, err := raw.toDomain("acme", defaultBaseURL)
	if err != nil {
		t.Fatalf("toDomain returned error: %v", err)
	}
	resources := got.Commitments[0].Resources
	if len(resources) != 2 {
		t.Fatalf("got %d resources, want 2", len(resources))
	}
	if resources[0] != (CompanyCommitmentResource{
		Title:       "Carbon pledge",
		URL:         "https://example.org/pledge",
		Description: "Public commitment details",
	}) {
		t.Fatalf("unexpected first resource: %+v", resources[0])
	}
	if resources[1].URL != "http://example.org/report" {
		t.Fatalf("HTTP URL not preserved: %+v", resources[1])
	}
}

func TestCompanyCommitmentResourcesUseUnicodeCharacterLimits(t *testing.T) {
	raw := companyWithResources(
		wireCompanyCommitmentResource{
			Title:       strings.Repeat("é", maxCompanyResourceTitle),
			URL:         "https://example.org/accented",
			Description: strings.Repeat("é", 600),
		},
		wireCompanyCommitmentResource{
			Title:       strings.Repeat("😀", maxCompanyResourceTitle),
			URL:         "https://example.org/emoji",
			Description: strings.Repeat("😀", 600),
		},
	)
	got, err := raw.toDomain("acme", defaultBaseURL)
	if err != nil {
		t.Fatalf("valid Unicode text was rejected: %v", err)
	}
	for i, want := range []string{strings.Repeat("é", maxCompanyResourceTitle), strings.Repeat("😀", maxCompanyResourceTitle)} {
		resource := got.Commitments[0].Resources[i]
		if resource.Title != want {
			t.Errorf("resource %d title rune count=%d, want %d", i, utf8.RuneCountInString(resource.Title), maxCompanyResourceTitle)
		}
	}
}

func TestCompanyCommitmentResourcesRejectInvalidEntries(t *testing.T) {
	for name, resource := range map[string]wireCompanyCommitmentResource{
		"empty title":              {Title: "  ", URL: "https://example.org"},
		"title too long":           {Title: strings.Repeat("x", maxCompanyResourceTitle+1), URL: "https://example.org"},
		"Unicode title long":       {Title: strings.Repeat("é", maxCompanyResourceTitle+1), URL: "https://example.org"},
		"URL too long":             {Title: "Resource", URL: "https://example.org/" + strings.Repeat("x", maxCompanyResourceURL)},
		"description long":         {Title: "Resource", URL: "https://example.org", Description: strings.Repeat("x", maxCompanyResourceDescription+1)},
		"Unicode description long": {Title: "Resource", URL: "https://example.org", Description: strings.Repeat("é", maxCompanyResourceDescription+1)},
		"relative URL":             {Title: "Resource", URL: "/relative"},
		"javascript URL":           {Title: "Resource", URL: "javascript:alert(1)"},
		"FTP URL":                  {Title: "Resource", URL: "ftp://example.org/file"},
		"URL credentials":          {Title: "Resource", URL: "https://user:secret@example.org/file"},
		"loopback IP":              {Title: "Resource", URL: "http://127.0.0.1/report"},
		"private IP":               {Title: "Resource", URL: "https://10.0.0.5/report"},
		"localhost":                {Title: "Resource", URL: "https://service.localhost/report"},
		"internal host":            {Title: "Resource", URL: "https://reports.internal/report"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := companyWithResources(resource).toDomain("acme", defaultBaseURL)
			assertContractError(t, err)
		})
	}
}

func TestCompanyCommitmentResourcesEnforceLimit(t *testing.T) {
	resources := make([]wireCompanyCommitmentResource, maxCompanyCommitmentResources+1)
	for i := range resources {
		resources[i] = wireCompanyCommitmentResource{
			Title: "Resource",
			URL:   "https://example.org/" + strings.Repeat("a", i+1),
		}
	}
	_, err := companyWithResources(resources...).toDomain("acme", defaultBaseURL)
	assertContractError(t, err)
}
