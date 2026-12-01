package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

type authStub struct {
	stub
	loginSession    linkedin.ViewerSession
	loginErr        error
	loginCalls      int
	validateSession linkedin.ViewerSession
	validateErr     error
	validateCalls   int
	meSession       linkedin.ViewerSession
	meErr           error
	meCalls         int
}

func (s *authStub) Login(_ context.Context) (linkedin.ViewerSession, error) {
	s.loginCalls++
	if s.loginErr != nil {
		return linkedin.ViewerSession{}, s.loginErr
	}
	return s.loginSession, nil
}

func (s *authStub) ValidateSession(_ context.Context) (linkedin.ViewerSession, error) {
	s.validateCalls++
	if s.validateErr != nil {
		return linkedin.ViewerSession{}, s.validateErr
	}
	return s.validateSession, nil
}

func (s *authStub) Me(_ context.Context) (linkedin.ViewerSession, error) {
	s.meCalls++
	if s.meErr != nil {
		return linkedin.ViewerSession{}, s.meErr
	}
	return s.meSession, nil
}

func TestAuthTokenStoreLifecycle(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	store := NewAuthTokenStore(func() time.Time { return now })

	account := linkedin.ViewerSession{
		Authenticated: true,
		MemberID:      "12345",
		Slug:          "example-user",
		Name:          "Example User",
	}
	token, issued, err := store.Issue(account)
	if err != nil {
		t.Fatalf("Issue failed: %v", err)
	}
	if !strings.HasPrefix(token, authTokenPrefix) {
		t.Fatalf("expected token prefix %q, got %q", authTokenPrefix, token)
	}
	if issued.Revoked || !issued.IssuedAt.Equal(now) || !issued.ExpiresAt.Equal(now.Add(24*time.Hour)) {
		t.Fatalf("unexpected issued session: %+v", issued)
	}

	got, ok := store.Lookup(token)
	if !ok || !reflect.DeepEqual(got, issued) {
		t.Fatalf("Lookup failed: ok=%v got=%+v want=%+v", ok, got, issued)
	}
	if store.NeedsRevalidation(got) {
		t.Fatal("freshly issued token should not need revalidation")
	}

	// Tampering checks: wrong prefix, truncated payload, flipped MAC byte.
	if _, ok := store.Lookup("bad_" + strings.TrimPrefix(token, authTokenPrefix)); ok {
		t.Fatal("expected wrong prefix to be rejected")
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimPrefix(token, authTokenPrefix))
	if err != nil {
		t.Fatalf("decode token payload: %v", err)
	}
	tampered := append([]byte(nil), raw...)
	tampered[len(tampered)-1] ^= 0xff
	if _, ok := store.Lookup(authTokenPrefix + base64.RawURLEncoding.EncodeToString(tampered)); ok {
		t.Fatal("expected tampered HMAC to be rejected")
	}
	tamperedNonce := append([]byte(nil), raw...)
	tamperedNonce[0] ^= 0x01
	if _, ok := store.Lookup(authTokenPrefix + base64.RawURLEncoding.EncodeToString(tamperedNonce)); ok {
		t.Fatal("expected tampered nonce to be rejected")
	}
	if _, ok := store.Lookup(authTokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:10])); ok {
		t.Fatal("expected short payload to be rejected")
	}

	// NeedsRevalidation after ValidationTTL and reset via MarkValidated.
	now = now.Add(5 * time.Minute)
	if !store.NeedsRevalidation(got) {
		t.Fatal("expected NeedsRevalidation to be true at ValidationTTL")
	}
	store.MarkValidated(token, account)
	updated, ok := store.Lookup(token)
	if !ok || store.NeedsRevalidation(updated) {
		t.Fatalf("expected MarkValidated to refresh LastValidatedAt: ok=%v", ok)
	}

	// Expiration check.
	now = issued.ExpiresAt
	if _, ok := store.Lookup(token); ok {
		t.Fatal("expected expired token to fail Lookup")
	}

	// Revocation check on a fresh token.
	now = time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	token2, _, err := store.Issue(account)
	if err != nil {
		t.Fatalf("Issue second token: %v", err)
	}
	if !store.Revoke(token2) {
		t.Fatal("expected Revoke to return true for active token")
	}
	if store.Revoke(token2) {
		t.Fatal("expected second Revoke to return false")
	}
	if _, ok := store.Lookup(token2); ok {
		t.Fatal("expected revoked token to fail Lookup")
	}
}

