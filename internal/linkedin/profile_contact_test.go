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

type profileContactTestScripts struct {
	*scripts.Registry
}

func (p profileContactTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	if id == scriptProfileContact {
		src, err := fs.ReadFile(scripts.FS, "profile_contact.js")
		if err != nil {
			return scripts.Invocation{}, err
		}
		return scripts.Invocation{ID: id, Expression: string(src)}, nil
	}
	return p.Registry.Build(id, args...)
}

func mustNewProfileContactClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	client, err := NewClient(reader, WithScripts(profileContactTestScripts{Registry: scripts.DefaultRegistry()}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestProfileContactInfoReadsAndMapsFields(t *testing.T) {
	var requestedURL, expression string
	reader := readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"found": true,
			"slug": "jane-doe",
			"profile_url": "https://www.linkedin.com/in/jane-doe/",
			"email": "jane@example.com",
			"phone": "+1 555-0142 (Work)",
			"im": "janedoe (Signal)",
			"address": "123 Market St, San Francisco, CA",
			"birthday": "March 15",
			"connected_since": "January 12, 2022",
			"websites": [{"url": "https://janedoe.dev/", "label": "Personal"}],
			"handles": ["@janedoe"],
			"sections": [{"heading": "Email", "items": [{"text": "jane@example.com"}]}]
		}`), nil
	})
	client := mustNewProfileContactClient(t, reader)
	got, err := client.ProfileContactInfo(context.Background(), "jane-doe")
	if err != nil {
		t.Fatal(err)
	}
	wantURL := defaultBaseURL + "/in/jane-doe/overlay/contact-info/"
	if requestedURL != wantURL {
		t.Fatalf("requested URL = %q, want %q", requestedURL, wantURL)
	}
	if !strings.Contains(expression, "pv-contact-info") {
		t.Fatalf("expected profile_contact.js expression, got %q", expression)
	}
	if got.Slug != "jane-doe" || got.URL != wantURL ||
		got.ProfileURL != "https://www.linkedin.com/in/jane-doe/" ||
		got.Email != "jane@example.com" ||
		got.Phone != "+1 555-0142 (Work)" ||
		got.IM != "janedoe (Signal)" ||
		got.Address != "123 Market St, San Francisco, CA" ||
		got.Birthday != "March 15" ||
		got.ConnectedSince != "January 12, 2022" ||
		len(got.Websites) != 1 || got.Websites[0].Label != "Personal" ||
		len(got.Handles) != 1 || got.Handles[0] != "@janedoe" ||
		len(got.Sections) != 1 || got.Sections[0].Heading != "Email" {
		t.Fatalf("unexpected ProfileContactInfo: %+v", got)
	}
}

func TestProfileContactInfoNotFound(t *testing.T) {
	client := mustNewProfileContactClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"found": false}`), nil
	}))
	_, err := client.ProfileContactInfo(context.Background(), "missing-person")
	if !errors.Is(err, ErrProfileNotFound) {
		t.Fatalf("err = %v, want ErrProfileNotFound", err)
	}
}

func TestProfileContactInfoRejectsInvalidSlugBeforeNavigation(t *testing.T) {
	navigated := false
	client := mustNewProfileContactClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))
	_, err := client.ProfileContactInfo(context.Background(), "bad/slug")
	if !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
	if navigated {
		t.Fatal("invalid slug must not navigate")
	}
}

func TestProfileContactInfoRejectsContractViolations(t *testing.T) {
	cases := []string{
		`null`,
		`{}`,
		`{"found": true, "slug": "other-person"}`,
		`{"found": true, "profile_url": "javascript:alert(1)"}`,
		`{"found": true, "websites": [{"url": "ftp://example.com"}]}`,
		`{"found": true, "handles": [""]}`,
		`{"found": true, "sections": [{"heading": "", "items": [{"text": "x"}]}]}`,
		`{"found": true, "sections": [{"heading": "Website", "items": [{"text": "x", "url": "javascript:alert(1)"}]}]}`,
	}
	for _, payload := range cases {
		client := mustNewProfileContactClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := client.ProfileContactInfo(context.Background(), "jane-doe"); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("payload %s: err = %v, want ErrUpstreamContract", payload, err)
		}
	}
}

func TestProfileContactInfoRequiresInitializedClient(t *testing.T) {
	var nilClient *Client
	if _, err := nilClient.ProfileContactInfo(context.Background(), "jane-doe"); err == nil {
		t.Fatal("expected error on nil client")
	}
	uninit := &Client{}
	if _, err := uninit.ProfileContactInfo(context.Background(), "jane-doe"); err == nil {
		t.Fatal("expected error on uninitialized client")
	}
}
