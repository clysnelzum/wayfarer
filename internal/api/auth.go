package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	sessionCookieName = "wayfarer_session"
	tokenPrefix       = "wf_tok_"
	tokenNonceLen     = 24
	tokenMACLen       = sha256.Size
	defaultSessionTTL = 24 * time.Hour
)

// UserSession represents an authenticated REST API session bound to an upstream worker session.
type UserSession struct {
	TokenHash       [32]byte
	WorkerSessionID string
	WorkerID        string
	MailboxURN      string
	Account         json.RawMessage
	IssuedAt        time.Time
	ExpiresAt       time.Time
}

// SessionStore issues, validates, and revokes HMAC-signed session tokens in memory.
type SessionStore struct {
	mu       sync.RWMutex
	hmacKey  [32]byte
	now      func() time.Time
	sessions map[[32]byte]UserSession
}

// NewSessionStore constructs a thread-safe SessionStore using a fresh random 32-byte signing key.
func NewSessionStore(now func() time.Time) *SessionStore {
	if now == nil {
		now = time.Now
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic(fmt.Sprintf("session store: generate signing key: %v", err))
	}
	return &SessionStore{
		hmacKey:  key,
		now:      now,
		sessions: make(map[[32]byte]UserSession),
	}
}

// Issue creates a new signed session token and stores the associated UserSession.
func (s *SessionStore) Issue(workerSessionID, workerID, mailboxURN string, account json.RawMessage, ttl time.Duration) (token string, sess UserSession, err error) {
	if ttl <= 0 {
		ttl = defaultSessionTTL
	}

	var raw [tokenNonceLen + tokenMACLen]byte
	if _, err := rand.Read(raw[:tokenNonceLen]); err != nil {
		return "", UserSession{}, fmt.Errorf("generate session nonce: %w", err)
	}

	mac := hmac.New(sha256.New, s.hmacKey[:])
	mac.Write(raw[:tokenNonceLen])
	copy(raw[tokenNonceLen:], mac.Sum(nil))

	token = tokenPrefix + base64.RawURLEncoding.EncodeToString(raw[:])
	tokenHash := sha256.Sum256([]byte(token))

	now := s.now()
	sess = UserSession{
		TokenHash:       tokenHash,
		WorkerSessionID: workerSessionID,
		WorkerID:        workerID,
		MailboxURN:      mailboxURN,
		Account:         slices.Clone(account),
		IssuedAt:        now,
		ExpiresAt:       now.Add(ttl),
	}

	s.mu.Lock()
	s.sessions[tokenHash] = sess
	s.mu.Unlock()

	return token, sess, nil
}

// Lookup verifies the token format, HMAC signature, and expiration, returning the active session.
func (s *SessionStore) Lookup(token string) (UserSession, bool) {
	tokenHash, ok := s.verifyToken(token)
	if !ok {
		return UserSession{}, false
	}

	s.mu.RLock()
	sess, exists := s.sessions[tokenHash]
	s.mu.RUnlock()
	if !exists {
		return UserSession{}, false
	}

	if !s.now().Before(sess.ExpiresAt) {
		s.mu.Lock()
		if current, stillExists := s.sessions[tokenHash]; stillExists && !s.now().Before(current.ExpiresAt) {
			delete(s.sessions, tokenHash)
		}
		s.mu.Unlock()
		return UserSession{}, false
	}

	sess.Account = slices.Clone(sess.Account)
	return sess, true
}

// Revoke removes a session by token and returns it so the caller can close the upstream worker session.
func (s *SessionStore) Revoke(token string) (UserSession, bool) {
	tokenHash, ok := s.verifyToken(token)
	if !ok {
		return UserSession{}, false
	}

	s.mu.Lock()
	sess, exists := s.sessions[tokenHash]
	if exists {
		delete(s.sessions, tokenHash)
	}
	s.mu.Unlock()
	if !exists {
		return UserSession{}, false
	}

	sess.Account = slices.Clone(sess.Account)
	return sess, true
}

func (s *SessionStore) verifyToken(token string) ([32]byte, bool) {
	if !strings.HasPrefix(token, tokenPrefix) {
		return [32]byte{}, false
	}

	encoded := strings.TrimPrefix(token, tokenPrefix)
	raw, err := base64.RawURLEncoding.DecodeString(encoded)
	if err != nil || len(raw) != tokenNonceLen+tokenMACLen {
		return [32]byte{}, false
	}

	mac := hmac.New(sha256.New, s.hmacKey[:])
	mac.Write(raw[:tokenNonceLen])
	expected := mac.Sum(nil)
	if !hmac.Equal(raw[tokenNonceLen:], expected) {
		return [32]byte{}, false
	}

	return sha256.Sum256([]byte(token)), true
}

func extractToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if len(auth) > len("Bearer ") && strings.EqualFold(auth[:len("Bearer ")], "Bearer ") {
		if tok := strings.TrimSpace(auth[len("Bearer "):]); tok != "" {
			return tok
		}
	}

	cookie, err := r.Cookie(sessionCookieName)
	if err == nil && cookie.Value != "" {
		return strings.TrimSpace(cookie.Value)
	}
	return ""
}

func setSessionCookie(w http.ResponseWriter, token string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name:     sessionCookieName,
		Value:    token,
		Path:     "/",
		MaxAge:   maxAge,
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

func extractMailboxURN(account json.RawMessage) string {
	if len(account) == 0 {
		return ""
	}
	var payload struct {
		FSDProfileURN string `json:"fsd_profile_urn"`
	}
	if err := json.Unmarshal(account, &payload); err != nil {
		return ""
	}
	return strings.TrimSpace(payload.FSDProfileURN)
}
