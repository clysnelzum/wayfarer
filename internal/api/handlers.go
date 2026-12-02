package api

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/clysnelzum/wayfarer/internal/cache"
	"github.com/clysnelzum/wayfarer/internal/worker"
)

const maxRequestBodyBytes = 1 << 20 // 1 MiB

var validSearchVerticals = map[string]bool{
	"people":    true,
	"companies": true,
	"posts":     true,
	"schools":   true,
	"groups":    true,
	"events":    true,
	"all":       true,
}

type includeSpec struct {
	operation  string
	subPath    string
	ttl        time.Duration
	staleGrace time.Duration
}

var profileIncludes = map[string]includeSpec{
	"contact": {operation: "profile.contact", subPath: "/contact", ttl: 5 * time.Minute, staleGrace: 15 * time.Minute},
	"network": {operation: "profile.network_info", subPath: "/network", ttl: 5 * time.Minute, staleGrace: 15 * time.Minute},
	"skills":  {operation: "profile.skills", subPath: "/skills", ttl: 10 * time.Minute, staleGrace: 30 * time.Minute},
	"posts":   {operation: "profile.posts", subPath: "/posts", ttl: 3 * time.Minute, staleGrace: 10 * time.Minute},
}

// --- Core Helpers ---

func (s *server) requireSession(w http.ResponseWriter, r *http.Request) (UserSession, bool) {
	token := extractToken(r)
	if token == "" {
		writeProblem(w, Problem{
			Status:   http.StatusUnauthorized,
			Code:     "auth_required",
			Detail:   "authentication is required",
			LoginURL: "/v2/auth/sessions",
		})
		return UserSession{}, false
	}

	sess, ok := s.sessions.Lookup(token)
	if !ok {
		writeProblem(w, Problem{
			Status:   http.StatusUnauthorized,
			Code:     "invalid_session",
			Detail:   "session token is missing, expired, or revoked",
			LoginURL: "/v2/auth/sessions",
		})
		return UserSession{}, false
	}
	return sess, true
}

func (s *server) optionalSession(r *http.Request) (UserSession, bool) {
	token := extractToken(r)
	if token == "" {
		return UserSession{}, false
	}
	return s.sessions.Lookup(token)
}

func (s *server) executeCached(
	w http.ResponseWriter,
	r *http.Request,
	cacheKey string,
	ttl time.Duration,
	staleGrace time.Duration,
	op string,
	params map[string]any,
) {
	if sess, ok := s.optionalSession(r); ok {
		res, err := s.workers.Execute(r.Context(), worker.ExecuteRequest{
			Operation: op,
			Params:    params,
			SessionID: sess.WorkerSessionID,
		}, sess.WorkerID)
		if err != nil {
			writeWorkerError(w, err)
			return
		}
		s.writeCachedPayload(w, r, res.Data, computeStrongETag(res.Data), "bypass", s.now(), res.DurationMS)
		return
	}

	var durationMS atomic.Int64
	entry, status, err := s.cache.GetOrFetch(r.Context(), cacheKey, ttl, staleGrace, func(ctx context.Context) ([]byte, error) {
		res, execErr := s.workers.Execute(ctx, worker.ExecuteRequest{
			Operation: op,
			Params:    params,
		}, "")
		if execErr != nil {
			return nil, execErr
		}
		durationMS.Store(res.DurationMS)
		return res.Data, nil
	})
	if err != nil {
		writeWorkerError(w, err)
		return
	}

	s.writeCachedPayload(w, r, entry.Data, entry.ETag, string(status), entry.FetchedAt, durationMS.Load())
}

func (s *server) writeCachedPayload(
	w http.ResponseWriter,
	r *http.Request,
	data []byte,
	etag string,
	cacheStatus string,
	fetchedAt time.Time,
	durationMS int64,
) {
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	if cacheStatus != "" {
		w.Header().Set("X-Cache", cacheStatus)
	}
	if etag != "" && etagMatches(r.Header.Get("If-None-Match"), etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}

	s.writeEnvelope(w, http.StatusOK, rawOrNull(data), Meta{
		Cache:      cacheStatus,
		FetchedAt:  fetchedAt.UTC().Format(time.RFC3339),
		DurationMS: durationMS,
	})
}

