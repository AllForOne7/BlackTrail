package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type env struct {
	svc   *Service
	store *fakeStore
	clk   *clock
}

func setup(t *testing.T) *env {
	t.Helper()
	return setupWith(t, DefaultLimits)
}

func setupWith(t *testing.T, limits Limits) *env {
	t.Helper()
	st := newFakeStore()
	clk := &clock{t: time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)}
	h, err := NewHasher(testParams, 4, 64, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return &env{svc: NewService(Options{Store: st, Hasher: h, Policy: DefaultSessionPolicy, Limits: limits, Now: clk.Now}), store: st, clk: clk}
}

var (
	ctx    = context.Background()
	addr1  = netip.MustParseAddr("203.0.113.7")
	addr2  = netip.MustParseAddr("203.0.113.8")
	goodPW = "correct horse battery"
)

func (e *env) register(t *testing.T, handle string) Session {
	t.Helper()
	s, _, err := e.svc.Register(ctx, netip.MustParseAddr("198.51.100.1"), handle, goodPW, "", true)
	if err != nil {
		t.Fatalf("register %s: %v", handle, err)
	}
	return s
}

func TestRegister(t *testing.T) {
	e := setup(t)
	s, u, err := e.svc.Register(ctx, addr1, "Olena", goodPW, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if u.Handle != "Olena" || u.Role != "student" || !u.Active {
		t.Fatalf("unexpected user %+v", u)
	}
	acc := e.store.user("olena")
	if !strings.HasPrefix(acc.PasswordHash, "$argon2id$") || strings.Contains(acc.PasswordHash, goodPW) {
		t.Fatalf("password is not stored as an Argon2id hash: %q", acc.PasswordHash)
	}
	// The store sees the hash of the token and never the token.
	raw, err := base64.RawURLEncoding.DecodeString(s.Token)
	if err != nil || len(raw) != 32 {
		t.Fatalf("token is not 32 bytes of base64url: %v", err)
	}
	sum := sha256.Sum256(raw)
	e.store.mu.Lock()
	for k, se := range e.store.sessions {
		if k == s.Token || strings.Contains(k, s.Token) || bytes.Contains(se.hash, raw) {
			t.Error("the raw token reached the store")
		}
		if !bytes.Equal(se.hash, sum[:]) {
			t.Error("the stored value is not the SHA-256 of the token")
		}
	}
	e.store.mu.Unlock()
	if want := e.clk.Now().Add(30 * 24 * time.Hour); !s.ExpiresAt.Equal(want) {
		t.Errorf("expires %v, want %v", s.ExpiresAt, want)
	}
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatalf("the new session does not work: %v", err)
	}
}

func TestRegisterRefusals(t *testing.T) {
	cases := []struct {
		name, handle, password string
		want                   error
	}{
		{"short handle", "ab", goodPW, ErrHandleInvalid},
		{"bad characters", "ol ena", goodPW, ErrHandleInvalid},
		{"cyrillic", "олена", goodPW, ErrHandleInvalid},
		{"markup", "<script>", goodPW, ErrHandleInvalid},
		{"newline at the end", "olena\n", goodPW, ErrHandleInvalid},
		{"reserved", "Admin", goodPW, ErrHandleTaken},
		{"short password", "olena", "short", ErrPasswordTooShort},
		{"password is the handle", "olena-ua", "OLENA-UA", ErrPasswordIsHandle},
		{"password too long", "olena", strings.Repeat("a", 200), ErrPasswordTooLong},
	}
	for _, c := range cases {
		e := setup(t)
		_, _, err := e.svc.Register(ctx, addr1, c.handle, c.password, "", true)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
		if len(e.store.users) != 0 || len(e.store.sessions) != 0 {
			t.Errorf("%s: an account or a session was created", c.name)
		}
	}
}

func TestRegisterTakenIgnoresCase(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	for _, h := range []string{"Olena", "olena", "OLENA"} {
		if _, _, err := e.svc.Register(ctx, addr1, h, goodPW, "", true); !errors.Is(err, ErrHandleTaken) {
			t.Errorf("%s: got %v, want ErrHandleTaken", h, err)
		}
	}
}

