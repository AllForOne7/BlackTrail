package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

// A person with everything attached to an account: sessions, progress, wrong
// answers, hints, content, files, and entries of the journal.
func newLeaver(t *testing.T) (*statsFixture, int64, string) {
	t.Helper()
	f := newStatsFixture(t)
	// olena already has attempts on questions of ira's task; give her the rest.
	pw := "unused"
	if _, err := f.exec2(`UPDATE users SET about = 'secret about me' WHERE id = $1`, f.olena); err != nil {
		t.Fatal(err)
	}
	f.exec(t, `INSERT INTO solves (user_id, question_id, points) VALUES ($1, $2, 2)`, f.olena, f.qA2)
	f.exec(t, `INSERT INTO hints (task_id, position, text_uk) VALUES ($1, 1, 'h')`, f.taskA)
	f.exec(t, `INSERT INTO hint_reveals (user_id, hint_id) SELECT $1, id FROM hints WHERE task_id = $2`, f.olena, f.taskA)
	f.exec(t, `INSERT INTO sessions (token_hash, user_id, expires_at) VALUES (decode(repeat('cd', 32), 'hex'), $1, now() + interval '1 day')`, f.olena)
	f.exec(t, `INSERT INTO audit_log (actor_id, actor_handle, action, target_type, target_id) VALUES ($1, 'olena', 'task.update', 'task', $2)`, f.olena, f.taskA)
	return f, f.olena, pw
}

func (f *statsFixture) exec2(q string, args ...any) (int64, error) {
	tag, err := f.owner.Exec(ctx, q, args...)
	return tag.RowsAffected(), err
}

func TestAdministratorDeletesAnAccountAndItsData(t *testing.T) {
	f, olena, _ := newLeaver(t)
	// Content and a file written by the person stay, without them.
	f.exec(t, `UPDATE tasks SET author_id = $1 WHERE id = $2`, olena, f.taskB)
	f.exec(t, `INSERT INTO task_files (task_id, name, size, storage_key, uploaded_by) VALUES ($1, 'x.bin', 3, repeat('9', 32), $2)`, f.taskB, olena)
	otherAttempts := f.count(t, `SELECT count(*) FROM attempts WHERE user_id <> $1`, olena)

	// Not without the handle typed, and never by an author.
	if err := f.people.Delete(ctx, f.admin, olena, "nope"); !errors.Is(err, people.ErrConfirm) {
		t.Fatalf("without the handle: %v", err)
	}
	if err := f.people.Delete(ctx, people.Actor{ID: f.ira, Handle: "ira", Role: "author"}, olena, "olena"); !errors.Is(err, people.ErrNotFound) {
		t.Fatalf("an author: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE id = $1`, olena); n != 1 {
		t.Fatal("a refused request deleted the account")
	}
	if err := f.people.Delete(ctx, f.admin, olena, " OLENA "); err != nil {
		t.Fatal(err)
	}
	gone := func(what, q string, want int) {
		t.Helper()
		if n := f.count(t, q, olena); n != want {
			t.Errorf("%s: %d, want %d", what, n, want)
		}
	}
	gone("the account", `SELECT count(*) FROM users WHERE id = $1`, 0)
	gone("sessions", `SELECT count(*) FROM sessions WHERE user_id = $1`, 0)
	gone("solves", `SELECT count(*) FROM solves WHERE user_id = $1`, 0)
	gone("attempts", `SELECT count(*) FROM attempts WHERE user_id = $1`, 0)
	gone("hint openings", `SELECT count(*) FROM hint_reveals WHERE user_id = $1`, 0)
	if n := f.count(t, `SELECT count(*) FROM attempts`); n != otherAttempts {
		t.Errorf("the attempts of other people: %d, were %d", n, otherAttempts)
	}
	// The handle is free again, and it is nowhere in the data.
	if n := f.count(t, `SELECT count(*) FROM users WHERE lower(handle) = 'olena'`); n != 0 {
		t.Error("the handle is still taken")
	}
	// The journal: the nick is replaced, the deletion is recorded without it.
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE actor_handle ILIKE '%olena%'`); n != 0 {
		t.Errorf("the nick is still in the journal: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE actor_id IS NULL AND actor_handle = 'deleted-' || ($1::bigint)::text`, olena); n == 0 {
		t.Error("the older entries lost the number")
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND target_id = $1 AND actor_handle = 'boss' AND details = '{"role": "student", "self": false}'::jsonb`, olena); n != 1 {
		t.Errorf("the deletion entry: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE details::text ILIKE '%olena%'`); n != 0 {
		t.Errorf("the nick is in the details of an entry: %d", n)
	}
	// Content and files stay without an author and an uploader.
	if n := f.count(t, `SELECT count(*) FROM tasks WHERE id = $1 AND author_id IS NULL`, f.taskB); n != 1 {
		t.Error("the task is gone or still has the author")
	}
	if n := f.count(t, `SELECT count(*) FROM task_files WHERE storage_key = repeat('9', 32) AND uploaded_by IS NULL`); n != 1 {
		t.Error("the file is gone or still names the uploader")
	}
	// Deleting twice is a plain "not found".
	if err := f.people.Delete(ctx, f.admin, olena, "olena"); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
}