func (s *server) executeDirect(
	w http.ResponseWriter,
	r *http.Request,
	statusCode int,
	op string,
	params map[string]any,
	sess UserSession,
) {
	res, err := s.workers.Execute(r.Context(), worker.ExecuteRequest{
		Operation: op,
		Params:    params,
		SessionID: sess.WorkerSessionID,
	}, sess.WorkerID)
	if err != nil {
		writeWorkerError(w, err)
		return
	}

	s.writeEnvelope(w, statusCode, rawOrNull(res.Data), Meta{
		FetchedAt:  s.now().UTC().Format(time.RFC3339),
		DurationMS: res.DurationMS,
	})
}

func (s *server) writeEnvelope(w http.ResponseWriter, status int, data any, meta Meta) {
	if meta.FetchedAt == "" {
		meta.FetchedAt = s.now().UTC().Format(time.RFC3339)
	}
	writeJSON(w, status, Envelope{Data: data, Meta: meta})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func decodeBodyMap(w http.ResponseWriter, r *http.Request, required bool) (map[string]any, bool) {
	if r.Body == nil {
		if required {
			writeProblem(w, Problem{
				Status: http.StatusBadRequest,
				Code:   "invalid_request",
				Detail: "request body is required",
			})
			return nil, false
		}
		return map[string]any{}, true
	}

	raw, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_request",
			Detail: "failed to read request body",
		})
		return nil, false
	}
	if len(raw) > maxRequestBodyBytes {
		writeProblem(w, Problem{
			Status: http.StatusRequestEntityTooLarge,
			Code:   "payload_too_large",
			Detail: "request body exceeds maximum allowed size",
		})
		return nil, false
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		if required {
			writeProblem(w, Problem{
				Status: http.StatusBadRequest,
				Code:   "invalid_request",
				Detail: "request body is required",
			})
			return nil, false
		}
		return map[string]any{}, true
	}

	var out map[string]any
	if err := json.Unmarshal(trimmed, &out); err != nil || out == nil {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_json",
			Detail: "request body must be a valid JSON object",
		})
		return nil, false
	}
	return out, true
}

func queryParams(r *http.Request, exclude ...string) map[string]any {
	q := r.URL.Query()
	if len(q) == 0 {
		return map[string]any{}
	}
	excluded := make(map[string]bool, len(exclude))
	for _, k := range exclude {
		excluded[k] = true
	}

	out := make(map[string]any, len(q))
	for k, vals := range q {
		if excluded[k] || len(vals) == 0 {
			continue
		}
		if len(vals) == 1 {
			val := vals[0]
			switch k {
			case "limit", "page", "count", "start", "offset":
				if n, err := strconv.Atoi(val); err == nil {
					out[k] = n
					continue
				}
			}
			out[k] = val
		} else {
			out[k] = vals
		}
	}
	return out
}

func buildCacheKey(r *http.Request, exclude ...string) string {
	q := r.URL.Query()
	for _, k := range exclude {
		q.Del(k)
	}
	encoded := q.Encode()
	if encoded == "" {
		return r.URL.Path
	}
	return r.URL.Path + "?" + encoded
}

func rawOrNull(b []byte) json.RawMessage {
	if len(bytes.TrimSpace(b)) == 0 {
		return json.RawMessage("null")
	}
	return json.RawMessage(b)
}

func computeStrongETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func etagMatches(headerVal, etag string) bool {
	if headerVal == "" || etag == "" {
		return false
	}
	for _, part := range strings.Split(headerVal, ",") {
		candidate := strings.TrimSpace(part)
		if candidate == "*" {
			return true
		}
		candidate = strings.TrimPrefix(candidate, "W/")
		if candidate == etag {
			return true
		}
	}
	return false
}

func isRemoteCode(err error, code string) bool {
	var remoteErr *worker.RemoteError
	return errors.As(err, &remoteErr) && remoteErr.Code == code
}

// --- System Handlers ---