func TestRegisterConcurrentSameHandle(t *testing.T) {
	e := setupWith(t, Limits{LoginPairPerMinute: 10, LoginAddrPerMinute: 20, LoginAddrFailures: 60,
		RegisterBurst: 1000, RegisterPerHour: 1000, RegisterTotalPerHour: 1000, PasswordChangeFailures: 5})
	var wg sync.WaitGroup
	var ok, taken, other atomic.Int32
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := "Olena"
			if i%2 == 1 {
				h = "olena"
			}
			_, _, err := e.svc.Register(ctx, addr1, h, goodPW, "", true)
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, ErrHandleTaken):
				taken.Add(1)
			default:
				other.Add(1)
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 || taken.Load() != 19 || other.Load() != 0 {
		t.Fatalf("ok=%d taken=%d other=%d, want exactly one success", ok.Load(), taken.Load(), other.Load())
	}
}

func TestRegisterRateLimit(t *testing.T) {
	l := DefaultLimits
	l.RegisterBurst, l.RegisterPerHour = 3, 3
	e := setupWith(t, l)
	for i := range 3 {
		if _, _, err := e.svc.Register(ctx, addr1, fmt.Sprintf("user%d", i), goodPW, "", true); err != nil {
			t.Fatal(err)
		}
	}
	var rl *RateLimitError
	if _, _, err := e.svc.Register(ctx, addr1, "user9", goodPW, "", true); !errors.As(err, &rl) || rl.RetryAfter <= 0 {
		t.Fatalf("got %v, want a rate limit with a wait", err)
	}
	if _, _, err := e.svc.Register(ctx, addr2, "other", goodPW, "", true); err != nil {
		t.Fatalf("another address must not be affected: %v", err)
	}
	// Addresses of one IPv6 /64 network share the limit.
	v6a, v6b := netip.MustParseAddr("2001:db8:1:2::1"), netip.MustParseAddr("2001:db8:1:2:ffff::9")
	for i := range 3 {
		if _, _, err := e.svc.Register(ctx, v6a, fmt.Sprintf("six%d", i), goodPW, "", true); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := e.svc.Register(ctx, v6b, "six9", goodPW, "", true); !errors.As(err, &rl) {
		t.Fatalf("the same /64 must share a limit, got %v", err)
	}
	// An IPv4 address in its IPv6 form is the same sender.
	mapped := netip.MustParseAddr("::ffff:203.0.113.7")
	if _, _, err := e.svc.Register(ctx, mapped, "mapped", goodPW, "", true); !errors.As(err, &rl) {
		t.Fatalf("an IPv4-mapped address must count as the IPv4 address, got %v", err)
	}
}

func TestRegisterFuse(t *testing.T) {
	l := DefaultLimits
	l.RegisterTotalPerHour = 2
	e := setupWith(t, l)
	for i := range 2 {
		if _, _, err := e.svc.Register(ctx, netip.MustParseAddr(fmt.Sprintf("203.0.113.%d", 10+i)), fmt.Sprintf("user%d", i), goodPW, "", true); err != nil {
			t.Fatal(err)
		}
	}
	var rl *RateLimitError
	if _, _, err := e.svc.Register(ctx, netip.MustParseAddr("203.0.113.99"), "user9", goodPW, "", true); !errors.As(err, &rl) {
		t.Fatalf("got %v, want the fuse", err)
	}
}

func TestLoginSuccess(t *testing.T) {
	e := setup(t)
	first := e.register(t, "Olena")
	s, u, err := e.svc.Login(ctx, addr1, "olena", goodPW, first.Token, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if u.Handle != "Olena" {
		t.Fatalf("handle %q", u.Handle)
	}
	if s.Token == first.Token {
		t.Fatal("a login must hand out a new token")
	}
	if _, err := e.svc.Authenticate(ctx, first.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("the session that came with the request must end at login")
	}
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
}

func TestLoginFailuresLookAlike(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	e.register(t, "Sleepy")
	e.store.set("Sleepy", func(u *fakeUser) { u.Active = false })
	cases := []struct{ name, handle, password string }{
		{"wrong password", "olena", "wrong password!"},
		{"unknown name", "nobody", goodPW},
		{"switched off", "Sleepy", goodPW},
		{"empty name", "", goodPW},
		{"empty password", "olena", ""},
		{"bad name", "ol ena", goodPW},
		{"password too long", "olena", strings.Repeat("x", 5000)},
	}
	for i, c := range cases {
		_, _, err := e.svc.Login(ctx, netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)), c.handle, c.password, "", "", true)
		if err != ErrInvalidCredentials { //nolint:errorlint // the exact value is the point
			t.Errorf("%s: got %v, want ErrInvalidCredentials", c.name, err)
		}
	}
}

