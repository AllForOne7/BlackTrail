package web

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5/middleware"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

func requestID(r *http.Request) string { return middleware.GetReqID(r.Context()) }

// afterSignIn is where a person goes once they are in: back to the page they
// came from, or to their account. It never leads out of the site, and never
// back to a page of signing in.
func afterSignIn(next string) string {
	if next == "" {
		return "/me"
	}
	p := localPath(next)
	if onAuthPath(p) {
		return "/me"
	}
	return p
}

func onAuthPath(p string) bool {
	return strings.HasPrefix(p, "/login") || strings.HasPrefix(p, "/register")
}

// formNext keeps the address to return to in the form, in a safe shape.
func formNext(next string) string {
	p := localPath(next)
	if p == "/" && next != "/" || onAuthPath(p) {
		return ""
	}
	return p
}

func (s *server) registerForm(w http.ResponseWriter, r *http.Request) {
	if id := identity(r); id != nil {
		http.Redirect(w, r, afterSignIn(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, views.Register(s.page(r), s.signUpForm(views.AuthForm{Next: formNext(r.URL.Query().Get("next"))})))
}

// signUpForm adds to a form what the sign-up rules are.
func (s *server) signUpForm(f views.AuthForm) views.AuthForm {
	if s.Auth != nil {
		f.Closed, f.NeedCode = s.Auth.Registration()
	}
	return f
}

func (s *server) loginForm(w http.ResponseWriter, r *http.Request) {
	if id := identity(r); id != nil {
		http.Redirect(w, r, afterSignIn(r.URL.Query().Get("next")), http.StatusSeeOther)
		return
	}
	f := views.AuthForm{Next: formNext(r.URL.Query().Get("next"))}
	if r.URL.Query().Get("reason") == "expired" {
		f.Banner, f.Kind = "login.expired", "warn"
	}
	s.render(w, r, http.StatusOK, views.Login(s.page(r), s.signUpForm(f)))
}

func (s *server) register(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	handle := strings.TrimSpace(r.PostFormValue("handle"))
	password := r.PostFormValue("password")
	f := s.signUpForm(views.AuthForm{Next: formNext(r.PostFormValue("next")), Errors: map[string]string{},
		Remember: r.PostFormValue("remember") == "1"})
	if auth.ValidHandle(handle) {
		f.Handle = handle
	}
	if f.Closed {
		s.render(w, r, http.StatusForbidden, views.Register(s.page(r), f))
		return
	}

	// Every problem is shown at once, each next to its own field.
	if !auth.ValidHandle(handle) {
		f.Errors["handle"] = "err.handle.invalid"
	}
	if err := auth.CheckPassword(handle, password); err != nil {
		f.Errors["password"] = passwordProblem(err)
	}
	if r.PostFormValue("password2") != password {
		f.Errors["password2"] = "err.password.mismatch"
	}
	if len(f.Errors) > 0 {
		s.render(w, r, http.StatusUnprocessableEntity, views.Register(s.page(r), f))
		return
	}

	sess, _, err := s.Auth.Register(r.Context(), clientAddr(r, s.TrustedProxies), handle, password, r.PostFormValue("code"), f.Remember)
	if err != nil {
		s.registerFailed(w, r, f, err)
		return
	}
	s.setSession(w, sess)
	http.Redirect(w, r, afterSignIn(f.Next), http.StatusSeeOther)
}

func (s *server) registerFailed(w http.ResponseWriter, r *http.Request, f views.AuthForm, err error) {
	switch {
	case errors.Is(err, auth.ErrRegistrationCode):
		f.Errors["code"] = "err.code.wrong"
		s.render(w, r, http.StatusUnprocessableEntity, views.Register(s.page(r), f))
	case errors.Is(err, auth.ErrRegistrationClosed):
		f.Closed = true
		s.render(w, r, http.StatusForbidden, views.Register(s.page(r), f))
	case errors.Is(err, auth.ErrHandleTaken):
		f.Errors["handle"] = "err.handle.taken"
		s.render(w, r, http.StatusConflict, views.Register(s.page(r), f))
	case errors.Is(err, auth.ErrHandleInvalid):
		f.Errors["handle"] = "err.handle.invalid"
		s.render(w, r, http.StatusUnprocessableEntity, views.Register(s.page(r), f))
	case isPasswordProblem(err):
		f.Errors["password"] = passwordProblem(err)
		s.render(w, r, http.StatusUnprocessableEntity, views.Register(s.page(r), f))
	default:
		s.sharedFailure(w, r, err, f, true)
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	handle := strings.TrimSpace(r.PostFormValue("handle"))
	password := r.PostFormValue("password")
	f := s.signUpForm(views.AuthForm{Next: formNext(r.PostFormValue("next")), Errors: map[string]string{},
		Remember: r.PostFormValue("remember") == "1"})
	// Only something that looks like a handle is shown again. People paste
	// passwords into this field, and the page must not repeat them.
	if auth.ValidHandle(handle) {
		f.Handle = handle
	}
	if handle == "" || password == "" {
		f.Errors["handle"] = "auth.required"
		s.render(w, r, http.StatusUnprocessableEntity, views.Login(s.page(r), f))
		return
	}

	sess, _, err := s.Auth.Login(r.Context(), clientAddr(r, s.TrustedProxies), handle, password, s.sessionToken(r), deviceToken(r), f.Remember)
	switch {
	case err == nil:
		s.setSession(w, sess)
		http.Redirect(w, r, afterSignIn(f.Next), http.StatusSeeOther)
	case errors.Is(err, auth.ErrInvalidCredentials):
		f.Banner, f.Kind = "login.wrong", "err"
		s.render(w, r, http.StatusUnauthorized, views.Login(s.page(r), f))
	default:
		s.sharedFailure(w, r, err, f, false)
	}
}

// sharedFailure answers the errors that both forms have: a limit was reached,
// the server is busy, or something broke.
func (s *server) sharedFailure(w http.ResponseWriter, r *http.Request, err error, f views.AuthForm, signUp bool) {
	var limited *auth.RateLimitError
	page := s.page(r)
	show := func(status int, banner, kind string, seconds int) {
		f.Banner, f.Kind, f.Seconds = banner, kind, seconds
		if signUp {
			s.render(w, r, status, views.Register(page, f))
		} else {
			s.render(w, r, status, views.Login(page, f))
		}
	}
	switch {
	case errors.As(err, &limited):
		secs := int((limited.RetryAfter + time.Second - 1) / time.Second)
		secs = max(secs, 1)
		w.Header().Set("Retry-After", strconv.Itoa(secs))
		show(http.StatusTooManyRequests, "banner.limit", "warn", secs)
	case errors.Is(err, auth.ErrBusy):
		w.Header().Set("Retry-After", "5")
		show(http.StatusServiceUnavailable, "banner.busy", "warn", 0)
	case r.Context().Err() != nil:
		// The visitor left; nobody reads an answer.
	default:
		// The error is logged without the form values: they may hold a password.
		s.Log.Error("signing in or up", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(page, "error.server.title", "error.server.text", requestID(r)))
	}
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if token := s.sessionToken(r); token != "" && s.Auth != nil {
		if err := s.Auth.Logout(r.Context(), token); err != nil {
			s.Log.Error("ending a session", "error", err, "request", requestID(r))
			w.Header().Set("Retry-After", "5")
			s.render(w, r, http.StatusServiceUnavailable, views.Message(s.page(r), "error.unavailable.title", "error.unavailable.text"))
			return // the cookie stays, so the person can try again
		}
	}
	s.clearSession(w)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func isPasswordProblem(err error) bool {
	return errors.Is(err, auth.ErrPasswordTooShort) || errors.Is(err, auth.ErrPasswordTooLong) ||
		errors.Is(err, auth.ErrPasswordInvalid) || errors.Is(err, auth.ErrPasswordIsHandle) ||
		errors.Is(err, auth.ErrPasswordCommon)
}

func passwordProblem(err error) string {
	switch {
	case errors.Is(err, auth.ErrPasswordTooShort):
		return "err.password.short"
	case errors.Is(err, auth.ErrPasswordTooLong):
		return "err.password.long"
	case errors.Is(err, auth.ErrPasswordIsHandle):
		return "err.password.same"
	case errors.Is(err, auth.ErrPasswordCommon):
		return "err.password.common"
	default:
		return "err.password.chars"
	}
}

func (s *server) forgot(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, views.Forgot(s.page(r)))
}
