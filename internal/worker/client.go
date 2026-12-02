// Package worker implements an HMAC-authenticated multi-worker HTTP and
// Unix-domain-socket client pool with least-busy routing, circuit breaking,
// and user-session affinity.
package worker

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	headerTimestamp = "X-Workey-Timestamp"
	headerSignature = "X-Workey-Signature"

	defaultTimeout      = 30 * time.Second
	defaultMaxBodyBytes = int64(12 << 20) // 12 MiB
	defaultCooldown     = 15 * time.Second
	maxCooldown         = 5 * time.Minute
)

// ExecuteRequest is the wire request sent to an upstream worker's POST /v1/execute.
type ExecuteRequest struct {
	Operation string         `json:"operation"`
	Params    map[string]any `json:"params,omitempty"`
	SessionID string         `json:"session_id,omitempty"`
}

// ExecuteResult is the wire response returned by POST /v1/execute.
type ExecuteResult struct {
	Operation    string          `json:"operation"`
	Script       string          `json:"script"`
	ScriptDigest string          `json:"script_digest"`
	DurationMS   int64           `json:"duration_ms"`
	Data         json.RawMessage `json:"data"`
}

// CreateSessionRequest is the wire request sent to POST /v1/sessions.
type CreateSessionRequest struct {
	LiAt       string `json:"li_at"`
	JSESSIONID string `json:"jsessionid"`
	BCookie    string `json:"bcookie,omitempty"`
	BSCookie   string `json:"bscookie,omitempty"`
	Proxy      string `json:"proxy,omitempty"`
	UserAgent  string `json:"user_agent,omitempty"`
	TTLSeconds int    `json:"ttl_seconds,omitempty"`
}

// CreateSessionResult is the wire response returned by POST /v1/sessions.
type CreateSessionResult struct {
	SessionID string          `json:"session_id"`
	Account   json.RawMessage `json:"account"`
	WorkerID  string          `json:"-"`
}

// HealthResponse is the wire response returned by GET /v1/health.
type HealthResponse struct {
	OK                bool   `json:"ok"`
	State             string `json:"state"`
	SessionsTotal     int    `json:"sessions_total"`
	SessionsHealthy   int    `json:"sessions_healthy"`
	SessionsCooldown  int    `json:"sessions_cooldown"`
	SessionsUnhealthy int    `json:"sessions_unhealthy"`
	ActiveLeases      int    `json:"active_leases"`
	UserSessions      int    `json:"user_sessions"`
	ScriptsDigest     string `json:"scripts_digest"`
	OperationsCount   int    `json:"operations_count"`
}

// MediaResult holds a streamed media payload fetched through an upstream worker.
type MediaResult struct {
	Body        []byte
	ContentType string
}

// RemoteError represents a structured error returned by an upstream worker.
type RemoteError struct {
	Status    int
	Code      string
	Message   string
	Retryable bool
}

func (e *RemoteError) Error() string {
	return fmt.Sprintf("%s: %s", e.Code, e.Message)
}

// ErrNoHealthyWorker is returned when every worker in the pool is open/tripped.
var ErrNoHealthyWorker = errors.New("no healthy upstream worker available")

// NodeStatus describes the live health and circuit-breaker state of one worker node.
type NodeStatus struct {
	ID            string `json:"id"`
	Endpoint      string `json:"endpoint"`
	State         string `json:"state"`
	InFlight      int    `json:"in_flight"`
	Failures      int    `json:"consecutive_failures"`
	CooldownUntil string `json:"cooldown_until,omitempty"`
}

// Client is the interface used by the REST API layer to talk to upstream workers.
type Client interface {
	Execute(ctx context.Context, req ExecuteRequest, workerID string) (ExecuteResult, error)
	CreateSession(ctx context.Context, req CreateSessionRequest) (CreateSessionResult, error)
	DeleteSession(ctx context.Context, sessionID, workerID string) error
	FetchMedia(ctx context.Context, rawURL string) (MediaResult, error)
	Status() []NodeStatus
}

