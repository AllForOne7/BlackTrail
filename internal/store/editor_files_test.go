package store_test

import (
	"errors"
	"strconv"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func TestEditorFilesAndImagesThroughTheDatabase(t *testing.T) {
	f := newEditorFixture(t)
	topic, _ := f.svc.SaveTopic(ctx, f.admin, editor.Topic{Track: "attack", Status: "published", Title: learn.Text{UK: "Тема"}}, zero)
	task, err := f.svc.SaveTask(ctx, f.iryna, editor.Task{TopicID: topic.ID, Difficulty: 1, Title: learn.Text{UK: "З файлами"}, Body: learn.Text{UK: "b"},
		Questions: []editor.Question{{Prompt: learn.Text{UK: "q"}, Points: 5, NewAnswer: "a"}}}, zero, editor.ActPublish)
	if err != nil {
		t.Fatal(err)
	}
	key := func(i int) string { return "k" + strings.Repeat("a", 20) + strconv.Itoa(1000+i) }

	file, err := f.svc.AddTaskFile(ctx, f.iryna, task.ID, `C:\evil\..\dump.pcap`, 123, key(0))
	if err != nil || file.Name != "dump.pcap" || file.Size != 123 || file.ID == 0 {
		t.Fatalf("add: %+v %v", file, err)
	}
	if _, err := f.svc.AddTaskFile(ctx, f.olena, task.ID, "x", 1, key(1)); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a file for the task of somebody else: %v", err)
	}
	got, _ := f.svc.Task(ctx, f.iryna, task.ID)
	if len(got.Files) != 1 || got.Files[0].Key != key(0) {
		t.Fatalf("the task lists its files: %+v", got.Files)
	}
	// The public side serves it while the task is published, through the existing lookup.
	lsvc := learn.NewService(learn.Options{Store: f.store, Key: answerKey})
	if m, err := lsvc.File(ctx, task.Slug, file.ID); err != nil || m.Key != key(0) {
		t.Errorf("published file: %+v %v", m, err)
	}

	// A task with files is not deleted, because the bytes live outside the database.
	draft, _ := f.svc.SaveTask(ctx, f.iryna, got, got.UpdatedAt, editor.ActUnpublish)
	if _, err := f.svc.SaveTask(ctx, f.iryna, draft, draft.UpdatedAt, editor.ActDelete); !errors.Is(err, editor.ErrBusy) {
		t.Errorf("deleting a task with files: %v", err)
	}

	// At most 20 files; a file of another task cannot be removed through this one.
	for i := 1; i < editor.MaxFiles; i++ {
		if _, err := f.svc.AddTaskFile(ctx, f.iryna, task.ID, "f"+strconv.Itoa(i), 1, key(i)); err != nil {
			t.Fatalf("file %d: %v", i, err)
		}
	}
	if _, err := f.svc.AddTaskFile(ctx, f.iryna, task.ID, "one-more", 1, key(99)); !errors.Is(err, editor.ErrLimit) {
		t.Errorf("the 21st file: %v", err)
	}
	other, _ := f.svc.SaveTask(ctx, f.olena, editor.Task{Difficulty: 1, Title: learn.Text{UK: "Інше"}}, zero, editor.ActSave)
	if _, err := f.svc.DeleteTaskFile(ctx, f.olena, other.ID, file.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a file of another task: %v", err)
	}
	if _, err := f.svc.DeleteTaskFile(ctx, f.olena, task.ID, file.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a foreign delete: %v", err)
	}
	if k, err := f.svc.DeleteTaskFile(ctx, f.iryna, task.ID, file.ID); err != nil || k != key(0) {
		t.Errorf("delete: %q %v", k, err)
	}
	if _, err := f.svc.DeleteTaskFile(ctx, f.iryna, task.ID, file.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("deleting twice: %v", err)
	}
	// An archived task is read-only, files included.
	cur, _ := f.svc.Task(ctx, f.iryna, task.ID)
	arch, err := f.svc.SaveTask(ctx, f.iryna, cur, cur.UpdatedAt, editor.ActArchive)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddTaskFile(ctx, f.iryna, arch.ID, "x", 1, key(98)); !errors.Is(err, editor.ErrArchived) {
		t.Errorf("a file for an archived task: %v", err)
	}
	if _, err := f.svc.DeleteTaskFile(ctx, f.iryna, arch.ID, arch.Files[0].ID); !errors.Is(err, editor.ErrArchived) {
		t.Errorf("removing from an archived task: %v", err)
	}

	// Pictures of an article.
	art, err := f.svc.SaveArticle(ctx, f.iryna, editor.Article{Title: learn.Text{UK: "Зі світлинами"}, Body: learn.Text{UK: "t"}}, zero, editor.ActPublish)
	if err != nil {
		t.Fatal(err)
	}
	im, err := f.svc.AddArticleImage(ctx, f.iryna, art.ID, "pic.png", "image/png", 10, key(200))
	if err != nil || im.ID == 0 {
		t.Fatalf("image: %+v %v", im, err)
	}
	if _, err := f.svc.AddArticleImage(ctx, f.olena, art.ID, "pic.png", "image/png", 10, key(201)); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a picture for the article of somebody else: %v", err)
	}
	if _, err := f.svc.ArticleImage(ctx, f.olena, art.ID, im.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a foreign picture: %v", err)
	}
	if got, err := f.svc.ArticleImage(ctx, f.iryna, art.ID, im.ID); err != nil || got.Key != key(200) || got.ContentType != "image/png" {
		t.Errorf("own picture: %+v %v", got, err)
	}
	if v, err := lsvc.ArticleImage(ctx, art.Slug, im.ID); err != nil || v.Key != key(200) {
		t.Errorf("readers see the picture of a published article: %+v %v", v, err)
	}
	if _, err := lsvc.ArticleImage(ctx, art.Slug, im.ID+100); !errors.Is(err, learn.ErrNotFound) {
		t.Errorf("a picture that does not exist: %v", err)
	}
	// Published articles cannot be deleted at all; a draft with a picture cannot either.
	art, _ = f.svc.SaveArticle(ctx, f.iryna, art, art.UpdatedAt, editor.ActUnpublish)
	if _, err := lsvc.ArticleImage(ctx, art.Slug, im.ID); !errors.Is(err, learn.ErrNotFound) {
		t.Errorf("a draft's picture must be hidden from readers: %v", err)
	}
	if _, err := f.svc.SaveArticle(ctx, f.iryna, art, art.UpdatedAt, editor.ActDelete); !errors.Is(err, editor.ErrBusy) {
		t.Errorf("deleting an article with a picture: %v", err)
	}
	for i := 1; i < editor.MaxImages; i++ {
		if _, err := f.svc.AddArticleImage(ctx, f.iryna, art.ID, "pic.png", "image/gif", 5, key(300+i)); err != nil {
			t.Fatalf("image %d: %v", i, err)
		}
	}
	if _, err := f.svc.AddArticleImage(ctx, f.iryna, art.ID, "pic.png", "image/gif", 5, key(399)); !errors.Is(err, editor.ErrLimit) {
		t.Errorf("the 31st picture: %v", err)
	}
	if _, err := f.svc.AddArticleImage(ctx, f.iryna, art.ID, "pic.png", "image/png", 0, key(398)); !errors.Is(err, editor.ErrLimit) {
		t.Errorf("an empty picture: %v", err)
	}
	if k, err := f.svc.DeleteArticleImage(ctx, f.iryna, art.ID, im.ID); err != nil || k != key(200) {
		t.Errorf("delete picture: %q %v", k, err)
	}
	// The log knows, and holds no storage key.
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action IN ('task.file.add','task.file.delete','article.image.add','article.image.delete')"); n < 10 {
		t.Errorf("audit entries: %d", n)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE details::text LIKE '%kaaaaaaaaaa%'"); n != 0 {
		t.Error("a storage key must not reach the log")
	}
}
