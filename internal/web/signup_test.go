package web

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/auth"
)

func getRequest(path string) *http.Request { return httptest.NewRequest(http.MethodGet, path, nil) }

func TestSignUpClosed(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.regClosed = true
	w := ts.do(getRequest("/register"))
	if body := w.Body.String(); w.Code != http.StatusOK || strings.Contains(body, `action="/register"`) || !strings.Contains(body, "Реєстрацію закрито") {
		t.Errorf("the closed page: %d %s", w.Code, body)
	}
	if strings.Contains(ts.do(getRequest("/login")).Body.String(), `href="/register`) {
		t.Error("the sign-in page must not offer to register")
	}
	w = ts.do(sameOrigin(post("/register", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "password2": {"correct horse"}})))
	if w.Code != http.StatusForbidden || ts.auth.last().kind == "register" {
		t.Errorf("posting to a closed sign-up: %d, call %q", w.Code, ts.auth.last().kind)
	}
}

func TestSignUpWithAGroupCode(t *testing.T) {
	ts := newTestServer(false)
	ts.auth.regNeeds = true
	if !strings.Contains(ts.do(getRequest("/register")).Body.String(), `name="code"`) {
		t.Fatal("the form must ask for the code")
	}
	form := url.Values{"handle": {"olena"}, "password": {"correct horse"}, "password2": {"correct horse"}, "code": {"Group-2026"}}
	ts.do(sameOrigin(post("/register", form)))
	if got := ts.auth.last(); got.kind != "register" || got.code != "Group-2026" {
		t.Errorf("the code must reach the rules: %+v", got)
	}
	ts.auth.failWith = auth.ErrRegistrationCode
	w := ts.do(sameOrigin(post("/register", form)))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Код групи не підходить") {
		t.Errorf("a wrong code: %d", w.Code)
	}
}

func TestPasswordIsTypedTwice(t *testing.T) {
	ts := newTestServer(false)
	w := ts.do(sameOrigin(post("/register", url.Values{"handle": {"olena"}, "password": {"correct horse"}, "password2": {"correct hose"}})))
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Паролі не збігаються") || ts.auth.last().kind == "register" {
		t.Errorf("two different passwords: %d, call %q", w.Code, ts.auth.last().kind)
	}
}
