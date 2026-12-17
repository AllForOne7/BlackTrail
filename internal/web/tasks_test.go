package web

import (
	"context"
	"encoding/base64"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

type fakeLearn struct {
	article learn.ArticlePage
	track   learn.TrackPage
	topic   learn.TopicPage
	file    learn.File
	image   learn.Image
	catalog learn.Catalog
	filter  learn.Filter
	page    learn.Page
	verdict learn.Verdict
	board   learn.Board
	profile learn.Profile
	err     error
	hinted  []int64
	answers []string
	list    []learn.ListedArticle
	outcome learn.QuizOutcome
	handed  [][]int
}

func (f *fakeLearn) Articles(context.Context, int64) ([]learn.ListedArticle, error) {
	return f.list, f.err
}

func (f *fakeLearn) SubmitQuiz(_ context.Context, _ int64, _, _, _ string, answers []int) (learn.QuizOutcome, error) {
	f.handed = append(f.handed, answers)
	return f.outcome, f.err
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
		`value="100"`, "Середнє", "Відправити"} {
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
		if c.status == 200 {
			// A judged answer is shown after a redirect, so that a refresh does not send it again.
			if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/tasks/backup#answer" {
				t.Errorf("%s: %d %q, want a redirect to the task", c.name, w.Code, w.Header().Get("Location"))
			}
			if c.v.Kind != learn.Wrong && strings.Contains(decodedFlash(w), "BT{x}") {
				t.Errorf("%s: an accepted flag was left in a cookie", c.name)
			}
			w = followFlash(ts, w, "/tasks/backup")
			if again := taskGet(ts, "/tasks/backup", true); strings.Contains(again.Body.String(), c.want) {
				t.Errorf("%s: the result is shown again on a refresh", c.name)
			}
		}
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.want) {
			t.Errorf("%s: %d, wanted %d and %q", c.name, w.Code, c.status, c.want)
		}
		if c.headers != "" && w.Header().Get("Retry-After") != c.headers {
			t.Errorf("%s: Retry-After %q", c.name, w.Header().Get("Retry-After"))
		}
		if w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: the page of an answer must not be cached", c.name)
		}
		// The submitted text is never logged. It comes back only in the answer field,
		// to be corrected instead of typed again, and not at all once accepted.
		refused := c.v.Kind != learn.Correct && c.v.Kind != learn.Already
		want := 0
		if refused {
			want = 1
		}
		if n := strings.Count(w.Body.String(), "BT{x}"); n != want || refused && !strings.Contains(w.Body.String(), `value="BT{x}"`) {
			t.Errorf("%s: the answer is in the page %d times, want %d, in its field", c.name, n, want)
		}
		if strings.Contains(ts.logs.String(), "BT{x}") {
			t.Errorf("%s: the answer text reached the log", c.name)
		}
	}
}

// flashValue is the raw value of the cookie that a response leaves for the next page.
func flashValue(w *httptest.ResponseRecorder) string {
	for _, c := range w.Result().Cookies() {
		if c.Name == flashCookie && c.MaxAge >= 0 {
			return c.Value
		}
	}
	return ""
}

func decodedFlash(w *httptest.ResponseRecorder) string {
	raw, _ := base64.RawURLEncoding.DecodeString(flashValue(w))
	return string(raw)
}

// followFlash does what a browser does after the redirect: asks for the page and brings the cookie.
func followFlash(ts *testServer, w *httptest.ResponseRecorder, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest("GET", path, nil)
	withSession(r, plainSessionCookie, token)
	if v := flashValue(w); v != "" {
		r.AddCookie(&http.Cookie{Name: flashCookie, Value: v})
	}
	return ts.do(r)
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

func (f *fakeLearn) Article(_ context.Context, _ string, userID int64, _ string) (learn.ArticlePage, error) {
	pg := f.article
	pg.Guest = userID == 0
	return pg, f.err
}

func (f *fakeLearn) File(context.Context, string, int64) (learn.File, error) { return f.file, f.err }
func (f *fakeLearn) ArticleImage(context.Context, string, int64) (learn.Image, error) {
	return f.image, f.err
}

func fileServer(t *testing.T, fl *fakeLearn, content string) *testServer {
	t.Helper()
	dir := files.New(t.TempDir())
	key, _, err := dir.Save(strings.NewReader(content), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	fl.file.Key = key
	ts := newTestServer(false)
	ts.h = NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth, Learn: fl, Files: dir})
	ts.auth.signIn(token, "olena", "student")
	return ts
}

