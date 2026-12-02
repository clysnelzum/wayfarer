package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/clysnelzum/wayfarer/internal/cache"
	"github.com/clysnelzum/wayfarer/internal/ratelimit"
	"github.com/clysnelzum/wayfarer/internal/worker"
)

type recordedExec struct {
	req      worker.ExecuteRequest
	workerID string
}

type mockWorkerClient struct {
	mu           sync.Mutex
	execFn       func(ctx context.Context, req worker.ExecuteRequest, workerID string) (worker.ExecuteResult, error)
	createFn     func(ctx context.Context, req worker.CreateSessionRequest) (worker.CreateSessionResult, error)
	deleteFn     func(ctx context.Context, sessionID, workerID string) error
	fetchMediaFn func(ctx context.Context, rawURL string) (worker.MediaResult, error)
	statuses     []worker.NodeStatus

	execCalls  []recordedExec
	deletedIDs []string
	mediaCalls []string
}

func (m *mockWorkerClient) Execute(ctx context.Context, req worker.ExecuteRequest, workerID string) (worker.ExecuteResult, error) {
	m.mu.Lock()
	m.execCalls = append(m.execCalls, recordedExec{req: req, workerID: workerID})
	fn := m.execFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, req, workerID)
	}
	return worker.ExecuteResult{
		Operation:  req.Operation,
		DurationMS: 12,
		Data:       json.RawMessage(`{"ok":true}`),
	}, nil
}

func (m *mockWorkerClient) CreateSession(ctx context.Context, req worker.CreateSessionRequest) (worker.CreateSessionResult, error) {
	if m.createFn != nil {
		return m.createFn(ctx, req)
	}
	return worker.CreateSessionResult{
		SessionID: "wsess_123",
		WorkerID:  "worker-1",
		Account:   json.RawMessage(`{"authenticated":true,"name":"Ada Lovelace","fsd_profile_urn":"urn:li:fsd_profile:ACoAA123"}`),
	}, nil
}

func (m *mockWorkerClient) DeleteSession(ctx context.Context, sessionID, workerID string) error {
	m.mu.Lock()
	m.deletedIDs = append(m.deletedIDs, sessionID+"@"+workerID)
	fn := m.deleteFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, sessionID, workerID)
	}
	return nil
}

func (m *mockWorkerClient) FetchMedia(ctx context.Context, rawURL string) (worker.MediaResult, error) {
	m.mu.Lock()
	m.mediaCalls = append(m.mediaCalls, rawURL)
	fn := m.fetchMediaFn
	m.mu.Unlock()
	if fn != nil {
		return fn(ctx, rawURL)
	}
	return worker.MediaResult{
		Body:        []byte("IMAGE_BYTES"),
		ContentType: "image/png",
	}, nil
}

func (m *mockWorkerClient) Status() []worker.NodeStatus {
	if len(m.statuses) > 0 {
		return m.statuses
	}
	return []worker.NodeStatus{
		{ID: "worker-1", Endpoint: "http://127.0.0.1:9001", State: "healthy"},
	}
}

func newTestHandler(t *testing.T, workers worker.Client, opts ...func(*Config)) http.Handler {
	t.Helper()
	fixedNow := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	cfg := Config{
		Workers:     workers,
		Cache:       cache.New(64, func() time.Time { return fixedNow }),
		Limiter:     ratelimit.New(600, 100, func() time.Time { return fixedNow }),
		OpenAPISpec: []byte(`{"openapi":"3.1.0","info":{"title":"Wayfarer","version":"2.0.0"}}`),
		MediaSecret: "test-media-secret-key-0123456789",
		Now:         func() time.Time { return fixedNow },
	}
	for _, opt := range opts {
		opt(&cfg)
	}
	h, err := New(cfg)
	if err != nil {
		t.Fatalf("New() error = %v", err)
	}
	return h
}

