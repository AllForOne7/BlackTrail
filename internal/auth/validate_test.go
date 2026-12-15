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
		{"eight characters", "olena", "k7Qm2xPa", nil},
		{"seven characters", "olena", "1234567", ErrPasswordTooShort},
		{"empty", "olena", "", ErrPasswordTooShort},
		{"counts characters, not bytes", "olena", "мій-кіт-Мурчик", nil},
		{"128 characters", "olena", strings.Repeat("ab12", 32), nil},
		{"129 characters", "olena", strings.Repeat("a", 129), ErrPasswordTooLong},
		{"huge", "olena", strings.Repeat("a", 1<<20), ErrPasswordTooLong},
		{"NUL byte", "olena", "pass\x00word1", ErrPasswordInvalid},
		{"broken UTF-8", "olena", "pass\xffword1", ErrPasswordInvalid},
		{"same as handle", "olena-ua1", "OLENA-UA1", ErrPasswordIsHandle},
		{"spaces are allowed", "olena", "my lazy dog jumps", nil},
	}
	for _, c := range cases {
		if got := CheckPassword(c.handle, c.password); !errors.Is(got, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, got, c.want)
		}
	}
}

func TestCommonPasswordsAreRefused(t *testing.T) {
	for _, pw := range []string{
		"password", "Password1", "PASSWORD123!", "p@ssw0rd", "P@ssw0rd2024", "qwertyui", "Qwerty123", "12345678",
		"87654321", "abcdefgh", "aaaaaaaa", "abababab", "11111111", "iloveyou99", "Welcome1!", "letmein2",
		"admin123", "blacktrail1", "Пароль123", "україна2024", "zaq12wsx",
	} {
		if err := CheckPassword("", pw); !errors.Is(err, ErrPasswordCommon) {
			t.Errorf("%q: got %v, want ErrPasswordCommon", pw, err)
		}
	}
	for _, pw := range []string{
		"correct horse battery", "Tr0ub4dor&3x", "x7!kQ9#mL2vP", "моя-собака-їсть-борщ", "login-Z9x!qL-ok", "passenger-train-42",
		"rootbeer float", "welcomeback mate 77",
	} {
		if err := CheckPassword("", pw); err != nil {
			t.Errorf("%q must be allowed, got %v", pw, err)
		}
	}
}

func TestPasswordThatLeansOnTheHandle(t *testing.T) {
	for _, pw := range []string{"olena", "OLENA1234", "olena2024!", "1olena1ab", "olenaolena"} {
		if err := CheckPassword("Olena", pw); err == nil {
			t.Errorf("%q must be refused for handle Olena", pw)
		}
	}
	if err := CheckPassword("Olena", "olena walks along the river"); err != nil {
		t.Errorf("a long passphrase that mentions the handle must pass: %v", err)
	}
}

func TestPasswordIsNormalised(t *testing.T) {
	composed, decomposed := "caf\u00e9-au-lait-2", "cafe\u0301-au-lait-2" // é as one character and as e + accent
	if composed == decomposed || NormalizePassword(composed) != NormalizePassword(decomposed) {
		t.Fatal("the two spellings must become equal")
	}
	if got := NormalizePassword("plain ASCII 123"); got != "plain ASCII 123" {
		t.Fatalf("ASCII changed to %q", got)
	}
	// Length is counted after normalising: eight decomposed letters are not nine characters.
	if err := CheckPassword("", "e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301e\u0301"); !errors.Is(err, ErrPasswordTooShort) {
		t.Fatalf("got %v", err)
	}
}
