package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/people"
)

type fakePeople struct {
	list    people.List
	filter  people.Filter
	acc     people.Account
	calls   []string
	err     error
	created string // handle given to Create
	secret  string
}

func (f *fakePeople) List(_ context.Context, a people.Actor, fl people.Filter) (people.List, error) {
	f.filter = fl
	return f.list, f.err
}
func (f *fakePeople) Account(_ context.Context, a people.Actor, id int64) (people.Account, error) {
	if id != f.acc.ID {
		return people.Account{}, people.ErrNotFound
	}
	return f.acc, nil
}
func (f *fakePeople) Create(_ context.Context, a people.Actor, handle, role string) (int64, string, error) {
	f.created = handle + ":" + role
	if f.err != nil {
		return 0, "", f.err
	}
	return 12, f.secret, nil
}
func (f *fakePeople) SetRole(_ context.Context, a people.Actor, id int64, role, confirm string) error {
	f.calls = append(f.calls, "role "+role+" typed="+confirm)
	return f.err
}
func (f *fakePeople) SetActive(_ context.Context, a people.Actor, id int64, active bool) error {
	if active {
		f.calls = append(f.calls, "unblock")
	} else {
		f.calls = append(f.calls, "block")
	}
	return f.err
}
func (f *fakePeople) ResetPassword(_ context.Context, a people.Actor, id int64) (string, error) {
	f.calls = append(f.calls, "reset")
	return f.secret, f.err
}
func (f *fakePeople) EndSessions(_ context.Context, a people.Actor, id int64) (int, error) {
	f.calls = append(f.calls, "signout")
	return 1, f.err
}

func (f *fakePeople) Delete(_ context.Context, a people.Actor, id int64, confirm string) error {
	f.calls = append(f.calls, "delete typed="+confirm)
	return f.err
}
func (f *fakePeople) DeleteSelf(_ context.Context, a people.Actor, password, confirm string) error {
	f.calls = append(f.calls, "deleteself typed="+confirm)
	if password == "" {
		return auth.ErrInvalidCredentials
	}
	return f.err
}

func newPeopleServer(fp *fakePeople) *testServer {
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	h := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{}, People: fp})
	return &testServer{h: h, auth: fa}
}

func call(ts *testServer, token, method, path string, form url.Values) *httptest.ResponseRecorder {
	var r *http.Request
	if method == "POST" {
		r = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	if token != "" {
		withSession(r, plainSessionCookie, token)
	}
	return ts.do(r)
}

func sampleAccount() people.Account {
	acc := people.Account{Row: people.Row{ID: 21, Handle: "olena", Role: "student", Active: true, Solves: 3,
		CreatedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)},
		Sessions: 2, Points: 40, Attempts: 5}
	acc.History = []people.Event{{At: time.Date(2026, 12, 2, 9, 0, 0, 0, time.UTC), Actor: "boss", Action: "user.role"}, {Actor: "boss", Action: "user.strange"}}
	return acc
}

func TestPeoplePagesAreForAdministratorsOnly(t *testing.T) {
	fp := &fakePeople{acc: sampleAccount(), secret: "never-shown-here"}
	ts := newPeopleServer(fp)
	paths := []struct{ method, path string }{
		{"GET", "/admin/users"}, {"GET", "/admin/users/new"}, {"GET", "/admin/users/21"},
		{"POST", "/admin/users"}, {"POST", "/admin/users/21/role"}, {"POST", "/admin/users/21/block"},
		{"POST", "/admin/users/21/unblock"}, {"POST", "/admin/users/21/signout"}, {"POST", "/admin/users/21/password"},
	}
	for _, p := range paths {
		if w := call(ts, "", p.method, p.path, nil); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
			t.Errorf("guest %s %s: %d", p.method, p.path, w.Code)
		}
		for name, tok := range map[string]string{"student": studentTok, "author": authorTok} {
			if w := call(ts, tok, p.method, p.path, nil); w.Code != http.StatusForbidden {
				t.Errorf("%s %s %s: %d", name, p.method, p.path, w.Code)
			}
		}
	}
	if len(fp.calls) != 0 || fp.created != "" {
		t.Errorf("the rules were reached: %v %q", fp.calls, fp.created)
	}
	// An administrator, but the pages are not wired in: they do not exist.
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	for _, p := range paths[:3] {
		if w := do(t, bare, withSession(httptest.NewRequest(p.method, p.path, nil), plainSessionCookie, adminTok)); w.Code != http.StatusNotFound {
			t.Errorf("not wired %s: %d", p.path, w.Code)
		}
	}
}

