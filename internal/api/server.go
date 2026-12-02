package api

import (
	"errors"
	"log/slog"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/clysnelzum/wayfarer/internal/cache"
	"github.com/clysnelzum/wayfarer/internal/ratelimit"
	"github.com/clysnelzum/wayfarer/internal/worker"
)

// Config configures the stateless REST v2 API handler.
type Config struct {
	Workers     worker.Client
	Cache       *cache.Store
	Limiter     *ratelimit.Limiter
	OpenAPISpec []byte
	CORSOrigins []string
	MediaSecret string
	Logger      *slog.Logger
	Now         func() time.Time
}

// Envelope is the standard success response wrapper for v2 endpoints.
type Envelope struct {
	Data any  `json:"data"`
	Meta Meta `json:"meta"`
}

// Meta carries caching and timing metadata for v2 responses.
type Meta struct {
	Cache      string `json:"cache,omitempty"`
	FetchedAt  string `json:"fetched_at"`
	DurationMS int64  `json:"duration_ms,omitempty"`
}

type server struct {
	workers     worker.Client
	cache       *cache.Store
	limiter     *ratelimit.Limiter
	sessions    *SessionStore
	mediaSigner *MediaSigner
	openAPISpec []byte
	logger      *slog.Logger
	now         func() time.Time
}

