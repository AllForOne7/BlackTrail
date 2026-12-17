package web

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

const (
	langCookie  = "bt_lang"
	themeCookie = "bt_theme"
)

func (s *server) home(w http.ResponseWriter, r *http.Request) {
	p := s.page(r)
	var v views.HomeView
	if id := identity(r); id != nil && s.Learn != nil {
		v.Continue = s.continueTask(r.Context(), p, id.ID)
	}
	s.render(w, r, http.StatusOK, views.Home(p, v))
}

// continueTask picks what a signed-in person goes on with: the first task they
// have begun, else the first they have not. The order is the one of the path. A
// failure shows no suggestion: the first page does not depend on it.
func (s *server) continueTask(ctx context.Context, p views.Page, userID int64) *views.ContinueTask {
	c, err := s.Learn.Catalog(ctx, userID, learn.Filter{})
	if err != nil {
		s.Log.Warn("choosing the task to go on with", "error", err)
		return nil
	}
	var fresh *learn.CatalogTask
	for i, t := range c.Items {
		switch t.Status() {
		case "started":
			return continueView(p, t, true)
		case "new":
			if fresh == nil {
				fresh = &c.Items[i]
			}
		}
	}
	if fresh == nil {
		return nil
	}
	return continueView(p, *fresh, false)
}

func continueView(p views.Page, t learn.CatalogTask, started bool) *views.ContinueTask {
	title, _ := t.Title.Pick(p.Lang)
	topic, _ := t.TopicTitle.Pick(p.Lang)
	return &views.ContinueTask{Slug: t.Slug, Title: title, Topic: topic, Started: started, Solved: t.Solved, Questions: t.Questions}
}

func (s *server) notFound(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusNotFound, views.Message(s.page(r), "error.missing.title", "error.missing.text"))
}

// healthz answers while the process is alive.
func (s *server) healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok\n"))
}

// readyz answers only when the database does and can serve this build.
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
// For a signed-in person it also saves them in the profile, which comes first.
func (s *server) preferences(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	lang := r.PostFormValue("lang")
	theme := r.PostFormValue("theme")
	if lang == "en" || lang == "uk" {
		s.setPreference(w, langCookie, lang)
	} else {
		lang = ""
	}
	switch theme {
	case "light", "dark":
		s.setPreference(w, themeCookie, theme)
	case "system":
		http.SetCookie(w, &http.Cookie{Name: themeCookie, Path: "/", MaxAge: -1})
		theme = ""
	default:
		theme = "keep"
	}
	if id := identity(r); id != nil && (lang != "" || theme != "keep") {
		s.saveChoice(r, id.ID, lang, theme)
	}
	http.Redirect(w, r, localPath(r.PostFormValue("next")), http.StatusSeeOther)
}

// saveChoice changes the language and the theme in the profile and leaves the
// rest of it alone. lang "" and theme "keep" mean no change. A failure is only
// logged: the cookie already holds the choice.
func (s *server) saveChoice(r *http.Request, userID int64, lang, theme string) {
	prof, err := s.Auth.Profile(r.Context(), userID)
	if err == nil {
		if lang != "" {
			prof.Lang = lang
		}
		if theme != "keep" {
			prof.Theme = theme
		}
		err = s.Auth.SaveProfile(r.Context(), userID, prof)
	}
	if err != nil {
		s.Log.Warn("saving the language or theme", "error", err, "request", requestID(r))
	}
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
	p := views.Page{Lang: language(r), Path: localPath(r.URL.RequestURI()), Version: assetVersion}
	if c, err := r.Cookie(themeCookie); err == nil && (c.Value == "light" || c.Value == "dark") {
		p.Theme = c.Value
	}
	if id := identity(r); id != nil {
		p.User = &views.User{Handle: id.Handle, Role: id.Role}
		// The profile comes first, then the cookie, then the browser.
		if id.Lang != "" {
			p.Lang = id.Lang
		}
		if id.Theme != "" {
			p.Theme = id.Theme
		}
	}
	return p
}

// language is the choice without a profile: the cookie, then the browser. A
// signed-in person's profile is applied over it in page.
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
