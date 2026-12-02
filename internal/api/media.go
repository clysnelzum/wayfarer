package api

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"strconv"
	"time"
)

// MediaSigner signs and verifies time-limited HMAC-SHA256 media proxy URLs.
type MediaSigner struct {
	key [32]byte
	now func() time.Time
}

// NewMediaSigner builds a MediaSigner using secret (or a random 32-byte key when secret is empty).
func NewMediaSigner(secret string, now func() time.Time) *MediaSigner {
	if now == nil {
		now = time.Now
	}

	var key [32]byte
	if secret == "" {
		if _, err := rand.Read(key[:]); err != nil {
			panic(fmt.Sprintf("media signer: generate key: %v", err))
		}
	} else {
		key = sha256.Sum256([]byte(secret))
	}

	return &MediaSigner{
		key: key,
		now: now,
	}
}

// Sign computes an expiration unix timestamp and URL-safe HMAC-SHA256 signature for rawURL.
func (m *MediaSigner) Sign(rawURL string, ttl time.Duration) (exp int64, sig string) {
	exp = m.now().Add(ttl).Unix()
	mac := m.computeMAC(rawURL, exp)
	sig = base64.RawURLEncoding.EncodeToString(mac)
	return exp, sig
}

// Verify performs a constant-time HMAC check and ensures the signature has not expired.
func (m *MediaSigner) Verify(rawURL string, exp int64, sig string) bool {
	if rawURL == "" || sig == "" || m.now().Unix() > exp {
		return false
	}

	got, err := base64.RawURLEncoding.DecodeString(sig)
	if err != nil {
		return false
	}

	expected := m.computeMAC(rawURL, exp)
	return hmac.Equal(got, expected)
}

func (m *MediaSigner) computeMAC(rawURL string, exp int64) []byte {
	mac := hmac.New(sha256.New, m.key[:])
	mac.Write([]byte(rawURL))
	mac.Write([]byte("\n"))
	mac.Write([]byte(strconv.FormatInt(exp, 10)))
	return mac.Sum(nil)
}
