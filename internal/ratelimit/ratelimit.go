// Package ratelimit limits how often something may happen, in the memory of one
// process. The platform runs as one server, so the counters need no shared store.
// A restart forgives everybody, which is acceptable for these limits.
package ratelimit

import (
	"sync"
	"time"
)

// Limiter is a set of token buckets, one per key. Every bucket holds up to
// burst tokens and gets them back evenly over the period. The number of keys is
// capped, because the keys come from strangers.
type Limiter struct {
	burst   float64
	perSec  float64
	maxKeys int
	now     func() time.Time

	mu      sync.Mutex
	buckets map[string]*bucket
}

type bucket struct {
	tokens float64
	last   time.Time
}

// New returns a limiter that lets burst events happen at once and then n per period.
func New(burst, n int, period time.Duration, maxKeys int, now func() time.Time) *Limiter {
	if now == nil {
		now = time.Now
	}
	return &Limiter{
		burst: float64(burst), perSec: float64(n) / period.Seconds(),
		maxKeys: maxKeys, now: now, buckets: make(map[string]*bucket),
	}
}

// Allow takes one token for key. When there is none it reports how long to wait.
func (l *Limiter) Allow(key string) (ok bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, retry := l.refill(key)
	if b == nil {
		return false, retry
	}
	if b.tokens < 1 {
		return false, l.wait(b)
	}
	b.tokens--
	return true, 0
}

// Blocked reports whether key has no token left, without taking one.
func (l *Limiter) Blocked(key string) (blocked bool, retryAfter time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	b, retry := l.refill(key)
	if b == nil {
		return true, retry
	}
	if b.tokens < 1 {
		return true, l.wait(b)
	}
	return false, 0
}

// Spend takes one token for key even when none is left, so a series of
// failures keeps the key blocked for longer.
func (l *Limiter) Spend(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, _ := l.refill(key); b != nil {
		b.tokens--
		// The debt is limited: a key cannot be locked out for longer than a full period.
		if b.tokens < -l.burst {
			b.tokens = -l.burst
		}
	}
}

// Refund gives back a token taken for an attempt that was never made, because
// the server was too busy for it.
func (l *Limiter) Refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, _ := l.refill(key); b != nil {
		b.tokens = min(l.burst, b.tokens+1)
	}
}

// Len is the number of keys that are being tracked.
func (l *Limiter) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// Sweep forgets the keys that have recovered completely. It is meant to run
// from time to time.
func (l *Limiter) Sweep() {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.now()
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// refill returns the bucket of key brought up to date. For a new key on a full
// map it returns nil and a wait: refusing is safer than forgetting somebody
// else's counter, and it only happens while the map is being flooded.
func (l *Limiter) refill(key string) (*bucket, time.Duration) {
	now := l.now()
	b, ok := l.buckets[key]
	if !ok {
		if len(l.buckets) >= l.maxKeys {
			l.sweepLocked(now)
			if len(l.buckets) >= l.maxKeys {
				return nil, time.Minute
			}
		}
		b = &bucket{tokens: l.burst, last: now}
		l.buckets[key] = b
		return b, 0
	}
	if dt := now.Sub(b.last).Seconds(); dt > 0 {
		b.tokens = min(l.burst, b.tokens+dt*l.perSec)
		b.last = now
	}
	return b, 0
}

func (l *Limiter) sweepLocked(now time.Time) {
	for k, b := range l.buckets {
		if b.tokens+now.Sub(b.last).Seconds()*l.perSec >= l.burst {
			delete(l.buckets, k)
		}
	}
}

// wait is the time until b has one token again, rounded up to a whole second.
func (l *Limiter) wait(b *bucket) time.Duration {
	need := 1 - b.tokens
	d := time.Duration(need / l.perSec * float64(time.Second))
	return (d + time.Second - 1).Truncate(time.Second)
}
