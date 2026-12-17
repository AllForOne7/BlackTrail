package web

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func catalogOf(items ...learn.CatalogTask) learn.Catalog {
	return learn.Catalog{Total: len(items), Items: items}
}

func task(slug, title string, questions, solved int) learn.CatalogTask {
	return learn.CatalogTask{Slug: slug, Title: learn.Text{UK: title}, TopicTitle: learn.Text{UK: "Тема"}, Questions: questions, Solved: solved, Points: 10}
}

func TestTheFirstPageOffersWhereToGoOn(t *testing.T) {
	// A task that was begun comes before an untouched one that is earlier on the path.
	fl := &fakeLearn{catalog: catalogOf(task("done", "Готове", 2, 2), task("fresh", "Свіже", 1, 0), task("half", "Половина", 3, 1))}
	ts := learnServer(fl)
	body := taskGet(ts, "/", true).Body.String()
	if !strings.Contains(body, "Продовжити") || !strings.Contains(body, `href="/tasks/half"`) || strings.Contains(body, `href="/tasks/fresh"`) || !strings.Contains(body, "Половина") {
		t.Errorf("started task: %s", body)
	}

	// Nothing begun: the first new task.
	fl.catalog = catalogOf(task("done", "Готове", 2, 2), task("fresh", "Свіже", 1, 0), task("later", "Пізніше", 1, 0))
	body = taskGet(ts, "/", true).Body.String()
	if !strings.Contains(body, "Наступне завдання") || !strings.Contains(body, `href="/tasks/fresh"`) || strings.Contains(body, `href="/tasks/later"`) {
		t.Errorf("new task: %s", body)
	}

	// Everything done, a task to read only, a guest, a failing catalog: no card and no error.
	fl.catalog = catalogOf(task("done", "Готове", 2, 2), task("reading", "Читання", 0, 0))
	if body = taskGet(ts, "/", true).Body.String(); strings.Contains(body, "Продовжити") || strings.Contains(body, "Наступне завдання") {
		t.Errorf("all done: %s", body)
	}
	fl.catalog = catalogOf(task("fresh", "Свіже", 1, 0))
	if body = taskGet(ts, "/", false).Body.String(); strings.Contains(body, "Наступне завдання") {
		t.Errorf("a guest was offered a task: %s", body)
	}
	fl.err = errors.New("database down")
	if w := taskGet(ts, "/", true); w.Code != http.StatusOK || strings.Contains(w.Body.String(), "Наступне завдання") {
		t.Errorf("a failing catalog: %d", w.Code)
	}
}

func TestThePathAboveATitleLinksToTheTopic(t *testing.T) {
	page := samplePage()
	page.Task.TopicSlug = "hidden"
	body := taskGet(learnServer(&fakeLearn{page: page}), "/tasks/backup", true).Body.String()
	if !strings.Contains(body, `href="/tracks/attack"`) || !strings.Contains(body, `href="/topics/hidden"`) {
		t.Errorf("task: the path is not linked")
	}
	fl := quizArticle()
	fl.article.Article.TopicSlug, fl.article.Article.TopicTitle, fl.article.Article.Track = "basics", learn.Text{UK: "Основи"}, "attack"
	body = taskGet(learnServer(fl), "/articles/nets", true).Body.String()
	if !strings.Contains(body, `href="/articles"`) || !strings.Contains(body, `href="/topics/basics"`) {
		t.Errorf("article: the path is not linked")
	}
}
