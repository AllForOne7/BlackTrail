package web

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func previewTask() editor.Task {
	return editor.Task{ID: 5, TopicID: 2, Slug: "draft-one", Difficulty: 2, Status: editor.Draft, AuthorHandle: "iryna",
		Title:      learn.Text{UK: "Чернетка", EN: "Draft"},
		Body:       learn.Text{UK: "## Умова\n\n- пункт\n\n<script>alert(1)</script> [x](javascript:alert(1))"},
		Steps:      learn.Text{UK: "1. крок"},
		Connection: "nc 10.0.0.1 4444",
		Questions: []editor.Question{
			{ID: 11, Prompt: learn.Text{UK: "Який порт?"}, Points: 3, Format: "число", HasAnswer: true},
			{ID: 12, Prompt: learn.Text{UK: "Яка версія?"}, Points: 2},
		},
		Hints: []editor.Hint{{ID: 21, Text: learn.Text{UK: "Перша підказка"}}, {ID: 22, Text: learn.Text{UK: "Друга підказка"}}},
		Files: []editor.File{{ID: 31, Name: "dump.pcap", Size: 2048, Key: strings.Repeat("a", 32)}},
	}
}

func TestTaskPreviewIsReadOnlyAndLooksLikeTheStudentPage(t *testing.T) {
	fe := &fakeEditing{task: previewTask(), topics: []editor.Topic{{ID: 2, Slug: "net", Track: "attack", Title: learn.Text{UK: "Мережі"}, Status: editor.Published}}}
	ts := newEditorServer(fe)
	if w := call(ts, "", "GET", "/admin/tasks/5/preview", nil); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	if w := call(ts, studentTok, "GET", "/admin/tasks/5/preview", nil); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
	w := call(ts, authorTok, "GET", "/admin/tasks/5/preview", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Попередній перегляд", `href="/admin/tasks/5"`, "Чернетка", "Мережі", "<h2>Умова</h2>", "<li>пункт</li>", "Який порт?", "Яка версія?",
		"Перша підказка", "Друга підказка", "nc 10.0.0.1 4444", `href="/admin/tasks/5/files/31"`, "dump.pcap", "не опубліковано", "disabled"} {
		if !strings.Contains(body, want) && !strings.Contains(body, strings.ReplaceAll(want, "не опубліковано", "ще не опублікований")) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	// Nothing on the page sends an answer or opens a hint, and nothing leaks.
	for _, bad := range []string{`action="/tasks/`, `/answer"`, `/hint"`, "<script>alert", "javascript:", `name="answer"`, `href="/tasks/draft-one/files`} {
		if strings.Contains(body, bad) {
			t.Errorf("the preview contains %q", bad)
		}
	}
	if strings.Contains(body, "<form method=\"post\" action=\"/tasks") {
		t.Error("a form that posts to the site is on the preview")
	}
	if cc := w.Header().Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Errorf("cache: %q", cc)
	}
	if len(fe.saved) != 0 || len(fe.actions) != 0 {
		t.Errorf("a preview wrote something: %v %v", fe.saved, fe.actions)
	}
	// Somebody else's task, and one that does not exist: the same 404.
	for _, path := range []string{"/admin/tasks/6/preview", "/admin/tasks/0/preview", "/admin/tasks/x/preview", "/admin/tasks/-1/preview"} {
		if w := call(ts, authorTok, "GET", path, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// The preview is a page to read: there is nothing to post to it.
	if w := call(ts, authorTok, "POST", "/admin/tasks/5/preview", nil); w.Code == 200 {
		t.Errorf("post to a preview: %d", w.Code)
	}
}

func TestArticlePreview(t *testing.T) {
	fe := &fakeEditing{
		article: editor.Article{ID: 7, TopicID: 2, Slug: "a-draft", Status: editor.Draft, Title: learn.Text{EN: "Draft article"},
			Body:  learn.Text{EN: "## First\n\n![alt](img:4)\n\n<img src=x onerror=alert(1)>"},
			Tasks: []editor.TaskRef{{ID: 5, Title: learn.Text{UK: "Завдання"}, Status: editor.Draft}}},
		topics: []editor.Topic{{ID: 2, Slug: "net", Track: "defence", Title: learn.Text{UK: "Захист"}}},
	}
	ts := newEditorServer(fe)
	if w := call(ts, studentTok, "GET", "/admin/articles/7/preview", nil); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
	w := call(ts, authorTok, "GET", "/admin/articles/7/preview", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	body := w.Body.String()
	for _, want := range []string{"Попередній перегляд", `href="/admin/articles/7"`, "Draft article", "Захист", `href="/admin/tasks/5"`, "First", `href="#h1"`, "/admin/articles/7/images/4"} {
		if !strings.Contains(body, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	if strings.Contains(body, "<img src=x") || strings.Contains(body, "onerror=alert") && !strings.Contains(body, "&lt;img") {
		t.Error("raw HTML got through")
	}
	if len(fe.savedArticles) != 0 || len(fe.articleAct) != 0 {
		t.Error("a preview wrote something")
	}
	if w := call(ts, authorTok, "GET", "/admin/articles/8/preview", nil); w.Code != http.StatusNotFound {
		t.Errorf("foreign: %d", w.Code)
	}
}

func TestTaskFileForTheEditor(t *testing.T) {
	task := previewTask()
	fe := &fakeEditing{task: task}
	env := newUploadEnv(t, fe, nil)
	key, _, err := env.dir.Save(strings.NewReader("secret bytes"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	fe.task.Files[0].Key = key
	r := httptestRequest("GET", "/admin/tasks/5/files/31", authorTok)
	w := env.do(r)
	if w.Code != 200 || w.Body.String() != "secret bytes" {
		t.Fatalf("download: %d %q", w.Code, w.Body.String())
	}
	h := w.Header()
	if !strings.HasPrefix(h.Get("Content-Disposition"), "attachment") || h.Get("Content-Type") != "application/octet-stream" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("headers: %v", h)
	}
	for _, path := range []string{"/admin/tasks/5/files/99", "/admin/tasks/6/files/31", "/admin/tasks/5/files/x"} {
		if w := env.do(httptestRequest("GET", path, authorTok)); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	if w := env.do(httptestRequest("GET", "/admin/tasks/5/files/31", studentTok)); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
}

func TestTaskMarkdownPreviewSavesNothing(t *testing.T) {
	fe := &fakeEditing{task: previewTask(), topics: []editor.Topic{{ID: 2, Slug: "net", Track: "attack", Title: learn.Text{UK: "Мережі"}}}}
	ts := newEditorServer(fe)
	form := url.Values{"action": {"preview"}, "version": {"1"}, "slug": {"draft-one"}, "topic": {"2"}, "difficulty": {"2"},
		"title_uk": {"Нова назва"}, "body_uk": {"# Заголовок\n\n| a | b |\n|---|---|\n| 1 | 2 |\n\n```\ncode\n```\n\n[ok](https://example.org) <script>x</script> [bad](javascript:x)"},
		"body_en": {"English **bold**"}, "steps_uk": {"- один"},
		"q.0.id": {"11"}, "q.0.prompt_uk": {"Який порт?"}, "q.0.points": {"3"}, "q.0.answer": {"secret-answer"}}
	w := asAuthor(ts, "POST", "/admin/tasks/5", form)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	body := w.Body.String()
	for _, want := range []string{`id="preview"`, "<h2>Заголовок</h2>", "<table>", "<pre><code>", `href="https://example.org"`, "<strong>bold</strong>", "<li>один</li>", "Нова назва"} {
		if !strings.Contains(body, want) {
			t.Errorf("the preview lacks %q", want)
		}
	}
	if strings.Contains(body, "<script>x") || strings.Contains(body, `href="javascript`) {
		t.Error("unsafe markup in the preview")
	}
	if strings.Contains(body, "secret-answer") {
		t.Error("a typed answer was sent back")
	}
	if len(fe.saved) != 0 || len(fe.actions) != 0 {
		t.Errorf("a preview saved something: %v", fe.actions)
	}
	// A preview of somebody else's task is a 404 and does not render anything.
	if w := asAuthor(ts, "POST", "/admin/tasks/6", form); w.Code != http.StatusNotFound {
		t.Errorf("foreign: %d", w.Code)
	}
	// A new task can be previewed too.
	form.Set("version", "")
	if w := asAuthor(ts, "POST", "/admin/tasks", form); w.Code != 200 || !strings.Contains(w.Body.String(), `id="preview"`) {
		t.Errorf("new task: %d", w.Code)
	}
	if len(fe.saved) != 0 {
		t.Error("a new task was saved by a preview")
	}
	// An unknown action is still refused.
	form.Set("action", "explode")
	if w := asAuthor(ts, "POST", "/admin/tasks/5", form); w.Code != http.StatusBadRequest {
		t.Errorf("unknown action: %d", w.Code)
	}
}
