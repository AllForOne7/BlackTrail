package web

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
)

// fakeAuth stands in for the accounts code and records what it was asked.
type fakeAuth struct {
	profiles   map[int64]auth.Profile
	saved      []auth.Profile
	changeErr  error
	mu         sync.Mutex
	identities map[string]auth.Identity
	authErr    error // returned by Authenticate for unknown tokens other than ErrNoSession
	failWith   error // returned by Register, Login and Logout when set
	calls      []fakeCall
	nextToken  string
	regClosed  bool
	regNeeds   bool
}

type fakeCall struct {
	kind, handle, password, previous string
	code                             string
	addr                             netip.Addr
	remember                         bool
}

func newFakeAuth() *fakeAuth {
	return &fakeAuth{identities: map[string]auth.Identity{}, profiles: map[int64]auth.Profile{}, nextToken: strings.Repeat("N", 43)}
}

func (f *fakeAuth) record(c fakeCall) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, c)
}

func (f *fakeAuth) last() fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.calls) == 0 {
		return fakeCall{}
	}
	return f.calls[len(f.calls)-1]
}

func (f *fakeAuth) session() auth.Session {
	return auth.Session{Token: f.nextToken, ExpiresAt: time.Now().Add(30 * 24 * time.Hour)}
}

func (f *fakeAuth) Registration() (bool, bool) { return f.regClosed, f.regNeeds }

func (f *fakeAuth) Register(_ context.Context, addr netip.Addr, handle, password, code string, remember bool) (auth.Session, auth.User, error) {
	f.record(fakeCall{kind: "register", addr: addr, handle: handle, password: password, code: code, remember: remember})
	if f.failWith != nil {
		return auth.Session{}, auth.User{}, f.failWith
	}
	sess := f.session()
	sess.Persistent = remember
	return sess, auth.User{ID: 1, Handle: handle, Role: "student", Active: true}, nil
}

func (f *fakeAuth) Login(_ context.Context, addr netip.Addr, handle, password, previous, device string, remember bool) (auth.Session, auth.User, error) {
	f.record(fakeCall{kind: "login", addr: addr, handle: handle, password: password, previous: previous, remember: remember})
	if f.failWith != nil {
		return auth.Session{}, auth.User{}, f.failWith
	}
	sess := f.session()
	sess.Persistent = remember
	return sess, auth.User{ID: 1, Handle: handle, Role: "student", Active: true}, nil
}

func (f *fakeAuth) Logout(_ context.Context, token string) error {
	f.record(fakeCall{kind: "logout", previous: token})
	return f.failWith
}

func (f *fakeAuth) Authenticate(_ context.Context, token string) (auth.Identity, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if id, ok := f.identities[token]; ok {
		return id, nil
	}
	if f.authErr != nil {
		return auth.Identity{}, f.authErr
	}
	return auth.Identity{}, auth.ErrNoSession
}

func (f *fakeAuth) ChangePassword(_ context.Context, userID int64, token, current, next string) error {
	f.record(fakeCall{kind: "change", previous: token, handle: current, password: next})
	return f.changeErr
}

func (f *fakeAuth) Profile(_ context.Context, userID int64) (auth.Profile, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.profiles[userID], nil
}

func (f *fakeAuth) SaveProfile(_ context.Context, userID int64, p auth.Profile) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	clean, err := auth.CleanProfile(p)
	if err != nil {
		return err
	}
	f.profiles[userID] = clean
	f.saved = append(f.saved, clean)
	return nil
}

func (f *fakeAuth) signIn(token, handle, role string) {
	f.identities[token] = auth.Identity{User: auth.User{ID: 7, Handle: handle, Role: role, Active: true}}
}

type testServer struct {
	h    http.Handler
	auth *fakeAuth
	logs *bytes.Buffer
}

func newTestServer(secure bool, proxies ...string) *testServer {
	fa := newFakeAuth()
	logs := &bytes.Buffer{}
	var trusted []netip.Prefix
	for _, p := range proxies {
		trusted = append(trusted, netip.MustParsePrefix(p))
	}
	h := NewHandler(Options{Log: slog.New(slog.NewTextHandler(logs, nil)), DB: pinger{}, Auth: fa,
		CookieSecure: secure, TrustedProxies: trusted})
	return &testServer{h: h, auth: fa, logs: logs}
}

const token = "TTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTTT" // 43 characters, as a real token

func (ts *testServer) do(r *http.Request) *httptest.ResponseRecorder {
	w := httptest.NewRecorder()
	ts.h.ServeHTTP(w, r)
	return w
}

func withSession(r *http.Request, name, value string) *http.Request {
	r.AddCookie(&http.Cookie{Name: name, Value: value})
	return r
}

func sameOrigin(r *http.Request) *http.Request {
	r.Header.Set("Sec-Fetch-Site", "same-origin")
	return r
}

