package web

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"log/slog"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func (f *fakeEditing) AddTaskFile(_ context.Context, a editor.Actor, taskID int64, name string, size int64, key string) (editor.File, error) {
	f.actor = a
	if f.task.ID != taskID {
		return editor.File{}, editor.ErrNotFound
	}
	if f.addErr != nil {
		return editor.File{}, f.addErr
	}
	f.added = append(f.added, name)
	return editor.File{ID: 3, Name: name, Size: size, Key: key}, nil
}

func (f *fakeEditing) DeleteTaskFile(_ context.Context, _ editor.Actor, taskID, fileID int64) (string, error) {
	if f.task.ID != taskID || len(f.task.Files) == 0 || f.task.Files[0].ID != fileID {
		return "", editor.ErrNotFound
	}
	f.removed = append(f.removed, fileID)
	return f.task.Files[0].Key, nil
}

func (f *fakeEditing) AddArticleImage(_ context.Context, _ editor.Actor, articleID int64, name, contentType string, size int64, key string) (editor.Image, error) {
	if f.article.ID != articleID {
		return editor.Image{}, editor.ErrNotFound
	}
	if f.addErr != nil {
		return editor.Image{}, f.addErr
	}
	f.imageKey = key
	return editor.Image{ID: 4, ContentType: contentType, Size: size, Key: key}, nil
}

func (f *fakeEditing) DeleteArticleImage(_ context.Context, _ editor.Actor, articleID, imageID int64) (string, error) {
	if f.article.ID != articleID || len(f.article.Images) == 0 || f.article.Images[0].ID != imageID {
		return "", editor.ErrNotFound
	}
	return f.article.Images[0].Key, nil
}

func (f *fakeEditing) ArticleImage(_ context.Context, _ editor.Actor, articleID, imageID int64) (editor.Image, error) {
	if f.article.ID != articleID || len(f.article.Images) == 0 || f.article.Images[0].ID != imageID {
		return editor.Image{}, editor.ErrNotFound
	}
	return f.article.Images[0], nil
}

type uploadEnv struct {
	*testServer
	fe  *fakeEditing
	dir *files.Dir
	raw string
}

func newUploadEnv(t *testing.T, fe *fakeEditing, fl *fakeLearn) *uploadEnv {
	t.Helper()
	raw := t.TempDir()
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	opts := Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: fe, Files: files.New(raw)}
	if fl != nil {
		opts.Learn = fl
	}
	return &uploadEnv{testServer: &testServer{h: NewHandler(opts), auth: fa}, fe: fe, dir: files.New(raw), raw: raw}
}

func (e *uploadEnv) stored() int {
	entries, _ := os.ReadDir(filepath.Join(e.raw, "files"))
	return len(entries)
}

func (e *uploadEnv) upload(path, token, field, filename string, data []byte) *httptest.ResponseRecorder {
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	_ = mw.WriteField("note", "ignored")
	if field != "" {
		part, _ := mw.CreateFormFile(field, filename)
		_, _ = part.Write(data)
	}
	_ = mw.Close()
	r := httptest.NewRequest("POST", path, &body)
	r.Header.Set("Content-Type", mw.FormDataContentType())
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return e.do(withSession(r, plainSessionCookie, token))
}

func pngBytes(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 5, 5))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func TestIsUploadPath(t *testing.T) {
	for p, want := range map[string]bool{
		"/admin/tasks/3/files": true, "/admin/articles/12/images": true,
		"/admin/tasks/3": false, "/admin/tasks/x/files": false, "/admin/tasks//files": false, "/admin/tasks/3/files/4/delete": false,
		"/admin/articles/3/files": false, "/admin/tasks/3/images": false, "/tasks/3/files": false, "/admin/tasks/3/files/": false,
	} {
		if got := isUploadPath(p); got != want {
			t.Errorf("isUploadPath(%q) = %v", p, got)
		}
	}
}

