package api

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

const (
	linkedInLoginURL    = "https://www.linkedin.com/login"
	sessionCookieMaxAge = 86400
)

type authService interface {
	ValidateSession(ctx context.Context) (linkedin.ViewerSession, error)
	Login(ctx context.Context) (linkedin.ViewerSession, error)
	Me(ctx context.Context) (linkedin.ViewerSession, error)
}

type forceLoginService interface {
	ForceLogin(ctx context.Context) (linkedin.ViewerSession, error)
}

type authTokenResponse struct {
	Token     string                 `json:"token"`
	TokenType string                 `json:"token_type"`
	Validated bool                   `json:"validated"`
	ExpiresAt string                 `json:"expires_at"`
	Account   linkedin.ViewerSession `json:"account"`
}

type authStatusResponse struct {
	Authenticated bool                    `json:"authenticated"`
	TokenType     string                  `json:"token_type"`
	Validated     bool                    `json:"validated"`
	ExpiresAt     string                  `json:"expires_at,omitempty"`
	Account       *linkedin.ViewerSession `json:"account,omitempty"`
	LoginURL      string                  `json:"login_url,omitempty"`
}

type authLogoutResponse struct {
	Revoked bool `json:"revoked"`
}

func (h *handler) requireAuthService(w http.ResponseWriter) (authService, bool) {
	svc, ok := h.service.(authService)
	if !ok {
		writeError(w, h.logger, http.StatusServiceUnavailable, "auth_unavailable", "Authentication service is unavailable.")
		return nil, false
	}
	return svc, true
}

func setSessionCookie(w http.ResponseWriter, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   sessionCookieMaxAge,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func clearSessionCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    "",
		Path:     "/",
		MaxAge:   -1,
		HttpOnly: true,
		SameSite: http.SameSiteLaxMode,
	})
}

func (h *handler) issueAuthTokenResponse(w http.ResponseWriter, r *http.Request, account linkedin.ViewerSession, returnTo string) {
	if h.authTokens == nil {
		writeError(w, h.logger, http.StatusInternalServerError, "internal_error", "Session token store is not initialized.")
		return
	}
	token, session, err := h.authTokens.Issue(account)
	if err != nil {
		if h.logger != nil {
			h.logger.Error("issue auth token", "error", err)
		}
		writeError(w, h.logger, http.StatusInternalServerError, "internal_error", "Failed to issue session token.")
		return
	}
	setSessionCookie(w, token)
	if returnTo != "" {
		http.Redirect(w, r, returnTo+"#token="+url.QueryEscape(token), http.StatusFound)
		return
	}
	writeJSON(w, h.logger, http.StatusOK, authTokenResponse{
		Token:     token,
		TokenType: "Bearer",
		Validated: true,
		ExpiresAt: session.ExpiresAt.UTC().Format(time.RFC3339),
		Account:   session.Account,
	})
}

func parseBoolFlagValue(raw string) (bool, bool) {
	switch raw {
	case "true", "1":
		return true, true
	case "false", "0":
		return false, true
	default:
		return false, false
	}
}

func parseOptionalBoolFlag(values url.Values, key string) (bool, bool) {
	if len(values) == 0 {
		return false, true
	}
	entries, exists := values[key]
	if !exists || len(values) != 1 || len(entries) != 1 {
		return false, false
	}
	return parseBoolFlagValue(entries[0])
}

func validateLoopbackReturnTo(raw string) (string, bool) {
	if raw == "" || strings.ContainsAny(raw, " \t\r\n") {
		return "", false
	}
	u, err := url.Parse(raw)
	if err != nil || u.Fragment != "" || !isLoopbackHostPort(u) {
		return "", false
	}
	return raw, true
}

func parseAuthLoginQuery(values url.Values) (redirect, forceLogin bool, returnTo string, errMsg string) {
	for key, entries := range values {
		if len(entries) != 1 {
			return false, false, "", "Login query parameters must be supplied once."
		}
		switch key {
		case "redirect":
			val, ok := parseBoolFlagValue(entries[0])
			if !ok {
				return false, false, "", "redirect must be a boolean."
			}
			redirect = val
		case "force_login":
			val, ok := parseBoolFlagValue(entries[0])
			if !ok {
				return false, false, "", "force_login must be a boolean."
			}
			forceLogin = val
		case "return_to":
			validated, ok := validateLoopbackReturnTo(entries[0])
			if !ok {
				return false, false, "", "return_to must be an http://localhost, http://127.0.0.1, or http://[::1] URL."
			}
			returnTo = validated
		default:
			return false, false, "", "Unsupported login query parameter."
		}
	}
	return redirect, forceLogin, returnTo, ""
}

func (h *handler) handleAuthLogin(w http.ResponseWriter, r *http.Request) {
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	redirect, forceLogin, returnTo, errMsg := parseAuthLoginQuery(query)
	if errMsg != "" {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", errMsg)
		return
	}
	if redirect {
		http.Redirect(w, r, linkedInLoginURL, http.StatusFound)
		return
	}
	svc, ok := h.requireAuthService(w)
	if !ok {
		return
	}
	var (
		session linkedin.ViewerSession
		err     error
	)
	if forceLogin {
		if fl, ok := svc.(forceLoginService); ok {
			session, err = fl.ForceLogin(r.Context())
		} else {
			session, err = svc.Login(r.Context())
		}
	} else {
		session, err = svc.Login(r.Context())
	}
	if err != nil {
		writeResult(w, h.logger, nil, err)
		return
	}
	h.issueAuthTokenResponse(w, r, session, returnTo)
}

