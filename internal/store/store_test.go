package store_test

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/database"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

var ctx = context.Background()

// fixture is a migrated database of its own, used through the role of the
// application, the way the server uses it.
type fixture struct {
	pool    *pgxpool.Pool // the application role
	owner   *pgx.Conn     // the schema owner, for looking at the raw rows
	store   *store.Store
	svc     *auth.Service
	dataDir string // where the files of tasks go
}

var testParams = auth.Params{MemoryKiB: 64, Time: 1, Threads: 1, KeyLen: 32, SaltLen: 16}

// newFixture needs a superuser connection in BLACKTRAIL_TEST_DATABASE_URL. It
// creates a database and a role for each test and removes them afterwards.
func newFixture(t *testing.T) *fixture {
	t.Helper()
	super := os.Getenv("BLACKTRAIL_TEST_DATABASE_URL")
	if super == "" {
		t.Skip("BLACKTRAIL_TEST_DATABASE_URL is not set")
	}
	suffix := randomHex(t, 4)
	dbName, role := "bt_store_"+suffix, "bt_store_app_"+suffix

	admin, err := pgx.Connect(ctx, super)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		"CREATE DATABASE " + dbName,
		"CREATE ROLE " + role + " LOGIN PASSWORD 'app'",
	} {
		if _, err := admin.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+dbName+" WITH (FORCE)")
		_, _ = admin.Exec(ctx, "DROP ROLE IF EXISTS "+role)
		admin.Close(ctx)
	})

	u, err := url.Parse(super)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + dbName
	ownerURL := u.String()
	if err := database.Migrate(ctx, ownerURL, role, slog.New(slog.DiscardHandler)); err != nil {
		t.Fatal(err)
	}
	owner, err := pgx.Connect(ctx, ownerURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { owner.Close(ctx) })

	u.User = url.UserPassword(role, "app")
	pool, err := pgxpool.New(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)

	st := store.New(pool)
	hasher, err := auth.NewHasher(testParams, 4, 256, 10*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	limits := auth.DefaultLimits
	limits.LoginPairPerMinute, limits.LoginAddrPerMinute, limits.LoginAddrFailures = 10000, 10000, 10000
	limits.RegisterBurst, limits.RegisterPerHour, limits.RegisterTotalPerHour = 10000, 10000, 10000
	svc := auth.NewService(auth.Options{Store: st, Hasher: hasher, Policy: auth.DefaultSessionPolicy, Limits: limits})
	return &fixture{pool: pool, owner: owner, store: st, svc: svc, dataDir: t.TempDir()}
}

func randomHex(t *testing.T, n int) string {
	t.Helper()
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b)
}

var (
	addr = netip.MustParseAddr("203.0.113.7")
	pw   = "correct horse battery"
)

