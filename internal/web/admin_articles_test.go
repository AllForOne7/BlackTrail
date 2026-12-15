package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func (f *fakeEditing) Articles(_ context.Context, a editor.Actor, fl editor.ArticleFilter) (editor.ArticleList, error) {
	f.actor = a
	return editor.ArticleList{Filter: fl, Page: 1, PageCount: 1}, nil
}

func (f *fakeEditing) Article(_ context.Context, a editor.Actor, id int64) (editor.Article, error) {
	f.actor = a
	if f.article.ID != id {
		return editor.Article{}, editor.ErrNotFound
	}
	return f.article, nil
}

func (f *fakeEditing) TaskOptions(context.Context, editor.Actor) ([]editor.TaskRef, error) {
	return f.linkable, nil
}

func (f *fakeEditing) SaveArticle(_ context.Context, a editor.Actor, art editor.Article, _ time.Time, action string) (editor.Article, error) {
	f.actor = a
	f.savedArticles = append(f.savedArticles, art)
	f.articleAct = append(f.articleAct, action)
	if f.saveErr != nil {
		return editor.Article{}, f.saveErr
	}
	art.ID = 8
	return art, nil
}

func TestArticlePagesNeedAnAuthor(t *testing.T) {
	ts := newEditorServer(&fakeEditing{})
	for _, path := range []string{"/admin/articles", "/admin/articles/new"} {
		if w := ts.do(httptest_get(path)); w.Code != http.StatusSeeOther {
			t.Errorf("%s as a guest: %d", path, w.Code)
		}
		if w := ts.do(withSession(httptest_get(path), plainSessionCookie, studentTok)); w.Code != http.StatusForbidden {
			t.Errorf("%s as a student: %d", path, w.Code)
		}
		if w := asAuthor(ts, "GET", path, nil); w.Code != http.StatusOK {
			t.Errorf("%s as an author: %d", path, w.Code)
		}
	}
	if w := asAuthor(ts, "GET", "/admin/articles/5", nil); w.Code != http.StatusNotFound {
		t.Errorf("an article of somebody else: %d", w.Code)
	}
}

func TestArticleFormParsingAndLinks(t *testing.T) {
	fe := &fakeEditing{}
	ts := newEditorServer(fe)
	w := asAuthor(ts, "POST", "/admin/articles", url.Values{
		"action": {"publish"}, "title_uk": {"Стаття"}, "body_uk": {"Текст"}, "topic": {"3"},
		"link": {"4", "4", "x", "-1"}, "link_add": {"6"},
	})
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/articles/8?done=published" {
		t.Fatalf("create: %d %q", w.Code, w.Header().Get("Location"))
	}
	got := fe.savedArticles[0]
	if got.ID != 0 || got.TopicID != 3 || len(got.Tasks) != 2 || got.Tasks[0].ID != 4 || got.Tasks[1].ID != 6 {
		t.Errorf("each task counts once, in order, and junk is dropped: %+v", got)
	}
	if fe.actor.Handle != "iryna" {
		t.Errorf("the actor comes from the session: %+v", fe.actor)
	}
	// The empty choice of the list adds nothing.
	asAuthor(ts, "POST", "/admin/articles", url.Values{"action": {"save"}, "link_add": {"0"}})
	if n := len(fe.savedArticles[1].Tasks); n != 0 {
		t.Errorf("the empty choice linked %d tasks", n)
	}
	for _, form := range []url.Values{{"action": {"archive"}}, {"action": {"explode"}}, {}} {
		if w := asAuthor(ts, "POST", "/admin/articles", form); w.Code != http.StatusBadRequest {
			t.Errorf("%v: %d", form, w.Code)
		}
	}
}

func TestArticlePreviewSavesNothingAndRendersSafely(t *testing.T) {
	fe := &fakeEditing{article: editor.Article{ID: 2, Slug: "a", Status: "draft", AuthorID: 7, Title: learn.Text{UK: "Т"}}}
	ts := newEditorServer(fe)
	w := asAuthor(ts, "POST", "/admin/articles/2", url.Values{
		"action": {"preview"}, "version": {"1"}, "title_uk": {"Т"},
		"body_uk": {"## Заголовок\n\nТекст <script>alert(1)</script> [x](javascript:alert(1))\n\n- один"},
		"body_en": {""},
	})
	body := w.Body.String()
	if w.Code != 200 || len(fe.savedArticles) != 0 {
		t.Fatalf("a preview must not save: %d, saved %d", w.Code, len(fe.savedArticles))
	}
	if !strings.Contains(body, "<h2>Заголовок</h2>") || !strings.Contains(body, "<li>один</li>") {
		t.Error("the text must be rendered")
	}
	if strings.Contains(body, "<script>alert") || strings.Contains(body, `href="javascript:`) {
		t.Error("raw HTML and script links must not get through")
	}
	if !strings.Contains(body, "Тексту цією мовою ще немає") {
		t.Error("the empty language must say so")
	}
	if !strings.Contains(body, "Заголовок") || !strings.Contains(body, `name="body_uk"`) {
		t.Error("the typed text must stay in the form")
	}
	// The preview of somebody else's article is not shown either.
	if w := asAuthor(ts, "POST", "/admin/articles/99", url.Values{"action": {"preview"}}); w.Code != http.StatusNotFound {
		t.Errorf("foreign preview: %d", w.Code)
	}
}

