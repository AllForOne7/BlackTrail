package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

type fakeLearn struct {
	catalog learn.Catalog
	filter  learn.Filter
	page    learn.Page
	verdict learn.Verdict
	err     error
	hinted  []int64
	answers []string
}

func (f *fakeLearn) Page(_ context.Context, slug string, userID int64) (learn.Page, error) {
	if f.err != nil {
		return learn.Page{}, f.err
	}
	pg := f.page
	pg.Guest = userID == 0
	if pg.Guest {
		pg.Task.Connection = "" // the real service does the same
	}
	return pg, nil
}

func (f *fakeLearn) Answer(_ context.Context, _ int64, _ string, qid int64, answer string) (learn.Verdict, error) {
	f.answers = append(f.answers, answer)
	v := f.verdict
	v.QuestionID = qid
	return v, f.err
}

func (f *fakeLearn) OpenHint(_ context.Context, _ int64, _ string, id int64) error {
	f.hinted = append(f.hinted, id)
	return f.err
}

func samplePage() learn.Page {
	return learn.Page{
		Task: learn.Task{ID: 1, Slug: "backup", Difficulty: 2, Track: "attack", Connection: "http://lab.example.test:8080",
			Title:      learn.Text{UK: "Забута копія", EN: "The forgotten backup"},
			Body:       learn.Text{UK: "# Заголовок\n\nУмова **задачі**.", EN: "Condition."},
			TopicTitle: learn.Text{UK: "Приховані шляхи", EN: "Hidden paths"}},
		Questions: []learn.QuestionView{
			{Question: learn.Question{ID: 10, Points: 40, Prompt: learn.Text{UK: "Який каталог?"}, FormatHint: "/x/"}},
			{Question: learn.Question{ID: 11, Points: 60, Prompt: learn.Text{UK: "Який прапор?"}}},
		},
		HintCount: 2, NextHint: 100, Total: 100,
		Next: &learn.Link{Slug: "open-dir", Title: learn.Text{UK: "Відкритий каталог"}},
	}
}

func learnServer(fl *fakeLearn) *testServer {
	ts := newTestServer(false)
	ts.h = NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth, Learn: fl})
	ts.auth.signIn(token, "olena", "student")
	return ts
}

func taskGet(ts *testServer, path string, signedIn bool) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	if signedIn {
		withSession(r, plainSessionCookie, token)
	}
	return ts.do(r)
}

func taskPost(ts *testServer, path string, form url.Values, signedIn bool) *httptest.ResponseRecorder {
	r := sameOrigin(httptest.NewRequest("POST", path, strings.NewReader(form.Encode())))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if signedIn {
		withSession(r, plainSessionCookie, token)
	}
	return ts.do(r)
}

func TestGuestReadsTheConditionButGetsNothingElse(t *testing.T) {
	ts := learnServer(&fakeLearn{page: samplePage()})
	w := taskGet(ts, "/tasks/backup", false)
	body := w.Body.String()
	if w.Code != http.StatusOK {
		t.Fatalf("status %d", w.Code)
	}
	if !strings.Contains(body, "Умова <strong>задачі</strong>") {
		t.Error("the condition must be shown to a guest")
	}
	for _, leak := range []string{"lab.example.test", `name="answer"`, "Підказки"} {
		if strings.Contains(body, leak) {
			t.Errorf("a guest must not see %q", leak)
		}
	}
	if !strings.Contains(body, "/login?next=%2Ftasks%2Fbackup") {
		t.Error("the sign-in link must lead back to the task")
	}
}

func TestSignedInSeesTheWholePage(t *testing.T) {
	ts := learnServer(&fakeLearn{page: samplePage()})
	body := taskGet(ts, "/tasks/backup", true).Body.String()
	for _, want := range []string{"lab.example.test:8080", `name="answer"`, "Питання 1", "40 балів", "Відкрити підказку (залишилось 2)",
		`value="100"`, "Відкритий каталог", "Середнє"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	// Headings of the condition move below the page heading.
	if strings.Contains(body, "<h1>Заголовок") || !strings.Contains(body, "<h2>Заголовок</h2>") {
		t.Error("a first-level heading of the condition must become second-level")
	}
}

func TestEnglishFallbackIsMarked(t *testing.T) {
	pg := samplePage()
	pg.Task.Body = learn.Text{EN: "Only English."}
	ts := learnServer(&fakeLearn{page: pg})
	r := httptest.NewRequest("GET", "/tasks/backup", nil)
	r.AddCookie(&http.Cookie{Name: langCookie, Value: "uk"})
	body := ts.do(r).Body.String()
	if !strings.Contains(body, "Only English.") || !strings.Contains(body, "† ") {
		t.Error("a missing translation must show the other language with a mark")
	}
}

func TestMissingTaskIs404(t *testing.T) {
	ts := learnServer(&fakeLearn{err: learn.ErrNotFound})
	if w := taskGet(ts, "/tasks/nope", true); w.Code != http.StatusNotFound {
		t.Errorf("status %d", w.Code)
	}
}

func TestAnswerNeedsAnAccount(t *testing.T) {
	fl := &fakeLearn{page: samplePage()}
	ts := learnServer(fl)
	w := taskPost(ts, "/tasks/backup/answer", url.Values{"question": {"10"}, "answer": {"x"}}, false)
	if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") || len(fl.answers) != 0 {
		t.Errorf("a guest must be sent to sign in: %d %q", w.Code, w.Header().Get("Location"))
	}
	w = taskPost(ts, "/tasks/backup/hint", url.Values{"hint": {"100"}}, false)
	if w.Code != http.StatusSeeOther || len(fl.hinted) != 0 {
		t.Errorf("hint without an account: %d", w.Code)
	}
}

