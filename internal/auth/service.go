package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/ratelimit"
)

// What a caller has to tell apart.
var (
	// ErrInvalidCredentials is the one answer to a failed login, whether the name
	// is unknown, the password is wrong or the account is switched off.
	ErrInvalidCredentials = errors.New("invalid credentials")
	// ErrNoSession means the cookie holds no valid session: missing, unknown,
	// expired, ended, or its account is switched off.
	ErrNoSession = errors.New("no valid session")
	// ErrConflict means the account changed while the request was running.
	ErrConflict = errors.New("the account changed, try again")
	// ErrRegistrationClosed and ErrRegistrationCode say why nobody, or not this
	// visitor, may make an account.
	ErrRegistrationClosed = errors.New("registration is closed")
	ErrRegistrationCode   = errors.New("wrong registration code")
)

// RateLimitError is returned when a limit is reached.
type RateLimitError struct{ RetryAfter time.Duration }

func (e *RateLimitError) Error() string {
	return fmt.Sprintf("too many attempts, retry in %s", e.RetryAfter)
}

// Limits holds the thresholds. Zero values are not valid; start from DefaultLimits.
type Limits struct {
	LoginPairPerMinute     int // one address and one name
	LoginAddrPerMinute     int // one address, any names
	LoginAddrFailures      int // failed logins from one address in ten minutes
	RegisterBurst          int // registrations from one address at once
	RegisterPerHour        int // and then per hour
	RegisterTotalPerHour   int // from everybody together: a fuse that only logs and refuses
	PasswordChangeFailures int // wrong current passwords per account in fifteen minutes
}

// DefaultLimits are documented in docs/auth.md.
var DefaultLimits = Limits{
	LoginPairPerMinute: 10, LoginAddrPerMinute: 120, LoginAddrFailures: 60,
	RegisterBurst: 100, RegisterPerHour: 120, RegisterTotalPerHour: 600,
	PasswordChangeFailures: 5,
}

const (
	maxTrackedKeys = 100_000
	nameFailFree   = 10 // failures on one name before the pause starts
	nameMaxPause   = 10 * time.Second
	knownFor       = 30 * 24 * time.Hour // how long a successful sign-in vouches for its address
)

// Options are the dependencies of the Service.
type Options struct {
	Store  Store
	Hasher *Hasher
	Policy SessionPolicy
	Limits Limits
	Log    *slog.Logger
	Now    func() time.Time // for tests; time.Now by default
	// DeviceKey signs the tokens of browsers that have signed in before. Empty:
	// a key of this process, so a restart forgets them.
	DeviceKey []byte
	// RegistrationClosed stops the sign-up page; accounts are then made by an
	// administrator. RegistrationCode, when set, is asked from everybody who
	// signs up.
	RegistrationClosed bool
	RegistrationCode   string
}

// Session is a session that has just been made.
type Session struct {
	Token     string
	ExpiresAt time.Time
	// Persistent is true when the browser should keep the cookie after it is closed.
	Persistent bool
	// Device is for the browser to keep and send with the next sign-in; see
	// device.go.
	Device string
}

// Identity is the signed-in user as the pages see it.
type Identity struct {
	User
	Lang, Theme string
	SessionHash []byte
}

// Service holds the rules of accounts and sessions. It knows nothing of HTTP.
type Service struct {
	store  Store
	hasher *Hasher
	policy SessionPolicy
	log    *slog.Logger
	now    func() time.Time

	loginPair, loginAddr, loginFails *ratelimit.Limiter
	loginDevice                      *ratelimit.Limiter
	deviceKey                        []byte
	regClosed                        bool
	regCode                          string
	registerAddr, registerAll        *ratelimit.Limiter
	passwordFails                    *ratelimit.Limiter
	nameBackoff                      *ratelimit.Backoff
	known                            *knownPairs
}

