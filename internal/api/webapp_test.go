package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/clysnelzum/wayfarer/docs"
	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type webappAuthStub struct {
	openAPIStub
	loginCalls      int
	forceLoginCalls int
	validateCalls   int
	validateErr     error
}

func (s *webappAuthStub) Login(ctx context.Context) (linkedin.ViewerSession, error) {
	s.loginCalls++
	return s.openAPIStub.Login(ctx)
}

func (s *webappAuthStub) ForceLogin(ctx context.Context) (linkedin.ViewerSession, error) {
	s.forceLoginCalls++
	return s.openAPIStub.Login(ctx)
}

func (s *webappAuthStub) ValidateSession(ctx context.Context) (linkedin.ViewerSession, error) {
	s.validateCalls++
	if s.validateErr != nil {
		return linkedin.ViewerSession{}, s.validateErr
	}
	return s.openAPIStub.ValidateSession(ctx)
}

func TestCORS(t *testing.T) {
	h, err := NewHandler("", &webappAuthStub{}, WithAllowPublic(true))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("loopback origins allowed and preflight returns 204", func(t *testing.T) {
		loopbackOrigins := []string{
			"http://localhost",
			"http://localhost:3000",
			"http://127.0.0.1",
			"http://127.0.0.1:8765",
			"http://[::1]:5173",
		}
		for _, origin := range loopbackOrigins {
			req := httptest.NewRequest(http.MethodOptions, "/v1/me", nil)
			req.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusNoContent {
				t.Fatalf("origin %q OPTIONS: got %d, want 204", origin, w.Code)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != origin {
				t.Fatalf("origin %q: Allow-Origin=%q, want %q", origin, got, origin)
			}
			if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
				t.Fatalf("origin %q: Allow-Credentials=%q, want true", origin, got)
			}
			if got := w.Header().Get("Access-Control-Allow-Methods"); got != "GET, POST, OPTIONS" {
				t.Fatalf("origin %q: Allow-Methods=%q", origin, got)
			}
			if got := w.Header().Get("Access-Control-Allow-Headers"); got != "Authorization, Content-Type" {
				t.Fatalf("origin %q: Allow-Headers=%q", origin, got)
			}
			if got := w.Header().Get("Vary"); got != "Origin" {
				t.Fatalf("origin %q: Vary=%q, want Origin", origin, got)
			}
		}
	})

	t.Run("cors headers set on 401 responses for allowed origin", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		req.Header.Set("Origin", "http://localhost:3000")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code != http.StatusUnauthorized {
			t.Fatalf("got %d, want 401", w.Code)
		}
		if got := w.Header().Get("Access-Control-Allow-Origin"); got != "http://localhost:3000" {
			t.Fatalf("Allow-Origin=%q, want http://localhost:3000", got)
		}
		if got := w.Header().Get("Access-Control-Allow-Credentials"); got != "true" {
			t.Fatalf("Allow-Credentials=%q, want true", got)
		}
	})

	t.Run("non-loopback origins rejected", func(t *testing.T) {
		rejectedOrigins := []string{
			"https://evil.com",
			"http://evil.com",
			"http://localhost.evil.com",
			"https://localhost:3000",
			"http://localhost:3000/path",
			"http://localhost:",
			"null",
		}
		for _, origin := range rejectedOrigins {
			req := httptest.NewRequest(http.MethodOptions, "/v1/jobs", nil)
			req.Header.Set("Origin", origin)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code == http.StatusNoContent {
				t.Fatalf("origin %q OPTIONS unexpectedly returned 204", origin)
			}
			if got := w.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("origin %q unexpectedly received Allow-Origin=%q", origin, got)
			}

			getReq := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
			getReq.Header.Set("Origin", origin)
			getW := httptest.NewRecorder()
			h.ServeHTTP(getW, getReq)
			if got := getW.Header().Get("Access-Control-Allow-Origin"); got != "" {
				t.Fatalf("origin %q GET unexpectedly received Allow-Origin=%q", origin, got)
			}
		}
	})

	t.Run("explicit CORS origins override loopback default and wildcard reflects origin", func(t *testing.T) {
		customH, err := NewHandler("", &webappAuthStub{}, WithAllowPublic(true), WithCORSOrigins([]string{"https://app.example.com"}))
		if err != nil {
			t.Fatal(err)
		}
		allowReq := httptest.NewRequest(http.MethodOptions, "/v1/jobs", nil)
		allowReq.Header.Set("Origin", "https://app.example.com")
		allowW := httptest.NewRecorder()
		customH.ServeHTTP(allowW, allowReq)
		if allowW.Code != http.StatusNoContent || allowW.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
			t.Fatalf("expected custom origin allowed, got code=%d header=%q", allowW.Code, allowW.Header().Get("Access-Control-Allow-Origin"))
		}

		denyReq := httptest.NewRequest(http.MethodOptions, "/v1/jobs", nil)
		denyReq.Header.Set("Origin", "http://localhost:3000")
		denyW := httptest.NewRecorder()
		customH.ServeHTTP(denyW, denyReq)
		if denyW.Header().Get("Access-Control-Allow-Origin") != "" {
			t.Fatalf("expected loopback rejected when explicit origins configured, got %q", denyW.Header().Get("Access-Control-Allow-Origin"))
		}

		wildH, err := NewHandler("", &webappAuthStub{}, WithAllowPublic(true), WithCORSOrigins([]string{"*"}))
		if err != nil {
			t.Fatal(err)
		}
		wildReq := httptest.NewRequest(http.MethodOptions, "/v1/jobs", nil)
		wildReq.Header.Set("Origin", "https://any.example.com")
		wildW := httptest.NewRecorder()
		wildH.ServeHTTP(wildW, wildReq)
		if wildW.Code != http.StatusNoContent || wildW.Header().Get("Access-Control-Allow-Origin") != "https://any.example.com" {
			t.Fatalf("wildcard should reflect origin, got code=%d origin=%q", wildW.Code, wildW.Header().Get("Access-Control-Allow-Origin"))
		}
	})
}

