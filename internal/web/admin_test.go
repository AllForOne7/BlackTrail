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

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// fakeEditing records what the pages ask for and answers with what a test sets.
type fakeEditing struct {
	task    editor.Task
	topics  []editor.Topic
	saveErr error
	saved   []editor.Task
	actions []string
	actor   editor.Actor
	moved   int

	addErr        error
	added         []string // names given to AddTaskFile
	removed       []int64
	imageKey      string
	article       editor.Article
	linkable      []editor.TaskRef
	savedArticles []editor.Article
	articleAct    []string
}

func (f *fakeEditing) Overview(context.Context, editor.Actor) (editor.Overview, error) {
	return editor.Overview{TasksDraft: 1, Attention: []editor.Note{{Key: "ed.note.noen", N: 2}}}, nil
}
func (f *fakeEditing) Topics(context.Context, editor.Actor) ([]editor.Topic, error) {
	return f.topics, nil
}
func (f *fakeEditing) TopicOptions(context.Context, editor.Actor) ([]editor.Topic, error) {
	return f.topics, nil
}
func (f *fakeEditing) Topic(_ context.Context, _ editor.Actor, id int64) (editor.Topic, error) {
	for _, t := range f.topics {
		if t.ID == id {
			return t, nil
		}
	}
	return editor.Topic{}, editor.ErrNotFound
}
func (f *fakeEditing) SaveTopic(_ context.Context, _ editor.Actor, t editor.Topic, _ time.Time) (editor.Topic, error) {
	t.ID = 9
	return t, f.saveErr
}
func (f *fakeEditing) MoveTopic(_ context.Context, _ editor.Actor, _ int64, delta int) error {
	f.moved = delta
	return nil
}
func (f *fakeEditing) Tasks(_ context.Context, a editor.Actor, fl editor.TaskFilter) (editor.TaskList, error) {
	f.actor = a
	return editor.TaskList{Filter: fl, Page: 1, PageCount: 1}, nil
}
func (f *fakeEditing) Task(_ context.Context, a editor.Actor, id int64) (editor.Task, error) {
	f.actor = a
	if f.task.ID != id {
		return editor.Task{}, editor.ErrNotFound
	}
	return f.task, nil
}
func (f *fakeEditing) SaveTask(_ context.Context, a editor.Actor, t editor.Task, _ time.Time, action string) (editor.Task, error) {
	f.actor = a
	rec := t
	rec.Questions = append([]editor.Question(nil), t.Questions...) // the page clears the typed answers after this call
	f.saved = append(f.saved, rec)
	f.actions = append(f.actions, action)
	if f.saveErr != nil {
		return editor.Task{}, f.saveErr
	}
	t.ID = 5
	return t, nil
}

func newEditorServer(fe *fakeEditing) *testServer {
	fa := newFakeAuth()
	fa.signIn("student-token-"+strings.Repeat("s", 28), "stu", "student")
	fa.signIn("author-token-"+strings.Repeat("a", 29), "iryna", "author")
	fa.signIn("admin-token-"+strings.Repeat("d", 30), "boss", "admin")
	h := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: fe})
	return &testServer{h: h, auth: fa}
}

var (
	studentTok = "student-token-" + strings.Repeat("s", 28)
	authorTok  = "author-token-" + strings.Repeat("a", 29)
	adminTok   = "admin-token-" + strings.Repeat("d", 30)
)

func asAuthor(ts *testServer, method, path string, form url.Values) *httptest.ResponseRecorder {
	var r *http.Request
	if method == "POST" {
		r = httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("Sec-Fetch-Site", "same-origin")
	} else {
		r = httptest.NewRequest(method, path, nil)
	}
	return ts.do(withSession(r, plainSessionCookie, authorTok))
}

