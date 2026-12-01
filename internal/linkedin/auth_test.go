package linkedin

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/clysnelzum/wayfarer/internal/chrome"
	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

type loginReaderMock struct {
	readFn      func(ctx context.Context, pageURL, expression string) (json.RawMessage, error)
	openLoginFn func(ctx context.Context, loginURL string, opts ...chrome.ReadOption) (string, error)
	readURLs    []string
	loginURLs   []string
}

var (
	_ chrome.PageReader     = (*loginReaderMock)(nil)
	_ chrome.LoginNavigator = (*loginReaderMock)(nil)
)

func (m *loginReaderMock) Read(ctx context.Context, pageURL, expression string) (json.RawMessage, error) {
	m.readURLs = append(m.readURLs, pageURL)
	return m.readFn(ctx, pageURL, expression)
}

func (m *loginReaderMock) OpenLogin(ctx context.Context, loginURL string, opts ...chrome.ReadOption) (string, error) {
	m.loginURLs = append(m.loginURLs, loginURL)
	return m.openLoginFn(ctx, loginURL, opts...)
}

func TestValidateSessionAndMe(t *testing.T) {
	t.Run("returns authenticated viewer session", func(t *testing.T) {
		provider := &fakeScriptProvider{}
		var capturedURL string
		c := mustNewClient(t, readerFunc(func(_ context.Context, pageURL, _ string) (json.RawMessage, error) {
			capturedURL = pageURL
			return json.RawMessage(`{
				"authenticated": true,
				"member_id": "987654",
				"slug": "ada-lovelace",
				"name": "Ada Lovelace",
				"headline": "Mathematician",
				"profile_url": "https://www.linkedin.com/in/ada-lovelace/",
				"premium": true,
				"url": "https://www.linkedin.com/in/ada-lovelace/"
			}`), nil
		}), WithScripts(provider))

		got, err := c.ValidateSession(context.Background())
		if err != nil {
			t.Fatalf("ValidateSession failed: %v", err)
		}
		if capturedURL != "https://www.linkedin.com/in/me/" {
			t.Fatalf("got pageURL %q, want https://www.linkedin.com/in/me/", capturedURL)
		}
		if len(provider.calls) != 1 || provider.calls[0].id != scripts.ScriptAuthSession {
			t.Fatalf("expected ScriptAuthSession invocation, got %+v", provider.calls)
		}
		want := ViewerSession{
			Authenticated: true,
			MemberID:      "987654",
			Slug:          "ada-lovelace",
			Name:          "Ada Lovelace",
			Headline:      "Mathematician",
			ProfileURL:    "https://www.linkedin.com/in/ada-lovelace/",
			Premium:       true,
			URL:           "https://www.linkedin.com/in/ada-lovelace/",
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("got %+v, want %+v", got, want)
		}

		me, err := c.Me(context.Background())
		if err != nil {
			t.Fatalf("Me failed: %v", err)
		}
		if !reflect.DeepEqual(me, want) {
			t.Fatalf("Me() = %+v, want %+v", me, want)
		}
	})

	t.Run("returns ErrAuthRequired when authenticated is false", func(t *testing.T) {
		c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(`{"authenticated": false, "url": "https://www.linkedin.com/login"}`), nil
		}))

		_, err := c.ValidateSession(context.Background())
		if !errors.Is(err, ErrAuthRequired) {
			t.Fatalf("got %v, want ErrAuthRequired", err)
		}
	})

	t.Run("translates chrome auth error and rejects malformed payloads", func(t *testing.T) {
		cAuth := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return nil, chrome.ErrAuthRequired
		}))
		if _, err := cAuth.ValidateSession(context.Background()); !errors.Is(err, ErrAuthRequired) {
			t.Fatalf("got %v, want ErrAuthRequired", err)
		}

		cNull := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(`null`), nil
		}))
		if _, err := cNull.ValidateSession(context.Background()); err == nil || !errors.Is(err, ErrUpstreamContract) {
			t.Fatalf("expected contract error for null payload, got %v", err)
		}

		cBadJSON := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return json.RawMessage(`{invalid`), nil
		}))
		if _, err := cBadJSON.ValidateSession(context.Background()); err == nil || !errors.Is(err, ErrUpstreamContract) {
			t.Fatalf("expected contract error for invalid JSON, got %v", err)
		}
	})
}