// NewService returns a Service.
func NewService(o Options) *Service {
	now := o.Now
	if now == nil {
		now = time.Now
	}
	log := o.Log
	if log == nil {
		log = slog.New(slog.DiscardHandler)
	}
	l := o.Limits
	key := o.DeviceKey
	if len(key) == 0 {
		key = make([]byte, 32)
		if _, err := rand.Read(key); err != nil {
			panic("no random bytes: " + err.Error())
		}
	}
	return &Service{
		regClosed:   o.RegistrationClosed,
		regCode:     o.RegistrationCode,
		deviceKey:   key,
		loginDevice: ratelimit.New(l.LoginPairPerMinute, l.LoginPairPerMinute, time.Minute, maxTrackedKeys, now),
		store:       o.Store, hasher: o.Hasher, policy: o.Policy, log: log, now: now,
		loginPair:     ratelimit.New(l.LoginPairPerMinute, l.LoginPairPerMinute, time.Minute, maxTrackedKeys, now),
		loginAddr:     ratelimit.New(l.LoginAddrPerMinute, l.LoginAddrPerMinute, time.Minute, maxTrackedKeys, now),
		loginFails:    ratelimit.New(l.LoginAddrFailures, l.LoginAddrFailures, 10*time.Minute, maxTrackedKeys, now),
		registerAddr:  ratelimit.New(l.RegisterBurst, l.RegisterPerHour, time.Hour, maxTrackedKeys, now),
		registerAll:   ratelimit.New(l.RegisterTotalPerHour, l.RegisterTotalPerHour, time.Hour, 1, now),
		passwordFails: ratelimit.New(l.PasswordChangeFailures, l.PasswordChangeFailures, 15*time.Minute, maxTrackedKeys, now),
		nameBackoff:   ratelimit.NewBackoff(nameFailFree, 500*time.Millisecond, nameMaxPause, 15*time.Minute, 3, maxTrackedKeys, now),
		known:         newKnownPairs(knownFor, maxTrackedKeys, now),
	}
}

// Registration tells the sign-up page what to show.
func (s *Service) Registration() (closed, needCode bool) {
	return s.regClosed, s.regCode != ""
}

// sameCode compares a typed code with the one of the group: without regard to
// case or outer spaces, and in constant time.
func sameCode(typed, want string) bool {
	a := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(typed))))
	b := sha256.Sum256([]byte(strings.ToLower(strings.TrimSpace(want))))
	return subtle.ConstantTimeCompare(a[:], b[:]) == 1
}

// Register makes an account and signs it in. The caller checks the fields first
// to show every problem at once; the checks are repeated here because this is
// where the rules live.
func (s *Service) Register(ctx context.Context, addr netip.Addr, handle, password, code string, remember bool) (Session, User, error) {
	if s.regClosed {
		return Session{}, User{}, ErrRegistrationClosed
	}
	ak := addrKey(addr)
	if ok, retry := s.registerAddr.Allow(ak); !ok {
		return Session{}, User{}, s.limited("register", ak, retry)
	}
	if s.regCode != "" && !sameCode(code, s.regCode) {
		return Session{}, User{}, ErrRegistrationCode
	}
	if ok, retry := s.registerAll.Allow("all"); !ok {
		s.log.Warn("registration fuse blown: too many registrations in an hour")
		return Session{}, User{}, &RateLimitError{RetryAfter: retry}
	}
	if !ValidHandle(handle) {
		return Session{}, User{}, ErrHandleInvalid
	}
	if reserved(handle) {
		return Session{}, User{}, ErrHandleTaken
	}
	if err := CheckPassword(handle, password); err != nil {
		return Session{}, User{}, err
	}
	hash, err := s.hasher.Hash(ctx, password)
	if err != nil {
		if errors.Is(err, ErrBusy) {
			s.registerAddr.Refund(ak)
			s.registerAll.Refund("all")
		}
		return Session{}, User{}, err
	}
	token, ns, err := s.newSession("student", remember)
	if err != nil {
		return Session{}, User{}, err
	}
	u, err := s.store.CreateUser(ctx, handle, hash, ns)
	if err != nil {
		return Session{}, User{}, err
	}
	return Session{Token: token, ExpiresAt: ns.ExpiresAt, Persistent: remembered("student", remember),
		Device: s.deviceToken(handle)}, u, nil
}

