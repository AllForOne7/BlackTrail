package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/study"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

func quizArticle() *fakeLearn {
	quiz := []learn.QuizQuestion{
		{Prompt: "Перше?", Options: []string{"так", "ні"}, Correct: 0, Note: "Тому."},
		{Prompt: "Друге?", Options: []string{"a", "<b>"}, Correct: 1},
	}
	return &fakeLearn{article: learn.ArticlePage{
		Article: learn.Article{ID: 1, Slug: "nets", Title: learn.Text{UK: "Мережі"}, Body: learn.Text{UK: "Текст."}},
		Minutes: 1, Quiz: quiz, QuizVersion: "v1",
	}}
}

func TestArticleShowsItsTest(t *testing.T) {
	ts := learnServer(quizArticle())
	w := taskGet(ts, "/articles/nets", true)
	body := w.Body.String()
	if w.Code != http.StatusOK || !strings.Contains(body, `action="/articles/nets/quiz#quiz"`) || !strings.Contains(body, `name="q1"`) ||
		!strings.Contains(body, "&lt;b&gt;") || strings.Contains(body, "Тому.") {
		t.Fatalf("%d %s", w.Code, body)
	}
	// A guest is invited to sign in and is not given the questions.
	body = taskGet(ts, "/articles/nets", false).Body.String()
	if strings.Contains(body, `name="q0"`) || !strings.Contains(body, "Увійдіть, щоб пройти тест") {
		t.Fatalf("guest: %s", body)
	}
}

func TestHandingInATest(t *testing.T) {
	fl := quizArticle()
	fl.outcome = learn.QuizOutcome{Kind: learn.QuizMarked, Chosen: []int{0, 0}, Right: []bool{true, false}, Correct: 1, Total: 2}
	ts := learnServer(fl)
	form := url.Values{"version": {"v1"}, "q0": {"0"}, "q1": {"0"}}
	w := taskPost(ts, "/articles/nets/quiz", form, true)
	// The result is shown after a redirect: a refresh must not hand the test in again.
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/articles/nets#quiz" || len(fl.handed) != 1 {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	w = followFlash(ts, w, "/articles/nets")
	body := w.Body.String()
	// A test that was not passed gives the count and nothing else: no marks, no explanations.
	if w.Code != http.StatusOK || !strings.Contains(body, "Результат: 1 з 2.") || strings.Contains(body, "quiz-wrong") || strings.Contains(body, "quiz-right") || strings.Contains(body, "Тому.") {
		t.Fatalf("%d %s", w.Code, body)
	}
	if len(fl.handed) != 1 || fl.handed[0][0] != 0 || fl.handed[0][2] != -1 {
		t.Fatalf("answers: %v", fl.handed)
	}
	// The language switch must not come back to the address that only takes a form.
	if !strings.Contains(body, `name="next" value="/articles/nets"`) {
		t.Fatalf("next: %s", body)
	}
	fl.outcome = learn.QuizOutcome{Kind: learn.QuizStale}
	if w := taskPost(ts, "/articles/nets/quiz", form, true); w.Code != http.StatusConflict {
		t.Fatalf("stale: %d", w.Code)
	}
	if w := taskPost(ts, "/articles/nets/quiz", form, false); w.Code == http.StatusOK || len(fl.handed) != 2 {
		t.Fatalf("guest: %d, handed %d", w.Code, len(fl.handed))
	}
}

// A passed test shows where the mistakes were and why.
func TestAPassedTestIsReviewed(t *testing.T) {
	fl := quizArticle()
	fl.outcome = learn.QuizOutcome{Kind: learn.QuizMarked, Chosen: []int{0, 1}, Right: []bool{true, true}, Correct: 2, Total: 2, Passed: true}
	ts := learnServer(fl)
	w := taskPost(ts, "/articles/nets/quiz", url.Values{"version": {"v1"}, "q0": {"0"}, "q1": {"1"}}, true)
	w = followFlash(ts, w, "/articles/nets")
	if again := taskGet(ts, "/articles/nets", true).Body.String(); strings.Contains(again, "quiz-right") || strings.Contains(again, "Результат:") {
		t.Error("the result is shown again on a refresh")
	}
	if body := w.Body.String(); w.Code != http.StatusOK || !strings.Contains(body, "quiz-right") || !strings.Contains(body, "Тому.") {
		t.Fatalf("%d %s", w.Code, body)
	}
}

func TestListOfArticles(t *testing.T) {
	fl := &fakeLearn{list: []learn.ListedArticle{
		{Slug: "nets", Title: learn.Text{UK: "Мережі"}, TopicSlug: "basics", TopicTitle: learn.Text{UK: "Основи"}, HasQuiz: true, Opened: true, Best: 83},
		{Slug: "linux", Title: learn.Text{UK: "Лінукс"}, TopicSlug: "basics", Best: 50},
	}}
	ts := learnServer(fl)
	body := taskGet(ts, "/articles", true).Body.String()
	if !strings.Contains(body, `href="/articles/nets"`) || !strings.Contains(body, "Засвоєно") || !strings.Contains(body, "Тест: 50%") ||
		strings.Count(body, ">Основи<") != 1 {
		t.Fatal(body)
	}
	if body = taskGet(ts, "/articles", false).Body.String(); strings.Contains(body, "Засвоєно") {
		t.Fatal("a guest has no results")
	}
}

type fakeStudy struct{}

func (fakeStudy) TaskSolves(context.Context, study.Actor, int64) ([]study.Solve, error) {
	return nil, nil
}
func (fakeStudy) Person(context.Context, study.Actor, int64) (study.Person, error) {
	return study.Person{}, nil
}
func (fakeStudy) Overview(context.Context, study.Actor, int64) (study.Overview, error) {
	return study.Overview{Students: []study.Student{{ID: 7, Handle: "olena"}}, Articles: []study.Article{{ID: 1, Title: learn.Text{UK: "Мережі"}, Published: true}}}, nil
}

func TestTableOfTheClassIsForAdministrators(t *testing.T) {
	for _, c := range []struct {
		role string
		code int
	}{{"admin", http.StatusOK}, {"author", http.StatusForbidden}, {"student", http.StatusForbidden}} {
		ts := newTestServer(false)
		ts.h = NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth, Study: fakeStudy{}})
		ts.auth.signIn(token, "olena", c.role)
		w := taskGet(ts, "/admin/study", true)
		if w.Code != c.code {
			t.Errorf("%s: %d", c.role, w.Code)
		}
		if c.code == http.StatusOK && !strings.Contains(w.Body.String(), "0/1") {
			t.Error(w.Body.String())
		}
	}
}

func TestSolveRowsShowWhoAndWhen(t *testing.T) {
	at := time.Date(2026, 3, 4, 15, 30, 0, 0, time.UTC)
	rows := solveRows(views.Page{Lang: "uk"}, []study.Solve{{UserID: 7, Handle: "olena", Role: "student", Solved: 1, Questions: 2, Points: 40, At: at}}, true)
	if len(rows) != 1 || rows[0].Name != "olena" || rows[0].URL != "/admin/users/7" || rows[0].Done != "1/2" || rows[0].Complete || rows[0].At != "04.03.2026 17:30" || rows[0].Role != "" {
		t.Fatalf("%+v", rows)
	}
	// Summer time is three hours ahead, and can move a moment to the next day.
	if got := stamp(time.Date(2026, 6, 30, 22, 15, 0, 0, time.UTC)); got != "01.07.2026 01:15" {
		t.Errorf("summer: %s", got)
	}
}