func TestAuthTokenStoreConcurrentAccess(t *testing.T) {
	store := NewAuthTokenStore(nil)
	var wg sync.WaitGroup
	for i := 0; i < 16; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tok, sess, err := store.Issue(linkedin.ViewerSession{})
			if err != nil {
				t.Errorf("Issue error: %v", err)
				return
			}
			_, _ = store.Lookup(tok)
			_ = store.NeedsRevalidation(sess)
			store.MarkValidated(tok, linkedin.ViewerSession{})
			_ = store.Revoke(tok)
		}()
	}
	wg.Wait()
}

func newSampleViewerSession() linkedin.ViewerSession {
	return linkedin.ViewerSession{
		Authenticated: true,
		MemberID:      "12345",
		Slug:          "example-user",
		Name:          "Example User",
		ProfileURL:    "https://www.linkedin.com/in/example-user/",
	}
}

func TestAuthLoginRedirectAndCapture(t *testing.T) {
	session := newSampleViewerSession()
	svc := &authStub{
		loginSession: session,
		meSession:    session,
	}
	h, err := NewHandler("static-secret", svc)
	if err != nil {
		t.Fatal(err)
	}

	for _, param := range []string{"true", "1"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/auth/login?redirect="+param, nil)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)

		if w.Code != http.StatusFound {
			t.Fatalf("redirect=%s: expected 302, got %d (%s)", param, w.Code, w.Body)
		}
		if loc := w.Header().Get("Location"); loc != "https://www.linkedin.com/login" {
			t.Fatalf("redirect=%s: unexpected Location %q", param, loc)
		}
		if svc.loginCalls != 0 {
			t.Fatalf("redirect=%s: expected no Login call, got %d", param, svc.loginCalls)
		}
	}

	// Capture mode requires no Bearer token.
	req := httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200 on capture login, got %d: %s", w.Code, w.Body)
	}
	if svc.loginCalls != 1 {
		t.Fatalf("expected 1 Login call, got %d", svc.loginCalls)
	}

	var resp authTokenResponse
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("unmarshal token response: %v", err)
	}
	if !strings.HasPrefix(resp.Token, authTokenPrefix) || resp.TokenType != "Bearer" || !resp.Validated {
		t.Fatalf("unexpected token response: %+v", resp)
	}
	if _, err := time.Parse(time.RFC3339, resp.ExpiresAt); err != nil {
		t.Fatalf("invalid expires_at %q: %v", resp.ExpiresAt, err)
	}
	if !reflect.DeepEqual(resp.Account, svc.loginSession) {
		t.Fatalf("account mismatch: got %+v, want %+v", resp.Account, svc.loginSession)
	}

	// Use captured token on /v1/me and /v1/jobs.
	meReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	meReq.Header.Set("Authorization", "Bearer "+resp.Token)
	meW := httptest.NewRecorder()
	h.ServeHTTP(meW, meReq)
	if meW.Code != http.StatusOK || svc.meCalls != 1 {
		t.Fatalf("GET /v1/me with captured token: status=%d calls=%d body=%s", meW.Code, svc.meCalls, meW.Body)
	}

	jobsReq := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	jobsReq.Header.Set("Authorization", "Bearer "+resp.Token)
	jobsW := httptest.NewRecorder()
	h.ServeHTTP(jobsW, jobsReq)
	if jobsW.Code != http.StatusOK || svc.calls != 1 {
		t.Fatalf("GET /v1/jobs with captured token: status=%d calls=%d body=%s", jobsW.Code, svc.calls, jobsW.Body)
	}
}

func TestAuthCallback(t *testing.T) {
	svc := &authStub{
		validateSession: newSampleViewerSession(),
		validateErr:     linkedin.ErrAuthRequired,
	}
	h, err := NewHandler("static-secret", svc)
	if err != nil {
		t.Fatal(err)
	}

	req := httptest.NewRequest(http.MethodGet, "/v1/auth/callback", nil)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 when unauthenticated, got %d: %s", w.Code, w.Body)
	}
	var errResp errorResponse
	if err := json.Unmarshal(w.Body.Bytes(), &errResp); err != nil || errResp.Error.Code != "auth_required" {
		t.Fatalf("expected auth_required error, got %s", w.Body)
	}

	svc.validateErr = nil
	req2 := httptest.NewRequest(http.MethodGet, "/v1/auth/callback", nil)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK {
		t.Fatalf("expected 200 when session valid, got %d: %s", w2.Code, w2.Body)
	}
	var tokResp authTokenResponse
	if err := json.Unmarshal(w2.Body.Bytes(), &tokResp); err != nil || !strings.HasPrefix(tokResp.Token, authTokenPrefix) {
		t.Fatalf("unexpected callback token response: %s", w2.Body)
	}
}