func TestAnswerResultStaysOnThePage(t *testing.T) {
	for _, c := range []struct {
		name    string
		v       learn.Verdict
		status  int
		want    string
		headers string
	}{
		{"wrong", learn.Verdict{Kind: learn.Wrong}, 200, "Не та відповідь", ""},
		{"correct", learn.Verdict{Kind: learn.Correct, Points: 40}, 200, "Зараховано: +40 балів.", ""},
		{"already", learn.Verdict{Kind: learn.Already, SolvedAt: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC)}, 200, "14.12.2026", ""},
		{"empty", learn.Verdict{Kind: learn.Empty}, 422, "Введіть відповідь", ""},
		{"limited", learn.Verdict{Kind: learn.Limited, RetryAfter: 38 * time.Second}, 429, "Наступна через 38 с", "38"},
	} {
		fl := &fakeLearn{page: samplePage(), verdict: c.v}
		ts := learnServer(fl)
		w := taskPost(ts, "/tasks/backup/answer", url.Values{"question": {"10"}, "answer": {"BT{x}"}}, true)
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d, wanted %d and %q", c.name, w.Code, c.status, c.want)
		}
		if c.headers != "" && w.Header().Get("Retry-After") != c.headers {
			t.Errorf("%s: Retry-After %q", c.name, w.Header().Get("Retry-After"))
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the page of an answer must not be cached", c.name)
		}
		// The submitted text is not echoed back and not logged.
		if strings.Contains(w.Body.String(), "BT{x}") || strings.Contains(ts.logs.String(), "BT{x}") {
			t.Errorf("%s: the answer text leaked", c.name)
		}
	}
}

func TestAnswerRejectsBadInput(t *testing.T) {
	ts := learnServer(&fakeLearn{page: samplePage()})
	for _, q := range []string{"", "abc", "-1", "0", "1e3"} {
		if w := taskPost(ts, "/tasks/backup/answer", url.Values{"question": {q}, "answer": {"x"}}, true); w.Code != http.StatusNotFound {
			t.Errorf("question %q: %d", q, w.Code)
		}
	}
	ts = learnServer(&fakeLearn{err: learn.ErrNotFound})
	if w := taskPost(ts, "/tasks/other/answer", url.Values{"question": {"10"}, "answer": {"x"}}, true); w.Code != http.StatusNotFound {
		t.Errorf("a question of another task: %d", w.Code)
	}
}

func TestCrossOriginAnswerIsRefused(t *testing.T) {
	fl := &fakeLearn{page: samplePage()}
	ts := learnServer(fl)
	r := httptest.NewRequest("POST", "/tasks/backup/answer", strings.NewReader("question=10&answer=x"))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	withSession(r, plainSessionCookie, token)
	if w := ts.do(r); w.Code != http.StatusForbidden || len(fl.answers) != 0 {
		t.Errorf("a cross-site answer: %d", w.Code)
	}
}

func TestOpenHintRedirectsBack(t *testing.T) {
	fl := &fakeLearn{page: samplePage()}
	ts := learnServer(fl)
	w := taskPost(ts, "/tasks/backup/hint", url.Values{"hint": {"100"}}, true)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/tasks/backup#hints" || len(fl.hinted) != 1 || fl.hinted[0] != 100 {
		t.Errorf("hint: %d %q %v", w.Code, w.Header().Get("Location"), fl.hinted)
	}
}

func TestMarkdownIsSafe(t *testing.T) {
	for _, c := range []struct{ in, banned string }{
		{"<script>alert(1)</script>", "<script"},
		{"<img src=x onerror=alert(1)>", "<img"},
		{"[x](javascript:alert(1))", "javascript:"},
		{"[x](JaVaScRiPt:alert(1))", "javascript:"},
		{"[x](data:text/html;base64,PHNjcmlwdD4=)", "data:text"},
		{"![x](vbscript:evil)", "vbscript:"},
		{"<iframe src=//evil></iframe>", "<iframe"},
		{"<a href=\"x\" onclick=\"y\">z</a>", "onclick"},
	} {
		if out := renderMarkdown(c.in); strings.Contains(strings.ToLower(out), c.banned) {
			t.Errorf("%q came out as %q", c.in, out)
		}
	}
	if out := renderMarkdown("# One\n\n## Two\n\n###### Six"); !strings.Contains(out, "<h2>One</h2>") || !strings.Contains(out, "<h2>Two</h2>") || !strings.Contains(out, "<h6>Six</h6>") {
		t.Errorf("headings: %q", out)
	}
	if renderMarkdown("") != "" {
		t.Error("empty in, empty out")
	}
}

