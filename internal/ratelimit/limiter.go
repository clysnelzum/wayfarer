// Package ratelimit implements a thread-safe per-key token-bucket rate limiter.
package ratelimit

import (
	"math"
	"sync"
	"time"
)

type bucket struct {
	tokens   float64
	lastSeen time.Time
}

// Limiter enforces a per-key token bucket rate limit.
type Limiter struct {
	rate  float64 // tokens per second
	burst float64
	now   func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
	checks  int
}

// New creates a Limiter allowing requestsPerMinute with burst capacity.
func New(requestsPerMinute, burst int, now func() time.Time) *Limiter {
	if requestsPerMinute <= 0 {
		requestsPerMinute = 120
	}
	if burst <= 0 {
		burst = max(requestsPerMinute/6, 10)
	}
	if now == nil {
		now = time.Now
	}
	return &Limiter{
		rate:    float64(requestsPerMinute) / 60.0,
		burst:   float64(burst),
		now:     now,
		buckets: make(map[string]*bucket),
	}
}

// Limit returns the configured burst capacity.
func (l *Limiter) Limit() int {
	return int(l.burst)
}

// Allow consumes one token for key and reports whether the request is permitted,
// how many tokens remain, and the retry-after duration if rejected.
func (l *Limiter) Allow(key string) (allowed bool, remaining int, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()

	now := l.now()
	l.checks++
	if l.checks%256 == 0 {
		cutoff := now.Add(-10 * time.Minute)
		for k, b := range l.buckets {
			if b.lastSeen.Before(cutoff) {
				delete(l.buckets, k)
			}
		}
	}

	b, ok := l.buckets[key]
	if !ok {
		b = &bucket{tokens: l.burst, lastSeen: now}
		l.buckets[key] = b
	} else {
		elapsed := now.Sub(b.lastSeen).Seconds()
		if elapsed > 0 {
			b.tokens = math.Min(l.burst, b.tokens+elapsed*l.rate)
		}
		b.lastSeen = now
	}

	if b.tokens >= 1.0 {
		b.tokens -= 1.0
		return true, int(math.Floor(b.tokens)), 0
	}

	deficit := 1.0 - b.tokens
	waitSec := deficit / l.rate
	return false, 0, time.Duration(math.Ceil(waitSec*1000)) * time.Millisecond
}