type node struct {
	id         string
	endpoint   string
	baseURL    string
	httpClient *http.Client

	inFlight      int
	failures      int
	cooldownUntil time.Time
	lastUsed      time.Time
}

// PoolOption configures a Pool.
type PoolOption func(*Pool)

// WithTimeout overrides the per-request HTTP timeout (default 30s).
func WithTimeout(d time.Duration) PoolOption {
	return func(p *Pool) {
		if d > 0 {
			p.timeout = d
		}
	}
}

// WithClock overrides the clock used for HMAC timestamps and circuit breakers.
func WithClock(fn func() time.Time) PoolOption {
	return func(p *Pool) {
		if fn != nil {
			p.now = fn
		}
	}
}

// Pool manages one or more upstream execution workers over HTTP or Unix sockets.
type Pool struct {
	secret  string
	timeout time.Duration
	now     func() time.Time

	mu    sync.Mutex
	nodes []*node
	byID  map[string]*node
}

var _ Client = (*Pool)(nil)

// NewPool creates an HMAC-authenticated worker pool from one or more endpoints
// (http://host:port, https://host:port, or unix:///path/to/socket).
func NewPool(endpoints []string, secret string, opts ...PoolOption) (*Pool, error) {
	secret = strings.TrimSpace(secret)
	if len(secret) < 32 {
		return nil, errors.New("worker: secret must be at least 32 characters")
	}
	if len(endpoints) == 0 {
		return nil, errors.New("worker: at least one worker endpoint is required")
	}

	p := &Pool{
		secret:  secret,
		timeout: defaultTimeout,
		now:     time.Now,
		byID:    make(map[string]*node, len(endpoints)),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(p)
		}
	}

	for i, raw := range endpoints {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		n, err := buildNode(fmt.Sprintf("worker-%d", i+1), raw, p.timeout)
		if err != nil {
			return nil, err
		}
		p.nodes = append(p.nodes, n)
		p.byID[n.id] = n
	}
	if len(p.nodes) == 0 {
		return nil, errors.New("worker: at least one non-empty worker endpoint is required")
	}
	return p, nil
}

func buildNode(id, endpoint string, timeout time.Duration) (*node, error) {
	if strings.HasPrefix(endpoint, "unix://") {
		sockPath := strings.TrimPrefix(endpoint, "unix://")
		if sockPath == "" {
			return nil, fmt.Errorf("worker: empty unix socket path in %q", endpoint)
		}
		tr := &http.Transport{
			DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
				var d net.Dialer
				return d.DialContext(ctx, "unix", sockPath)
			},
			MaxIdleConns:        64,
			MaxIdleConnsPerHost: 64,
			IdleConnTimeout:     90 * time.Second,
		}
		return &node{
			id:         id,
			endpoint:   endpoint,
			baseURL:    "http://unix",
			httpClient: &http.Client{Transport: tr, Timeout: timeout},
		}, nil
	}

	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("worker: invalid endpoint %q (expected http://, https://, or unix://)", endpoint)
	}
	tr := &http.Transport{
		MaxIdleConns:        64,
		MaxIdleConnsPerHost: 64,
		IdleConnTimeout:     90 * time.Second,
	}
	return &node{
		id:         id,
		endpoint:   endpoint,
		baseURL:    strings.TrimRight(u.String(), "/"),
		httpClient: &http.Client{Transport: tr, Timeout: timeout},
	}, nil
}

func (p *Pool) pickNode(preferredID string, exclude map[string]bool) (*node, error) {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	if preferredID != "" {
		n, ok := p.byID[preferredID]
		if !ok {
			return nil, ErrNoHealthyWorker
		}
		if now.Before(n.cooldownUntil) {
			return nil, ErrNoHealthyWorker
		}
		n.inFlight++
		n.lastUsed = now
		return n, nil
	}

	var best *node
	for _, n := range p.nodes {
		if exclude[n.id] || now.Before(n.cooldownUntil) {
			continue
		}
		if best == nil || n.inFlight < best.inFlight || (n.inFlight == best.inFlight && n.lastUsed.Before(best.lastUsed)) {
			best = n
		}
	}
	if best == nil {
		return nil, ErrNoHealthyWorker
	}
	best.inFlight++
	best.lastUsed = now
	return best, nil
}

