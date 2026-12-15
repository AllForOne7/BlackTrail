package ratelimit

import (
	"sync"
	"time"
)

// Backoff slows down repeated failures for one key, for example one login name.
// It never locks the key: a stranger who fails on purpose can make the owner
// wait a few seconds, but cannot shut the account out. The pause is served
// before the expensive check, and only a few requests per key may wait at once.
type Backoff struct {
	free       int           // failures that cost nothing
	forget     time.Duration // quiet time after which the failures are forgotten
	base, max  time.Duration // the first pause and its ceiling
	maxWaiters int
	maxKeys    int
	now        func() time.Time

	mu      sync.Mutex
	entries map[string]*backoffEntry
}

type backoffEntry struct {
	fails   int
	last    time.Time
	waiters int
}

// NewBackoff returns a Backoff that starts after free failures, doubles the
// pause from base up to max, and forgets a key after forget without failures.
func NewBackoff(free int, base, max, forget time.Duration, maxWaiters, maxKeys int, now func() time.Time) *Backoff {
	if now == nil {
		now = time.Now
	}
	return &Backoff{free: free, forget: forget, base: base, max: max, maxWaiters: maxWaiters,
		maxKeys: maxKeys, now: now, entries: make(map[string]*backoffEntry)}
}

// Enter registers a request for key and returns the pause it has to serve.
// ok is false when too many requests for the key already wait, or when the map
// is full. The caller must call done exactly once.
func (b *Backoff) Enter(key string) (pause time.Duration, done func(), ok bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	now := b.now()
	e := b.entries[key]
	if e != nil && now.Sub(e.last) > b.forget && e.waiters == 0 {
		delete(b.entries, key)
		e = nil
	}
	if e == nil {
		if len(b.entries) >= b.maxKeys {
			b.sweepLocked(now)
			if len(b.entries) >= b.maxKeys {
				return 0, nil, false
			}
		}
		e = &backoffEntry{last: now}
		b.entries[key] = e
	}
	if e.fails > b.free && e.waiters >= b.maxWaiters {
		return 0, nil, false
	}
	e.waiters++
	pause = b.pause(e.fails)
	return pause, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		e.waiters--
	}, true
}

// Fail records a failure for key.
func (b *Backoff) Fail(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.entries[key]; e != nil {
		e.fails++
		e.last = b.now()
	}
}

// Reset forgets the failures of key, for example after a successful login.
func (b *Backoff) Reset(key string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if e := b.entries[key]; e != nil {
		e.fails = 0
		e.last = b.now()
	}
}

// Len is the number of keys that are being tracked.
func (b *Backoff) Len() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return len(b.entries)
}

// Sweep forgets the keys that are quiet. It is meant to run from time to time.
func (b *Backoff) Sweep() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.sweepLocked(b.now())
}

func (b *Backoff) sweepLocked(now time.Time) {
	for k, e := range b.entries {
		if e.waiters == 0 && now.Sub(e.last) > b.forget {
			delete(b.entries, k)
		}
	}
}

func (b *Backoff) pause(fails int) time.Duration {
	if fails <= b.free {
		return 0
	}
	d := b.base
	for i := b.free + 1; i < fails && d < b.max; i++ {
		d *= 2
	}
	return min(d, b.max)
}
