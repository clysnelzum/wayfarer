package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"net/url"
	"strings"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

type verticalSearchTestScripts struct {
	*scripts.Registry
}

func (p verticalSearchTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	if id == scriptVerticalSearch {
		src, err := fs.ReadFile(scripts.FS, "vertical_search.js")
		if err != nil {
			return scripts.Invocation{}, err
		}
		encodedOpts := "{}"
		if len(args) > 0 {
			raw, err := json.Marshal(args[0])
			if err != nil {
				return scripts.Invocation{}, err
			}
			encodedOpts = string(raw)
		}
		return scripts.Invocation{
			ID:         id,
			Expression: "() => (" + string(src) + ")(" + encodedOpts + ")",
		}, nil
	}
	return p.Registry.Build(id, args...)
}

func mustNewVerticalSearchClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	return mustNewClient(t, reader, WithScripts(verticalSearchTestScripts{Registry: scripts.DefaultRegistry()}))
}

func TestSearchPostsRequestURLAndMapping(t *testing.T) {
	var requestedURL, expression string
	client := mustNewVerticalSearchClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"vertical": "posts",
			"query": "golang concurrency",
			"page": 2,
			"url": "https://www.linkedin.com/search/results/content/?keywords=golang+concurrency&page=2&sortBy=date_posted&datePosted=past-week",
			"empty": false,
			"has_next": true,
			"has_previous": true,
			"items": [
				{
					"id": "1234567890",
					"entity_type": "post",
					"author_name": "Jane Doe",
					"author_url": "https://www.linkedin.com/in/jane-doe/",
					"text": "Channels and contexts in Go.",
					"published_label": "2d",
					"url": "https://www.linkedin.com/feed/update/urn:li:activity:71001/"
				}
			]
		}`), nil
	}))

	got, err := client.SearchPosts(context.Background(), PostSearchOptions{
		Query:      "golang concurrency",
		Page:       2,
		Sort:       "date",
		DatePosted: "past-week",
	})
	if err != nil {
		t.Fatal(err)
	}

	u, err := url.Parse(requestedURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if u.Path != "/search/results/content/" ||
		q.Get("keywords") != "golang concurrency" ||
		q.Get("page") != "2" ||
		q.Get("sortBy") != "date_posted" ||
		q.Get("datePosted") != "past-week" {
		t.Fatalf("unexpected upstream URL %q", requestedURL)
	}
	if !strings.Contains(expression, "update-card-focus") || !strings.Contains(expression, `"vertical":"posts"`) {
		t.Fatalf("unexpected script expression: %q", expression)
	}
	if got.Vertical != "posts" || got.Query != "golang concurrency" || got.Page != 2 ||
		got.Empty || !got.HasNext || !got.HasPrevious || len(got.Items) != 1 {
		t.Fatalf("unexpected results: %+v", got)
	}
	item := got.Items[0]
	if item.ID != "1234567890" || item.AuthorName != "Jane Doe" ||
		item.AuthorURL != "https://www.linkedin.com/in/jane-doe/" ||
		item.Text != "Channels and contexts in Go." ||
		item.PublishedLabel != "2d" ||
		item.URL != "https://www.linkedin.com/feed/update/urn:li:activity:71001/" {
		t.Fatalf("unexpected item: %+v", item)
	}
}

func TestSearchPostsRelevanceSortDoesNotAddDatePostedSortBy(t *testing.T) {
	var requestedURL string
	client := mustNewVerticalSearchClient(t, readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
		requestedURL = pageURL
		return json.RawMessage(`{
			"vertical": "posts",
			"query": "rust",
			"page": 1,
			"url": "https://www.linkedin.com/search/results/content/?keywords=rust&page=1",
			"empty": true,
			"has_next": false,
			"has_previous": false,
			"items": []
		}`), nil
	}))

	got, err := client.SearchPosts(context.Background(), PostSearchOptions{
		Query: "rust",
		Page:  0, // defaults to 1
		Sort:  "relevance",
	})
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(requestedURL)
	if err != nil {
		t.Fatal(err)
	}
	if u.Query().Get("page") != "1" || u.Query().Has("sortBy") || u.Query().Has("datePosted") {
		t.Fatalf("unexpected URL params for relevance default page: %q", requestedURL)
	}
	if got.Page != 1 || !got.Empty || len(got.Items) != 0 {
		t.Fatalf("unexpected empty result: %+v", got)
	}
}

func TestSearchOtherVerticalsPathsAndMapping(t *testing.T) {
	cases := []struct {
		vertical     string
		routeSegment string
		call         func(*Client) (VerticalSearchResults, error)
		itemJSON     string
	}{
		{
			vertical:     "schools",
			routeSegment: "schools",
			call:         func(c *Client) (VerticalSearchResults, error) { return c.SearchSchools(context.Background(), "mit", 0) },
			itemJSON:     `{"entity_type":"school","slug":"mit","title":"MIT","subtitle":"Cambridge, MA","url":"https://www.linkedin.com/school/mit/"}`,
		},
		{
			vertical:     "groups",
			routeSegment: "groups",
			call:         func(c *Client) (VerticalSearchResults, error) { return c.SearchGroups(context.Background(), "mit", 1) },
			itemJSON:     `{"entity_type":"group","id":"42","title":"MIT Alumni","summary":"Official group","url":"https://www.linkedin.com/groups/42/"}`,
		},
		{
			vertical:     "events",
			routeSegment: "events",
			call:         func(c *Client) (VerticalSearchResults, error) { return c.SearchEvents(context.Background(), "mit", 1) },
			itemJSON:     `{"entity_type":"event","id":"99","title":"MIT Symposium","subtitle":"Online","url":"https://www.linkedin.com/events/99/"}`,
		},
		{
			vertical:     "all",
			routeSegment: "all",
			call:         func(c *Client) (VerticalSearchResults, error) { return c.SearchAll(context.Background(), "mit", 1) },
			itemJSON:     `{"entity_type":"company","slug":"mit-press","title":"MIT Press","url":"https://www.linkedin.com/company/mit-press/"}`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.vertical, func(t *testing.T) {
			var requestedURL string
			client := mustNewVerticalSearchClient(t, readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
				requestedURL = pageURL
				return json.RawMessage(`{
					"vertical":"` + tc.vertical + `",
					"query":"mit",
					"page":1,
					"url":"https://www.linkedin.com/search/results/` + tc.routeSegment + `/?keywords=mit&page=1",
					"empty":false,
					"has_next":false,
					"has_previous":false,
					"items":[` + tc.itemJSON + `]
				}`), nil
			}))

			got, err := tc.call(client)
			if err != nil {
				t.Fatal(err)
			}
			u, err := url.Parse(requestedURL)
			if err != nil {
				t.Fatal(err)
			}
			if u.Path != "/search/results/"+tc.routeSegment+"/" || u.Query().Get("keywords") != "mit" || u.Query().Get("page") != "1" {
				t.Fatalf("unexpected URL %q", requestedURL)
			}
			if got.Vertical != tc.vertical || got.Page != 1 || len(got.Items) != 1 {
				t.Fatalf("unexpected results: %+v", got)
			}
		})
	}
}

func TestVerticalSearchInputValidation(t *testing.T) {
	client := mustNewVerticalSearchClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		t.Fatal("invalid input must not navigate")
		return nil, nil
	}))

	badQueries := []string{
		"",
		"   ",
		" leading",
		"bad\nquery",
		strings.Repeat("a", MaxVerticalSearchQueryRunes+1),
	}
	for _, q := range badQueries {
		if _, err := client.SearchSchools(context.Background(), q, 1); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("SearchSchools(%q): err = %v, want ErrInvalidInput", q, err)
		}
		if _, err := client.SearchPosts(context.Background(), PostSearchOptions{Query: q, Page: 1}); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("SearchPosts(%q): err = %v, want ErrInvalidInput", q, err)
		}
	}

	for _, page := range []int{-1, MaxSearchPage + 1} {
		if _, err := client.SearchGroups(context.Background(), "golang", page); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("SearchGroups page %d: err = %v, want ErrInvalidInput", page, err)
		}
		if _, err := client.SearchEvents(context.Background(), "golang", page); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("SearchEvents page %d: err = %v, want ErrInvalidInput", page, err)
		}
		if _, err := client.SearchAll(context.Background(), "golang", page); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("SearchAll page %d: err = %v, want ErrInvalidInput", page, err)
		}
	}

	if _, err := client.SearchPosts(context.Background(), PostSearchOptions{Query: "go", Sort: "newest"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid sort: err = %v, want ErrInvalidInput", err)
	}
	if _, err := client.SearchPosts(context.Background(), PostSearchOptions{Query: "go", DatePosted: "past-year"}); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("invalid date_posted: err = %v, want ErrInvalidInput", err)
	}
}

func TestVerticalSearchRejectsContractViolations(t *testing.T) {
	cases := []struct {
		name    string
		page    int
		payload string
	}{
		{"null", 1, `null`},
		{"missing status", 1, `{"vertical":"schools","query":"mit","page":1,"items":[]}`},
		{"vertical mismatch", 1, `{"vertical":"groups","query":"mit","page":1,"empty":true,"has_next":false,"has_previous":false,"items":[]}`},
		{"query mismatch", 1, `{"vertical":"schools","query":"other","page":1,"empty":true,"has_next":false,"has_previous":false,"items":[]}`},
		{"page mismatch", 1, `{"vertical":"schools","query":"mit","page":2,"empty":true,"has_next":false,"has_previous":false,"items":[]}`},
		{"inconsistent empty true with items", 1, `{"vertical":"schools","query":"mit","page":1,"empty":true,"has_next":false,"has_previous":false,"items":[{"title":"MIT","url":"https://www.linkedin.com/school/mit/"}]}`},
		{"inconsistent empty false without items", 1, `{"vertical":"schools","query":"mit","page":1,"empty":false,"has_next":false,"has_previous":false,"items":[]}`},
		{"page 1 has previous", 1, `{"vertical":"schools","query":"mit","page":1,"empty":true,"has_next":false,"has_previous":true,"items":[]}`},
		{"page 100 has next", MaxSearchPage, `{"vertical":"schools","query":"mit","page":100,"empty":true,"has_next":true,"has_previous":true,"items":[]}`},
		{"unknown json field", 1, `{"vertical":"schools","query":"mit","page":1,"empty":true,"has_next":false,"has_previous":false,"items":[],"extra":1}`},
		{"javascript item url", 1, `{"vertical":"schools","query":"mit","page":1,"empty":false,"has_next":false,"has_previous":false,"items":[{"title":"MIT","url":"javascript:alert(1)"}]}`},
		{"javascript author url", 1, `{"vertical":"schools","query":"mit","page":1,"empty":false,"has_next":false,"has_previous":false,"items":[{"title":"MIT","author_url":"javascript:alert(1)"}]}`},
		{"invalid slug", 1, `{"vertical":"schools","query":"mit","page":1,"empty":false,"has_next":false,"has_previous":false,"items":[{"title":"MIT","slug":"bad/slug"}]}`},
		{"empty item", 1, `{"vertical":"schools","query":"mit","page":1,"empty":false,"has_next":false,"has_previous":false,"items":[{"subtitle":"only subtitle"}]}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			client := mustNewVerticalSearchClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
				return json.RawMessage(tc.payload), nil
			}))
			if _, err := client.SearchSchools(context.Background(), "mit", tc.page); !errors.Is(err, ErrUpstreamContract) {
				t.Fatalf("err = %v, want ErrUpstreamContract", err)
			}
		})
	}
}

func TestVerticalSearchRequiresInitializedClient(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.SearchSchools(context.Background(), "mit", 1); err == nil {
		t.Fatal("expected error on nil client")
	}
	uninit := &Client{}
	if _, err := uninit.SearchPosts(context.Background(), PostSearchOptions{Query: "go"}); err == nil {
		t.Fatal("expected error on uninitialized client")
	}
}
