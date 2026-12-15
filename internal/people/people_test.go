package people

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/auth"
)

type fakeStore struct {
	accounts map[int64]Account
	calls    []string
	hash     string
	lastList Filter
	limit    int
	offset   int
	err      error
}

func newFake() *fakeStore {
	return &fakeStore{accounts: map[int64]Account{
		1: {Row: Row{ID: 1, Handle: "boss", Role: Admin, Active: true}},
		2: {Row: Row{ID: 2, Handle: "Olena", Role: Student, Active: true}},
		3: {Row: Row{ID: 3, Handle: "iryna", Role: Admin, Active: true}},
	}}
}

func (f *fakeStore) List(_ context.Context, fl Filter, limit, offset int) ([]Row, int, error) {
	f.lastList, f.limit, f.offset = fl, limit, offset
	return nil, 45, f.err
}
func (f *fakeStore) Account(_ context.Context, id int64) (Account, error) {
	a, ok := f.accounts[id]
	if !ok {
		return Account{}, ErrNotFound
	}
	return a, nil
}
func (f *fakeStore) Create(_ context.Context, handle, hash, role string, _ Actor) (int64, error) {
	f.calls, f.hash = append(f.calls, "create "+handle+" "+role), hash
	return 9, f.err
}
func (f *fakeStore) SetRole(_ context.Context, id int64, from, to string, _ Actor) error {
	f.calls = append(f.calls, "role "+from+">"+to)
	return f.err
}
func (f *fakeStore) SetActive(_ context.Context, id int64, active bool, _ Actor) error {
	f.calls = append(f.calls, "active")
	return f.err
}
func (f *fakeStore) ResetPassword(_ context.Context, id int64, hash string, _ Actor) error {
	f.calls, f.hash = append(f.calls, "reset"), hash
	return f.err
}
func (f *fakeStore) EndSessions(_ context.Context, id int64, _ Actor) (int, error) {
	f.calls = append(f.calls, "end")
	return 2, f.err
}

func (f *fakeStore) Delete(_ context.Context, id int64, a Actor, self bool) error {
	f.calls = append(f.calls, fmt.Sprintf("delete %d self=%v by=%d", id, self, a.ID))
	if f.err == nil {
		delete(f.accounts, id)
	}
	return f.err
}

type fakeCreds struct{ wrong bool }

func (c fakeCreds) Verify(context.Context, int64, string) error {
	if c.wrong {
		return auth.ErrInvalidCredentials
	}
	return nil
}

func (fakeCreds) NewTemporary(context.Context) (string, string, error) {
	return "temp-pass-plain", "$argon2id$hashed", nil
}

var (
	ctx    = context.Background()
	boss   = Actor{ID: 1, Handle: "boss", Role: Admin}
	author = Actor{ID: 5, Handle: "writer", Role: Author}
)

func service(f *fakeStore) *Service { return NewService(Options{Store: f, Creds: fakeCreds{}}) }