func (f *fixture) count(t *testing.T, query string, args ...any) int {
	t.Helper()
	var n int
	if err := f.owner.QueryRow(ctx, query, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func tokenHash(t *testing.T, token string) []byte {
	t.Helper()
	raw, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return sum[:]
}

func TestLifecycle(t *testing.T) {
	f := newFixture(t)
	s, u, err := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if u.Role != "student" || !u.Active || u.ID == 0 {
		t.Fatalf("unexpected user %+v", u)
	}
	id, err := f.svc.Authenticate(ctx, s.Token)
	if err != nil || id.Handle != "Olena" {
		t.Fatalf("id=%+v err=%v", id, err)
	}

	// What the database holds: the hash of the token, an Argon2id hash, and
	// neither the token nor the password anywhere.
	var stored []byte
	if err := f.owner.QueryRow(ctx, "SELECT token_hash FROM sessions").Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if string(stored) != string(tokenHash(t, s.Token)) {
		t.Fatal("the stored value is not the SHA-256 of the token")
	}
	var dump string
	if err := f.owner.QueryRow(ctx, `SELECT string_agg(u::text, ' '), 1 FROM users u UNION ALL SELECT string_agg(s::text, ' '), 2 FROM sessions s`).Scan(&dump, new(int)); err != nil {
		t.Fatal(err)
	}
	raw, _ := base64.RawURLEncoding.DecodeString(s.Token)
	for _, secret := range []string{pw, s.Token, hex.EncodeToString(raw)} {
		if strings.Contains(dump, secret) {
			t.Fatalf("a secret is stored in clear text")
		}
	}
	var hash string
	if err := f.owner.QueryRow(ctx, "SELECT password_hash FROM users").Scan(&hash); err != nil || !strings.HasPrefix(hash, "$argon2id$") {
		t.Fatalf("hash %q err %v", hash, err)
	}

	// A second device, then logout of the first.
	second, _, err := f.svc.Login(ctx, addr, "olena", pw, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Logout(ctx, s.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, s.Token); !errors.Is(err, auth.ErrNoSession) {
		t.Fatal("a revoked session must not come back")
	}
	if _, err := f.svc.Authenticate(ctx, second.Token); err != nil {
		t.Fatal(err)
	}

	// Changing the password ends the other sessions and keeps this one.
	third, _, _ := f.svc.Login(ctx, addr, "olena", pw, "", "", true)
	if err := f.svc.ChangePassword(ctx, u.ID, third.Token, pw, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, second.Token); !errors.Is(err, auth.ErrNoSession) {
		t.Fatal("the other session must end")
	}
	if _, err := f.svc.Authenticate(ctx, third.Token); err != nil {
		t.Fatalf("the session that changed the password must stay: %v", err)
	}
	if _, _, err := f.svc.Login(ctx, addr, "olena", pw, "", "", true); err == nil {
		t.Fatal("the old password must stop working")
	}
	if _, _, err := f.svc.Login(ctx, addr, "olena", "a brand new password", "", "", true); err != nil {
		t.Fatal(err)
	}

	// Revoking everything.
	if err := f.svc.RevokeAll(ctx, u.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions"); n != 0 {
		t.Fatalf("%d sessions left", n)
	}
}

func TestRegisterSameHandleConcurrently(t *testing.T) {
	f := newFixture(t)
	var wg sync.WaitGroup
	var ok, taken atomic.Int32
	for i := range 24 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			h := []string{"Olena", "olena", "OLENA", "oLeNa"}[i%4]
			_, _, err := f.svc.Register(ctx, addr, h, pw, "", true)
			switch {
			case err == nil:
				ok.Add(1)
			case errors.Is(err, auth.ErrHandleTaken):
				taken.Add(1)
			default:
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 1 || taken.Load() != 23 {
		t.Fatalf("ok=%d taken=%d, want exactly one account", ok.Load(), taken.Load())
	}
	if n := f.count(t, "SELECT count(*) FROM users"); n != 1 {
		t.Fatalf("%d users", n)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions"); n != 1 {
		t.Fatalf("%d sessions: the losers must leave nothing behind", n)
	}
}

func TestSessionLookup(t *testing.T) {
	f := newFixture(t)
	_, u, err := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	mk := func(label string, expires time.Time) []byte {
		h := sha256.Sum256([]byte(label))
		if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES ($1, $2, $3, $3, $4)`,
			h[:], u.ID, now, expires); err != nil {
			t.Fatal(err)
		}
		return h[:]
	}
	live := mk("live", now.Add(time.Hour))
	expired := mk("expired", now.Add(-time.Second))

	info, err := f.store.SessionByHash(ctx, live, now)
	if err != nil || info.Handle != "Olena" || info.Lang != "" {
		t.Fatalf("info=%+v err=%v", info, err)
	}
	if _, err := f.store.SessionByHash(ctx, expired, now); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("an expired session: %v", err)
	}
	if _, err := f.store.SessionByHash(ctx, make([]byte, 32), now); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("an unknown session: %v", err)
	}

	// Profile settings travel with the session.
	if _, err := f.owner.Exec(ctx, "UPDATE users SET lang = 'en', theme = 'dark'"); err != nil {
		t.Fatal(err)
	}
	if info, _ := f.store.SessionByHash(ctx, live, now); info.Lang != "en" || info.Theme != "dark" {
		t.Fatalf("lang=%q theme=%q", info.Lang, info.Theme)
	}

	// A change of role is seen on the next request: the role is not kept in the session.
	if _, err := f.owner.Exec(ctx, "UPDATE users SET role = 'author'"); err != nil {
		t.Fatal(err)
	}
	if info, _ := f.store.SessionByHash(ctx, live, now); info.Role != "author" {
		t.Fatalf("role %q", info.Role)
	}

	// A switched-off account loses its sessions at once, with no clean-up needed.
	if _, err := f.owner.Exec(ctx, "UPDATE users SET active = false"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.SessionByHash(ctx, live, now); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("a switched-off account: %v", err)
	}
}

func TestTouchSession(t *testing.T) {
	f := newFixture(t)
	s, _, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	h := tokenHash(t, s.Token)
	var created time.Time
	if err := f.owner.QueryRow(ctx, "SELECT last_seen_at FROM sessions").Scan(&created); err != nil {
		t.Fatal(err)
	}
	if err := f.store.TouchSession(ctx, h, created.Add(5*time.Minute), 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	var seen time.Time
	f.owner.QueryRow(ctx, "SELECT last_seen_at FROM sessions").Scan(&seen)
	if !seen.Equal(created) {
		t.Fatal("a session seen five minutes ago must not be written again")
	}
	later := created.Add(15 * time.Minute)
	if err := f.store.TouchSession(ctx, h, later, 10*time.Minute); err != nil {
		t.Fatal(err)
	}
	f.owner.QueryRow(ctx, "SELECT last_seen_at FROM sessions").Scan(&seen)
	if !seen.Equal(later) {
		t.Fatalf("last_seen_at %v, want %v", seen, later)
	}
}

func TestSessionsPerUserAreCapped(t *testing.T) {
	f := newFixture(t)
	_, u, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	var tokens []string
	for range auth.MaxSessions + 4 {
		s, _, err := f.svc.Login(ctx, addr, "Olena", pw, "", "", true)
		if err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, s.Token)
		time.Sleep(2 * time.Millisecond) // created_at decides which sessions are the oldest
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID); n != auth.MaxSessions {
		t.Fatalf("%d sessions, want %d", n, auth.MaxSessions)
	}
	if _, err := f.svc.Authenticate(ctx, tokens[len(tokens)-1]); err != nil {
		t.Fatalf("the newest session must stay: %v", err)
	}
	if _, err := f.svc.Authenticate(ctx, tokens[0]); !errors.Is(err, auth.ErrNoSession) {
		t.Fatal("the oldest session must go")
	}
}

// A login that checked the old password while the password was being changed
// must not leave a working session behind.
func TestLoginRacesPasswordChange(t *testing.T) {
	f := newFixture(t)
	for round := range 15 {
		handle := fmt.Sprintf("user%d", round)
		first, u, err := f.svc.Register(ctx, addr, handle, pw, "", true)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		var changeErr error
		var loginSession auth.Session
		var loginErr error
		wg.Add(2)
		go func() {
			defer wg.Done()
			changeErr = f.svc.ChangePassword(ctx, u.ID, first.Token, pw, "a brand new password")
		}()
		go func() {
			defer wg.Done()
			loginSession, _, loginErr = f.svc.Login(ctx, addr, handle, pw, "", "", true)
		}()
		wg.Wait()
		if changeErr != nil {
			t.Fatalf("round %d: %v", round, changeErr)
		}
		// Whatever the order was, only the session that made the change is left.
		if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID); n != 1 {
			t.Fatalf("round %d: %d sessions after the change, want 1 (login error: %v)", round, n, loginErr)
		}
		if loginErr == nil {
			if _, err := f.svc.Authenticate(ctx, loginSession.Token); !errors.Is(err, auth.ErrNoSession) {
				t.Fatalf("round %d: a session started with the old password survived the change", round)
			}
		}
		if _, err := f.svc.Authenticate(ctx, first.Token); err != nil {
			t.Fatalf("round %d: the session that changed the password is gone: %v", round, err)
		}
	}
}

// Switching an account off removes its sessions in one transaction; a login
// that raced with it must not get a session.
func TestLoginRacesSwitchOff(t *testing.T) {
	f := newFixture(t)
	for round := range 15 {
		handle := fmt.Sprintf("user%d", round)
		_, u, err := f.svc.Register(ctx, addr, handle, pw, "", true)
		if err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			tx, err := f.pool.Begin(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			defer tx.Rollback(ctx)
			if _, err := tx.Exec(ctx, "UPDATE users SET active = false WHERE id = $1", u.ID); err != nil {
				t.Error(err)
				return
			}
			if _, err := tx.Exec(ctx, "DELETE FROM sessions WHERE user_id = $1", u.ID); err != nil {
				t.Error(err)
				return
			}
			if err := tx.Commit(ctx); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			f.svc.Login(ctx, addr, handle, pw, "", "", true)
		}()
		wg.Wait()
		if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", u.ID); n != 0 {
			t.Fatalf("round %d: %d sessions of a switched-off account", round, n)
		}
	}
}

func TestStartSessionForDeletedUser(t *testing.T) {
	f := newFixture(t)
	_, u, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	acc, err := f.store.AccountByID(ctx, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, "DELETE FROM users WHERE id = $1", u.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions"); n != 0 {
		t.Fatalf("%d sessions left after the account was deleted", n)
	}
	started, err := f.store.StartSession(ctx, u.ID, acc.PasswordHash, auth.NewSession{
		TokenHash: make([]byte, 32), Now: time.Now(), ExpiresAt: time.Now().Add(time.Hour)})
	if err != nil || started {
		t.Fatalf("started=%v err=%v: a deleted account must not get a session", started, err)
	}
}

func TestRotateHashIsCompareAndSwap(t *testing.T) {
	f := newFixture(t)
	_, u, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	acc, _ := f.store.AccountByID(ctx, u.ID)
	if err := f.store.RotateHash(ctx, u.ID, "$argon2id$stale", "$argon2id$other", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, _ := f.store.AccountByID(ctx, u.ID)
	if after.PasswordHash != acc.PasswordHash {
		t.Fatal("a stale re-hash overwrote a newer password")
	}
	if err := f.store.RotateHash(ctx, u.ID, acc.PasswordHash, "$argon2id$fresh", time.Now()); err != nil {
		t.Fatal(err)
	}
	after, _ = f.store.AccountByID(ctx, u.ID)
	if after.PasswordHash != "$argon2id$fresh" {
		t.Fatal("the re-hash was not stored")
	}
}

func TestMustChangeIsClearedByANewPassword(t *testing.T) {
	f := newFixture(t)
	s, u, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	if _, err := f.owner.Exec(ctx, "UPDATE users SET must_change_password = true"); err != nil {
		t.Fatal(err)
	}
	if id, _ := f.svc.Authenticate(ctx, s.Token); !id.MustChange {
		t.Fatal("the demand to change the password must reach the identity")
	}
	if err := f.svc.ChangePassword(ctx, u.ID, s.Token, pw, "a brand new password"); err != nil {
		t.Fatal(err)
	}
	if id, _ := f.svc.Authenticate(ctx, s.Token); id.MustChange {
		t.Fatal("a new password must clear the demand")
	}
}

func TestDeleteStaleSessions(t *testing.T) {
	f := newFixture(t)
	_, u, _ := f.svc.Register(ctx, addr, "Olena", pw, "", true)
	now := time.Now()
	add := func(label string, seen, expires time.Time) {
		h := sha256.Sum256([]byte(label))
		if _, err := f.owner.Exec(ctx, `INSERT INTO sessions (token_hash, user_id, created_at, last_seen_at, expires_at) VALUES ($1, $2, $3, $3, $4)`,
			h[:], u.ID, seen, expires); err != nil {
			t.Fatal(err)
		}
	}
	add("fresh", now, now.Add(time.Hour))
	add("expired", now, now.Add(-time.Minute))
	add("idle", now.Add(-8*24*time.Hour), now.Add(time.Hour))
	n, err := f.store.DeleteStaleSessions(ctx, now, 7*24*time.Hour)
	if err != nil || n != 2 {
		t.Fatalf("removed %d, err %v, want the expired and the idle one", n, err)
	}
	if got := f.count(t, "SELECT count(*) FROM sessions"); got != 2 { // the registration session and "fresh"
		t.Fatalf("%d sessions left, want 2", got)
	}
	if n, _ := f.store.DeleteStaleSessions(ctx, now, 7*24*time.Hour); n != 0 {
		t.Fatalf("a second clean-up removed %d", n)
	}
}

// The application role holds exactly the rights the code needs.
func TestApplicationRole(t *testing.T) {
	f := newFixture(t)
	_, _, _ = f.svc.Register(ctx, addr, "Olena", pw, "", true)
	for _, q := range []string{
		"UPDATE audit_log SET action = 'x'", "DELETE FROM audit_log", "DROP TABLE sessions",
		"TRUNCATE sessions", "DELETE FROM goose_db_version", "CREATE TABLE evil (id int)",
		"ALTER TABLE users DISABLE TRIGGER users_keep_last_admin",
	} {
		if _, err := f.pool.Exec(ctx, q); err == nil {
			t.Errorf("the application role must not be able to: %s", q)
		}
	}
	for _, q := range []string{
		"SELECT count(*) FROM users", "UPDATE users SET about = 'hi'", "DELETE FROM sessions",
	} {
		if _, err := f.pool.Exec(ctx, q); err != nil {
			t.Errorf("the application role must be able to: %s: %v", q, err)
		}
	}
}

func TestProfileRoundTrip(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.svc.Register(ctx, addr, "Olena", pw, "", true); err != nil {
		t.Fatal(err)
	}
	acc, _ := f.store.AccountByHandle(ctx, "Olena")
	got, err := f.svc.Profile(ctx, acc.ID)
	if err != nil || got != (auth.Profile{}) {
		t.Fatalf("a new account has an empty profile: %+v %v", got, err)
	}
	want := auth.Profile{Lang: "en", Theme: "dark", About: "line one\nline two — я"}
	if err := f.svc.SaveProfile(ctx, acc.ID, want); err != nil {
		t.Fatal(err)
	}
	if got, _ = f.svc.Profile(ctx, acc.ID); got != want {
		t.Fatalf("got %+v, want %+v", got, want)
	}
	// Empty choices are stored as NULL, so that the cookie or the system decides again.
	if err := f.svc.SaveProfile(ctx, acc.ID, auth.Profile{About: "x"}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE lang IS NULL AND theme IS NULL AND about = 'x'"); n != 1 {
		t.Fatal("empty language and theme must be NULL")
	}
	// The database refuses what the service would have refused.
	if err := f.store.UpdateProfile(ctx, acc.ID, auth.Profile{About: strings.Repeat("я", 301)}, time.Now()); err == nil {
		t.Fatal("the CHECK on about must hold")
	}
	if err := f.store.UpdateProfile(ctx, acc.ID, auth.Profile{Lang: "de"}, time.Now()); err == nil {
		t.Fatal("the CHECK on lang must hold")
	}
	if err := f.store.UpdateProfile(ctx, 999999, auth.Profile{}, time.Now()); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}

func TestCreateStaffAndReset(t *testing.T) {
	f := newFixture(t)
	temp, err := f.svc.CreateStaff(ctx, "Boss", "admin", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE lower(handle) = 'boss' AND role = 'admin' AND must_change_password AND active"); n != 1 {
		t.Fatal("the administrator must exist and be told to change the password")
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE actor_handle = 'cli' AND action = 'user.create' AND target_type = 'user' AND details->>'role' = 'admin'"); n != 1 {
		t.Fatal("creating an administrator must be recorded")
	}
	if _, err := f.svc.CreateStaff(ctx, "BOSS", "admin", "cli"); !errors.Is(err, auth.ErrHandleTaken) {
		t.Fatalf("the same handle in other letters: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log"); n != 1 {
		t.Fatal("a failed creation must leave no audit entry")
	}

	sess, _, err := f.svc.Login(ctx, addr, "boss", temp, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	id, err := f.svc.Authenticate(ctx, sess.Token)
	if err != nil || !id.MustChange || id.Role != "admin" {
		t.Fatalf("%+v %v", id, err)
	}
	if err := f.svc.ChangePassword(ctx, id.ID, sess.Token, temp, "my own long passphrase"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE handle = 'Boss' AND NOT must_change_password"); n != 1 {
		t.Fatal("changing the password must clear the demand")
	}

	// A reset ends every session, demands a change and is recorded.
	next, err := f.svc.ResetPassword(ctx, "boss", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Authenticate(ctx, sess.Token); !errors.Is(err, auth.ErrNoSession) {
		t.Fatal("the session must be gone after a reset")
	}
	if _, _, err := f.svc.Login(ctx, addr, "boss", "my own long passphrase", "", "", true); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("the old password must stop working: %v", err)
	}
	if _, _, err := f.svc.Login(ctx, addr, "boss", next, "", "", true); err != nil {
		t.Fatalf("the new temporary password must work: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.password_reset' AND actor_handle = 'cli'"); n != 1 {
		t.Fatal("a reset must be recorded")
	}
	if _, err := f.svc.ResetPassword(ctx, "nobody", "cli"); !errors.Is(err, auth.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
	// Nothing readable is left in the audit log.
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE details::text LIKE '%' || $1 || '%'", temp); n != 0 {
		t.Fatal("a password reached the audit log")
	}
}

// Two resets at once must not leave an account with a password nobody was told.
func TestResetKeepsAnAccountUsable(t *testing.T) {
	f := newFixture(t)
	if _, _, err := f.svc.Register(ctx, addr, "Olena", pw, "", true); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	results := make(chan string, 4)
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if p, err := f.svc.ResetPassword(ctx, "olena", "cli"); err == nil {
				results <- p
			}
		}()
	}
	wg.Wait()
	close(results)
	ok := 0
	for p := range results {
		if _, _, err := f.svc.Login(ctx, addr, "olena", p, "", "", true); err == nil {
			ok++
		}
	}
	if ok != 1 {
		t.Fatalf("exactly the password of the last reset must work, %d did", ok)
	}
}
