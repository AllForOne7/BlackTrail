package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// passwordPath is the one page a person with a temporary password may use.
const passwordPath = "/me/password"

func (s *server) settingsForm(w http.ResponseWriter, r *http.Request) {
	s.showSettings(w, r, http.StatusOK, func(f *views.SettingsForm) {
		switch r.URL.Query().Get("saved") {
		case "1":
			f.Banner, f.Kind = "settings.saved", "ok"
		case "password":
			f.Banner, f.Kind = "password.changed", "ok"
		}
	})
}

// showSettings renders the page with the stored profile; mod adjusts the form.
func (s *server) showSettings(w http.ResponseWriter, r *http.Request, status int, mod func(*views.SettingsForm)) {
	id := identity(r)
	prof, err := s.Auth.Profile(r.Context(), id.ID)
	if err != nil {
		s.unavailable(w, r, "reading a profile", err)
		return
	}
	f := views.SettingsForm{Lang: prof.Lang, Theme: prof.Theme, About: prof.About, CanDelete: s.People != nil, Errors: map[string]string{}}
	if id.Role == people.Student {
		f.Groups, f.GroupID = s.groupChoices(r)
	}
	if mod != nil {
		mod(&f)
	}
	s.render(w, r, status, views.Settings(s.page(r), f))
}

// accountDelete erases the account of the person who asks, for good, after the
// password and the handle have been typed. The sessions go with the account.
func (s *server) accountDelete(w http.ResponseWriter, r *http.Request) {
	if s.People == nil {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := identity(r)
	err := s.People.DeleteSelf(r.Context(), people.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}, r.PostFormValue("password"), r.PostFormValue("confirm"))
	var limited *auth.RateLimitError
	fail := func(status int, mod func(*views.SettingsForm)) { s.showSettings(w, r, status, mod) }
	switch {
	case err == nil:
		s.clearSession(w)
		w.Header().Set("Cache-Control", "no-store")
		p := s.page(r)
		p.User, p.Path = nil, "/"
		s.render(w, r, http.StatusOK, views.Message(p, "settings.deleted.title", "settings.deleted.text"))
	case errors.Is(err, people.ErrConfirm):
		fail(http.StatusUnprocessableEntity, func(f *views.SettingsForm) { f.Errors["delete_confirm"] = "settings.delete.err.confirm" })
	case errors.Is(err, auth.ErrInvalidCredentials):
		fail(http.StatusUnprocessableEntity, func(f *views.SettingsForm) { f.Errors["delete_password"] = "err.password.wrong" })
	case errors.Is(err, people.ErrLastAdmin):
		fail(http.StatusConflict, func(f *views.SettingsForm) { f.Banner, f.Kind = "settings.delete.err.lastadmin", "err" })
	case errors.As(err, &limited):
		secs := max(int((limited.RetryAfter+time.Second-1)/time.Second), 1)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		fail(http.StatusTooManyRequests, func(f *views.SettingsForm) { f.Banner, f.Kind, f.Seconds = "banner.limit", "warn", secs })
	case errors.Is(err, people.ErrNotFound):
		s.notFound(w, r)
	default:
		s.unavailable(w, r, "deleting an account", err)
	}
}

func (s *server) settingsSave(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := identity(r)
	in := auth.Profile{Lang: r.PostFormValue("lang"), Theme: r.PostFormValue("theme"), About: r.PostFormValue("about")}
	err := s.Auth.SaveProfile(r.Context(), id.ID, in)
	if err == nil {
		// The cookies follow the profile, so the pages look the same before the next sign-in.
		s.mirrorPreferences(w, in)
		http.Redirect(w, r, "/me/settings?saved=1", http.StatusSeeOther)
		return
	}
	f := views.SettingsForm{Lang: in.Lang, Theme: in.Theme, About: in.About, CanDelete: s.People != nil, Errors: map[string]string{}}
	if id.Role == people.Student {
		f.Groups, f.GroupID = s.groupChoices(r)
	}
	switch {
	case errors.Is(err, auth.ErrLangInvalid):
		f.Errors["lang"] = "err.invalid"
	case errors.Is(err, auth.ErrThemeInvalid):
		f.Errors["theme"] = "err.invalid"
	case errors.Is(err, auth.ErrAboutTooLong):
		f.Errors["about"] = "err.about.long"
	case errors.Is(err, auth.ErrAboutInvalid):
		f.Errors["about"] = "err.about.chars"
	default:
		s.unavailable(w, r, "saving a profile", err)
		return
	}
	s.render(w, r, http.StatusUnprocessableEntity, views.Settings(s.page(r), f))
}

