package linkedin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func TestProfileDetailsReadsSupportedPartialRoute(t *testing.T) {
	var requestedURL, expression string
	reader := readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{"profile_details":{"slug":"example-person","section":"experience","entries":[{"text":"Sanitized row"}],"partial":true,"completeness":"unknown"}}`), nil
	})
	client := mustNewClient(t, reader)
	got, err := client.ProfileDetails(context.Background(), "example-person", "experience")
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/in/example-person/details/experience/" {
		t.Fatalf("unexpected route: %q", requestedURL)
	}
	if !strings.Contains(expression, "ExperienceDetailsSection") {
		t.Fatalf("details extractor not invoked: %q", expression)
	}
	if !got.Partial || got.Completeness != "unknown" || len(got.Entries) != 1 ||
		got.Entries[0].Text != "Sanitized row" {
		t.Fatalf("unexpected details result: %+v", got)
	}
}

func TestProfileDetailsRejectsInvalidInputBeforeNavigation(t *testing.T) {
	navigated := false
	client := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))
	for _, input := range []struct{ slug, section string }{
		{"invalid/slug", "experience"},
		{"valid-slug", "unknown-section"},
		{"valid-slug", "Experience"},
	} {
		if _, err := client.ProfileDetails(context.Background(), input.slug, input.section); err == nil {
			t.Errorf("expected invalid input error for %+v", input)
		}
	}
	if navigated {
		t.Fatal("invalid input must not navigate")
	}
}

func TestProfileDetailsObservedSectionsAreAllowed(t *testing.T) {
	supported := []string{
		"experience", "education", "skills", "certifications", "recommendations", "projects", "interests",
		"languages", "volunteering", "volunteering-experiences", "publications", "honors", "courses",
		"organizations", "patents", "test-scores", "causes",
	}
	for _, section := range supported {
		if !ValidProfileDetailSection(section) {
			t.Errorf("expected detail section %q to be supported", section)
		}
	}
	for _, unsupported := range []string{"", "Experience", "unknown", "contact-info"} {
		if ValidProfileDetailSection(unsupported) {
			t.Errorf("expected detail section %q to be unsupported", unsupported)
		}
	}
}

func TestProfileDetailsReadsExpandedAndMappedSections(t *testing.T) {
	cases := []struct {
		section     string
		wantPath    string
		wireSection string
	}{
		{section: "languages", wantPath: "/in/example-person/details/languages/", wireSection: "languages"},
		{section: "volunteering", wantPath: "/in/example-person/details/volunteering-experiences/", wireSection: "volunteering-experiences"},
		{section: "volunteering-experiences", wantPath: "/in/example-person/details/volunteering-experiences/", wireSection: "volunteering-experiences"},
		{section: "publications", wantPath: "/in/example-person/details/publications/", wireSection: "publications"},
		{section: "honors", wantPath: "/in/example-person/details/honors/", wireSection: "honors"},
		{section: "courses", wantPath: "/in/example-person/details/courses/", wireSection: "courses"},
		{section: "organizations", wantPath: "/in/example-person/details/organizations/", wireSection: "organizations"},
		{section: "patents", wantPath: "/in/example-person/details/patents/", wireSection: "patents"},
		{section: "test-scores", wantPath: "/in/example-person/details/test-scores/", wireSection: "test-scores"},
		{section: "causes", wantPath: "/in/example-person/details/causes/", wireSection: "causes"},
	}
	for _, tc := range cases {
		t.Run(tc.section, func(t *testing.T) {
			var requestedURL string
			reader := readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
				requestedURL = pageURL
				return json.RawMessage(`{"profile_details":{"slug":"example-person","section":"` + tc.wireSection + `","entries":[{"text":"Sanitized item"}],"partial":true,"completeness":"unknown"}}`), nil
			})
			client := mustNewClient(t, reader)
			got, err := client.ProfileDetails(context.Background(), "example-person", tc.section)
			if err != nil {
				t.Fatal(err)
			}
			if requestedURL != defaultBaseURL+tc.wantPath {
				t.Fatalf("unexpected route: got %q, want %q", requestedURL, defaultBaseURL+tc.wantPath)
			}
			if got.Section != tc.section || len(got.Entries) != 1 || got.Entries[0].Text != "Sanitized item" {
				t.Fatalf("unexpected details result: %+v", got)
			}
		})
	}
}

func TestProfileDetailsReadsObservedInterestsRoute(t *testing.T) {
	var requestedURL string
	reader := readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
		requestedURL = pageURL
		return json.RawMessage(`{"profile_details":{"slug":"example-person","section":"interests","entries":[{"text":"Sanitized interest","links":[{"text":"Sanitized entity","url":"https://www.linkedin.com/in/interest-person/"}]}],"partial":true,"completeness":"unknown"}}`), nil
	})
	client := mustNewClient(t, reader)
	got, err := client.ProfileDetails(context.Background(), "example-person", "interests")
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/in/example-person/details/interests/" {
		t.Fatalf("unexpected interests route: %q", requestedURL)
	}
	if len(got.Entries) != 1 || len(got.Entries[0].Links) != 1 ||
		got.Entries[0].Links[0].URL != defaultBaseURL+"/in/interest-person/" ||
		!got.Partial || got.Completeness != "unknown" {
		t.Fatalf("unexpected interests result: %+v", got)
	}
}

func TestProfileDetailsProjectsUsesVerifiedSubroute(t *testing.T) {
	var requestedURL, expression string
	reader := readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{"profile_details":{"slug":"example-person","section":"projects","entries":[{"text":"Sanitized project"}],"partial":true,"completeness":"unknown"}}`), nil
	})
	client := mustNewClient(t, reader)
	got, err := client.ProfileDetails(context.Background(), "example-person", "projects")
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/in/example-person/details/projects/" ||
		!strings.Contains(expression, "ProjectsDetails") {
		t.Fatalf("unexpected route/script: url=%q expression has ProjectsDetails=%t", requestedURL, strings.Contains(expression, "ProjectsDetails"))
	}
	if len(got.Entries) != 1 || got.Entries[0].Text != "Sanitized project" ||
		!got.Partial || got.Completeness != "unknown" {
		t.Fatalf("unexpected projects details result: %+v", got)
	}
}

func TestProfileDetailsRejectsMissingOrCompleteLookingPayload(t *testing.T) {
	for _, payload := range []string{
		`null`,
		`{"profile_details":{"slug":"example-person","section":"experience","entries":[],"partial":false,"completeness":"complete"}}`,
		`{"profile_details":{"slug":"other-person","section":"experience","entries":[],"partial":true,"completeness":"unknown"}}`,
	} {
		client := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.ProfileDetails(context.Background(), "example-person", "experience"); err == nil {
			t.Errorf("expected contract error for %s", payload)
		}
	}
}

func TestProfileDetailsUsesUnicodeCharacterLimits(t *testing.T) {
	payload := `{"profile_details":{"slug":"example-person","section":"experience","entries":[{"text":"` +
		strings.Repeat("界", 8000) + `"}],"partial":true,"completeness":"unknown"}}`
	client := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(payload), nil
	}))
	got, err := client.ProfileDetails(context.Background(), "example-person", "experience")
	if err != nil || len(got.Entries) != 1 {
		t.Fatalf("valid 8000-code-point text rejected: got=%+v err=%v", got, err)
	}
}
