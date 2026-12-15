package editor

import (
	"strings"
	"testing"
)

func TestCleanFileName(t *testing.T) {
	for in, want := range map[string]string{
		"report.pdf":             "report.pdf",
		`C:\Users\me\secret.txt`: "secret.txt",
		"../../etc/passwd":       "passwd",
		"dir/":                   "file",
		"":                       "file",
		"   ":                    "file",
		"..":                     "file",
		"a\x00b\nc.txt":          "abc.txt",
		"photo\u202egpj.exe":     "photogpj.exe", // the right-to-left override is dropped, so the real extension shows
		"zero\u200bwidth.txt":    "zerowidth.txt",
		"  spaced name .txt ":    "spaced name .txt",
		"журнал подій.log":       "журнал подій.log",
		strings.Repeat("я", 300): strings.Repeat("я", 200),
		"bad\xffutf8.bin":        "badutf8.bin",
		"line\u2028break.txt":    "linebreak.txt",
		".hidden":                "hidden",
	} {
		if got := CleanFileName(in); got != want {
			t.Errorf("CleanFileName(%q) = %q, want %q", in, got, want)
		}
	}
}