func TestEditorPagesNeedAnAuthor(t *testing.T) {
	ts := newEditorServer(&fakeEditing{})
	for _, path := range []string{"/admin", "/admin/topics", "/admin/tasks", "/admin/tasks/new", "/admin/topics/new"} {
		if w := ts.do(httptest.NewRequest("GET", path, nil)); w.Code != http.StatusSeeOther {
			t.Errorf("%s as a guest: %d", path, w.Code)
		}
		if w := ts.do(withSession(httptest.NewRequest("GET", path, nil), plainSessionCookie, studentTok)); w.Code != http.StatusForbidden {
			t.Errorf("%s as a student: %d", path, w.Code)
		}
		if w := asAuthor(ts, "GET", path, nil); w.Code != http.StatusOK {
			t.Errorf("%s as an author: %d", path, w.Code)
		}
	}
	// A student cannot send a form either.
	r := httptest.NewRequest("POST", "/admin/tasks", strings.NewReader("action=save"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if w := ts.do(withSession(r, plainSessionCookie, studentTok)); w.Code != http.StatusForbidden {
		t.Errorf("a student posting a task: %d", w.Code)
	}
}

func TestTaskFormNeverShowsAStoredAnswer(t *testing.T) {
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Difficulty: 2, Status: "draft", AuthorID: 7,
		Title: learn.Text{UK: "Завдання"}, Questions: []editor.Question{{ID: 11, Prompt: learn.Text{UK: "Питання"}, Points: 10, HasAnswer: true}}}}
	ts := newEditorServer(fe)
	w := asAuthor(ts, "GET", "/admin/tasks/3", nil)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Відповідь збережено") || !strings.Contains(body, "Замінити відповідь") {
		t.Fatalf("a stored answer must be reported as saved: %d", w.Code)
	}
	if strings.Contains(body, `name="q.0.answer"`) && !strings.Contains(body, `<details class="replace">`) {
		t.Error("the answer field must be behind the replace button")
	}

	// A mistake in the form shows it again, and the typed answer is not echoed back.
	fe.saveErr = &editor.ValidationError{Fields: editor.Problems{"title": "ed.err.title"}}
	w = asAuthor(ts, "POST", "/admin/tasks/3", url.Values{
		"action": {"publish"}, "version": {"1"}, "topic": {"1"}, "difficulty": {"2"},
		"q.0.id": {"11"}, "q.0.prompt_uk": {"Питання"}, "q.0.points": {"10"}, "q.0.answer": {"TOP-SECRET-FLAG"},
	})
	if w.Code != http.StatusUnprocessableEntity || strings.Contains(w.Body.String(), "TOP-SECRET-FLAG") {
		t.Fatalf("a rejected form: %d, the answer must not come back", w.Code)
	}
	if !strings.Contains(w.Body.String(), "Потрібна назва") {
		t.Error("the problem must be shown at its field")
	}
	if got := fe.saved[len(fe.saved)-1].Questions[0].NewAnswer; got != "TOP-SECRET-FLAG" {
		t.Errorf("the answer must reach the rules: %q", got)
	}
}

func TestTaskFormShowsAnswersToAdministrators(t *testing.T) {
	stored := editor.Question{ID: 11, Prompt: learn.Text{UK: "Питання"}, Points: 10, HasAnswer: true}
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Difficulty: 2, Status: "draft", AuthorID: 7,
		Title: learn.Text{UK: "Завдання"}, Questions: []editor.Question{stored}}}
	ts := newEditorServer(fe)

	body := call(ts, adminTok, "GET", "/admin/tasks/3", nil).Body.String()
	if !strings.Contains(body, "Переглянути не можна") && !strings.Contains(body, "переглянути не можна") {
		t.Error("an answer without a readable copy must say so")
	}

	fe.task.Questions[0].Answer = "ICE{shown}"
	body = call(ts, adminTok, "GET", "/admin/tasks/3", nil).Body.String()
	if !strings.Contains(body, "Показати відповідь") || !strings.Contains(body, "ICE{shown}") {
		t.Error("an administrator must be able to see the answer")
	}

	// The service leaves Answer empty for an author; the page then says why.
	fe.task.Questions[0].Answer = ""
	body = asAuthor(ts, "GET", "/admin/tasks/3", nil).Body.String()
	if !strings.Contains(body, "лише адміністратори") || strings.Contains(body, "Показати відповідь") {
		t.Error("an author must not be offered the answer")
	}
}