func TestLoginMalformedInputSkipsTheDatabase(t *testing.T) {
	e := setup(t)
	before := e.store.lookups
	for _, h := range []string{"", "a", "ol ena", "'; drop table users;--", strings.Repeat("a", 64)} {
		e.svc.Login(ctx, addr1, h, goodPW, "", "", true)
	}
	e.svc.Login(ctx, addr1, "olena", strings.Repeat("p", 129), "", "", true)
	if e.store.lookups != before {
		t.Fatalf("%d lookups for input that cannot be a login", e.store.lookups-before)
	}
}

func TestLoginUnknownNameCostsAsMuchAsWrongPassword(t *testing.T) {
	st := newFakeStore()
	h, err := NewHasher(Params{MemoryKiB: 16 * 1024, Time: 2, Threads: 1, KeyLen: 32, SaltLen: 16}, 1, 4, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	svc := NewService(Options{Store: st, Hasher: h, Policy: DefaultSessionPolicy, Limits: DefaultLimits})
	if _, _, err := svc.Register(ctx, addr1, "Olena", goodPW, "", true); err != nil {
		t.Fatal(err)
	}
	measure := func(handle string) time.Duration {
		best := time.Hour
		for i := range 3 {
			start := time.Now()
			svc.Login(ctx, netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+50)), handle, "wrong password!", "", "", true)
			best = min(best, time.Since(start))
		}
		return best
	}
	wrong, unknown := measure("Olena"), measure("Nobody")
	if unknown < wrong/2 {
		t.Fatalf("unknown name %v against wrong password %v: the difference tells which names exist", unknown, wrong)
	}
}

