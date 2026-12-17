package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/groups"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/study"
)

// memGroups keeps groups in memory; the rules on top of it are the real ones.
type memGroups struct {
	groups map[int64]string
	of     map[int64]int64 // person to group
	people map[string]int64
	next   int64
}

func newMemGroups() *memGroups {
	return &memGroups{groups: map[int64]string{}, of: map[int64]int64{}, people: map[string]int64{"olena": 21, "mriya": 22}, next: 1}
}

func (m *memGroups) List(context.Context) ([]groups.Group, error) {
	var out []groups.Group
	for id, name := range m.groups {
		n := 0
		for _, g := range m.of {
			if g == id {
				n++
			}
		}
		out = append(out, groups.Group{ID: id, Name: name, Members: n})
	}
	return out, nil
}

func (m *memGroups) Group(_ context.Context, id int64) (groups.Group, []groups.Member, error) {
	name, ok := m.groups[id]
	if !ok {
		return groups.Group{}, nil, groups.ErrNotFound
	}
	var members []groups.Member
	for h, uid := range m.people {
		if m.of[uid] == id {
			members = append(members, groups.Member{ID: uid, Handle: h, Role: "student"})
		}
	}
	return groups.Group{ID: id, Name: name, Members: len(members)}, members, nil
}

func (m *memGroups) Create(_ context.Context, name string, _ groups.Actor) (int64, error) {
	for _, n := range m.groups {
		if strings.EqualFold(n, name) {
			return 0, groups.ErrNameTaken
		}
	}
	id := m.next
	m.next++
	m.groups[id] = name
	return id, nil
}

func (m *memGroups) Rename(_ context.Context, id int64, name string, _ groups.Actor) error {
	if _, ok := m.groups[id]; !ok {
		return groups.ErrNotFound
	}
	m.groups[id] = name
	return nil
}

func (m *memGroups) Delete(_ context.Context, id int64, _ groups.Actor) error {
	if _, ok := m.groups[id]; !ok {
		return groups.ErrNotFound
	}
	delete(m.groups, id)
	for u, g := range m.of {
		if g == id {
			delete(m.of, u)
		}
	}
	return nil
}

func (m *memGroups) AddMembers(_ context.Context, id int64, handles []string, _ groups.Actor) (int, []string, error) {
	if _, ok := m.groups[id]; !ok {
		return 0, nil, groups.ErrNotFound
	}
	added, missing := 0, []string(nil)
	for _, h := range handles {
		uid, ok := m.people[strings.ToLower(h)]
		if !ok {
			missing = append(missing, h)
			continue
		}
		m.of[uid] = id
		added++
	}
	return added, missing, nil
}

func (m *memGroups) Move(_ context.Context, user, group int64, _ groups.Actor) error {
	if group != 0 {
		if _, ok := m.groups[group]; !ok {
			return groups.ErrNotFound
		}
		m.of[user] = group
		return nil
	}
	delete(m.of, user)
	return nil
}

func (m *memGroups) Of(_ context.Context, user int64) (int64, error) { return m.of[user], nil }

// classStore feeds the real report rules.
type classStore struct{ group int64 }

func (c *classStore) Solves(context.Context, int64, int64) ([]study.Solve, error) { return nil, nil }
func (c *classStore) Students(_ context.Context, group int64) ([]study.Student, error) {
	c.group = group
	return []study.Student{
		{ID: 21, Handle: "olena", Group: "КН-21", Points: 40, TasksDone: 1, LastSeen: time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)},
		{ID: 22, Handle: "mriya", Group: "=HYPERLINK(\"x\")"},
	}, nil
}
func (c *classStore) PublishedTasks(context.Context) (int, error) { return 4, nil }
func (c *classStore) Articles(context.Context) ([]study.Article, error) {
	return []study.Article{{ID: 1, Slug: "nets", Title: learn.Text{UK: "Мережі"}, Published: true}, {ID: 2, Slug: "-evil", Title: learn.Text{UK: "-2+3"}, Published: true}}, nil
}
func (c *classStore) Readings(context.Context, int64) ([]study.Reading, error) {
	now := time.Now()
	return []study.Reading{
		{UserID: 21, ArticleID: 1, FirstAt: now, Attempts: 2, Best: study.Score{Correct: 5, Total: 6}},
		{UserID: 21, ArticleID: 2, FirstAt: now, Attempts: 1, Best: study.Score{Correct: 1, Total: 6}},
		{UserID: 22, ArticleID: 1, FirstAt: now},
	}, nil
}

func newGroupsServer(m *memGroups, cs *classStore) *testServer {
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	opts := Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{},
		Groups: groups.NewService(m), Study: study.NewService(cs), Learn: &fakeLearn{}}
	return &testServer{h: NewHandler(opts), auth: fa}
}