func (s *server) handleHealthz(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.writeEnvelope(w, http.StatusOK, map[string]any{
		"workers": s.workers.Status(),
		"cache":   s.cache.Stats(),
	}, Meta{
		FetchedAt: s.now().UTC().Format(time.RFC3339),
	})
}

func (s *server) handleOpenAPISpec(w http.ResponseWriter, r *http.Request) {
	if len(s.openAPISpec) == 0 {
		writeProblem(w, Problem{
			Status: http.StatusNotFound,
			Code:   "not_found",
			Detail: "OpenAPI specification is not available",
		})
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(s.openAPISpec)
}

func (s *server) handleMedia(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	rawURL := q.Get("url")
	expStr := q.Get("exp")
	sig := q.Get("sig")

	exp, err := strconv.ParseInt(expStr, 10, 64)
	if err != nil || !s.mediaSigner.Verify(rawURL, exp, sig) {
		writeProblem(w, Problem{
			Status: http.StatusForbidden,
			Code:   "invalid_signature",
			Detail: "media signature is missing, invalid, or expired",
		})
		return
	}

	media, err := s.workers.FetchMedia(r.Context(), rawURL)
	if err != nil {
		writeWorkerError(w, err)
		return
	}

	ct := media.ContentType
	if ct == "" {
		ct = "application/octet-stream"
	}
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(media.Body)
}

// --- Auth & Account Handlers ---

func (s *server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxRequestBodyBytes+1))
	if err != nil {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_request",
			Detail: "failed to read request body",
		})
		return
	}
	if len(body) > maxRequestBodyBytes {
		writeProblem(w, Problem{
			Status: http.StatusRequestEntityTooLarge,
			Code:   "payload_too_large",
			Detail: "request body exceeds maximum allowed size",
		})
		return
	}

	var req worker.CreateSessionRequest
	if err := json.Unmarshal(body, &req); err != nil {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_json",
			Detail: "request body must be valid JSON",
		})
		return
	}
	if strings.TrimSpace(req.LiAt) == "" || strings.TrimSpace(req.JSESSIONID) == "" {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_request",
			Detail: "li_at and jsessionid are required",
		})
		return
	}

	res, err := s.workers.CreateSession(r.Context(), req)
	if err != nil {
		writeWorkerError(w, err)
		return
	}

	ttl := defaultSessionTTL
	if req.TTLSeconds > 0 {
		ttl = time.Duration(req.TTLSeconds) * time.Second
	}
	mailboxURN := extractMailboxURN(res.Account)
	token, sess, err := s.sessions.Issue(res.SessionID, res.WorkerID, mailboxURN, res.Account, ttl)
	if err != nil {
		writeProblem(w, Problem{
			Status: http.StatusInternalServerError,
			Code:   "internal_error",
			Detail: "failed to issue session token",
		})
		return
	}

	setSessionCookie(w, token, int(ttl.Seconds()))
	s.writeEnvelope(w, http.StatusCreated, map[string]any{
		"token":       token,
		"token_type":  "Bearer",
		"expires_at":  sess.ExpiresAt.UTC().Format(time.RFC3339),
		"mailbox_urn": sess.MailboxURN,
		"account":     rawOrNull(sess.Account),
	}, Meta{
		FetchedAt: s.now().UTC().Format(time.RFC3339),
	})
}

func (s *server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.writeEnvelope(w, http.StatusOK, map[string]any{
		"authenticated": true,
		"token_type":    "Bearer",
		"issued_at":     sess.IssuedAt.UTC().Format(time.RFC3339),
		"expires_at":    sess.ExpiresAt.UTC().Format(time.RFC3339),
		"mailbox_urn":   sess.MailboxURN,
		"account":       rawOrNull(sess.Account),
	}, Meta{
		FetchedAt: s.now().UTC().Format(time.RFC3339),
	})
}

func (s *server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}

	token := extractToken(r)
	s.sessions.Revoke(token)
	clearSessionCookie(w)

	if err := s.workers.DeleteSession(r.Context(), sess.WorkerSessionID, sess.WorkerID); err != nil {
		s.logger.Warn("upstream worker session deletion failed", "error", err, "worker_id", sess.WorkerID)
	}

	s.writeEnvelope(w, http.StatusOK, map[string]any{
		"revoked": true,
	}, Meta{
		FetchedAt: s.now().UTC().Format(time.RFC3339),
	})
}