func TestOnlyAdministratorsMayManageAccounts(t *testing.T) {
	f := newFake()
	s := service(f)
	for _, a := range []Actor{author, {ID: 6, Handle: "stu", Role: Student}, {}} {
		if _, err := s.List(ctx, a, Filter{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("list %q: %v", a.Role, err)
		}
		if _, err := s.Account(ctx, a, 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("account %q: %v", a.Role, err)
		}
		if _, _, err := s.Create(ctx, a, "newbie", Student); !errors.Is(err, ErrNotFound) {
			t.Errorf("create %q: %v", a.Role, err)
		}
		if err := s.SetRole(ctx, a, 2, Admin, "Olena"); !errors.Is(err, ErrNotFound) {
			t.Errorf("role %q: %v", a.Role, err)
		}
		if err := s.SetActive(ctx, a, 2, false); !errors.Is(err, ErrNotFound) {
			t.Errorf("block %q: %v", a.Role, err)
		}
		if _, err := s.ResetPassword(ctx, a, 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("reset %q: %v", a.Role, err)
		}
		if _, err := s.EndSessions(ctx, a, 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("end %q: %v", a.Role, err)
		}
	}
	if len(f.calls) != 0 {
		t.Errorf("the store was touched: %v", f.calls)
	}
}

func TestAnAdministratorDoesNotChangeTheirOwnAccount(t *testing.T) {
	f := newFake()
	s := service(f)
	if err := s.SetRole(ctx, boss, 1, Student, "boss"); !errors.Is(err, ErrSelf) {
		t.Errorf("role: %v", err)
	}
	if err := s.SetActive(ctx, boss, 1, false); !errors.Is(err, ErrSelf) {
		t.Errorf("block: %v", err)
	}
	if _, err := s.ResetPassword(ctx, boss, 1); !errors.Is(err, ErrSelf) {
		t.Errorf("reset: %v", err)
	}
	if _, err := s.EndSessions(ctx, boss, 1); !errors.Is(err, ErrSelf) {
		t.Errorf("end: %v", err)
	}
	if len(f.calls) != 0 {
		t.Errorf("the store was touched: %v", f.calls)
	}
}

func TestAdministratorRightsNeedTheHandleTyped(t *testing.T) {
	f := newFake()
	s := service(f)
	// To admin, without or with the wrong handle.
	for _, typed := range []string{"", "nobody", "Olen", "  "} {
		if err := s.SetRole(ctx, boss, 2, Admin, typed); !errors.Is(err, ErrConfirm) {
			t.Errorf("typed %q: %v", typed, err)
		}
	}
	// From admin too.
	if err := s.SetRole(ctx, boss, 3, Student, ""); !errors.Is(err, ErrConfirm) {
		t.Errorf("demotion without typing: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("nothing may change without the confirmation: %v", f.calls)
	}
	// The case of the letters does not matter, spaces around do not either.
	if err := s.SetRole(ctx, boss, 2, Admin, " olena "); err != nil {
		t.Fatal(err)
	}
	// Student to author and back need no typing.
	if err := s.SetRole(ctx, boss, 2, Author, ""); err != nil {
		t.Errorf("student to author: %v", err)
	}
	if got := strings.Join(f.calls, ";"); got != "role student>admin;role student>author" {
		t.Errorf("calls: %s", got)
	}
}

func TestRoleChecksAndNoChange(t *testing.T) {
	f := newFake()
	s := service(f)
	for _, bad := range []string{"", "root", "ADMIN", "owner"} {
		if err := s.SetRole(ctx, boss, 2, bad, "Olena"); !errors.Is(err, ErrRole) {
			t.Errorf("role %q: %v", bad, err)
		}
	}
	if err := s.SetRole(ctx, boss, 2, Student, ""); err != nil || len(f.calls) != 0 {
		t.Errorf("the same role must write nothing: %v %v", err, f.calls)
	}
	if err := s.SetRole(ctx, boss, 99, Author, ""); !errors.Is(err, ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

func TestCreateKeepsOnlyTheHash(t *testing.T) {
	f := newFake()
	s := service(f)
	id, pw, err := s.Create(ctx, boss, " newbie ", Author)
	if err != nil || id != 9 || pw != "temp-pass-plain" {
		t.Fatalf("%d %q %v", id, pw, err)
	}
	if f.hash != "$argon2id$hashed" || strings.Contains(strings.Join(f.calls, " "), "plain") {
		t.Errorf("the store must get the hash only: %q %v", f.hash, f.calls)
	}
	for _, h := range []string{"", "ab", "has space", "кирилиця", strings.Repeat("a", 33), "a/b"} {
		if _, _, err := s.Create(ctx, boss, h, Student); !errors.Is(err, ErrHandle) {
			t.Errorf("handle %q: %v", h, err)
		}
	}
	if _, _, err := s.Create(ctx, boss, "fine", "root"); !errors.Is(err, ErrRole) {
		t.Errorf("role: %v", err)
	}
}

func TestResetGivesAPasswordOnce(t *testing.T) {
	f := newFake()
	s := service(f)
	pw, err := s.ResetPassword(ctx, boss, 2)
	if err != nil || pw != "temp-pass-plain" || f.hash != "$argon2id$hashed" {
		t.Errorf("%q %q %v", pw, f.hash, err)
	}
	if _, err := s.ResetPassword(ctx, boss, 99); !errors.Is(err, ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
}

func TestListIsNormalised(t *testing.T) {
	f := newFake()
	s := service(f)
	l, err := s.List(ctx, boss, Filter{Query: "  " + strings.Repeat("ж", 100) + " ", Role: "root", State: "weird", Page: -4})
	if err != nil {
		t.Fatal(err)
	}
	if f.lastList.Role != "" || f.lastList.State != "" || f.lastList.Page != 1 || len([]rune(f.lastList.Query)) != 64 {
		t.Errorf("filter: %+v", f.lastList)
	}
	if f.limit != 20 || f.offset != 0 || l.PageCount != 3 || l.Total != 45 {
		t.Errorf("paging: %d %d %+v", f.limit, f.offset, l)
	}
	if _, err := s.List(ctx, boss, Filter{Page: 3}); err != nil || f.offset != 40 {
		t.Errorf("offset: %d %v", f.offset, err)
	}
}

func TestNeedsTyping(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     bool
	}{{Student, Admin, true}, {Author, Admin, true}, {Admin, Author, true}, {Admin, Student, true}, {Student, Author, false}, {Author, Student, false}} {
		if NeedsTyping(c.from, c.to) != c.want {
			t.Errorf("%s>%s", c.from, c.to)
		}
	}
}

func TestDeletingAnAccountNeedsTheHandleAndAnAdministrator(t *testing.T) {
	f := newFake()
	s := service(f)
	for _, a := range []Actor{author, {ID: 6, Handle: "stu", Role: Student}, {}} {
		if err := s.Delete(ctx, a, 2, "Olena"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", a.Role, err)
		}
	}
	if err := s.Delete(ctx, boss, 1, "boss"); !errors.Is(err, ErrSelf) {
		t.Errorf("self: %v", err)
	}
	for _, typed := range []string{"", "olen", "someone", "Olena x"} {
		if err := s.Delete(ctx, boss, 2, typed); !errors.Is(err, ErrConfirm) {
			t.Errorf("typed %q: %v", typed, err)
		}
	}
	if err := s.Delete(ctx, boss, 99, "x"); !errors.Is(err, ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("the store was touched: %v", f.calls)
	}
	if err := s.Delete(ctx, boss, 2, "  olena "); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "delete 2 self=false by=1" {
		t.Errorf("calls: %v", f.calls)
	}
	// The last administrator is protected by the store; the error passes through.
	f.err = ErrLastAdmin
	if err := s.Delete(ctx, boss, 3, "iryna"); !errors.Is(err, ErrLastAdmin) {
		t.Errorf("last admin: %v", err)
	}
}

func TestAPersonDeletesTheirOwnAccountWithPasswordAndHandle(t *testing.T) {
	f := newFake()
	s := service(f)
	olena := Actor{ID: 2, Handle: "Olena", Role: Student}
	// Any role may ask, but only for themselves: the account is the one of the actor.
	if err := s.DeleteSelf(ctx, Actor{}, "pw", "Olena"); !errors.Is(err, ErrNotFound) {
		t.Errorf("nobody: %v", err)
	}
	if err := s.DeleteSelf(ctx, olena, "pw", "wrong"); !errors.Is(err, ErrConfirm) {
		t.Errorf("handle: %v", err)
	}
	wrong := NewService(Options{Store: f, Creds: fakeCreds{wrong: true}})
	if err := wrong.DeleteSelf(ctx, olena, "bad", "olena"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Errorf("password: %v", err)
	}
	if len(f.calls) != 0 {
		t.Fatalf("a refused request reached the store: %v", f.calls)
	}
	// The role used for the audit comes from the store, not from the request.
	forged := Actor{ID: 2, Handle: "x", Role: Admin}
	if err := s.DeleteSelf(ctx, forged, "pw", "OLENA"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || f.calls[0] != "delete 2 self=true by=2" {
		t.Errorf("calls: %v", f.calls)
	}
}