func TestGroupPagesAreForAdministrators(t *testing.T) {
	m := newMemGroups()
	m.groups[1] = "КН-21"
	ts := newGroupsServer(m, &classStore{})
	for _, path := range []string{"/admin/groups", "/admin/groups/1"} {
		if w := call(ts, "", "GET", path, nil); w.Code != http.StatusSeeOther {
			t.Errorf("guest %s: %d", path, w.Code)
		}
		for _, tok := range []string{studentTok, authorTok} {
			if w := call(ts, tok, "GET", path, nil); w.Code != http.StatusForbidden {
				t.Errorf("%s: %d", path, w.Code)
			}
		}
		if w := call(ts, adminTok, "GET", path, nil); w.Code != 200 || !strings.Contains(w.Body.String(), "КН-21") {
			t.Errorf("admin %s: %d", path, w.Code)
		}
	}
	for _, p := range []string{"/admin/groups", "/admin/groups/1/rename", "/admin/groups/1/delete", "/admin/groups/1/add", "/admin/groups/1/remove"} {
		for _, tok := range []string{"", studentTok, authorTok} {
			if w := call(ts, tok, "POST", p, url.Values{"name": {"x"}}); w.Code == 200 || w.Code == http.StatusNotFound {
				t.Errorf("%s by %q: %d", p, tok, w.Code)
			}
		}
	}
	if len(m.groups) != 1 || m.groups[1] != "КН-21" {
		t.Fatalf("the groups were changed without the right: %v", m.groups)
	}
	for _, id := range []string{"0", "-3", "abc", "99"} {
		if w := call(ts, adminTok, "GET", "/admin/groups/"+id, nil); w.Code != http.StatusNotFound {
			t.Errorf("group %q: %d", id, w.Code)
		}
	}
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	if w := do(t, bare, withSession(httptestRequest("GET", "/admin/groups", ""), plainSessionCookie, adminTok)); w.Code != http.StatusNotFound {
		t.Errorf("not wired: %d", w.Code)
	}
}

func TestMakingChangingAndDeletingAGroup(t *testing.T) {
	m := newMemGroups()
	ts := newGroupsServer(m, &classStore{})

	w := call(ts, adminTok, "POST", "/admin/groups", url.Values{"name": {"  КН-21 "}})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/groups/1?done=created" || m.groups[1] != "КН-21" {
		t.Fatalf("create: %d %s %v", w.Code, w.Header().Get("Location"), m.groups)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups", url.Values{"name": {"кн-21"}}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "вже є") {
		t.Errorf("the same name: %d", w.Code)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups", url.Values{"name": {" "}}); w.Code != http.StatusUnprocessableEntity {
		t.Errorf("an empty name: %d", w.Code)
	}
	// The name is text on the page, never markup.
	call(ts, adminTok, "POST", "/admin/groups", url.Values{"name": {"<b>x</b>"}})
	if body := call(ts, adminTok, "GET", "/admin/groups", nil).Body.String(); strings.Contains(body, "<b>x</b>") || !strings.Contains(body, "&lt;b&gt;x&lt;/b&gt;") {
		t.Error("a group name reached the page as markup")
	}

	if w := call(ts, adminTok, "POST", "/admin/groups/1/rename", url.Values{"name": {"ІПЗ-22"}}); w.Code != http.StatusSeeOther || m.groups[1] != "ІПЗ-22" {
		t.Errorf("rename: %d %v", w.Code, m.groups)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups/1/rename", url.Values{"name": {strings.Repeat("я", 61)}}); w.Code != http.StatusUnprocessableEntity || m.groups[1] != "ІПЗ-22" {
		t.Errorf("a long name: %d", w.Code)
	}

	// Adding: what is found is added, the rest is shown to be corrected.
	w = call(ts, adminTok, "POST", "/admin/groups/1/add", url.Values{"handles": {"olena\nghost mriya"}})
	body := w.Body.String()
	if w.Code != 200 || m.of[21] != 1 || m.of[22] != 1 || !strings.Contains(body, "Додано до групи: 2.") || !strings.Contains(body, "Не знайдено серед учнів:") || !strings.Contains(body, "ghost") {
		t.Errorf("add: %d %v\n%s", w.Code, m.of, body)
	}

	// Taking out removes only somebody who is in this group.
	m.groups[2] = "інша"
	m.of[22] = 2
	if w := call(ts, adminTok, "POST", "/admin/groups/1/remove", url.Values{"user": {"22"}}); w.Code != http.StatusSeeOther || m.of[22] != 2 {
		t.Errorf("a person of another group was moved: %d %v", w.Code, m.of)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups/1/remove", url.Values{"user": {"21"}}); w.Code != http.StatusSeeOther || m.of[21] != 0 {
		t.Errorf("remove: %d %v", w.Code, m.of)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups/1/remove", url.Values{"user": {"x"}}); w.Code != http.StatusBadRequest {
		t.Errorf("a bad id: %d", w.Code)
	}

	if w := call(ts, adminTok, "POST", "/admin/groups/1/delete", nil); w.Code != http.StatusSeeOther || len(m.groups) != 2 && m.groups[1] != "" {
		t.Errorf("delete: %d %v", w.Code, m.groups)
	}
	if w := call(ts, adminTok, "POST", "/admin/groups/1/delete", nil); w.Code != http.StatusNotFound {
		t.Errorf("a second deletion: %d", w.Code)
	}
}

