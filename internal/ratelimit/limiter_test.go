package ratelimit

import (
	"testing"
	"time"
)

func TestLimiterTokenBucket(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	l := New(60, 2, func() time.Time { return now })

	ok1, rem1, _ := l.Allow("127.0.0.1")
	ok2, rem2, _ := l.Allow("127.0.0.1")
	ok3, rem3, retry := l.Allow("127.0.0.1")
	if !ok1 || rem1 != 1 || !ok2 || rem2 != 0 || ok3 || rem3 != 0 || retry <= 0 {
		t.Fatalf("unexpected sequence: (%v,%d) (%v,%d) (%v,%d,%v)", ok1, rem1, ok2, rem2, ok3, rem3, retry)
	}

	now = now.Add(2 * time.Second)
	ok4, _, _ := l.Allow("127.0.0.1")
	if !ok4 {
		t.Fatal("expected refill after 2s")
	}
}
