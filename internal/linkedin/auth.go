package linkedin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/clysnelzum/wayfarer/internal/chrome"
	"github.com/clysnelzum/wayfarer/internal/linkedin/scripts"
)

// ViewerSession describes the authenticated LinkedIn viewer session.
type ViewerSession struct {
	Authenticated bool   `json:"authenticated"`
	MemberID      string `json:"member_id,omitempty"`
	Slug          string `json:"slug,omitempty"`
	Name          string `json:"name,omitempty"`
	Headline      string `json:"headline,omitempty"`
	ProfileURL    string `json:"profile_url,omitempty"`
	Premium       bool   `json:"premium,omitempty"`
	URL           string `json:"url,omitempty"`
}

// ValidateSession verifies the current browser session against LinkedIn and
// returns the authenticated viewer identity.
func (c *Client) ValidateSession(ctx context.Context) (ViewerSession, error) {
	if err := c.ensureReady(); err != nil {
		return ViewerSession{}, err
	}
	inv, err := c.scripts.Build(scripts.ScriptAuthSession)
	if err != nil {
		return ViewerSession{}, err
	}
	body, err := c.readRaw(ctx, false, "/in/me/", inv.Expression)
	if err != nil {
		return ViewerSession{}, err
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		cerr := contractError("auth_session", "empty or null browser payload", nil)
		c.logContractError("auth_session", cerr)
		return ViewerSession{}, cerr
	}
	var session ViewerSession
	if err := json.Unmarshal(trimmed, &session); err != nil {
		cerr := contractError("auth_session", "decode browser JSON", err)
		c.logContractError("auth_session", cerr)
		return ViewerSession{}, cerr
	}
	if !session.Authenticated {
		return ViewerSession{}, ErrAuthRequired
	}
	return session, nil
}

// Me returns the currently authenticated LinkedIn viewer session.
func (c *Client) Me(ctx context.Context) (ViewerSession, error) {
	return c.ValidateSession(ctx)
}

// Login ensures an authenticated LinkedIn session, opening an interactive
// visible browser tab when authentication is required.
func (c *Client) Login(ctx context.Context) (ViewerSession, error) {
	session, err := c.ValidateSession(ctx)
	if err == nil {
		return session, nil
	}
	if !errors.Is(err, ErrAuthRequired) {
		return ViewerSession{}, err
	}
	return c.openLoginAndValidate(ctx, err)
}

// ForceLogin always navigates Chrome to the LinkedIn login page before
// validating and returning the resulting viewer session.
func (c *Client) ForceLogin(ctx context.Context) (ViewerSession, error) {
	if err := c.ensureReady(); err != nil {
		return ViewerSession{}, err
	}
	return c.openLoginAndValidate(ctx, ErrAuthRequired)
}

func (c *Client) openLoginAndValidate(ctx context.Context, baseErr error) (ViewerSession, error) {
	nav, ok := c.reader.(chrome.LoginNavigator)
	if !ok {
		return ViewerSession{}, fmt.Errorf("%w: browser reader does not support interactive login", baseErr)
	}
	if _, err := nav.OpenLogin(ctx, c.baseURL+"/login", chrome.WithAuthGuard(c.scripts.AuthGuard())); err != nil {
		return ViewerSession{}, translateTransportError(err)
	}
	return c.ValidateSession(ctx)
}