func TestAStudentChoosesTheirOwnGroup(t *testing.T) {
	m := newMemGroups()
	m.groups[3] = "КН-21"
	ts := newGroupsServer(m, &classStore{})
	if body := call(ts, studentTok, "GET", "/me/settings", nil).Body.String(); !strings.Contains(body, `action="/me/group"`) || !strings.Contains(body, "КН-21") {
		t.Fatalf("the menu is missing: %s", body)
	}
	if w := call(ts, studentTok, "POST", "/me/group", url.Values{"group": {"3"}}); w.Code != http.StatusSeeOther {
		t.Fatalf("choose: %d", w.Code)
	}
	if len(m.of) != 1 {
		t.Fatalf("somebody else was moved or nobody: %v", m.of)
	}
	// A group that was deleted meanwhile is not an error page.
	if w := call(ts, studentTok, "POST", "/me/group", url.Values{"group": {"77"}}); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/me/settings" {
		t.Errorf("a gone group: %d %s", w.Code, w.Header().Get("Location"))
	}
	if w := call(ts, studentTok, "POST", "/me/group", url.Values{"group": {"0"}}); w.Code != http.StatusSeeOther || len(m.of) != 0 {
		t.Errorf("no group: %d %v", w.Code, m.of)
	}
	if w := call(ts, "", "POST", "/me/group", url.Values{"group": {"3"}}); w.Code == 200 || len(m.of) != 0 {
		t.Errorf("a guest chose: %d", w.Code)
	}
}

func TestTheClassTableAndItsFile(t *testing.T) {
	m := newMemGroups()
	m.groups[5] = "КН-21"
	cs := &classStore{}
	ts := newGroupsServer(m, cs)

	body := call(ts, adminTok, "GET", "/admin/study?group=5", nil).Body.String()
	if cs.group != 5 || !strings.Contains(body, "1/4") || !strings.Contains(body, `href="/admin/study.csv?group=5"`) || !strings.Contains(body, `value="5" selected`) {
		t.Fatalf("group %d\n%s", cs.group, body)
	}
	call(ts, adminTok, "GET", "/admin/study?group=abc", nil)
	if cs.group != 0 {
		t.Errorf("junk in the filter must mean everybody: %d", cs.group)
	}
	call(ts, adminTok, "GET", "/admin/study?group=-5", nil)
	if cs.group != 0 {
		t.Errorf("a negative group must mean everybody: %d", cs.group)
	}

	for _, tok := range []string{"", studentTok, authorTok} {
		if w := call(ts, tok, "GET", "/admin/study.csv", nil); w.Code == 200 {
			t.Errorf("the file was given to %q", tok)
		}
	}
	w := call(ts, adminTok, "GET", "/admin/study.csv?group=5", nil)
	if w.Code != 200 || cs.group != 5 || !strings.HasPrefix(w.Header().Get("Content-Type"), "text/csv") ||
		w.Header().Get("Content-Disposition") != `attachment; filename="progress-group-5.csv"` || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", w.Code, w.Header())
	}
	raw := w.Body.String()
	if !strings.HasPrefix(raw, "\xEF\xBB\xBF") {
		t.Error("no byte order mark: Excel will not read the letters")
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(raw, "\xEF\xBB\xBF")), "\n")
	if len(lines) != 3 {
		t.Fatalf("%d lines:\n%s", len(lines), raw)
	}
	if !strings.HasPrefix(lines[0], "Учень;Група;Завдань;Балів;Засвоєно;Остання активність;Мережі;'-2+3") {
		t.Errorf("header: %s", lines[0])
	}
	if !strings.HasPrefix(lines[1], "olena;КН-21;1/4;40;1/2;") || !strings.HasSuffix(strings.TrimSpace(lines[1]), ";5/6 ✓;1/6 ✕") {
		t.Errorf("olena: %s", lines[1])
	}
	// A cell that a spreadsheet would run as a formula is made text.
	if !strings.Contains(lines[2], `;"'=HYPERLINK(""x"")";`) || !strings.HasSuffix(strings.TrimSpace(lines[2]), ";Відкрито;") && !strings.Contains(lines[2], ";Відкрито;") {
		t.Errorf("mriya: %s", lines[2])
	}
	if w := call(ts, adminTok, "GET", "/admin/study.csv", nil); w.Header().Get("Content-Disposition") != `attachment; filename="progress.csv"` {
		t.Errorf("the name of the file: %q", w.Header().Get("Content-Disposition"))
	}
}

func TestSpreadsheetFormulasAreDefused(t *testing.T) {
	for in, want := range map[string]string{"": "", "abc": "abc", "=1+1": "'=1+1", "+7": "'+7", "-1": "'-1", "@x": "'@x", "\tx": "'\tx", "\rx": "'\rx", "5/6": "5/6"} {
		if got := csvCell(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}