func TestAuthRevalidationAndInvalidSessionRevocation(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	session := newSampleViewerSession()
	svc := &authStub{
		loginSession:    session,
		validateSession: session,
		meSession:       session,
	}
	h, err := NewHandler("static-secret", svc, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	// Capture session token.
	loginReq := httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil)
	loginW := httptest.NewRecorder()
	h.ServeHTTP(loginW, loginReq)
	if loginW.Code != http.StatusOK {
		t.Fatalf("login failed: %d %s", loginW.Code, loginW.Body)
	}
	var tokResp authTokenResponse
	if err := json.Unmarshal(loginW.Body.Bytes(), &tokResp); err != nil {
		t.Fatal(err)
	}

	// Query within ValidationTTL does not trigger ValidateSession.
	now = now.Add(2 * time.Minute)
	req1 := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	req1.Header.Set("Authorization", "Bearer "+tokResp.Token)
	w1 := httptest.NewRecorder()
	h.ServeHTTP(w1, req1)
	if w1.Code != http.StatusOK || svc.validateCalls != 0 {
		t.Fatalf("expected 200 without revalidation, status=%d validateCalls=%d", w1.Code, svc.validateCalls)
	}

	// Advance past ValidationTTL: revalidation succeeds.
	now = now.Add(4 * time.Minute)
	req2 := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	req2.Header.Set("Authorization", "Bearer "+tokResp.Token)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK || svc.validateCalls != 1 {
		t.Fatalf("expected 200 with 1 revalidation, status=%d validateCalls=%d body=%s", w2.Code, svc.validateCalls, w2.Body)
	}

	// Immediate follow-up within refreshed ValidationTTL does not re-validate.
	req3 := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	req3.Header.Set("Authorization", "Bearer "+tokResp.Token)
	w3 := httptest.NewRecorder()
	h.ServeHTTP(w3, req3)
	if w3.Code != http.StatusOK || svc.validateCalls != 1 {
		t.Fatalf("expected cached revalidation, status=%d validateCalls=%d", w3.Code, svc.validateCalls)
	}

	// Advance past ValidationTTL again, now with expired LinkedIn session -> 401 session_invalid & revoke.
	now = now.Add(6 * time.Minute)
	svc.validateErr = linkedin.ErrAuthRequired
	req4 := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	req4.Header.Set("Authorization", "Bearer "+tokResp.Token)
	w4 := httptest.NewRecorder()
	h.ServeHTTP(w4, req4)
	if w4.Code != http.StatusUnauthorized || svc.validateCalls != 2 {
		t.Fatalf("expected 401 session_invalid, status=%d validateCalls=%d body=%s", w4.Code, svc.validateCalls, w4.Body)
	}
	var errResp errorResponse
	if err := json.Unmarshal(w4.Body.Bytes(), &errResp); err != nil || errResp.Error.Code != "session_invalid" {
		t.Fatalf("expected session_invalid, got %s", w4.Body)
	}

	// Subsequent call with revoked token returns 401 unauthorized without hitting ValidateSession.
	req5 := httptest.NewRequest(http.MethodGet, "/v1/jobs?q=Go", nil)
	req5.Header.Set("Authorization", "Bearer "+tokResp.Token)
	w5 := httptest.NewRecorder()
	h.ServeHTTP(w5, req5)
	if w5.Code != http.StatusUnauthorized || svc.validateCalls != 2 {
		t.Fatalf("expected 401 unauthorized after revocation, status=%d validateCalls=%d", w5.Code, svc.validateCalls)
	}
	if err := json.Unmarshal(w5.Body.Bytes(), &errResp); err != nil || errResp.Error.Code != "unauthorized" {
		t.Fatalf("expected unauthorized, got %s", w5.Body)
	}
}