func TestLoginUpgradesOldHash(t *testing.T) {
	e := setup(t)
	old, _ := NewHasher(Params{MemoryKiB: 32, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}, 1, 1, time.Second)
	hash, _ := old.Hash(ctx, goodPW)
	if _, err := e.store.CreateUser(ctx, "Olena", hash, NewSession{TokenHash: make([]byte, 32), Now: e.clk.Now(), ExpiresAt: e.clk.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.svc.Login(ctx, addr1, "Olena", goodPW, "", "", true); err != nil {
		t.Fatal(err)
	}
	got := e.store.user("Olena").PasswordHash
	if got == hash || !strings.Contains(got, "m=64,t=1,p=1") {
		t.Fatalf("the hash was not replaced with the current settings: %q", got)
	}
}

func TestLoginPairLimit(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	var rl *RateLimitError
	for i := range 10 {
		if _, _, err := e.svc.Login(ctx, addr1, "olena", "wrong password!", "", "", true); err != ErrInvalidCredentials { //nolint:errorlint
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, _, err := e.svc.Login(ctx, addr1, "olena", goodPW, "", "", true); !errors.As(err, &rl) {
		t.Fatalf("the eleventh attempt must be refused even with the right password, got %v", err)
	}
	if _, _, err := e.svc.Login(ctx, addr2, "olena", goodPW, "", "", true); err != nil {
		t.Fatalf("the owner from another address must get in: %v", err)
	}
	e.clk.Advance(time.Minute)
	if _, _, err := e.svc.Login(ctx, addr1, "olena", goodPW, "", "", true); err != nil {
		t.Fatalf("the limit must pass with time: %v", err)
	}
}

func TestLoginOneAddressManyNames(t *testing.T) {
	l := DefaultLimits
	l.LoginAddrPerMinute, l.LoginAddrFailures = 20, 1000
	e := setupWith(t, l)
	var rl *RateLimitError
	var refused int
	for i := range 30 {
		_, _, err := e.svc.Login(ctx, addr1, fmt.Sprintf("name%d", i), "guess-password", "", "", true)
		if errors.As(err, &rl) {
			refused++
		}
	}
	if refused != 10 {
		t.Fatalf("%d refused of 30, want 10: 20 attempts a minute per address", refused)
	}
}

func TestLoginFailuresPerAddressAreNotForgivenBySuccess(t *testing.T) {
	l := DefaultLimits
	l.LoginAddrPerMinute, l.LoginAddrFailures = 1000, 5
	e := setupWith(t, l)
	e.register(t, "Olena")
	var rl *RateLimitError
	for i := range 5 {
		e.svc.Login(ctx, addr1, fmt.Sprintf("guess%d", i), "guess-password", "", "", true)
	}
	// Logging in as oneself does not wipe the counter of the address.
	if _, _, err := e.svc.Login(ctx, addr1, "olena", goodPW, "", "", true); !errors.As(err, &rl) {
		t.Fatalf("after five failures the address is blocked, got %v", err)
	}
}

func TestLoginPausesAfterManyFailuresOnOneName(t *testing.T) {
	e := setupWith(t, Limits{LoginPairPerMinute: 1000, LoginAddrPerMinute: 1000, LoginAddrFailures: 1000,
		RegisterBurst: 5, RegisterPerHour: 5, RegisterTotalPerHour: 5, PasswordChangeFailures: 5})
	e.register(t, "Olena")
	for i := range 11 {
		// Many addresses: the pair and address limits stay out of the way.
		e.svc.Login(ctx, netip.MustParseAddr(fmt.Sprintf("192.0.2.%d", i+1)), "olena", "wrong password!", "", "", true)
	}
	short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
	defer cancel()
	// The owner is slowed down, not locked out: the request waits and gives up with the caller.
	_, _, err := e.svc.Login(short, netip.MustParseAddr("192.0.2.200"), "olena", goodPW, "", "", true)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v, want the pause to outlast a 100 ms context", err)
	}
	long, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if _, _, err := e.svc.Login(long, netip.MustParseAddr("192.0.2.201"), "olena", goodPW, "", "", true); err != nil {
		t.Fatalf("the owner must get in after the pause: %v", err)
	}
}

func TestLoginRefusedWhenPasswordChangedMeanwhile(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	acc := e.store.user("Olena")
	// The store reports that the hash no longer matches, as it would after a concurrent change.
	started, err := e.store.StartSession(ctx, acc.ID, "$argon2id$stale", NewSession{TokenHash: bytes.Repeat([]byte{1}, 32), Now: e.clk.Now(), ExpiresAt: e.clk.Now().Add(time.Hour)})
	if err != nil || started {
		t.Fatalf("started=%v err=%v: a stale hash must not start a session", started, err)
	}
}

func TestAuthenticate(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	id, err := e.svc.Authenticate(ctx, s.Token)
	if err != nil || id.Handle != "Olena" || len(id.SessionHash) != 32 {
		t.Fatalf("id=%+v err=%v", id, err)
	}
	other := make([]byte, 32)
	for _, token := range []string{
		"", "x", s.Token[:42], s.Token + "A", strings.Repeat("A", 43),
		base64.RawURLEncoding.EncodeToString(other), s.Token[:42] + "=", "../../etc/passwd", strings.Repeat("%", 43),
	} {
		if _, err := e.svc.Authenticate(ctx, token); !errors.Is(err, ErrNoSession) {
			t.Errorf("token %q: got %v, want ErrNoSession", token, err)
		}
	}
}

func TestAuthenticateStopsAtTheAbsoluteLimit(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	// An active user is seen every day, so the idle limit never triggers, but
	// the session still ends 30 days after the login.
	for range 29 {
		e.clk.Advance(24 * time.Hour)
		if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
			t.Fatalf("day %v: %v", e.clk.Now(), err)
		}
	}
	e.clk.Advance(25 * time.Hour)
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("the session must end at the absolute limit however active it was")
	}
}

func TestAuthenticateStopsAfterIdleTime(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	e.clk.Advance(6 * 24 * time.Hour)
	if _, err := e.svc.Authenticate(ctx, s.Token); err != nil {
		t.Fatalf("six days idle is fine for a student: %v", err)
	}
	e.clk.Advance(7*24*time.Hour + time.Minute)
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("a student idle for over seven days must sign in again")
	}
	if e.store.sessionsOf(e.store.user("Olena").ID) != 0 {
		t.Fatal("an expired session must be removed")
	}
}