func doReq(t *testing.T, h http.Handler, method, target string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var r *http.Request
	if body != nil {
		r = httptest.NewRequest(method, target, bytes.NewReader(body))
	} else {
		r = httptest.NewRequest(method, target, nil)
	}
	r.RemoteAddr = "127.0.0.1:54321"
	for k, v := range headers {
		r.Header.Set(k, v)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestNewRequiresWorkers(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected error when Workers is nil")
	}
}

func TestSystemEndpoints(t *testing.T) {
	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers)

	// GET /healthz
	w := doReq(t, h, http.MethodGet, "/healthz", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /healthz status = %d, want 200", w.Code)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if !strings.Contains(w.Body.String(), `"ok"`) {
		t.Fatalf("GET /healthz body = %s", w.Body.String())
	}

	// GET /v2/openapi.json
	w = doReq(t, h, http.MethodGet, "/v2/openapi.json", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v2/openapi.json status = %d, want 200", w.Code)
	}
	if !strings.Contains(w.Body.String(), `"openapi":"3.1.0"`) {
		t.Fatalf("GET /v2/openapi.json body = %s", w.Body.String())
	}

	// GET /v2/status
	w = doReq(t, h, http.MethodGet, "/v2/status", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v2/status status = %d, want 200", w.Code)
	}
	var env struct {
		Data struct {
			Workers []worker.NodeStatus `json:"workers"`
			Cache   cache.Stats         `json:"cache"`
		} `json:"data"`
		Meta Meta `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode status: %v", err)
	}
	if len(env.Data.Workers) != 1 || env.Data.Workers[0].ID != "worker-1" {
		t.Fatalf("unexpected workers status: %+v", env.Data.Workers)
	}
	if env.Data.Cache.MaxSize != 64 {
		t.Fatalf("unexpected cache max size: %+v", env.Data.Cache)
	}
}

func TestPublicCachingAndETagNotModified(t *testing.T) {
	var calls atomic.Int32
	workers := &mockWorkerClient{
		execFn: func(ctx context.Context, req worker.ExecuteRequest, workerID string) (worker.ExecuteResult, error) {
			calls.Add(1)
			return worker.ExecuteResult{
				Operation:  req.Operation,
				DurationMS: 25,
				Data:       json.RawMessage(`{"slug":"ada-lovelace","name":"Ada Lovelace"}`),
			}, nil
		},
	}
	h := newTestHandler(t, workers)

	// First request -> cache miss
	w1 := doReq(t, h, http.MethodGet, "/v2/profiles/ada-lovelace", nil, nil)
	if w1.Code != http.StatusOK {
		t.Fatalf("first GET status = %d, want 200: %s", w1.Code, w1.Body.String())
	}
	if got := w1.Header().Get("X-Cache"); got != "miss" {
		t.Fatalf("first X-Cache = %q, want miss", got)
	}
	etag := w1.Header().Get("ETag")
	if etag == "" {
		t.Fatal("expected non-empty ETag header")
	}

	// Second request -> cache hit
	w2 := doReq(t, h, http.MethodGet, "/v2/profiles/ada-lovelace", nil, nil)
	if w2.Code != http.StatusOK {
		t.Fatalf("second GET status = %d, want 200", w2.Code)
	}
	if got := w2.Header().Get("X-Cache"); got != "hit" {
		t.Fatalf("second X-Cache = %q, want hit", got)
	}
	if calls.Load() != 1 {
		t.Fatalf("worker Execute calls = %d, want 1", calls.Load())
	}

	// Third request with If-None-Match -> 304 Not Modified
	w3 := doReq(t, h, http.MethodGet, "/v2/profiles/ada-lovelace", nil, map[string]string{
		"If-None-Match": etag,
	})
	if w3.Code != http.StatusNotModified {
		t.Fatalf("If-None-Match GET status = %d, want 304", w3.Code)
	}
	if w3.Body.Len() != 0 {
		t.Fatalf("expected empty body on 304, got %q", w3.Body.String())
	}
}

func TestProfileIncludeComposition(t *testing.T) {
	workers := &mockWorkerClient{
		execFn: func(ctx context.Context, req worker.ExecuteRequest, workerID string) (worker.ExecuteResult, error) {
			switch req.Operation {
			case "profile.get":
				return worker.ExecuteResult{Data: json.RawMessage(`{"slug":"ada","full_name":"Ada Lovelace"}`), DurationMS: 10}, nil
			case "profile.contact":
				return worker.ExecuteResult{Data: json.RawMessage(`{"email":"ada@example.com"}`), DurationMS: 5}, nil
			case "profile.skills":
				return worker.ExecuteResult{Data: json.RawMessage(`[{"name":"Mathematics"}]`), DurationMS: 7}, nil
			default:
				return worker.ExecuteResult{}, errors.New("unexpected operation: " + req.Operation)
			}
		},
	}
	h := newTestHandler(t, workers)

	w := doReq(t, h, http.MethodGet, "/v2/profiles/ada?include=contact,skills", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v2/profiles/ada?include=contact,skills status = %d: %s", w.Code, w.Body.String())
	}

	var env struct {
		Data struct {
			Slug     string `json:"slug"`
			FullName string `json:"full_name"`
			Contact  struct {
				Email string `json:"email"`
			} `json:"contact"`
			Skills []struct {
				Name string `json:"name"`
			} `json:"skills"`
		} `json:"data"`
		Meta Meta `json:"meta"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("unmarshal composed profile: %v", err)
	}
	if env.Data.Slug != "ada" || env.Data.Contact.Email != "ada@example.com" || len(env.Data.Skills) != 1 || env.Data.Skills[0].Name != "Mathematics" {
		t.Fatalf("unexpected composed data: %+v", env.Data)
	}

	// Invalid include should fail with 400
	bad := doReq(t, h, http.MethodGet, "/v2/profiles/ada?include=unknown", nil, nil)
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid include, got %d", bad.Code)
	}
}

