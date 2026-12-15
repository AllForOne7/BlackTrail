package auth

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/crypto/argon2"
)

// Params are the Argon2id settings. They are written into every hash, so
// changing them later does not break old hashes: a hash made with other
// settings still verifies and is replaced at the next login.
type Params struct {
	MemoryKiB uint32
	Time      uint32
	Threads   uint8
	KeyLen    uint32
	SaltLen   uint32
}

// DefaultParams is the one place where the cost of a password check is set.
// See docs/auth.md for the reasoning and how to measure it on a real server.
var DefaultParams = Params{MemoryKiB: 46 * 1024, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}

// Limits of what a stored hash may ask for. They keep a damaged or foreign
// hash from making the server allocate gigabytes.
const (
	maxMemoryKiB = 256 * 1024
	maxTime      = 10
	maxThreads   = 4
)

// ErrBusy means too many passwords are being checked at the moment.
var ErrBusy = errors.New("too many password checks in progress")

// Hasher hashes and verifies passwords. Every check takes a lot of memory and
// processor time, so only a few run at once; the rest wait in a short queue,
// and beyond that they are turned away instead of piling up.
type Hasher struct {
	params  Params
	slots   chan struct{}
	waiting atomic.Int32
	queue   int32
	wait    time.Duration
	dummy   string
}

// NewHasher returns a Hasher that runs at most concurrency checks at once,
// keeps at most queue more waiting, and makes each wait no longer than wait.
func NewHasher(p Params, concurrency, queue int, wait time.Duration) (*Hasher, error) {
	if concurrency < 1 {
		return nil, errors.New("hasher needs at least one slot")
	}
	h := &Hasher{params: p, slots: make(chan struct{}, concurrency), queue: int32(queue), wait: wait}
	// A hash of a random password, made with the same settings: it makes a
	// login with an unknown name take as long as one with a wrong password.
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, err
	}
	d, err := h.hash(base64.RawStdEncoding.EncodeToString(secret))
	if err != nil {
		return nil, err
	}
	h.dummy = d
	return h, nil
}

// Hash returns the PHC string of password.
func (h *Hasher) Hash(ctx context.Context, password string) (string, error) {
	password = NormalizePassword(password) // here, so no caller can forget it
	release, err := h.acquire(ctx)
	if err != nil {
		return "", err
	}
	defer release()
	return h.hash(password)
}

// Verify checks password against an encoded hash. upgrade is true when the
// hash was made with settings other than the current ones.
func (h *Hasher) Verify(ctx context.Context, password, encoded string) (ok, upgrade bool, err error) {
	password = NormalizePassword(password)
	p, salt, want, perr := parse(encoded)
	if perr != nil {
		// A damaged hash can never match. The time is still spent, so the
		// answer does not tell it apart from a wrong password.
		return false, false, h.Burn(ctx, password)
	}
	release, err := h.acquire(ctx)
	if err != nil {
		return false, false, err
	}
	defer release()
	got := argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, uint32(len(want)))
	if subtle.ConstantTimeCompare(got, want) != 1 {
		return false, false, nil
	}
	return true, p != h.params, nil
}

// Burn spends the time of a check on a password that cannot match. It is used
// when the name is unknown, so that the answer takes as long as for a wrong password.
func (h *Hasher) Burn(ctx context.Context, password string) error {
	release, err := h.acquire(ctx)
	if err != nil {
		return err
	}
	defer release()
	p, salt, want, _ := parse(h.dummy)
	_ = argon2.IDKey([]byte(password), salt, p.Time, p.MemoryKiB, p.Threads, uint32(len(want)))
	return nil
}

func (h *Hasher) hash(password string) (string, error) {
	salt := make([]byte, h.params.SaltLen)
	if _, err := rand.Read(salt); err != nil {
		return "", fmt.Errorf("salt: %w", err)
	}
	key := argon2.IDKey([]byte(password), salt, h.params.Time, h.params.MemoryKiB, h.params.Threads, h.params.KeyLen)
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version,
		h.params.MemoryKiB, h.params.Time, h.params.Threads,
		base64.RawStdEncoding.EncodeToString(salt), base64.RawStdEncoding.EncodeToString(key)), nil
}

// acquire waits for a free slot. The queue and the wait are both limited.
func (h *Hasher) acquire(ctx context.Context) (release func(), err error) {
	release = func() { <-h.slots }
	select {
	case h.slots <- struct{}{}:
		return release, nil
	default:
	}
	if h.waiting.Add(1) > h.queue {
		h.waiting.Add(-1)
		return nil, ErrBusy
	}
	defer h.waiting.Add(-1)
	timer := time.NewTimer(h.wait)
	defer timer.Stop()
	select {
	case h.slots <- struct{}{}:
		return release, nil
	case <-timer.C:
		return nil, ErrBusy
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// parse reads a PHC string of the form $argon2id$v=19$m=...,t=...,p=...$salt$hash.
func parse(encoded string) (p Params, salt, key []byte, err error) {
	bad := errors.New("not an argon2id hash")
	f := strings.Split(encoded, "$")
	if len(f) != 6 || f[0] != "" || f[1] != "argon2id" || f[2] != "v="+strconv.Itoa(argon2.Version) {
		return p, nil, nil, bad
	}
	var m, t, th uint64
	for kv := range strings.SplitSeq(f[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return p, nil, nil, bad
		}
		n, perr := strconv.ParseUint(v, 10, 32)
		if perr != nil {
			return p, nil, nil, bad
		}
		switch k {
		case "m":
			m = n
		case "t":
			t = n
		case "p":
			th = n
		default:
			return p, nil, nil, bad
		}
	}
	if m < 8 || m > maxMemoryKiB || t < 1 || t > maxTime || th < 1 || th > maxThreads {
		return p, nil, nil, bad
	}
	salt, err = base64.RawStdEncoding.Strict().DecodeString(f[4])
	if err != nil || len(salt) < 8 || len(salt) > 64 {
		return p, nil, nil, bad
	}
	key, err = base64.RawStdEncoding.Strict().DecodeString(f[5])
	if err != nil || len(key) < 16 || len(key) > 64 {
		return p, nil, nil, bad
	}
	return Params{MemoryKiB: uint32(m), Time: uint32(t), Threads: uint8(th), KeyLen: uint32(len(key)), SaltLen: uint32(len(salt))}, salt, key, nil
}