// Login checks a password and starts a session. previous is the token the
// browser sent, if any: it is ended, so a session id never survives a login.
// device is the token of an earlier successful sign-in from this browser.
func (s *Service) Login(ctx context.Context, addr netip.Addr, handle, password, previous, device string, remember bool) (Session, User, error) {
	ak := addrKey(addr)
	// Anything that cannot be a login is refused before it costs a query or a hash.
	// The name is known only for text that looks like one.
	validName := ValidHandle(handle)
	name := strings.ToLower(handle)
	pair := ak + "|" + name
	known := validName && s.known.has(pair)
	dev, trusted := "", false
	if validName {
		dev, trusted = s.trustedDevice(device, name)
	}

	// A browser that has signed in to this account before has limits of its own
	// and shares none with its address. Otherwise: an address that failed a lot
	// is blocked, except for a person who has signed in from it as this very
	// name: one classmate guessing must not shut the rest of the class out.
	if !trusted {
		if blocked, retry := s.loginFails.Blocked(ak); blocked && !known {
			return Session{}, User{}, s.limited("login", ak, retry)
		}
		if ok, retry := s.loginAddr.Allow(ak); !ok {
			return Session{}, User{}, s.limited("login", ak, retry)
		}
	}
	if !validName || password == "" || utf8.RuneCountInString(password) > MaxPasswordLen {
		s.loginFails.Spend(ak)
		return Session{}, User{}, ErrInvalidCredentials
	}
	attempts, attempt := s.loginPair, pair
	if trusted {
		attempts, attempt = s.loginDevice, dev
	}
	if ok, retry := attempts.Allow(attempt); !ok {
		return Session{}, User{}, s.limited("login", ak, retry)
	}
	// A server too busy to check the password costs no attempt.
	busy := func(err error) (Session, User, error) {
		if errors.Is(err, ErrBusy) {
			attempts.Refund(attempt)
			if !trusted {
				s.loginAddr.Refund(ak)
			}
		}
		return Session{}, User{}, err
	}
	// The pause on a name slows guessing from anywhere. A known address skips
	// it, so that a stranger cannot make the owner wait by failing on purpose.
	entered := false
	if !known && !trusted {
		pause, done, ok := s.nameBackoff.Enter(name)
		if !ok {
			return Session{}, User{}, s.limited("login", ak, 5*time.Second)
		}
		defer done()
		entered = true
		if err := sleep(ctx, pause); err != nil {
			return Session{}, User{}, err
		}
	}

	fail := func() (Session, User, error) {
		if entered {
			s.nameBackoff.Fail(name)
		}
		if !trusted {
			s.loginFails.Spend(ak)
		}
		return Session{}, User{}, ErrInvalidCredentials
	}
	acc, err := s.store.AccountByHandle(ctx, handle)
	if errors.Is(err, ErrNotFound) {
		if err := s.hasher.Burn(ctx, password); err != nil {
			return busy(err)
		}
		return fail()
	}
	if err != nil {
		return Session{}, User{}, err
	}
	match, upgrade, err := s.hasher.Verify(ctx, password, acc.PasswordHash)
	if err != nil {
		return busy(err)
	}
	if !match || !acc.Active {
		return fail()
	}

	token, ns, err := s.newSession(acc.Role, remember)
	if err != nil {
		return Session{}, User{}, err
	}
	started, err := s.store.StartSession(ctx, acc.ID, acc.PasswordHash, ns)
	if err != nil {
		return Session{}, User{}, err
	}
	if !started { // the password was changed or the account switched off meanwhile
		return Session{}, User{}, ErrInvalidCredentials
	}
	s.nameBackoff.Reset(name)
	s.known.add(pair)
	if upgrade {
		s.upgradeHash(ctx, acc, password)
	}
	if h, ok := hashToken(previous); ok {
		if err := s.store.EndSession(ctx, h); err != nil {
			s.log.Warn("ending the previous session", "error", err)
		}
	}
	return Session{Token: token, ExpiresAt: ns.ExpiresAt, Persistent: remembered(acc.Role, remember),
		Device: s.deviceToken(name)}, acc.User, nil
}

// upgradeHash stores the password again with the current settings. A failure
// changes nothing for the user, so it is only logged.
func (s *Service) upgradeHash(ctx context.Context, acc Account, password string) {
	fresh, err := s.hasher.Hash(ctx, password)
	if err == nil {
		err = s.store.RotateHash(ctx, acc.ID, acc.PasswordHash, fresh, s.now())
	}
	if err != nil {
		s.log.Warn("upgrading a password hash", "user", acc.ID, "error", err)
	}
}

// Authenticate finds the user of a session token. It returns ErrNoSession for
// anything that is not a live session, and another error when the database fails.
func (s *Service) Authenticate(ctx context.Context, token string) (Identity, error) {
	hash, ok := hashToken(token)
	if !ok {
		return Identity{}, ErrNoSession
	}
	now := s.now()
	info, err := s.store.SessionByHash(ctx, hash, now)
	if errors.Is(err, ErrNotFound) {
		return Identity{}, ErrNoSession
	}
	if err != nil {
		return Identity{}, err
	}
	life := s.policy.For(info.Role)
	if !info.ExpiresAt.After(now) || now.Sub(info.LastSeenAt) > life.Idle {
		if err := s.store.EndSession(ctx, hash); err != nil {
			s.log.Warn("ending an expired session", "error", err)
		}
		return Identity{}, ErrNoSession
	}
	if now.Sub(info.LastSeenAt) > s.policy.TouchGap {
		if err := s.store.TouchSession(ctx, hash, now, s.policy.TouchGap); err != nil {
			s.log.Warn("touching a session", "error", err)
		}
	}
	return Identity{User: info.User, Lang: info.Lang, Theme: info.Theme, SessionHash: hash}, nil
}

