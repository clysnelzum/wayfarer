package chrome

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestOpenLoginImmediateAuthCompletion(t *testing.T) {
	var mu sync.Mutex
	var methods []string
	var capturedCreateParams map[string]any
	var capturedExpr string

	server := startMockCDPServer(t, func(_ *websocket.Conn, req mockCDPRequest) (any, map[string]any, bool) {
		mu.Lock()
		methods = append(methods, req.Method)
		mu.Unlock()

		switch req.Method {
		case "Target.createTarget":
			mu.Lock()
			capturedCreateParams = req.Params
			mu.Unlock()
			return map[string]string{"targetId": "login-target"}, nil, false
		case "Target.attachToTarget":
			return map[string]string{"sessionId": "login-session"}, nil, false
		case "Page.navigate":
			if req.Params["url"] != "https://www.linkedin.com/login" {
				t.Errorf("unexpected navigate url: %v", req.Params["url"])
			}
			return map[string]string{"frameId": "frame-1"}, nil, false
		case "Runtime.evaluate":
			mu.Lock()
			capturedExpr, _ = req.Params["expression"].(string)
			mu.Unlock()
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"auth": false,
						"url":  "https://www.linkedin.com/feed/",
					},
				},
			}, nil, false
		case "Target.closeTarget":
			return map[string]bool{"success": true}, nil, false
		default:
			t.Errorf("unexpected CDP method %s", req.Method)
			return struct{}{}, nil, false
		}
	})
	defer server.Close()

	guard := `() => /^\/login/.test(location.pathname)`
	b, err := New("ws" + strings.TrimPrefix(server.URL, "http") + "/devtools/browser/test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	gotURL, err := b.OpenLogin(ctx, "https://www.linkedin.com/login", WithAuthGuard(guard))
	if err != nil {
		t.Fatalf("OpenLogin failed: %v", err)
	}
	if gotURL != "https://www.linkedin.com/feed/" {
		t.Fatalf("got URL %q, want %q", gotURL, "https://www.linkedin.com/feed/")
	}

	mu.Lock()
	defer mu.Unlock()
	if capturedCreateParams["url"] != "about:blank" || capturedCreateParams["background"] != false {
		t.Fatalf("expected visible tab creation (background=false), got %v", capturedCreateParams)
	}
	if !strings.Contains(capturedExpr, guard) {
		t.Fatalf("expected auth guard in Runtime.evaluate expression, got %s", capturedExpr)
	}
	wantMethods := []string{"Target.createTarget", "Target.attachToTarget", "Page.navigate", "Runtime.evaluate", "Target.closeTarget"}
	if !reflect.DeepEqual(methods, wantMethods) {
		t.Fatalf("got CDP methods %v, want %v", methods, wantMethods)
	}
}

func TestOpenLoginPollsFromLoginToAuthenticated(t *testing.T) {
	var evalCount atomic.Int32
	var closed atomic.Bool

	server := startMockCDPServer(t, func(_ *websocket.Conn, req mockCDPRequest) (any, map[string]any, bool) {
		switch req.Method {
		case "Runtime.evaluate":
			switch evalCount.Add(1) {
			case 1:
				return nil, map[string]any{"code": -32000, "message": "Execution context was destroyed"}, false
			case 2:
				return map[string]any{
					"result": map[string]any{
						"value": map[string]any{
							"auth": true,
							"url":  "https://www.linkedin.com/login",
						},
					},
				}, nil, false
			case 3:
				// Even if auth is false, checkpoint/login paths must keep polling.
				return map[string]any{
					"result": map[string]any{
						"value": map[string]any{
							"auth": false,
							"url":  "https://www.linkedin.com/checkpoint/challenge",
						},
					},
				}, nil, false
			default:
				return map[string]any{
					"result": map[string]any{
						"value": map[string]any{
							"auth": false,
							"url":  "https://www.linkedin.com/in/alice/",
						},
					},
				}, nil, false
			}
		case "Target.closeTarget":
			closed.Store(true)
			return map[string]bool{"success": true}, nil, false
		default:
			return defaultMockCDPReply(req)
		}
	})
	defer server.Close()

	b, err := New(
		"ws"+strings.TrimPrefix(server.URL, "http")+"/devtools/browser/test",
		WithAuthGuard(`() => false`),
	)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()

	gotURL, err := b.OpenLogin(ctx, "https://www.linkedin.com/login", WithPollInterval(10*time.Millisecond))
	if err != nil {
		t.Fatalf("OpenLogin failed: %v", err)
	}
	if gotURL != "https://www.linkedin.com/in/alice/" {
		t.Fatalf("got URL %q, want %q", gotURL, "https://www.linkedin.com/in/alice/")
	}
	if evalCount.Load() != 4 {
		t.Fatalf("expected 4 Runtime.evaluate polls, got %d", evalCount.Load())
	}
	if !closed.Load() {
		t.Fatal("expected Target.closeTarget cleanup")
	}
}

func TestOpenLoginRejectsInvalidURL(t *testing.T) {
	var dialed atomic.Bool
	server := startMockCDPServer(t, func(_ *websocket.Conn, req mockCDPRequest) (any, map[string]any, bool) {
		dialed.Store(true)
		return defaultMockCDPReply(req)
	})
	defer server.Close()

	b, err := New("ws" + strings.TrimPrefix(server.URL, "http") + "/devtools/browser/test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	for _, badURL := range []string{
		"",
		"http://www.linkedin.com/login",
		"https://evil.example.com/login",
		"https://user:pass@www.linkedin.com/login",
		"://invalid",
	} {
		if _, err := b.OpenLogin(ctx, badURL); err == nil {
			t.Fatalf("expected OpenLogin to reject invalid URL %q", badURL)
		}
	}
	if dialed.Load() {
		t.Fatal("expected invalid URLs to be rejected before dialing CDP")
	}
}

func TestOpenLoginContextTimeout(t *testing.T) {
	var closed atomic.Bool
	server := startMockCDPServer(t, func(_ *websocket.Conn, req mockCDPRequest) (any, map[string]any, bool) {
		switch req.Method {
		case "Runtime.evaluate":
			return map[string]any{
				"result": map[string]any{
					"value": map[string]any{
						"auth": true,
						"url":  "https://www.linkedin.com/login",
					},
				},
			}, nil, false
		case "Target.closeTarget":
			closed.Store(true)
			return map[string]bool{"success": true}, nil, false
		default:
			return defaultMockCDPReply(req)
		}
	})
	defer server.Close()

	b, err := New("ws" + strings.TrimPrefix(server.URL, "http") + "/devtools/browser/test")
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()

	_, err = b.OpenLogin(ctx, "https://www.linkedin.com/login", WithPollInterval(10*time.Millisecond))
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want context.DeadlineExceeded", err)
	}
	if !closed.Load() {
		t.Fatal("expected Target.closeTarget cleanup after timeout")
	}
}