func (s *server) handleMe(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "auth.me", queryParams(r), sess)
}

func (s *server) handleMeSettings(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "account.settings", queryParams(r), sess)
}

// --- Profile Handlers ---

func (s *server) handleProfile(w http.ResponseWriter, r *http.Request) {
	slug := r.PathValue("slug")
	rawInclude := strings.TrimSpace(r.URL.Query().Get("include"))
	if rawInclude == "" {
		params := queryParams(r, "include")
		params["slug"] = slug
		s.executeCached(w, r, buildCacheKey(r, "include"), 5*time.Minute, 15*time.Minute, "profile.get", params)
		return
	}

	var includes []string
	seen := make(map[string]bool)
	for _, part := range strings.Split(rawInclude, ",") {
		name := strings.TrimSpace(part)
		if name == "" {
			continue
		}
		if _, ok := profileIncludes[name]; !ok {
			writeProblem(w, Problem{
				Status: http.StatusBadRequest,
				Code:   "invalid_parameter",
				Detail: fmt.Sprintf("unsupported profile include %q", name),
			})
			return
		}
		if !seen[name] {
			seen[name] = true
			includes = append(includes, name)
		}
	}

	if len(includes) == 0 {
		params := queryParams(r, "include")
		params["slug"] = slug
		s.executeCached(w, r, buildCacheKey(r, "include"), 5*time.Minute, 15*time.Minute, "profile.get", params)
		return
	}

	sess, hasSession := s.optionalSession(r)

	type partResult struct {
		data       []byte
		status     cache.Status
		fetchedAt  time.Time
		durationMS int64
		err        error
	}

	fetchPart := func(op, cacheKey string, ttl, staleGrace time.Duration, params map[string]any) partResult {
		if hasSession {
			res, err := s.workers.Execute(r.Context(), worker.ExecuteRequest{
				Operation: op,
				Params:    params,
				SessionID: sess.WorkerSessionID,
			}, sess.WorkerID)
			if err != nil {
				return partResult{err: err}
			}
			return partResult{
				data:       res.Data,
				status:     cache.Status("bypass"),
				fetchedAt:  s.now(),
				durationMS: res.DurationMS,
			}
		}

		var dur atomic.Int64
		entry, st, err := s.cache.GetOrFetch(r.Context(), cacheKey, ttl, staleGrace, func(ctx context.Context) ([]byte, error) {
			res, execErr := s.workers.Execute(ctx, worker.ExecuteRequest{
				Operation: op,
				Params:    params,
			}, "")
			if execErr != nil {
				return nil, execErr
			}
			dur.Store(res.DurationMS)
			return res.Data, nil
		})
		if err != nil {
			return partResult{err: err}
		}
		return partResult{
			data:       entry.Data,
			status:     st,
			fetchedAt:  entry.FetchedAt,
			durationMS: dur.Load(),
		}
	}

	baseParams := queryParams(r, "include")
	baseParams["slug"] = slug
	baseKey := "/v2/profiles/" + url.PathEscape(slug)

	var baseRes partResult
	incRes := make([]partResult, len(includes))

	var wg sync.WaitGroup
	wg.Add(1 + len(includes))
	go func() {
		defer wg.Done()
		baseRes = fetchPart("profile.get", baseKey, 5*time.Minute, 15*time.Minute, baseParams)
	}()
	for i, name := range includes {
		i, name := i, name
		spec := profileIncludes[name]
		go func() {
			defer wg.Done()
			incRes[i] = fetchPart(spec.operation, baseKey+spec.subPath, spec.ttl, spec.staleGrace, map[string]any{"slug": slug})
		}()
	}
	wg.Wait()

	if baseRes.err != nil {
		writeWorkerError(w, baseRes.err)
		return
	}
	for _, res := range incRes {
		if res.err != nil {
			writeWorkerError(w, res.err)
			return
		}
	}

	var merged map[string]json.RawMessage
	if err := json.Unmarshal(baseRes.data, &merged); err != nil || merged == nil {
		merged = map[string]json.RawMessage{
			"profile": rawOrNull(baseRes.data),
		}
	}

	totalDuration := baseRes.durationMS
	overallCache := string(baseRes.status)
	latestFetch := baseRes.fetchedAt

	for i, name := range includes {
		merged[name] = rawOrNull(incRes[i].data)
		totalDuration += incRes[i].durationMS
		if incRes[i].fetchedAt.After(latestFetch) {
			latestFetch = incRes[i].fetchedAt
		}
		if !hasSession {
			switch incRes[i].status {
			case cache.StatusMiss:
				overallCache = string(cache.StatusMiss)
			case cache.StatusStale:
				if overallCache != string(cache.StatusMiss) {
					overallCache = string(cache.StatusStale)
				}
			}
		}
	}

	composed, err := json.Marshal(merged)
	if err != nil {
		writeProblem(w, Problem{
			Status: http.StatusInternalServerError,
			Code:   "internal_error",
			Detail: "failed to encode composed profile",
		})
		return
	}

	s.writeCachedPayload(w, r, composed, computeStrongETag(composed), overallCache, latestFetch, totalDuration)
}

