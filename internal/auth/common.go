package auth

import (
	_ "embed"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

//go:embed common_passwords.txt
var commonList string

// common holds the passwords that guessing tools try first.
var common = func() map[string]bool {
	m := make(map[string]bool, 300)
	for line := range strings.SplitSeq(commonList, "\n") {
		line = strings.ToLower(strings.TrimSpace(line))
		if line != "" && !strings.HasPrefix(line, "#") {
			m[line] = true
		}
	}
	return m
}()

// NormalizePassword puts a password in the form that is hashed and compared.
// The same word can be typed with different byte sequences (a letter with an
// accent as one character or as two), and a phone and a laptop may disagree.
// NFKC, as in RFC 4013 and the OWASP advice, makes them equal. Plain ASCII is
// not changed, so existing passwords keep working.
func NormalizePassword(p string) string { return norm.NFKC.String(p) }

// swaps undoes the usual letter-for-symbol substitutions.
var swaps = strings.NewReplacer("@", "a", "4", "a", "0", "o", "3", "e", "$", "s", "5", "s", "7", "t", "1", "i", "!", "i")

// isCommon tells whether a password is one of the first things an attacker
// tries: a listed password, such as "password", with digits or symbols added
// at the end or with simple letter swaps; one repeated or alternating
// character; or a plain run such as 12345678 or abcdefgh.
func isCommon(p string) bool {
	lower := strings.ToLower(p)
	trimmed := strings.TrimRight(lower, "0123456789!@#$%^&*()-_=+.,?/;:")
	for _, c := range []string{lower, trimmed, swaps.Replace(lower), swaps.Replace(trimmed)} {
		if len(c) >= 4 && common[c] {
			return true
		}
	}
	return fewDistinct(lower) || isRun(lower)
}

// fewDistinct reports two or fewer different characters: aaaaaaaa, abababab.
func fewDistinct(s string) bool {
	seen := map[rune]struct{}{}
	for _, r := range s {
		seen[r] = struct{}{}
		if len(seen) > 2 {
			return false
		}
	}
	return true
}

// isRun reports a password that goes up or down one character at a time.
func isRun(s string) bool {
	r := []rune(s)
	if len(r) < 2 {
		return false
	}
	step := r[1] - r[0]
	if step != 1 && step != -1 {
		return false
	}
	for i := 2; i < len(r); i++ {
		if r[i]-r[i-1] != step {
			return false
		}
	}
	return true
}

// leansOnHandle reports a password that is the handle with a few characters
// added: olena1234 for the handle olena.
func leansOnHandle(handle, lowerPassword string) bool {
	h := strings.ToLower(handle)
	if utf8.RuneCountInString(h) < 3 || !strings.Contains(lowerPassword, h) {
		return false
	}
	rest := strings.ReplaceAll(lowerPassword, h, "")
	n := utf8.RuneCountInString(rest)
	// A few characters, or only digits and symbols such as a year: olena2024!
	return n <= 4 || (n <= 8 && !strings.ContainsFunc(rest, unicode.IsLetter))
}
