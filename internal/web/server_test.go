package web

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

type pinger struct{ err error }

func (p pinger) Ping(context.Context) error { return p.err }

func handler(db pinger) http.Handler {
	return NewHandler(Options{Log: slog.New(slog.DiscardHandler), DB: db})
}

func do(t *testing.T, h http.Handler, r *http.Request) *httptest.ResponseRecorder {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func get(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	return do(t, handler(pinger{}), httptest.NewRequest("GET", path, nil))
}

func post(path string, form url.Values) *http.Request {
	r := httptest.NewRequest("POST", path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return r
}

// Access is denied by default: the router must hold nothing but the listed
// routes, and each of them must say who may use it.
func TestEveryRouteDeclaresAccess(t *testing.T) {
	s := &server{Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}}}
	r := chi.NewRouter()
	var listed []string
	for _, rt := range s.routes() {
		if rt.access < open {
			t.Errorf("%s %s has no access level", rt.method, rt.pattern)
		}
		r.Method(rt.method, rt.pattern, rt.handler)
		listed = append(listed, rt.method+" "+rt.pattern)
	}
	var served []string
	walk := func(method, pattern string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		served = append(served, method+" "+pattern)
		return nil
	}
	if err := chi.Walk(r, walk); err != nil {
		t.Fatal(err)
	}
	slices.Sort(listed)
	slices.Sort(served)
	if !slices.Equal(listed, served) {
		t.Errorf("router %v differs from the route list %v", served, listed)
	}
}

func TestPagesAndStatuses(t *testing.T) {
	for path, want := range map[string]int{
		"/":                       http.StatusOK,
		"/healthz":                http.StatusOK,
		"/readyz":                 http.StatusOK,
		"/static/app.css":         http.StatusOK,
		"/static/mark.svg":        http.StatusOK,
		"/static/":                http.StatusNotFound,
		"/static/nothing.css":     http.StatusNotFound,
		"/static/../../server.go": http.StatusNotFound,
		"/missing":                http.StatusNotFound,
	} {
		if got := get(t, path).Code; got != want {
			t.Errorf("GET %s = %d, want %d", path, got, want)
		}
	}
	if got := do(t, handler(pinger{}), httptest.NewRequest("DELETE", "/", nil)).Code; got != http.StatusMethodNotAllowed {
		t.Errorf("DELETE / = %d, want 405", got)
	}
}

func TestReadyzFollowsTheDatabase(t *testing.T) {
	w := do(t, handler(pinger{errors.New("password=secret refused")}), httptest.NewRequest("GET", "/readyz", nil))
	if w.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "secret") {
		t.Error("the database error reached the client")
	}
}

func TestSecurityHeaders(t *testing.T) {
	for _, path := range []string{"/", "/missing", "/static/app.css"} {
		h := get(t, path).Header()
		csp := h.Get("Content-Security-Policy")
		if !strings.Contains(csp, "default-src 'self'") || strings.Contains(csp, "unsafe") {
			t.Errorf("%s: CSP = %q", path, csp)
		}
		if h.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", path)
		}
		if h.Get("X-Robots-Tag") != "noindex, nofollow" {
			t.Errorf("%s: open to search engines", path)
		}
	}
}

// The policy forbids inline code, so the pages must not contain any.
func TestPagesHaveNoInlineCode(t *testing.T) {
	body := get(t, "/").Body.String()
	for _, bad := range []string{"<style", " style=", " onclick=", " onsubmit=", "javascript:", "http://", "https://"} {
		if strings.Contains(body, bad) {
			t.Errorf("page contains %q", bad)
		}
	}
	// Scripts come from our own files only.
	for _, part := range strings.Split(body, "<script")[1:] {
		if !strings.HasPrefix(part, ` src="/static/`) {
			t.Errorf("inline script: <script%.40s", part)
		}
	}
}