func (p *Pool) finishNode(n *node, transportErr bool) {
	p.mu.Lock()
	defer p.mu.Unlock()

	if n.inFlight > 0 {
		n.inFlight--
	}
	if !transportErr {
		n.failures = 0
		n.cooldownUntil = time.Time{}
		return
	}
	n.failures++
	backoff := defaultCooldown << min(n.failures-1, 5)
	if backoff > maxCooldown {
		backoff = maxCooldown
	}
	n.cooldownUntil = p.now().Add(backoff)
}

// Status returns the live status of all configured worker nodes.
func (p *Pool) Status() []NodeStatus {
	p.mu.Lock()
	defer p.mu.Unlock()

	now := p.now()
	out := make([]NodeStatus, 0, len(p.nodes))
	for _, n := range p.nodes {
		state := "healthy"
		cd := ""
		if now.Before(n.cooldownUntil) {
			state = "cooldown"
			cd = n.cooldownUntil.UTC().Format(time.RFC3339)
		}
		out = append(out, NodeStatus{
			ID:            n.id,
			Endpoint:      n.endpoint,
			State:         state,
			InFlight:      n.inFlight,
			Failures:      n.failures,
			CooldownUntil: cd,
		})
	}
	return out
}

func (p *Pool) signRequest(req *http.Request, path string, body []byte) {
	ts := strconv.FormatInt(p.now().Unix(), 10)
	sum := sha256.Sum256(body)
	canonical := req.Method + "\n" + path + "\n" + ts + "\n" + hex.EncodeToString(sum[:])
	mac := hmac.New(sha256.New, []byte(p.secret))
	_, _ = mac.Write([]byte(canonical))
	req.Header.Set(headerTimestamp, ts)
	req.Header.Set(headerSignature, "sha256="+hex.EncodeToString(mac.Sum(nil)))
}

func (p *Pool) doJSON(ctx context.Context, n *node, method, path string, payload any) (int, []byte, error) {
	var body []byte
	if payload != nil {
		var err error
		body, err = json.Marshal(payload)
		if err != nil {
			return 0, nil, err
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, n.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if len(body) > 0 {
		req.Header.Set("Content-Type", "application/json")
	}
	p.signRequest(req, path, body)

	resp, err := n.httpClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, defaultMaxBodyBytes+1))
	if err != nil {
		return resp.StatusCode, nil, err
	}
	if int64(len(raw)) > defaultMaxBodyBytes {
		return resp.StatusCode, nil, errors.New("worker: response exceeded maximum size")
	}
	return resp.StatusCode, raw, nil
}

func decodeRemoteError(status int, raw []byte) *RemoteError {
	var env struct {
		Error struct {
			Code      string `json:"code"`
			Message   string `json:"message"`
			Retryable bool   `json:"retryable"`
		} `json:"error"`
	}
	if err := json.Unmarshal(raw, &env); err == nil && env.Error.Code != "" {
		return &RemoteError{
			Status:    status,
			Code:      env.Error.Code,
			Message:   env.Error.Message,
			Retryable: env.Error.Retryable,
		}
	}
	return &RemoteError{
		Status:    status,
		Code:      "upstream_error",
		Message:   fmt.Sprintf("upstream worker returned HTTP %d", status),
		Retryable: status >= 500 || status == http.StatusTooManyRequests,
	}
}