func (s *server) handleProfileSection(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	params["section"] = r.PathValue("section")
	s.executeCached(w, r, buildCacheKey(r), 5*time.Minute, 15*time.Minute, "profile.details", params)
}

func (s *server) handleProfileContact(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 5*time.Minute, 15*time.Minute, "profile.contact", params)
}

func (s *server) handleProfileNetwork(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 5*time.Minute, 15*time.Minute, "profile.network_info", params)
}

func (s *server) handleProfileSkills(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 10*time.Minute, 30*time.Minute, "profile.skills", params)
}

func (s *server) handleProfilePosts(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 3*time.Minute, 10*time.Minute, "profile.posts", params)
}

func (s *server) handleProfileFollow(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["urn"] = r.PathValue("urn")
	s.executeDirect(w, r, http.StatusOK, "network.follow", params, sess)
}

func (s *server) handleProfileUnfollow(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["urn"] = r.PathValue("urn")
	s.executeDirect(w, r, http.StatusOK, "network.unfollow", params, sess)
}

// --- Companies & Schools Handlers ---

func (s *server) handleCompany(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 10*time.Minute, 30*time.Minute, "company.get", params)
}

func (s *server) handleCompanyJobs(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	params := queryParams(r)
	params["id"] = id
	params["company_id"] = id
	s.executeCached(w, r, buildCacheKey(r), 5*time.Minute, 15*time.Minute, "company.jobs", params)
}

func (s *server) handleCompanyPeople(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	params := queryParams(r)
	params["id"] = id
	params["company_id"] = id
	s.executeCached(w, r, buildCacheKey(r), 5*time.Minute, 15*time.Minute, "company.people", params)
}

func (s *server) handleCompanyPosts(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 3*time.Minute, 10*time.Minute, "company.posts", params)
}

func (s *server) handleCompanyFollow(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	params["id"] = id
	params["company_id"] = id
	s.executeDirect(w, r, http.StatusOK, "company.follow", params, sess)
}

func (s *server) handleCompanyUnfollow(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	params["id"] = id
	params["company_id"] = id
	s.executeDirect(w, r, http.StatusOK, "company.unfollow", params, sess)
}

func (s *server) handleSchool(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["slug"] = r.PathValue("slug")
	s.executeCached(w, r, buildCacheKey(r), 10*time.Minute, 30*time.Minute, "school.get", params)
}

// --- Jobs Handlers ---

func (s *server) handleJobsSearch(w http.ResponseWriter, r *http.Request) {
	s.executeCached(w, r, buildCacheKey(r), 3*time.Minute, 10*time.Minute, "jobs.search", queryParams(r))
}

func (s *server) handleJobsRecommended(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "jobs.recommended", queryParams(r), sess)
}

