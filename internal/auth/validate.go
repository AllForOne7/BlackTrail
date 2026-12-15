// Package auth holds accounts, passwords and sessions. It knows nothing about HTTP.
package auth

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Password length limits, in characters. The upper bound exists so that nobody
// can make the server hash megabytes.
const (
	MinPasswordLen = 8
	MaxPasswordLen = 128
)

// Reasons a registration or password change is refused. They are shown next to
// the field, so they carry no detail beyond the rule that was broken.
var (
	ErrHandleInvalid    = errors.New("handle must be 3-32 letters, digits, _ . -")
	ErrPasswordTooShort = errors.New("password is too short")
	ErrPasswordTooLong  = errors.New("password is too long")
	ErrPasswordInvalid  = errors.New("password has characters that are not allowed")
	ErrPasswordIsHandle = errors.New("password must differ from the handle")
	ErrPasswordCommon   = errors.New("password is too common")
	ErrPasswordSame     = errors.New("the new password must differ from the current one")
)

// handlePattern repeats the CHECK constraint of the users table.
var handlePattern = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// ValidHandle reports whether s may be a handle.
func ValidHandle(s string) bool { return handlePattern.MatchString(s) }

// CheckPassword applies the password rules to the password as it will be
// hashed, that is after NormalizePassword. handle may be empty.
func CheckPassword(handle, password string) error {
	if !utf8.ValidString(password) || strings.ContainsRune(password, 0) {
		return ErrPasswordInvalid
	}
	password = NormalizePassword(password)
	n := utf8.RuneCountInString(password)
	switch {
	case n < MinPasswordLen:
		return ErrPasswordTooShort
	case n > MaxPasswordLen:
		return ErrPasswordTooLong
	case handle != "" && (strings.EqualFold(handle, password) || leansOnHandle(handle, strings.ToLower(password))):
		return ErrPasswordIsHandle
	case isCommon(password):
		return ErrPasswordCommon
	}
	return nil
}

// reservedHandles cannot be registered: they would let somebody pass for the
// staff or the platform.
var reservedHandles = map[string]bool{
	"admin": true, "administrator": true, "root": true, "support": true, "moderator": true,
	"mod": true, "staff": true, "system": true, "blacktrail": true, "owner": true,
	"security": true, "help": true, "api": true, "null": true, "undefined": true,
}

func reserved(handle string) bool { return reservedHandles[strings.ToLower(handle)] }
