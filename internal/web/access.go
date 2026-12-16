package web

import (
	"context"
	"errors"
	"net/http"
	"net/netip"
	"net/url"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Authenticator is what the pages need from the accounts code.
type Authenticator interface {
	Register(ctx context.Context, addr netip.Addr, handle, password, code string, remember bool) (auth.Session, auth.User, error)
	Registration() (closed, needCode bool)
	Login(ctx context.Context, addr netip.Addr, handle, password, previous, device string, remember bool) (auth.Session, auth.User, error)
	Logout(ctx context.Context, token string) error
	Authenticate(ctx context.Context, token string) (auth.Identity, error)
	ChangePassword(ctx context.Context, userID int64, token, current, next string) error
	Profile(ctx context.Context, userID int64) (auth.Profile, error)
	SaveProfile(ctx context.Context, userID int64, p auth.Profile) error
}

type identityKey struct{}

// identity returns the signed-in user of the request, or nil for a guest.
func identity(r *http.Request) *auth.Identity {
	id, _ := r.Context().Value(identityKey{}).(*auth.Identity)
	return id
}

// Cookie names. Over HTTPS the "__Host-" prefix makes the browser refuse a
// cookie that was set by a subdomain or over plain HTTP, and only that name is
// read, so a planted cookie cannot fix somebody's session.
const (
	secureSessionCookie = "__Host-bt_session"
	plainSessionCookie  = "bt_session"
)

func (s *server) sessionCookieName() string {
	if s.CookieSecure {
		return secureSessionCookie
	}
	return plainSessionCookie
}

func (s *server) sessionToken(r *http.Request) string {
	if c, err := r.Cookie(s.sessionCookieName()); err == nil {
		return c.Value
	}
	return ""
}

func (s *server) setSession(w http.ResponseWriter, sess auth.Session) {
	c := &http.Cookie{
		Name: s.sessionCookieName(), Value: sess.Token, Path: "/",
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
	}
	// Without "remember me" the cookie has no date, so the browser drops it when it
	// is closed. The server ends the session on its own either way.
	if sess.Persistent {
		c.Expires, c.MaxAge = sess.ExpiresAt, int(time.Until(sess.ExpiresAt).Seconds())
	}
	http.SetCookie(w, c)
	if sess.Device != "" {
		// Sent to the sign-in page only; see auth/device.go.
		http.SetCookie(w, &http.Cookie{
			Name: deviceCookie, Value: sess.Device, Path: "/login", MaxAge: int(deviceMaxAge.Seconds()),
			HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
		})
	}
}

const (
	deviceCookie = "bt_device"
	deviceMaxAge = 30 * 24 * time.Hour
)

func deviceToken(r *http.Request) string {
	if c, err := r.Cookie(deviceCookie); err == nil {
		return c.Value
	}
	return ""
}

func (s *server) clearSession(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{
		Name: s.sessionCookieName(), Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
}

// guard wraps a route with the check of its access level. A route without a
// level does not start: the default is a refusal.
func (s *server) guard(rt route) http.Handler {
	if rt.access == 0 {
		panic("route without an access level: " + rt.method + " " + rt.pattern)
	}
	if rt.access == open {
		return rt.handler
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id, expired, ok := s.identify(w, r)
		if !ok {
			return
		}
		if id != nil {
			r = r.WithContext(context.WithValue(r.Context(), identityKey{}, id))
		}
		if rt.access >= student {
			switch {
			case id == nil:
				s.sendToLogin(w, r, expired)
				return
			case roleRank(id.Role) < rt.access:
				s.render(w, r, http.StatusForbidden, views.Message(s.page(r), "error.forbidden.title", "error.forbidden.text"))
				return
			case id.MustChange && rt.pattern != passwordPath:
				// An administrator gave a temporary password: the only way on is to choose one's own.
				if r.Method == http.MethodGet || r.Method == http.MethodHead {
					http.Redirect(w, r, passwordPath, http.StatusSeeOther)
					return
				}
				s.render(w, r, http.StatusForbidden, views.Message(s.page(r), "error.mustchange.title", "error.mustchange.text"))
				return
			}
		}
		rt.handler(w, r)
	})
}

// identify reads the session of the request. ok is false when the answer has
// already been written: the database failed, and the visitor is neither let in
// nor treated as a guest, because that would sign them out on a hiccup.
func (s *server) identify(w http.ResponseWriter, r *http.Request) (id *auth.Identity, expired, ok bool) {
	token := s.sessionToken(r)
	if token == "" || s.Auth == nil {
		return nil, false, true
	}
	got, err := s.Auth.Authenticate(r.Context(), token)
	switch {
	case err == nil:
		return &got, false, true
	case errors.Is(err, auth.ErrNoSession):
		s.clearSession(w)
		return nil, true, true
	default:
		s.Log.Error("checking a session", "error", err, "request", requestID(r))
		w.Header().Set("Retry-After", "30")
		s.render(w, r, http.StatusServiceUnavailable, views.Message(s.page(r), "error.unavailable.title", "error.unavailable.text"))
		return nil, false, false
	}
}

// sendToLogin answers a guest who asked for a page that needs an account.
func (s *server) sendToLogin(w http.ResponseWriter, r *http.Request, expired bool) {
	if r.Header.Get("HX-Request") == "true" {
		w.Header().Set("HX-Redirect", "/login")
		w.WriteHeader(http.StatusUnauthorized)
		return
	}
	target := "/login"
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		q := url.Values{"next": {localPath(r.URL.RequestURI())}}
		if expired {
			q.Set("reason", "expired")
		}
		target += "?" + q.Encode()
	} else if expired {
		target += "?reason=expired"
	}
	http.Redirect(w, r, target, http.StatusSeeOther)
}