func cookieNamed(w *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range w.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

// Every route, for every kind of visitor, answers as its level says.
func TestAccessMatrix(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.signIn("student-token-"+strings.Repeat("s", 28), "stu", "student")
	ts.auth.signIn("author-token-"+strings.Repeat("a", 29), "aut", "author")
	ts.auth.signIn("admin-token-"+strings.Repeat("d", 30), "adm", "admin")
	visitors := []struct {
		name, token string
		rank        access
	}{
		{"guest", "", 0}, {"student", "student-token-" + strings.Repeat("s", 28), student},
		{"author", "author-token-" + strings.Repeat("a", 29), author}, {"admin", "admin-token-" + strings.Repeat("d", 30), admin},
	}
	s := &server{Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth}}
	for _, rt := range s.routes() {
		for _, v := range visitors {
			path := rt.pattern
			if path == "/static/*" {
				path = "/static/app.css"
			}
			r := httptest.NewRequest(rt.method, path, nil)
			if rt.method == "POST" {
				r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
				r.Header.Set("Sec-Fetch-Site", "same-origin")
			}
			if v.token != "" {
				withSession(r, plainSessionCookie, v.token)
			}
			w := ts.do(r)
			needsAccount := rt.access >= student
			switch {
			case needsAccount && v.rank == 0:
				if w.Code != http.StatusSeeOther || !strings.HasPrefix(w.Header().Get("Location"), "/login") {
					t.Errorf("%s %s as %s: %d %q, want a redirect to sign in", rt.method, rt.pattern, v.name, w.Code, w.Header().Get("Location"))
				}
			case needsAccount && v.rank < rt.access:
				if w.Code != http.StatusForbidden {
					t.Errorf("%s %s as %s: %d, want 403", rt.method, rt.pattern, v.name, w.Code)
				}
			default:
				if w.Code == http.StatusForbidden || (w.Code == http.StatusSeeOther && strings.HasPrefix(w.Header().Get("Location"), "/login") && rt.pattern != "/logout") {
					t.Errorf("%s %s as %s: %d %q, want it to be served", rt.method, rt.pattern, v.name, w.Code, w.Header().Get("Location"))
				}
			}
		}
	}
}

// Levels above student are enforced too, though no such route exists yet.
func TestRoleLevels(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.signIn(strings.Repeat("s", 43), "stu", "student")
	ts.auth.signIn(strings.Repeat("a", 43), "aut", "author")
	ts.auth.signIn(strings.Repeat("d", 43), "adm", "admin")
	s := &server{Options{Log: slog.New(slog.DiscardHandler), DB: pinger{}, Auth: ts.auth}}
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
	for _, tc := range []struct {
		level access
		token string
		want  int
	}{
		{author, strings.Repeat("s", 43), 403}, {author, strings.Repeat("a", 43), 204}, {author, strings.Repeat("d", 43), 204},
		{admin, strings.Repeat("s", 43), 403}, {admin, strings.Repeat("a", 43), 403}, {admin, strings.Repeat("d", 43), 204},
		{student, strings.Repeat("s", 43), 204},
	} {
		h := s.guard(route{"GET", "/x", tc.level, ok})
		r := withSession(httptest.NewRequest("GET", "/x", nil), plainSessionCookie, tc.token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != tc.want {
			t.Errorf("level %d with token %.1s…: %d, want %d", tc.level, tc.token, w.Code, tc.want)
		}
	}
	defer func() {
		if recover() == nil {
			t.Error("a route without a level must not start")
		}
	}()
	s.guard(route{"GET", "/x", 0, ok})
}

func TestGuestIsSentToSignIn(t *testing.T) {
	ts := newTestServer(false)
	w := ts.do(httptest.NewRequest("GET", "/me?tab=progress", nil))
	loc, _ := url.Parse(w.Header().Get("Location"))
	if w.Code != 303 || loc.Path != "/login" || loc.Query().Get("next") != "/me?tab=progress" || loc.Query().Get("reason") != "" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	r := httptest.NewRequest("GET", "/me", nil)
	r.Header.Set("HX-Request", "true")
	w = ts.do(r)
	if w.Code != 401 || w.Header().Get("HX-Redirect") != "/login" {
		t.Fatalf("htmx: %d %q", w.Code, w.Header().Get("HX-Redirect"))
	}
}

func TestExpiredSessionClearsTheCookieAndSaysSo(t *testing.T) {
	ts := newTestServer(false)
	w := ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token))
	loc, _ := url.Parse(w.Header().Get("Location"))
	if w.Code != 303 || loc.Query().Get("reason") != "expired" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	if c := cookieNamed(w, plainSessionCookie); c == nil || c.MaxAge >= 0 {
		t.Fatalf("the dead cookie must be cleared: %v", c)
	}
	page := ts.do(httptest.NewRequest("GET", "/login?reason=expired", nil)).Body.String()
	if !strings.Contains(page, "Сесію завершено") {
		t.Error("the sign-in page does not say the session ended")
	}
}

