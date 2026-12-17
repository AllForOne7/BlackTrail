package web

import (
	"encoding/base64"
	"encoding/json"
	"net/http"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// A result that a POST has produced is shown by the page the person is sent to
// (post, redirect, get), so that refreshing the page does not send the form
// again. The result travels in a short cookie, is read once and is only for the
// page it names. It changes nothing on the server: a cookie made up by hand only
// shows the person a banner they could have typed themselves.

const (
	flashCookie = "bt_flash"
	flashMaxAge = 120  // seconds
	flashLimit  = 3000 // bytes of the cookie; a larger result is shown without a redirect
)

type flash struct {
	Path    string         `json:"p"` // the page it is for
	Verdict *learn.Verdict `json:"v,omitempty"`
	Typed   string         `json:"t,omitempty"`
	Quiz    *flashQuiz     `json:"q,omitempty"`
}

type flashQuiz struct {
	Chosen  []int  `json:"c"`
	Right   []bool `json:"r"`
	Correct int    `json:"n"`
	Total   int    `json:"m"`
	Passed  bool   `json:"ok"`
}

// putFlash leaves the result for the next page. It reports false when it does
// not fit, and the caller then shows the result itself.
func (s *server) putFlash(w http.ResponseWriter, f flash) bool {
	raw, err := json.Marshal(f)
	if err != nil {
		return false
	}
	value := base64.RawURLEncoding.EncodeToString(raw)
	if len(value) > flashLimit {
		return false
	}
	http.SetCookie(w, &http.Cookie{
		Name: flashCookie, Value: value, Path: "/", MaxAge: flashMaxAge,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	return true
}

// takeFlash returns the result left for path and forgets it. A result for
// another page, or one that cannot be read, is dropped.
func (s *server) takeFlash(w http.ResponseWriter, r *http.Request, path string) *flash {
	c, err := r.Cookie(flashCookie)
	if err != nil {
		return nil
	}
	http.SetCookie(w, &http.Cookie{
		Name: flashCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: s.CookieSecure, SameSite: http.SameSiteLaxMode,
	})
	if len(c.Value) > flashLimit {
		return nil
	}
	raw, err := base64.RawURLEncoding.DecodeString(c.Value)
	if err != nil {
		return nil
	}
	var f flash
	if json.Unmarshal(raw, &f) != nil || f.Path != path {
		return nil
	}
	// The page for a result is told which questions are right only by a passed test.
	if f.Quiz != nil && (len(f.Quiz.Chosen) > learn.MaxQuizQuestions || len(f.Quiz.Right) > learn.MaxQuizQuestions) {
		return nil
	}
	return &f
}