func TestTaskFileUpload(t *testing.T) {
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Status: "published", AuthorID: 7, Title: learn.Text{UK: "Т"}}}
	e := newUploadEnv(t, fe, nil)

	w := e.upload("/admin/tasks/3/files", authorTok, "file", `..\..\evil/dump.pcap`, []byte("PCAPDATA"))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/tasks/3?done=uploaded" {
		t.Fatalf("upload: %d %q", w.Code, w.Header().Get("Location"))
	}
	if e.stored() != 1 {
		t.Fatalf("the bytes must be on disk: %d", e.stored())
	}
	if len(fe.added) != 1 || !strings.Contains(fe.added[0], "dump.pcap") {
		t.Errorf("the name goes to the rules: %v", fe.added)
	}

	// A refusal by the rules leaves no bytes behind.
	fe.addErr = editor.ErrLimit
	w = e.upload("/admin/tasks/3/files", authorTok, "file", "more.bin", []byte("x"))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "20 файлів") {
		t.Errorf("the limit: %d", w.Code)
	}
	if e.stored() != 1 {
		t.Errorf("a refused file must not stay: %d", e.stored())
	}
	fe.addErr = nil

	// No file, an empty file, and a file in a field of another name.
	for name, w := range map[string]*httptest.ResponseRecorder{
		"no part":    e.upload("/admin/tasks/3/files", authorTok, "", "", nil),
		"empty":      e.upload("/admin/tasks/3/files", authorTok, "file", "empty.txt", nil),
		"wrong name": e.upload("/admin/tasks/3/files", authorTok, "other", "a.txt", []byte("x")),
	} {
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Файл не отримано") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if e.stored() != 1 {
		t.Errorf("nothing may be kept for these: %d", e.stored())
	}

	// Somebody else's task: nothing is read, nothing is written.
	before := e.stored()
	if w := e.upload("/admin/tasks/99/files", authorTok, "file", "a.txt", []byte("x")); w.Code != http.StatusNotFound {
		t.Errorf("foreign task: %d", w.Code)
	}
	if e.stored() != before {
		t.Error("bytes were stored for a task the person may not change")
	}
	// A student may not upload at all, a guest is sent to sign in.
	if w := e.upload("/admin/tasks/3/files", studentTok, "file", "a.txt", []byte("x")); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
	r := httptest.NewRequest("POST", "/admin/tasks/3/files", strings.NewReader(""))
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	if w := e.do(r); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	// An archived task takes no files.
	fe.task.Status = "archived"
	if w := e.upload("/admin/tasks/3/files", authorTok, "file", "a.txt", []byte("x")); w.Code != http.StatusConflict || e.stored() != before {
		t.Errorf("archived: %d, stored %d", w.Code, e.stored())
	}
}

func TestTaskFileTooLargeLeavesNothing(t *testing.T) {
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Status: "draft", AuthorID: 7}}
	e := newUploadEnv(t, fe, nil)
	big := make([]byte, editor.MaxFileBytes+1)
	w := e.upload("/admin/tasks/3/files", authorTok, "file", "big.bin", big)
	if w.Code != http.StatusRequestEntityTooLarge || !strings.Contains(w.Body.String(), "завеликий") {
		t.Errorf("too large: %d", w.Code)
	}
	if e.stored() != 0 {
		t.Errorf("an oversized file left %d files on disk", e.stored())
	}
	// A whole request far over the limit is cut off as well.
	huge := make([]byte, editor.MaxFileBytes+2<<20)
	if w := e.upload("/admin/tasks/3/files", authorTok, "file", "huge.bin", huge); w.Code != http.StatusRequestEntityTooLarge || e.stored() != 0 {
		t.Errorf("a huge request: %d, stored %d", w.Code, e.stored())
	}
}

func TestTaskFileDelete(t *testing.T) {
	fe := &fakeEditing{task: editor.Task{ID: 3, Slug: "t", Status: "published", AuthorID: 7}}
	e := newUploadEnv(t, fe, nil)
	key, _, err := e.dir.Save(strings.NewReader("data"), 100)
	if err != nil {
		t.Fatal(err)
	}
	fe.task.Files = []editor.File{{ID: 5, Name: "a.txt", Key: key}}
	post := func(path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("POST", path, nil)
		r.Header.Set("Sec-Fetch-Site", "same-origin")
		return e.do(withSession(r, plainSessionCookie, token))
	}
	if w := post("/admin/tasks/3/files/6/delete", authorTok); w.Code != http.StatusNotFound || e.stored() != 1 {
		t.Errorf("a file that is not there: %d", w.Code)
	}
	if w := post("/admin/tasks/3/files/5/delete", studentTok); w.Code != http.StatusForbidden || e.stored() != 1 {
		t.Errorf("student: %d", w.Code)
	}
	w := post("/admin/tasks/3/files/5/delete", authorTok)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/tasks/3?done=removed" || e.stored() != 0 {
		t.Errorf("delete: %d %q stored %d", w.Code, w.Header().Get("Location"), e.stored())
	}
}

func TestImageUploadKeepsOnlyRealPictures(t *testing.T) {
	fe := &fakeEditing{article: editor.Article{ID: 2, Slug: "a", Status: "draft", AuthorID: 7, Title: learn.Text{UK: "Т"}}}
	e := newUploadEnv(t, fe, nil)

	w := e.upload("/admin/articles/2/images", authorTok, "file", "x.png", pngBytes(t))
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/admin/articles/2?done=uploaded" || e.stored() != 1 {
		t.Fatalf("a picture: %d %q stored %d", w.Code, w.Header().Get("Location"), e.stored())
	}
	// A script that is named like a picture, and a text file that claims to be one.
	for name, data := range map[string][]byte{
		"svg":  []byte(`<svg xmlns="http://www.w3.org/2000/svg"><script>alert(1)</script></svg>`),
		"html": []byte("<script>alert(1)</script>"),
		"text": []byte("just text"),
		"cut":  pngBytes(t)[:12],
	} {
		w := e.upload("/admin/articles/2/images", authorTok, "file", "photo.png", data)
		if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "не зображення") {
			t.Errorf("%s: %d", name, w.Code)
		}
	}
	if e.stored() != 1 {
		t.Errorf("only the real picture stays: %d", e.stored())
	}
	// When the rules say no, the bytes are removed.
	fe.addErr = editor.ErrLimit
	if w := e.upload("/admin/articles/2/images", authorTok, "file", "x.png", pngBytes(t)); w.Code != http.StatusUnprocessableEntity || e.stored() != 1 {
		t.Errorf("limit: %d stored %d", w.Code, e.stored())
	}
	fe.addErr = nil
	if w := e.upload("/admin/articles/9/images", authorTok, "file", "x.png", pngBytes(t)); w.Code != http.StatusNotFound || e.stored() != 1 {
		t.Errorf("foreign article: %d", w.Code)
	}
}