// mirrorPreferences sets the language and theme cookies from the profile.
func (s *server) mirrorPreferences(w http.ResponseWriter, p auth.Profile) {
	if p.Lang != "" {
		s.setPreference(w, langCookie, p.Lang)
	}
	if p.Theme != "" {
		s.setPreference(w, themeCookie, p.Theme)
	} else {
		http.SetCookie(w, &http.Cookie{Name: themeCookie, Path: "/", MaxAge: -1})
	}
}

func (s *server) passwordForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.PasswordPage(s.page(r), views.PasswordForm{Forced: identity(r).MustChange}))
}

func (s *server) passwordSave(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	id := identity(r)
	f := views.PasswordForm{Forced: id.MustChange, Errors: map[string]string{}}
	current, next := r.PostFormValue("current"), r.PostFormValue("new")
	if current == "" {
		f.Errors["current"] = "auth.required.password"
		s.render(w, r, http.StatusUnprocessableEntity, views.PasswordPage(s.page(r), f))
		return
	}
	if r.PostFormValue("new2") != next {
		f.Errors["new2"] = "err.password.mismatch"
		s.render(w, r, http.StatusUnprocessableEntity, views.PasswordPage(s.page(r), f))
		return
	}
	err := s.Auth.ChangePassword(r.Context(), id.ID, s.sessionToken(r), current, next)
	var limited *auth.RateLimitError
	switch {
	case err == nil:
		http.Redirect(w, r, "/me/settings?saved=password", http.StatusSeeOther)
		return
	case errors.Is(err, auth.ErrInvalidCredentials):
		f.Errors["current"] = "err.password.wrong"
		s.render(w, r, http.StatusUnprocessableEntity, views.PasswordPage(s.page(r), f))
	case errors.Is(err, auth.ErrPasswordSame):
		f.Errors["new"] = "err.password.unchanged"
		s.render(w, r, http.StatusUnprocessableEntity, views.PasswordPage(s.page(r), f))
	case isPasswordProblem(err):
		f.Errors["new"] = passwordProblem(err)
		s.render(w, r, http.StatusUnprocessableEntity, views.PasswordPage(s.page(r), f))
	case errors.As(err, &limited):
		secs := max(int((limited.RetryAfter+time.Second-1)/time.Second), 1)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		f.Banner, f.Kind, f.Seconds = "banner.limit", "warn", secs
		s.render(w, r, http.StatusTooManyRequests, views.PasswordPage(s.page(r), f))
	case errors.Is(err, auth.ErrConflict):
		f.Banner, f.Kind = "password.conflict", "warn"
		s.render(w, r, http.StatusConflict, views.PasswordPage(s.page(r), f))
	case errors.Is(err, auth.ErrBusy):
		w.Header().Set("Retry-After", "5")
		f.Banner, f.Kind = "banner.busy", "warn"
		s.render(w, r, http.StatusServiceUnavailable, views.PasswordPage(s.page(r), f))
	default:
		s.unavailable(w, r, "changing a password", err)
	}
}

// unavailable answers a failure of the database or of something else that is
// not the visitor's fault. Nothing from the error reaches the page.
func (s *server) unavailable(w http.ResponseWriter, r *http.Request, what string, err error) {
	s.Log.Error(what, "error", err, "request", requestID(r))
	w.Header().Set("Retry-After", "10")
	s.render(w, r, http.StatusServiceUnavailable, views.Message(s.page(r), "error.unavailable.title", "error.unavailable.text"))
}
