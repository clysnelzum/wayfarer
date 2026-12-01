package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type socialSurfacesTestService struct {
	Service
	called    bool
	limit     int
	direction string
	slug      string

	notificationsRes linkedin.NotificationsResult
	connectionsRes   linkedin.ConnectionsResult
	invitationsRes   linkedin.InvitationsResult
	conversationsRes linkedin.ConversationsResult
	schoolRes        linkedin.School
	err              error
}

func (s *socialSurfacesTestService) Notifications(_ context.Context, limit int) (linkedin.NotificationsResult, error) {
	s.called = true
	s.limit = limit
	return s.notificationsRes, s.err
}

func (s *socialSurfacesTestService) Connections(_ context.Context, limit int) (linkedin.ConnectionsResult, error) {
	s.called = true
	s.limit = limit
	return s.connectionsRes, s.err
}

func (s *socialSurfacesTestService) Invitations(_ context.Context, direction string, limit int) (linkedin.InvitationsResult, error) {
	s.called = true
	s.direction = direction
	s.limit = limit
	return s.invitationsRes, s.err
}

func (s *socialSurfacesTestService) Conversations(_ context.Context, limit int) (linkedin.ConversationsResult, error) {
	s.called = true
	s.limit = limit
	return s.conversationsRes, s.err
}

func (s *socialSurfacesTestService) School(_ context.Context, slug string) (linkedin.School, error) {
	s.called = true
	s.slug = slug
	return s.schoolRes, s.err
}

func newSocialSurfacesTestMux(svc Service) *http.ServeMux {
	h := &handler{
		service: svc,
		logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/v1/notifications", h.handleNotifications)
	mux.HandleFunc("/v1/network/connections", h.handleConnections)
	mux.HandleFunc("/v1/network/invitations", h.handleInvitations)
	mux.HandleFunc("/v1/messaging/conversations", h.handleConversations)
	mux.HandleFunc("/v1/schools/{slug}", h.handleSchool)
	return mux
}

func TestSocialSurfacesHTTPRoutes(t *testing.T) {
	t.Run("notifications", func(t *testing.T) {
		svc := &socialSurfacesTestService{
			notificationsRes: linkedin.NotificationsResult{
				Items: []linkedin.NotificationItem{{ID: "n1", Text: "Comment", Unread: true}},
			},
		}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/notifications?limit=12", nil))
		if rec.Code != http.StatusOK || !svc.called || svc.limit != 12 {
			t.Fatalf("status=%d called=%t limit=%d body=%s", rec.Code, svc.called, svc.limit, rec.Body.String())
		}
		var got linkedin.NotificationsResult
		if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if len(got.Items) != 1 || got.Items[0].ID != "n1" || !got.Items[0].Unread {
			t.Fatalf("unexpected response: %+v", got)
		}
	})

	t.Run("connections", func(t *testing.T) {
		svc := &socialSurfacesTestService{
			connectionsRes: linkedin.ConnectionsResult{
				Items: []linkedin.ConnectionItem{{Slug: "ada-lovelace", Name: "Ada Lovelace", ProfileURL: "https://www.linkedin.com/in/ada-lovelace/"}},
			},
		}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/network/connections", nil))
		if rec.Code != http.StatusOK || !svc.called || svc.limit != 0 {
			t.Fatalf("status=%d called=%t limit=%d body=%s", rec.Code, svc.called, svc.limit, rec.Body.String())
		}
	})

	t.Run("invitations", func(t *testing.T) {
		svc := &socialSurfacesTestService{
			invitationsRes: linkedin.InvitationsResult{
				Direction: "sent",
				Items:     []linkedin.InvitationItem{{ID: "inv1", Name: "Linus Torvalds"}},
			},
		}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/network/invitations?direction=sent&limit=5", nil))
		if rec.Code != http.StatusOK || !svc.called || svc.direction != "sent" || svc.limit != 5 {
			t.Fatalf("status=%d called=%t dir=%q limit=%d body=%s", rec.Code, svc.called, svc.direction, svc.limit, rec.Body.String())
		}

		// Default direction
		svc2 := &socialSurfacesTestService{invitationsRes: linkedin.InvitationsResult{Direction: "received", Items: []linkedin.InvitationItem{}, Empty: true}}
		rec2 := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc2).ServeHTTP(rec2, httptest.NewRequest(http.MethodGet, "/v1/network/invitations", nil))
		if rec2.Code != http.StatusOK || !svc2.called || svc2.direction != "received" || svc2.limit != 0 {
			t.Fatalf("default invitations: status=%d called=%t dir=%q limit=%d", rec2.Code, svc2.called, svc2.direction, svc2.limit)
		}
	})

	t.Run("conversations", func(t *testing.T) {
		svc := &socialSurfacesTestService{
			conversationsRes: linkedin.ConversationsResult{
				Items: []linkedin.ConversationItem{{ID: "c1", Participants: "Jane Doe", Unread: true}},
			},
		}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/messaging/conversations?limit=50", nil))
		if rec.Code != http.StatusOK || !svc.called || svc.limit != 50 {
			t.Fatalf("status=%d called=%t limit=%d body=%s", rec.Code, svc.called, svc.limit, rec.Body.String())
		}
	})

	t.Run("school", func(t *testing.T) {
		svc := &socialSurfacesTestService{
			schoolRes: linkedin.School{
				Slug: "stanford-university",
				URL:  "https://www.linkedin.com/school/stanford-university/",
				Name: "Stanford University",
			},
		}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/schools/stanford-university", nil))
		if rec.Code != http.StatusOK || !svc.called || svc.slug != "stanford-university" {
			t.Fatalf("status=%d called=%t slug=%q body=%s", rec.Code, svc.called, svc.slug, rec.Body.String())
		}
	})
}