func TestOwnAccountDeletionNeedsThePassword(t *testing.T) {
	f := newPeopleFixture(t)
	id, pw, err := f.svc.Create(ctx, f.admin, "mriya", "student")
	if err != nil {
		t.Fatal(err)
	}
	me := people.Actor{ID: id, Handle: "mriya", Role: "student"}
	if _, err := f.login("mriya", pw); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.DeleteSelf(ctx, me, "wrong password here", "mriya"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong password: %v", err)
	}
	if err := f.svc.DeleteSelf(ctx, me, pw, "somebody"); !errors.Is(err, people.ErrConfirm) {
		t.Fatalf("wrong handle: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE id = $1`, id); n != 1 {
		t.Fatal("a refused request deleted the account")
	}
	if err := f.svc.DeleteSelf(ctx, me, pw, "MRIYA"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.login("mriya", pw); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("signing in after deletion: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'user.delete' AND details->>'self' = 'true' AND actor_handle = 'deleted-' || ($1::bigint)::text`, id); n != 1 {
		t.Errorf("the self-deletion entry: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE actor_handle = 'mriya'`); n != 0 {
		t.Errorf("the nick is in the journal: %d", n)
	}
	// The password is not tried forever: wrong guesses are counted.
	id2, pw2, _ := f.svc.Create(ctx, f.admin, "dana", "student")
	dana := people.Actor{ID: id2, Handle: "dana", Role: "student"}
	var limited *auth.RateLimitError
	hit := false
	for i := 0; i < 20 && !hit; i++ {
		err := f.svc.DeleteSelf(ctx, dana, strings.Repeat("x", 12)+time.Now().String(), "dana")
		hit = errors.As(err, &limited)
	}
	if !hit {
		t.Error("guessing the password was never limited")
	}
	if err := f.svc.DeleteSelf(ctx, dana, pw2, "dana"); !errors.As(err, &limited) {
		t.Errorf("a correct password during the block: %v", err)
	}
}

func TestTheLastAdministratorCannotBeDeleted(t *testing.T) {
	f := newPeopleFixture(t)
	pw := f.admin
	_ = pw
	// Alone: neither the administrator themselves nor anyone else may remove the account.
	st := store.NewPeopleStore(f.store)
	if err := st.Delete(ctx, f.admin.ID, f.admin, true); !errors.Is(err, people.ErrLastAdmin) {
		t.Errorf("the only administrator: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM users WHERE id = $1`, f.admin.ID); n != 1 {
		t.Error("the account is gone")
	}
	// The refused deletion leaves no entry and no rename.
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action = 'user.delete'`); n != 0 {
		t.Errorf("a refused deletion was logged: %d", n)
	}
	// With a second administrator the first may go, through the page of the second.
	second, _, err := f.svc.Create(ctx, f.admin, "second", "admin")
	if err != nil {
		t.Fatal(err)
	}
	other := people.Actor{ID: second, Handle: "second", Role: "admin"}
	if err := f.svc.Delete(ctx, other, f.admin.ID, "boss"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Delete(ctx, other, second, "second"); !errors.Is(err, people.ErrSelf) {
		t.Errorf("deleting oneself through the admin page: %v", err)
	}
}
