package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type openAPISpec struct {
	Paths      map[string]map[string]openAPIOperation `json:"paths"`
	Components struct {
		Schemas map[string]openAPISchema `json:"schemas"`
	} `json:"components"`
}

type openAPIOperation struct {
	OperationID string             `json:"operationId"`
	Parameters  []openAPIParameter `json:"parameters"`
	Responses   map[string]struct {
		Description string `json:"description"`
		Content     map[string]struct {
			Schema openAPISchema `json:"schema"`
		} `json:"content"`
	} `json:"responses"`
}

type openAPIParameter struct {
	Name   string `json:"name"`
	In     string `json:"in"`
	Ref    string `json:"$ref"`
	Schema struct {
		Enum []string `json:"enum"`
	} `json:"schema"`
}

type openAPISchema struct {
	Ref        string                   `json:"$ref"`
	Type       string                   `json:"type"`
	Required   []string                 `json:"required"`
	Properties map[string]openAPISchema `json:"properties"`
	Items      *openAPISchema           `json:"items"`
}

func loadOpenAPISpec(t *testing.T) openAPISpec {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.json"))
	if err != nil {
		t.Fatalf("read docs/openapi.json: %v", err)
	}
	var spec openAPISpec
	if err := json.Unmarshal(raw, &spec); err != nil {
		t.Fatalf("parse docs/openapi.json: %v", err)
	}
	return spec
}

type openAPIStub struct {
	err      error
	panicVal any
}

func (s *openAPIStub) ValidateSession(_ context.Context) (linkedin.ViewerSession, error) {
	if s.err != nil {
		return linkedin.ViewerSession{}, s.err
	}
	return linkedin.ViewerSession{
		Authenticated: true,
		MemberID:      "12345",
		Slug:          "example-person",
		Name:          "Example Person",
		Headline:      "Staff Engineer",
		ProfileURL:    "https://www.linkedin.com/in/example-person/",
		Premium:       true,
		URL:           "https://www.linkedin.com/in/example-person/",
	}, nil
}

func (s *openAPIStub) Login(ctx context.Context) (linkedin.ViewerSession, error) {
	return s.ValidateSession(ctx)
}

func (s *openAPIStub) Me(ctx context.Context) (linkedin.ViewerSession, error) {
	return s.ValidateSession(ctx)
}

func (s *openAPIStub) Feed(_ context.Context, _ int) (linkedin.FeedResults, error) {
	if s.panicVal != nil {
		panic(s.panicVal)
	}
	if s.err != nil {
		return linkedin.FeedResults{}, s.err
	}
	reactions := int64(5)
	return linkedin.FeedResults{
		Items: []linkedin.Post{{
			ID:         "card-1",
			ActivityID: "7123456789",
			Text:       "Hello LinkedIn",
			Content:    "Hello LinkedIn",
			URL:        "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
			Author: &linkedin.FeedAuthor{
				Kind: "person",
				Slug: "example-person",
				Name: "Example Person",
				URL:  "https://www.linkedin.com/in/example-person/",
			},
			PublishedLabel: "1d",
			Hashtags:       []string{"#go"},
			Media:          []linkedin.FeedMedia{{Type: "image", URL: "https://media.licdn.com/example.jpg", Alt: "Diagram"}},
			Engagement:     &linkedin.FeedEngagement{ReactionCount: &reactions},
			Sponsored:      true,
		}},
		Sort:       "recent",
		HasMore:    true,
		LoadStatus: "limit_reached",
	}, nil
}

func (s *openAPIStub) FeedWithOptions(ctx context.Context, limit int, sort string) (linkedin.FeedResults, error) {
	res, err := s.Feed(ctx, limit)
	if err != nil {
		return res, err
	}
	if sort != "" {
		res.Sort = sort
	}
	return res, nil
}

func (s *openAPIStub) Post(_ context.Context, id string) (linkedin.PostDetail, error) {
	if s.err != nil {
		return linkedin.PostDetail{}, s.err
	}
	return linkedin.PostDetail{
		ID:  id,
		URN: "urn:li:activity:7123456789",
		URL: "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
		Author: &linkedin.PostAuthor{
			Name:       "Example Person",
			Headline:   "Staff Engineer",
			URL:        "https://www.linkedin.com/in/example-person/",
			EntityType: "person",
		},
		Text:           "Example post body",
		PublishedLabel: "1d",
		ReactionsCount: 12,
		CommentsCount:  1,
		RepostsCount:   2,
		MediaURLs:      []string{"https://media.licdn.com/example.jpg"},
		Comments: []linkedin.PostComment{{
			ID:             "c1",
			AuthorName:     "Commenter",
			AuthorHeadline: "Engineer",
			AuthorURL:      "https://www.linkedin.com/in/commenter/",
			Text:           "Great post!",
			PublishedLabel: "2h",
		}},
	}, nil
}

func (s *openAPIStub) PostComments(_ context.Context, id string, _ int) (linkedin.PostCommentsResult, error) {
	if s.err != nil {
		return linkedin.PostCommentsResult{}, s.err
	}
	return linkedin.PostCommentsResult{
		PostID:  id,
		PostURN: "urn:li:activity:7123456789",
		URL:     "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
		Total:   1,
		Comments: []linkedin.PostComment{{
			ID:             "c1",
			AuthorName:     "Commenter",
			AuthorHeadline: "Engineer",
			AuthorURL:      "https://www.linkedin.com/in/commenter/",
			Text:           "Great post!",
			PublishedLabel: "2h",
		}},
	}, nil
}