func TestLogin(t *testing.T) {
	t.Run("returns immediately when already logged in", func(t *testing.T) {
		var openLoginCalled bool
		mock := &loginReaderMock{
			readFn: func(context.Context, string, string) (json.RawMessage, error) {
				return json.RawMessage(`{"authenticated": true, "slug": "ada-lovelace", "name": "Ada Lovelace"}`), nil
			},
			openLoginFn: func(context.Context, string, ...chrome.ReadOption) (string, error) {
				openLoginCalled = true
				return "", nil
			},
		}
		c := mustNewClient(t, mock)

		got, err := c.Login(context.Background())
		if err != nil {
			t.Fatalf("Login failed: %v", err)
		}
		if openLoginCalled {
			t.Fatal("expected OpenLogin not to be called when session is already authenticated")
		}
		if !got.Authenticated || got.Slug != "ada-lovelace" {
			t.Fatalf("unexpected session: %+v", got)
		}
	})

	t.Run("opens login navigator on ErrAuthRequired and revalidates session", func(t *testing.T) {
		reads := 0
		mock := &loginReaderMock{
			readFn: func(context.Context, string, string) (json.RawMessage, error) {
				reads++
				if reads == 1 {
					return nil, chrome.ErrAuthRequired
				}
				return json.RawMessage(`{
					"authenticated": true,
					"member_id": "42",
					"slug": "grace-hopper",
					"name": "Grace Hopper",
					"profile_url": "https://www.linkedin.com/in/grace-hopper/",
					"url": "https://www.linkedin.com/feed/"
				}`), nil
			},
			openLoginFn: func(_ context.Context, loginURL string, opts ...chrome.ReadOption) (string, error) {
				if loginURL != "https://sandbox.linkedin.com/login" {
					t.Fatalf("unexpected loginURL: %q", loginURL)
				}
				if len(opts) != 1 {
					t.Fatalf("expected WithAuthGuard option to be passed, got %d opts", len(opts))
				}
				return "https://sandbox.linkedin.com/feed/", nil
			},
		}
		c := mustNewClient(t, mock, WithBaseURL("https://sandbox.linkedin.com"))

		got, err := c.Login(context.Background())
		if err != nil {
			t.Fatalf("Login failed: %v", err)
		}
		if reads != 2 {
			t.Fatalf("expected 2 ValidateSession reads, got %d", reads)
		}
		if len(mock.loginURLs) != 1 || mock.loginURLs[0] != "https://sandbox.linkedin.com/login" {
			t.Fatalf("unexpected loginURLs: %v", mock.loginURLs)
		}
		if !got.Authenticated || got.Slug != "grace-hopper" || got.MemberID != "42" {
			t.Fatalf("unexpected session: %+v", got)
		}
	})

	t.Run("returns error when reader does not implement LoginNavigator", func(t *testing.T) {
		c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			return nil, chrome.ErrAuthRequired
		}))

		_, err := c.Login(context.Background())
		if !errors.Is(err, ErrAuthRequired) {
			t.Fatalf("got %v, want ErrAuthRequired", err)
		}
	})

	t.Run("propagates OpenLogin error without second validation", func(t *testing.T) {
		reads := 0
		mock := &loginReaderMock{
			readFn: func(context.Context, string, string) (json.RawMessage, error) {
				reads++
				return json.RawMessage(`{"authenticated": false}`), nil
			},
			openLoginFn: func(context.Context, string, ...chrome.ReadOption) (string, error) {
				return "", chrome.ErrBusy
			},
		}
		c := mustNewClient(t, mock)

		_, err := c.Login(context.Background())
		if !errors.Is(err, ErrUpstreamBusy) {
			t.Fatalf("got %v, want ErrUpstreamBusy", err)
		}
		if reads != 1 {
			t.Fatalf("expected 1 read before OpenLogin failure, got %d", reads)
		}
	})
}

func TestForceLogin(t *testing.T) {
	t.Run("always calls OpenLogin even when already signed in and validates afterward", func(t *testing.T) {
		reads := 0
		mock := &loginReaderMock{
			readFn: func(context.Context, string, string) (json.RawMessage, error) {
				reads++
				return json.RawMessage(`{
					"authenticated": true,
					"member_id": "99",
					"slug": "ada-lovelace",
					"name": "Ada Lovelace",
					"profile_url": "https://www.linkedin.com/in/ada-lovelace/",
					"url": "https://www.linkedin.com/in/ada-lovelace/"
				}`), nil
			},
			openLoginFn: func(_ context.Context, loginURL string, opts ...chrome.ReadOption) (string, error) {
				if loginURL != "https://sandbox.linkedin.com/login" {
					t.Fatalf("unexpected loginURL: %q", loginURL)
				}
				if len(opts) != 1 {
					t.Fatalf("expected WithAuthGuard option to be passed, got %d opts", len(opts))
				}
				if reads != 0 {
					t.Fatalf("expected OpenLogin before any ValidateSession read, got %d reads", reads)
				}
				return "https://sandbox.linkedin.com/feed/", nil
			},
		}
		c := mustNewClient(t, mock, WithBaseURL("https://sandbox.linkedin.com"))

		got, err := c.ForceLogin(context.Background())
		if err != nil {
			t.Fatalf("ForceLogin failed: %v", err)
		}
		if len(mock.loginURLs) != 1 || mock.loginURLs[0] != "https://sandbox.linkedin.com/login" {
			t.Fatalf("unexpected loginURLs: %v", mock.loginURLs)
		}
		if reads != 1 {
			t.Fatalf("expected 1 ValidateSession read after OpenLogin, got %d", reads)
		}
		if !got.Authenticated || got.Slug != "ada-lovelace" || got.MemberID != "99" {
			t.Fatalf("unexpected session: %+v", got)
		}
	})

	t.Run("returns ErrAuthRequired when reader does not implement LoginNavigator", func(t *testing.T) {
		c := mustNewClient(t, readerFunc(func(context.Context, string, string) (json.RawMessage, error) {
			t.Fatal("ValidateSession should not be called when LoginNavigator is missing")
			return nil, nil
		}))

		_, err := c.ForceLogin(context.Background())
		if !errors.Is(err, ErrAuthRequired) {
			t.Fatalf("got %v, want ErrAuthRequired", err)
		}
	})

	t.Run("propagates OpenLogin error without calling ValidateSession", func(t *testing.T) {
		mock := &loginReaderMock{
			readFn: func(context.Context, string, string) (json.RawMessage, error) {
				t.Fatal("ValidateSession should not be called when OpenLogin fails")
				return nil, nil
			},
			openLoginFn: func(context.Context, string, ...chrome.ReadOption) (string, error) {
				return "", chrome.ErrBusy
			},
		}
		c := mustNewClient(t, mock)

		_, err := c.ForceLogin(context.Background())
		if !errors.Is(err, ErrUpstreamBusy) {
			t.Fatalf("got %v, want ErrUpstreamBusy", err)
		}
	})
}
