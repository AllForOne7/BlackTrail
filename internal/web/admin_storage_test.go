package web

import (
	"context"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/sweep"
)

type fakeSweep struct {
	rep   sweep.Report
	ver   sweep.VerifyReport
	modes []sweep.Mode
	asked []sweep.Actor
	err   error
}

func (f *fakeSweep) RunAs(_ context.Context, a sweep.Actor, m sweep.Mode) (sweep.Report, error) {
	if a.Role != "admin" {
		return sweep.Report{}, sweep.ErrNotFound
	}
	f.modes, f.asked = append(f.modes, m), append(f.asked, a)
	r := f.rep
	r.Delete = m.Delete
	return r, f.err
}
func (f *fakeSweep) VerifyAs(_ context.Context, a sweep.Actor) (sweep.VerifyReport, error) {
	if a.Role != "admin" {
		return sweep.VerifyReport{}, sweep.ErrNotFound
	}
	return f.ver, f.err
}
func (f *fakeSweep) MinAge() time.Duration { return 36 * time.Hour }

func newStorageServer(t *testing.T, fs *fakeSweep) *testServer {
	t.Helper()
	fa := newFakeAuth()
	fa.signIn(studentTok, "stu", "student")
	fa.signIn(authorTok, "iryna", "author")
	fa.signIn(adminTok, "boss", "admin")
	opts := Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: fa, Editor: &fakeEditing{}, Files: files.New(t.TempDir()), Library: &fakeLibrary{}}
	if fs != nil {
		opts.Sweep = fs
	}
	return &testServer{h: NewHandler(opts), auth: fa}
}

func TestStoragePageIsForAdministrators(t *testing.T) {
	fs := &fakeSweep{}
	ts := newStorageServer(t, fs)
	if w := call(ts, "", "GET", "/admin/files/storage", nil); w.Code != http.StatusSeeOther {
		t.Errorf("guest: %d", w.Code)
	}
	for _, tok := range []string{studentTok, authorTok} {
		if w := call(ts, tok, "GET", "/admin/files/storage", nil); w.Code != http.StatusForbidden {
			t.Errorf("%s page: %d", tok[:5], w.Code)
		}
		if w := call(ts, tok, "POST", "/admin/files/storage", url.Values{"action": {"clean"}}); w.Code != http.StatusForbidden {
			t.Errorf("%s run: %d", tok[:5], w.Code)
		}
	}
	if len(fs.modes) != 0 {
		t.Fatal("a run was started by somebody who is not an administrator")
	}
	w := call(ts, adminTok, "GET", "/admin/files/storage", nil)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "36 год.") {
		t.Errorf("admin: %d", w.Code)
	}
	// Without the service the page does not exist.
	if w := call(newStorageServer(t, nil), adminTok, "GET", "/admin/files/storage", nil); w.Code != http.StatusNotFound {
		t.Errorf("no service: %d", w.Code)
	}
	// The library item route still works beside it.
	if w := call(ts, adminTok, "GET", "/admin/files/file/1", nil); w.Code != http.StatusNotFound {
		t.Errorf("item: %d", w.Code)
	}
}