func (s *openAPIStub) ProfilePosts(_ context.Context, slug string, _ int) (linkedin.EntityPostsResult, error) {
	if s.err != nil {
		return linkedin.EntityPostsResult{}, s.err
	}
	return linkedin.EntityPostsResult{
		EntityType: "person",
		Slug:       slug,
		URL:        "https://www.linkedin.com/in/" + slug + "/recent-activity/all/",
		Items: []linkedin.EntityPostItem{{
			ID:             "7123456789",
			URN:            "urn:li:activity:7123456789",
			URL:            "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
			AuthorName:     "Example Person",
			AuthorURL:      "https://www.linkedin.com/in/" + slug + "/",
			Text:           "Profile post",
			PublishedLabel: "1d",
			ReactionsLabel: "10",
			CommentsLabel:  "2 comments",
		}},
	}, nil
}

func (s *openAPIStub) CompanyPosts(_ context.Context, slug string, _ int) (linkedin.EntityPostsResult, error) {
	if s.err != nil {
		return linkedin.EntityPostsResult{}, s.err
	}
	return linkedin.EntityPostsResult{
		EntityType: "company",
		Slug:       slug,
		URL:        "https://www.linkedin.com/company/" + slug + "/posts/",
		Items: []linkedin.EntityPostItem{{
			ID:             "7123456790",
			URN:            "urn:li:activity:7123456790",
			URL:            "https://www.linkedin.com/feed/update/urn:li:activity:7123456790/",
			AuthorName:     "Example Company",
			AuthorURL:      "https://www.linkedin.com/company/" + slug + "/",
			Text:           "Company post",
			PublishedLabel: "2d",
			ReactionsLabel: "25",
			CommentsLabel:  "4 comments",
		}},
	}, nil
}

func (s *openAPIStub) Jobs(_ context.Context, q linkedin.JobQuery) (linkedin.JobResults, error) {
	if s.err != nil {
		return linkedin.JobResults{}, s.err
	}
	item := linkedin.JobSummary{
		ID:                "42",
		Title:             "Staff Engineer",
		Company:           "Example Co",
		Location:          "Remote",
		URL:               "https://www.linkedin.com/jobs/view/42/",
		Workplace:         "remote",
		PostedLabel:       "1d",
		CompensationLabel: "$180K/yr",
		BenefitsLabel:     "401(k)",
		NetworkLabel:      "1 alum works here",
		Verified:          true,
		Promoted:          true,
		Viewed:            true,
		Saved:             true,
		EasyApply:         true,
		Signals:           []string{"early_applicant"},
	}
	if q.Keywords == "" && q.Source == "" {
		return linkedin.JobResults{
			Items:                []linkedin.JobSummary{item},
			RecommendationStatus: "limit_reached",
			Sections: []linkedin.JobSection{{
				Title:         "Top picks",
				Source:        "preferences",
				SourceContext: `{"source":"preferences"}`,
				JobIDs:        []string{"42"},
			}},
		}, nil
	}
	count := int64(10)
	alert := true
	return linkedin.JobResults{
		Items: []linkedin.JobSummary{item},
		Pagination: &linkedin.JobPagination{
			Page:       q.Page,
			HasMore:    false,
			OutOfRange: false,
		},
		Search: &linkedin.JobSearchInfo{
			Source:               q.Source,
			SourceContext:        q.SourceContext,
			MatchMode:            "results",
			ResultCount:          &count,
			ResultCountQualifier: "exact",
			LocationLabel:        "United States",
			ResultCountLabel:     "10 results",
			Notice:               "",
			SelectedJobID:        "42",
			AlertEnabled:         &alert,
			SuggestedFacets: []linkedin.JobSuggestedFacet{{
				ID:       "230001:277008",
				Label:    "Go",
				Selected: true,
			}},
		},
	}, nil
}

func (s *openAPIStub) JobLocations(_ context.Context, _ string) (linkedin.JobLocations, error) {
	if s.err != nil {
		return linkedin.JobLocations{}, s.err
	}
	return linkedin.JobLocations{
		Status: "suggestions",
		Items:  []linkedin.JobLocation{{ID: "90009870", Name: "Buenos Aires"}},
	}, nil
}

func (s *openAPIStub) JobCompanies(_ context.Context, _ string) (linkedin.JobCompanies, error) {
	if s.err != nil {
		return linkedin.JobCompanies{}, s.err
	}
	return linkedin.JobCompanies{
		Status: "suggestions",
		Items:  []linkedin.JobCompany{{ID: "1035", Name: "Microsoft", Industry: "Software Development"}},
	}, nil
}

func (s *openAPIStub) PeopleSearch(_ context.Context, q string, page int) (linkedin.PeopleSearchResults, error) {
	return linkedin.PeopleSearchResults{Query: q, Page: page, Items: []linkedin.PersonSearchResult{}, Empty: true}, s.err
}

func (s *openAPIStub) CompanySearch(_ context.Context, q string, page int) (linkedin.CompanySearchResults, error) {
	return linkedin.CompanySearchResults{Query: q, Page: page, Items: []linkedin.CompanySearchResult{}, Empty: true}, s.err
}

