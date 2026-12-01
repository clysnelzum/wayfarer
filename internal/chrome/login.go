package chrome

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"
)

const defaultLoginPollInterval = 500 * time.Millisecond

// ReadOption configures a Browser login navigation call.
type ReadOption = Option

// LoginNavigator opens a visible Chrome tab to complete interactive login and
// returns the authenticated landing URL once login succeeds.
type LoginNavigator interface {
	OpenLogin(ctx context.Context, loginURL string, opts ...ReadOption) (string, error)
}

var _ LoginNavigator = (*Browser)(nil)

// OpenLogin opens a visible Chrome tab at loginURL and polls until the session
// reaches an authenticated LinkedIn page or ctx is cancelled.
func (b *Browser) OpenLogin(ctx context.Context, loginURL string, opts ...ReadOption) (string, error) {
	if err := b.validateURL(loginURL); err != nil {
		return "", err
	}
	if err := b.acquireSlot(ctx); err != nil {
		return "", err
	}
	defer b.releaseSlot()

	c, err := b.ensureConnected(ctx)
	if err != nil {
		return "", err
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}

	targetID, err := createTarget(c, false)
	if err != nil {
		return "", err
	}
	defer b.closeTemporaryTarget(c, targetID)

	sessionID, err := attachTarget(ctx, c, targetID)
	if err != nil {
		return "", err
	}

	var nav struct{ ErrorText string }
	if err := c.call(ctx, sessionID, "Page.navigate", map[string]string{"url": loginURL}, &nav); err != nil {
		return "", err
	}
	if nav.ErrorText != "" {
		return "", &NavigationError{ErrorText: nav.ErrorText}
	}

	cfg := browserConfig{
		authGuard:    b.authGuard,
		pollInterval: defaultLoginPollInterval,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	return b.pollLogin(ctx, c, sessionID, buildLoginEvaluateJS(cfg.authGuard), cfg.pollInterval)
}

func buildLoginEvaluateJS(authGuard string) string {
	guard := strings.TrimSpace(authGuard)
	if guard == "" {
		guard = "() => false"
	}
	return fmt.Sprintf(`(() => { const auth = (%s)(); return { auth: Boolean(auth), url: String(location.href || '') }; })()`, guard)
}

func (b *Browser) pollLogin(ctx context.Context, c *cdp, sessionID, js string, interval time.Duration) (string, error) {
	if interval <= 0 {
		interval = defaultLoginPollInterval
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()

	for {
		var evaluated struct {
			Result           struct{ Value json.RawMessage }
			ExceptionDetails json.RawMessage
		}
		err := c.call(ctx, sessionID, "Runtime.evaluate", map[string]any{
			"expression":    js,
			"returnByValue": true,
			"awaitPromise":  true,
		}, &evaluated)
		if err != nil {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			var netErr net.Error
			if errors.As(err, &netErr) {
				return "", err
			}
			// A navigation may replace the JavaScript execution context.
			var protocolErr *CommandError
			if !errors.As(err, &protocolErr) || protocolErr.Code != -32000 {
				return "", err
			}
		} else if len(evaluated.ExceptionDetails) > 0 && string(evaluated.ExceptionDetails) != "null" {
			return "", &ExtractorError{Message: extractExceptionMessage(evaluated.ExceptionDetails)}
		} else if v := evaluated.Result.Value; len(v) > 0 && string(v) != "null" {
			var state struct {
				Auth bool   `json:"auth"`
				URL  string `json:"url"`
			}
			if err := json.Unmarshal(v, &state); err == nil {
				if !state.Auth && isAuthenticatedLinkedInURL(state.URL) {
					return state.URL, nil
				}
			}
		}

		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-tick.C:
		}
	}
}

func isAuthenticatedLinkedInURL(rawURL string) bool {
	if !strings.HasPrefix(rawURL, "https://www.linkedin.com/") {
		return false
	}
	u, err := url.Parse(rawURL)
	if err != nil || u.Scheme != "https" || !strings.EqualFold(u.Host, "www.linkedin.com") {
		return false
	}
	for _, blocked := range []string{"/login", "/uas", "/checkpoint", "/authwall"} {
		if u.Path == blocked || strings.HasPrefix(u.Path, blocked+"/") {
			return false
		}
	}
	return true
}