func TestJobDetailFallbackOnNoAvailableSession(t *testing.T) {
	workers := &mockWorkerClient{
		execFn: func(ctx context.Context, req worker.ExecuteRequest, workerID string) (worker.ExecuteResult, error) {
			if req.Operation == "jobs.detail" {
				return worker.ExecuteResult{}, &worker.RemoteError{
					Status:  http.StatusServiceUnavailable,
					Code:    "no_available_session",
					Message: "no worker session",
				}
			}
			if req.Operation == "jobs.get" {
				return worker.ExecuteResult{
					Operation: "jobs.get",
					Data:      json.RawMessage(`{"id":"12345","title":"Staff Engineer"}`),
				}, nil
			}
			return worker.ExecuteResult{}, errors.New("unexpected op")
		},
	}
	h := newTestHandler(t, workers)

	w := doReq(t, h, http.MethodGet, "/v2/jobs/12345", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("GET /v2/jobs/12345 status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if !strings.Contains(w.Body.String(), `"Staff Engineer"`) {
		t.Fatalf("expected fallback jobs.get data, got %s", w.Body.String())
	}
}

func TestSearchVerticalValidation(t *testing.T) {
	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers)

	okResp := doReq(t, h, http.MethodGet, "/v2/search/people?q=engineer", nil, nil)
	if okResp.Code != http.StatusOK {
		t.Fatalf("GET /v2/search/people status = %d, want 200", okResp.Code)
	}

	badResp := doReq(t, h, http.MethodGet, "/v2/search/invalid", nil, nil)
	if badResp.Code != http.StatusBadRequest {
		t.Fatalf("GET /v2/search/invalid status = %d, want 400", badResp.Code)
	}
}

