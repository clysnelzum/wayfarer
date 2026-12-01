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

type postsTestScripts struct {
	*scripts.Registry
}

func (p postsTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	switch id {
	case scriptPostDetail, scriptEntityPosts:
		src, err := fs.ReadFile(scripts.FS, string(id)+".js")
		if err != nil {
			return scripts.Invocation{}, err
		}
		if len(args) > 0 {
			encoded, err := json.Marshal(args[0])
			if err != nil {
				return scripts.Invocation{}, err
			}
			return scripts.Invocation{
				ID:         id,
				Expression: "() => (" + string(src) + ")(" + string(encoded) + ")",
			}, nil
		}
		return scripts.Invocation{ID: id, Expression: string(src)}, nil
	default:
		return p.Registry.Build(id, args...)
	}
}

func mustNewPostsClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	client, err := NewClient(reader, WithScripts(postsTestScripts{Registry: scripts.DefaultRegistry()}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestPostBuildsURLsAndMapsDetail(t *testing.T) {
	cases := []struct {
		name     string
		id       string
		wantPath string
	}{
		{"numeric activity id", "7123456789", "/feed/update/urn:li:activity:7123456789/"},
		{"ugcPost urn", "urn:li:ugcPost:987654321", "/feed/update/urn:li:ugcPost:987654321/"},
		{"activity urn", "urn:li:activity:11223344", "/feed/update/urn:li:activity:11223344/"},
		{"post slug", "acme_launch-activity-7123456789-abcd", "/posts/acme_launch-activity-7123456789-abcd/"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotExpr string
			mock := &renderedReaderMock{
				readRenderedFn: func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
					gotExpr = expr
					return json.RawMessage(`{
						"found": true,
						"id": "7123456789",
						"urn": "urn:li:activity:7123456789",
						"url": "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
						"author": {
							"name": "Jane Doe",
							"headline": "Staff Engineer",
							"url": "https://www.linkedin.com/in/jane-doe/",
							"entity_type": "person"
						},
						"text": "Hello LinkedIn",
						"published_label": "3h",
						"reactions_count": 42,
						"comments_count": 5,
						"reposts_count": 2,
						"media_urls": ["https://media.licdn.com/dms/image/photo.jpg"],
						"comments": [{
							"id": "c1",
							"author_name": "Alex",
							"author_headline": "Architect",
							"author_url": "https://www.linkedin.com/in/alex/",
							"text": "Nice post!",
							"published_label": "1h"
						}]
					}`), nil
				},
			}
			client := mustNewPostsClient(t, mock)
			got, err := client.Post(context.Background(), tc.id)
			if err != nil {
				t.Fatal(err)
			}
			if len(mock.readCalls) != 0 || len(mock.renderedCalls) != 1 {
				t.Fatalf("expected ReadRendered once, got read=%v rendered=%v", mock.readCalls, mock.renderedCalls)
			}
			if mock.renderedCalls[0] != defaultBaseURL+tc.wantPath {
				t.Fatalf("rendered URL = %q, want %q", mock.renderedCalls[0], defaultBaseURL+tc.wantPath)
			}
			if !strings.Contains(gotExpr, `"maxComments":20`) || !strings.Contains(gotExpr, "replaceableComment_") {
				t.Fatalf("unexpected script expression: %q", gotExpr)
			}
			if got.ID != "7123456789" || got.Author == nil || got.Author.Name != "Jane Doe" ||
				got.ReactionsCount != 42 || got.CommentsCount != 5 || got.RepostsCount != 2 ||
				len(got.MediaURLs) != 1 || len(got.Comments) != 1 {
				t.Fatalf("unexpected PostDetail: %+v", got)
			}
		})
	}
}

