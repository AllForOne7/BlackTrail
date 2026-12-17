package store_test

import (
	"errors"
	"net/netip"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

type peopleFixture struct {
	*fixture
	svc2   *auth.Service
	svc    *people.Service
	people *people.Service
	admin  people.Actor
}

func newPeopleFixture(t *testing.T) *peopleFixture {
	t.Helper()
	f := newFixture(t)
	if _, err := f.svc.CreateStaff(ctx, "boss", "admin", "test"); err != nil {
		t.Fatal(err)
	}
	id := int64(f.count(t, "SELECT id FROM users WHERE handle = 'boss'"))
	ps := people.NewService(people.Options{Store: store.NewPeopleStore(f.store), Creds: f.svc})
	return &peopleFixture{fixture: f, svc2: f.svc, admin: people.Actor{ID: id, Handle: "boss", Role: "admin"}, svc: ps, people: ps}
}

// login signs in from a fixed address; it returns the account on success.
func (f *peopleFixture) login(handle, password string) (auth.User, error) {
	_, u, err := f.svc2.Login(ctx, netip.MustParseAddr("192.0.2.7"), handle, password, "", "", true)
	return u, err
}

func (f *peopleFixture) idOf(t *testing.T, handle string) int64 {
	t.Helper()
	return int64(f.count(t, "SELECT id FROM users WHERE handle = $1", handle))
}

func TestPeopleThroughTheDatabase(t *testing.T) {
	f := newPeopleFixture(t)

	id, pw, err := f.svc.Create(ctx, f.admin, "Olena", "student")
	if err != nil || id == 0 || len(pw) < 20 {
		t.Fatalf("create: %d %q %v", id, pw, err)
	}
	if _, _, err := f.svc.Create(ctx, f.admin, "OLENA", "author"); !errors.Is(err, people.ErrHandleTaken) {
		t.Errorf("a handle in other letter case: %v", err)
	}
	// The new account signs in with the password it was given, and must change it.
	u, err := f.login("olena", pw)
	if err != nil {
		t.Fatalf("login with the temporary password: %v", err)
	}
	if !u.MustChange {
		t.Error("a temporary password must be changed")
	}

	// The audit entry knows who did it, and holds neither the password nor its hash.
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.create' AND target_id = $1 AND actor_id = $2 AND actor_handle = 'boss'", id, f.admin.ID); n != 1 {
		t.Errorf("the creation is not in the log: %d", n)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE details::text ILIKE '%argon%' OR details::text ILIKE '%'||$1||'%'", pw); n != 0 {
		t.Error("a password or a hash reached the log")
	}

	// Role: student to author, a stale change is refused.
	if err := f.svc.SetRole(ctx, f.admin, id, "author", ""); err != nil {
		t.Fatal(err)
	}
	if got := f.count(t, "SELECT count(*) FROM users WHERE id = $1 AND role = 'author'", id); got != 1 {
		t.Error("the role did not change")
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.role' AND details->>'from' = 'student' AND details->>'to' = 'author'"); n != 1 {
		t.Errorf("role entry: %d", n)
	}
	if err := store.NewPeopleStore(f.store).SetRole(ctx, id, "student", "admin", f.admin); !errors.Is(err, people.ErrConflict) {
		t.Errorf("a change based on an old role: %v", err)
	}

	// Blocking ends every session at once and stops sign-in; unblocking restores it.
	// The change of the role ended the old session: the person signs in again.
	if _, err := f.login("olena", pw); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", id); n == 0 {
		t.Fatal("the test needs an open session")
	}
	if err := f.svc.SetActive(ctx, f.admin, id, false); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", id); n != 0 {
		t.Errorf("a blocked person keeps %d sessions", n)
	}
	if _, err := f.login("olena", pw); err == nil {
		t.Error("a blocked person signed in")
	}
	// Blocking twice writes nothing more.
	before := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.block'")
	if err := f.svc.SetActive(ctx, f.admin, id, false); err != nil {
		t.Fatal(err)
	}
	if after := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.block'"); after != before {
		t.Errorf("an unchanged state was logged: %d -> %d", before, after)
	}
	if err := f.svc.SetActive(ctx, f.admin, id, true); err != nil {
		t.Fatal(err)
	}
	if _, err := f.login("olena", pw); err != nil {
		t.Errorf("after unblocking: %v", err)
	}

	// A new temporary password: the old one stops, sessions end, a change is demanded again.
	newPw, err := f.svc.ResetPassword(ctx, f.admin, id)
	if err != nil || newPw == pw {
		t.Fatalf("reset: %q %v", newPw, err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", id); n != 0 {
		t.Errorf("sessions after a reset: %d", n)
	}
	if _, err := f.login("olena", pw); err == nil {
		t.Error("the old password still works")
	}
	if u, err := f.login("olena", newPw); err != nil || !u.MustChange {
		t.Errorf("the new password: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE details::text LIKE '%'||$1||'%'", newPw); n != 0 {
		t.Error("the new password reached the log")
	}

	// Sign out everywhere counts what it ended.
	n, err := f.svc.EndSessions(ctx, f.admin, id)
	if err != nil || n < 1 {
		t.Errorf("end sessions: %d %v", n, err)
	}
	if got := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.sessions_end' AND (details->>'sessions')::int = $1", n); got != 1 {
		t.Errorf("sessions_end entry: %d", got)
	}

	// The page of the account, with history, newest first, and no secret in it.
	acc, err := f.svc.Account(ctx, f.admin, id)
	if err != nil || acc.Handle != "Olena" || acc.Role != "author" || !acc.Active || !acc.MustChange {
		t.Fatalf("account: %+v %v", acc, err)
	}
	if len(acc.History) < 6 || acc.History[0].Action != "user.sessions_end" || acc.History[0].Actor != "boss" {
		t.Errorf("history: %+v", acc.History)
	}
	for _, e := range acc.History {
		if strings.Contains(e.Action, " ") {
			t.Errorf("odd action %q", e.Action)
		}
	}
	if _, err := f.svc.Account(ctx, f.admin, id+1000); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("no such account: %v", err)
	}
	if err := f.svc.SetActive(ctx, f.admin, id+1000, false); !errors.Is(err, people.ErrNotFound) {
		t.Errorf("block nobody: %v", err)
	}
}