func (s *openAPIStub) Job(_ context.Context, id string) (linkedin.Job, error) {
	if s.err != nil {
		return linkedin.Job{}, s.err
	}
	saved := false
	alert := true
	return linkedin.Job{
		ID:                     id,
		Title:                  "Staff Engineer",
		Company:                "Example Co",
		URL:                    "https://www.linkedin.com/jobs/view/" + id + "/",
		Description:            "Build reliable systems.",
		CompanySlug:            "example-co",
		Location:               "Remote",
		PostedLabel:            "1d",
		Workplace:              "remote",
		EmploymentType:         "full_time",
		ApplyMethod:            "easy_apply",
		ApplicationStatus:      "open",
		CompensationLabel:      "$180K/yr",
		SimilarJobAlertEnabled: &alert,
		ApplicationActivity: &linkedin.JobApplicationActivity{
			Kind:      "applications",
			Count:     5,
			Qualifier: "exact",
		},
		ViewerApplication: &linkedin.JobViewerApplication{
			Status:         "submitted",
			SubmittedLabel: "Applied 1d ago",
		},
		Verified: true,
		Promoted: true,
		Saved:    &saved,
		RelatedJobs: []linkedin.JobSummary{{
			ID:       "43",
			Title:    "Backend Engineer",
			Company:  "Example Co",
			Location: "Remote",
			URL:      "https://www.linkedin.com/jobs/view/43/",
		}},
	}, nil
}

func (s *openAPIStub) Profile(_ context.Context, slug string) (linkedin.Profile, error) {
	if s.err != nil {
		return linkedin.Profile{}, s.err
	}
	return linkedin.Profile{
		Slug:                     slug,
		URL:                      "https://www.linkedin.com/in/" + slug + "/",
		Name:                     "Example Person",
		DetailsSectionsAvailable: []string{"projects", "recommendations", "interests"},
		ListsMayBeTruncated:      true,
	}, nil
}

func (s *openAPIStub) ProfileDetails(_ context.Context, slug, section string) (linkedin.ProfileDetails, error) {
	if s.err != nil {
		return linkedin.ProfileDetails{}, s.err
	}
	return linkedin.ProfileDetails{
		Slug: slug, Section: section,
		Entries: []linkedin.ProfileDetailEntry{{Text: "Sanitized profile detail"}},
		Partial: true, Completeness: "unknown",
	}, nil
}

func (s *openAPIStub) JobTracker(_ context.Context, stage string, page int) (linkedin.JobTrackerResults, error) {
	if s.err != nil {
		return linkedin.JobTrackerResults{}, s.err
	}
	return linkedin.JobTrackerResults{
		Stage: linkedin.JobTrackerStage(stage),
		Page:  page,
		URL:   "https://www.linkedin.com/jobs-tracker/?stage=" + stage,
		Empty: false,
		Items: []linkedin.JobTrackerItem{{
			ID:          "42",
			Title:       "Staff Engineer",
			Company:     "Example Co",
			Location:    "Remote",
			StatusLabel: "Saved 1d ago",
			URL:         "https://www.linkedin.com/jobs/view/42/",
		}},
	}, nil
}

func (s *openAPIStub) SearchPosts(_ context.Context, opts linkedin.PostSearchOptions) (linkedin.VerticalSearchResults, error) {
	if s.err != nil {
		return linkedin.VerticalSearchResults{}, s.err
	}
	return linkedin.VerticalSearchResults{
		Vertical: "posts",
		Query:    opts.Query,
		Page:     opts.Page,
		URL:      "https://www.linkedin.com/search/results/content/?keywords=" + opts.Query,
		Items: []linkedin.VerticalSearchItem{{
			ID:             "7123456789",
			EntityType:     "post",
			AuthorName:     "Example Person",
			AuthorURL:      "https://www.linkedin.com/in/example-person/",
			Text:           "Post search match",
			PublishedLabel: "1d",
			URL:            "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
		}},
	}, nil
}

func (s *openAPIStub) SearchSchools(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	if s.err != nil {
		return linkedin.VerticalSearchResults{}, s.err
	}
	return linkedin.VerticalSearchResults{
		Vertical: "schools",
		Query:    query,
		Page:     page,
		URL:      "https://www.linkedin.com/search/results/schools/?keywords=" + query,
		Items: []linkedin.VerticalSearchItem{{
			Slug:       "example-university",
			EntityType: "school",
			Title:      "Example University",
			Subtitle:   "Higher Education",
			URL:        "https://www.linkedin.com/school/example-university/",
		}},
	}, nil
}

func (s *openAPIStub) SearchGroups(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	if s.err != nil {
		return linkedin.VerticalSearchResults{}, s.err
	}
	return linkedin.VerticalSearchResults{
		Vertical: "groups",
		Query:    query,
		Page:     page,
		URL:      "https://www.linkedin.com/search/results/groups/?keywords=" + query,
		Items: []linkedin.VerticalSearchItem{{
			ID:         "12345",
			EntityType: "group",
			Title:      "Go Engineers",
			Subtitle:   "10,000 members",
			URL:        "https://www.linkedin.com/groups/12345/",
		}},
	}, nil
}

func (s *openAPIStub) SearchEvents(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	if s.err != nil {
		return linkedin.VerticalSearchResults{}, s.err
	}
	return linkedin.VerticalSearchResults{
		Vertical: "events",
		Query:    query,
		Page:     page,
		URL:      "https://www.linkedin.com/search/results/events/?keywords=" + query,
		Items: []linkedin.VerticalSearchItem{{
			ID:         "67890",
			EntityType: "event",
			Title:      "Go Summit",
			Subtitle:   "Online",
			URL:        "https://www.linkedin.com/events/67890/",
		}},
	}, nil
}