func TestDownloadIsAnAttachmentOfNoType(t *testing.T) {
	fl := &fakeLearn{file: learn.File{ID: 3, Name: "<img src=x onerror=1>.html"}}
	ts := fileServer(t, fl, "<script>alert(1)</script>")
	w := taskGet(ts, "/tasks/backup/files/3", true)
	if w.Code != http.StatusOK || w.Body.String() != "<script>alert(1)</script>" {
		t.Fatalf("%d %q", w.Code, w.Body.String())
	}
	h := w.Header()
	if h.Get("Content-Type") != "application/octet-stream" || h.Get("X-Content-Type-Options") != "nosniff" ||
		!strings.HasPrefix(h.Get("Content-Disposition"), "attachment;") || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") ||
		!strings.Contains(h.Get("Cache-Control"), "no-store") {
		t.Errorf("headers: %v", h)
	}
	// Even a hostile name cannot break out of the header.
	if strings.ContainsAny(h.Get("Content-Disposition"), "\r\n") {
		t.Error("the name must not split the header")
	}
}

func TestDownloadNeedsAnAccountAndAKnownFile(t *testing.T) {
	fl := &fakeLearn{file: learn.File{ID: 3, Name: "a.txt"}}
	ts := fileServer(t, fl, "data")
	if w := taskGet(ts, "/tasks/backup/files/3", false); w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") || w.Body.Len() > 0 && strings.Contains(w.Body.String(), "data") {
		t.Errorf("a guest: %d", w.Code)
	}
	for _, id := range []string{"0", "-1", "abc", "1e3", ""} {
		if w := taskGet(ts, "/tasks/backup/files/"+id, true); w.Code != http.StatusNotFound {
			t.Errorf("id %q: %d", id, w.Code)
		}
	}
	fl.err = learn.ErrNotFound
	if w := taskGet(ts, "/tasks/backup/files/3", true); w.Code != http.StatusNotFound {
		t.Errorf("a file of another or hidden task: %d", w.Code)
	}
}

func TestDownloadWithAMissingFileOnDiskIsOurError(t *testing.T) {
	fl := &fakeLearn{file: learn.File{ID: 3, Name: "a.txt", Key: strings.Repeat("a", 32)}}
	ts := newTestServer(false)
	ts.h = NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth, Learn: fl, Files: files.New(t.TempDir())})
	ts.auth.signIn(token, "olena", "student")
	if w := taskGet(ts, "/tasks/backup/files/3", true); w.Code != http.StatusInternalServerError {
		t.Errorf("%d", w.Code)
	}
}

func TestArticlePage(t *testing.T) {
	fl := &fakeLearn{article: learn.ArticlePage{Minutes: 4,
		Article: learn.Article{Slug: "robots", Title: learn.Text{UK: "Що розповідає robots.txt"}, TopicSlug: "paths", Track: "attack",
			TopicTitle: learn.Text{UK: "Приховані шляхи"},
			Body:       learn.Text{UK: "Вступ.\n\n## Як виглядає\n\nТекст.\n\n### Деталь\n\n<script>alert(1)</script>\n\n## Висновок"}},
		Tasks: []learn.CatalogTask{{Slug: "backup", Difficulty: 2, Title: learn.Text{UK: "Забута копія"}, Questions: 1, Solved: 1}}}}
	ts := learnServer(fl)
	guest := taskGet(ts, "/articles/robots", false)
	body := guest.Body.String()
	if guest.Code != http.StatusOK {
		t.Fatalf("%d", guest.Code)
	}
	for _, want := range []string{"4 хв читання", `<h2 id="h1">Як виглядає</h2>`, `<h3 id="h2">Деталь</h3>`, `href="#h1"`, `href="#h3"`, `href="/tasks/backup"`, "Зміст", "Забута копія"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "<script>alert") {
		t.Error("raw HTML of an article must be escaped")
	}
	if strings.Contains(body, "Розпочато") || strings.Contains(body, "Пройдено") {
		t.Error("a guest has no status")
	}
	if student := taskGet(ts, "/articles/robots", true).Body.String(); !strings.Contains(student, "Пройдено") {
		t.Error("a student sees the status of the linked task")
	}
	fl.err = learn.ErrNotFound
	if w := taskGet(ts, "/articles/nope", false); w.Code != http.StatusNotFound {
		t.Errorf("a missing article: %d", w.Code)
	}
}