func TestUsersListAndNavigation(t *testing.T) {
	fp := &fakePeople{list: people.List{Total: 45, Page: 2, PageCount: 3, Rows: []people.Row{
		{ID: 21, Handle: "olena", Role: "author", Active: true, Solves: 3, CreatedAt: time.Now()},
		{ID: 8, Handle: "<b>x</b>", Role: "student", Active: false, MustChange: true, CreatedAt: time.Now(), LastSeen: time.Now()},
	}}}
	ts := newPeopleServer(fp)
	w := call(ts, adminTok, "GET", "/admin/users?q=ol&role=author&state=active&page=2", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if fp.filter.Query != "ol" || fp.filter.Role != "author" || fp.filter.State != "active" || fp.filter.Page != 2 {
		t.Errorf("filter: %+v", fp.filter)
	}
	body := w.Body.String()
	if !strings.Contains(body, `href="/admin/users/21"`) || strings.Contains(body, "<b>x</b>") || !strings.Contains(body, "&lt;b&gt;x&lt;/b&gt;") {
		t.Errorf("rows, and the handle must be escaped: %s", body)
	}
	if !strings.Contains(body, "page=1") || !strings.Contains(body, "page=3") || !strings.Contains(body, "role=author") {
		t.Error("the pager keeps the filters")
	}
	if !strings.Contains(body, "Активний") || !strings.Contains(body, "Заблоковано") || !strings.Contains(body, "змінить пароль") {
		t.Error("the state of each account is written out, not only drawn")
	}
	if !strings.Contains(body, `href="/admin/users"`) || !strings.Contains(body, "Користувачі") {
		t.Error("the menu leads to the users")
	}
	// Authors do not see the entry in the menu of the editor.
	if w := call(ts, authorTok, "GET", "/admin/tasks", nil); strings.Contains(w.Body.String(), "/admin/users") {
		t.Error("an author is shown a link they cannot use")
	}
	// An unknown word in ?done= is not echoed.
	if w := call(ts, adminTok, "GET", "/admin/users?done=%3Cscript%3E", nil); strings.Contains(w.Body.String(), "<script>") || strings.Contains(w.Body.String(), "ed.flash") {
		t.Error("an unknown flash")
	}
	if w := call(ts, adminTok, "GET", "/admin/users?done=blocked", nil); !strings.Contains(w.Body.String(), "заблоковано") {
		t.Error("the known flash is not shown")
	}
}

func TestCreateShowsThePasswordOnceAndKeepsItOutOfTheAddress(t *testing.T) {
	fp := &fakePeople{secret: "abcd-efgh-jkmn-pqrs-tuvw"}
	ts := newPeopleServer(fp)
	w := call(ts, adminTok, "POST", "/admin/users", url.Values{"handle": {" newbie "}, "role": {"author"}})
	if w.Code != 200 || fp.created != "newbie:author" {
		t.Fatalf("%d %q", w.Code, fp.created)
	}
	if !strings.Contains(w.Body.String(), "abcd-efgh-jkmn-pqrs-tuvw") || w.Header().Get("Location") != "" {
		t.Error("the password is shown in the page, never in an address")
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("cache: %q", cc)
	}
	// Refusals show the form again with a message next to the field.
	for name, c := range map[string]struct {
		err    error
		status int
		text   string
	}{
		"invalid": {people.ErrHandle, 422, "Логін: 3–32"},
		"taken":   {people.ErrHandleTaken, 409, "недоступний"},
		"role":    {people.ErrRole, 422, "Невідома роль"},
	} {
		fp.err = c.err
		w := call(ts, adminTok, "POST", "/admin/users", url.Values{"handle": {"x"}, "role": {"root"}})
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.text) || strings.Contains(w.Body.String(), "abcd-efgh") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	// A request that a foreign site made is refused before anything is made.
	fp.err, fp.created = nil, ""
	r := httptest.NewRequest("POST", "/admin/users", strings.NewReader("handle=evil&role=admin"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := ts.do(withSession(r, plainSessionCookie, adminTok)); w.Code != http.StatusForbidden || fp.created != "" {
		t.Errorf("cross-site: %d %q", w.Code, fp.created)
	}
}

func TestResetShowsThePasswordOnlyInItsAnswer(t *testing.T) {
	fp := &fakePeople{acc: sampleAccount(), secret: "wxyz-2345-6789-abcd-efgh"}
	ts := newPeopleServer(fp)
	w := call(ts, adminTok, "POST", "/admin/users/21/password", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "wxyz-2345-6789-abcd-efgh") || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	if w := call(ts, adminTok, "GET", "/admin/users/21", nil); strings.Contains(w.Body.String(), "wxyz") {
		t.Error("the password is on the account page")
	}
	if w := call(ts, adminTok, "POST", "/admin/users/99/password", nil); w.Code != http.StatusNotFound {
		t.Errorf("nobody: %d", w.Code)
	}
	fp.err = people.ErrSelf
	if w := call(ts, adminTok, "POST", "/admin/users/21/password", nil); w.Code != http.StatusConflict || strings.Contains(w.Body.String(), "wxyz") {
		t.Errorf("self: %d", w.Code)
	}
}

func TestAccountPageAndItsActions(t *testing.T) {
	fp := &fakePeople{acc: sampleAccount()}
	ts := newPeopleServer(fp)
	w := call(ts, adminTok, "GET", "/admin/users/21", nil)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "olena") || !strings.Contains(body, "40") || !strings.Contains(body, "Змінено роль") || !strings.Contains(body, "user.strange") {
		t.Fatalf("the page: %d", w.Code)
	}
	for _, path := range []string{"/role", "/block", "/signout", "/password"} {
		if !strings.Contains(body, `action="/admin/users/21`+path+`"`) {
			t.Errorf("no form for %s", path)
		}
	}
	if call(ts, adminTok, "GET", "/admin/users/abc", nil).Code != http.StatusNotFound || call(ts, adminTok, "GET", "/admin/users/0", nil).Code != http.StatusNotFound {
		t.Error("a bad number")
	}

	ok := map[string][2]string{
		"/admin/users/21/role":    {"role", "?done=role"},
		"/admin/users/21/block":   {"block", "?done=blocked"},
		"/admin/users/21/unblock": {"unblock", "?done=unblocked"},
		"/admin/users/21/signout": {"signout", "?done=signedout"},
	}
	for path, want := range ok {
		fp.calls = nil
		w := call(ts, adminTok, "POST", path, url.Values{"role": {"author"}, "confirm": {"olena"}})
		if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/users/21"+want[1] || len(fp.calls) != 1 || !strings.HasPrefix(fp.calls[0], want[0]) {
			t.Errorf("%s: %d %q %v", path, w.Code, w.Header().Get("Location"), fp.calls)
		}
	}
	fp.calls = nil
	call(ts, adminTok, "POST", "/admin/users/21/role", url.Values{"role": {"admin"}, "confirm": {"olena"}})
	if len(fp.calls) != 1 || fp.calls[0] != "role admin typed=olena" {
		t.Errorf("the role and the typed handle go through: %v", fp.calls)
	}

	for name, c := range map[string]struct {
		err    error
		status int
		text   string
	}{
		"self":      {people.ErrSelf, 409, "Свій обліковий запис"},
		"lastadmin": {people.ErrLastAdmin, 409, "останній активний адміністратор"},
		"confirm":   {people.ErrConfirm, 422, "Логін не збігається"},
		"conflict":  {people.ErrConflict, 409, "змінили"},
		"role":      {people.ErrRole, 422, "Невідома роль"},
	} {
		fp.err = c.err
		w := call(ts, adminTok, "POST", "/admin/users/21/role", url.Values{"role": {"admin"}, "confirm": {"x"}})
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.text) {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	fp.err = errors.New("boom")
	if w := call(ts, adminTok, "POST", "/admin/users/21/block", nil); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "boom") {
		t.Errorf("an unexpected failure: %d", w.Code)
	}
	fp.err = people.ErrNotFound
	if w := call(ts, adminTok, "POST", "/admin/users/21/block", nil); w.Code != http.StatusNotFound {
		t.Errorf("not found: %d", w.Code)
	}
}

func TestOwnAccountHasNoControls(t *testing.T) {
	acc := sampleAccount()
	acc.ID, acc.Handle, acc.Role = 7, "boss", "admin" // every fake session has the number 7
	ts := newPeopleServer(&fakePeople{acc: acc})
	body := call(ts, adminTok, "GET", "/admin/users/7", nil).Body.String()
	if !strings.Contains(body, "власний обліковий запис") || strings.Contains(body, "/admin/users/7/role") || strings.Contains(body, "/admin/users/7/block") {
		t.Error("an administrator is offered to change themselves")
	}
}

func TestBlockedAccountOffersUnblock(t *testing.T) {
	acc := sampleAccount()
	acc.Active = false
	ts := newPeopleServer(&fakePeople{acc: acc})
	body := call(ts, adminTok, "GET", "/admin/users/21", nil).Body.String()
	if !strings.Contains(body, "/admin/users/21/unblock") || strings.Contains(body, "/admin/users/21/block\"") {
		t.Error("a blocked account must offer unblocking only")
	}
}

func TestAdministratorDeletesAnAccountOnlyWithTheHandleTyped(t *testing.T) {
	fp := &fakePeople{acc: sampleAccount()}
	ts := newPeopleServer(fp)
	for _, tok := range []string{"", studentTok, authorTok} {
		w := call(ts, tok, "POST", "/admin/users/21/delete", url.Values{"delete_confirm": {"olena"}})
		if w.Code != http.StatusSeeOther && w.Code != http.StatusForbidden || len(fp.calls) != 0 {
			t.Errorf("token %q: %d %v", tok, w.Code, fp.calls)
		}
	}
	page := call(ts, adminTok, "GET", "/admin/users/21", nil).Body.String()
	for _, want := range []string{`action="/admin/users/21/delete"`, `name="delete_confirm"`, "Видалити обліковку"} {
		if !strings.Contains(page, want) {
			t.Errorf("the account page lacks %q", want)
		}
	}
	w := call(ts, adminTok, "POST", "/admin/users/21/delete", url.Values{"delete_confirm": {"olena"}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/users?done=deleted" || fp.calls[len(fp.calls)-1] != "delete typed=olena" {
		t.Errorf("delete: %d %s %v", w.Code, w.Header().Get("Location"), fp.calls)
	}
	if b := call(ts, adminTok, "GET", "/admin/users?done=deleted", nil).Body.String(); !strings.Contains(b, "Обліковку видалено") {
		t.Error("the list does not confirm the deletion")
	}
	for err, want := range map[error]int{people.ErrConfirm: 422, people.ErrLastAdmin: 409, people.ErrSelf: 409} {
		fp.err = err
		if w := call(ts, adminTok, "POST", "/admin/users/21/delete", url.Values{"delete_confirm": {"x"}}); w.Code != want {
			t.Errorf("%v: %d want %d", err, w.Code, want)
		}
	}
	fp.err = people.ErrNotFound
	if w := call(ts, adminTok, "POST", "/admin/users/21/delete", url.Values{}); w.Code != http.StatusNotFound {
		t.Errorf("missing: %d", w.Code)
	}
	for _, id := range []string{"0", "x", "-3"} {
		if w := call(ts, adminTok, "POST", "/admin/users/"+id+"/delete", url.Values{}); w.Code != http.StatusNotFound {
			t.Errorf("id %q: %d", id, w.Code)
		}
	}
	// Not wired: no page.
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	r := httptestRequest("POST", "/me/delete", studentTok)
	if w := do(t, bare, r); w.Code != http.StatusNotFound {
		t.Errorf("not wired: %d", w.Code)
	}
}

func TestAPersonDeletesTheirOwnAccount(t *testing.T) {
	fp := &fakePeople{acc: sampleAccount()}
	ts := newPeopleServer(fp)
	if w := call(ts, "", "POST", "/me/delete", url.Values{"password": {"x"}, "confirm": {"stu"}}); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	if len(fp.calls) != 0 {
		t.Fatal("a guest reached the rules")
	}
	page := call(ts, studentTok, "GET", "/me/settings", nil).Body.String()
	for _, want := range []string{`action="/me/delete"`, `type="password"`, `name="confirm"`, "Видалення обліковки"} {
		if !strings.Contains(page, want) {
			t.Errorf("the settings page lacks %q", want)
		}
	}
	// No password: the form says so and nothing is deleted.
	w := call(ts, studentTok, "POST", "/me/delete", url.Values{"confirm": {"stu"}})
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Поточний пароль невірний") {
		t.Errorf("no password: %d", w.Code)
	}
	fp.err = people.ErrConfirm
	if w := call(ts, studentTok, "POST", "/me/delete", url.Values{"password": {"pw"}, "confirm": {"nope"}}); w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Логін не збігається") {
		t.Errorf("handle: %d", w.Code)
	}
	fp.err = people.ErrLastAdmin
	if w := call(ts, adminTok, "POST", "/me/delete", url.Values{"password": {"pw"}, "confirm": {"boss"}}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "останній адміністратор") {
		t.Errorf("last admin: %d", w.Code)
	}
	fp.err = &auth.RateLimitError{RetryAfter: 30 * time.Second}
	if w := call(ts, studentTok, "POST", "/me/delete", url.Values{"password": {"pw"}, "confirm": {"stu"}}); w.Code != http.StatusTooManyRequests || w.Header().Get("Retry-After") != "30" {
		t.Errorf("limited: %d %q", w.Code, w.Header().Get("Retry-After"))
	}
	// Success: the cookie is cleared and the page says so; nothing is cached.
	fp.err = nil
	w = call(ts, studentTok, "POST", "/me/delete", url.Values{"password": {"pw"}, "confirm": {"stu"}})
	if w.Code != 200 || !strings.Contains(w.Body.String(), "Обліковку видалено") || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("success: %d %q", w.Code, w.Header().Get("Cache-Control"))
	}
	cleared := false
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 && strings.Contains(c.Name, "session") {
			cleared = true
		}
	}
	if !cleared {
		t.Errorf("the session cookie was not cleared: %v", w.Result().Cookies())
	}
	if last := fp.calls[len(fp.calls)-1]; last != "deleteself typed=stu" {
		t.Errorf("calls: %v", fp.calls)
	}
	// Cross-site posts are refused before they reach the rules.
	n := len(fp.calls)
	r := httptestRequest("POST", "/me/delete", studentTok)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := ts.do(r); w.Code != http.StatusForbidden || len(fp.calls) != n {
		t.Errorf("cross-site: %d", w.Code)
	}
}
