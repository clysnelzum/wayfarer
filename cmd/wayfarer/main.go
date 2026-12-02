package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/clysnelzum/wayfarer/docs"
	"github.com/clysnelzum/wayfarer/internal/api"
	"github.com/clysnelzum/wayfarer/internal/cache"
	"github.com/clysnelzum/wayfarer/internal/ratelimit"
	"github.com/clysnelzum/wayfarer/internal/worker"
)

const (
	defaultListenAddr = "127.0.0.1:8765"
	defaultCacheSize  = 2048
	defaultRateLimit  = 120
)

type config struct {
	ListenAddr       string
	AllowNonLoopback bool
	Workers          []string
	WorkerSecret     string
	CORSOrigins      []string
	CacheSize        int
	RateLimit        int
	MediaSecret      string
}

func parseBoolEnv(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true":
		return true
	default:
		return false
	}
}

func parseCSVList(v string) []string {
	if strings.TrimSpace(v) == "" {
		return nil
	}
	var out []string
	for _, part := range strings.Split(v, ",") {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func parsePositiveIntEnv(name, raw string, fallback int) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(trimmed)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("%s must be a positive integer", name)
	}
	return n, nil
}

func validateWorkerEndpoint(endpoint string) error {
	if strings.HasPrefix(endpoint, "unix://") {
		if strings.TrimPrefix(endpoint, "unix://") == "" {
			return fmt.Errorf("invalid worker endpoint %q: empty unix socket path", endpoint)
		}
		return nil
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return fmt.Errorf("invalid worker endpoint %q (expected http://, https://, or unix://)", endpoint)
	}
	return nil
}

func parseConfig(args []string, getenv func(string) string) (config, error) {
	if getenv == nil {
		getenv = os.Getenv
	}

	listenDefault := strings.TrimSpace(getenv("WAYFARER_LISTEN"))
	if listenDefault == "" {
		listenDefault = defaultListenAddr
	}

	cacheSizeDefault, err := parsePositiveIntEnv("WAYFARER_CACHE_SIZE", getenv("WAYFARER_CACHE_SIZE"), defaultCacheSize)
	if err != nil {
		return config{}, err
	}

	rateLimitDefault, err := parsePositiveIntEnv("WAYFARER_RATE_LIMIT", getenv("WAYFARER_RATE_LIMIT"), defaultRateLimit)
	if err != nil {
		return config{}, err
	}

	fs := flag.NewFlagSet("wayfarer", flag.ContinueOnError)
	fs.SetOutput(io.Discard)

	var cfg config
	var workersRaw string
	var corsOriginsRaw string

	fs.StringVar(&cfg.ListenAddr, "listen", listenDefault, "HTTP listen address (loopback only unless -allow-non-loopback is set)")
	fs.BoolVar(&cfg.AllowNonLoopback, "allow-non-loopback", parseBoolEnv(getenv("WAYFARER_ALLOW_NON_LOOPBACK")), "allow binding to non-loopback network interfaces")
	fs.StringVar(&workersRaw, "workers", getenv("WAYFARER_WORKERS"), "comma-separated upstream execution worker endpoints (http://, https://, or unix://)")
	fs.StringVar(&corsOriginsRaw, "cors-origins", getenv("WAYFARER_CORS_ORIGINS"), "comma-separated CORS allowed origins")
	fs.IntVar(&cfg.CacheSize, "cache-size", cacheSizeDefault, "maximum in-memory LRU cache entries")
	fs.IntVar(&cfg.RateLimit, "rate-limit", rateLimitDefault, "per-client-IP rate limit in requests per minute")

	if err := fs.Parse(args); err != nil {
		return config{}, err
	}

	cfg.ListenAddr = strings.TrimSpace(cfg.ListenAddr)
	host, portStr, err := net.SplitHostPort(cfg.ListenAddr)
	if err != nil {
		return config{}, fmt.Errorf("-listen must use a valid host:port: %w", err)
	}
	port, err := strconv.Atoi(portStr)
	if err != nil || port < 0 || port > 65535 {
		return config{}, errors.New("-listen must use a valid numeric port (0-65535)")
	}
	if !cfg.AllowNonLoopback {
		ip := net.ParseIP(host)
		if ip == nil || !ip.IsLoopback() {
			return config{}, errors.New("-listen must use a loopback IP and port unless -allow-non-loopback is set")
		}
	}

	if cfg.CacheSize <= 0 {
		return config{}, errors.New("-cache-size must be a positive integer")
	}
	if cfg.RateLimit <= 0 {
		return config{}, errors.New("-rate-limit must be a positive integer")
	}

	cfg.Workers = parseCSVList(workersRaw)
	if len(cfg.Workers) == 0 {
		return config{}, errors.New("at least one upstream execution worker endpoint is required (-workers or WAYFARER_WORKERS)")
	}
	for _, ep := range cfg.Workers {
		if err := validateWorkerEndpoint(ep); err != nil {
			return config{}, err
		}
	}

	cfg.WorkerSecret = strings.TrimSpace(getenv("WAYFARER_WORKER_SECRET"))
	if len(cfg.WorkerSecret) < 32 {
		return config{}, errors.New("WAYFARER_WORKER_SECRET must be set to a secret of at least 32 characters")
	}

	cfg.CORSOrigins = parseCSVList(corsOriginsRaw)
	cfg.MediaSecret = strings.TrimSpace(getenv("WAYFARER_MEDIA_SECRET"))

	return cfg, nil
}