// Logout ends the session of a token. An unknown token is not an error.
func (s *Service) Logout(ctx context.Context, token string) error {
	hash, ok := hashToken(token)
	if !ok {
		return nil
	}
	return s.store.EndSession(ctx, hash)
}

// ChangePassword replaces the password of a user who proves they know the
// current one. Every other session of the account ends; the one that asked, if
// any, stays.
func (s *Service) ChangePassword(ctx context.Context, userID int64, token, current, next string) error {
	key := strconv.FormatInt(userID, 10)
	if blocked, retry := s.passwordFails.Blocked(key); blocked {
		return &RateLimitError{RetryAfter: retry}
	}
	acc, err := s.store.AccountByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(current) > MaxPasswordLen {
		s.passwordFails.Spend(key)
		return ErrInvalidCredentials
	}
	match, _, err := s.hasher.Verify(ctx, current, acc.PasswordHash)
	if err != nil {
		return err
	}
	if !match || !acc.Active {
		s.passwordFails.Spend(key)
		return ErrInvalidCredentials
	}
	if err := CheckPassword(acc.Handle, next); err != nil {
		return err
	}
	if NormalizePassword(current) == NormalizePassword(next) {
		return ErrPasswordSame
	}
	fresh, err := s.hasher.Hash(ctx, next)
	if err != nil {
		return err
	}
	keep, _ := hashToken(token)
	changed, err := s.store.ChangePassword(ctx, userID, acc.PasswordHash, fresh, keep, s.now())
	if err != nil {
		return err
	}
	if !changed {
		return ErrConflict
	}
	return nil
}

// Verify checks the password of an account for a serious step such as deleting
// it. Wrong guesses are counted against the account like in ChangePassword.
func (s *Service) Verify(ctx context.Context, userID int64, password string) error {
	key := strconv.FormatInt(userID, 10)
	if blocked, retry := s.passwordFails.Blocked(key); blocked {
		return &RateLimitError{RetryAfter: retry}
	}
	acc, err := s.store.AccountByID(ctx, userID)
	if errors.Is(err, ErrNotFound) {
		return ErrInvalidCredentials
	}
	if err != nil {
		return err
	}
	if utf8.RuneCountInString(password) > MaxPasswordLen {
		s.passwordFails.Spend(key)
		return ErrInvalidCredentials
	}
	match, _, err := s.hasher.Verify(ctx, password, acc.PasswordHash)
	if err != nil {
		return err
	}
	if !match || !acc.Active {
		s.passwordFails.Spend(key)
		return ErrInvalidCredentials
	}
	return nil
}

// RevokeAll ends every session of an account. Switching an account off and
// changing its role call it.
func (s *Service) RevokeAll(ctx context.Context, userID int64) error {
	return s.store.EndUserSessions(ctx, userID)
}

// Maintain removes old sessions and forgotten counters until ctx ends.
func (s *Service) Maintain(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			for _, l := range []*ratelimit.Limiter{s.loginPair, s.loginAddr, s.loginFails, s.registerAddr, s.passwordFails} {
				l.Sweep()
			}
			s.nameBackoff.Sweep()
			s.known.sweep()
			n, err := s.store.DeleteStaleSessions(ctx, s.now(), s.policy.maxIdle())
			if err != nil {
				s.log.Warn("removing old sessions", "error", err)
			} else if n > 0 {
				s.log.Info("old sessions removed", "count", n)
			}
		}
	}
}

func (s *Service) newSession(role string, remember bool) (token string, ns NewSession, err error) {
	token, hash, err := newToken()
	if err != nil {
		return "", NewSession{}, fmt.Errorf("session token: %w", err)
	}
	now := s.now()
	life := s.policy.For(role).Absolute
	if once := s.policy.Once; role == "student" && !remember && once > 0 && once < life {
		life = once
	}
	return token, NewSession{TokenHash: hash, Now: now, ExpiresAt: now.Add(life)}, nil
}

func (s *Service) limited(what, addr string, retry time.Duration) error {
	s.log.Warn("rate limit", "what", what, "addr", addr, "retry_after", retry)
	return &RateLimitError{RetryAfter: retry}
}

// addrKey names the sender: an IPv4 address, or the /64 network of an IPv6
// address, because one subscriber usually owns the whole of it.
func addrKey(a netip.Addr) string {
	a = a.Unmap()
	if a.Is6() {
		p, err := a.Prefix(64)
		if err == nil {
			return p.String()
		}
	}
	return a.String()
}

func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