func (s *server) handleJobsSaved(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params := queryParams(r)
	params["stage"] = "saved"
	s.executeDirect(w, r, http.StatusOK, "jobs.tracker", params, sess)
}

func (s *server) handleJobsApplied(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params := queryParams(r)
	params["stage"] = "applied"
	s.executeDirect(w, r, http.StatusOK, "jobs.tracker", params, sess)
}

func (s *server) handleJobsTracker(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "jobs.tracker", queryParams(r), sess)
}

func (s *server) handleJobsPreferences(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "jobs.preferences", queryParams(r), sess)
}

func (s *server) handleJobsLocations(w http.ResponseWriter, r *http.Request) {
	s.executeCached(w, r, buildCacheKey(r), 10*time.Minute, 30*time.Minute, "jobs.locations", queryParams(r))
}

func (s *server) handleJobsCompanies(w http.ResponseWriter, r *http.Request) {
	s.executeCached(w, r, buildCacheKey(r), 10*time.Minute, 30*time.Minute, "jobs.companies", queryParams(r))
}

func (s *server) handleJobDetail(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	params := queryParams(r)
	params["id"] = id
	params["job_id"] = id

	execWithFallback := func(ctx context.Context, sessionID, workerID string) (worker.ExecuteResult, error) {
		res, err := s.workers.Execute(ctx, worker.ExecuteRequest{
			Operation: "jobs.detail",
			Params:    params,
			SessionID: sessionID,
		}, workerID)
		if isRemoteCode(err, "no_available_session") {
			return s.workers.Execute(ctx, worker.ExecuteRequest{
				Operation: "jobs.get",
				Params:    params,
				SessionID: sessionID,
			}, workerID)
		}
		return res, err
	}

	if sess, ok := s.optionalSession(r); ok {
		res, err := execWithFallback(r.Context(), sess.WorkerSessionID, sess.WorkerID)
		if err != nil {
			writeWorkerError(w, err)
			return
		}
		s.writeCachedPayload(w, r, res.Data, computeStrongETag(res.Data), "bypass", s.now(), res.DurationMS)
		return
	}

	var dur atomic.Int64
	entry, status, err := s.cache.GetOrFetch(r.Context(), buildCacheKey(r), 5*time.Minute, 15*time.Minute, func(ctx context.Context) ([]byte, error) {
		res, execErr := execWithFallback(ctx, "", "")
		if execErr != nil {
			return nil, execErr
		}
		dur.Store(res.DurationMS)
		return res.Data, nil
	})
	if err != nil {
		writeWorkerError(w, err)
		return
	}

	s.writeCachedPayload(w, r, entry.Data, entry.ETag, string(status), entry.FetchedAt, dur.Load())
}

func (s *server) handleJobSave(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	params["id"] = id
	params["job_id"] = id
	s.executeDirect(w, r, http.StatusOK, "jobs.save", params, sess)
}

func (s *server) handleJobUnsave(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	id := r.PathValue("id")
	params["id"] = id
	params["job_id"] = id
	s.executeDirect(w, r, http.StatusOK, "jobs.unsave", params, sess)
}

// --- Feed & Posts Handlers ---

func (s *server) handleFeed(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "feed.list", queryParams(r), sess)
}

func (s *server) handlePostCreate(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, true)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusCreated, "post.create", params, sess)
}

func (s *server) handlePostGet(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["id"] = r.PathValue("id")
	s.executeCached(w, r, buildCacheKey(r), 3*time.Minute, 10*time.Minute, "post.get", params)
}

func (s *server) handlePostDelete(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["id"] = r.PathValue("id")
	s.executeDirect(w, r, http.StatusOK, "post.delete", params, sess)
}

func (s *server) handlePostComments(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["id"] = r.PathValue("id")
	s.executeCached(w, r, buildCacheKey(r), 2*time.Minute, 5*time.Minute, "post.comments", params)
}

func (s *server) handlePostCommentCreate(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, true)
	if !ok {
		return
	}
	params["id"] = r.PathValue("id")
	s.executeDirect(w, r, http.StatusCreated, "post.comment", params, sess)
}

