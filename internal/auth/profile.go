package auth

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// MaxAboutLen is the limit of the profile text, in characters. The users table
// has the same CHECK.
const MaxAboutLen = 300

// Reasons a profile is refused.
var (
	ErrLangInvalid  = errors.New("language must be en, uk or empty")
	ErrThemeInvalid = errors.New("theme must be light, dark or empty")
	ErrAboutTooLong = errors.New("the description is too long")
	ErrAboutInvalid = errors.New("the description has characters that are not allowed")
)

// CleanProfile checks a profile and returns it in the form that is stored.
// The description is trimmed, put in NFC, and may only hold printable
// characters and line breaks.
func CleanProfile(p Profile) (Profile, error) {
	if p.Lang != "" && p.Lang != "en" && p.Lang != "uk" {
		return Profile{}, ErrLangInvalid
	}
	if p.Theme != "" && p.Theme != "light" && p.Theme != "dark" {
		return Profile{}, ErrThemeInvalid
	}
	if !utf8.ValidString(p.About) {
		return Profile{}, ErrAboutInvalid
	}
	about := strings.TrimSpace(norm.NFC.String(strings.ReplaceAll(p.About, "\r\n", "\n")))
	for _, r := range about {
		if r == '\n' {
			continue
		}
		if unicode.IsControl(r) || !unicode.IsPrint(r) && !unicode.IsSpace(r) {
			return Profile{}, ErrAboutInvalid
		}
	}
	if utf8.RuneCountInString(about) > MaxAboutLen {
		return Profile{}, ErrAboutTooLong
	}
	p.About = about
	return p, nil
}

// Profile returns the profile settings of an account.
func (s *Service) Profile(ctx context.Context, userID int64) (Profile, error) {
	return s.store.ProfileByID(ctx, userID)
}

// SaveProfile validates and stores the profile settings.
func (s *Service) SaveProfile(ctx context.Context, userID int64, p Profile) error {
	clean, err := CleanProfile(p)
	if err != nil {
		return err
	}
	return s.store.UpdateProfile(ctx, userID, clean, s.now())
}