func TestAuthStatusAndLogoutAndStaticToken(t *testing.T) {
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	session := newSampleViewerSession()
	svc := &authStub{
		loginSession:    session,
		validateSession: session,
		meSession:       session,
	}
	h, err := NewHandler("static-secret", svc, WithClock(func() time.Time { return now }))
	if err != nil {
		t.Fatal(err)
	}

	// Static token works on all routes.
	for _, path := range []string{"/v1/me", "/v1/jobs?q=Go", "/v1/auth/status"} {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer static-secret")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != http.StatusOK {
			t.Fatalf("static token GET %s failed: %d %s", path, w.Code, w.Body)
		}
	}

	// Static token status payload.
	statusReq := httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil)
	statusReq.Header.Set("Authorization", "Bearer static-secret")
	statusW := httptest.NewRecorder()
	h.ServeHTTP(statusW, statusReq)
	var staticStatus authStatusResponse
	if err := json.Unmarshal(statusW.Body.Bytes(), &staticStatus); err != nil {
		t.Fatal(err)
	}
	if !staticStatus.Authenticated || staticStatus.TokenType != "static" || staticStatus.Validated {
		t.Fatalf("unexpected static status: %+v", staticStatus)
	}

	// Capture session token.
	loginW := httptest.NewRecorder()
	h.ServeHTTP(loginW, httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil))
	var tokResp authTokenResponse
	if err := json.Unmarshal(loginW.Body.Bytes(), &tokResp); err != nil {
		t.Fatal(err)
	}

	// Session status check.
	sessStatusReq := httptest.NewRequest(http.MethodGet, "/v1/auth/status", nil)
	sessStatusReq.Header.Set("Authorization", "Bearer "+tokResp.Token)
	sessStatusW := httptest.NewRecorder()
	h.ServeHTTP(sessStatusW, sessStatusReq)
	var sessStatus authStatusResponse
	if err := json.Unmarshal(sessStatusW.Body.Bytes(), &sessStatus); err != nil {
		t.Fatal(err)
	}
	if !sessStatus.Authenticated || sessStatus.TokenType != "session" || !sessStatus.Validated || sessStatus.Account == nil {
		t.Fatalf("unexpected session status: %+v", sessStatus)
	}

	// Live status check when LinkedIn session expires returns authenticated:false + login_url.
	svc.validateErr = linkedin.ErrAuthRequired
	liveReq := httptest.NewRequest(http.MethodGet, "/v1/auth/status?live=true", nil)
	liveReq.Header.Set("Authorization", "Bearer "+tokResp.Token)
	liveW := httptest.NewRecorder()
	h.ServeHTTP(liveW, liveReq)
	var liveStatus authStatusResponse
	if err := json.Unmarshal(liveW.Body.Bytes(), &liveStatus); err != nil {
		t.Fatal(err)
	}
	if liveStatus.Authenticated || liveStatus.Validated || liveStatus.LoginURL != "/v1/auth/login" {
		t.Fatalf("unexpected live expired status: %+v", liveStatus)
	}

	// Re-login and test POST /v1/auth/logout.
	svc.validateErr = nil
	loginW2 := httptest.NewRecorder()
	h.ServeHTTP(loginW2, httptest.NewRequest(http.MethodGet, "/v1/auth/login", nil))
	var tokResp2 authTokenResponse
	if err := json.Unmarshal(loginW2.Body.Bytes(), &tokResp2); err != nil {
		t.Fatal(err)
	}

	// GET /v1/auth/logout is rejected with 405 Allow: POST.
	badLogoutReq := httptest.NewRequest(http.MethodGet, "/v1/auth/logout", nil)
	badLogoutReq.Header.Set("Authorization", "Bearer "+tokResp2.Token)
	badLogoutW := httptest.NewRecorder()
	h.ServeHTTP(badLogoutW, badLogoutReq)
	if badLogoutW.Code != http.StatusMethodNotAllowed || badLogoutW.Header().Get("Allow") != http.MethodPost {
		t.Fatalf("expected 405 Allow: POST on GET /v1/auth/logout, got %d Allow=%q", badLogoutW.Code, badLogoutW.Header().Get("Allow"))
	}

	// POST /v1/auth/logout revokes token and returns {"revoked": true}.
	logoutReq := httptest.NewRequest(http.MethodPost, "/v1/auth/logout", nil)
	logoutReq.Header.Set("Authorization", "Bearer "+tokResp2.Token)
	logoutW := httptest.NewRecorder()
	h.ServeHTTP(logoutW, logoutReq)
	if logoutW.Code != http.StatusOK {
		t.Fatalf("expected 200 on POST /v1/auth/logout, got %d: %s", logoutW.Code, logoutW.Body)
	}
	var logoutResp authLogoutResponse
	if err := json.Unmarshal(logoutW.Body.Bytes(), &logoutResp); err != nil || !logoutResp.Revoked {
		t.Fatalf("expected revoked:true, got %s", logoutW.Body)
	}

	// Subsequent query with logged-out token returns 401 unauthorized.
	afterReq := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
	afterReq.Header.Set("Authorization", "Bearer "+tokResp2.Token)
	afterW := httptest.NewRecorder()
	h.ServeHTTP(afterW, afterReq)
	if afterW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 after logout, got %d: %s", afterW.Code, afterW.Body)
	}
}