func TestArticleErrors(t *testing.T) {
	fe := &fakeEditing{
		article:  editor.Article{ID: 2, Slug: "a", Status: "published", AuthorID: 7, Title: learn.Text{UK: "Т"}, Tasks: []editor.TaskRef{{ID: 4, Title: learn.Text{UK: "Завдання А"}, Status: "published"}}},
		linkable: []editor.TaskRef{{ID: 4, Title: learn.Text{UK: "Завдання А"}}, {ID: 6, Title: learn.Text{UK: "Завдання Б"}}},
	}
	ts := newEditorServer(fe)
	w := asAuthor(ts, "GET", "/admin/articles/2?done=saved", nil)
	body := w.Body.String()
	if w.Code != 200 || !strings.Contains(body, "Збережено.") || !strings.Contains(body, `name="link" value="4" checked`) ||
		!strings.Contains(body, "Завдання Б") || !strings.Contains(body, `href="/articles/a"`) {
		t.Errorf("the form: %d", w.Code)
	}
	if strings.Count(body, "Завдання А") != 1 {
		t.Error("a linked task must not be offered again")
	}

	fe.saveErr = &editor.ValidationError{Fields: editor.Problems{"body": "ed.err.abody", "links": "ed.err.links"}}
	w = asAuthor(ts, "POST", "/admin/articles/2", url.Values{"action": {"publish"}, "version": {"1"}, "link": {"4", "77"}, "body_uk": {"мій текст"}})
	body = w.Body.String()
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(body, "Потрібен текст") || !strings.Contains(body, "не можна пов’язати") {
		t.Errorf("problems must be shown at their fields: %d", w.Code)
	}
	if !strings.Contains(body, "мій текст") {
		t.Error("what was typed must stay")
	}
	if strings.Contains(body, `value="77"`) {
		t.Error("a task nobody may link must not be shown as linked")
	}

	fe.saveErr = editor.ErrConflict
	if w = asAuthor(ts, "POST", "/admin/articles/2", url.Values{"action": {"save"}, "version": {"1"}}); w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "Хтось змінив") {
		t.Errorf("conflict: %d", w.Code)
	}
	fe.saveErr = editor.ErrBusy
	if w = asAuthor(ts, "POST", "/admin/articles/2", url.Values{"action": {"delete"}, "version": {"1"}}); !strings.Contains(w.Body.String(), "не можна видалити") {
		t.Errorf("busy: %d", w.Code)
	}
	fe.saveErr = nil
	if w = asAuthor(ts, "POST", "/admin/articles/2", url.Values{"action": {"delete"}, "version": {"1"}}); w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/articles?done=deleted" {
		t.Errorf("delete: %d %q", w.Code, w.Header().Get("Location"))
	}
}

func TestArticleEditorHasNoInlineCode(t *testing.T) {
	fe := &fakeEditing{article: editor.Article{ID: 2, Slug: "a", Status: "draft", Title: learn.Text{UK: "Т"}}}
	ts := newEditorServer(fe)
	for _, path := range []string{"/admin/articles", "/admin/articles/2", "/admin/articles/new"} {
		body := asAuthor(ts, "GET", path, nil).Body.String()
		if strings.Contains(body, "<script>") || strings.Contains(body, " style=") || strings.Contains(body, "onclick=") {
			t.Errorf("%s has inline code or styles", path)
		}
	}
}

func TestOverviewAndMenuLeadToArticles(t *testing.T) {
	ts := newEditorServer(&fakeEditing{})
	body := asAuthor(ts, "GET", "/admin", nil).Body.String()
	// The side menu, the bottom bar and the tile lead to the list; one button starts a new article.
	if n := strings.Count(body, `href="/admin/articles"`); n < 3 {
		t.Errorf("links to the list of articles: %d", n)
	}
	if !strings.Contains(body, `href="/admin/articles/new"`) {
		t.Error("the button for a new article is missing")
	}
	if !strings.Contains(asAuthor(ts, "GET", "/admin/tasks", nil).Body.String(), `aria-label="Розділи редактора"`) {
		t.Fatal("the menu is missing")
	}
}
