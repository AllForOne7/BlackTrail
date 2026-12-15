package auth

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"
)

// Cheap settings: the tests check the logic, not the strength.
var testParams = Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

func newTestHasher(t *testing.T) *Hasher {
	t.Helper()
	h, err := NewHasher(testParams, 2, 4, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestHashAndVerify(t *testing.T) {
	h := newTestHasher(t)
	ctx := context.Background()
	enc, err := h.Hash(ctx, "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(enc, "$argon2id$v=19$m=64,t=1,p=1$") {
		t.Fatalf("not a PHC string: %q", enc)
	}
	if strings.Contains(enc, "correct horse") {
		t.Fatal("the hash contains the password")
	}
	ok, upgrade, err := h.Verify(ctx, "correct horse", enc)
	if err != nil || !ok || upgrade {
		t.Fatalf("right password: ok=%v upgrade=%v err=%v", ok, upgrade, err)
	}
	for _, wrong := range []string{"correct horsf", "", "Correct horse", "correct horse "} {
		if ok, _, err := h.Verify(ctx, wrong, enc); ok || err != nil {
			t.Fatalf("%q: ok=%v err=%v", wrong, ok, err)
		}
	}
	other, _ := h.Hash(ctx, "correct horse")
	if other == enc {
		t.Fatal("two hashes of one password must differ: the salt is random")
	}
}

func TestVerifyUpgradesOldParams(t *testing.T) {
	old, err := NewHasher(Params{MemoryKiB: 32, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}, 1, 1, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	enc, _ := old.Hash(context.Background(), "secret-password")
	ok, upgrade, err := newTestHasher(t).Verify(context.Background(), "secret-password", enc)
	if err != nil || !ok || !upgrade {
		t.Fatalf("an old hash must verify and ask for an upgrade: ok=%v upgrade=%v err=%v", ok, upgrade, err)
	}
}

func TestVerifyRejectsDamagedHashes(t *testing.T) {
	h := newTestHasher(t)
	valid, _ := h.Hash(context.Background(), "secret-password")
	parts := strings.Split(valid, "$")
	bad := []string{
		"", "plain", "$argon2i$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$" + parts[5],
		"$argon2id$v=18$m=64,t=1,p=1$c2FsdHNhbHQ$" + parts[5],
		"$argon2id$v=19$m=999999999,t=1,p=1$c2FsdHNhbHQ$" + parts[5], // would ask for a terabyte
		"$argon2id$v=19$m=64,t=999,p=1$c2FsdHNhbHQ$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=200$c2FsdHNhbHQ$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=1$!!!$" + parts[5],
		"$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHQ$",
		"$argon2id$v=19$m=64,t=1,p=1$c2FsdHNhbHQ",
		"$argon2id$v=19$m=64,t=1,x=1$c2FsdHNhbHQ$" + parts[5],
	}
	for _, enc := range bad {
		ok, _, err := h.Verify(context.Background(), "secret-password", enc)
		if ok || err != nil {
			t.Errorf("%q: ok=%v err=%v, want a plain refusal", enc, ok, err)
		}
	}
}

func TestBurnWorks(t *testing.T) {
	if err := newTestHasher(t).Burn(context.Background(), "anything"); err != nil {
		t.Fatal(err)
	}
}

func TestHasherLimitsConcurrency(t *testing.T) {
	// One slot, one place in the queue: a third caller is turned away at once.
	h, err := NewHasher(Params{MemoryKiB: 8 * 1024, Time: 3, Threads: 1, KeyLen: 32, SaltLen: 16}, 1, 1, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan error, 8)
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := h.Hash(context.Background(), "secret-password")
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	var ok, busy int
	for err := range results {
		switch {
		case err == nil:
			ok++
		case errors.Is(err, ErrBusy):
			busy++
		default:
			t.Fatal(err)
		}
	}
	if ok < 1 || busy < 1 || ok+busy != 8 {
		t.Fatalf("ok=%d busy=%d: the queue must turn some callers away without failing others", ok, busy)
	}
}

func TestHasherWaitIsLimited(t *testing.T) {
	h, err := NewHasher(testParams, 1, 5, 50*time.Millisecond)
	if err != nil {
		t.Fatal(err)
	}
	h.slots <- struct{}{} // the only slot is taken
	start := time.Now()
	_, err = h.Hash(context.Background(), "secret-password")
	if !errors.Is(err, ErrBusy) {
		t.Fatalf("got %v, want ErrBusy", err)
	}
	if time.Since(start) > time.Second {
		t.Fatal("the wait must be bounded")
	}
	if h.waiting.Load() != 0 {
		t.Fatal("the queue counter must go back to zero")
	}
}

func TestHasherStopsWithContext(t *testing.T) {
	h, _ := NewHasher(testParams, 1, 5, time.Minute)
	h.slots <- struct{}{}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := h.Hash(ctx, "secret-password"); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
}

func BenchmarkDefaultParams(b *testing.B) {
	h, err := NewHasher(DefaultParams, 1, 1, time.Minute)
	if err != nil {
		b.Fatal(err)
	}
	for b.Loop() {
		if _, err := h.Hash(context.Background(), "benchmark-password"); err != nil {
			b.Fatal(err)
		}
	}
}

// A password typed with another byte sequence for the same letters must still work.
func TestHashAndVerifyNormalise(t *testing.T) {
	h, err := NewHasher(testParams, 1, 4, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := h.Hash(context.Background(), "caf\u00e9-au-lait-2")
	if err != nil {
		t.Fatal(err)
	}
	ok, _, err := h.Verify(context.Background(), "cafe\u0301-au-lait-2", hash)
	if err != nil || !ok {
		t.Fatalf("ok=%v err=%v: the decomposed form must match", ok, err)
	}
}