func TestStaffSessionsAreShorter(t *testing.T) {
	e := setup(t)
	e.register(t, "Boss")
	e.store.set("Boss", func(u *fakeUser) { u.Role = "admin" })
	s, _, err := e.svc.Login(ctx, addr1, "Boss", goodPW, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if want := e.clk.Now().Add(7 * 24 * time.Hour); !s.ExpiresAt.Equal(want) {
		t.Fatalf("expires %v, want %v", s.ExpiresAt, want)
	}
	e.clk.Advance(9 * time.Hour)
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("an admin idle for nine hours must sign in again")
	}
}

func TestAuthenticateTouchesRarely(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	for range 5 {
		e.clk.Advance(time.Minute)
		e.svc.Authenticate(ctx, s.Token)
	}
	if e.store.touches != 0 {
		t.Fatalf("%d writes within ten minutes, want none", e.store.touches)
	}
	e.clk.Advance(11 * time.Minute)
	e.svc.Authenticate(ctx, s.Token)
	if e.store.touches != 1 {
		t.Fatalf("%d writes, want one after ten minutes", e.store.touches)
	}
}

func TestDisabledUserLosesTheSessionAtOnce(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	e.store.set("Olena", func(u *fakeUser) { u.Active = false })
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("a switched-off account must not pass the next request")
	}
}

func TestLogoutEndsTheSession(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	if err := e.svc.Logout(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("a revoked session must not come back")
	}
	if err := e.svc.Logout(ctx, "garbage"); err != nil {
		t.Fatalf("logging out with an unknown token is not an error: %v", err)
	}
}

func TestRevokeAll(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	a, _, _ := e.svc.Login(ctx, addr1, "Olena", goodPW, "", "", true)
	b, _, _ := e.svc.Login(ctx, addr2, "Olena", goodPW, "", "", true)
	id := e.store.user("Olena").ID
	if err := e.svc.RevokeAll(ctx, id); err != nil {
		t.Fatal(err)
	}
	for _, tok := range []string{a.Token, b.Token} {
		if _, err := e.svc.Authenticate(ctx, tok); !errors.Is(err, ErrNoSession) {
			t.Fatal("every session must end")
		}
	}
}

func TestSessionsPerUserAreCapped(t *testing.T) {
	l := DefaultLimits
	l.LoginPairPerMinute, l.LoginAddrPerMinute = 1000, 1000
	e := setupWith(t, l)
	e.register(t, "Olena")
	var tokens []string
	for i := range MaxSessions + 3 {
		e.clk.Advance(time.Second)
		s, _, err := e.svc.Login(ctx, addr1, "olena", goodPW, "", "", true)
		if err != nil {
			t.Fatalf("login %d: %v", i, err)
		}
		tokens = append(tokens, s.Token)
	}
	if n := e.store.sessionsOf(e.store.user("olena").ID); n != MaxSessions {
		t.Fatalf("%d sessions, want %d", n, MaxSessions)
	}
	if _, err := e.svc.Authenticate(ctx, tokens[0]); !errors.Is(err, ErrNoSession) {
		t.Fatal("the oldest session must go first")
	}
	if _, err := e.svc.Authenticate(ctx, tokens[len(tokens)-1]); err != nil {
		t.Fatal("the newest session must stay")
	}
}

