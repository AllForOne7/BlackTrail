// Package files keeps the files of tasks on disk. The database holds the name
// and size; the bytes live under a random key in one directory, and nothing a
// visitor sends ever becomes part of a path.
package files

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"time"
)

// ErrNotFound is returned for a key that is not a stored file.
var ErrNotFound = errors.New("file not found")

// ErrTooLarge is returned when the data is longer than the limit.
var ErrTooLarge = errors.New("file too large")

// keyPattern is the same rule as the database check on task_files.storage_key.
var keyPattern = regexp.MustCompile(`^[a-z0-9]{16,64}$`)

// ValidKey tells whether key can name a stored file.
func ValidKey(key string) bool { return keyPattern.MatchString(key) }

// Dir is a directory of files. Files are in its "files" subdirectory.
type Dir struct{ root string }

// New returns a Dir under root, which is the data directory of the application.
func New(root string) *Dir { return &Dir{root: root} }

// Open returns a stored file. The key is checked first, and the file is opened
// through os.Root, so that not even a link inside the directory can lead out.
func (d *Dir) Open(key string) (*os.File, os.FileInfo, error) {
	if !ValidKey(key) {
		return nil, nil, ErrNotFound
	}
	root, err := os.OpenRoot(d.root)
	if err != nil {
		return nil, nil, fmt.Errorf("opening the data directory: %w", err)
	}
	defer root.Close()
	f, err := root.Open("files/" + key)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, fmt.Errorf("opening a file: %w", err)
	}
	info, err := f.Stat()
	if err != nil || !info.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, ErrNotFound
	}
	return f, info, nil
}

// Save writes r under a new random key and returns the key and the size. More
// than max bytes is refused. The file appears under its key only when it is
// complete, so a reader never sees half of it.
func (d *Dir) Save(r io.Reader, max int64) (key string, size int64, err error) {
	dir := d.root + "/files"
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return "", 0, fmt.Errorf("creating the directory of files: %w", err)
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", 0, err
	}
	key = hex.EncodeToString(b[:])
	tmp, err := os.CreateTemp(dir, "tmp-")
	if err != nil {
		return "", 0, fmt.Errorf("creating a file: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()
	size, err = io.Copy(tmp, io.LimitReader(r, max+1))
	if err != nil {
		return "", 0, fmt.Errorf("writing a file: %w", err)
	}
	if size > max {
		return "", 0, ErrTooLarge
	}
	if err = tmp.Chmod(0o640); err != nil {
		return "", 0, err
	}
	if err = tmp.Sync(); err != nil {
		return "", 0, err
	}
	if err = tmp.Close(); err != nil {
		return "", 0, err
	}
	if err = os.Rename(tmp.Name(), dir+"/"+key); err != nil {
		return "", 0, fmt.Errorf("storing a file: %w", err)
	}
	return key, size, nil
}

// Remove deletes a stored file; a missing one is not an error.
func (d *Dir) Remove(key string) error {
	if !ValidKey(key) {
		return ErrNotFound
	}
	root, err := os.OpenRoot(d.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening the data directory: %w", err)
	}
	defer root.Close()
	if err := root.Remove("files/" + key); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Entry is one thing found in the directory of files.
type Entry struct {
	Name    string
	Size    int64
	ModTime time.Time
	Regular bool // a plain file: not a directory, a link or anything else
}

// List returns what is in the directory of files, without opening any of it.
// A directory that does not exist yet is empty. The directory is read through
// os.Root, and links are reported as what they are, never followed.
func (d *Dir) List() ([]Entry, error) {
	root, err := os.OpenRoot(d.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening the data directory: %w", err)
	}
	defer root.Close()
	dir, err := root.OpenRoot("files")
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("opening the directory of files: %w", err)
	}
	defer dir.Close()
	f, err := dir.Open(".")
	if err != nil {
		return nil, fmt.Errorf("reading the directory of files: %w", err)
	}
	defer f.Close()
	list, err := f.ReadDir(-1)
	if err != nil {
		return nil, fmt.Errorf("reading the directory of files: %w", err)
	}
	out := make([]Entry, 0, len(list))
	for _, e := range list {
		info, err := e.Info()
		if err != nil {
			continue // gone while we looked
		}
		out = append(out, Entry{Name: e.Name(), Size: info.Size(), ModTime: info.ModTime(), Regular: info.Mode().IsRegular()})
	}
	return out, nil
}

// Stat describes a stored file without opening it. ok is false when there is
// no plain file under the key.
func (d *Dir) Stat(key string) (e Entry, ok bool, err error) {
	if !ValidKey(key) {
		return Entry{}, false, nil
	}
	root, err := os.OpenRoot(d.root)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, fmt.Errorf("opening the data directory: %w", err)
	}
	defer root.Close()
	info, err := root.Lstat("files/" + key)
	if errors.Is(err, os.ErrNotExist) {
		return Entry{}, false, nil
	}
	if err != nil {
		return Entry{}, false, fmt.Errorf("looking at a file: %w", err)
	}
	return Entry{Name: key, Size: info.Size(), ModTime: info.ModTime(), Regular: info.Mode().IsRegular()}, info.Mode().IsRegular(), nil
}

var tempPattern = regexp.MustCompile(`^tmp-[0-9]{1,20}$`)

// IsTemp tells whether name is one that the server gives to a file while it is
// being uploaded.
func IsTemp(name string) bool { return tempPattern.MatchString(name) }

// RemoveTemp deletes a leftover of an upload that never finished. Only names
// the server itself gives to such files are accepted.
func (d *Dir) RemoveTemp(name string) error {
	if !tempPattern.MatchString(name) {
		return ErrNotFound
	}
	root, err := os.OpenRoot(d.root)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("opening the data directory: %w", err)
	}
	defer root.Close()
	if err := root.Remove("files/" + name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}
