package web

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/library"
)

type fakeLibrary struct {
	list     library.List
	filter   library.Filter
	items    map[string]library.Item
	removeAs map[string]error
	removed  []string
	keys     map[string]string
}

func (f *fakeLibrary) List(_ context.Context, a library.Actor, fl library.Filter) (library.List, error) {
	if a.Role != "admin" {
		return library.List{}, library.ErrNotFound
	}
	f.filter = fl
	out := f.list
	out.Filter = fl
	return out, nil
}
func (f *fakeLibrary) Find(_ context.Context, a library.Actor, kind string, id int64) (library.Item, error) {
	if a.Role != "admin" {
		return library.Item{}, library.ErrNotFound
	}
	if it, ok := f.items[fmt.Sprintf("%s/%d", kind, id)]; ok {
		return it, nil
	}
	return library.Item{}, library.ErrNotFound
}
func (f *fakeLibrary) Remove(_ context.Context, a library.Actor, kind string, id int64) (library.Removed, error) {
	if a.Role != "admin" {
		return library.Removed{}, library.ErrNotFound
	}
	k := fmt.Sprintf("%s/%d", kind, id)
	if err, ok := f.removeAs[k]; ok {
		return library.Removed{}, err
	}
	f.removed = append(f.removed, k)
	return library.Removed{Key: f.keys[k], Item: library.Item{Kind: kind, ID: id}}, nil
}

func newLibraryServer(t *testing.T, fl *fakeLibrary) (*testServer, string) {
	t.Helper()
	raw := t.TempDir()
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	h := NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{}, Files: files.New(raw), Library: fl})
	return &testServer{h: h, auth: fa}, raw
}

func TestLibraryPageAndRules(t *testing.T) {
	at := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	fl := &fakeLibrary{list: library.List{Total: 4, Page: 1, PageCount: 1, Totals: library.Totals{Files: 2, Images: 2, FileBytes: 2048, ImageBytes: 100},
		Items: []library.Item{
			{Kind: "file", ID: 1, Name: "<b>dump</b>.pcap", Size: 2048, At: at, UploaderID: 4, Uploader: "iryna", ParentID: 5, ParentTitle: learn.Text{UK: "Опубліковане"}, ParentStatus: "published"},
			{Kind: "file", ID: 2, Name: "draft.txt", Size: 10, At: at, ParentID: 6, ParentStatus: "draft"},
			{Kind: "image", ID: 3, Name: "", ContentType: "image/png", Size: 50, At: at, ParentID: 7, ParentStatus: "published", Referenced: true},
			{Kind: "image", ID: 4, Name: "free.png", ContentType: "image/webp", Size: 50, At: at, ParentID: 7, ParentStatus: "draft"},
		}}}
	ts, _ := newLibraryServer(t, fl)
	if w := call(ts, "", "GET", "/admin/files", nil); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	for _, tok := range []string{studentTok, authorTok} {
		if w := call(ts, tok, "GET", "/admin/files", nil); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", tok[:5], w.Code)
		}
		if w := call(ts, tok, "POST", "/admin/files/file/2/delete", url.Values{}); w.Code != http.StatusForbidden {
			t.Errorf("delete as %s: %d", tok[:5], w.Code)
		}
	}
	w := call(ts, adminTok, "GET", "/admin/files?q=dump&type=png&sort=size&page=1", nil)
	if w.Code != 200 {
		t.Fatal(w.Code)
	}
	if f := fl.filter; f.Query != "dump" || f.Type != "png" || f.Sort != "size" {
		t.Errorf("filter: %+v", f)
	}
	body := w.Body.String()
	for _, want := range []string{`href="/admin/tasks/5"`, `href="/admin/articles/7"`, `href="/admin/users/4"`, `href="/admin/files/image/3"`, "Зображення №3", "PNG", "WebP",
		"Завдання опубліковано", "Зображення вставлено в текст", "/admin/files/file/2/delete", "/admin/files/image/4/delete", "sort=name"} {
		if !strings.Contains(body, want) {
			t.Errorf("the page lacks %q", want)
		}
	}
	if strings.Contains(body, "<b>dump</b>") {
		t.Error("a file name is not escaped")
	}
	// A locked item has no delete form.
	for _, bad := range []string{"/admin/files/file/1/delete", "/admin/files/image/3/delete"} {
		if strings.Contains(body, bad) {
			t.Errorf("a locked item offers %q", bad)
		}
	}
	// Garbage does not break it; the empty state is shown.
	if w := call(ts, adminTok, "GET", "/admin/files?type=%00&sort=zzz&page=-4", nil); w.Code != 200 {
		t.Errorf("garbage: %d", w.Code)
	}
	fl.list = library.List{Page: 1, PageCount: 1}
	if b := call(ts, adminTok, "GET", "/admin/files", nil).Body.String(); !strings.Contains(b, "Файлів ще немає") {
		t.Error("empty state")
	}
	if b := call(ts, adminTok, "GET", "/admin/files?q=zzz", nil).Body.String(); !strings.Contains(b, "нічого не знайдено") {
		t.Error("empty filtered state")
	}
}