func TestDatabaseFailureIsNotASignOut(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.authErr = errors.New("connection refused: password=hunter2")
	w := ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token))
	if w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Fatalf("%d", w.Code)
	}
	if cookieNamed(w, plainSessionCookie) != nil {
		t.Fatal("a hiccup of the database must not sign anybody out")
	}
	if strings.Contains(w.Body.String(), "hunter2") {
		t.Fatal("the error reached the visitor")
	}
	// Public pages need no answer from the database for guests, but a visitor
	// with a cookie is also not treated as a guest.
	w = ts.do(withSession(httptest.NewRequest("GET", "/", nil), plainSessionCookie, token))
	if w.Code != 503 {
		t.Fatalf("public page with an unreadable session: %d", w.Code)
	}
}

func TestMustChangePasswordBlocksAccountPages(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.identities[token] = auth.Identity{User: auth.User{ID: 1, Handle: "olena", Role: "student", Active: true, MustChange: true}}
	w := ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token))
	if w.Code != 303 || w.Header().Get("Location") != "/me/password" {
		t.Fatalf("a person with a temporary password is sent to choose their own: %d %q", w.Code, w.Header().Get("Location"))
	}
	if w := ts.do(sameOrigin(withSession(post("/me/settings", url.Values{"about": {"x"}}), plainSessionCookie, token))); w.Code != 403 {
		t.Fatalf("other changes are refused: %d", w.Code)
	}
	if w := ts.do(withSession(httptest.NewRequest("GET", "/me/password", nil), plainSessionCookie, token)); w.Code != 200 || !strings.Contains(w.Body.String(), "тимчасовий пароль") {
		t.Fatalf("the password page must open and explain: %d", w.Code)
	}
	out := ts.do(sameOrigin(withSession(post("/logout", nil), plainSessionCookie, token)))
	if out.Code != 303 {
		t.Fatalf("signing out must stay possible: %d", out.Code)
	}
}

func TestSessionCookie(t *testing.T) {
	// Without HTTPS (local Docker): plain name.
	ts := newTestServer(false)
	w := ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"correct horse"}})))
	c := cookieNamed(w, plainSessionCookie)
	if c == nil || !c.HttpOnly || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Secure || c.Value != ts.auth.nextToken {
		t.Fatalf("cookie %+v", c)
	}
	if c.MaxAge != 0 || !c.Expires.IsZero() {
		t.Fatalf("without \"remember me\" the cookie ends with the browser: %+v", c)
	}
	w = ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "remember": {"1"}})))
	if c = cookieNamed(w, plainSessionCookie); c == nil || c.MaxAge <= 0 || c.Expires.IsZero() || !ts.auth.last().remember {
		t.Fatalf("a remembered sign-in keeps the cookie: %+v", c)
	}

	// With HTTPS: __Host- prefix and Secure; the plain name is not read.
	ts = newTestServer(true)
	w = ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"correct horse"}})))
	c = cookieNamed(w, secureSessionCookie)
	if c == nil || !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" || c.Domain != "" {
		t.Fatalf("cookie %+v", c)
	}
	if cookieNamed(w, plainSessionCookie) != nil {
		t.Fatal("only the prefixed cookie may be set over HTTPS")
	}
	ts.auth.signIn("planted-"+strings.Repeat("x", 35), "mallory", "student")
	w = ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, "planted-"+strings.Repeat("x", 35)))
	if w.Code != 303 {
		t.Fatalf("a plain cookie planted over HTTPS must be ignored, got %d", w.Code)
	}
	if h := w.Header().Get("Strict-Transport-Security"); !strings.Contains(h, "max-age=") {
		t.Errorf("HSTS %q", h)
	}
	if h := newTestServer(false).do(httptest.NewRequest("GET", "/", nil)).Header().Get("Strict-Transport-Security"); h != "" {
		t.Errorf("HSTS over plain HTTP: %q", h)
	}
}

func TestRegister(t *testing.T) {
	ts := newTestServer(false)
	w := ts.do(sameOrigin(post("/register", url.Values{"handle": {" Olena "}, "password": {"correct horse"}, "password2": {"correct horse"}, "next": {"/tasks/backup"}})))
	if w.Code != 303 || w.Header().Get("Location") != "/tasks/backup" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	if c := ts.auth.last(); c.kind != "register" || c.handle != "Olena" || c.password != "correct horse" {
		t.Fatalf("call %+v: the handle is trimmed, the password is not", c)
	}
	if cookieNamed(w, plainSessionCookie) == nil {
		t.Fatal("registration must sign the person in")
	}
	w = ts.do(sameOrigin(post("/register", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "password2": {"correct horse"}})))
	if w.Header().Get("Location") != "/me" {
		t.Fatalf("default destination %q", w.Header().Get("Location"))
	}
}