func TestStorageRuns(t *testing.T) {
	fs := &fakeSweep{rep: sweep.Report{Scanned: 7, Referenced: 3, Young: 1, Foreign: 1, Orphans: 2, OrphanSize: 2048, StaleTemp: 1,
		Listed: []sweep.Orphan{{Name: strings.Repeat("c", 32), Size: 2048, ModTime: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}, {Name: "tmp-77", Size: 1, Temp: true}},
	}}
	ts := newStorageServer(t, fs)
	w := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"check"}})
	if w.Code != 200 || len(fs.modes) != 1 || fs.modes[0].Delete || fs.modes[0].Force {
		t.Fatalf("check: %d %+v", w.Code, fs.modes)
	}
	body := w.Body.String()
	for _, want := range []string{strings.Repeat("c", 32), "tmp-77", "нічого не видалено", "2.0 КБ"} {
		if !strings.Contains(body, want) {
			t.Errorf("check page lacks %q", want)
		}
	}
	if strings.Contains(body, "Видалено") && strings.Contains(body, "Не вдалося видалити") {
		t.Error("a dry run shows removal counts")
	}
	if fs.asked[0].Handle != "boss" || fs.asked[0].Role != "admin" {
		t.Errorf("actor: %+v", fs.asked[0])
	}
	// Removal: never forced from the web.
	fs.rep.Removed, fs.rep.RemovedSize = 2, 2049
	w = call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"clean"}, "force": {"1"}})
	if w.Code != 200 || !fs.modes[1].Delete || fs.modes[1].Force || !strings.Contains(w.Body.String(), "Видалено") {
		t.Errorf("clean: %d %+v", w.Code, fs.modes)
	}
	// Refused and busy.
	fs.rep = sweep.Report{Orphans: 30, Refused: sweep.RefusedSuspicious}
	if b := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"clean"}}).Body.String(); !strings.Contains(b, "понад половина") {
		t.Error("refusal is not explained")
	}
	fs.rep = sweep.Report{Busy: true}
	if b := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"check"}}).Body.String(); !strings.Contains(b, "Інша перевірка") {
		t.Error("busy is not explained")
	}
	// Garbage and failures.
	for _, a := range []string{"", "drop", "CLEAN"} {
		if w := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {a}}); w.Code != http.StatusBadRequest {
			t.Errorf("action %q: %d", a, w.Code)
		}
	}
	fs.err = context.DeadlineExceeded
	w = call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"check"}})
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "deadline") {
		t.Errorf("failure: %d", w.Code)
	}
}

func TestStorageVerify(t *testing.T) {
	fs := &fakeSweep{ver: sweep.VerifyReport{Checked: 9, Count: 3, Missing: []sweep.Problem{
		{Ref: sweep.Ref{Kind: "file", ID: 4, Key: "secretkey"}, Reason: "missing"},
		{Ref: sweep.Ref{Kind: "image", ID: 5}, Reason: "not a plain file"},
	}}}
	ts := newStorageServer(t, fs)
	b := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"verify"}}).Body.String()
	for _, want := range []string{"Перевірено записів: 9", "Файли завдань №4", "Зображення статей №5", "файлу немає", "це не звичайний файл", "і ще 1"} {
		if !strings.Contains(b, want) {
			t.Errorf("verify page lacks %q", want)
		}
	}
	if strings.Contains(b, "secretkey") {
		t.Error("a storage key is shown")
	}
	fs.ver = sweep.VerifyReport{Checked: 2}
	if b := call(ts, adminTok, "POST", "/admin/files/storage", url.Values{"action": {"verify"}}).Body.String(); !strings.Contains(b, "файл на місці") {
		t.Error("all-good message")
	}
}

// On a phone the sidebar is a short bar of icons, so the tools of an administrator are also on the dashboard.
func TestDashboardLinksTheToolsByRole(t *testing.T) {
	ts := newStorageServer(t, &fakeSweep{})
	admin := call(ts, adminTok, "GET", "/admin", nil).Body.String()
	for _, want := range []string{`class="grow" href="/admin/audit"`, `class="grow" href="/admin/files"`, `class="grow" href="/admin/users"`, `class="grow" href="/admin/attempts"`} {
		if !strings.Contains(admin, want) {
			t.Errorf("the administrator's dashboard lacks %s", want)
		}
	}
	author := call(ts, authorTok, "GET", "/admin", nil).Body.String()
	if !strings.Contains(author, `class="grow" href="/admin/attempts"`) {
		t.Error("the author's dashboard lacks the statistics")
	}
	for _, no := range []string{`href="/admin/audit"`, `href="/admin/files"`, `href="/admin/users"`} {
		if strings.Contains(author, no) {
			t.Errorf("the author's dashboard offers %s", no)
		}
	}
}