func TestArticleHeadingIdsAreOurs(t *testing.T) {
	html, toc := renderDocument("## A {#evil}\n\n## B\n\n#### deep", true)
	if len(toc) != 2 || toc[0].ID != "h1" || toc[1].ID != "h2" || strings.Contains(html, "evil") && strings.Contains(html, `id="evil"`) {
		t.Errorf("%v %s", toc, html)
	}
	if _, toc := renderDocument("## A", false); toc != nil {
		t.Error("without ids there is no table of contents")
	}
}

func TestTaskPageShowsArticlesAndFiles(t *testing.T) {
	pg := samplePage()
	pg.Articles = []learn.ArticleRef{{Slug: "robots", Title: learn.Text{UK: "Що розповідає robots.txt"}, WordsUK: 450}}
	pg.Files = []learn.File{{ID: 9, Name: "headers.txt", Size: 2048}}
	ts := learnServer(&fakeLearn{page: pg})
	guest := taskGet(ts, "/tasks/backup", false).Body.String()
	if !strings.Contains(guest, "Спочатку прочитайте:") || !strings.Contains(guest, `href="/articles/robots"`) || !strings.Contains(guest, "3 хв") {
		t.Error("a guest reads the article link too")
	}
	if strings.Contains(guest, "headers.txt") {
		t.Error("a guest must not see the files")
	}
	user := taskGet(ts, "/tasks/backup", true).Body.String()
	if !strings.Contains(user, `href="/tasks/backup/files/9"`) || !strings.Contains(user, "headers.txt") || !strings.Contains(user, "2 КБ") {
		t.Error("a student sees the files with their size")
	}
}

func (f *fakeLearn) Track(_ context.Context, track string, userID int64) (learn.TrackPage, error) {
	pg := f.track
	pg.Track, pg.Guest = track, userID == 0
	return pg, f.err
}

func (f *fakeLearn) Topic(_ context.Context, _ string, userID int64) (learn.TopicPage, error) {
	pg := f.topic
	pg.Guest = userID == 0
	return pg, f.err
}

func sampleTopics() []learn.Topic {
	done := learn.CatalogTask{Slug: "first", Difficulty: 1, Points: 40, Title: learn.Text{UK: "Перший запит"}, Questions: 1, Solved: 1}
	todo := learn.CatalogTask{Slug: "second", Difficulty: 2, Points: 100, Title: learn.Text{UK: "Забута копія"}, Questions: 1}
	return []learn.Topic{
		{Slug: "web", Track: "attack", Title: learn.Text{UK: "Як працює веб"}, Description: learn.Text{UK: "Основи <b>HTTP</b>"}, Tasks: []learn.CatalogTask{done}},
		{Slug: "paths", Track: "attack", Title: learn.Text{UK: "Приховані шляхи"}, Tasks: []learn.CatalogTask{todo},
			Articles: []learn.TopicArticle{{TopicSlug: "paths", ArticleRef: learn.ArticleRef{Slug: "robots", Title: learn.Text{UK: "Що розповідає robots.txt"}, WordsUK: 450}}}},
	}
}

