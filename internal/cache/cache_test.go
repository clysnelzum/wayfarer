package cache

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestCacheHitMissSWRAndSingleflight(t *testing.T) {
	now := time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)
	var mu sync.Mutex
	clock := func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		return now
	}
	advance := func(d time.Duration) {
		mu.Lock()
		now = now.Add(d)
		mu.Unlock()
	}

	st := New(16, clock)
	var calls atomic.Int32
	gate := make(chan struct{})

	loader := func(ctx context.Context) ([]byte, error) {
		calls.Add(1)
		<-gate
		return []byte(`{"ok":true}`), nil
	}

	// 10 concurrent misses should coalesce into 1 loader call.
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			entry, _, err := st.GetOrFetch(context.Background(), "k1", 30*time.Second, 60*time.Second, loader)
			if err != nil || string(entry.Data) != `{"ok":true}` || entry.ETag == "" {
				t.Errorf("unexpected entry=(%q,%q) err=%v", string(entry.Data), entry.ETag, err)
			}
		}()
	}
	time.Sleep(25 * time.Millisecond)
	close(gate)
	wg.Wait()

	if calls.Load() != 1 {
		t.Fatalf("expected 1 coalesced loader call, got %d", calls.Load())
	}

	// Fresh hit.
	_, status, err := st.GetOrFetch(context.Background(), "k1", 30*time.Second, 60*time.Second, func(ctx context.Context) ([]byte, error) {
		t.Fatal("loader should not run on fresh hit")
		return nil, nil
	})
	if err != nil || status != StatusHit {
		t.Fatalf("got status=%s err=%v, want hit", status, err)
	}

	// Advance into stale grace window -> returns stale immediately and refreshes in background.
	advance(40 * time.Second)
	refreshed := make(chan struct{}, 1)
	entry, status, err := st.GetOrFetch(context.Background(), "k1", 30*time.Second, 60*time.Second, func(ctx context.Context) ([]byte, error) {
		refreshed <- struct{}{}
		return []byte(`{"ok":2}`), nil
	})
	if err != nil || status != StatusStale || string(entry.Data) != `{"ok":true}` {
		t.Fatalf("expected stale response, got status=%s data=%s err=%v", status, string(entry.Data), err)
	}
	<-refreshed
}