func (h *handler) handleAuthCallback(w http.ResponseWriter, r *http.Request) {
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	returnTo := ""
	if len(query) > 0 {
		entries, exists := query["return_to"]
		if !exists || len(query) != 1 || len(entries) != 1 {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Only an optional return_to parameter is supported.")
			return
		}
		validated, valid := validateLoopbackReturnTo(entries[0])
		if !valid {
			writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "return_to must be an http://localhost, http://127.0.0.1, or http://[::1] URL.")
			return
		}
		returnTo = validated
	}
	svc, ok := h.requireAuthService(w)
	if !ok {
		return
	}
	session, err := svc.ValidateSession(r.Context())
	if err != nil {
		if errors.Is(err, linkedin.ErrAuthRequired) {
			writeError(w, h.logger, http.StatusUnauthorized, "auth_required", "LinkedIn login not completed; visit /v1/auth/login")
			return
		}
		writeResult(w, h.logger, nil, err)
		return
	}
	h.issueAuthTokenResponse(w, r, session, returnTo)
}

func (h *handler) handleAuthStatus(w http.ResponseWriter, r *http.Request) {
	query, ok := h.parseRawQuery(w, r)
	if !ok {
		return
	}
	live, valid := parseOptionalBoolFlag(query, "live")
	if !valid {
		writeError(w, h.logger, http.StatusBadRequest, "invalid_query", "Only an optional boolean live parameter is supported.")
		return
	}

	authCtx, _ := authContextFromRequest(r)
	if authCtx.tokenType == "session" && authCtx.session != nil {
		sess := *authCtx.session
		needsRevalidation := h.authTokens != nil && h.authTokens.NeedsRevalidation(sess)
		if live || needsRevalidation {
			svc, hasAuth := h.service.(authService)
			if hasAuth {
				account, err := svc.ValidateSession(r.Context())
				if err == nil {
					if h.authTokens != nil {
						h.authTokens.MarkValidated(authCtx.rawToken, account)
						if updated, found := h.authTokens.Lookup(authCtx.rawToken); found {
							sess = updated
						} else {
							sess.Account = account
						}
					} else {
						sess.Account = account
					}
					writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
						Authenticated: true,
						TokenType:     "session",
						Validated:     true,
						ExpiresAt:     sess.ExpiresAt.UTC().Format(time.RFC3339),
						Account:       &sess.Account,
					})
					return
				}
				if errors.Is(err, linkedin.ErrAuthRequired) {
					if h.authTokens != nil {
						h.authTokens.Revoke(authCtx.rawToken)
					}
					writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
						Authenticated: false,
						TokenType:     "session",
						Validated:     false,
						LoginURL:      "/v1/auth/login",
					})
					return
				}
				writeResult(w, h.logger, nil, err)
				return
			}
			if live {
				writeError(w, h.logger, http.StatusServiceUnavailable, "auth_unavailable", "Authentication service is unavailable.")
				return
			}
		}

		writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
			Authenticated: true,
			TokenType:     "session",
			Validated:     !needsRevalidation,
			ExpiresAt:     sess.ExpiresAt.UTC().Format(time.RFC3339),
			Account:       &sess.Account,
		})
		return
	}

	if live {
		svc, ok := h.requireAuthService(w)
		if !ok {
			return
		}
		account, err := svc.ValidateSession(r.Context())
		if err == nil {
			writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
				Authenticated: true,
				TokenType:     "static",
				Validated:     true,
				Account:       &account,
			})
			return
		}
		if errors.Is(err, linkedin.ErrAuthRequired) {
			writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
				Authenticated: true,
				TokenType:     "static",
				Validated:     false,
				LoginURL:      "/v1/auth/login",
			})
			return
		}
		writeResult(w, h.logger, nil, err)
		return
	}

	writeJSON(w, h.logger, http.StatusOK, authStatusResponse{
		Authenticated: true,
		TokenType:     "static",
		Validated:     false,
	})
}

func (h *handler) handleAuthLogout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeError(w, h.logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only POST is supported.")
		return
	}
	if !h.rejectQueryParams(w, r) {
		return
	}
	if h.authTokens != nil {
		if authCtx, ok := authContextFromRequest(r); ok && authCtx.rawToken != "" {
			h.authTokens.Revoke(authCtx.rawToken)
		} else if token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); ok {
			h.authTokens.Revoke(token)
		} else if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
			h.authTokens.Revoke(cookie.Value)
		}
	}
	clearSessionCookie(w)
	writeJSON(w, h.logger, http.StatusOK, authLogoutResponse{Revoked: true})
}

func (h *handler) handleMe(w http.ResponseWriter, r *http.Request) {
	if !h.rejectQueryParams(w, r) {
		return
	}
	svc, ok := h.requireAuthService(w)
	if !ok {
		return
	}
	session, err := svc.Me(r.Context())
	writeResult(w, h.logger, session, err)
}
