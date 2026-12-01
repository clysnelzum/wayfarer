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

type socialSurfacesTestScripts struct {
	*scripts.Registry
}

func (s socialSurfacesTestScripts) Build(id scripts.ScriptID, args ...any) (scripts.Invocation, error) {
	var filename string
	switch id {
	case scriptNotifications:
		filename = "notifications.js"
	case scriptNetwork:
		filename = "network.js"
	case scriptMessaging:
		filename = "messaging.js"
	case scriptSchool:
		filename = "school.js"
	default:
		return s.Registry.Build(id, args...)
	}

	src, err := fs.ReadFile(scripts.FS, filename)
	if err != nil {
		return scripts.Invocation{}, err
	}
	if len(args) == 0 {
		return scripts.Invocation{ID: id, Expression: string(src)}, nil
	}
	encoded, err := json.Marshal(args[0])
	if err != nil {
		return scripts.Invocation{}, err
	}
	return scripts.Invocation{
		ID:         id,
		Expression: "() => (" + string(src) + ")(" + string(encoded) + ")",
	}, nil
}

func mustNewSocialSurfacesClient(t *testing.T, reader Reader) *Client {
	t.Helper()
	client, err := NewClient(reader, WithScripts(socialSurfacesTestScripts{Registry: scripts.DefaultRegistry()}))
	if err != nil {
		t.Fatal(err)
	}
	return client
}

func TestNotificationsReadsMapsAndValidates(t *testing.T) {
	var requestedURL, expression string
	client := mustNewSocialSurfacesClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"items": [{
				"id": "nt_1",
				"text": "Jane commented on your post",
				"url": "https://www.linkedin.com/feed/update/urn:li:activity:1/",
				"time_label": "2h",
				"unread": true
			}]
		}`), nil
	}))

	got, err := client.Notifications(context.Background(), 15)
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/notifications/" {
		t.Fatalf("requestedURL = %q", requestedURL)
	}
	if !strings.Contains(expression, `lazy-column`) || !strings.Contains(expression, `{"limit":15}`) {
		t.Fatalf("unexpected expression: %q", expression)
	}
	if len(got.Items) != 1 || got.Items[0].ID != "nt_1" || !got.Items[0].Unread || got.Items[0].TimeLabel != "2h" {
		t.Fatalf("unexpected NotificationsResult: %+v", got)
	}

	// Empty state
	emptyClient := mustNewSocialSurfacesClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"items": [], "empty": true}`), nil
	}))
	emptyRes, err := emptyClient.Notifications(context.Background(), 0)
	if err != nil || !emptyRes.Empty || len(emptyRes.Items) != 0 {
		t.Fatalf("unexpected empty result: %+v, err=%v", emptyRes, err)
	}
}

func TestConnectionsReadsMapsAndValidates(t *testing.T) {
	var requestedURL, expression string
	client := mustNewSocialSurfacesClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"items": [{
				"slug": "ada-lovelace",
				"name": "Ada Lovelace",
				"headline": "Mathematician",
				"connected_label": "Connected on May 1, 2024",
				"profile_url": "https://www.linkedin.com/in/ada-lovelace/"
			}]
		}`), nil
	}))

	got, err := client.Connections(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/mynetwork/invite-connect/connections/" {
		t.Fatalf("requestedURL = %q", requestedURL)
	}
	if !strings.Contains(expression, `ConnectionCard_`) || !strings.Contains(expression, `"mode":"connections"`) || !strings.Contains(expression, `"limit":20`) {
		t.Fatalf("unexpected expression: %q", expression)
	}
	if len(got.Items) != 1 || got.Items[0].Slug != "ada-lovelace" || got.Items[0].Name != "Ada Lovelace" {
		t.Fatalf("unexpected ConnectionsResult: %+v", got)
	}
}

func TestInvitationsReadsMapsAndValidatesDirection(t *testing.T) {
	var requestedURL, expression string
	client := mustNewSocialSurfacesClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"items": [{
				"id": "inv-1",
				"slug": "linus-torvalds",
				"name": "Linus Torvalds",
				"headline": "Creator of Linux",
				"message": "Hello!",
				"sent_label": "Sent 3d ago",
				"profile_url": "https://www.linkedin.com/in/linus-torvalds/"
			}]
		}`), nil
	}))

	got, err := client.Invitations(context.Background(), "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/mynetwork/invitation-manager/received/" {
		t.Fatalf("default direction URL = %q", requestedURL)
	}
	if got.Direction != "received" || len(got.Items) != 1 || got.Items[0].Message != "Hello!" {
		t.Fatalf("unexpected InvitationsResult: %+v", got)
	}
	if !strings.Contains(expression, `invitation_manager_row_`) || !strings.Contains(expression, `"mode":"invitations"`) {
		t.Fatalf("unexpected expression: %q", expression)
	}

	gotSent, err := client.Invitations(context.Background(), "sent", 5)
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/mynetwork/invitation-manager/sent/" || gotSent.Direction != "sent" {
		t.Fatalf("sent URL=%q, dir=%q", requestedURL, gotSent.Direction)
	}

	if _, err := client.Invitations(context.Background(), "archived", 5); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("err = %v, want ErrInvalidInput", err)
	}
}