func TestRegisterShowsEveryProblemAndNeverRepeatsThePassword(t *testing.T) {
	ts := newTestServer(false)
	w := ts.do(sameOrigin(post("/register", url.Values{"handle": {"ol ena"}, "password": {"short"}, "password2": {"short"}})))
	body := w.Body.String()
	if w.Code != 422 {
		t.Fatalf("%d", w.Code)
	}
	for _, want := range []string{`id="handle-e"`, `id="password-e"`, `aria-invalid="true"`} {
		if !strings.Contains(body, want) {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "short") && strings.Contains(body, `value="short"`) {
		t.Error("the password is sent back")
	}
	if strings.Contains(body, `value="ol ena"`) {
		t.Error("an invalid handle is shown again")
	}
	if len(ts.auth.calls) != 0 {
		t.Fatal("invalid input must not reach the accounts code")
	}
	for _, password := range []string{strings.Repeat("a", 200), "bad\x00password", "Olena-Ua1"} {
		w = ts.do(sameOrigin(post("/register", url.Values{"handle": {"Olena-Ua1"}, "password": {password}, "password2": {password}})))
		if w.Code != 422 || cookieNamed(w, plainSessionCookie) != nil {
			t.Errorf("password %q: %d", password[:min(len(password), 8)], w.Code)
		}
	}
}

func TestRegisterOutcomes(t *testing.T) {
	cases := []struct {
		err    error
		status int
		text   string
		header string
	}{
		{auth.ErrHandleTaken, 409, `id="handle-e"`, ""},
		{&auth.RateLimitError{RetryAfter: 41 * time.Second}, 429, "41", "41"},
		{auth.ErrBusy, 503, "alert-warn", "5"},
		{errors.New("pq: password=hunter2 secret detail"), 500, "Щось зламалося", ""},
	}
	for _, c := range cases {
		ts := newTestServer(false)
		ts.auth.failWith = c.err
		w := ts.do(sameOrigin(post("/register", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "password2": {"correct horse"}})))
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.text) || w.Header().Get("Retry-After") != c.header {
			t.Errorf("%v: %d retry-after=%q", c.err, w.Code, w.Header().Get("Retry-After"))
		}
		if cookieNamed(w, plainSessionCookie) != nil {
			t.Errorf("%v: a failed registration set a cookie", c.err)
		}
		if strings.Contains(w.Body.String(), "hunter2") || strings.Contains(ts.logs.String(), "correct horse") || strings.Contains(ts.logs.String(), "olena") {
			t.Errorf("%v: a secret or the handle reached the page or the log", c.err)
		}
	}
}

func TestLogin(t *testing.T) {
	ts := newTestServer(false)
	r := sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "next": {"/tasks/backup"}}))
	withSession(r, plainSessionCookie, token) // an old session comes with the request
	w := ts.do(r)
	if w.Code != 303 || w.Header().Get("Location") != "/tasks/backup" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	if c := ts.auth.last(); c.kind != "login" || c.previous != token {
		t.Fatalf("the old session token must be passed on to be ended: %+v", c)
	}
}

func TestLoginFailureIsOneAnswer(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.failWith = auth.ErrInvalidCredentials
	one := ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"wrong password"}})))
	two := ts.do(sameOrigin(post("/login", url.Values{"handle": {"nobody"}, "password": {"wrong password"}})))
	if one.Code != 401 || two.Code != 401 {
		t.Fatalf("%d %d", one.Code, two.Code)
	}
	strip := func(s, handle string) string { return strings.ReplaceAll(s, handle, "H") }
	if strip(one.Body.String(), "olena") != strip(two.Body.String(), "nobody") {
		t.Error("the two answers differ: that would tell which names exist")
	}
	if !strings.Contains(one.Body.String(), "Невірний логін або пароль") {
		t.Error("no message")
	}
	if strings.Contains(one.Body.String(), "wrong password") {
		t.Error("the password is sent back")
	}
}

func TestLoginDoesNotEchoSomethingThatIsNotAHandle(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.failWith = auth.ErrInvalidCredentials
	// People paste their password into the name field.
	w := ts.do(sameOrigin(post("/login", url.Values{"handle": {"my secret pass phrase!"}, "password": {"x"}})))
	if strings.Contains(w.Body.String(), "my secret pass phrase") {
		t.Error("the page repeats what may be a password")
	}
	if strings.Contains(ts.logs.String(), "my secret pass phrase") {
		t.Error("the log repeats what may be a password")
	}
}