func TestPicturesAreServedSafely(t *testing.T) {
	fe := &fakeEditing{article: editor.Article{ID: 2, Slug: "a", Status: "draft", AuthorID: 7, Title: learn.Text{UK: "Т"}}}
	fl := &fakeLearn{}
	e := newUploadEnv(t, fe, fl)
	key, _, kind, err := e.dir.SaveImage(bytes.NewReader(pngBytes(t)), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	fe.article.Images = []editor.Image{{ID: 4, ContentType: kind, Key: key}}
	fl.image = learn.Image{ID: 4, ContentType: kind, Key: key}

	check := func(w *httptest.ResponseRecorder, cache string) {
		t.Helper()
		h := w.Header()
		if w.Code != 200 || h.Get("Content-Type") != "image/png" || h.Get("X-Content-Type-Options") != "nosniff" ||
			!strings.Contains(h.Get("Content-Security-Policy"), "sandbox") || !strings.Contains(h.Get("Cache-Control"), cache) ||
			h.Get("Content-Disposition") != "" {
			t.Errorf("headers: %d %v", w.Code, h)
		}
	}
	// The editor sees it, as a draft too; a student and a guest do not.
	w := e.do(withSession(httptest.NewRequest("GET", "/admin/articles/2/images/4", nil), plainSessionCookie, authorTok))
	check(w, "no-store")
	if w := e.do(withSession(httptest.NewRequest("GET", "/admin/articles/2/images/4", nil), plainSessionCookie, studentTok)); w.Code != http.StatusForbidden {
		t.Errorf("student: %d", w.Code)
	}
	if w := e.do(httptest.NewRequest("GET", "/admin/articles/2/images/4", nil)); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	if w := e.do(withSession(httptest.NewRequest("GET", "/admin/articles/2/images/77", nil), plainSessionCookie, authorTok)); w.Code != http.StatusNotFound {
		t.Errorf("no such picture: %d", w.Code)
	}
	// Readers get it from the public address while the article is published, and a guest may.
	check(e.do(httptest.NewRequest("GET", "/articles/a/images/4", nil)), "public")
	fl.err = learn.ErrNotFound
	if w := e.do(httptest.NewRequest("GET", "/articles/a/images/4", nil)); w.Code != http.StatusNotFound {
		t.Errorf("an unpublished article's picture: %d", w.Code)
	}
	for _, id := range []string{"0", "-1", "abc"} {
		fl.err = nil
		if w := e.do(httptest.NewRequest("GET", "/articles/a/images/"+id, nil)); w.Code != http.StatusNotFound {
			t.Errorf("id %q: %d", id, w.Code)
		}
	}
}

func TestMarkdownPicturesPointToTheArticle(t *testing.T) {
	html, _ := renderWithImages("![схема](img:12)\n\n![x](img:12abc)\n\n![y](https://example.org/a.png)\n\n![z](img:)", false, "/articles/a/images/")
	if !strings.Contains(html, `src="/articles/a/images/12"`) || !strings.Contains(html, `alt="схема"`) {
		t.Errorf("a picture of the article: %s", html)
	}
	if strings.Contains(html, `/articles/a/images/12abc`) || strings.Contains(html, `images/"`) {
		t.Errorf("only plain numbers are pictures: %s", html)
	}
	// Without a base (a new article) the text is left as written, and nothing points anywhere.
	plain, _ := renderWithImages("![a](img:1)", false, "")
	if strings.Contains(plain, "/images/") {
		t.Errorf("no base, no rewriting: %s", plain)
	}
}

func TestHumanSizeAndImageRows(t *testing.T) {
	ts := newEditorServer(&fakeEditing{article: editor.Article{ID: 2, Slug: "a", Status: "draft", AuthorID: 7, Title: learn.Text{UK: "Т"},
		Body: learn.Text{UK: "![](img:4)"}, Images: []editor.Image{{ID: 4, ContentType: "image/png", Size: 2048}, {ID: 5, ContentType: "image/gif", Size: 3 << 20}}}})
	body := asAuthor(ts, "GET", "/admin/articles/2", nil).Body.String()
	// Without a data directory the form takes no uploads, but still lists what is there.
	if !strings.Contains(body, "2.0 КБ") || !strings.Contains(body, "3.0 МБ") || !strings.Contains(body, "![](img:4)") || !strings.Contains(body, "Використано в тексті") {
		t.Errorf("the list of pictures: %s", body)
	}
	if strings.Contains(body, `type="file"`) {
		t.Error("no upload field without a data directory")
	}
}
