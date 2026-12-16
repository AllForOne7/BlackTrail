package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/audit"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
)

type fakeJournal struct {
	list    audit.List
	filter  audit.Filter
	events  map[int64]audit.Event
	actions []string
}

func (f *fakeJournal) List(_ context.Context, a audit.Actor, fl audit.Filter) (audit.List, error) {
	f.filter = fl
	out := f.list
	out.Filter = fl // the real rules hand the filter back
	return out, nil
}
func (f *fakeJournal) Get(_ context.Context, a audit.Actor, id int64) (audit.Event, error) {
	if e, ok := f.events[id]; ok {
		return e, nil
	}
	return audit.Event{}, audit.ErrNotFound
}
func (f *fakeJournal) Actions(context.Context, audit.Actor) ([]string, error) { return f.actions, nil }

func newJournalServer(fj *fakeJournal) *testServer {
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	h := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{}, Journal: fj})
	return &testServer{h: h, auth: fa}
}

func TestJournalIsForAdministratorsOnly(t *testing.T) {
	fj := &fakeJournal{events: map[int64]audit.Event{5: {ID: 5, At: time.Now(), ActorHandle: "boss", Action: "task.create", TargetType: "task", TargetID: 3}}}
	ts := newJournalServer(fj)
	for _, path := range []string{"/admin/audit", "/admin/audit/5"} {
		if w := call(ts, "", "GET", path, nil); w.Code != http.StatusSeeOther {
			t.Errorf("guest %s: %d", path, w.Code)
		}
		for _, tok := range []string{studentTok, authorTok} {
			if w := call(ts, tok, "GET", path, nil); w.Code != http.StatusForbidden {
				t.Errorf("%s %s: %d", tok[:5], path, w.Code)
			}
		}
		if w := call(ts, adminTok, "GET", path, nil); w.Code != 200 {
			t.Errorf("admin %s: %d", path, w.Code)
		}
	}
	// There is no way to change the journal through the application.
	for _, m := range []string{"POST", "PUT", "DELETE", "PATCH"} {
		r := httptestRequest(m, "/admin/audit/5", adminTok)
		if w := ts.do(r); w.Code == 200 || w.Code == http.StatusSeeOther && strings.Contains(w.Header().Get("Location"), "done") {
			t.Errorf("%s changed something: %d", m, w.Code)
		}
	}
	// Not wired: the pages do not exist even for an administrator.
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	if w := do(t, bare, withSession(httptestRequest("GET", "/admin/audit", ""), plainSessionCookie, adminTok)); w.Code != http.StatusNotFound {
		t.Errorf("not wired: %d", w.Code)
	}
	for _, id := range []string{"0", "-4", "abc", "999"} {
		if w := call(ts, adminTok, "GET", "/admin/audit/"+id, nil); w.Code != http.StatusNotFound {
			t.Errorf("entry %q: %d", id, w.Code)
		}
	}
}

func TestJournalFiltersAndRows(t *testing.T) {
	e := audit.Event{ID: 9, At: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), ActorID: 4, ActorHandle: "iryna", Action: "task.publish", TargetType: "task", TargetID: 12,
		Details: map[string]any{"slug": "<b>x</b>", "password": "leak", "answer": "flag{1}"}}
	gone := audit.Event{ID: 8, At: time.Now(), ActorHandle: "deleted-7", Action: "user.delete", TargetType: "user", TargetID: 7}
	fj := &fakeJournal{list: audit.List{Total: 120, Page: 2, PageCount: 3, Rows: []audit.Event{e, gone}}, actions: []string{"task.publish", "user.delete"},
		events: map[int64]audit.Event{9: e}}
	ts := newJournalServer(fj)
	w := call(ts, adminTok, "GET", "/admin/audit?actor=iry&action=task.publish&target=task&tid=12&from=2026-12-01&to=2026-12-31&page=2", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	f := fj.filter
	if f.Actor != "iry" || f.Action != "task.publish" || f.TargetType != "task" || f.TargetID != 12 || f.Page != 2 ||
		!f.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, localtime.Zone)) || !f.To.Equal(time.Date(2027, 1, 1, 0, 0, 0, 0, localtime.Zone)) {
		t.Errorf("filter: %+v", f)
	}
	body := w.Body.String()
	for _, want := range []string{`href="/admin/tasks/12"`, `href="/admin/audit/9"`, "Завдання опубліковано", "page=1", "page=3", "from=2026-12-01", `value="2026-12-01"`, "deleted-7"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, "leak") || strings.Contains(body, "flag{1}") || strings.Contains(body, "<b>x</b>") {
		t.Error("a secret or an unescaped value reached the list")
	}
	// A bad date is no date; garbage never reaches the rules as a value.
	call(ts, adminTok, "GET", "/admin/audit?from=31-12-2026&to=nonsense&tid=abc&page=x", nil)
	if !fj.filter.From.IsZero() || !fj.filter.To.IsZero() || fj.filter.TargetID != 0 || fj.filter.Page != 0 {
		t.Errorf("garbage: %+v", fj.filter)
	}
	// The entry page.
	d := call(ts, adminTok, "GET", "/admin/audit/9", nil).Body.String()
	if !strings.Contains(d, "UTC") || !strings.Contains(d, "slug") || strings.Contains(d, "leak") || strings.Contains(d, "flag{1}") || strings.Contains(d, "<b>x</b>") {
		t.Error("the entry page")
	}
	// Empty states.
	fj.list = audit.List{Page: 1, PageCount: 1}
	if b := call(ts, adminTok, "GET", "/admin/audit", nil).Body.String(); !strings.Contains(b, "Записів немає") {
		t.Error("empty state")
	}
	if b := call(ts, adminTok, "GET", "/admin/audit?actor=zzz", nil).Body.String(); !strings.Contains(b, "За цими умовами нічого не знайдено") {
		t.Error("empty filtered state")
	}
	_ = url.Values{}
}

// httptestRequest makes a request of a browser on the same site, signed in when token is not empty.
func httptestRequest(method, path, token string) *http.Request {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if token != "" {
		withSession(r, plainSessionCookie, token)
	}
	return r
}
