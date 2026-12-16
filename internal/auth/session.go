package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"time"
)

// tokenBytes is the strength of a session token: 256 bits from the system
// random generator, far beyond anything that can be guessed.
const tokenBytes = 32

// tokenLen is the length of a token in its text form (unpadded base64url).
const tokenLen = 43

// newToken returns a new token and the SHA-256 of its bytes. Only the hash is
// stored, so a copy of the database cannot be used to enter as somebody.
func newToken() (token string, hash []byte, err error) {
	raw := make([]byte, tokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return "", nil, err
	}
	sum := sha256.Sum256(raw)
	return base64.RawURLEncoding.EncodeToString(raw), sum[:], nil
}

// hashToken returns the SHA-256 of a token, or false when the text cannot be a
// token. Malformed values are refused here, before they reach the database.
func hashToken(token string) ([]byte, bool) {
	if len(token) != tokenLen {
		return nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(token)
	if err != nil || len(raw) != tokenBytes {
		return nil, false
	}
	sum := sha256.Sum256(raw)
	return sum[:], true
}

// Lifetime says how long a session lives.
type Lifetime struct {
	Idle     time.Duration // without a request
	Absolute time.Duration // since the login, whatever happens in between
}

// SessionPolicy gives the lifetime by role. Accounts that can change content
// or other people's accounts get a shorter one.
type SessionPolicy struct {
	Student Lifetime
	Staff   Lifetime // author and admin
	// Once is the longest a student's session lasts without "remember me".
	Once     time.Duration
	TouchGap time.Duration
}

// DefaultSessionPolicy is documented in docs/auth.md.
var DefaultSessionPolicy = SessionPolicy{
	Student:  Lifetime{Idle: 7 * 24 * time.Hour, Absolute: 30 * 24 * time.Hour},
	Staff:    Lifetime{Idle: 8 * time.Hour, Absolute: 7 * 24 * time.Hour},
	Once:     24 * time.Hour,
	TouchGap: 10 * time.Minute,
}

// remembered tells whether a session of this role survives closing the browser.
// Only a student may ask for that: the accounts that can change content or other
// people's accounts are never remembered.
func remembered(role string, remember bool) bool {
	return remember && role != "author" && role != "admin"
}

// For returns the lifetime of a session of a user with the given role.
func (p SessionPolicy) For(role string) Lifetime {
	if role == "author" || role == "admin" {
		return p.Staff
	}
	return p.Student
}

// maxIdle is the longest idle time of any role: older sessions are useless.
func (p SessionPolicy) maxIdle() time.Duration {
	return max(p.Student.Idle, p.Staff.Idle)
}

// MaxSessions is how many sessions one account may have at once. The oldest
// goes when a new one is made.
const MaxSessions = 10