func TestAuthLifecycleAndProtectedRoutes(t *testing.T) {
	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers)

	// 1. Create session -> 201 + cookie + token
	loginBody := []byte(`{"li_at":"li_at_val","jsessionid":"ajax:123"}`)
	w := doReq(t, h, http.MethodPost, "/v2/auth/sessions", loginBody, map[string]string{
		"Content-Type": "application/json",
	})
	if w.Code != http.StatusCreated {
		t.Fatalf("POST /v2/auth/sessions status = %d, want 201: %s", w.Code, w.Body.String())
	}

	var loginEnv struct {
		Data struct {
			Token      string `json:"token"`
			TokenType  string `json:"token_type"`
			MailboxURN string `json:"mailbox_urn"`
		} `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &loginEnv); err != nil {
		t.Fatalf("decode login response: %v", err)
	}
	if !strings.HasPrefix(loginEnv.Data.Token, "wf_tok_") {
		t.Fatalf("expected wf_tok_ token, got %q", loginEnv.Data.Token)
	}
	if loginEnv.Data.MailboxURN != "urn:li:fsd_profile:ACoAA123" {
		t.Fatalf("mailbox_urn = %q, want urn:li:fsd_profile:ACoAA123", loginEnv.Data.MailboxURN)
	}

	var sessionCookie *http.Cookie
	for _, c := range w.Result().Cookies() {
		if c.Name == sessionCookieName {
			sessionCookie = c
			break
		}
	}
	if sessionCookie == nil || sessionCookie.Value != loginEnv.Data.Token || !sessionCookie.HttpOnly {
		t.Fatalf("unexpected session cookie: %+v", sessionCookie)
	}

	authHeader := map[string]string{"Authorization": "Bearer " + loginEnv.Data.Token}

	// 2. GET /v2/auth/session via cookie
	sessResp := doReq(t, h, http.MethodGet, "/v2/auth/session", nil, map[string]string{
		"Cookie": sessionCookieName + "=" + sessionCookie.Value,
	})
	if sessResp.Code != http.StatusOK {
		t.Fatalf("GET /v2/auth/session status = %d, want 200: %s", sessResp.Code, sessResp.Body.String())
	}

	// 3. GET /v2/me -> uses worker session & pinned worker ID
	meResp := doReq(t, h, http.MethodGet, "/v2/me", nil, authHeader)
	if meResp.Code != http.StatusOK {
		t.Fatalf("GET /v2/me status = %d, want 200: %s", meResp.Code, meResp.Body.String())
	}

	// 4. GET /v2/messaging/conversations -> auto-injects mailbox_urn
	convResp := doReq(t, h, http.MethodGet, "/v2/messaging/conversations", nil, authHeader)
	if convResp.Code != http.StatusOK {
		t.Fatalf("GET /v2/messaging/conversations status = %d, want 200", convResp.Code)
	}

	// 5. POST /v2/posts -> 201 Created
	postResp := doReq(t, h, http.MethodPost, "/v2/posts", []byte(`{"text":"Hello Wayfarer v2"}`), authHeader)
	if postResp.Code != http.StatusCreated {
		t.Fatalf("POST /v2/posts status = %d, want 201: %s", postResp.Code, postResp.Body.String())
	}

	// Verify recorded worker executions
	workers.mu.Lock()
	var sawMe, sawConv, sawPost bool
	for _, call := range workers.execCalls {
		switch call.req.Operation {
		case "auth.me":
			sawMe = call.req.SessionID == "wsess_123" && call.workerID == "worker-1"
		case "messaging.conversations":
			sawConv = call.req.Params["mailbox_urn"] == "urn:li:fsd_profile:ACoAA123" && call.req.SessionID == "wsess_123"
		case "post.create":
			sawPost = call.req.Params["text"] == "Hello Wayfarer v2" && call.req.SessionID == "wsess_123"
		}
	}
	workers.mu.Unlock()
	if !sawMe || !sawConv || !sawPost {
		t.Fatalf("missing expected worker calls: me=%v conv=%v post=%v", sawMe, sawConv, sawPost)
	}

	// 6. DELETE /v2/auth/session -> revokes locally and on upstream worker, clears cookie
	delResp := doReq(t, h, http.MethodDelete, "/v2/auth/session", nil, authHeader)
	if delResp.Code != http.StatusOK {
		t.Fatalf("DELETE /v2/auth/session status = %d, want 200: %s", delResp.Code, delResp.Body.String())
	}
	workers.mu.Lock()
	deleted := len(workers.deletedIDs) == 1 && workers.deletedIDs[0] == "wsess_123@worker-1"
	workers.mu.Unlock()
	if !deleted {
		t.Fatalf("expected upstream worker DeleteSession call, got %v", workers.deletedIDs)
	}

	var cleared bool
	for _, c := range delResp.Result().Cookies() {
		if c.Name == sessionCookieName && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared {
		t.Fatal("expected session cookie to be cleared on DELETE /v2/auth/session")
	}

	// 7. Subsequent GET /v2/me -> 401 with login_url
	afterResp := doReq(t, h, http.MethodGet, "/v2/me", nil, authHeader)
	if afterResp.Code != http.StatusUnauthorized {
		t.Fatalf("GET /v2/me after logout status = %d, want 401", afterResp.Code)
	}
	var prob Problem
	if err := json.Unmarshal(afterResp.Body.Bytes(), &prob); err != nil {
		t.Fatalf("unmarshal 401 problem: %v", err)
	}
	if prob.LoginURL != "/v2/auth/sessions" {
		t.Fatalf("401 login_url = %q, want /v2/auth/sessions", prob.LoginURL)
	}
}

func TestAnonymousRejectedOnPrivateAndWriteRoutes(t *testing.T) {
	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers)

	cases := []struct {
		method string
		path   string
		body   []byte
	}{
		{http.MethodGet, "/v2/auth/session", nil},
		{http.MethodDelete, "/v2/auth/session", nil},
		{http.MethodGet, "/v2/me", nil},
		{http.MethodGet, "/v2/me/settings", nil},
		{http.MethodGet, "/v2/feed", nil},
		{http.MethodGet, "/v2/jobs/recommended", nil},
		{http.MethodGet, "/v2/jobs/saved", nil},
		{http.MethodGet, "/v2/jobs/applied", nil},
		{http.MethodGet, "/v2/jobs/tracker", nil},
		{http.MethodGet, "/v2/jobs/preferences", nil},
		{http.MethodGet, "/v2/notifications", nil},
		{http.MethodGet, "/v2/notifications/badge", nil},
		{http.MethodPost, "/v2/notifications/urn:li:notif:1/read", nil},
		{http.MethodGet, "/v2/network/connections", nil},
		{http.MethodDelete, "/v2/network/connections/urn:li:fsd_profile:1", nil},
		{http.MethodGet, "/v2/network/invitations", nil},
		{http.MethodPost, "/v2/network/invitations", []byte(`{"profile_urn":"urn:li:1"}`)},
		{http.MethodPost, "/v2/network/invitations/inv-1/respond", []byte(`{"action":"accept"}`)},
		{http.MethodGet, "/v2/messaging/conversations", nil},
		{http.MethodGet, "/v2/messaging/conversations/urn:li:conv:1/messages", nil},
		{http.MethodPost, "/v2/messaging/conversations/urn:li:conv:1/messages", []byte(`{"body":"hi"}`)},
		{http.MethodGet, "/v2/messaging/counts", nil},
		{http.MethodPost, "/v2/messaging/seen", nil},
		{http.MethodPost, "/v2/posts", []byte(`{"text":"hello"}`)},
		{http.MethodDelete, "/v2/posts/123", nil},
		{http.MethodPost, "/v2/posts/123/comments", []byte(`{"text":"nice"}`)},
		{http.MethodPost, "/v2/posts/123/reactions", []byte(`{"reaction_type":"LIKE"}`)},
		{http.MethodDelete, "/v2/posts/123/reactions", nil},
		{http.MethodPost, "/v2/profiles/urn:li:fsd_profile:1/follow", nil},
		{http.MethodDelete, "/v2/profiles/urn:li:fsd_profile:1/follow", nil},
		{http.MethodPost, "/v2/companies/42/follow", nil},
		{http.MethodDelete, "/v2/companies/42/follow", nil},
		{http.MethodPost, "/v2/jobs/99/saved", nil},
		{http.MethodDelete, "/v2/jobs/99/saved", nil},
	}

	for _, tc := range cases {
		w := doReq(t, h, tc.method, tc.path, tc.body, nil)
		if w.Code != http.StatusUnauthorized {
			t.Errorf("%s %s status = %d, want 401", tc.method, tc.path, w.Code)
		}
	}
}

func TestRateLimitingAndHealthzBypass(t *testing.T) {
	workers := &mockWorkerClient{}
	fixedNow := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	h := newTestHandler(t, workers, func(c *Config) {
		c.Limiter = ratelimit.New(60, 2, func() time.Time { return fixedNow })
	})

	// First two requests allowed
	for i := 0; i < 2; i++ {
		w := doReq(t, h, http.MethodGet, "/v2/status", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("request %d status = %d, want 200", i+1, w.Code)
		}
		if w.Header().Get("RateLimit-Limit") != "2" {
			t.Fatalf("RateLimit-Limit = %q, want 2", w.Header().Get("RateLimit-Limit"))
		}
	}

	// Third request -> 429 with Retry-After
	w3 := doReq(t, h, http.MethodGet, "/v2/status", nil, nil)
	if w3.Code != http.StatusTooManyRequests {
		t.Fatalf("third request status = %d, want 429", w3.Code)
	}
	if w3.Header().Get("Retry-After") == "" {
		t.Fatal("expected Retry-After header on 429 response")
	}

	// /healthz bypasses rate limiting
	hz := doReq(t, h, http.MethodGet, "/healthz", nil, nil)
	if hz.Code != http.StatusOK {
		t.Fatalf("/healthz under rate limit status = %d, want 200", hz.Code)
	}
}

func TestCORSPreflight(t *testing.T) {
	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers, func(c *Config) {
		c.CORSOrigins = []string{"https://app.example.com"}
	})

	w := doReq(t, h, http.MethodOptions, "/v2/profiles/ada", nil, map[string]string{
		"Origin":                         "https://app.example.com",
		"Access-Control-Request-Method":  "GET",
		"Access-Control-Request-Headers": "Authorization",
	})
	if w.Code != http.StatusNoContent {
		t.Fatalf("OPTIONS preflight status = %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("Access-Control-Allow-Origin = %q, want https://app.example.com", got)
	}
}

func TestMediaProxySignatureVerification(t *testing.T) {
	fixedNow := time.Date(2026, 12, 2, 18, 0, 0, 0, time.UTC)
	secret := "test-media-secret-key-0123456789"
	signer := NewMediaSigner(secret, func() time.Time { return fixedNow })

	workers := &mockWorkerClient{}
	h := newTestHandler(t, workers, func(c *Config) {
		c.MediaSecret = secret
		c.Now = func() time.Time { return fixedNow }
	})

	rawURL := "https://media.licdn.com/dms/image/avatar.jpg"
	exp, sig := signer.Sign(rawURL, 5*time.Minute)

	// Valid signature succeeds
	validTarget := "/v2/media?url=" + strings.ReplaceAll(rawURL, ":", "%3A") + "&exp=" + jsonNumber(exp) + "&sig=" + sig
	w := doReq(t, h, http.MethodGet, validTarget, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("valid media GET status = %d, want 200: %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Fatalf("media Cache-Control = %q, want public, max-age=3600", got)
	}
	if w.Body.String() != "IMAGE_BYTES" {
		t.Fatalf("media body = %q, want IMAGE_BYTES", w.Body.String())
	}

	// Tampered signature -> 403
	tampered := "/v2/media?url=" + strings.ReplaceAll(rawURL, ":", "%3A") + "&exp=" + jsonNumber(exp) + "&sig=tampered"
	wBad := doReq(t, h, http.MethodGet, tampered, nil, nil)
	if wBad.Code != http.StatusForbidden {
		t.Fatalf("tampered media GET status = %d, want 403", wBad.Code)
	}

	// Expired signature -> 403
	expOld, sigOld := signer.Sign(rawURL, -1*time.Minute)
	expired := "/v2/media?url=" + strings.ReplaceAll(rawURL, ":", "%3A") + "&exp=" + jsonNumber(expOld) + "&sig=" + sigOld
	wExp := doReq(t, h, http.MethodGet, expired, nil, nil)
	if wExp.Code != http.StatusForbidden {
		t.Fatalf("expired media GET status = %d, want 403", wExp.Code)
	}
}

func jsonNumber(v int64) string {
	b, _ := json.Marshal(v)
	return string(b)
}
