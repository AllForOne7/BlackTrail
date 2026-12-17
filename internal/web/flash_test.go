package web

import (
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func flashRequest(value string) *http.Request {
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(&http.Cookie{Name: flashCookie, Value: value})
	return r
}

func TestAFlashIsForOnePageAndIsReadOnce(t *testing.T) {
	s := &server{}
	w := httptest.NewRecorder()
	if !s.putFlash(w, flash{Path: "/tasks/a", Typed: "x"}) {
		t.Fatal("a small flash did not fit")
	}
	value := w.Result().Cookies()[0].Value
	c := w.Result().Cookies()[0]
	if !c.HttpOnly || c.MaxAge <= 0 || c.MaxAge > 300 || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("cookie: %+v", c)
	}

	// For the page it names; the cookie is cleared by whoever reads it.
	w = httptest.NewRecorder()
	if f := s.takeFlash(w, flashRequest(value), "/tasks/a"); f == nil || f.Typed != "x" {
		t.Errorf("not delivered: %+v", f)
	}
	if got := w.Result().Cookies(); len(got) != 1 || got[0].MaxAge >= 0 {
		t.Errorf("the cookie was not cleared: %v", got)
	}
	// For another page: nothing is shown, and it is dropped.
	w = httptest.NewRecorder()
	if f := s.takeFlash(w, flashRequest(value), "/tasks/b"); f != nil {
		t.Errorf("shown on another page: %+v", f)
	}
	if got := w.Result().Cookies(); len(got) != 1 || got[0].MaxAge >= 0 {
		t.Errorf("a flash for another page stayed: %v", got)
	}
	// No cookie, no change.
	w = httptest.NewRecorder()
	if f := s.takeFlash(w, httptest.NewRequest("GET", "/", nil), "/tasks/a"); f != nil || len(w.Result().Cookies()) != 0 {
		t.Error("something came from nothing")
	}
}

func TestADamagedFlashIsIgnored(t *testing.T) {
	s := &server{}
	for name, v := range map[string]string{
		"not base64": "%%%",
		"not json":   base64.RawURLEncoding.EncodeToString([]byte("hello")),
		"too long":   strings.Repeat("A", flashLimit+1),
		"too many answers": base64.RawURLEncoding.EncodeToString([]byte(
			`{"p":"/articles/a","q":{"c":[` + strings.Repeat("0,", 40) + `0],"r":[],"n":0,"m":0}}`)),
	} {
		if f := s.takeFlash(httptest.NewRecorder(), flashRequest(v), "/articles/a"); f != nil {
			t.Errorf("%s: %+v", name, f)
		}
	}
}

func TestAFlashThatDoesNotFitIsNotSent(t *testing.T) {
	w := httptest.NewRecorder()
	if (&server{}).putFlash(w, flash{Path: "/tasks/a", Typed: strings.Repeat("я", 2000)}) || len(w.Result().Cookies()) != 0 {
		t.Error("an oversize cookie was set")
	}
}