func TestPostCommentsDefaultAndCustomLimits(t *testing.T) {
	var exprs []string
	mock := &renderedReaderMock{
		readRenderedFn: func(_ context.Context, _ string, expr string) (json.RawMessage, error) {
			exprs = append(exprs, expr)
			return json.RawMessage(`{
				"found": true,
				"id": "7123456789",
				"urn": "urn:li:activity:7123456789",
				"url": "https://www.linkedin.com/feed/update/urn:li:activity:7123456789/",
				"text": "Post body",
				"comments_count": 12,
				"comments": []
			}`), nil
		},
	}
	client := mustNewPostsClient(t, mock)

	resDefault, err := client.PostComments(context.Background(), "7123456789", 0)
	if err != nil {
		t.Fatal(err)
	}
	if resDefault.PostID != "7123456789" || resDefault.Total != 12 || resDefault.Comments == nil || len(resDefault.Comments) != 0 {
		t.Fatalf("unexpected default PostCommentsResult: %+v", resDefault)
	}
	if !strings.Contains(exprs[0], `"maxComments":20`) {
		t.Fatalf("expected default maxComments 20 in expr, got %q", exprs[0])
	}

	_, err = client.PostComments(context.Background(), "7123456789", 35)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(exprs[1], `"maxComments":35`) {
		t.Fatalf("expected custom maxComments 35 in expr, got %q", exprs[1])
	}
}

func TestProfileAndCompanyPosts(t *testing.T) {
	var calls []string
	var exprs []string
	mock := &renderedReaderMock{
		readRenderedFn: func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
			calls = append(calls, pageURL)
			exprs = append(exprs, expr)
			if strings.Contains(pageURL, "/company/") {
				return json.RawMessage(`{"found": true, "empty": true, "url": "` + pageURL + `", "items": []}`), nil
			}
			return json.RawMessage(`{
				"found": true,
				"url": "` + pageURL + `",
				"items": [{
					"id": "111",
					"urn": "urn:li:activity:111",
					"url": "https://www.linkedin.com/feed/update/urn:li:activity:111/",
					"author_name": "Jane Doe",
					"author_url": "https://www.linkedin.com/in/jane-doe/",
					"text": "Recent update",
					"published_label": "2d",
					"reactions_label": "14",
					"comments_label": "3 comments"
				}]
			}`), nil
		},
	}
	client := mustNewPostsClient(t, mock)

	profileRes, err := client.ProfilePosts(context.Background(), "jane-doe", 0)
	if err != nil {
		t.Fatal(err)
	}
	if calls[0] != defaultBaseURL+"/in/jane-doe/recent-activity/all/" {
		t.Fatalf("profile posts URL = %q", calls[0])
	}
	if !strings.Contains(exprs[0], `"limit":10`) || !strings.Contains(exprs[0], "lazy-column") {
		t.Fatalf("unexpected profile posts expr: %q", exprs[0])
	}
	if profileRes.EntityType != "person" || profileRes.Slug != "jane-doe" || profileRes.Empty || len(profileRes.Items) != 1 {
		t.Fatalf("unexpected profile posts result: %+v", profileRes)
	}

	companyRes, err := client.CompanyPosts(context.Background(), "acme-corp", 15)
	if err != nil {
		t.Fatal(err)
	}
	if calls[1] != defaultBaseURL+"/company/acme-corp/posts/" {
		t.Fatalf("company posts URL = %q", calls[1])
	}
	if !strings.Contains(exprs[1], `"limit":15`) {
		t.Fatalf("unexpected company posts expr: %q", exprs[1])
	}
	if companyRes.EntityType != "company" || companyRes.Slug != "acme-corp" || !companyRes.Empty || companyRes.Items == nil || len(companyRes.Items) != 0 {
		t.Fatalf("unexpected company posts result: %+v", companyRes)
	}
}

