package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

const (
	langCookie  = "bt_lang"
	themeCookie = "bt_theme"
)

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.Home(s.page(r)))
}

func (s *server) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, views.Message(s.page(r), "error.missing.title", "error.missing.text"))
}

// healthz answers while the process is alive.
func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// readyz answers only when the database does.
func (s *server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()
	if err := s.DB.Ping(ctx); err != nil {
		s.Log.Warn("database not ready", "error", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	s.healthz(w, r)
}

// preferences stores the language or the theme and returns to the same page.
func (s *server) preferences(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	if lang := r.PostFormValue("lang"); lang == "en" || lang == "uk" {
		s.setPreference(w, langCookie, lang)
	}
	switch theme := r.PostFormValue("theme"); theme {
	case "light", "dark":
		s.setPreference(w, themeCookie, theme)
	case "system":
		http.SetCookie(w, &http.Cookie{Name: themeCookie, Path: "/", MaxAge: -1})
	}
	http.Redirect(w, r, localPath(r.PostFormValue("next")), http.StatusSeeOther)
}

func (s *server) setPreference(w http.ResponseWriter, name, value string) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: 365 * 24 * 60 * 60,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

// localPath keeps a redirect target only when it stays on this site.
func localPath(next string) string {
	if len(next) > 512 || !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.ContainsAny(next, "\\\r\n\t") {
		return "/"
	}
	u, err := url.Parse(next)
	if err != nil || u.IsAbs() || u.Host != "" {
		return "/"
	}
	return next
}

// page collects what every template needs.
func (s *server) page(r *http.Request) views.Page {
	p := views.Page{Lang: language(r), Path: localPath(r.URL.RequestURI())}
	if id := identity(r); id != nil {
		p.User = &views.User{Handle: id.Handle, Role: id.Role}
	}
	if c, err := r.Cookie(themeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		p.Theme = c.Value
	}
	return p
}

// language follows the spec: the cookie, then the browser. The profile setting
// joins in front of both once there are accounts.
func language(r *http.Request) string {
	if c, err := r.Cookie(langCookie); err == nil && (c.Value == "en" || c.Value == "uk") {
		return c.Value
	}
	// Browsers list languages in order of preference, so the first known one wins.
	for tag := range strings.SplitSeq(r.Header.Get("Accept-Language"), ",") {
		tag, _, _ = strings.Cut(strings.ToLower(strings.TrimSpace(tag)), ";")
		switch primary, _, _ := strings.Cut(tag, "-"); primary {
		case "uk":
			return "uk"
		case "en":
			return "en"
		}
	}
	return "uk"
}