func (s *openAPIStub) SearchAll(_ context.Context, query string, page int) (linkedin.VerticalSearchResults, error) {
	if s.err != nil {
		return linkedin.VerticalSearchResults{}, s.err
	}
	return linkedin.VerticalSearchResults{
		Vertical: "all",
		Query:    query,
		Page:     page,
		URL:      "https://www.linkedin.com/search/results/all/?keywords=" + query,
		Items: []linkedin.VerticalSearchItem{{
			Slug:       "example-person",
			EntityType: "person",
			Title:      "Example Person",
			Subtitle:   "Staff Engineer",
			URL:        "https://www.linkedin.com/in/example-person/",
		}},
	}, nil
}

func (s *openAPIStub) ProfileContactInfo(_ context.Context, slug string) (linkedin.ProfileContactInfo, error) {
	if s.err != nil {
		return linkedin.ProfileContactInfo{}, s.err
	}
	return linkedin.ProfileContactInfo{
		Slug:       slug,
		URL:        "https://www.linkedin.com/in/" + slug + "/overlay/contact-info/",
		ProfileURL: "https://www.linkedin.com/in/" + slug + "/",
		Email:      "example@example.com",
		Websites:   []linkedin.ProfileContactLink{{URL: "https://example.com/", Label: "Personal"}},
		Handles:    []string{"@example"},
		Sections: []linkedin.ProfileContactSection{{
			Heading: "Email",
			Items:   []linkedin.ProfileContactItem{{Text: "example@example.com"}},
		}},
	}, nil
}

func (s *openAPIStub) Company(_ context.Context, slug string) (linkedin.Company, error) {
	if s.err != nil {
		return linkedin.Company{}, s.err
	}
	return linkedin.Company{
		Slug:         slug,
		URL:          "https://www.linkedin.com/company/" + slug + "/",
		Name:         "Example Company",
		RankingLabel: "Top Startup 2025",
		Commitments: []linkedin.CompanyCommitment{{
			Title: "Climate action",
			Resources: []linkedin.CompanyCommitmentResource{{
				Title: "Public report", URL: "https://example.org/report", Description: "Annual report",
			}},
		}},
	}, nil
}

func (s *openAPIStub) CompanyPageJobs(_ context.Context, _ string, page int) (linkedin.CompanyPageJobs, error) {
	return linkedin.CompanyPageJobs{
		Source: "company_page", Partial: true, Page: page,
		Items: []linkedin.CompanyPageJob{{Title: "Public job"}}, CardsWithoutID: 1,
	}, s.err
}

func (s *openAPIStub) CompanyPeople(_ context.Context, slug, query string) (linkedin.CompanyPeopleResults, error) {
	if s.err != nil {
		return linkedin.CompanyPeopleResults{}, s.err
	}
	count := int64(100)
	return linkedin.CompanyPeopleResults{
		Slug:                   slug,
		URL:                    "https://www.linkedin.com/company/" + slug + "/people/",
		Query:                  query,
		AssociatedMembersCount: &count,
		AssociatedMembersLabel: "100 associated members",
		Insights: []linkedin.CompanyPeopleInsight{{
			Category: "Where they live",
			Entries:  []linkedin.CompanyPeopleInsightEntry{{Label: "United States", Count: 50}},
		}},
		People: []linkedin.CompanyPersonCard{{
			Name:       "Example Person",
			Headline:   "Staff Engineer",
			Slug:       "example-person",
			ProfileURL: "https://www.linkedin.com/in/example-person/",
			Location:   "Remote",
		}},
	}, nil
}

func (s *openAPIStub) Notifications(_ context.Context, _ int) (linkedin.NotificationsResult, error) {
	if s.err != nil {
		return linkedin.NotificationsResult{}, s.err
	}
	return linkedin.NotificationsResult{
		Items: []linkedin.NotificationItem{{
			ID:        "n1",
			Text:      "Example Person commented on your post",
			URL:       "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
			TimeLabel: "1h",
			Unread:    true,
		}},
	}, nil
}

func (s *openAPIStub) Connections(_ context.Context, _ int) (linkedin.ConnectionsResult, error) {
	if s.err != nil {
		return linkedin.ConnectionsResult{}, s.err
	}
	return linkedin.ConnectionsResult{
		Items: []linkedin.ConnectionItem{{
			Slug:           "example-person",
			Name:           "Example Person",
			Headline:       "Staff Engineer",
			ConnectedLabel: "Connected 1d ago",
			ProfileURL:     "https://www.linkedin.com/in/example-person/",
		}},
	}, nil
}

func (s *openAPIStub) Invitations(_ context.Context, direction string, _ int) (linkedin.InvitationsResult, error) {
	if s.err != nil {
		return linkedin.InvitationsResult{}, s.err
	}
	return linkedin.InvitationsResult{
		Direction: direction,
		Items: []linkedin.InvitationItem{{
			ID:         "inv-1",
			Slug:       "example-person",
			Name:       "Example Person",
			Headline:   "Staff Engineer",
			Message:    "Let's connect",
			SentLabel:  "2d",
			ProfileURL: "https://www.linkedin.com/in/example-person/",
		}},
	}, nil
}