func TestTaskFormParsing(t *testing.T) {
	fe := &fakeEditing{}
	ts := newEditorServer(fe)
	w := asAuthor(ts, "POST", "/admin/tasks", url.Values{
		"action": {"save"}, "title_uk": {"Нове"}, "topic": {"4"}, "difficulty": {"3"},
		"q.0.id": {"0"}, "q.0.prompt_uk": {"Питання"}, "q.0.points": {"25"}, "q.0.answer": {"a"},
		"q.1.id": {"0"}, "q.1.prompt_uk": {""}, "q.1.points": {""}, // the empty row of the form
		"h.0.id": {"0"}, "h.0.text_uk": {"Підказка"},
		"h.1.id": {"0"}, "h.1.text_uk": {" "},
	})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/tasks/5?done=saved" {
		t.Fatalf("create: %d %q", w.Code, w.Header().Get("Location"))
	}
	got := fe.saved[0]
	if got.ID != 0 || got.TopicID != 4 || got.Difficulty != 3 || len(got.Questions) != 1 || got.Questions[0].Points != 25 || len(got.Hints) != 1 {
		t.Errorf("parsed: %+v", got)
	}
	if fe.actor.Handle != "iryna" || fe.actor.Role != "author" {
		t.Errorf("the actor comes from the session: %+v", fe.actor)
	}
	// Unknown actions and absurd indexes are refused before the rules see them.
	for _, form := range []url.Values{{"action": {"explode"}}, {"action": {"save"}, "q.99999.prompt_uk": {"x"}}} {
		if w := asAuthor(ts, "POST", "/admin/tasks", form); w.Code != http.StatusBadRequest {
			t.Errorf("%v: %d", form, w.Code)
		}
	}
}

func TestEditorErrorsAndFlash(t *testing.T) {
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Status: "published", Solvers: 4, Title: learn.Text{UK: "Т"}}}
	ts := newEditorServer(fe)
	if w := asAuthor(ts, "GET", "/admin/tasks/99", nil); w.Code != http.StatusNotFound {
		t.Errorf("a task of somebody else: %d", w.Code)
	}
	if w := asAuthor(ts, "GET", "/admin/tasks/abc", nil); w.Code != http.StatusNotFound {
		t.Errorf("a bad id: %d", w.Code)
	}
	w := asAuthor(ts, "GET", "/admin/tasks/3?done=published", nil)
	if !strings.Contains(w.Body.String(), "Опубліковано.") || !strings.Contains(w.Body.String(), "уже розв’язали") && !strings.Contains(w.Body.String(), "розв’язали") {
		t.Errorf("flash or the note about solvers is missing")
	}
	// Only known words make a message: the address cannot inject text.
	if w := asAuthor(ts, "GET", "/admin/tasks/3?done=<script>", nil); strings.Contains(w.Body.String(), "<script>") {
		t.Error("done must not be echoed")
	}
	fe.saveErr = editor.ErrConflict
	w = asAuthor(ts, "POST", "/admin/tasks/3", url.Values{"action": {"save"}, "version": {"1"}})
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Хтось змінив") {
		t.Errorf("conflict: %d", w.Code)
	}
	fe.saveErr = editor.ErrBusy
	if w = asAuthor(ts, "POST", "/admin/tasks/3", url.Values{"action": {"delete"}, "version": {"1"}}); !strings.Contains(w.Body.String(), "не можна видалити") {
		t.Errorf("busy: %d", w.Code)
	}
	// Moving a topic maps the button to a step.
	fe.topics = []editor.Topic{{ID: 2, Track: "attack", Slug: "a", Title: learn.Text{UK: "А"}}}
	if w = asAuthor(ts, "POST", "/admin/topics/2/move", url.Values{"dir": {"down"}}); w.Code != http.StatusSeeOther || fe.moved != 1 {
		t.Errorf("move: %d %d", w.Code, fe.moved)
	}
	// The editor is not there when nothing serves it.
	bare := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth})
	if w := do(t, bare, withSession(httptest.NewRequest("GET", "/admin", nil), plainSessionCookie, adminTok)); w.Code != http.StatusNotFound {
		t.Errorf("without an editor: %d", w.Code)
	}
}

func TestEditorPageHasNoInlineScriptsOrStyles(t *testing.T) {
	ts := newEditorServer(&fakeEditing{task: editor.Task{ID: 3, Status: "draft", Title: learn.Text{UK: "Т"}}})
	for _, path := range []string{"/admin", "/admin/tasks/3", "/admin/topics"} {
		body := asAuthor(ts, "GET", path, nil).Body.String()
		if strings.Contains(body, "<script>") || strings.Contains(body, " style=") || strings.Contains(body, "onclick=") {
			t.Errorf("%s has inline code or styles, which the policy forbids", path)
		}
	}
}

func httptest_get(path string) *http.Request { return httptest.NewRequest("GET", path, nil) }