func TestCrossOriginPostIsRefused(t *testing.T) {
	r := post("/preferences", url.Values{"theme": {"dark"}})
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := do(t, handler(pinger{}), r)
	if w.Code != http.StatusForbidden || len(w.Result().Cookies()) != 0 {
		t.Errorf("status = %d, cookies = %v", w.Code, w.Result().Cookies())
	}
	if w.Header().Get("Content-Security-Policy") == "" {
		t.Error("the refusal has no security headers")
	}
}

func TestPreferences(t *testing.T) {
	r := post("/preferences", url.Values{"lang": {"en"}, "next": {"/"}})
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	w := do(t, handler(pinger{}), r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Fatalf("status = %d, location = %q", w.Code, w.Header().Get("Location"))
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Value != "en" || !cookies[0].HttpOnly {
		t.Fatalf("cookies = %v", cookies)
	}

	back := httptest.NewRequest("GET", "/", nil)
	back.AddCookie(cookies[0])
	if body := do(t, handler(pinger{}), back).Body.String(); !strings.Contains(body, `lang="en"`) {
		t.Error("the stored language is not used")
	}

	w = do(t, handler(pinger{}), post("/preferences", url.Values{"lang": {"xx"}, "theme": {"neon"}}))
	if len(w.Result().Cookies()) != 0 {
		t.Errorf("unknown values were stored: %v", w.Result().Cookies())
	}
}

func TestRedirectStaysOnThisSite(t *testing.T) {
	for _, next := range []string{"", "https://evil.example", "//evil.example", `/\evil.example`, "evil.example", "/\r\nSet-Cookie: x", "/\t/evil.example"} {
		if got := localPath(next); got != "/" {
			t.Errorf("localPath(%q) = %q", next, got)
		}
	}
	if got := localPath("/tasks/backup?from=1"); got != "/tasks/backup?from=1" {
		t.Errorf("local path changed to %q", got)
	}
}

func TestOversizedBodyIsRefused(t *testing.T) {
	w := do(t, handler(pinger{}), post("/preferences", url.Values{"next": {strings.Repeat("a", maxFormBytes)}}))
	if w.Code != http.StatusBadRequest {
		t.Errorf("status = %d", w.Code)
	}
}

func TestLanguage(t *testing.T) {
	for header, want := range map[string]string{
		"": "uk", "en-US,en;q=0.9": "en", "uk-UA,uk;q=0.9,en;q=0.8": "uk",
		"de-DE,de;q=0.9,en;q=0.5": "en", "fr": "uk",
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.Header.Set("Accept-Language", header)
		if got := language(r); got != want {
			t.Errorf("Accept-Language %q = %q, want %q", header, got, want)
		}
	}
}

func TestPanicBecomesErrorPage(t *testing.T) {
	s := &server{Options{Log: slog.New(slog.DiscardHandler)}}
	h := s.recoverPanics(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("internal detail") }))
	w := do(t, h, httptest.NewRequest("GET", "/", nil))
	if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), "internal detail") {
		t.Errorf("status = %d", w.Code)
	}
}

func TestBothLanguagesHaveTheSameTexts(t *testing.T) {
	for key := range views.Texts["uk"] {
		if views.Texts["en"][key] == "" {
			t.Errorf("en is missing %q", key)
		}
	}
	if len(views.Texts["en"]) != len(views.Texts["uk"]) {
		t.Error("the languages differ in size")
	}
}

// Every text key written in a template exists in both languages: a missing key
// would show up on the page as the key itself.
func TestTemplatesUseKnownTextKeys(t *testing.T) {
	files, err := filepath.Glob("views/*.templ")
	if err != nil || len(files) == 0 {
		t.Fatalf("no templates found: %v", err)
	}
	re := regexp.MustCompile(`\.Tf?\("([a-z0-9.]+)"[,)]`)
	for _, f := range files {
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			for _, lang := range []string{"uk", "en"} {
				if views.Texts[lang][m[1]] == "" {
					t.Errorf("%s: key %q has no %s text", f, m[1], lang)
				}
			}
		}
	}
}
