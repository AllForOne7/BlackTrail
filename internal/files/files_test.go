package files

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestSaveAndOpen(t *testing.T) {
	d := New(t.TempDir())
	key, size, err := d.Save(strings.NewReader("hello"), 100)
	if err != nil || size != 5 || !ValidKey(key) {
		t.Fatalf("save: %q %d %v", key, size, err)
	}
	f, info, err := d.Open(key)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, _ := io.ReadAll(f)
	if string(got) != "hello" || info.Size() != 5 {
		t.Fatalf("content %q size %d", got, info.Size())
	}
	if err := d.Remove(key); err != nil {
		t.Fatal(err)
	}
	if _, _, err := d.Open(key); !errors.Is(err, ErrNotFound) {
		t.Errorf("a removed file: %v", err)
	}
	if err := d.Remove(key); err != nil {
		t.Errorf("removing twice must be fine: %v", err)
	}
}

func TestSaveRefusesTooMuchAndLeavesNothing(t *testing.T) {
	root := t.TempDir()
	d := New(root)
	if _, _, err := d.Save(bytes.NewReader(make([]byte, 11)), 10); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("too large: %v", err)
	}
	if _, _, err := d.Save(bytes.NewReader(make([]byte, 10)), 10); err != nil {
		t.Fatalf("exactly the limit: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "files"))
	if len(entries) != 1 {
		t.Errorf("a refused file must leave nothing behind: %d entries", len(entries))
	}
}

func TestOpenRejectsKeysThatAreNotKeys(t *testing.T) {
	root := t.TempDir()
	d := New(root)
	if err := os.WriteFile(filepath.Join(root, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"", "../secret", "..", "files/../secret", "a/b", `a\b`, "short", strings.Repeat("a", 65), "ABCDEFABCDEFABCDEF", "abc%2e%2e", "abcdefabcdefabcd\x00"} {
		if _, _, err := d.Open(key); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", key, err)
		}
		if err := d.Remove(key); err == nil {
			t.Errorf("%q: Remove must refuse it", key)
		}
	}
}

func TestOpenDoesNotFollowLinksOutOfTheDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links need privileges on Windows")
	}
	root, outside := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "secret"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o750); err != nil {
		t.Fatal(err)
	}
	key := strings.Repeat("a", 32)
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(root, "files", key)); err != nil {
		t.Fatal(err)
	}
	if f, _, err := New(root).Open(key); err == nil {
		f.Close()
		t.Error("a link leading out of the directory must not be opened")
	}
}

func TestOpenRefusesADirectory(t *testing.T) {
	root := t.TempDir()
	key := strings.Repeat("b", 32)
	if err := os.MkdirAll(filepath.Join(root, "files", key), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, _, err := New(root).Open(key); !errors.Is(err, ErrNotFound) {
		t.Errorf("a directory: %v", err)
	}
}