func TestLastAdministratorIsProtected(t *testing.T) {
	f := newPeopleFixture(t)
	other, _, err := f.svc.Create(ctx, f.admin, "second", "admin")
	if err != nil {
		t.Fatal(err)
	}
	second := people.Actor{ID: other, Handle: "second", Role: "admin"}
	// Two administrators: the first demotes the second, then nobody may remove the first.
	if err := f.svc.SetRole(ctx, f.admin, other, "student", "second"); err != nil {
		t.Fatal(err)
	}
	// Make the demoted one an admin again to try to remove the only other admin.
	if err := f.svc.SetRole(ctx, f.admin, other, "admin", "second"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetActive(ctx, second, f.admin.ID, false); err != nil {
		t.Fatal(err) // two administrators: blocking one is fine
	}
	// Now boss is blocked, second is the last active one: it cannot be demoted or blocked by anybody.
	third, _, _ := f.svc.Create(ctx, second, "third", "student")
	_ = third
	st := store.NewPeopleStore(f.store)
	if err := st.SetRole(ctx, other, "admin", "student", second); !errors.Is(err, people.ErrLastAdmin) {
		t.Errorf("demoting the last admin: %v", err)
	}
	if err := st.SetActive(ctx, other, false, second); !errors.Is(err, people.ErrLastAdmin) {
		t.Errorf("blocking the last admin: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE role = 'admin' AND active"); n != 1 {
		t.Errorf("active admins: %d", n)
	}
	// A refused change leaves no entry in the log.
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.block' AND target_id = $1", other); n != 0 {
		t.Errorf("a refused block was logged: %d", n)
	}
}

func TestPeopleListFiltersAndCounts(t *testing.T) {
	f := newPeopleFixture(t)
	for _, h := range []string{"anna", "anton", "bohdan", "a_b"} {
		if _, _, err := f.svc.Create(ctx, f.admin, h, "student"); err != nil {
			t.Fatal(err)
		}
	}
	if _, _, err := f.svc.Create(ctx, f.admin, "writer", "author"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.SetActive(ctx, f.admin, f.idOf(t, "anton"), false); err != nil {
		t.Fatal(err)
	}
	list := func(fl people.Filter) people.List {
		l, err := f.svc.List(ctx, f.admin, fl)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}
	if l := list(people.Filter{}); l.Total != 6 || len(l.Rows) != 6 {
		t.Errorf("all: %d", l.Total)
	}
	if l := list(people.Filter{Query: "AN"}); l.Total != 3 {
		t.Errorf("search: %d", l.Total)
	}
	if l := list(people.Filter{Query: "%"}); l.Total != 0 {
		t.Errorf("a percent sign is a character, not a wildcard: %d", l.Total)
	}
	if l := list(people.Filter{Query: "_"}); l.Total != 1 || l.Rows[0].Handle != "a_b" {
		t.Errorf("an underscore is a character, not a wildcard: %+v", l.Rows)
	}
	if l := list(people.Filter{Role: "author"}); l.Total != 1 || l.Rows[0].Handle != "writer" {
		t.Errorf("role: %+v", l.Rows)
	}
	if l := list(people.Filter{State: "blocked"}); l.Total != 1 || l.Rows[0].Handle != "anton" || l.Rows[0].Active {
		t.Errorf("blocked: %+v", l.Rows)
	}
	if l := list(people.Filter{State: "active", Role: "student"}); l.Total != 3 {
		t.Errorf("active students: %d", l.Total)
	}
	// Newest first, and the paging counts.
	l := list(people.Filter{Page: 1})
	if l.Rows[0].Handle != "writer" || l.PageCount != 1 {
		t.Errorf("order: %+v", l.Rows[0])
	}
}

// editorOn is the rules of the editor on the database of a fixture.
type editorOn struct{ *editor.Service }

func newEditorOn(t *testing.T, f *fixture) *editorOn {
	t.Helper()
	return &editorOn{editor.NewService(editor.Options{Store: store.NewEditorStore(f.store), Key: answerKey})}
}

func (e *editorOn) adminActor(f *peopleFixture) editor.Actor {
	return editor.Actor{ID: f.admin.ID, Handle: f.admin.Handle, Role: "admin"}
}

func TestChangingARoleEndsTheSessions(t *testing.T) {
	f := newPeopleFixture(t)
	id, pw, err := f.svc.Create(ctx, f.admin, "olena", "student")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.login("olena", pw); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", id); n != 1 {
		t.Fatalf("sessions before: %d", n)
	}
	if err := f.svc.SetRole(ctx, f.admin, id, "author", "olena"); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM sessions WHERE user_id = $1", id); n != 0 {
		t.Errorf("a session of the old role is still alive: %d", n)
	}
}

