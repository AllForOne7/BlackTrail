package ratelimit

import (
	"fmt"
	"testing"
	"time"
)

type clock struct{ t time.Time }

func (c *clock) now() time.Time          { return c.t }
func (c *clock) advance(d time.Duration) { c.t = c.t.Add(d) }
func newClock() *clock                   { return &clock{t: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)} }

func TestLimiterBurstAndRefill(t *testing.T) {
	c := newClock()
	l := New(3, 6, time.Minute, 100, c.now) // 3 at once, then one every 10 s
	for i := range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatalf("event %d refused inside the burst", i)
		}
	}
	ok, wait := l.Allow("a")
	if ok || wait != 10*time.Second {
		t.Fatalf("fourth event: ok=%v wait=%v, want refused for 10s", ok, wait)
	}
	if ok, _ := l.Allow("b"); !ok {
		t.Fatal("another key must not be affected")
	}
	c.advance(10 * time.Second)
	if ok, _ := l.Allow("a"); !ok {
		t.Fatal("one token must come back after 10 s")
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("only one token came back")
	}
	c.advance(time.Hour)
	for range 3 {
		if ok, _ := l.Allow("a"); !ok {
			t.Fatal("the bucket must refill completely, but never above the burst")
		}
	}
	if ok, _ := l.Allow("a"); ok {
		t.Fatal("the bucket must not hold more than the burst")
	}
}

func TestLimiterBlockedAndSpend(t *testing.T) {
	c := newClock()
	l := New(2, 2, time.Minute, 100, c.now)
	if b, _ := l.Blocked("k"); b {
		t.Fatal("a new key is not blocked")
	}
	l.Spend("k")
	l.Spend("k")
	if b, _ := l.Blocked("k"); !b {
		t.Fatal("two failures must block a burst of two")
	}
	for range 50 {
		l.Spend("k")
	}
	// The debt is capped, so the key is free again after a bounded time.
	c.advance(5 * time.Minute)
	if b, _ := l.Blocked("k"); b {
		t.Fatal("a key must recover after a few periods, however many failures it had")
	}
}

func TestLimiterIsBoundedAndFailsClosed(t *testing.T) {
	c := newClock()
	l := New(1, 1, time.Minute, 100, c.now)
	for i := range 100 {
		l.Allow(fmt.Sprint("key", i))
	}
	if ok, wait := l.Allow("one more"); ok || wait <= 0 {
		t.Fatalf("a full map must refuse new keys, got ok=%v wait=%v", ok, wait)
	}
	if got := l.Len(); got != 100 {
		t.Fatalf("map grew to %d", got)
	}
	if ok, _ := l.Allow("key5"); ok {
		t.Fatal("an existing key keeps its own counter")
	}
	c.advance(2 * time.Minute) // everybody recovered
	if ok, _ := l.Allow("one more"); !ok {
		t.Fatal("recovered keys must make room")
	}
	if got := l.Len(); got > 100 {
		t.Fatalf("map grew to %d", got)
	}
}

func TestLimiterSweep(t *testing.T) {
	c := newClock()
	l := New(2, 2, time.Minute, 100, c.now)
	l.Allow("a")
	l.Allow("b")
	l.Sweep()
	if l.Len() != 2 {
		t.Fatal("keys that have not recovered stay")
	}
	c.advance(time.Hour)
	l.Sweep()
	if l.Len() != 0 {
		t.Fatalf("recovered keys must go, %d left", l.Len())
	}
}

func TestBackoff(t *testing.T) {
	c := newClock()
	b := NewBackoff(2, 500*time.Millisecond, 5*time.Second, 15*time.Minute, 3, 100, c.now)
	enter := func() time.Duration {
		t.Helper()
		p, done, ok := b.Enter("olena")
		if !ok {
			t.Fatal("refused")
		}
		done()
		return p
	}
	want := []time.Duration{0, 0, 0, 500 * time.Millisecond, time.Second, 2 * time.Second, 4 * time.Second, 5 * time.Second, 5 * time.Second}
	for i, w := range want {
		if got := enter(); got != w {
			t.Fatalf("after %d failures: pause %v, want %v", i, got, w)
		}
		b.Fail("olena")
	}
	b.Reset("olena")
	if got := enter(); got != 0 {
		t.Fatalf("after Reset the pause is %v", got)
	}
	for range 5 {
		b.Fail("olena")
	}
	c.advance(16 * time.Minute)
	if got := enter(); got != 0 {
		t.Fatalf("failures must be forgotten after a quiet time, pause %v", got)
	}
}

func TestBackoffLimitsWaiters(t *testing.T) {
	c := newClock()
	b := NewBackoff(0, time.Second, 5*time.Second, time.Hour, 3, 100, c.now)
	_, done, _ := b.Enter("x")
	done()
	b.Fail("x")
	var dones []func()
	for range 3 {
		_, d, ok := b.Enter("x")
		if !ok {
			t.Fatal("three waiters are allowed")
		}
		dones = append(dones, d)
	}
	if _, _, ok := b.Enter("x"); ok {
		t.Fatal("the fourth waiter must be refused")
	}
	if _, _, ok := b.Enter("y"); !ok {
		t.Fatal("another key must not be affected")
	}
	dones[0]()
	if _, _, ok := b.Enter("x"); !ok {
		t.Fatal("a waiter that left must free its place")
	}
}

func TestBackoffIsBounded(t *testing.T) {
	c := newClock()
	b := NewBackoff(0, time.Second, 5*time.Second, time.Hour, 3, 10, c.now)
	for i := range 10 {
		_, done, ok := b.Enter(fmt.Sprint(i))
		if !ok {
			t.Fatal("refused below the cap")
		}
		done()
	}
	if _, _, ok := b.Enter("extra"); ok {
		t.Fatal("a full map must refuse new keys")
	}
	if b.Len() != 10 {
		t.Fatalf("map grew to %d", b.Len())
	}
	c.advance(2 * time.Hour)
	if _, done, ok := b.Enter("extra"); !ok {
		t.Fatal("quiet keys must make room")
	} else {
		done()
	}
}
