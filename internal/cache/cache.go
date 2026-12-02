// Package cache provides a bounded in-memory LRU cache with per-entry TTL,
// stale-while-revalidate, strong ETags, and singleflight request coalescing.
package cache

import (
	"container/list"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sync"
	"time"
)

// Status describes how a cached fetch was satisfied.
type Status string

const (
	StatusHit   Status = "hit"
	StatusMiss  Status = "miss"
	StatusStale Status = "stale"
)

// Entry represents a cached payload and its metadata.
type Entry struct {
	Data      []byte
	ETag      string
	FetchedAt time.Time
	ExpiresAt time.Time
	StaleAt   time.Time
}

// Stats captures live cache observability counters.
type Stats struct {
	Entries int    `json:"entries"`
	MaxSize int    `json:"max_size"`
	Hits    uint64 `json:"hits"`
	Misses  uint64 `json:"misses"`
	Stales  uint64 `json:"stales"`
}

type lruItem struct {
	key   string
	entry Entry
}

type flight struct {
	done  chan struct{}
	entry Entry
	err   error
}

// Store is a thread-safe bounded LRU cache with singleflight and SWR.
type Store struct {
	maxEntries int
	now        func() time.Time

	mu      sync.Mutex
	ll      *list.List
	items   map[string]*list.Element
	flights map[string]*flight
	hits    uint64
	misses  uint64
	stales  uint64
}

// New creates a Store holding at most maxEntries items (default 1024).
func New(maxEntries int, now func() time.Time) *Store {
	if maxEntries <= 0 {
		maxEntries = 1024
	}
	if now == nil {
		now = time.Now
	}
	return &Store{
		maxEntries: maxEntries,
		now:        now,
		ll:         list.New(),
		items:      make(map[string]*list.Element, maxEntries),
		flights:    make(map[string]*flight),
	}
}

// Stats returns a snapshot of cache counters.
func (s *Store) Stats() Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Stats{
		Entries: s.ll.Len(),
		MaxSize: s.maxEntries,
		Hits:    s.hits,
		Misses:  s.misses,
		Stales:  s.stales,
	}
}

// GetOrFetch returns a cached entry if fresh, serves a stale entry while
// refreshing in the background if within staleGrace, or coalesces concurrent
// misses via singleflight so only one loader runs per key.
func (s *Store) GetOrFetch(
	ctx context.Context,
	key string,
	ttl time.Duration,
	staleGrace time.Duration,
	loader func(context.Context) ([]byte, error),
) (Entry, Status, error) {
	now := s.now()

	s.mu.Lock()
	if el, ok := s.items[key]; ok {
		it := el.Value.(*lruItem)
		if now.Before(it.entry.ExpiresAt) {
			s.ll.MoveToFront(el)
			s.hits++
			e := cloneEntry(it.entry)
			s.mu.Unlock()
			return e, StatusHit, nil
		}
		if staleGrace > 0 && now.Before(it.entry.StaleAt) {
			s.ll.MoveToFront(el)
			s.stales++
			e := cloneEntry(it.entry)
			if _, inFlight := s.flights[key]; !inFlight {
				f := &flight{done: make(chan struct{})}
				s.flights[key] = f
				go s.runFlight(context.Background(), key, ttl, staleGrace, loader, f)
			}
			s.mu.Unlock()
			return e, StatusStale, nil
		}
	}

	if f, ok := s.flights[key]; ok {
		s.mu.Unlock()
		select {
		case <-f.done:
			if f.err != nil {
				return Entry{}, StatusMiss, f.err
			}
			return cloneEntry(f.entry), StatusHit, nil
		case <-ctx.Done():
			return Entry{}, StatusMiss, ctx.Err()
		}
	}

	s.misses++
	f := &flight{done: make(chan struct{})}
	s.flights[key] = f
	s.mu.Unlock()

	go s.runFlight(context.WithoutCancel(ctx), key, ttl, staleGrace, loader, f)

	select {
	case <-f.done:
		if f.err != nil {
			return Entry{}, StatusMiss, f.err
		}
		return cloneEntry(f.entry), StatusMiss, nil
	case <-ctx.Done():
		return Entry{}, StatusMiss, ctx.Err()
	}
}

func (s *Store) runFlight(
	ctx context.Context,
	key string,
	ttl time.Duration,
	staleGrace time.Duration,
	loader func(context.Context) ([]byte, error),
	f *flight,
) {
	data, err := loader(ctx)
	if err == nil {
		now := s.now()
		copied := append([]byte(nil), data...)
		entry := Entry{
			Data:      copied,
			ETag:      computeETag(copied),
			FetchedAt: now,
			ExpiresAt: now.Add(ttl),
			StaleAt:   now.Add(ttl + staleGrace),
		}
		s.put(key, entry)
		f.entry = entry
	} else {
		f.err = err
	}

	s.mu.Lock()
	delete(s.flights, key)
	s.mu.Unlock()
	close(f.done)
}

func (s *Store) put(key string, entry Entry) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if el, ok := s.items[key]; ok {
		s.ll.MoveToFront(el)
		el.Value.(*lruItem).entry = entry
		return
	}
	el := s.ll.PushFront(&lruItem{key: key, entry: entry})
	s.items[key] = el
	for s.ll.Len() > s.maxEntries {
		oldest := s.ll.Back()
		if oldest == nil {
			break
		}
		s.ll.Remove(oldest)
		delete(s.items, oldest.Value.(*lruItem).key)
	}
}

func computeETag(data []byte) string {
	sum := sha256.Sum256(data)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

func cloneEntry(e Entry) Entry {
	cp := e
	cp.Data = append([]byte(nil), e.Data...)
	return cp
}
