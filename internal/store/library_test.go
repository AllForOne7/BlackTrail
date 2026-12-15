package store_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/library"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

type libFixture struct {
	*statsFixture
	lib                          *library.Service
	admin                        library.Actor
	draftFile, pubFile, archFile int64
	imgUsed, imgFree, imgOld     int64
	artPub                       int64
}

func newLibFixture(t *testing.T) *libFixture {
	t.Helper()
	sf := newStatsFixture(t)
	f := &libFixture{statsFixture: sf}
	f.lib = library.NewService(store.NewLibraryStore(sf.store))
	f.admin = library.Actor{ID: sf.boss, Handle: "boss", Role: "admin"}
	pub := f.id(t, `INSERT INTO topics (track, slug, title_uk, status) VALUES ('attack', 'lib-topic', 'Тема', 'published') RETURNING id`)
	pubTask := f.id(t, `INSERT INTO tasks (slug, author_id, title_uk, body_uk, status, topic_id) VALUES ('pub-task', $1, 'Опубліковане', 'умова', 'published', $2) RETURNING id`, sf.ira, pub)
	archTask := f.id(t, `INSERT INTO tasks (slug, author_id, title_uk, status, topic_id) VALUES ('arch-task', $1, 'Архівне', 'archived', $2) RETURNING id`, sf.ira, pub)
	file := func(task int64, name string, n int, by any) int64 {
		return f.id(t, `INSERT INTO task_files (task_id, name, size, storage_key, uploaded_by) VALUES ($1, $2, $3, $4, $5) RETURNING id`,
			task, name, 100*n, fmt.Sprintf("%032x", n), by)
	}
	f.draftFile = file(sf.taskA, "notes.txt", 1, sf.ira)
	f.pubFile = file(pubTask, "dump.pcap", 2, sf.ira)
	f.archFile = file(archTask, "old.zip", 3, nil)
	f.artPub = f.id(t, `INSERT INTO articles (slug, author_id, title_uk, body_uk, status) VALUES ('art-pub', $1, 'Стаття', 'Текст ![схема](img:0) кінець', 'published') RETURNING id`, sf.ira)
	img := func(name string, n int, by any) int64 {
		return f.id(t, `INSERT INTO article_images (article_id, name, content_type, size, storage_key, uploaded_by) VALUES ($1, $2, 'image/png', $3, $4, $5) RETURNING id`,
			f.artPub, name, 10*n, fmt.Sprintf("%032x", 100+n), by)
	}
	f.imgUsed = img("scheme.png", 1, sf.ira)
	f.imgFree = img("spare.png", 2, sf.ira)
	f.imgOld = img("", 3, nil)
	f.exec(t, `UPDATE articles SET body_uk = $2 WHERE id = $1`, f.artPub, fmt.Sprintf("Текст ![схема](img:%d) кінець; і %d0 не те", f.imgUsed, f.imgFree))
	return f
}

func TestLibraryListFiltersAndLinks(t *testing.T) {
	f := newLibFixture(t)
	all, err := f.lib.List(ctx, f.admin, library.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	if all.Total != 6 || all.Totals.Files != 3 || all.Totals.Images != 3 || all.Totals.FileBytes != 600 || all.Totals.ImageBytes != 60 {
		t.Fatalf("totals: %+v", all)
	}
	byID := map[string]library.Item{}
	for _, it := range all.Items {
		byID[fmt.Sprintf("%s%d", it.Kind, it.ID)] = it
	}
	d := byID[fmt.Sprintf("file%d", f.draftFile)]
	if d.Name != "notes.txt" || d.Uploader != "ira" || d.UploaderID != f.ira || d.ParentID != f.taskA || d.ParentStatus != "draft" || d.ParentTitle.UK != "Завдання А" || d.Key != "" {
		t.Errorf("draft file: %+v", d)
	}
	if a := byID[fmt.Sprintf("file%d", f.archFile)]; a.Uploader != "" || a.UploaderID != 0 || a.ParentStatus != "archived" {
		t.Errorf("archived file: %+v", a)
	}
	if u := byID[fmt.Sprintf("image%d", f.imgUsed)]; !u.Referenced || u.ParentID != f.artPub || u.ContentType != "image/png" {
		t.Errorf("used image: %+v", u)
	}
	if u := byID[fmt.Sprintf("image%d", f.imgFree)]; u.Referenced {
		t.Errorf("an image whose number only looks like a mention is referenced: %+v", u)
	}
	for _, c := range []struct {
		name string
		f    library.Filter
		want int
	}{
		{"by name", library.Filter{Query: "NOTES"}, 1},
		{"by part", library.Filter{Query: ".png"}, 2},
		{"percent is a character", library.Filter{Query: "%"}, 0},
		{"files", library.Filter{Type: "file"}, 3},
		{"images", library.Filter{Type: "image"}, 3},
		{"png", library.Filter{Type: "png"}, 3},
		{"gif", library.Filter{Type: "gif"}, 0},
		{"garbage type", library.Filter{Type: "'; drop"}, 6},
		{"name and type", library.Filter{Query: "scheme", Type: "image"}, 1},
	} {
		got, err := f.lib.List(ctx, f.admin, c.f)
		if err != nil || got.Total != c.want {
			t.Errorf("%s: %d want %d (%v)", c.name, got.Total, c.want, err)
		}
	}
	// Sorting by size puts the largest first; by name is case-insensitive.
	bySize, _ := f.lib.List(ctx, f.admin, library.Filter{Sort: library.SortSize})
	if bySize.Items[0].Size < bySize.Items[1].Size || bySize.Items[0].Size != 300 {
		t.Errorf("by size: %+v", bySize.Items[0])
	}
	byName, _ := f.lib.List(ctx, f.admin, library.Filter{Sort: library.SortName})
	if byName.Items[0].Name != "" {
		t.Errorf("by name: first is %q", byName.Items[0].Name)
	}
	// Only administrators.
	for _, role := range []string{"author", "student", ""} {
		if _, err := f.lib.List(ctx, library.Actor{ID: f.ira, Role: role}, library.Filter{}); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("%q: %v", role, err)
		}
		if _, err := f.lib.Remove(ctx, library.Actor{ID: f.ira, Role: role}, library.File, f.draftFile); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("remove %q: %v", role, err)
		}
	}
	if left := f.count(t, `SELECT count(*) FROM task_files`); left != 3 {
		t.Errorf("a refused request removed something: %d", left)
	}
}

