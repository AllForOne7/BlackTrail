package store_test

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/store"
	"github.com/AllForOne7/BlackTrail/internal/sweep"
)

func (f *libFixture) scan(t *testing.T, q string, dst ...any) {
	t.Helper()
	if err := f.owner.QueryRow(context.Background(), q).Scan(dst...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func TestSweepAgainstTheDatabase(t *testing.T) {
	f := newLibFixture(t) // file keys 1..3, image keys 101..103
	ctx := context.Background()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "files"), 0o750); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-72 * time.Hour)
	put := func(name string, at time.Time) {
		t.Helper()
		p := filepath.Join(root, "files", name)
		if err := os.WriteFile(p, []byte("data"), 0o640); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(p, at, at); err != nil {
			t.Fatal(err)
		}
	}
	// Has records: a task file and an image. Two orphans, a young one, a leftover.
	put(fmt.Sprintf("%032x", 1), old)
	put(fmt.Sprintf("%032x", 101), old)
	put(fmt.Sprintf("%032x", 900), old)
	put(fmt.Sprintf("%032x", 901), old)
	put(fmt.Sprintf("%032x", 902), time.Now())
	put("tmp-4242", old)
	ss := store.NewSweepStore(f.store)
	svc := sweep.NewService(sweep.Options{Disk: files.New(root), Store: ss, Log: slog.New(slog.DiscardHandler), MinAge: 24 * time.Hour})

	// The questions of the store.
	known, err := ss.Referenced(ctx, []string{fmt.Sprintf("%032x", 1), fmt.Sprintf("%032x", 101), fmt.Sprintf("%032x", 900)})
	if err != nil || len(known) != 2 || known[fmt.Sprintf("%032x", 900)] {
		t.Fatalf("referenced: %v %v", known, err)
	}
	refs, err := ss.Refs(ctx, sweep.Ref{}, 100)
	if err != nil || len(refs) != 6 {
		t.Fatalf("refs: %v %v", refs, err)
	}
	if refs[0].Kind != "file" || refs[3].Kind != "image" {
		t.Errorf("order: %v", refs)
	}
	next, err := ss.Refs(ctx, refs[1], 2)
	if err != nil || len(next) != 2 || next[0] != refs[2] {
		t.Errorf("paging: %v %v", next, err)
	}

	// Another server holds the lock.
	unlock, ok, err := ss.TryLock(ctx)
	if err != nil || !ok {
		t.Fatalf("lock: %v %v", ok, err)
	}
	other := store.NewSweepStore(f.store)
	if _, ok, err := other.TryLock(ctx); err != nil || ok {
		t.Errorf("a second lock was granted: %v %v", ok, err)
	}
	rep, err := svc.Run(ctx, sweep.Mode{Delete: true})
	if err != nil || !rep.Busy || rep.Removed != 0 {
		t.Errorf("while locked: %+v %v", rep, err)
	}
	unlock()
	again, ok, _ := other.TryLock(ctx)
	if !ok {
		t.Fatal("the lock was not released")
	}
	again()

	// Dry run, then removal.
	admin := sweep.Actor{ID: f.boss, Handle: "boss", Role: "admin"}
	rep, err = svc.RunAs(ctx, admin, sweep.Mode{})
	if err != nil || rep.Orphans != 3 || rep.Young != 1 || rep.Referenced != 2 || rep.Removed != 0 {
		t.Fatalf("dry run: %+v %v", rep, err)
	}
	rep, err = svc.RunAs(ctx, sweep.Actor{Handle: "cli", CLI: true}, sweep.Mode{Delete: true})
	if err != nil || rep.Removed != 3 {
		t.Fatalf("removal: %+v %v", rep, err)
	}
	left, _ := os.ReadDir(filepath.Join(root, "files"))
	if len(left) != 3 {
		t.Errorf("left: %v", left)
	}
	// Records and the journal.
	var nFiles, nImages int
	f.scan(t, `SELECT (SELECT count(*) FROM task_files), (SELECT count(*) FROM article_images)`, &nFiles, &nImages)
	if nFiles != 3 || nImages != 3 {
		t.Errorf("records changed: %d %d", nFiles, nImages)
	}
	var n int
	f.scan(t, `SELECT count(*) FROM audit_log WHERE action IN ('storage.check','storage.clean') AND target_type = 'storage'`, &n)
	if n != 2 {
		t.Errorf("journal entries: %d", n)
	}
	var handle, details string
	f.scan(t, `SELECT actor_handle, details::text FROM audit_log WHERE action = 'storage.clean'`, &handle, &details)
	if handle != "cli" {
		t.Errorf("actor: %s", handle)
	}
	// Verify: every record but two has no bytes here.
	v, err := svc.VerifyAs(ctx, admin)
	if err != nil || v.Checked != 6 || v.Count != 4 {
		t.Errorf("verify: %+v %v", v, err)
	}
	// Somebody who is not an administrator is turned away without a trace.
	if _, err := svc.RunAs(ctx, sweep.Actor{ID: f.ira, Handle: "ira", Role: "author"}, sweep.Mode{Delete: true}); err != sweep.ErrNotFound {
		t.Errorf("author: %v", err)
	}
}