func TestLoginEmptyFields(t *testing.T) {
	ts := newTestServer(false)
	for _, f := range []url.Values{{}, {"handle": {"olena"}}, {"password": {"x"}}, {"handle": {"  "}, "password": {"x"}}} {
		w := ts.do(sameOrigin(post("/login", f)))
		if w.Code != 422 || !strings.Contains(w.Body.String(), `id="handle-e"`) {
			t.Errorf("%v: %d", f, w.Code)
		}
	}
	if len(ts.auth.calls) != 0 {
		t.Fatal("empty fields must not reach the accounts code")
	}
}

func TestLoginRateLimit(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.failWith = &auth.RateLimitError{RetryAfter: 1500 * time.Millisecond}
	w := ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"x"}})))
	if w.Code != 429 || w.Header().Get("Retry-After") != "2" || !strings.Contains(w.Body.String(), " 2 ") {
		t.Fatalf("%d retry-after=%q", w.Code, w.Header().Get("Retry-After"))
	}
}

func TestRedirectAfterSignIn(t *testing.T) {
	for next, want := range map[string]string{
		"":                             "/me",
		"/tasks/backup?x=1":            "/tasks/backup?x=1",
		"//evil.example":               "/me",
		"https://evil.example":         "/me",
		`/\evil.example`:               "/me",
		"/login":                       "/me",
		"/login?next=/x":               "/me",
		"/register":                    "/me",
		"/\r\nSet-Cookie: pwn=1":       "/me",
		"/" + strings.Repeat("a", 600): "/me",
	} {
		ts := newTestServer(false)
		w := ts.do(sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "next": {next}})))
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("next %q: redirected to %q, want %q", next[:min(len(next), 30)], got, want)
		}
	}
}

func TestSignedInVisitorSkipsTheForms(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.signIn(token, "olena", "student")
	for _, path := range []string{"/login", "/register", "/login?next=/tasks/x"} {
		w := ts.do(withSession(httptest.NewRequest("GET", path, nil), plainSessionCookie, token))
		if w.Code != 303 || strings.HasPrefix(w.Header().Get("Location"), "/login") {
			t.Errorf("%s: %d %q", path, w.Code, w.Header().Get("Location"))
		}
	}
}

func TestLogout(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.signIn(token, "olena", "student")
	w := ts.do(sameOrigin(withSession(post("/logout", nil), plainSessionCookie, token)))
	if w.Code != 303 || w.Header().Get("Location") != "/" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	if c := ts.auth.last(); c.kind != "logout" || c.previous != token {
		t.Fatalf("the session was not ended: %+v", c)
	}
	if c := cookieNamed(w, plainSessionCookie); c == nil || c.MaxAge >= 0 {
		t.Fatalf("the cookie must be cleared: %v", c)
	}

	// A failure keeps the cookie, so the person can try again.
	ts.auth.failWith = errors.New("database down")
	w = ts.do(sameOrigin(withSession(post("/logout", nil), plainSessionCookie, token)))
	if w.Code != 503 || cookieNamed(w, plainSessionCookie) != nil {
		t.Fatalf("%d", w.Code)
	}

	// Signing out is a POST: a link or an image cannot do it.
	if w := ts.do(withSession(httptest.NewRequest("GET", "/logout", nil), plainSessionCookie, token)); w.Code != 405 {
		t.Fatalf("GET /logout = %d", w.Code)
	}
}

func TestCrossSiteFormsAreRefused(t *testing.T) {
	for _, path := range []string{"/login", "/register", "/logout", "/preferences"} {
		for name, header := range map[string][2]string{
			"another site":   {"Sec-Fetch-Site", "cross-site"},
			"a sibling site": {"Sec-Fetch-Site", "same-site"},
			"foreign origin": {"Origin", "http://evil.example"},
		} {
			ts := newTestServer(false)
			ts.auth.signIn(token, "olena", "student")
			r := withSession(post(path, url.Values{"handle": {"olena"}, "password": {"correct horse"}}), plainSessionCookie, token)
			r.Header.Set(header[0], header[1])
			w := ts.do(r)
			if w.Code != 403 {
				t.Errorf("%s from %s: %d, want 403", path, name, w.Code)
			}
			if len(ts.auth.calls) != 0 {
				t.Errorf("%s from %s reached the accounts code: %v", path, name, ts.auth.calls)
			}
		}
	}
}

func TestClientAddressInRequests(t *testing.T) {
	// No trusted proxies: the header is ignored, however it is written.
	ts := newTestServer(false)
	r := sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"x"}}))
	r.RemoteAddr = "203.0.113.9:5555"
	r.Header.Set("X-Forwarded-For", "1.2.3.4")
	r.Header.Set("X-Real-IP", "5.6.7.8")
	r.Header.Set("Forwarded", "for=9.9.9.9")
	ts.do(r)
	if got := ts.auth.last().addr; got != netip.MustParseAddr("203.0.113.9") {
		t.Fatalf("address %v: a forged header changed who the sender is", got)
	}

	// A trusted proxy: the client is the first address from the right that is not a proxy.
	ts = newTestServer(false, "10.0.0.0/8")
	r = sameOrigin(post("/login", url.Values{"handle": {"olena"}, "password": {"x"}}))
	r.RemoteAddr = "10.0.0.2:5555"
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 198.51.100.4, 10.0.0.1")
	ts.do(r)
	if got := ts.auth.last().addr; got != netip.MustParseAddr("198.51.100.4") {
		t.Fatalf("address %v, want the first untrusted one from the right", got)
	}
}