func TestChangePassword(t *testing.T) {
	e := setup(t)
	first := e.register(t, "Olena")
	here, _, _ := e.svc.Login(ctx, addr1, "Olena", goodPW, "", "", true)
	id := e.store.user("Olena").ID
	hereHash, _ := hashToken(here.Token)
	_ = hereHash

	if err := e.svc.ChangePassword(ctx, id, here.Token, goodPW, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, here.Token); err != nil {
		t.Fatalf("the session that changed the password stays: %v", err)
	}
	if _, err := e.svc.Authenticate(ctx, first.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("other sessions must end when the password changes")
	}
	if _, _, err := e.svc.Login(ctx, addr2, "Olena", goodPW, "", "", true); err != ErrInvalidCredentials { //nolint:errorlint
		t.Fatalf("the old password must stop working, got %v", err)
	}
	if _, _, err := e.svc.Login(ctx, addr2, "Olena", "a brand new password", "", "", true); err != nil {
		t.Fatalf("the new password must work: %v", err)
	}
}

func TestChangePasswordRefusals(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	id := e.store.user("Olena").ID
	if err := e.svc.ChangePassword(ctx, id, s.Token, "wrong password!", "a brand new password"); err != ErrInvalidCredentials { //nolint:errorlint
		t.Fatalf("wrong current password: %v", err)
	}
	if err := e.svc.ChangePassword(ctx, id, s.Token, goodPW, "short"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("weak new password: %v", err)
	}
	if err := e.svc.ChangePassword(ctx, 9999, s.Token, goodPW, "a brand new password"); err != ErrInvalidCredentials { //nolint:errorlint
		t.Fatalf("unknown account: %v", err)
	}
	if _, _, err := e.svc.Login(ctx, addr2, "Olena", goodPW, "", "", true); err != nil {
		t.Fatalf("a refused change must leave the password alone: %v", err)
	}
}

func TestChangePasswordGuessingIsLimited(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	id := e.store.user("Olena").ID
	var rl *RateLimitError
	for range 5 {
		e.svc.ChangePassword(ctx, id, s.Token, "wrong password!", "a brand new password")
	}
	if err := e.svc.ChangePassword(ctx, id, s.Token, goodPW, "a brand new password"); !errors.As(err, &rl) {
		t.Fatalf("got %v, want a rate limit after five wrong current passwords", err)
	}
}

func TestChangePasswordRace(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	id := e.store.user("Olena").ID
	var wg sync.WaitGroup
	var ok, conflict atomic.Int32
	for i := range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			err := e.svc.ChangePassword(ctx, id, s.Token, goodPW, fmt.Sprintf("new password number %d", i))
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, ErrConflict), errors.Is(err, ErrInvalidCredentials):
				// Lost the race: either the hash changed under it, or it
				// started late and the old password no longer matched.
				conflict.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 || conflict.Load() != 5 {
		t.Fatalf("ok=%d lost=%d: one change must win and the others must not overwrite it", ok.Load(), conflict.Load())
	}
}

func TestMaintainRemovesStaleSessions(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	e.clk.Advance(31 * 24 * time.Hour)
	n, err := e.store.DeleteStaleSessions(ctx, e.clk.Now(), DefaultSessionPolicy.maxIdle())
	if err != nil || n != 1 {
		t.Fatalf("removed %d, err %v", n, err)
	}
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("the session must be gone")
	}
}