func TestLibraryRemoveChecksLinksAndLogs(t *testing.T) {
	f := newLibFixture(t)
	reason := func(err error) string {
		var u *library.InUseError
		if errors.As(err, &u) {
			return u.Reason
		}
		return fmt.Sprint(err)
	}
	if _, err := f.lib.Remove(ctx, f.admin, library.File, f.pubFile); reason(err) != library.ReasonPublished || !errors.Is(err, library.ErrInUse) {
		t.Errorf("published: %v", err)
	}
	if _, err := f.lib.Remove(ctx, f.admin, library.File, f.archFile); reason(err) != library.ReasonArchived {
		t.Errorf("archived: %v", err)
	}
	if _, err := f.lib.Remove(ctx, f.admin, library.Image, f.imgUsed); reason(err) != library.ReasonReferenced {
		t.Errorf("referenced: %v", err)
	}
	for _, c := range [][2]any{{library.File, int64(1 << 40)}, {library.Image, int64(1 << 40)}, {"weird", f.draftFile}, {library.File, int64(0)}} {
		if _, err := f.lib.Remove(ctx, f.admin, c[0].(string), c[1].(int64)); !errors.Is(err, library.ErrNotFound) {
			t.Errorf("%v: %v", c, err)
		}
	}
	if left := f.count(t, `SELECT count(*) FROM task_files`) + f.count(t, `SELECT count(*) FROM article_images`); left != 6 {
		t.Fatalf("refused removals deleted something: %d", left)
	}
	before := f.count(t, `SELECT count(*) FROM audit_log`)
	got, err := f.lib.Remove(ctx, f.admin, library.File, f.draftFile)
	if err != nil || got.Key != fmt.Sprintf("%032x", 1) || got.Item.Name != "notes.txt" {
		t.Fatalf("draft file: %+v %v", got, err)
	}
	// An unreferenced picture goes even from a published article.
	if got, err = f.lib.Remove(ctx, f.admin, library.Image, f.imgFree); err != nil || got.Key != fmt.Sprintf("%032x", 102) {
		t.Fatalf("free image: %+v %v", got, err)
	}
	if _, err := f.lib.Remove(ctx, f.admin, library.Image, f.imgFree); !errors.Is(err, library.ErrNotFound) {
		t.Errorf("twice: %v", err)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log`); n != before+2 {
		t.Errorf("audit entries: %d, were %d", n, before)
	}
	if n := f.count(t, `SELECT count(*) FROM audit_log WHERE action IN ('task.file.delete', 'article.image.delete') AND details->>'via' = 'library' AND actor_handle = 'boss'`); n != 2 {
		t.Errorf("audit entries of the library: %d", n)
	}
	if strings.Contains(fmt.Sprint(got), "password") {
		t.Error("?")
	}
}

func TestUploadsRecordWhoAndTheNameOfAPicture(t *testing.T) {
	f := newEditorFixture(t)
	task, err := f.svc.SaveTask(ctx, f.iryna, editor.Task{Difficulty: 1, Title: learn.Text{UK: "З файлами"}}, zero, editor.ActSave)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddTaskFile(ctx, f.iryna, task.ID, "a.txt", 5, "k"+strings.Repeat("b", 31)); err != nil {
		t.Fatal(err)
	}
	art, err := f.svc.SaveArticle(ctx, f.iryna, editor.Article{Title: learn.Text{UK: "Стаття"}}, zero, editor.ActSave)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AddArticleImage(ctx, f.iryna, art.ID, "C:\\x\\Схема.PNG", "image/png", 7, "k"+strings.Repeat("c", 31)); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, `SELECT count(*) FROM task_files f JOIN users u ON u.id = f.uploaded_by WHERE u.handle = 'iryna'`); n != 1 {
		t.Errorf("file uploader: %d", n)
	}
	if n := f.count(t, `SELECT count(*) FROM article_images i JOIN users u ON u.id = i.uploaded_by WHERE u.handle = 'iryna' AND i.name = 'Схема.PNG'`); n != 1 {
		t.Errorf("image name and uploader: %d", n)
	}
	lib := library.NewService(store.NewLibraryStore(f.store))
	got, err := lib.List(ctx, library.Actor{ID: f.admin.ID, Handle: "boss", Role: "admin"}, library.Filter{Query: "схема"})
	if err != nil || got.Total != 1 || got.Items[0].Uploader != "iryna" {
		t.Errorf("an image is found by its name: %+v %v", got, err)
	}
}