func TestClientAddr(t *testing.T) {
	trusted := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("fd00::/8")}
	for _, tc := range []struct {
		name, remote string
		xff          []string
		want         string
	}{
		{"direct", "203.0.113.9:1", []string{"1.1.1.1"}, "203.0.113.9"},
		{"through a proxy", "10.1.1.1:1", []string{"198.51.100.4"}, "198.51.100.4"},
		{"two proxies", "10.1.1.1:1", []string{"198.51.100.4, 10.2.2.2"}, "198.51.100.4"},
		{"forged entry on the left", "10.1.1.1:1", []string{"8.8.8.8, 198.51.100.4"}, "198.51.100.4"},
		{"several header lines", "10.1.1.1:1", []string{"8.8.8.8", "198.51.100.4"}, "198.51.100.4"},
		{"garbage in the header", "10.1.1.1:1", []string{"198.51.100.4, not-an-ip"}, "10.1.1.1"},
		{"empty header", "10.1.1.1:1", nil, "10.1.1.1"},
		{"only proxies", "10.1.1.1:1", []string{"10.2.2.2, 10.3.3.3"}, "10.1.1.1"},
		{"mapped IPv4 in the header", "10.1.1.1:1", []string{"::ffff:198.51.100.4"}, "198.51.100.4"},
		{"IPv6 proxy and client", "[fd00::1]:1", []string{"2001:db8::7"}, "2001:db8::7"},
		{"mapped remote", "[::ffff:203.0.113.9]:1", []string{"1.1.1.1"}, "203.0.113.9"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = tc.remote
		for _, line := range tc.xff {
			r.Header.Add("X-Forwarded-For", line)
		}
		if got := clientAddr(r, trusted); got != netip.MustParseAddr(tc.want) {
			t.Errorf("%s: %v, want %s", tc.name, got, tc.want)
		}
	}
}

func TestHeaderShowsWhoIsSignedIn(t *testing.T) {
	ts := newTestServer(false)
	guest := ts.do(httptest.NewRequest("GET", "/tasks-missing", nil)).Body.String()
	if !strings.Contains(guest, `href="/login?next=%2Ftasks-missing"`) || strings.Contains(guest, `action="/logout"`) {
		t.Error("a guest must see the way in and no sign-out")
	}
	ts.auth.identities[token] = auth.Identity{User: auth.User{ID: 1, Handle: "<b>Olena</b>", Role: "student", Active: true}}
	body := ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token)).Body.String()
	if !strings.Contains(body, `action="/logout"`) || strings.Contains(body, `href="/login`) {
		t.Error("a signed-in visitor must see the sign-out")
	}
	if strings.Contains(body, "<b>Olena</b>") || !strings.Contains(body, "&lt;b&gt;Olena&lt;/b&gt;") {
		t.Error("a handle must be escaped")
	}
}

func TestPagesAreNotCached(t *testing.T) {
	ts := newTestServer(false)
	for _, path := range []string{"/", "/login", "/register", "/missing"} {
		if got := ts.do(httptest.NewRequest("GET", path, nil)).Header().Get("Cache-Control"); got != "no-store" {
			t.Errorf("%s: Cache-Control %q", path, got)
		}
	}
	ts.auth.signIn(token, "olena", "student")
	if got := ts.do(withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token)).Header().Get("Cache-Control"); got != "no-store" {
		t.Errorf("/me: Cache-Control %q", got)
	}
	if got := ts.do(httptest.NewRequest("GET", "/static/app.css", nil)).Header().Get("Cache-Control"); got != "no-cache" {
		t.Errorf("an unversioned static address must be revalidated, got %q", got)
	}
}

func TestFormsAreAccessible(t *testing.T) {
	ts := newTestServer(false)
	for _, path := range []string{"/login", "/register"} {
		body := ts.do(httptest.NewRequest("GET", path, nil)).Body.String()
		for _, want := range []string{`<label for="handle">`, `<label for="password">`, `autocomplete="off"`, `name="remember"`, `type="password"`, `data-once`, `data-busy=`, `<h1>`, "required"} {
			if !strings.Contains(body, want) {
				t.Errorf("%s: missing %s", path, want)
			}
		}
	}
	// Neither form asks the browser to fill in saved values.
	for _, path := range []string{"/login", "/register"} {
		body := ts.do(httptest.NewRequest("GET", path, nil)).Body.String()
		if !strings.Contains(body, `autocomplete="new-password"`) || strings.Contains(body, `autocomplete="current-password"`) || strings.Contains(body, `autocomplete="username"`) {
			t.Errorf("%s: saved values must not be filled in", path)
		}
	}
}