// Execute runs an operation on a healthy worker (or the specific pinned workerID
// when a user session is bound to that worker).
func (p *Pool) Execute(ctx context.Context, req ExecuteRequest, workerID string) (ExecuteResult, error) {
	maxAttempts := 1
	if workerID == "" && len(p.nodes) > 1 {
		maxAttempts = min(len(p.nodes), 3)
	}
	excluded := make(map[string]bool)
	var lastErr error

	for attempt := 0; attempt < maxAttempts; attempt++ {
		n, err := p.pickNode(workerID, excluded)
		if err != nil {
			if lastErr != nil {
				return ExecuteResult{}, lastErr
			}
			return ExecuteResult{}, err
		}

		status, raw, doErr := p.doJSON(ctx, n, http.MethodPost, "/v1/execute", req)
		if doErr != nil {
			p.finishNode(n, true)
			excluded[n.id] = true
			lastErr = doErr
			continue
		}
		if status >= 500 && status != http.StatusBadGateway {
			p.finishNode(n, true)
			excluded[n.id] = true
			lastErr = decodeRemoteError(status, raw)
			continue
		}
		p.finishNode(n, false)
		if status < 200 || status >= 300 {
			return ExecuteResult{}, decodeRemoteError(status, raw)
		}
		var out ExecuteResult
		if err := json.Unmarshal(raw, &out); err != nil {
			return ExecuteResult{}, fmt.Errorf("worker: decode execute response: %w", err)
		}
		return out, nil
	}
	return ExecuteResult{}, lastErr
}

// CreateSession registers and validates a user session on a healthy worker and
// records the worker ID so subsequent calls maintain session affinity.
func (p *Pool) CreateSession(ctx context.Context, req CreateSessionRequest) (CreateSessionResult, error) {
	n, err := p.pickNode("", nil)
	if err != nil {
		return CreateSessionResult{}, err
	}
	status, raw, doErr := p.doJSON(ctx, n, http.MethodPost, "/v1/sessions", req)
	if doErr != nil {
		p.finishNode(n, true)
		return CreateSessionResult{}, doErr
	}
	p.finishNode(n, status >= 500)
	if status < 200 || status >= 300 {
		return CreateSessionResult{}, decodeRemoteError(status, raw)
	}
	var out CreateSessionResult
	if err := json.Unmarshal(raw, &out); err != nil {
		return CreateSessionResult{}, fmt.Errorf("worker: decode create session response: %w", err)
	}
	out.WorkerID = n.id
	return out, nil
}

// DeleteSession revokes a user session on its pinned worker.
func (p *Pool) DeleteSession(ctx context.Context, sessionID, workerID string) error {
	n, err := p.pickNode(workerID, nil)
	if err != nil {
		return err
	}
	path := "/v1/sessions/" + url.PathEscape(sessionID)
	status, raw, doErr := p.doJSON(ctx, n, http.MethodDelete, path, nil)
	if doErr != nil {
		p.finishNode(n, true)
		return doErr
	}
	p.finishNode(n, status >= 500)
	if status == http.StatusNotFound {
		return nil
	}
	if status < 200 || status >= 300 {
		return decodeRemoteError(status, raw)
	}
	return nil
}

// FetchMedia relays a media URL through an upstream worker's POST /v1/media.
func (p *Pool) FetchMedia(ctx context.Context, rawURL string) (MediaResult, error) {
	n, err := p.pickNode("", nil)
	if err != nil {
		return MediaResult{}, err
	}
	body, err := json.Marshal(map[string]string{"url": rawURL})
	if err != nil {
		p.finishNode(n, false)
		return MediaResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.baseURL+"/v1/media", bytes.NewReader(body))
	if err != nil {
		p.finishNode(n, false)
		return MediaResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	p.signRequest(req, "/v1/media", body)

	resp, err := n.httpClient.Do(req)
	if err != nil {
		p.finishNode(n, true)
		return MediaResult{}, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(io.LimitReader(resp.Body, defaultMaxBodyBytes+1))
	if err != nil {
		p.finishNode(n, true)
		return MediaResult{}, err
	}
	p.finishNode(n, resp.StatusCode >= 500)
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return MediaResult{}, decodeRemoteError(resp.StatusCode, raw)
	}
	ct := resp.Header.Get("Content-Type")
	if ct == "" {
		ct = "application/octet-stream"
	}
	return MediaResult{Body: raw, ContentType: ct}, nil
}