func TestSocialSurfacesHTTPValidationAndErrors(t *testing.T) {
	cases := []struct {
		method string
		target string
		status int
	}{
		{http.MethodPost, "/v1/notifications", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/network/connections", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/network/invitations", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/messaging/conversations", http.StatusMethodNotAllowed},
		{http.MethodPost, "/v1/schools/stanford-university", http.StatusMethodNotAllowed},
		{http.MethodGet, "/v1/notifications?limit=0", http.StatusBadRequest},
		{http.MethodGet, "/v1/notifications?limit=51", http.StatusBadRequest},
		{http.MethodGet, "/v1/notifications?limit=1&limit=2", http.StatusBadRequest},
		{http.MethodGet, "/v1/notifications?unused=1", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/connections?limit=abc", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/connections?foo=bar", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/invitations?direction=archived", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/invitations?direction=", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/invitations?direction=sent&direction=received", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/invitations?limit=99", http.StatusBadRequest},
		{http.MethodGet, "/v1/network/invitations?extra=1", http.StatusBadRequest},
		{http.MethodGet, "/v1/messaging/conversations?limit=", http.StatusBadRequest},
		{http.MethodGet, "/v1/messaging/conversations?limit=51", http.StatusBadRequest},
		{http.MethodGet, "/v1/schools/-bad", http.StatusBadRequest},
		{http.MethodGet, "/v1/schools/stanford-university?unused=1", http.StatusBadRequest},
	}

	for _, tc := range cases {
		svc := &socialSurfacesTestService{}
		rec := httptest.NewRecorder()
		newSocialSurfacesTestMux(svc).ServeHTTP(rec, httptest.NewRequest(tc.method, tc.target, nil))
		if rec.Code != tc.status {
			t.Errorf("%s %s: status=%d, want %d (body=%s)", tc.method, tc.target, rec.Code, tc.status, rec.Body.String())
		}
		if svc.called {
			t.Errorf("%s %s: invalid request reached service", tc.method, tc.target)
		}
	}

	// ErrSchoolNotFound -> 404 school_not_found
	notFoundSvc := &socialSurfacesTestService{err: linkedin.ErrSchoolNotFound}
	rec := httptest.NewRecorder()
	newSocialSurfacesTestMux(notFoundSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/schools/missing-school", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("school not found status=%d, want 404 (body=%s)", rec.Code, rec.Body.String())
	}
	var errResp errorResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &errResp); err != nil {
		t.Fatal(err)
	}
	if errResp.Error.Code != "school_not_found" {
		t.Fatalf("error code = %q, want school_not_found", errResp.Error.Code)
	}

	// Unavailable when service doesn't implement socialSurfacesReader
	var plainSvc stub
	for _, target := range []string{
		"/v1/notifications",
		"/v1/network/connections",
		"/v1/network/invitations",
		"/v1/messaging/conversations",
		"/v1/schools/stanford-university",
	} {
		rec = httptest.NewRecorder()
		newSocialSurfacesTestMux(&plainSvc).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, target, nil))
		if rec.Code != http.StatusServiceUnavailable {
			t.Errorf("%s unavailable status=%d, want 503", target, rec.Code)
		}
	}
}
