package api

import (
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

func withCORS(origins []string, allowLoopbackDefault bool, next http.Handler) http.Handler {
	allowedOrigins := make(map[string]struct{}, len(origins))
	allowWildcard := false
	for _, origin := range origins {
		trimmed := strings.TrimSpace(origin)
		if trimmed == "" {
			continue
		}
		if trimmed == "*" {
			allowWildcard = true
			continue
		}
		allowedOrigins[trimmed] = struct{}{}
	}

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		origin := r.Header.Get("Origin")
		if origin != "" {
			allowed := allowWildcard
			if !allowed {
				_, allowed = allowedOrigins[origin]
			}
			if !allowed && allowLoopbackDefault {
				allowed = isLoopbackOrigin(origin)
			}
			if allowed {
				w.Header().Set("Access-Control-Allow-Origin", origin)
				w.Header().Set("Access-Control-Allow-Credentials", "true")
				w.Header().Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
				w.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type")
				w.Header().Set("Vary", "Origin")
				if r.Method == http.MethodOptions {
					w.WriteHeader(http.StatusNoContent)
					return
				}
			}
		}
		next.ServeHTTP(w, r)
	})
}

func isLoopbackOrigin(origin string) bool {
	if origin == "" || strings.TrimSpace(origin) != origin {
		return false
	}
	u, err := url.Parse(origin)
	if err != nil || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	return isLoopbackHostPort(u)
}

func isLoopbackHostPort(u *url.URL) bool {
	if u == nil || !u.IsAbs() || u.Scheme != "http" || u.User != nil {
		return false
	}
	host := u.Hostname()
	if host != "localhost" && host != "127.0.0.1" && host != "::1" {
		return false
	}
	port := u.Port()
	if port == "" {
		return u.Host == "localhost" || u.Host == "127.0.0.1" || u.Host == "[::1]"
	}
	p, err := strconv.Atoi(port)
	return err == nil && p >= 1 && p <= 65535
}