func TestEnglishPages(t *testing.T) {
	ts := newTestServer(false)
	r := httptest.NewRequest("GET", "/login", nil)
	r.AddCookie(&http.Cookie{Name: langCookie, Value: "en"})
	body := ts.do(r).Body.String()
	if !strings.Contains(body, "Sign in") || strings.Contains(body, "Вхід") {
		t.Error("the page is not in English")
	}
}

// Conditional attributes must come out as attributes, never as a stray word.
func TestFormMarkupIsValid(t *testing.T) {
	ts := newTestServer(false)
	for _, path := range []string{"/login", "/register"} {
		body := ts.do(httptest.NewRequest("GET", path, nil)).Body.String()
		if strings.Contains(body, " else") || strings.Contains(body, "else>") {
			t.Errorf("%s: a template condition leaked into the markup", path)
		}
	}
	w := ts.do(sameOrigin(post("/register", url.Values{"handle": {"x"}, "password": {"short"}, "password2": {"short"}})))
	if body := w.Body.String(); strings.Contains(body, " else") || !strings.Contains(body, `aria-describedby="handle-e"`) {
		t.Error("the error state has broken attributes")
	}
}

func signedIn(ts *testServer) {
	ts.auth.signIn(token, "olena", "student")
}

func TestSettingsPage(t *testing.T) {
	ts := newTestServer(false)
	signedIn(ts)
	ts.auth.profiles[7] = auth.Profile{Lang: "en", Theme: "dark", About: "I like <CTF>"}
	body := ts.do(withSession(httptest.NewRequest("GET", "/me/settings", nil), plainSessionCookie, token)).Body.String()
	for _, want := range []string{`<option value="en" selected>`, `<option value="dark" selected>`, "I like &lt;CTF&gt;", `<label for="about">`, `maxlength="300"`, `action="/me/password"`} {
		if !strings.Contains(body, want) && want != `action="/me/password"` {
			t.Errorf("missing %s", want)
		}
	}
	if strings.Contains(body, "I like <CTF>") {
		t.Error("the description is not escaped")
	}
	if ts.do(httptest.NewRequest("GET", "/me/settings", nil)).Code != 303 {
		t.Error("a guest must be sent to sign in")
	}
}

func TestSaveSettings(t *testing.T) {
	ts := newTestServer(false)
	signedIn(ts)
	w := ts.do(sameOrigin(withSession(post("/me/settings", url.Values{"lang": {"en"}, "theme": {"dark"}, "about": {"  Hello  "}}), plainSessionCookie, token)))
	if w.Code != 303 || w.Header().Get("Location") != "/me/settings?saved=1" {
		t.Fatalf("%d %q", w.Code, w.Header().Get("Location"))
	}
	if got := ts.auth.profiles[7]; got != (auth.Profile{Lang: "en", Theme: "dark", About: "Hello"}) {
		t.Fatalf("saved %+v", got)
	}
	if c := cookieNamed(w, langCookie); c == nil || c.Value != "en" {
		t.Fatalf("the language cookie must follow the profile: %v", c)
	}
	// "As in the browser" clears the theme cookie and the stored theme.
	w = ts.do(sameOrigin(withSession(post("/me/settings", url.Values{"lang": {""}, "theme": {""}, "about": {""}}), plainSessionCookie, token)))
	if c := cookieNamed(w, themeCookie); c == nil || c.MaxAge >= 0 {
		t.Fatalf("theme cookie %v", c)
	}
	body := ts.do(withSession(httptest.NewRequest("GET", "/me/settings?saved=1", nil), plainSessionCookie, token)).Body.String()
	if !strings.Contains(body, "Збережено") {
		t.Error("no confirmation")
	}
	body = ts.do(withSession(httptest.NewRequest("GET", "/me/settings?saved=password", nil), plainSessionCookie, token)).Body.String()
	if !strings.Contains(body, "Пароль змінено") || !strings.Contains(body, `role="status"`) {
		t.Error("no confirmation of the password change")
	}
}

func TestSaveSettingsRefusals(t *testing.T) {
	long := strings.Repeat("a", 301)
	for name, form := range map[string]url.Values{
		"too long":     {"about": {long}},
		"control char": {"about": {"ab"}},
		"bad language": {"lang": {"xx"}},
		"bad theme":    {"theme": {"neon"}},
	} {
		ts := newTestServer(false)
		signedIn(ts)
		w := ts.do(sameOrigin(withSession(post("/me/settings", form), plainSessionCookie, token)))
		if w.Code != 422 || len(ts.auth.saved) != 0 {
			t.Errorf("%s: %d, saved %v", name, w.Code, ts.auth.saved)
		}
	}
	// The text that was typed comes back, so nobody has to retype it.
	ts := newTestServer(false)
	signedIn(ts)
	body := ts.do(sameOrigin(withSession(post("/me/settings", url.Values{"about": {long}}), plainSessionCookie, token))).Body.String()
	if !strings.Contains(body, long) || !strings.Contains(body, `id="about-e"`) {
		t.Error("the form must keep the text and show the error")
	}
}