func TestPostsNotFoundErrors(t *testing.T) {
	client := mustNewPostsClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"found": false}`), nil
	}))
	if _, err := client.Post(context.Background(), "7123456789"); !errors.Is(err, ErrPostNotFound) {
		t.Fatalf("Post err = %v, want ErrPostNotFound", err)
	}
	if _, err := client.PostComments(context.Background(), "7123456789", 10); !errors.Is(err, ErrPostNotFound) {
		t.Fatalf("PostComments err = %v, want ErrPostNotFound", err)
	}
	if _, err := client.ProfilePosts(context.Background(), "missing-user", 10); !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("ProfilePosts err = %v, want ErrProfileNotFound", err)
	}
	if _, err := client.CompanyPosts(context.Background(), "missing-co", 10); !errors.Is(err, ErrCompanyNotFound) {
		t.Fatalf("CompanyPosts err = %v, want ErrCompanyNotFound", err)
	}
}

func TestPostsInputValidationBeforeNavigation(t *testing.T) {
	navigated := false
	client := mustNewPostsClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))

	for _, badID := range []string{"", "../etc/passwd", "bad/id", "urn:li:other:123", "id?foo=bar", "has space"} {
		if _, err := client.Post(context.Background(), badID); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("Post(%q) err = %v, want ErrInvalidInput", badID, err)
		}
		if _, err := client.PostComments(context.Background(), badID, 10); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("PostComments(%q) err = %v, want ErrInvalidInput", badID, err)
		}
	}
	for _, badLimit := range []int{-1, 51} {
		if _, err := client.PostComments(context.Background(), "7123456789", badLimit); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("PostComments limit=%d err = %v, want ErrInvalidInput", badLimit, err)
		}
	}
	for _, badSlug := range []string{"", "-bad", "bad/slug"} {
		if _, err := client.ProfilePosts(context.Background(), badSlug, 10); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ProfilePosts(%q) err = %v, want ErrInvalidInput", badSlug, err)
		}
		if _, err := client.CompanyPosts(context.Background(), badSlug, 10); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("CompanyPosts(%q) err = %v, want ErrInvalidInput", badSlug, err)
		}
	}
	for _, badLimit := range []int{-1, 31} {
		if _, err := client.ProfilePosts(context.Background(), "jane-doe", badLimit); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("ProfilePosts limit=%d err = %v, want ErrInvalidInput", badLimit, err)
		}
		if _, err := client.CompanyPosts(context.Background(), "acme-corp", badLimit); !errors.Is(err, ErrInvalidInput) {
			t.Errorf("CompanyPosts limit=%d err = %v, want ErrInvalidInput", badLimit, err)
		}
	}
	if navigated {
		t.Fatal("invalid inputs must not navigate")
	}
}

func TestPostsRejectsContractViolations(t *testing.T) {
	postBadPayloads := []string{
		`null`,
		`{}`,
		`{"found": true, "id": "123"}`,
		`{"found": true, "id": "123", "text": "ok", "reactions_count": -1}`,
		`{"found": true, "id": "123", "text": "ok", "media_urls": ["http://insecure.example.com/a.jpg"]}`,
		`{"found": true, "id": "123", "text": "ok", "media_urls": ["javascript:alert(1)"]}`,
		`{"found": true, "id": "123", "text": "ok", "author": {"name": "Jane", "entity_type": "bot"}}`,
		`{"found": true, "id": "123", "text": "ok", "comments": [{"text": ""}, {"text": ""}]}`,
		`{"found": true, "id": "123", "text": "ok", "comments": [{"text": "1"},{"text": "2"},{"text": "3"}]}`,
	}
	for _, payload := range postBadPayloads {
		client := mustNewPostsClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.PostComments(context.Background(), "123", 2); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("PostComments payload %s: err = %v, want ErrUpstreamContract", payload, err)
		}
	}

	entityBadPayloads := []string{
		`null`,
		`{}`,
		`{"found": true}`,
		`{"found": true, "empty": true, "items": [{"id": "1", "text": "x"}]}`,
		`{"found": true, "items": [{"id": "1", "text": "x"}, {"id": "2", "text": "y"}]}`,
		`{"found": true, "items": [{"id": "1", "text": "x", "url": "javascript:alert(1)"}]}`,
	}
	for _, payload := range entityBadPayloads {
		client := mustNewPostsClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.ProfilePosts(context.Background(), "jane-doe", 1); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("ProfilePosts payload %s: err = %v, want ErrUpstreamContract", payload, err)
		}
	}
}

func TestPostsRequiresInitializedClient(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.Post(context.Background(), "123"); err == nil {
		t.Fatal("expected error on nil client")
	}
	if _, err := nilClient.PostComments(context.Background(), "123", 10); err == nil {
		t.Fatal("expected error on nil client")
	}
	if _, err := nilClient.ProfilePosts(context.Background(), "jane-doe", 10); err == nil {
		t.Fatal("expected error on nil client")
	}
	if _, err := nilClient.CompanyPosts(context.Background(), "acme-corp", 10); err == nil {
		t.Fatal("expected error on nil client")
	}
}
