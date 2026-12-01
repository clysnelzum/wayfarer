package api

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

// Service defines the LinkedIn read operations exposed by the HTTP API.
type Service interface {
	Feed(ctx context.Context, limit int) (linkedin.FeedResults, error)
	Jobs(ctx context.Context, query linkedin.JobQuery) (linkedin.JobResults, error)
	JobLocations(ctx context.Context, query string) (linkedin.JobLocations, error)
	JobCompanies(ctx context.Context, query string) (linkedin.JobCompanies, error)
	PeopleSearch(ctx context.Context, query string, page int) (linkedin.PeopleSearchResults, error)
	CompanySearch(ctx context.Context, query string, page int) (linkedin.CompanySearchResults, error)
	Job(ctx context.Context, id string) (linkedin.Job, error)
	Profile(ctx context.Context, slug string) (linkedin.Profile, error)
	Company(ctx context.Context, slug string) (linkedin.Company, error)
}

// Option configures an API handler constructed with NewHandler.
type Option func(*handlerConfig)

type handlerConfig struct {
	logger      *slog.Logger
	now         func() time.Time
	allowPublic bool
	corsOrigins []string
}

// WithLogger sets the structured logger used for request logs, panic recovery,
// and JSON serialization errors. Defaults to slog.Default().
func WithLogger(logger *slog.Logger) Option {
	return func(cfg *handlerConfig) {
		if logger != nil {
			cfg.logger = logger
		}
	}
}

// WithClock overrides the clock used for source_ref sealing and expiration.
// Defaults to time.Now.
func WithClock(now func() time.Time) Option {
	return func(cfg *handlerConfig) {
		if now != nil {
			cfg.now = now
		}
	}
}

// WithAllowPublic enables dual-mode access where public LinkedIn content
// routes are accessible without authentication while private account routes
// continue to require a valid token.
func WithAllowPublic(allow bool) Option {
	return func(cfg *handlerConfig) {
		cfg.allowPublic = allow
	}
}

// WithCORSOrigins configures the allowed CORS origins. When empty, loopback
// HTTP origins (localhost, 127.0.0.1, [::1]) are allowed by default.
func WithCORSOrigins(origins []string) Option {
	return func(cfg *handlerConfig) {
		cfg.corsOrigins = nil
		for _, o := range origins {
			if trimmed := strings.TrimSpace(o); trimmed != "" {
				cfg.corsOrigins = append(cfg.corsOrigins, trimmed)
			}
		}
	}
}
