package sweep

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
)

type fakeStore struct {
	mu     sync.Mutex
	known  map[string]bool
	refs   []Ref
	locked bool
	audits []string
	// appear makes a record show up on the second question about a key.
	appear map[string]int
	asked  map[string]int
}

func (s *fakeStore) Referenced(_ context.Context, keys []string) (map[string]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := map[string]bool{}
	for _, k := range keys {
		if s.asked == nil {
			s.asked = map[string]int{}
		}
		s.asked[k]++
		if s.known[k] || (s.appear[k] > 0 && s.asked[k] >= s.appear[k]) {
			out[k] = true
		}
	}
	return out, nil
}

func (s *fakeStore) Refs(_ context.Context, after Ref, limit int) ([]Ref, error) {
	var out []Ref
	for _, r := range s.refs {
		if r.Kind > after.Kind || r.Kind == after.Kind && r.ID > after.ID {
			out = append(out, r)
		}
		if len(out) == limit {
			break
		}
	}
	return out, nil
}

func (s *fakeStore) Audit(_ context.Context, a Actor, action string, details map[string]any) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.audits = append(s.audits, fmt.Sprintf("%s/%s/%v/%v", a.Handle, action, details["orphans"], details["removed"]))
	return nil
}

func (s *fakeStore) TryLock(context.Context) (func(), bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locked {
		return nil, false, nil
	}
	s.locked = true
	return func() { s.mu.Lock(); s.locked = false; s.mu.Unlock() }, true, nil
}

type env struct {
	t    *testing.T
	root string
	dir  *files.Dir
	st   *fakeStore
	now  time.Time
}

func newEnv(t *testing.T) *env {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o750); err != nil {
		t.Fatal(err)
	}
	return &env{t: t, root: root, dir: files.New(root), st: &fakeStore{known: map[string]bool{}}, now: time.Now()}
}

func key(n int) string { return fmt.Sprintf("%032x", n) }

// put writes a file of the given age.
func (e *env) put(name string, age time.Duration, content string) {
	e.t.Helper()
	p := filepath.Join(e.root, "files", name)
	if err := os.WriteFile(p, []byte(content), 0o640); err != nil {
		e.t.Fatal(err)
	}
	at := e.now.Add(-age)
	if err := os.Chtimes(p, at, at); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) exists(name string) bool {
	_, err := os.Lstat(filepath.Join(e.root, "files", name))
	return err == nil
}

func (e *env) service() *Service {
	return NewService(Options{Disk: e.dir, Store: e.st, Log: slog.New(slog.DiscardHandler), MinAge: 24 * time.Hour, Now: func() time.Time { return e.now }})
}

const day = 24 * time.Hour