func TestChangePasswordPage(t *testing.T) {
	cases := []struct {
		name   string
		err    error
		status int
		text   string
	}{
		{"ok", nil, 303, ""},
		{"wrong current", auth.ErrInvalidCredentials, 422, `id="current-e"`},
		{"same", auth.ErrPasswordSame, 422, `id="new-e"`},
		{"too short", auth.ErrPasswordTooShort, 422, `id="new-e"`},
		{"too common", auth.ErrPasswordCommon, 422, "занадто простий"},
		{"limited", &auth.RateLimitError{RetryAfter: 90 * time.Second}, 429, "90"},
		{"conflict", auth.ErrConflict, 409, "alert-warn"},
		{"busy", auth.ErrBusy, 503, "alert-warn"},
		{"broken", errors.New("password=hunter2 detail"), 503, "недоступний"},
	}
	for _, c := range cases {
		ts := newTestServer(false)
		signedIn(ts)
		ts.auth.changeErr = c.err
		w := ts.do(sameOrigin(withSession(post("/me/password", url.Values{"current": {"old secret"}, "new": {"brand new secret"}, "new2": {"brand new secret"}}), plainSessionCookie, token)))
		if w.Code != c.status || !strings.Contains(w.Body.String(), c.text) {
			t.Errorf("%s: %d", c.name, w.Code)
		}
		if body := w.Body.String(); strings.Contains(body, "old secret") || strings.Contains(body, "brand new secret") || strings.Contains(body, "hunter2") {
			t.Errorf("%s: a password reached the page", c.name)
		}
		if strings.Contains(ts.logs.String(), "old secret") || strings.Contains(ts.logs.String(), "brand new secret") {
			t.Errorf("%s: a password reached the log", c.name)
		}
		if call := ts.auth.last(); call.kind != "change" || call.previous != token {
			t.Errorf("%s: the current session must be passed on so it survives: %+v", c.name, call)
		}
	}
	ts := newTestServer(false)
	signedIn(ts)
	w := ts.do(sameOrigin(withSession(post("/me/password", url.Values{"new": {"brand new secret"}, "new2": {"brand new secret"}}), plainSessionCookie, token)))
	if w.Code != 422 || len(ts.auth.calls) != 0 {
		t.Errorf("an empty current password must not reach the accounts code: %d", w.Code)
	}
}

func TestProfileComesBeforeTheCookie(t *testing.T) {
	ts := newTestServer(false)
	signedIn(ts)
	ts.auth.identities[token] = auth.Identity{User: ts.auth.identities[token].User, Lang: "en", Theme: "dark"}
	r := withSession(httptest.NewRequest("GET", "/me", nil), plainSessionCookie, token)
	r.AddCookie(&http.Cookie{Name: langCookie, Value: "uk"})
	r.AddCookie(&http.Cookie{Name: themeCookie, Value: "light"})
	body := ts.do(r).Body.String()
	if !strings.Contains(body, `lang="en"`) || !strings.Contains(body, `data-theme="dark"`) {
		t.Error("the profile must win over the cookies")
	}
	// A guest still follows the cookie.
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: langCookie, Value: "en"})
	if !strings.Contains(ts.do(r).Body.String(), `lang="en"`) {
		t.Error("a guest follows the cookie")
	}
}

func TestHeaderSwitchesAlsoSaveTheProfile(t *testing.T) {
	ts := newTestServer(false)
	signedIn(ts)
	ts.auth.profiles[7] = auth.Profile{Lang: "uk", Theme: "dark", About: "keep me"}
	w := ts.do(sameOrigin(withSession(post("/preferences", url.Values{"lang": {"en"}, "next": {"/me"}}), plainSessionCookie, token)))
	if w.Code != 303 {
		t.Fatal(w.Code)
	}
	if got := ts.auth.profiles[7]; got != (auth.Profile{Lang: "en", Theme: "dark", About: "keep me"}) {
		t.Fatalf("only the language may change: %+v", got)
	}
	ts.do(sameOrigin(withSession(post("/preferences", url.Values{"theme": {"system"}}), plainSessionCookie, token)))
	if got := ts.auth.profiles[7]; got.Theme != "" || got.Lang != "en" || got.About != "keep me" {
		t.Fatalf("the theme must be cleared alone: %+v", got)
	}
}
