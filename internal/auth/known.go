package auth

import (
	"sync"
	"time"
)

// knownPairs remembers which address a person has signed in from before.
//
// Someone who fails on purpose against a name can make strangers wait, and a
// pause that a stranger can cause must not shut the owner out. So an address
// that has already signed in as this name once is let past the per-name pause
// and past the address-wide failure block. The per-pair limit still applies to
// it. The memory is bounded and is lost on restart, which only means the owner
// waits like anybody else until the next successful sign-in.
type knownPairs struct {
	ttl time.Duration
	max int
	now func() time.Time

	mu    sync.Mutex
	until map[string]time.Time
}

func newKnownPairs(ttl time.Duration, max int, now func() time.Time) *knownPairs {
	return &knownPairs{ttl: ttl, max: max, now: now, until: make(map[string]time.Time)}
}

func (k *knownPairs) has(key string) bool {
	k.mu.Lock()
	defer k.mu.Unlock()
	t, ok := k.until[key]
	return ok && k.now().Before(t)
}

// add remembers the pair. A full table remembers nothing new: that is the safe
// side, because it only removes a convenience.
func (k *knownPairs) add(key string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	now := k.now()
	if _, ok := k.until[key]; !ok && len(k.until) >= k.max {
		k.sweepLocked(now)
		if len(k.until) >= k.max {
			return
		}
	}
	k.until[key] = now.Add(k.ttl)
}

func (k *knownPairs) sweep() {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.sweepLocked(k.now())
}

func (k *knownPairs) sweepLocked(now time.Time) {
	for key, t := range k.until {
		if !now.Before(t) {
			delete(k.until, key)
		}
	}
}