func (s *server) handlePostReactions(w http.ResponseWriter, r *http.Request) {
	params := queryParams(r)
	params["id"] = r.PathValue("id")
	s.executeCached(w, r, buildCacheKey(r), 2*time.Minute, 5*time.Minute, "post.reactions", params)
}

func (s *server) handlePostReact(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["id"] = r.PathValue("id")
	s.executeDirect(w, r, http.StatusOK, "post.react", params, sess)
}

func (s *server) handlePostUnreact(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["id"] = r.PathValue("id")
	s.executeDirect(w, r, http.StatusOK, "post.unreact", params, sess)
}

// --- Search Handlers ---

func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	vertical := r.PathValue("vertical")
	if !validSearchVerticals[vertical] {
		writeProblem(w, Problem{
			Status: http.StatusBadRequest,
			Code:   "invalid_vertical",
			Detail: fmt.Sprintf("unsupported search vertical %q", vertical),
		})
		return
	}
	s.executeCached(w, r, buildCacheKey(r), 3*time.Minute, 10*time.Minute, "search."+vertical, queryParams(r))
}

// --- Notifications, Network & Messaging Handlers ---

func (s *server) handleNotifications(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "notifications.list", queryParams(r), sess)
}

func (s *server) handleNotificationsBadge(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "notifications.badge", queryParams(r), sess)
}

func (s *server) handleNotificationMarkRead(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["urn"] = r.PathValue("urn")
	s.executeDirect(w, r, http.StatusOK, "notifications.mark_read", params, sess)
}

func (s *server) handleNetworkConnections(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "network.connections", queryParams(r), sess)
}

func (s *server) handleNetworkConnectionRemove(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	params["urn"] = r.PathValue("urn")
	s.executeDirect(w, r, http.StatusOK, "network.connection_remove", params, sess)
}

func (s *server) handleNetworkInvitations(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusOK, "network.invitations", queryParams(r), sess)
}

func (s *server) handleNetworkInvite(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, true)
	if !ok {
		return
	}
	s.executeDirect(w, r, http.StatusCreated, "network.invite", params, sess)
}

func (s *server) handleNetworkInvitationRespond(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, true)
	if !ok {
		return
	}
	id := r.PathValue("id")
	params["id"] = id
	params["invitation_id"] = id
	s.executeDirect(w, r, http.StatusOK, "network.invitation_respond", params, sess)
}

func (s *server) handleMessagingConversations(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params := queryParams(r)
	if sess.MailboxURN != "" {
		params["mailbox_urn"] = sess.MailboxURN
	}
	s.executeDirect(w, r, http.StatusOK, "messaging.conversations", params, sess)
}

func (s *server) handleMessagingMessages(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	urn := r.PathValue("urn")
	params := queryParams(r)
	params["urn"] = urn
	params["conversation_urn"] = urn
	if sess.MailboxURN != "" {
		params["mailbox_urn"] = sess.MailboxURN
	}
	s.executeDirect(w, r, http.StatusOK, "messaging.messages", params, sess)
}

func (s *server) handleMessagingSend(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, true)
	if !ok {
		return
	}
	urn := r.PathValue("urn")
	params["urn"] = urn
	params["conversation_urn"] = urn
	if sess.MailboxURN != "" {
		params["mailbox_urn"] = sess.MailboxURN
	}
	s.executeDirect(w, r, http.StatusCreated, "messaging.send", params, sess)
}

func (s *server) handleMessagingCounts(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params := queryParams(r)
	if sess.MailboxURN != "" {
		params["mailbox_urn"] = sess.MailboxURN
	}
	s.executeDirect(w, r, http.StatusOK, "messaging.mailbox_counts", params, sess)
}

func (s *server) handleMessagingSeen(w http.ResponseWriter, r *http.Request) {
	sess, ok := s.requireSession(w, r)
	if !ok {
		return
	}
	params, ok := decodeBodyMap(w, r, false)
	if !ok {
		return
	}
	if sess.MailboxURN != "" {
		params["mailbox_urn"] = sess.MailboxURN
	}
	s.executeDirect(w, r, http.StatusOK, "messaging.seen", params, sess)
}