func TestLibraryRemoval(t *testing.T) {
	fl := &fakeLibrary{
		keys: map[string]string{},
		removeAs: map[string]error{
			"file/1":  &library.InUseError{Reason: library.ReasonPublished},
			"file/3":  &library.InUseError{Reason: library.ReasonArchived},
			"image/4": &library.InUseError{Reason: library.ReasonReferenced},
			"file/9":  library.ErrNotFound,
		},
		list: library.List{Page: 1, PageCount: 1},
	}
	ts, raw := newLibraryServer(t, fl)
	dir := files.New(raw)
	key, _, err := dir.Save(strings.NewReader("bytes"), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	fl.keys["file/2"] = key
	stored := func() int {
		entries, _ := os.ReadDir(filepath.Join(raw, "files"))
		return len(entries)
	}
	if stored() != 1 {
		t.Fatalf("setup: %d", stored())
	}
	// A refusal explains itself and keeps the bytes.
	for id, want := range map[string]string{"file/1": "завдання опубліковано", "file/3": "завдання в архіві", "image/4": "показує текст статті"} {
		w := call(ts, adminTok, "POST", "/admin/files/"+id+"/delete", url.Values{})
		if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), want) {
			t.Errorf("%s: %d", id, w.Code)
		}
	}
	if stored() != 1 || len(fl.removed) != 0 {
		t.Error("a refused removal changed something")
	}
	// An unknown item and bad paths are 404.
	for _, path := range []string{"/admin/files/file/9/delete", "/admin/files/file/0/delete", "/admin/files/file/x/delete", "/admin/files/weird/2/delete"} {
		if w := call(ts, adminTok, "POST", path, url.Values{}); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	// A removal deletes the record, then the bytes.
	w := call(ts, adminTok, "POST", "/admin/files/file/2/delete", url.Values{})
	if w.Code != http.StatusSeeOther || !strings.HasSuffix(w.Header().Get("Location"), "/admin/files?done=removed") {
		t.Fatalf("removal: %d %s", w.Code, w.Header().Get("Location"))
	}
	if stored() != 0 || len(fl.removed) != 1 || fl.removed[0] != "file/2" {
		t.Errorf("after removal: %d %v", stored(), fl.removed)
	}
	// Without the form header the request is refused by the CSRF check.
	r := httptestRequest("POST", "/admin/files/file/2/delete", adminTok)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	if w := ts.do(r); w.Code != http.StatusForbidden {
		t.Errorf("cross-site: %d", w.Code)
	}
}

func TestLibraryItemDownload(t *testing.T) {
	fl := &fakeLibrary{items: map[string]library.Item{}, list: library.List{Page: 1, PageCount: 1}}
	ts, raw := newLibraryServer(t, fl)
	dir := files.New(raw)
	fkey, _, _ := dir.Save(strings.NewReader("pcap bytes"), 1<<20)
	ikey, _, _, err := dir.SaveImage(strings.NewReader(string(pngBytes(t))), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	fl.items["file/1"] = library.Item{Kind: "file", ID: 1, Name: "dump.pcap", Key: fkey}
	fl.items["image/2"] = library.Item{Kind: "image", ID: 2, ContentType: "image/png", Key: ikey}
	w := call(ts, adminTok, "GET", "/admin/files/file/1", nil)
	if w.Code != 200 || w.Body.String() != "pcap bytes" || !strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment") || w.Header().Get("Content-Type") != "application/octet-stream" {
		t.Errorf("file: %d %v", w.Code, w.Header())
	}
	w = call(ts, adminTok, "GET", "/admin/files/image/2", nil)
	if w.Code != 200 || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("image: %d %v", w.Code, w.Header())
	}
	for _, path := range []string{"/admin/files/file/7", "/admin/files/weird/1", "/admin/files/image/x"} {
		if w := call(ts, adminTok, "GET", path, nil); w.Code != http.StatusNotFound {
			t.Errorf("%s: %d", path, w.Code)
		}
	}
	for _, tok := range []string{studentTok, authorTok} {
		if w := call(ts, tok, "GET", "/admin/files/file/1", nil); w.Code != http.StatusForbidden {
			t.Errorf("%s: %d", tok[:5], w.Code)
		}
	}
}