func (f *fakeLearn) Catalog(_ context.Context, userID int64, flt learn.Filter) (learn.Catalog, error) {
	f.filter = flt
	c := f.catalog
	c.Guest = userID == 0
	return c, f.err
}

func sampleCatalog() learn.Catalog {
	return learn.Catalog{Total: 2, Items: []learn.CatalogTask{
		{Slug: "backup", Track: "attack", TopicSlug: "paths", Difficulty: 2, Points: 100, Questions: 2, Solved: 1, Earned: 40,
			Title: learn.Text{UK: "Забута копія", EN: "Forgotten backup"}, Summary: learn.Text{UK: "Старий сайт прибрали."},
			TopicTitle: learn.Text{UK: "Приховані шляхи"}},
		{Slug: "logs", Track: "defence", TopicSlug: "logs", Difficulty: 1, Points: 40, Questions: 1, Solved: 1, Earned: 40,
			Title: learn.Text{EN: "Who knocked"}, TopicTitle: learn.Text{UK: "Читання логів"}},
	}, Topics: []learn.TopicOption{{Slug: "paths", Title: learn.Text{UK: "Приховані шляхи"}}, {Slug: "logs", Title: learn.Text{UK: "Читання логів"}}}}
}

func TestCatalogPageForGuestAndStudent(t *testing.T) {
	fl := &fakeLearn{catalog: sampleCatalog()}
	ts := learnServer(fl)
	guest := taskGet(ts, "/tasks", false)
	body := guest.Body.String()
	if guest.Code != http.StatusOK || !strings.Contains(body, `href="/tasks/backup"`) || !strings.Contains(body, "Показано 2 з 2") {
		t.Fatalf("guest catalog: %d", guest.Code)
	}
	for _, shown := range []string{"Забута копія", "Старий сайт прибрали.", "100 б.", "Середнє"} {
		if !strings.Contains(body, shown) {
			t.Errorf("a card must show %q", shown)
		}
	}
	// A guest has no status: no filter and no chip.
	if strings.Contains(body, `name="status"`) || strings.Contains(body, "Розпочаті") || strings.Contains(body, "Пройдені") {
		t.Error("a guest must not see statuses")
	}
	// A card in another language than the page is marked.
	if !strings.Contains(body, "† ") {
		t.Error("a missing translation must be marked")
	}
	if !strings.Contains(body, `href="/tasks"`) {
		t.Error("the header must lead to the catalog")
	}
	student := taskGet(ts, "/tasks", true).Body.String()
	if !strings.Contains(student, `name="status"`) || !strings.Contains(student, "Розпочато") {
		t.Error("a student must see statuses")
	}
}

func TestCatalogReadsTheFilterFromTheAddress(t *testing.T) {
	fl := &fakeLearn{catalog: sampleCatalog()}
	ts := learnServer(fl)
	taskGet(ts, "/tasks?q=copy&track=attack&track=defence&diff=2&diff=x&status=done&topic=paths&sort=points", true)
	want := learn.Filter{Query: "copy", Tracks: []string{"attack", "defence"}, Diffs: []int{2}, Statuses: []string{"done"}, Topic: "paths", Sort: "points"}
	if !reflect.DeepEqual(fl.filter, want) {
		t.Errorf("filter %+v, want %+v", fl.filter, want)
	}
}

func TestCatalogEscapesTheSearchText(t *testing.T) {
	c := sampleCatalog()
	c.Filter.Query = `"><script>alert(1)</script>`
	ts := learnServer(&fakeLearn{catalog: c})
	body := taskGet(ts, "/tasks?q=x", false).Body.String()
	if strings.Contains(body, "<script>alert") {
		t.Error("the search text must be escaped")
	}
}

func TestCatalogEmptyStates(t *testing.T) {
	ts := learnServer(&fakeLearn{catalog: learn.Catalog{}})
	if body := taskGet(ts, "/tasks", false).Body.String(); !strings.Contains(body, "Завдань ще немає") {
		t.Error("an empty platform must say so")
	}
	ts = learnServer(&fakeLearn{catalog: learn.Catalog{Total: 3, Filter: learn.Filter{Query: "zzz"}}})
	body := taskGet(ts, "/tasks?q=zzz", false).Body.String()
	if !strings.Contains(body, "Нічого не знайдено") || !strings.Contains(body, "Скинути фільтри") || !strings.Contains(body, "Показано 0 з 3") {
		t.Error("no match must offer to clear the filters")
	}
}

func TestCatalogFailureIsAnErrorPage(t *testing.T) {
	ts := learnServer(&fakeLearn{err: errors.New("db down")})
	if w := taskGet(ts, "/tasks", false); w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "db down") {
		t.Errorf("%d", w.Code)
	}
}

func TestHomeLeadsToTheCatalog(t *testing.T) {
	ts := learnServer(&fakeLearn{})
	if body := taskGet(ts, "/", false).Body.String(); !strings.Contains(body, `href="/tasks"`) {
		t.Error("the home page must lead to the tasks")
	}
}
