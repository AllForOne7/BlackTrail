package store_test

import (
	"errors"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func TestEditorArticlesThroughTheDatabase(t *testing.T) {
	f := newEditorFixture(t)
	save := func(who editor.Actor, art editor.Article, action string) (editor.Article, error) {
		return f.svc.SaveArticle(ctx, who, art, art.UpdatedAt, action)
	}

	art, err := f.svc.SaveArticle(ctx, f.iryna, editor.Article{Title: learn.Text{UK: "Що розповідає robots.txt"}, Body: learn.Text{UK: "Текст"}}, zero, editor.ActSave)
	if err != nil || art.Status != "draft" || art.Slug != "shcho-rozpovidaie-robots-txt" || art.AuthorID != f.iryna.ID || art.TopicID != 0 {
		t.Fatalf("create: %+v %v", art, err)
	}
	// Only the author and an administrator see it; another author gets what a missing one gets.
	if _, err := f.svc.Article(ctx, f.olena, art.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign article: %v", err)
	}
	if _, err := save(f.olena, editor.Article{ID: art.ID, UpdatedAt: art.UpdatedAt, Slug: art.Slug, Title: learn.Text{UK: "x"}}, editor.ActSave); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign save: %v", err)
	}
	if l, _ := f.svc.Articles(ctx, f.olena, editor.ArticleFilter{}); l.Total != 0 {
		t.Errorf("olena sees %d articles", l.Total)
	}
	if l, _ := f.svc.Articles(ctx, f.admin, editor.ArticleFilter{}); l.Total != 1 {
		t.Errorf("admin sees %d articles", l.Total)
	}
	if l, _ := f.svc.Articles(ctx, f.iryna, editor.ArticleFilter{Author: "olena"}); l.Total != 1 {
		t.Errorf("an author cannot widen the list with the author filter: %d", l.Total)
	}

	// A published article needs a title and a text, and it must not hide in a topic nobody may see.
	_, err = save(f.iryna, editor.Article{ID: art.ID, UpdatedAt: art.UpdatedAt, Slug: art.Slug, Title: learn.Text{UK: "Назва"}}, editor.ActPublish)
	mustProblem(t, err, "body")
	adminTopic, _ := f.svc.SaveTopic(ctx, f.admin, editor.Topic{Track: "attack", Status: "draft", Title: learn.Text{UK: "Чернетка адміна"}}, zero)
	pubTopic, _ := f.svc.SaveTopic(ctx, f.admin, editor.Topic{Track: "attack", Status: "published", Title: learn.Text{UK: "Відкрита тема"}}, zero)
	in := editor.Article{ID: art.ID, UpdatedAt: art.UpdatedAt, Slug: art.Slug, Title: art.Title, Body: art.Body, TopicID: adminTopic.ID}
	_, err = save(f.iryna, in, editor.ActSave)
	mustProblem(t, err, "topic")
	in.TopicID = pubTopic.ID

	// Links: an author may link a task of their own, not of somebody else.
	own, err := f.svc.SaveTask(ctx, f.iryna, editor.Task{TopicID: pubTopic.ID, Difficulty: 1, Title: learn.Text{UK: "Моє"}, Body: learn.Text{UK: "b"},
		Questions: []editor.Question{{Prompt: learn.Text{UK: "q"}, Points: 5, NewAnswer: "a"}}}, zero, editor.ActPublish)
	if err != nil {
		t.Fatal(err)
	}
	foreign, err := f.svc.SaveTask(ctx, f.olena, editor.Task{TopicID: pubTopic.ID, Difficulty: 1, Title: learn.Text{UK: "Чуже"}, Body: learn.Text{UK: "b"},
		Questions: []editor.Question{{Prompt: learn.Text{UK: "q"}, Points: 5, NewAnswer: "a"}}}, zero, editor.ActPublish)
	if err != nil {
		t.Fatal(err)
	}
	if opts, _ := f.svc.TaskOptions(ctx, f.iryna); len(opts) != 1 || opts[0].ID != own.ID {
		t.Errorf("an author may link only own tasks: %+v", opts)
	}
	if opts, _ := f.svc.TaskOptions(ctx, f.admin); len(opts) != 2 {
		t.Errorf("an administrator may link any: %+v", opts)
	}
	in.Tasks = []editor.TaskRef{{ID: foreign.ID}}
	_, err = save(f.iryna, in, editor.ActSave)
	mustProblem(t, err, "links")
	in.Tasks = []editor.TaskRef{{ID: own.ID}, {ID: own.ID}}
	_, err = save(f.iryna, in, editor.ActSave)
	mustProblem(t, err, "links")
	in.Tasks = []editor.TaskRef{{ID: own.ID}}
	pub, err := save(f.iryna, in, editor.ActPublish)
	if err != nil || pub.Status != "published" || pub.TopicID != pubTopic.ID || len(pub.Tasks) != 1 || pub.Tasks[0].ID != own.ID {
		t.Fatalf("publish: %+v %v", pub, err)
	}

	// Readers see it, with the task that practises it.
	lsvc := learn.NewService(learn.Options{Store: f.store, Key: answerKey})
	pg, err := lsvc.Article(ctx, pub.Slug, 0, "uk")
	if err != nil || len(pg.Tasks) != 1 {
		t.Fatalf("a reader sees the published article: %+v %v", pg, err)
	}

	// An administrator may add a link to a task of somebody else; the author keeps it when saving and may drop it.
	adm := pub
	adm.Tasks = []editor.TaskRef{{ID: own.ID}, {ID: foreign.ID}}
	withForeign, err := save(f.admin, adm, editor.ActSave)
	if err != nil || len(withForeign.Tasks) != 2 {
		t.Fatalf("admin links: %+v %v", withForeign, err)
	}
	again, err := save(f.iryna, withForeign, editor.ActSave)
	if err != nil || len(again.Tasks) != 2 {
		t.Fatalf("an old link stays valid for the author: %+v %v", again, err)
	}
	again.Tasks = again.Tasks[:1]
	if again, err = save(f.iryna, again, editor.ActSave); err != nil || len(again.Tasks) != 1 {
		t.Fatalf("drop a link: %+v %v", again, err)
	}

	// The address of a published article does not change, and a stale form is refused.
	moved := again
	moved.Slug = "renamed"
	kept, err := save(f.iryna, moved, editor.ActSave)
	if err != nil || kept.Slug != pub.Slug {
		t.Fatalf("fixed address: %+v %v", kept, err)
	}
	if _, err := save(f.iryna, again, editor.ActSave); !errors.Is(err, editor.ErrConflict) {
		t.Errorf("stale form: %v", err)
	}

	// A published article cannot be deleted. Unpublished it is hidden from readers; a draft goes away with its links.
	if _, err := save(f.iryna, kept, editor.ActDelete); !errors.Is(err, editor.ErrBusy) {
		t.Errorf("deleting a published article: %v", err)
	}
	draft, err := save(f.iryna, kept, editor.ActUnpublish)
	if err != nil || draft.Status != "draft" {
		t.Fatalf("unpublish: %+v %v", draft, err)
	}
	if _, err := lsvc.Article(ctx, pub.Slug, 0, "uk"); !errors.Is(err, learn.ErrNotFound) {
		t.Errorf("a reader must not see a draft: %v", err)
	}
	f.exec(t, "INSERT INTO article_images (article_id, content_type, size, storage_key) VALUES ($1, 'image/png', 10, 'abcdefabcdefabcdef')", draft.ID)
	if _, err := save(f.iryna, draft, editor.ActDelete); !errors.Is(err, editor.ErrBusy) {
		t.Errorf("an article with an image must stay: %v", err)
	}
	f.exec(t, "DELETE FROM article_images WHERE article_id = $1", draft.ID)
	if _, err := save(f.olena, draft, editor.ActDelete); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign delete: %v", err)
	}
	if _, err := save(f.iryna, draft, editor.ActDelete); err != nil {
		t.Fatalf("delete a draft: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM task_articles"); n != 0 {
		t.Errorf("links of a deleted article: %d", n)
	}

	// The log knows who did what, and holds no text of the article.
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action LIKE 'article.%'"); n < 8 {
		t.Errorf("audit entries: %d", n)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action LIKE 'article.%' AND details::text LIKE '%Текст%'"); n != 0 {
		t.Error("the log must not hold the body")
	}

	// List filters and the overview.
	for _, title := range []string{"Alpha 100% done", "Beta"} {
		if _, err := f.svc.SaveArticle(ctx, f.olena, editor.Article{Title: learn.Text{EN: title}, Body: learn.Text{EN: "b"}}, zero, editor.ActSave); err != nil {
			t.Fatal(err)
		}
	}
	if l, _ := f.svc.Articles(ctx, f.olena, editor.ArticleFilter{Query: "100%"}); l.Total != 1 {
		t.Errorf("a percent sign is a literal: %d", l.Total)
	}
	if l, _ := f.svc.Articles(ctx, f.admin, editor.ArticleFilter{Author: "olena", Status: "draft"}); l.Total != 2 {
		t.Errorf("admin filter: %d", l.Total)
	}
	if l, _ := f.svc.Articles(ctx, f.admin, editor.ArticleFilter{Status: "published"}); l.Total != 0 {
		t.Errorf("published: %d", l.Total)
	}
	ov, err := f.svc.Overview(ctx, f.olena)
	if err != nil || ov.ArticlesDraft != 2 || ov.ArticlesPublished != 0 {
		t.Errorf("overview: %+v %v", ov, err)
	}
}

// exec runs a statement as the schema owner, for setting up what the editor cannot make yet.
func (f *editorFixture) exec(t *testing.T, query string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(ctx, query, args...); err != nil {
		t.Fatal(err)
	}
}