func TestDualModePublicAndPrivateRoutes(t *testing.T) {
	h, err := NewHandler("", &webappAuthStub{}, WithAllowPublic(true))
	if err != nil {
		t.Fatal(err)
	}

	publicPaths := []string{
		"/healthz",
		"/v1/openapi.json",
		"/v1/auth/login",
		"/v1/auth/callback",
		"/v1/jobs?q=Go",
		"/v1/jobs/locations?q=Buenos+Aires",
		"/v1/jobs/companies?q=Microsoft",
		"/v1/jobs/42",
		"/v1/search/people?q=alice",
		"/v1/search/companies?q=acme",
		"/v1/search/posts?q=golang",
		"/v1/search/schools?q=mit",
		"/v1/search/groups?q=golang",
		"/v1/search/events?q=gophercon",
		"/v1/search/all?q=golang",
		"/v1/profiles/alice",
		"/v1/profiles/alice/details/experience",
		"/v1/profiles/alice/posts",
		"/v1/companies/acme",
		"/v1/companies/acme/jobs",
		"/v1/companies/acme/people",
		"/v1/companies/acme/posts",
		"/v1/schools/mit",
		"/v1/posts/7123456789",
		"/v1/posts/7123456789/comments",
	}
	for _, path := range publicPaths {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("public GET %s: got %d (%s), want 200", path, w.Code, w.Body)
		}
	}

	// Providing an invalid token on a public route must still be rejected.
	badTokReq := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	badTokReq.Header.Set("Authorization", "Bearer invalid-token")
	badTokW := httptest.NewRecorder()
	h.ServeHTTP(badTokW, badTokReq)
	if badTokW.Code != http.StatusUnauthorized {
		t.Fatalf("invalid token on public route: got %d, want 401", badTokW.Code)
	}

	// Empty Bearer token must never authenticate even when static token is "".
	emptyTokReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	emptyTokReq.Header.Set("Authorization", "Bearer ")
	emptyTokW := httptest.NewRecorder()
	h.ServeHTTP(emptyTokW, emptyTokReq)
	if emptyTokW.Code != http.StatusUnauthorized {
		t.Fatalf("empty bearer token: got %d, want 401", emptyTokW.Code)
	}

	privateRoutes := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/v1/me"},
		{http.MethodGet, "/v1/feed"},
		{http.MethodGet, "/v1/jobs/tracker"},
		{http.MethodGet, "/v1/notifications"},
		{http.MethodGet, "/v1/network/connections"},
		{http.MethodGet, "/v1/network/invitations"},
		{http.MethodGet, "/v1/messaging/conversations"},
		{http.MethodGet, "/v1/profiles/alice/contact-info"},
		{http.MethodGet, "/v1/auth/status"},
		{http.MethodPost, "/v1/auth/logout"},
	}
	for _, route := range privateRoutes {
		req := httptest.NewRequest(route.method, route.path, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusUnauthorized {
			t.Fatalf("private %s %s: got %d (%s), want 401", route.method, route.path, w.Code, w.Body)
		}
		var errResp struct {
			Error struct {
				Code     string `json:"code"`
				Message  string `json:"message"`
				LoginURL string `json:"login_url"`
			} `json:"error"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil {
			t.Fatalf("private %s %s: invalid error json: %v", route.method, route.path, err)
		}
		if errResp.Error.Code != "unauthorized" || errResp.Error.LoginURL != "/v1/auth/login" {
			t.Fatalf("private %s %s: unexpected error payload %+v", route.method, route.path, errResp.Error)
		}
	}
}

func TestSessionCookieAuthAndLogout(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	svc := &webappAuthStub{}
	h, err := NewHandler("", svc, WithAllowPublic(true), WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	loginReq := httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil)
	loginW := httptest.NewRecorder()
	h.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login: got %d (%s)", loginW.Code, loginW.Body)
	}

	var sessionCookie *http.Cookie
	for _, c := range loginW.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil {
		t.Fatal("expected wayfarer_session cookie to be set on /v1/auth/login")
	}
	if !sessionCookie.HttpOnly || sessionCookie.SameSite != http.SameSiteLaxMode || sessionCookie.Path != "/" || sessionCookie.MaxAge != 86400 {
		t.Fatalf("unexpected cookie attributes: %+v", sessionCookie)
	}

	// Private routes accept wayfarer_session cookie.
	for _, path := range []string{"/v1/me", "/v1/feed", "/v1/jobs/tracker", "/v1/notifications", "/v1/network/connections", "/v1/messaging/conversations", "/v1/profiles/alice/contact-info", "/v1/auth/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.AddCookie(sessionCookie)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("cookie GET %s: got %d (%s), want 200", path, w.Code, w.Body)
		}
	}

	// Revalidation failure via cookie returns 401 session_invalid with login_url.
	now = now.Add(6 * time.Minute)
	svc.validateErr = linkedin.ErrAuthRequired
	expiredReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	expiredReq.AddCookie(sessionCookie)
	expiredW := httptest.NewRecorder()
	h.ServeHTTP(expiredW, expiredReq)
	if expiredW.Code != http.StatusUnauthorized {
		t.Fatalf("expired session cookie: got %d, want 401", expiredW.Code)
	}
	var expiredErr struct {
		Error struct {
			Code     string `json:"code"`
			LoginURL string `json:"login_url"`
		} `json:"error"`
	}
	_ = json.Unmarshal(expiredW.Body.Bytes(), &expiredErr)
	if expiredErr.Error.Code != "session_invalid" || expiredErr.Error.LoginURL != "/v1/auth/login" {
		t.Fatalf("unexpected session_invalid payload: %+v", expiredErr.Error)
	}

	// Re-login and test POST /v1/auth/logout clears cookie and revokes token.
	svc.validateErr = nil
	loginW2 := httptest.NewRecorder()
	h.ServeHTTP(loginW2, httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil))
	cookie2 := loginW2.Result().Cookies()[0]

	logoutReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	logoutReq.AddCookie(cookie2)
	logoutW := httptest.NewRecorder()
	h.ServeHTTP(logoutW, logoutReq)
	if logoutW.Code != http.StatusOK {
		t.Fatalf("logout: got %d (%s)", logoutW.Code, logoutW.Body)
	}

	var clearedCookie *http.Cookie
	for _, c := range logoutW.Result().Cookies() {
		if c.Name == sessionCookieName {
			clearedCookie = c
			break
		}
	}
	if clearedCookie == nil || clearedCookie.MaxAge != -1 || clearedCookie.Value != "" {
		t.Fatalf("expected cleared wayfarer_session cookie on logout, got %+v", clearedCookie)
	}

	afterReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	afterReq.AddCookie(cookie2)
	afterW := httptest.NewRecorder()
	h.ServeHTTP(afterW, afterReq)
	if afterW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d", afterW.Code)
	}
}

func TestAuthLoginReturnToAndForceLogin(t *testing.T) {
	svc := &webappAuthStub{}
	h, err := NewHandler("", svc, WithAllowPublic(true))
	if err != nil {
		t.Fatal(err)
	}

	t.Run("valid return_to redirects with fragment token and sets cookie", func(t *testing.T) {
		for _, target := range []string{
			"http://localhost:3000/cb",
			"http://127.0.0.1:8080/auth/done",
			"http://[::1]:5173/callback",
		} {
			req := httptest.NewRequest(http.MethodGet, "/v1/auth/login?return_to="+url.QueryEscape(target), nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusFound {
				t.Fatalf("return_to=%s: got %d (%s), want 302", target, w.Code, w.Body)
			}
			loc := w.Header().Get("Location")
			prefix := target + "#token=" + authTokenPrefix
			if !strings.HasPrefix(loc, prefix) {
				t.Fatalf("return_to=%s: unexpected Location %q", target, loc)
			}
			cookies := w.Result().Cookies()
			if len(cookies) == 0 || cookies[0].Name != sessionCookieName {
				t.Fatalf("return_to=%s: expected session cookie", target)
			}
		}
	})

	t.Run("callback also supports return_to and sets cookie", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/v1/auth/callback?return_to="+url.QueryEscape("http://localhost:3000/cb"), nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code != http.StatusFound {
			t.Fatalf("callback return_to: got %d (%s), want 302", w.Code, w.Body)
		}
		if loc := w.Header().Get("Location"); !strings.HasPrefix(loc, "http://localhost:3000/cb#token="+authTokenPrefix) {
			t.Fatalf("unexpected callback Location %q", loc)
		}
		if cookies := w.Result().Cookies(); len(cookies) == 0 || cookies[0].Name != sessionCookieName {
			t.Fatal("expected session cookie on callback")
		}
	})

	t.Run("invalid non-loopback return_to rejected with 400 invalid_query", func(t *testing.T) {
		badTargets := []string{
			"https://evil.com",
			"http://evil.com/cb",
			"http://localhost.evil.com/cb",
			"https://localhost:3000/cb",
			"http://localhost@evil.com/cb",
			"http://localhost:3000/cb#existing",
			"//localhost:3000/cb",
		}
		for _, target := range badTargets {
			beforeCalls := svc.loginCalls
			req := httptest.NewRequest(http.MethodGet, "/v1/auth/login?return_to="+url.QueryEscape(target), nil)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, req)

			if w.Code != http.StatusBadRequest {
				t.Fatalf("bad return_to=%s: got %d, want 400", target, w.Code)
			}
			var errResp errorResponse
			if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil || errResp.Error.Code != "invalid_query" {
				t.Fatalf("bad return_to=%s: expected invalid_query, got %s", target, w.Body)
			}
			if svc.loginCalls != beforeCalls {
				t.Fatalf("bad return_to=%s should not invoke Login", target)
			}

			cbReq := httptest.NewRequest(http.MethodGet, "/v1/auth/callback?return_to="+url.QueryEscape(target), nil)
			cbW := httptest.NewRecorder()
			h.ServeHTTP(cbW, cbReq)
			if cbW.Code != http.StatusBadRequest {
				t.Fatalf("callback bad return_to=%s: got %d, want 400", target, cbW.Code)
			}
		}
	})

	t.Run("force_login invokes ForceLogin instead of Login", func(t *testing.T) {
		beforeLogin := svc.loginCalls
		beforeForce := svc.forceLoginCalls

		req := httptest.NewRequest(http.MethodGet, "/v1/auth/login?force_login=true", nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code != http.StatusOK {
			t.Fatalf("force_login=true: got %d (%s)", w.Code, w.Body)
		}
		if svc.forceLoginCalls != beforeForce+1 || svc.loginCalls != beforeLogin {
			t.Fatalf("expected ForceLogin called once, force=%d login=%d", svc.forceLoginCalls, svc.loginCalls)
		}

		req2 := httptest.NewRequest(http.MethodGet, "/v1/auth/login?force_login=1&return_to="+url.QueryEscape("http://localhost:3000/cb"), nil)
		w2 := httptest.NewRecorder()
		h.ServeHTTP(w2, req2)
		if w2.Code != http.StatusFound || svc.forceLoginCalls != beforeForce+2 {
			t.Fatalf("force_login=1 with return_to: got %d force=%d", w2.Code, svc.forceLoginCalls)
		}
	})
}

func TestOpenAPISpecEndpoint(t *testing.T) {
	h, err := NewHandler("", &webappAuthStub{}, WithAllowPublic(true))
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/openapi.json", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("GET /v1/openapi.json: got %d, want 200", w.Code)
	}
	if ct := w.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Fatalf("Content-Type=%q, want application/json; charset=utf-8", ct)
	}
	if !bytes.Equal(w.Body.Bytes(), docs.OpenAPISpec) {
		t.Fatal("GET /v1/openapi.json response does not match embedded docs.OpenAPISpec")
	}

	var spec openAPISpec
	if err := json.Unmarshal(w.Body.Bytes(), &spec); err != nil {
		t.Fatalf("invalid OpenAPI JSON: %v", err)
	}
	if _, ok := spec.Paths["/v1/openapi.json"]; !ok {
		t.Fatal("expected /v1/openapi.json to be documented in OpenAPI spec")
	}

	badReq := httptest.NewRequest(http.MethodGet, "/v1/openapi.json?foo=bar", nil)
	badW := httptest.NewRecorder()
	h.ServeHTTP(badW, badReq)
	if badW.Code != http.StatusBadRequest {
		t.Fatalf("GET /v1/openapi.json?foo=bar: got %d, want 400", badW.Code)
	}
}