func TestSweepFindsOnlyConfirmedOrphansAndReportsFirst(t *testing.T) {
	e := newEnv(t)
	e.put(key(1), 3*day, "kept")        // has a record
	e.put(key(2), 3*day, "orphan")      // old, no record
	e.put(key(3), time.Hour, "young")   // no record, but fresh: an upload in progress
	e.put("tmp-123456", time.Hour, "t") // an upload in progress
	e.put("tmp-999", 3*day, "stale")    // a leftover
	e.put("notes.txt", 5*day, "mine")   // not ours
	upper := strings.ToUpper(key(0xabc))
	e.put(upper, 5*day, "x")
	if err := os.Mkdir(filepath.Join(e.root, "files", "sub"), 0o750); err != nil {
		t.Fatal(err)
	}
	e.st.known[key(1)] = true
	s := e.service()

	rep, err := s.Run(context.Background(), Mode{})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Delete || rep.Scanned != 8 || rep.Referenced != 1 || rep.Young != 2 || rep.Foreign != 3 || rep.Orphans != 2 || rep.StaleTemp != 1 || rep.Removed != 0 {
		t.Errorf("dry run: %+v", rep)
	}
	for _, n := range []string{key(1), key(2), key(3), "tmp-123456", "tmp-999", "notes.txt", "sub"} {
		if !e.exists(n) {
			t.Errorf("a dry run removed %s", n)
		}
	}
	rep, err = s.Run(context.Background(), Mode{Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Removed != 2 || rep.Failed != 0 || rep.RemovedSize != int64(len("orphan")+len("stale")) {
		t.Errorf("delete run: %+v", rep)
	}
	for n, want := range map[string]bool{key(1): true, key(2): false, key(3): true, "tmp-123456": true, "tmp-999": false, "notes.txt": true, "sub": true, upper: true} {
		if e.exists(n) != want {
			t.Errorf("%s: exists=%v, want %v", n, e.exists(n), want)
		}
	}
}

func TestSweepChecksAgainBeforeRemoving(t *testing.T) {
	e := newEnv(t)
	e.put(key(5), 3*day, "late record")
	// The record appears between the first question and the one before removal.
	e.st.appear = map[string]int{key(5): 2}
	rep, err := e.service().Run(context.Background(), Mode{Delete: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Orphans != 1 || rep.Removed != 0 || rep.Failed != 1 || !e.exists(key(5)) {
		t.Errorf("%+v exists=%v", rep, e.exists(key(5)))
	}
}

func TestSweepRefusesWhenMostFilesLookLikeOrphans(t *testing.T) {
	e := newEnv(t)
	for i := 1; i <= 30; i++ {
		e.put(key(i), 3*day, "x")
		if i <= 5 {
			e.st.known[key(i)] = true
		}
	}
	s := e.service()
	rep, _ := s.Run(context.Background(), Mode{Delete: true})
	if rep.Refused != RefusedSuspicious || rep.Removed != 0 || rep.Orphans != 25 {
		t.Fatalf("%+v", rep)
	}
	for i := 1; i <= 30; i++ {
		if !e.exists(key(i)) {
			t.Fatalf("a refused run removed %d", i)
		}
	}
	rep, _ = s.Run(context.Background(), Mode{Delete: true, Force: true})
	if rep.Refused != "" || rep.Removed != 25 {
		t.Errorf("forced: %+v", rep)
	}
	for i := 1; i <= 5; i++ {
		if !e.exists(key(i)) {
			t.Errorf("a file with a record was removed: %d", i)
		}
	}
}

func TestSweepRunsOneAtATime(t *testing.T) {
	e := newEnv(t)
	e.put(key(1), 3*day, "x")
	e.st.locked = true // another server holds the lock
	rep, err := e.service().Run(context.Background(), Mode{Delete: true})
	if err != nil || !rep.Busy || rep.Removed != 0 || !e.exists(key(1)) {
		t.Errorf("another server: %+v %v", rep, err)
	}
	e.st.locked = false
	s := e.service()
	var wg sync.WaitGroup
	busy := make(chan bool, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, _ := s.Run(context.Background(), Mode{})
			busy <- r.Busy
		}()
	}
	wg.Wait()
	close(busy)
	free := 0
	for b := range busy {
		if !b {
			free++
		}
	}
	if free < 1 {
		t.Error("no run went through")
	}
}

func TestSweepNeverLeavesTheDirectory(t *testing.T) {
	e := newEnv(t)
	outside := filepath.Join(e.root, "keep.txt")
	if err := os.WriteFile(outside, []byte("do not touch"), 0o640); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../keep.txt", "..", ".", "files/../keep.txt", key(1) + "/..", "tmp-1/../../keep.txt"} {
		if err := e.dir.Remove(name); err == nil {
			t.Errorf("Remove(%q) was accepted", name)
		}
		if err := e.dir.RemoveTemp(name); err == nil {
			t.Errorf("RemoveTemp(%q) was accepted", name)
		}
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("a file outside the directory is gone")
	}
	// A link inside the directory is listed as what it is and is left alone.
	link := filepath.Join(e.root, "files", key(7))
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("no symbolic links here: %v", err)
	}
	rep, err := e.service().Run(context.Background(), Mode{Delete: true})
	if err != nil || rep.Foreign != 1 || rep.Removed != 0 {
		t.Errorf("link: %+v %v", rep, err)
	}
	if _, err := os.Stat(outside); err != nil {
		t.Fatal("the target of a link is gone")
	}
}

func TestVerifyFindsRecordsWithoutBytes(t *testing.T) {
	e := newEnv(t)
	e.put(key(1), day, "here")
	if err := os.Mkdir(filepath.Join(e.root, "files", key(3)), 0o750); err != nil {
		t.Fatal(err)
	}
	e.st.refs = []Ref{{"file", 1, key(1)}, {"file", 2, key(2)}, {"image", 1, key(3)}, {"image", 2, key(1)}}
	rep, err := e.service().Verify(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if rep.Checked != 4 || rep.Count != 2 || len(rep.Missing) != 2 || rep.Missing[0].ID != 2 || rep.Missing[0].Reason != "missing" || rep.Missing[1].Reason != "not a plain file" {
		t.Errorf("%+v", rep)
	}
	// A directory that does not exist yet is an empty storage, not an error.
	empty := NewService(Options{Disk: files.New(filepath.Join(t.TempDir(), "nothing")), Store: e.st, Log: slog.New(slog.DiscardHandler)})
	if r, err := empty.Run(context.Background(), Mode{Delete: true}); err != nil || r.Scanned != 0 {
		t.Errorf("empty: %+v %v", r, err)
	}
}

func TestRunAsNeedsAnAdministratorAndWritesTheJournal(t *testing.T) {
	e := newEnv(t)
	e.put(key(1), 3*day, "x")
	s := e.service()
	for _, role := range []string{"", "student", "author"} {
		if _, err := s.RunAs(context.Background(), Actor{ID: 5, Handle: "u", Role: role}, Mode{Delete: true}); err != ErrNotFound {
			t.Errorf("%q: %v", role, err)
		}
		if _, err := s.VerifyAs(context.Background(), Actor{ID: 5, Role: role}); err != ErrNotFound {
			t.Errorf("verify %q: %v", role, err)
		}
	}
	if !e.exists(key(1)) || len(e.st.audits) != 0 {
		t.Fatal("a refused request did something")
	}
	if _, err := s.RunAs(context.Background(), Actor{ID: 1, Handle: "boss", Role: "admin"}, Mode{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RunAs(context.Background(), Actor{Handle: "cli", CLI: true}, Mode{Delete: true}); err != nil {
		t.Fatal(err)
	}
	want := []string{"boss/storage.check/1/0", "cli/storage.clean/1/1"}
	if fmt.Sprint(e.st.audits) != fmt.Sprint(want) {
		t.Errorf("journal: %v", e.st.audits)
	}
}