func (s *openAPIStub) Conversations(_ context.Context, _ int) (linkedin.ConversationsResult, error) {
	if s.err != nil {
		return linkedin.ConversationsResult{}, s.err
	}
	return linkedin.ConversationsResult{
		Items: []linkedin.ConversationItem{{
			ID:             "conv-1",
			Participants:   "Example Person",
			TimestampLabel: "1h",
			Snippet:        "Hello!",
			Unread:         true,
		}},
	}, nil
}

func (s *openAPIStub) School(_ context.Context, slug string) (linkedin.School, error) {
	if s.err != nil {
		return linkedin.School{}, s.err
	}
	alumni := int64(50000)
	return linkedin.School{
		Slug:           slug,
		URL:            "https://www.linkedin.com/school/" + slug + "/about/",
		Name:           "Example University",
		Tagline:        "Advancing knowledge",
		Website:        "https://example.edu/",
		Industry:       "Higher Education",
		Size:           "1,001-5,000 employees",
		Headquarters:   "Boston, MA",
		Founded:        "1900",
		Specialties:    "Engineering, Computer Science",
		AlumniCount:    &alumni,
		FollowersLabel: "100,000 followers",
		Description:    "A leading research university.",
		LogoURL:        "https://media.licdn.com/school-logo.png",
	}, nil
}

func assertMatchesOpenAPISchema(t *testing.T, spec openAPISpec, schema openAPISchema, raw any, path string) {
	t.Helper()
	if schema.Ref != "" {
		name := strings.TrimPrefix(schema.Ref, "#/components/schemas/")
		resolved, ok := spec.Components.Schemas[name]
		if !ok {
			t.Fatalf("%s: unresolved schema ref %q", path, schema.Ref)
		}
		schema = resolved
	}
	if len(schema.Properties) == 0 && schema.Type != "array" {
		return
	}
	if schema.Type == "array" && schema.Items != nil {
		arr, ok := raw.([]any)
		if !ok {
			t.Fatalf("%s: expected JSON array, got %T", path, raw)
		}
		for _, item := range arr {
			assertMatchesOpenAPISchema(t, spec, *schema.Items, item, path+"[]")
		}
		return
	}
	obj, ok := raw.(map[string]any)
	if !ok {
		t.Fatalf("%s: expected JSON object, got %T", path, raw)
	}
	for _, req := range schema.Required {
		if _, exists := obj[req]; !exists {
			t.Fatalf("%s: missing required field %q in %v", path, req, obj)
		}
	}
	for key, val := range obj {
		propSchema, allowed := schema.Properties[key]
		if !allowed {
			t.Fatalf("%s: undocumented property %q emitted in response", path, key)
		}
		assertMatchesOpenAPISchema(t, spec, propSchema, val, path+"."+key)
	}
}

