package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/clysnelzum/wayfarer/internal/linkedin"
)

const (
	defaultAuthTokenTTL      = 24 * time.Hour
	defaultAuthValidationTTL = 5 * time.Minute
	authTokenPrefix          = "wf_tok_"
	authTokenNonceBytes      = 24
)

// ValidatedSession represents an issued API session token tied to a validated
// LinkedIn viewer session.
type ValidatedSession struct {
	TokenHash       [32]byte
	Account         linkedin.ViewerSession
	IssuedAt        time.Time
	ExpiresAt       time.Time
	LastValidatedAt time.Time
	Revoked         bool
}

// AuthTokenStore issues, validates, tracks, and revokes HMAC-signed API
// session tokens.
type AuthTokenStore struct {
	mu            sync.RWMutex
	signingKey    [32]byte
	sessions      map[[32]byte]ValidatedSession
	TokenTTL      time.Duration
	ValidationTTL time.Duration
	now           func() time.Time
}

// NewAuthTokenStore constructs a thread-safe AuthTokenStore with a per-process
// random 32-byte HMAC-SHA256 signing key.
func NewAuthTokenStore(now func() time.Time) *AuthTokenStore {
	if now == nil {
		now = time.Now
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		panic(fmt.Sprintf("generate auth token signing key: %v", err))
	}
	return &AuthTokenStore{
		signingKey:    key,
		sessions:      make(map[[32]byte]ValidatedSession),
		TokenTTL:      defaultAuthTokenTTL,
		ValidationTTL: defaultAuthValidationTTL,
		now:           now,
	}
}

func (s *AuthTokenStore) currentTime() time.Time {
	if s == nil || s.now == nil {
		return time.Now()
	}
	return s.now()
}

// Issue generates a new HMAC-signed session token for account and records it in
// the store.
func (s *AuthTokenStore) Issue(account linkedin.ViewerSession) (string, ValidatedSession, error) {
	if s == nil {
		return "", ValidatedSession{}, errors.New("auth token store is nil")
	}
	nonce := make([]byte, authTokenNonceBytes)
	if _, err := rand.Read(nonce); err != nil {
		return "", ValidatedSession{}, fmt.Errorf("generate auth token nonce: %w", err)
	}
	mac := hmac.New(sha256.New, s.signingKey[:])
	mac.Write(nonce)
	sig := mac.Sum(nil)

	payload := make([]byte, 0, authTokenNonceBytes+sha256.Size)
	payload = append(payload, nonce...)
	payload = append(payload, sig...)
	token := authTokenPrefix + base64.RawURLEncoding.EncodeToString(payload)
	tokenHash := sha256.Sum256([]byte(token))

	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.currentTime()
	session := ValidatedSession{
		TokenHash:       tokenHash,
		Account:         account,
		IssuedAt:        now,
		ExpiresAt:       now.Add(s.TokenTTL),
		LastValidatedAt: now,
		Revoked:         false,
	}
	if s.sessions == nil {
		s.sessions = make(map[[32]byte]ValidatedSession)
	}
	s.sessions[tokenHash] = session
	return token, session, nil
}

func (s *AuthTokenStore) verifyToken(token string) ([32]byte, bool) {
	if s == nil {
		return [32]byte{}, false
	}
	encoded, ok := strings.CutPrefix(token, authTokenPrefix)
	if !ok {
		return [32]byte{}, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(encoded)
	if err != nil || len(raw) != authTokenNonceBytes+sha256.Size {
		return [32]byte{}, false
	}
	nonce := raw[:authTokenNonceBytes]
	gotMAC := raw[authTokenNonceBytes:]

	mac := hmac.New(sha256.New, s.signingKey[:])
	mac.Write(nonce)
	wantMAC := mac.Sum(nil)
	if !hmac.Equal(gotMAC, wantMAC) {
		return [32]byte{}, false
	}
	return sha256.Sum256([]byte(token)), true
}

// Lookup verifies the token prefix, HMAC signature, revocation state, and
// expiration, returning the active ValidatedSession when valid.
func (s *AuthTokenStore) Lookup(token string) (ValidatedSession, bool) {
	tokenHash, ok := s.verifyToken(token)
	if !ok {
		return ValidatedSession{}, false
	}
	s.mu.RLock()
	defer s.mu.RUnlock()

	sess, exists := s.sessions[tokenHash]
	if !exists || subtle.ConstantTimeCompare(sess.TokenHash[:], tokenHash[:]) != 1 {
		return ValidatedSession{}, false
	}
	if sess.Revoked || !s.currentTime().Before(sess.ExpiresAt) {
		return ValidatedSession{}, false
	}
	return sess, true
}

// NeedsRevalidation reports whether session has reached or exceeded the store's
// ValidationTTL since its last successful validation.
func (s *AuthTokenStore) NeedsRevalidation(session ValidatedSession) bool {
	if s == nil {
		return false
	}
	s.mu.RLock()
	ttl := s.ValidationTTL
	s.mu.RUnlock()
	return s.currentTime().Sub(session.LastValidatedAt) >= ttl
}

// MarkValidated updates the session's cached LinkedIn account details and last
// validation timestamp when the token is active.
func (s *AuthTokenStore) MarkValidated(token string, account linkedin.ViewerSession) {
	tokenHash, ok := s.verifyToken(token)
	if !ok {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, exists := s.sessions[tokenHash]
	if !exists || sess.Revoked {
		return
	}
	sess.Account = account
	sess.LastValidatedAt = s.currentTime()
	s.sessions[tokenHash] = sess
}

// Revoke marks an active session token as revoked and reports whether the token
// was active prior to revocation.
func (s *AuthTokenStore) Revoke(token string) bool {
	tokenHash, ok := s.verifyToken(token)
	if !ok {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	sess, exists := s.sessions[tokenHash]
	if !exists || sess.Revoked {
		return false
	}
	sess.Revoked = true
	s.sessions[tokenHash] = sess
	return true
}
