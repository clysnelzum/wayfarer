package api

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

func withSecurityHeaders() func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			w.Header().Set("X-Content-Type-Options", "nosniff")
			next.ServeHTTP(w, r)
		})
	}
}

func withRecover(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			defer func() {
				if rec := recover(); rec != nil {
					if rec == http.ErrAbortHandler {
						panic(rec)
					}
					if logger != nil {
						logger.Error("http handler panic",
							"method", r.Method,
							"path", r.URL.Path,
							"panic", fmt.Sprint(rec),
						)
					}
					writeError(w, logger, http.StatusInternalServerError, "internal_error", "Internal server error.")
				}
			}()
			next.ServeHTTP(w, r)
		})
	}
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (sr *statusRecorder) WriteHeader(status int) {
	if !sr.wrote {
		sr.status = status
		sr.wrote = true
	}
	sr.ResponseWriter.WriteHeader(status)
}

func (sr *statusRecorder) Write(p []byte) (int, error) {
	if !sr.wrote {
		sr.status = http.StatusOK
		sr.wrote = true
	}
	return sr.ResponseWriter.Write(p)
}

func (sr *statusRecorder) Unwrap() http.ResponseWriter {
	return sr.ResponseWriter
}

func withRequestLog(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if logger == nil {
				next.ServeHTTP(w, r)
				return
			}
			start := time.Now()
			rec := &statusRecorder{ResponseWriter: w}
			next.ServeHTTP(rec, r)
			logger.Info("http request",
				"method", r.Method,
				"path", r.URL.Path,
				"status", rec.status,
				"duration", time.Since(start),
			)
		})
	}
}

type authContextKey struct{}

type authContext struct {
	tokenType string
	rawToken  string
	session   *ValidatedSession
}

func withAuthContext(ctx context.Context, ac authContext) context.Context {
	return context.WithValue(ctx, authContextKey{}, ac)
}

func authContextFromRequest(r *http.Request) (authContext, bool) {
	if r == nil {
		return authContext{}, false
	}
	ac, ok := r.Context().Value(authContextKey{}).(authContext)
	return ac, ok
}

const sessionCookieName = "wayfarer_session"

func isPublicContentPath(path string) bool {
	switch path {
	case "/healthz", "/v1/openapi.json", "/v1/auth/login", "/v1/auth/callback",
		"/v1/jobs", "/v1/jobs/locations", "/v1/jobs/companies":
		return true
	case "/v1/jobs/tracker":
		return false
	}
	if strings.HasPrefix(path, "/v1/jobs/") {
		return !strings.HasPrefix(path, "/v1/jobs/tracker/")
	}
	if strings.HasPrefix(path, "/v1/search/") ||
		strings.HasPrefix(path, "/v1/companies/") ||
		strings.HasPrefix(path, "/v1/schools/") ||
		strings.HasPrefix(path, "/v1/posts/") {
		return true
	}
	if rest, ok := strings.CutPrefix(path, "/v1/profiles/"); ok && rest != "" {
		parts := strings.Split(rest, "/")
		if len(parts) >= 2 && parts[1] == "contact-info" {
			return false
		}
		if len(parts) == 1 && parts[0] != "" {
			return true
		}
		if len(parts) == 2 && parts[0] != "" && parts[1] == "posts" {
			return true
		}
		if len(parts) >= 2 && parts[0] != "" && parts[1] == "details" {
			return true
		}
	}
	return false
}

func extractRequestToken(r *http.Request) (string, bool) {
	authHeader := r.Header.Get("Authorization")
	if authHeader != "" {
		bearer, ok := strings.CutPrefix(authHeader, "Bearer ")
		if !ok {
			return "", true
		}
		return bearer, true
	}
	if cookie, err := r.Cookie(sessionCookieName); err == nil && cookie.Value != "" {
		return cookie.Value, true
	}
	return "", false
}

func withBearerAuth(token string, logger *slog.Logger) func(http.Handler) http.Handler {
	return withValidatedAuth(token, nil, nil, false, logger)
}

func withValidatedAuth(token string, authTokens *AuthTokenStore, service Service, allowPublic bool, logger *slog.Logger) func(http.Handler) http.Handler {
	want := sha256.Sum256([]byte(token))
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/auth/login" || r.URL.Path == "/v1/auth/callback" {
				next.ServeHTTP(w, r)
				return
			}

			got, provided := extractRequestToken(r)
			if !provided {
				if allowPublic && isPublicContentPath(r.URL.Path) {
					next.ServeHTTP(w, r)
					return
				}
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeAuthError(w, logger, http.StatusUnauthorized, "unauthorized", "A valid API token is required.", "/v1/auth/login")
				return
			}
			if got == "" {
				w.Header().Set("WWW-Authenticate", "Bearer")
				writeAuthError(w, logger, http.StatusUnauthorized, "unauthorized", "A valid API token is required.", "/v1/auth/login")
				return
			}

			hash := sha256.Sum256([]byte(got))
			if token != "" && subtle.ConstantTimeCompare(want[:], hash[:]) == 1 {
				ctx := withAuthContext(r.Context(), authContext{
					tokenType: "static",
					rawToken:  got,
				})
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			if authTokens != nil {
				if sess, valid := authTokens.Lookup(got); valid {
					isQueryRoute := strings.HasPrefix(r.URL.Path, "/v1/") && !strings.HasPrefix(r.URL.Path, "/v1/auth/")
					if isQueryRoute && authTokens.NeedsRevalidation(sess) {
						if authSvc, hasAuth := service.(authService); hasAuth {
							account, err := authSvc.ValidateSession(r.Context())
							if err != nil {
								if errors.Is(err, linkedin.ErrAuthRequired) {
									authTokens.Revoke(got)
									w.Header().Set("WWW-Authenticate", "Bearer")
									writeAuthError(w, logger, http.StatusUnauthorized, "session_invalid", "LinkedIn session is no longer valid; re-authenticate via /v1/auth/login", "/v1/auth/login")
									return
								}
								writeResult(w, logger, nil, err)
								return
							}
							authTokens.MarkValidated(got, account)
							if updated, found := authTokens.Lookup(got); found {
								sess = updated
							} else {
								sess.Account = account
							}
						}
					}
					ctx := withAuthContext(r.Context(), authContext{
						tokenType: "session",
						rawToken:  got,
						session:   &sess,
					})
					next.ServeHTTP(w, r.WithContext(ctx))
					return
				}
			}

			w.Header().Set("WWW-Authenticate", "Bearer")
			writeAuthError(w, logger, http.StatusUnauthorized, "unauthorized", "A valid API token is required.", "/v1/auth/login")
		})
	}
}

func withGetOnly(logger *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/v1/auth/logout" {
				if r.Method != http.MethodPost {
					w.Header().Set("Allow", http.MethodPost)
					writeError(w, logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only POST is supported.")
					return
				}
				next.ServeHTTP(w, r)
				return
			}
			if r.Method != http.MethodGet {
				w.Header().Set("Allow", "GET")
				writeError(w, logger, http.StatusMethodNotAllowed, "method_not_allowed", "Only GET is supported.")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
