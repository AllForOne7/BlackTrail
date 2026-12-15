// Package web serves the pages of the platform.
package web

import (
	"context"
	"embed"
	"io/fs"
	"log/slog"
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"time"

	"github.com/a-h/templ"
	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"

	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

//go:embed static
var staticFiles embed.FS

// maxFormBytes limits ordinary requests. Upload routes will set their own.
const maxFormBytes = 64 << 10

// Pinger tells whether the database answers.
type Pinger interface {
	Ping(context.Context) error
}

// Options are the dependencies of the handlers.
type Options struct {
	Log            *slog.Logger
	DB             Pinger
	Auth           Authenticator // nil serves everybody as a guest
	Learn          Learning      // nil: the task pages do not exist
	CookieSecure   bool
	TrustedProxies []netip.Prefix // reverse proxies whose X-Forwarded-For is believed
}

// access is the lowest level that may use a route. The zero value is not a
// level: a route without one does not start.
type access int

const (
	// open routes never look at the session: static files and health checks.
	open access = iota + 1
	// public routes are for everybody; a signed-in visitor is recognised.
	public
	// student, author and admin need a session of that role or a higher one.
	student
	author
	admin
)

// roleRank is the level a role gives.
func roleRank(role string) access {
	switch role {
	case "admin":
		return admin
	case "author":
		return author
	case "student":
		return student
	}
	return 0
}

type route struct {
	method, pattern string
	access          access
	handler         http.HandlerFunc
}

type server struct{ Options }

// routes is the whole surface of the application. A route that is not listed
// here does not exist, and every entry states who may use it.
func (s *server) routes() []route {
	files, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the directory is compiled in
	}
	static := http.StripPrefix("/static/", http.FileServerFS(files))
	return []route{
		{"GET", "/", public, s.home},
		{"POST", "/preferences", public, s.preferences},
		{"GET", "/register", public, s.registerForm},
		{"POST", "/register", public, s.register},
		{"GET", "/login", public, s.loginForm},
		{"POST", "/login", public, s.login},
		{"POST", "/logout", public, s.logout},
		{"GET", "/forgot", public, s.forgot},
		{"GET", "/tasks", public, s.catalog},
		{"GET", "/tasks/{slug}", public, s.task},
		{"POST", "/tasks/{slug}/answer", student, s.answer},
		{"POST", "/tasks/{slug}/hint", student, s.openHint},
		{"GET", "/me", student, s.me},
		{"GET", "/me/settings", student, s.settingsForm},
		{"POST", "/me/settings", student, s.settingsSave},
		{"GET", passwordPath, student, s.passwordForm},
		{"POST", passwordPath, student, s.passwordSave},
		{"GET", "/healthz", open, s.healthz},
		{"GET", "/readyz", open, s.readyz},
		{"GET", "/static/*", open, func(w http.ResponseWriter, r *http.Request) {
			if strings.HasSuffix(r.URL.Path, "/") { // no directory listings
				s.notFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "public, max-age=3600")
			static.ServeHTTP(w, r)
		}},
	}
}

// NewHandler assembles the router.
func NewHandler(o Options) http.Handler {
	s := &server{o}
	r := chi.NewRouter()
	r.Use(middleware.RequestID, s.logRequests, s.recoverPanics, s.securityHeaders, limitBody)
	for _, rt := range s.routes() {
		r.Method(rt.method, rt.pattern, s.guard(rt))
	}
	r.NotFound(s.notFound)
	r.MethodNotAllowed(func(w http.ResponseWriter, r *http.Request) {
		s.render(w, r, http.StatusMethodNotAllowed, views.Message(s.page(r), "error.method.title", "error.method.text"))
	})

	// Rejects cross-origin POST, PUT, PATCH and DELETE requests of browsers.
	protection := http.NewCrossOriginProtection()
	protection.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.securityHeaders(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			s.render(w, r, http.StatusForbidden, views.Message(s.page(r), "error.origin.title", "error.origin.text"))
		})).ServeHTTP(w, r)
	}))
	return protection.Handler(r)
}

func (s *server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if err := c.Render(r.Context(), w); err != nil {
		s.Log.Error("render", "error", err, "request", middleware.GetReqID(r.Context()))
	}
}

func (s *server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		// Pages differ by visitor, so nothing is kept; static files say otherwise themselves.
		h.Set("Cache-Control", "no-store")
		if s.CookieSecure {
			h.Set("Strict-Transport-Security", "max-age=31536000")
		}
		h.Set("Content-Security-Policy", "default-src 'self'; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cross-Origin-Opener-Policy", "same-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		next.ServeHTTP(w, r)
	})
}

func limitBody(next http.Handler) http.Handler {
	return http.MaxBytesHandler(next, maxFormBytes)
}

// logRequests records the request without query, body or cookies.
func (s *server) logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		ww := middleware.NewWrapResponseWriter(w, r.ProtoMajor)
		next.ServeHTTP(ww, r)
		if r.URL.Path == "/healthz" {
			return
		}
		s.Log.Info("request", "method", r.Method, "path", r.URL.Path, "status", ww.Status(),
			"duration", time.Since(start), "request", middleware.GetReqID(r.Context()))
	})
}

func (s *server) recoverPanics(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			v := recover()
			if v == nil {
				return
			}
			if v == http.ErrAbortHandler {
				panic(v)
			}
			id := middleware.GetReqID(r.Context())
			s.Log.Error("panic", "value", v, "stack", string(debug.Stack()), "request", id)
			s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", id))
		}()
		next.ServeHTTP(w, r)
	})
}