// Two administrators who demote each other at the same time: one change wins,
// the other is told that it would leave no administrator, and nobody gets a
// database error.
func TestTwoAdministratorsDemotingEachOtherAreRefusedCleanly(t *testing.T) {
	f := newPeopleFixture(t)
	other, _, err := f.svc.Create(ctx, f.admin, "second", "admin")
	if err != nil {
		t.Fatal(err)
	}
	second := people.Actor{ID: other, Handle: "second", Role: "admin"}
	st := store.NewPeopleStore(f.store)
	for i := 0; i < 15; i++ {
		errs := make(chan error, 2)
		go func() { errs <- st.SetRole(ctx, other, "admin", "student", f.admin) }()
		go func() { errs <- st.SetRole(ctx, f.admin.ID, "admin", "student", second) }()
		for j := 0; j < 2; j++ {
			if err := <-errs; err != nil && !errors.Is(err, people.ErrLastAdmin) {
				t.Fatalf("round %d: %v", i, err)
			}
		}
		if n := f.count(t, "SELECT count(*) FROM users WHERE role = 'admin' AND active"); n < 1 {
			t.Fatalf("round %d: no administrator is left", i)
		}
		// Put both back for the next round.
		for _, id := range []int64{other, f.admin.ID} {
			if _, err := f.owner.Exec(ctx, "UPDATE users SET role = 'admin' WHERE id = $1", id); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestAHugePageNumberIsNotAnError(t *testing.T) {
	f := newPeopleFixture(t)
	l, err := f.svc.List(ctx, f.admin, people.Filter{Page: 1 << 62})
	if err != nil || len(l.Rows) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}