func TestTrackPage(t *testing.T) {
	ts := learnServer(&fakeLearn{track: learn.TrackPage{Topics: sampleTopics(), Done: 1, Total: 2, Now: "paths"}})
	student := taskGet(ts, "/tracks/attack", true)
	body := student.Body.String()
	if student.Code != http.StatusOK {
		t.Fatalf("%d", student.Code)
	}
	for _, want := range []string{"Атака: знайди слабке місце", "Пройдено 1 з 2 завдань", `href="/topics/web"`, `href="/topics/paths"`,
		`href="/tasks/first"`, `href="/articles/robots"`, `class="done"`, `class="now"`, "Пройдено", `aria-current="page"`, `href="/tracks/defence"`, "40 б."} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if strings.Contains(body, "<b>HTTP</b>") || !strings.Contains(body, "&lt;b&gt;HTTP&lt;/b&gt;") {
		t.Error("the description of a topic is plain text")
	}
	guest := taskGet(ts, "/tracks/attack", false).Body.String()
	if strings.Contains(guest, "<progress") || strings.Contains(guest, `class="done"`) || strings.Contains(guest, "state-done") {
		t.Error("a guest has no progress")
	}
	if !strings.Contains(guest, `href="/tasks/first"`) {
		t.Error("a guest still sees the tasks")
	}
}

func TestTrackPageEmptyUnknownAndFailing(t *testing.T) {
	fl := &fakeLearn{}
	ts := learnServer(fl)
	if w := taskGet(ts, "/tracks/defence", false); w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Тут поки порожньо") {
		t.Errorf("an empty track: %d", w.Code)
	}
	fl.err = learn.ErrNotFound
	if w := taskGet(ts, "/tracks/nope", false); w.Code != http.StatusNotFound {
		t.Errorf("unknown track: %d", w.Code)
	}
	fl.err = errors.New("db down")
	w := taskGet(ts, "/tracks/attack", false)
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "db down") || strings.Contains(w.Body.String(), "Тут поки порожньо") {
		t.Errorf("a failure is not an empty page: %d", w.Code)
	}
}

func TestTopicPage(t *testing.T) {
	tp := sampleTopics()[1]
	ts := learnServer(&fakeLearn{topic: learn.TopicPage{Topic: tp}})
	body := taskGet(ts, "/topics/paths", true).Body.String()
	for _, want := range []string{"Приховані шляхи", `href="/tracks/attack"`, `href="/tasks/second"`, `href="/articles/robots"`, "3 хв читання", "0 з 1 пройдено", "Завдання", "Прочитати"} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %q", want)
		}
	}
	if guest := taskGet(ts, "/topics/paths", false).Body.String(); strings.Contains(guest, "пройдено") || strings.Contains(guest, "<progress") {
		t.Error("a guest has no progress")
	}
	ts2 := learnServer(&fakeLearn{err: learn.ErrNotFound})
	if w := taskGet(ts2, "/topics/nope", false); w.Code != http.StatusNotFound {
		t.Errorf("%d", w.Code)
	}
	// A topic with nothing in it says so instead of showing empty boxes.
	empty := learnServer(&fakeLearn{topic: learn.TopicPage{Topic: learn.Topic{Slug: "x", Track: "defence", Title: learn.Text{EN: "Only English"}}}})
	b := taskGet(empty, "/topics/x", false).Body.String()
	if !strings.Contains(b, "У цій темі ще немає завдань.") || !strings.Contains(b, "У цій темі ще немає статей.") || !strings.Contains(b, "†") {
		t.Error("empty topic or the missing-translation mark")
	}
}

func TestHomeLinksToTheTracks(t *testing.T) {
	body := taskGet(learnServer(&fakeLearn{}), "/", false).Body.String()
	if !strings.Contains(body, `href="/tracks/attack"`) || !strings.Contains(body, `href="/tracks/defence"`) {
		t.Error("the home page must lead to both tracks")
	}
}

func (f *fakeLearn) Leaderboard(_ context.Context, viewer int64) (learn.Board, error) {
	b := f.board
	b.MyID = viewer
	return b, f.err
}

func (f *fakeLearn) ProfileOf(_ context.Context, handle string) (learn.Profile, error) {
	if f.err != nil {
		return learn.Profile{}, f.err
	}
	if handle != f.profile.Handle {
		return learn.Profile{}, learn.ErrNotFound
	}
	return f.profile, nil
}

func (f *fakeLearn) Me(context.Context, int64) (learn.Profile, error) { return f.profile, f.err }