func TestConversationsReadsMapsAndValidates(t *testing.T) {
	var requestedURL, expression string
	client := mustNewSocialSurfacesClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"items": [{
				"id": "urn:li:msg_conversation:101",
				"participants": "Jane Doe",
				"timestamp_label": "10:30 AM",
				"snippet": "See you tomorrow",
				"unread": true
			}]
		}`), nil
	}))

	got, err := client.Conversations(context.Background(), 25)
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/messaging/" {
		t.Fatalf("requestedURL = %q", requestedURL)
	}
	if !strings.Contains(expression, `msg-conversation-listitem`) || !strings.Contains(expression, `{"limit":25}`) {
		t.Fatalf("unexpected expression: %q", expression)
	}
	if len(got.Items) != 1 || got.Items[0].ID != "urn:li:msg_conversation:101" || !got.Items[0].Unread {
		t.Fatalf("unexpected ConversationsResult: %+v", got)
	}
}

func TestSchoolReadsMapsAndNotFound(t *testing.T) {
	var requestedURL, expression string
	client := mustNewSocialSurfacesClient(t, readerFunc(func(_ context.Context, pageURL, expr string) (json.RawMessage, error) {
		requestedURL, expression = pageURL, expr
		return json.RawMessage(`{
			"found": true,
			"slug": "stanford-university",
			"url": "https://www.linkedin.com/school/stanford-university/",
			"name": "Stanford University",
			"tagline": "A place for learning",
			"website": "https://www.stanford.edu/",
			"industry": "Higher Education",
			"size": "10,001+ employees",
			"headquarters": "Stanford, CA",
			"founded": "1885",
			"specialties": "Education, Research",
			"alumni_count": 245120,
			"followers_label": "1,500,000 followers",
			"description": "Private research university.",
			"logo_url": "https://media.licdn.com/dms/image/logo.png"
		}`), nil
	}))

	got, err := client.School(context.Background(), "stanford-university")
	if err != nil {
		t.Fatal(err)
	}
	if requestedURL != defaultBaseURL+"/school/stanford-university/about/" {
		t.Fatalf("requestedURL = %q", requestedURL)
	}
	if !strings.Contains(expression, `org-top-card`) {
		t.Fatalf("unexpected school expression: %q", expression)
	}
	if got.Name != "Stanford University" || got.AlumniCount == nil || *got.AlumniCount != 245120 || got.Website != "https://www.stanford.edu/" {
		t.Fatalf("unexpected School: %+v", got)
	}

	notFoundClient := mustNewSocialSurfacesClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		return json.RawMessage(`{"found": false}`), nil
	}))
	if _, err := notFoundClient.School(context.Background(), "missing-school"); !errors.Is(err, ErrSchoolNotFound) {
		t.Fatalf("err = %v, want ErrSchoolNotFound", err)
	}
}

func TestSocialSurfacesInputAndContractValidation(t *testing.T) {
	navigated := false
	client := mustNewSocialSurfacesClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
		navigated = true
		return nil, nil
	}))

	if _, err := client.Notifications(context.Background(), -1); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Notifications(-1): err = %v, want ErrInvalidInput", err)
	}
	if _, err := client.Connections(context.Background(), 51); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Connections(51): err = %v, want ErrInvalidInput", err)
	}
	if _, err := client.Invitations(context.Background(), "bad", 10); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Invitations(bad): err = %v, want ErrInvalidInput", err)
	}
	if _, err := client.Conversations(context.Background(), 51); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("Conversations(51): err = %v, want ErrInvalidInput", err)
	}
	if _, err := client.School(context.Background(), "bad/slug"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("School(bad/slug): err = %v, want ErrInvalidInput", err)
	}
	if navigated {
		t.Fatal("invalid inputs must not navigate")
	}

	// Contract violations
	badNotifications := []string{
		`null`,
		`{}`,
		`{"items": []}`,
		`{"items": [{"id": "1", "text": "x"}], "empty": true}`,
		`{"items": [{"id": "1", "text": "x"}, {"id": "2", "text": "y"}]}`,
		`{"items": [{"id": "1", "text": "x", "url": "javascript:alert(1)"}]}`,
		`{"items": [{"id": "1", "text": "x"}, {"id": "1", "text": "y"}]}`,
	}
	for _, payload := range badNotifications {
		c := mustNewSocialSurfacesClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := c.Notifications(context.Background(), 1); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("Notifications(%s): err = %v, want ErrUpstreamContract", payload, err)
		}
	}

	badSchool := []string{
		`null`,
		`{}`,
		`{"found": true, "slug": "other", "name": "Other"}`,
		`{"found": true, "slug": "stanford-university", "name": ""}`,
		`{"found": true, "slug": "stanford-university", "name": "Stanford", "website": "ftp://stanford.edu"}`,
		`{"found": true, "slug": "stanford-university", "name": "Stanford", "alumni_count": -5}`,
	}
	for _, payload := range badSchool {
		c := mustNewSocialSurfacesClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(payload), nil
		}))
		if _, err := c.School(context.Background(), "stanford-university"); !errors.Is(err, ErrUpstreamContract) {
			t.Errorf("School(%s): err = %v, want ErrUpstreamContract", payload, err)
		}
	}

	// Nil / uninitialized client
	var nilClient *Client
	if _, err := nilClient.Notifications(context.Background(), 5); err == nil {
		t.Fatal("expected error on nil client")
	}
	uninit := &Client{}
	if _, err := uninit.School(context.Background(), "mit"); err == nil {
		t.Fatal("expected error on uninitialized client")
	}
}