// New constructs the REST v2 API http.Handler with security headers, panic recovery,
// CORS, rate limiting, and all /v2/* route handlers.
func New(cfg Config) (http.Handler, error) {
	if cfg.Workers == nil {
		return nil, errors.New("api: workers client is required")
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if cfg.Cache == nil {
		cfg.Cache = cache.New(1024, cfg.Now)
	}
	if cfg.Limiter == nil {
		cfg.Limiter = ratelimit.New(120, 30, cfg.Now)
	}
	if cfg.Logger == nil {
		cfg.Logger = slog.Default()
	}

	s := &server{
		workers:     cfg.Workers,
		cache:       cfg.Cache,
		limiter:     cfg.Limiter,
		sessions:    NewSessionStore(cfg.Now),
		mediaSigner: NewMediaSigner(cfg.MediaSecret, cfg.Now),
		openAPISpec: cfg.OpenAPISpec,
		logger:      cfg.Logger,
		now:         cfg.Now,
	}

	mux := http.NewServeMux()
	s.registerRoutes(mux)

	return s.withSecurityHeaders(
		s.withRecover(
			withCORS(cfg.CORSOrigins, s.withRateLimit(mux)),
		),
	), nil
}

func (s *server) registerRoutes(mux *http.ServeMux) {
	// System
	mux.HandleFunc("GET /healthz", s.handleHealthz)
	mux.HandleFunc("GET /v2/status", s.handleStatus)
	mux.HandleFunc("GET /v2/openapi.json", s.handleOpenAPISpec)
	mux.HandleFunc("GET /v2/media", s.handleMedia)

	// Auth & Account
	mux.HandleFunc("POST /v2/auth/sessions", s.handleCreateSession)
	mux.HandleFunc("GET /v2/auth/session", s.handleGetSession)
	mux.HandleFunc("DELETE /v2/auth/session", s.handleDeleteSession)
	mux.HandleFunc("GET /v2/me", s.handleMe)
	mux.HandleFunc("GET /v2/me/settings", s.handleMeSettings)

	// Profiles
	mux.HandleFunc("GET /v2/profiles/{slug}", s.handleProfile)
	mux.HandleFunc("GET /v2/profiles/{slug}/sections/{section}", s.handleProfileSection)
	mux.HandleFunc("GET /v2/profiles/{slug}/contact", s.handleProfileContact)
	mux.HandleFunc("GET /v2/profiles/{slug}/network", s.handleProfileNetwork)
	mux.HandleFunc("GET /v2/profiles/{slug}/skills", s.handleProfileSkills)
	mux.HandleFunc("GET /v2/profiles/{slug}/posts", s.handleProfilePosts)
	mux.HandleFunc("POST /v2/profiles/{urn}/follow", s.handleProfileFollow)
	mux.HandleFunc("DELETE /v2/profiles/{urn}/follow", s.handleProfileUnfollow)

	// Companies & Schools
	mux.HandleFunc("GET /v2/companies/{slug}", s.handleCompany)
	mux.HandleFunc("GET /v2/companies/{id}/jobs", s.handleCompanyJobs)
	mux.HandleFunc("GET /v2/companies/{id}/people", s.handleCompanyPeople)
	mux.HandleFunc("GET /v2/companies/{slug}/posts", s.handleCompanyPosts)
	mux.HandleFunc("POST /v2/companies/{id}/follow", s.handleCompanyFollow)
	mux.HandleFunc("DELETE /v2/companies/{id}/follow", s.handleCompanyUnfollow)
	mux.HandleFunc("GET /v2/schools/{slug}", s.handleSchool)

	// Jobs
	mux.HandleFunc("GET /v2/jobs", s.handleJobsSearch)
	mux.HandleFunc("GET /v2/jobs/recommended", s.handleJobsRecommended)
	mux.HandleFunc("GET /v2/jobs/saved", s.handleJobsSaved)
	mux.HandleFunc("GET /v2/jobs/applied", s.handleJobsApplied)
	mux.HandleFunc("GET /v2/jobs/tracker", s.handleJobsTracker)
	mux.HandleFunc("GET /v2/jobs/preferences", s.handleJobsPreferences)
	mux.HandleFunc("GET /v2/jobs/locations", s.handleJobsLocations)
	mux.HandleFunc("GET /v2/jobs/companies", s.handleJobsCompanies)
	mux.HandleFunc("GET /v2/jobs/{id}", s.handleJobDetail)
	mux.HandleFunc("POST /v2/jobs/{id}/saved", s.handleJobSave)
	mux.HandleFunc("DELETE /v2/jobs/{id}/saved", s.handleJobUnsave)

	// Feed & Posts
	mux.HandleFunc("GET /v2/feed", s.handleFeed)
	mux.HandleFunc("POST /v2/posts", s.handlePostCreate)
	mux.HandleFunc("GET /v2/posts/{id}", s.handlePostGet)
	mux.HandleFunc("DELETE /v2/posts/{id}", s.handlePostDelete)
	mux.HandleFunc("GET /v2/posts/{id}/comments", s.handlePostComments)
	mux.HandleFunc("POST /v2/posts/{id}/comments", s.handlePostCommentCreate)
	mux.HandleFunc("GET /v2/posts/{id}/reactions", s.handlePostReactions)
	mux.HandleFunc("POST /v2/posts/{id}/reactions", s.handlePostReact)
	mux.HandleFunc("DELETE /v2/posts/{id}/reactions", s.handlePostUnreact)

	// Search
	mux.HandleFunc("GET /v2/search/{vertical}", s.handleSearch)

	// Notifications, Network & Messaging
	mux.HandleFunc("GET /v2/notifications", s.handleNotifications)
	mux.HandleFunc("GET /v2/notifications/badge", s.handleNotificationsBadge)
	mux.HandleFunc("POST /v2/notifications/{urn}/read", s.handleNotificationMarkRead)
	mux.HandleFunc("GET /v2/network/connections", s.handleNetworkConnections)
	mux.HandleFunc("DELETE /v2/network/connections/{urn}", s.handleNetworkConnectionRemove)
	mux.HandleFunc("GET /v2/network/invitations", s.handleNetworkInvitations)
	mux.HandleFunc("POST /v2/network/invitations", s.handleNetworkInvite)
	mux.HandleFunc("POST /v2/network/invitations/{id}/respond", s.handleNetworkInvitationRespond)
	mux.HandleFunc("GET /v2/messaging/conversations", s.handleMessagingConversations)
	mux.HandleFunc("GET /v2/messaging/conversations/{urn}/messages", s.handleMessagingMessages)
	mux.HandleFunc("POST /v2/messaging/conversations/{urn}/messages", s.handleMessagingSend)
	mux.HandleFunc("GET /v2/messaging/counts", s.handleMessagingCounts)
	mux.HandleFunc("POST /v2/messaging/seen", s.handleMessagingSeen)
}

func (s *server) withSecurityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *server) withRecover(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if rec := recover(); rec != nil {
				s.logger.Error("panic recovered", "error", rec, "method", r.Method, "path", r.URL.Path)
				writeProblem(w, Problem{
					Status: http.StatusInternalServerError,
					Code:   "internal_error",
					Detail: "internal server error",
				})
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func (s *server) withRateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		allowed, remaining, retryAfter := s.limiter.Allow(clientIP(r))
		w.Header().Set("RateLimit-Limit", strconv.Itoa(s.limiter.Limit()))
		w.Header().Set("RateLimit-Remaining", strconv.Itoa(remaining))
		if !allowed {
			retrySec := max(int(math.Ceil(retryAfter.Seconds())), 1)
			writeProblem(w, Problem{
				Status:     http.StatusTooManyRequests,
				Code:       "rate_limited",
				Detail:     "rate limit exceeded",
				Retryable:  true,
				RetryAfter: retrySec,
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}

func clientIP(r *http.Request) string {
	if xff := strings.TrimSpace(r.Header.Get("X-Forwarded-For")); xff != "" {
		if first, _, ok := strings.Cut(xff, ","); ok {
			xff = first
		}
		if trimmed := strings.TrimSpace(xff); trimmed != "" {
			return trimmed
		}
	}
	if xri := strings.TrimSpace(r.Header.Get("X-Real-IP")); xri != "" {
		return xri
	}
	if host, _, err := net.SplitHostPort(strings.TrimSpace(r.RemoteAddr)); err == nil && host != "" {
		return host
	}
	if addr := strings.TrimSpace(r.RemoteAddr); addr != "" {
		return addr
	}
	return "unknown"
}