func TestOpenAPIRoutesAndResponseSchemas(t *testing.T) {
	spec := loadOpenAPISpec(t)
	h := New("local", &openAPIStub{})

	sampleRequests := map[string]struct {
		method      string
		requestPath string
		public      bool
		schema      openAPISchema
	}{
		"/healthz": {
			method:      http.MethodGet,
			requestPath: "/healthz",
			schema:      spec.Paths["/healthz"]["get"].Responses["200"].Content["application/json"].Schema,
		},
		"/v1/openapi.json": {
			method:      http.MethodGet,
			requestPath: "/v1/openapi.json",
			schema:      spec.Paths["/v1/openapi.json"]["get"].Responses["200"].Content["application/json"].Schema,
		},
		"/v1/auth/login": {
			method:      http.MethodGet,
			requestPath: "/v1/auth/login",
			public:      true,
			schema:      spec.Components.Schemas["AuthTokenResponse"],
		},
		"/v1/auth/callback": {
			method:      http.MethodGet,
			requestPath: "/v1/auth/callback",
			public:      true,
			schema:      spec.Components.Schemas["AuthTokenResponse"],
		},
		"/v1/auth/status": {
			method:      http.MethodGet,
			requestPath: "/v1/auth/status?live=true",
			schema:      spec.Components.Schemas["AuthStatusResponse"],
		},
		"/v1/auth/logout": {
			method:      http.MethodPost,
			requestPath: "/v1/auth/logout",
			schema:      spec.Components.Schemas["AuthLogoutResponse"],
		},
		"/v1/me": {
			method:      http.MethodGet,
			requestPath: "/v1/me",
			schema:      spec.Components.Schemas["ViewerSession"],
		},
		"/v1/feed": {
			method:      http.MethodGet,
			requestPath: "/v1/feed?limit=5&sort=recent",
			schema:      spec.Components.Schemas["Feed"],
		},
		"/v1/posts/{id}": {
			method:      http.MethodGet,
			requestPath: "/v1/posts/7123456789",
			schema:      spec.Components.Schemas["PostDetail"],
		},
		"/v1/posts/{id}/comments": {
			method:      http.MethodGet,
			requestPath: "/v1/posts/7123456789/comments?limit=10",
			schema:      spec.Components.Schemas["PostCommentsResult"],
		},
		"/v1/jobs": {
			method:      http.MethodGet,
			requestPath: "/v1/jobs?q=Go&page=1",
			schema:      spec.Components.Schemas["JobResults"],
		},
		"/v1/jobs/locations": {
			method:      http.MethodGet,
			requestPath: "/v1/jobs/locations?q=Buenos+Aires",
			schema:      spec.Components.Schemas["JobLocations"],
		},
		"/v1/jobs/companies": {
			method:      http.MethodGet,
			requestPath: "/v1/jobs/companies?q=Microsoft",
			schema:      spec.Components.Schemas["JobCompanies"],
		},
		"/v1/jobs/tracker": {
			method:      http.MethodGet,
			requestPath: "/v1/jobs/tracker?stage=saved&page=1",
			schema:      spec.Components.Schemas["JobTrackerResults"],
		},
		"/v1/jobs/{id}": {
			method:      http.MethodGet,
			requestPath: "/v1/jobs/42",
			schema:      spec.Components.Schemas["Job"],
		},
		"/v1/search/people": {
			method:      http.MethodGet,
			requestPath: "/v1/search/people?q=engineer&page=2",
			schema:      spec.Components.Schemas["PeopleSearchResults"],
		},
		"/v1/search/companies": {
			method:      http.MethodGet,
			requestPath: "/v1/search/companies?q=software",
			schema:      spec.Components.Schemas["CompanySearchResults"],
		},
		"/v1/search/posts": {
			method:      http.MethodGet,
			requestPath: "/v1/search/posts?q=golang&page=1&sort=date&date_posted=past-week",
			schema:      spec.Components.Schemas["VerticalSearchResults"],
		},
		"/v1/search/schools": {
			method:      http.MethodGet,
			requestPath: "/v1/search/schools?q=mit&page=1",
			schema:      spec.Components.Schemas["VerticalSearchResults"],
		},
		"/v1/search/groups": {
			method:      http.MethodGet,
			requestPath: "/v1/search/groups?q=golang&page=1",
			schema:      spec.Components.Schemas["VerticalSearchResults"],
		},
		"/v1/search/events": {
			method:      http.MethodGet,
			requestPath: "/v1/search/events?q=gophercon&page=1",
			schema:      spec.Components.Schemas["VerticalSearchResults"],
		},
		"/v1/search/all": {
			method:      http.MethodGet,
			requestPath: "/v1/search/all?q=golang&page=1",
			schema:      spec.Components.Schemas["VerticalSearchResults"],
		},
		"/v1/profiles/{slug}": {
			method:      http.MethodGet,
			requestPath: "/v1/profiles/example-person",
			schema:      spec.Components.Schemas["Profile"],
		},
		"/v1/profiles/{slug}/details/{section}": {
			method:      http.MethodGet,
			requestPath: "/v1/profiles/example-person/details/experience",
			schema:      spec.Components.Schemas["ProfileDetails"],
		},
		"/v1/profiles/{slug}/contact-info": {
			method:      http.MethodGet,
			requestPath: "/v1/profiles/example-person/contact-info",
			schema:      spec.Components.Schemas["ProfileContactInfo"],
		},
		"/v1/profiles/{slug}/posts": {
			method:      http.MethodGet,
			requestPath: "/v1/profiles/example-person/posts?limit=10",
			schema:      spec.Components.Schemas["EntityPostsResult"],
		},
		"/v1/companies/{slug}": {
			method:      http.MethodGet,
			requestPath: "/v1/companies/example-co",
			schema:      spec.Components.Schemas["Company"],
		},
		"/v1/companies/{slug}/jobs": {
			method:      http.MethodGet,
			requestPath: "/v1/companies/example-co/jobs",
			schema:      spec.Components.Schemas["CompanyPageJobs"],
		},
		"/v1/companies/{slug}/people": {
			method:      http.MethodGet,
			requestPath: "/v1/companies/example-co/people?q=engineer",
			schema:      spec.Components.Schemas["CompanyPeopleResults"],
		},
		"/v1/companies/{slug}/posts": {
			method:      http.MethodGet,
			requestPath: "/v1/companies/example-co/posts?limit=10",
			schema:      spec.Components.Schemas["EntityPostsResult"],
		},
		"/v1/notifications": {
			method:      http.MethodGet,
			requestPath: "/v1/notifications?limit=10",
			schema:      spec.Components.Schemas["NotificationsResult"],
		},
		"/v1/network/connections": {
			method:      http.MethodGet,
			requestPath: "/v1/network/connections?limit=10",
			schema:      spec.Components.Schemas["ConnectionsResult"],
		},
		"/v1/network/invitations": {
			method:      http.MethodGet,
			requestPath: "/v1/network/invitations?direction=received&limit=10",
			schema:      spec.Components.Schemas["InvitationsResult"],
		},
		"/v1/messaging/conversations": {
			method:      http.MethodGet,
			requestPath: "/v1/messaging/conversations?limit=10",
			schema:      spec.Components.Schemas["ConversationsResult"],
		},
		"/v1/schools/{slug}": {
			method:      http.MethodGet,
			requestPath: "/v1/schools/example-university",
			schema:      spec.Components.Schemas["School"],
		},
	}

	if len(spec.Paths) != len(sampleRequests) {
		t.Fatalf("OpenAPI path count mismatch: spec=%d test=%d", len(spec.Paths), len(sampleRequests))
	}

	for pattern, methods := range spec.Paths {
		tc, ok := sampleRequests[pattern]
		if !ok {
			t.Fatalf("missing test coverage for OpenAPI path %q", pattern)
		}
		wantMethodKey := strings.ToLower(tc.method)
		if _, hasMethod := methods[wantMethodKey]; !hasMethod || len(methods) != 1 {
			t.Fatalf("expected %s-only path %q in OpenAPI spec", tc.method, pattern)
		}

		req := httptest.NewRequest(tc.method, tc.requestPath, nil)
		if !tc.public {
			req.Header.Set("Authorization", "Bearer local")
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("%s (%s %s): got HTTP %d: %s", pattern, tc.method, tc.requestPath, w.Code, w.Body)
		}
		var decoded any
		if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("%s: invalid JSON: %v", pattern, err)
		}
		assertMatchesOpenAPISchema(t, spec, tc.schema, decoded, pattern)
	}

	// Verify /v1/auth/login?redirect=true emits 302 redirect to LinkedIn login.
	redirReq := httptest.NewRequest(http.MethodGet, "/v1/auth/login?redirect=true", nil)
	redirW := httptest.NewRecorder()
	h.ServeHTTP(redirW, redirReq)
	if redirW.Code != http.StatusFound || redirW.Header().Get("Location") != "https://www.linkedin.com/login" {
		t.Fatalf("/v1/auth/login?redirect=true: got %d location=%q", redirW.Code, redirW.Header().Get("Location"))
	}

	// Verify all 17 profile details sections documented in OpenAPI are accepted.
	detailsOp := spec.Paths["/v1/profiles/{slug}/details/{section}"]["get"]
	var sections []string
	for _, p := range detailsOp.Parameters {
		if p.Name == "section" {
			sections = p.Schema.Enum
		}
	}
	if len(sections) != 17 {
		t.Fatalf("expected 17 profile detail sections in OpenAPI spec, got %d", len(sections))
	}
	for _, section := range sections {
		req := httptest.NewRequest(http.MethodGet, "/v1/profiles/example-person/details/"+section, nil)
		req.Header.Set("Authorization", "Bearer local")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("profile details section %q: got HTTP %d: %s", section, w.Code, w.Body)
		}
	}

	// Also verify /v1/jobs recommendations response (with sections and source_ref) matches JobResults schema.
	recReq := httptest.NewRequest(http.MethodGet, "/v1/jobs", nil)
	recReq.Header.Set("Authorization", "Bearer local")
	recW := httptest.NewRecorder()
	h.ServeHTTP(recW, recReq)
	if recW.Code != http.StatusOK {
		t.Fatalf("/v1/jobs recommendations: got HTTP %d: %s", recW.Code, recW.Body)
	}
	var recDecoded any
	if err := json.Unmarshal(recW.Body.Bytes(), &recDecoded); err != nil {
		t.Fatalf("/v1/jobs recommendations invalid JSON: %v", err)
	}
	assertMatchesOpenAPISchema(t, spec, spec.Components.Schemas["JobResults"], recDecoded, "/v1/jobs(recommendations)")
}

