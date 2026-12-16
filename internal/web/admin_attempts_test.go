package web

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/attempts"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
)

type fakeStats struct {
	rep    attempts.Report
	filter attempts.Filter
	actor  attempts.Actor
}

func (f *fakeStats) Report(_ context.Context, a attempts.Actor, fl attempts.Filter) (attempts.Report, error) {
	if a.Role != "admin" && a.Role != "author" {
		return attempts.Report{}, attempts.ErrNotFound
	}
	f.filter, f.actor = fl, a
	out := f.rep
	out.Filter = fl
	out.Admin = a.Role == "admin"
	if fl.From.IsZero() {
		out.Filter.From, out.Filter.To = attempts.Period(time.Now(), fl.From, fl.To)
	}
	return out, nil
}

func newStatsServer(fs *fakeStats) *testServer {
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	h := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{}, Stats: fs})
	return &testServer{h: h, auth: fa}
}

func TestAttemptsPageAccessAndContent(t *testing.T) {
	last := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	fs := &fakeStats{rep: attempts.Report{
		Summary: attempts.Summary{Attempts: 7, Users: 3, Tasks: 1}, Total: 41, Page: 2, PageCount: 3,
		Rows:     []attempts.QuestionRow{{QuestionID: 1, Number: 2, Prompt: learn.Text{UK: "Яка <b>порт</b>?"}, TaskID: 5, TaskSlug: "t", TaskTitle: learn.Text{UK: "Завдання"}, Attempts: 7, Users: 3, Solves: 1, Last: last}},
		Days:     []attempts.Day{{Date: last, Attempts: 7, Users: 3}},
		TopUsers: []attempts.UserRow{{ID: 9, Handle: "olena", Attempts: 5, Questions: 2}},
		Tasks:    []attempts.TaskChoice{{ID: 5, Slug: "t", Title: learn.Text{UK: "Завдання"}}},
	}}
	ts := newStatsServer(fs)
	if w := call(ts, "", "GET", "/admin/attempts", nil); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	if w := call(ts, studentTok, "GET", "/admin/attempts", nil); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
	w := call(ts, adminTok, "GET", "/admin/attempts?task=5&user=olena&sort=users&page=2&from=2026-12-01&to=2026-12-10", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	f := fs.filter
	if f.TaskID != 5 || f.User != "olena" || f.Sort != "users" || f.Page != 2 || !f.From.Equal(time.Date(2026, 12, 1, 0, 0, 0, 0, localtime.Zone)) || !f.To.Equal(time.Date(2026, 12, 11, 0, 0, 0, 0, localtime.Zone)) {
		t.Errorf("filter: %+v", f)
	}
	body := w.Body.String()
	for _, want := range []string{"olena", `href="/admin/users/9"`, `href="/admin/tasks/5"`, "sort=attempts", "page=1", "page=3", "<rect", "aria-sort", "2.3", `value="2026-12-10"`} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, "<b>порт</b>") {
		t.Error("a question text is not escaped")
	}
	// An author: the same page without people.
	a := call(ts, authorTok, "GET", "/admin/attempts?user=olena", nil)
	if a.Code != 200 {
		t.Fatal(a.Code)
	}
	if fs.actor.Role != "author" || strings.Contains(a.Body.String(), `name="user"`) || strings.Contains(a.Body.String(), "/admin/users/9") {
		t.Error("an author sees a person")
	}
	// Garbage in the query is harmless.
	if w := call(ts, adminTok, "GET", "/admin/attempts?from=zzz&to=-&task=x&page=-5&sort=%00", nil); w.Code != 200 {
		t.Errorf("garbage: %d", w.Code)
	}
	// Empty state.
	fs.rep = attempts.Report{Page: 1, PageCount: 1}
	if b := call(ts, adminTok, "GET", "/admin/attempts", nil).Body.String(); !strings.Contains(b, "Помилок немає") {
		t.Error("empty state")
	}
	// Not wired: no page.
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	if w := do(t, bare, withSession(httptestRequest("GET", "/admin/attempts", ""), plainSessionCookie, adminTok)); w.Code != http.StatusNotFound {
		t.Errorf("not wired: %d", w.Code)
	}
}