func TestNoPlaintextAnywhere(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	e.svc.Login(ctx, addr1, "Olena", goodPW, "", "", true)
	e.store.mu.Lock()
	defer e.store.mu.Unlock()
	for _, u := range e.store.users {
		if strings.Contains(u.PasswordHash, goodPW) || strings.Contains(fmt.Sprintf("%+v", u), goodPW) {
			t.Fatal("the password is stored in clear text")
		}
	}
}

// A stranger who fails on purpose against a name must not shut its owner out.
func TestOwnerIsNotLockedOutByStrangers(t *testing.T) {
	roomy := Limits{LoginPairPerMinute: 1000, LoginAddrPerMinute: 1000, LoginAddrFailures: 1000,
		RegisterBurst: 5, RegisterPerHour: 5, RegisterTotalPerHour: 5, PasswordChangeFailures: 5}
	e := setupWith(t, roomy)
	e.register(t, "Olena")
	home := netip.MustParseAddr("192.0.2.77")
	if _, _, err := e.svc.Login(ctx, home, "olena", goodPW, "", "", true); err != nil {
		t.Fatal(err)
	}

	// The attack: many wrong guesses, and several of them waiting at once.
	for i := range 11 {
		e.svc.Login(ctx, netip.MustParseAddr(fmt.Sprintf("198.18.0.%d", i+1)), "olena", "wrong password!", "", "", true)
	}
	var wg sync.WaitGroup
	for i := range 3 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			c, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			e.svc.Login(c, netip.MustParseAddr(fmt.Sprintf("198.19.0.%d", i+1)), "olena", "wrong password!", "", "", true)
		}()
	}
	time.Sleep(150 * time.Millisecond) // the three are now waiting

	// A stranger with the right password is still held back: only known addresses skip the pause.
	c, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	if _, _, err := e.svc.Login(c, netip.MustParseAddr("198.51.100.99"), "olena", goodPW, "", "", true); err == nil {
		t.Error("an unknown address must not skip the pause")
	}

	start := time.Now()
	if _, _, err := e.svc.Login(ctx, home, "olena", goodPW, "", "", true); err != nil {
		t.Fatalf("the owner, from an address they have used, got %v", err)
	}
	if time.Since(start) > 400*time.Millisecond {
		t.Errorf("the owner waited %v", time.Since(start))
	}
	wg.Wait()
}

// One pupil guessing must not shut a whole class behind the same address out.
func TestClassmatesSurviveAGuessingNeighbour(t *testing.T) {
	l := DefaultLimits
	l.LoginPairPerMinute, l.LoginAddrPerMinute, l.LoginAddrFailures = 1000, 1000, 5
	e := setupWith(t, l)
	e.register(t, "Olena")
	e.register(t, "Taras")
	school := netip.MustParseAddr("192.0.2.50")
	if _, _, err := e.svc.Login(ctx, school, "olena", goodPW, "", "", true); err != nil {
		t.Fatal(err)
	}
	for i := range 6 {
		e.svc.Login(ctx, school, fmt.Sprintf("guess%d", i), "guess-password", "", "", true)
	}
	var rl *RateLimitError
	if _, _, err := e.svc.Login(ctx, school, "taras", goodPW, "", "", true); !errors.As(err, &rl) {
		t.Fatalf("a name never seen from this address stays blocked, got %v", err)
	}
	if _, _, err := e.svc.Login(ctx, school, "olena", goodPW, "", "", true); err != nil {
		t.Fatalf("a pupil who signed in from the school before must get in: %v", err)
	}
}

func TestKnownPairsExpireAndAreBounded(t *testing.T) {
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	clk := func() time.Time { return now }
	k := newKnownPairs(time.Hour, 2, clk)
	k.add("a")
	k.add("b")
	k.add("c") // full: nothing new is remembered
	if !k.has("a") || !k.has("b") || k.has("c") {
		t.Fatal("a full table must keep what it has and refuse the rest")
	}
	now = now.Add(2 * time.Hour)
	if k.has("a") {
		t.Fatal("entries expire")
	}
	k.add("c") // room again after the sweep
	if !k.has("c") {
		t.Fatal("expired entries must make room")
	}
}