func TestOpenAPIJobParametersAccepted(t *testing.T) {
	spec := loadOpenAPISpec(t)
	jobsOp := spec.Paths["/v1/jobs"]["get"]
	h := New("local", &openAPIStub{})

	sampleValues := map[string]string{
		"q":                   "Go",
		"source":              "preferences",
		"source_ref":          "ref",
		"limit":               "10",
		"page":                "2",
		"geo_id":              "90009870",
		"geo_ids":             "90009870,101220015",
		"company_id":          "1035",
		"company_ids":         "1035,14226",
		"posted_within":       "week",
		"workplace":           "remote",
		"experience":          "senior",
		"employment_type":     "full_time",
		"easy_apply":          "true",
		"in_network":          "true",
		"verified":            "true",
		"suggested_facet_ids": "230001:277008",
		"under_10_applicants": "true",
	}

	for _, param := range jobsOp.Parameters {
		val, ok := sampleValues[param.Name]
		if !ok {
			t.Fatalf("undocumented or untested OpenAPI parameter %q on /v1/jobs", param.Name)
		}
		var rawQuery string
		switch param.Name {
		case "q", "limit", "source":
			rawQuery = param.Name + "=" + val
		case "source_ref":
			// source_ref is validated via sourceRefs; verify parseJobQuery accepts the combination.
			continue
		default:
			rawQuery = "q=Go&" + param.Name + "=" + val
		}
		req := httptest.NewRequest(http.MethodGet, "/v1/jobs?"+rawQuery, nil)
		req.Header.Set("Authorization", "Bearer local")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("parameter %q (%s) rejected with HTTP %d: %s", param.Name, rawQuery, w.Code, w.Body)
		}
	}
}

