package web

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// passwordPath is the one page a person with a temporary password may use.
const passwordPath = "/me/password"

func (s *server) settingsForm(w http.ResponseWriter, r *http.Request) {
	id := identity(r)
	prof, err := s.Auth.Profile(r.Context(), id.ID)
	if err != nil {
		s.unavailable(w, r, "reading a profile", err)
		return
	}
	f := views.SettingsForm{Lang: prof.Lang, Theme: prof.Theme, About: prof.About}
	switch r.URL.Query().Get("saved") {
	case "1":
		f.Banner, f.Kind = "settings.saved", "ok"
	case "password":
		f.Banner, f.Kind = "password.changed", "ok"
	}
	s.render(w, r, http.StatusOK, views.Settings(s.page(r), f))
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
	f := views.SettingsForm{Lang: in.Lang, Theme: in.Theme, About: in.About, Errors: map[string]string{}}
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
