package auth

import (
	"context"
	"errors"
	"time"
)

// Errors of the store.
var (
	ErrNotFound    = errors.New("not found")
	ErrHandleTaken = errors.New("handle is taken")
)

// User is an account as the rest of the program sees it. It never holds a password.
type User struct {
	ID         int64
	Handle     string
	Role       string
	Active     bool
	MustChange bool
	CreatedAt  time.Time
}

// Account is a User with the stored password hash. Only the auth package sees it.
type Account struct {
	User
	PasswordHash string
}

// NewSession is a session to be stored: only the hash of the token.
type NewSession struct {
	TokenHash []byte
	Now       time.Time
	ExpiresAt time.Time
}

// SessionInfo is what is known about a session and its user.
type SessionInfo struct {
	User
	Lang, Theme string
	LastSeenAt  time.Time
	ExpiresAt   time.Time
}

// Profile is what a person can set about themselves.
type Profile struct {
	Lang  string // "en", "uk" or "" for the browser's choice
	Theme string // "light", "dark" or "" for the system's choice
	About string // up to 300 characters, shown on the public profile
}

// Store is what the service needs from the database. Every method that changes
// more than one row does it in one transaction.
type Store interface {
	// CreateUser adds an account and its first session. It returns ErrHandleTaken
	// when the handle exists, whatever the letter case.
	CreateUser(ctx context.Context, handle, passwordHash string, s NewSession) (User, error)
	// AccountByHandle finds an account by handle without regard to case.
	AccountByHandle(ctx context.Context, handle string) (Account, error)
	// AccountByID finds an account by number.
	AccountByID(ctx context.Context, id int64) (Account, error)
	// StartSession adds a session, but only if the account still has the given
	// password hash and is active. It reports whether it did. The oldest
	// sessions beyond MaxSessions are removed.
	StartSession(ctx context.Context, userID int64, passwordHash string, s NewSession) (bool, error)
	// SessionByHash returns the session and its user, or ErrNotFound when there is
	// none, it has expired, or the account is switched off.
	SessionByHash(ctx context.Context, tokenHash []byte, now time.Time) (SessionInfo, error)
	// TouchSession moves last_seen_at to now if it is older than gap.
	TouchSession(ctx context.Context, tokenHash []byte, now time.Time, gap time.Duration) error
	// EndSession removes one session.
	EndSession(ctx context.Context, tokenHash []byte) error
	// EndUserSessions removes all sessions of an account.
	EndUserSessions(ctx context.Context, userID int64) error
	// ChangePassword replaces the hash if it is still oldHash and removes every
	// session of the account except keep, in one transaction. It reports whether
	// the hash was replaced.
	ChangePassword(ctx context.Context, userID int64, oldHash, newHash string, keep []byte, now time.Time) (bool, error)
	// RotateHash replaces oldHash by newHash if nothing changed in the meantime.
	RotateHash(ctx context.Context, userID int64, oldHash, newHash string, now time.Time) error
	// ProfileByID reads the profile settings.
	ProfileByID(ctx context.Context, id int64) (Profile, error)
	// UpdateProfile saves them.
	UpdateProfile(ctx context.Context, id int64, p Profile, now time.Time) error
	// CreateStaff adds an account with a temporary password, to be changed at
	// the first sign-in, and records who did it. ErrHandleTaken when it exists.
	CreateStaff(ctx context.Context, handle, passwordHash, role, actor string) (User, error)
	// SetTemporaryPassword replaces the password, demands a change at the next
	// sign-in, removes every session and records who did it. ErrNotFound when
	// there is no such account.
	SetTemporaryPassword(ctx context.Context, userID int64, passwordHash, actor string, now time.Time) error
	// DeleteStaleSessions removes sessions that have expired or have been idle longer than maxIdle.
	DeleteStaleSessions(ctx context.Context, now time.Time, maxIdle time.Duration) (int64, error)
}