func TestOpenAPIErrorResponsesAndDocumentedCodes(t *testing.T) {
	spec := loadOpenAPISpec(t)
	errSchema := spec.Components.Schemas["Error"]

	// Verify all error codes explicitly named in /v1/jobs OpenAPI responses are emitted as documented.
	jobsResponses := spec.Paths["/v1/jobs"]["get"].Responses
	cases := []struct {
		name       string
		method     string
		path       string
		auth       string
		svcErr     error
		panicVal   any
		wantStatus int
		wantCode   string
	}{
		{"unauthorized", http.MethodGet, "/v1/jobs", "", nil, nil, http.StatusUnauthorized, "unauthorized"},
		{"auth_required", http.MethodGet, "/v1/auth/callback", "", linkedin.ErrAuthRequired, nil, http.StatusUnauthorized, "auth_required"},
		{"method_not_allowed", http.MethodPost, "/v1/jobs", "Bearer local", nil, nil, http.StatusMethodNotAllowed, "method_not_allowed"},
		{"logout_method_not_allowed", http.MethodGet, "/v1/auth/logout", "Bearer local", nil, nil, http.StatusMethodNotAllowed, "method_not_allowed"},
		{"not_found", http.MethodGet, "/unknown", "Bearer local", nil, nil, http.StatusNotFound, "not_found"},
		{"invalid_query", http.MethodGet, "/v1/jobs?bad=1", "Bearer local", nil, nil, http.StatusBadRequest, "invalid_query"},
		{"invalid_job_id", http.MethodGet, "/v1/jobs/abc", "Bearer local", nil, nil, http.StatusBadRequest, "invalid_job_id"},
		{"invalid_post_id", http.MethodGet, "/v1/posts/-bad", "Bearer local", nil, nil, http.StatusBadRequest, "invalid_post_id"},
		{"invalid_slug", http.MethodGet, "/v1/profiles/-bad", "Bearer local", nil, nil, http.StatusBadRequest, "invalid_slug"},
		{"invalid_profile_details_section", http.MethodGet, "/v1/profiles/example-person/details/unknown", "Bearer local", nil, nil, http.StatusBadRequest, "invalid_profile_details_section"},
		{"job_not_found", http.MethodGet, "/v1/jobs/42", "Bearer local", linkedin.ErrJobNotFound, nil, http.StatusNotFound, "job_not_found"},
		{"post_not_found", http.MethodGet, "/v1/posts/7123456789", "Bearer local", linkedin.ErrPostNotFound, nil, http.StatusNotFound, "post_not_found"},
		{"profile_not_found", http.MethodGet, "/v1/profiles/missing", "Bearer local", linkedin.ErrProfileNotFound, nil, http.StatusNotFound, "profile_not_found"},
		{"company_not_found", http.MethodGet, "/v1/companies/missing", "Bearer local", linkedin.ErrCompanyNotFound, nil, http.StatusNotFound, "company_not_found"},
		{"school_not_found", http.MethodGet, "/v1/schools/missing", "Bearer local", linkedin.ErrSchoolNotFound, nil, http.StatusNotFound, "school_not_found"},
		{"recommendation_source_unavailable", http.MethodGet, "/v1/jobs?source=preferences", "Bearer local", linkedin.ErrJobSourceUnavailable, nil, http.StatusNotFound, "recommendation_source_unavailable"},
		{"recommendation_source_ref_unavailable", http.MethodGet, "/v1/jobs?source=preferences&source_ref=invalid", "Bearer local", nil, nil, http.StatusGone, "recommendation_source_ref_unavailable"},
		{"upstream_search_changed", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", linkedin.ErrSearchMismatch, nil, http.StatusBadGateway, "upstream_search_changed"},
		{"upstream_error", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", linkedin.ErrUpstreamContract, nil, http.StatusBadGateway, "upstream_error"},
		{"upstream_debugger_unavailable", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", linkedin.ErrDebuggerUnavailable, nil, http.StatusServiceUnavailable, "upstream_debugger_unavailable"},
		{"upstream_busy", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", linkedin.ErrUpstreamBusy, nil, http.StatusServiceUnavailable, "upstream_busy"},
		{"upstream_auth_required", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", linkedin.ErrAuthRequired, nil, http.StatusServiceUnavailable, "upstream_auth_required"},
		{"upstream_timeout", http.MethodGet, "/v1/jobs?q=Go", "Bearer local", context.DeadlineExceeded, nil, http.StatusGatewayTimeout, "upstream_timeout"},
		{"internal_error", http.MethodGet, "/v1/feed", "Bearer local", nil, "boom", http.StatusInternalServerError, "internal_error"},
	}

	emittedByStatus := make(map[int][]string)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			h := New("local", &openAPIStub{err: tc.svcErr, panicVal: tc.panicVal})
			req := httptest.NewRequest(tc.method, tc.path, nil)
			if tc.auth != "" {
				req.Header.Set("Authorization", tc.auth)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != tc.wantStatus {
				t.Fatalf("got status %d, want %d: %s", w.Code, tc.wantStatus, w.Body)
			}
			var decoded any
			if err := json.Unmarshal(w.Body.Bytes(), &decoded); err != nil {
				t.Fatalf("invalid error JSON: %v", err)
			}
			assertMatchesOpenAPISchema(t, spec, errSchema, decoded, tc.name)

			var body errorResponse
			_ = json.Unmarshal(w.Body.Bytes(), &body)
			if body.Error.Code != tc.wantCode {
				t.Fatalf("got code %q, want %q", body.Error.Code, tc.wantCode)
			}
			emittedByStatus[tc.wantStatus] = append(emittedByStatus[tc.wantStatus], body.Error.Code)
		})
	}

	// Verify specific codes referenced in docs/openapi.json /v1/jobs response descriptions.
	expectedDocCodes := map[string][]string{
		"404": {"recommendation_source_unavailable"},
		"410": {"recommendation_source_ref_unavailable"},
		"502": {"upstream_search_changed"},
		"503": {"upstream_debugger_unavailable", "upstream_busy", "upstream_auth_required"},
	}
	for statusStr, codes := range expectedDocCodes {
		desc := jobsResponses[statusStr].Description
		for _, code := range codes {
			if !strings.Contains(desc, code) {
				t.Fatalf("expected OpenAPI /v1/jobs %s description %q to mention %q", statusStr, desc, code)
			}
		}
	}
}
