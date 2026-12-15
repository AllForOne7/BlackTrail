package auth

import (
	"errors"
	"strings"
	"testing"
)

func TestValidHandle(t *testing.T) {
	good := []string{"abc", "Olena", "a_b.c-d", "x1y", strings.Repeat("a", 32)}
	bad := []string{"", "ab", strings.Repeat("a", 33), "ol ena", "олена", "a@b", "a/b", "a\nb", "abc\n", " abc", "a\x00b"}
	for _, s := range good {
		if !ValidHandle(s) {
			t.Errorf("%q should be valid", s)
		}
	}
	for _, s := range bad {
		if ValidHandle(s) {
			t.Errorf("%q should be invalid", s)
		}
	}
}

func TestCheckPassword(t *testing.T) {
	cases := []struct {
		name, handle, password string
		want                   error
	}{
		{"ok", "olena", "correct horse", nil},
		{"eight characters", "olena", "12345678", nil},
		{"seven characters", "olena", "1234567", ErrPasswordTooShort},
		{"empty", "olena", "", ErrPasswordTooShort},
		{"counts characters, not bytes", "olena", "пароль12", nil},
		{"128 characters", "olena", strings.Repeat("a", 128), nil},
		{"129 characters", "olena", strings.Repeat("a", 129), ErrPasswordTooLong},
		{"huge", "olena", strings.Repeat("a", 1<<20), ErrPasswordTooLong},
		{"NUL byte", "olena", "pass\x00word1", ErrPasswordInvalid},
		{"broken UTF-8", "olena", "pass\xffword1", ErrPasswordInvalid},
		{"same as handle", "olena-ua1", "OLENA-UA1", ErrPasswordIsHandle},
		{"spaces are allowed", "olena", "        ", nil},
	}
	for _, c := range cases {
		if got := CheckPassword(c.handle, c.password); !errors.Is(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}