func run(ctx context.Context, cfg config, logger *slog.Logger) error {
	return runWithReady(ctx, cfg, logger, nil)
}

func runWithReady(ctx context.Context, cfg config, logger *slog.Logger, ready func(addr string)) error {
	if logger == nil {
		logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}

	pool, err := worker.NewPool(cfg.Workers, cfg.WorkerSecret)
	if err != nil {
		return err
	}
	st := cache.New(cfg.CacheSize, nil)
	lim := ratelimit.New(cfg.RateLimit, 0, nil)

	handler, err := api.New(api.Config{
		Workers:     pool,
		Cache:       st,
		Limiter:     lim,
		OpenAPISpec: docs.OpenAPISpec,
		CORSOrigins: cfg.CORSOrigins,
		MediaSecret: cfg.MediaSecret,
		Logger:      logger,
	})
	if err != nil {
		return err
	}

	srv := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           handler,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      45 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}

	ln, err := net.Listen("tcp", srv.Addr)
	if err != nil {
		return err
	}
	if ready != nil {
		ready(ln.Addr().String())
	}

	serveDone := make(chan struct{})
	shutdownErrCh := make(chan error, 1)
	go func() {
		select {
		case <-ctx.Done():
			shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			err := srv.Shutdown(shutdownCtx)
			if err != nil {
				err = errors.Join(err, srv.Close())
			}
			shutdownErrCh <- err
		case <-serveDone:
			shutdownErrCh <- nil
		}
	}()

	logger.Info("Wayfarer v2 listening",
		"addr", ln.Addr().String(),
		"workers", len(cfg.Workers),
		"cache_size", cfg.CacheSize,
		"rate_limit_rpm", cfg.RateLimit,
	)
	serveErr := srv.Serve(ln)
	close(serveDone)
	if errors.Is(serveErr, http.ErrServerClosed) {
		serveErr = nil
	}

	shutdownErr := <-shutdownErrCh
	return errors.Join(serveErr, shutdownErr)
}

func main() {
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := parseConfig(os.Args[1:], os.Getenv)
	if err != nil {
		logger.Error("invalid configuration", "err", err)
		os.Exit(1)
	}

	if err := run(ctx, cfg, logger); err != nil {
		logger.Error("wayfarer stopped with error", "err", err)
		os.Exit(1)
	}
}
