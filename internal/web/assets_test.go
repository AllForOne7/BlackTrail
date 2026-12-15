package web

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
)

var assetLink = regexp.MustCompile(`(?:href|src)="(/static/[a-z.]+\?v=[0-9a-f]{12})"`)

func TestPagesLinkStaticFilesWithTheirVersion(t *testing.T) {
	ts := newTestServer(false)
	body := ts.do(httptest.NewRequest("GET", "/", nil)).Body.String()
	links := assetLink.FindAllStringSubmatch(body, -1)
	if len(links) != 4 {
		t.Fatalf("expected 4 versioned links (css, icon, two scripts), got %d in:\n%s", len(links), body[:min(len(body), 600)])
	}
	for _, l := range links {
		w := ts.do(httptest.NewRequest("GET", l[1], nil))
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" || w.Header().Get("ETag") == "" {
			t.Errorf("%s: %d %v", l[1], w.Code, w.Header())
		}
	}
}

func TestStaticVersionFollowsTheContent(t *testing.T) {
	versions := map[string]bool{}
	for name := range assetVersions() {
		v := assetVersion(name)
		if len(v) != 12 || versions[v] {
			t.Errorf("%s: version %q is short or repeated", name, v)
		}
		versions[v] = true
	}
	if assetVersion("nothing.css") != "" {
		t.Error("an unknown file has no version")
	}
}

func TestStaleOrForgedVersionIsNeverImmutable(t *testing.T) {
	ts := newTestServer(false)
	for _, url := range []string{"/static/app.css", "/static/app.css?v=", "/static/app.css?v=000000000000", "/static/app.css?v=" + assetVersion("task.js"), "/static/app.css?v=" + strings.Repeat("a", 64)} {
		w := ts.do(httptest.NewRequest("GET", url, nil))
		if w.Code != http.StatusOK || w.Header().Get("Cache-Control") != "no-cache" {
			t.Errorf("%s: %d %q", url, w.Code, w.Header().Get("Cache-Control"))
		}
	}
}

func TestStaticRevalidationGivesNotModified(t *testing.T) {
	ts := newTestServer(false)
	first := ts.do(httptest.NewRequest("GET", "/static/app.css", nil))
	etag := first.Header().Get("ETag")
	if etag == "" || first.Body.Len() == 0 {
		t.Fatalf("no ETag or body: %v", first.Header())
	}
	req := httptest.NewRequest("GET", "/static/app.css", nil)
	req.Header.Set("If-None-Match", etag)
	if w := ts.do(req); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("revalidation: %d with %d bytes", w.Code, w.Body.Len())
	}
	req = httptest.NewRequest("GET", "/static/app.css", nil)
	req.Header.Set("If-None-Match", `"stale"`)
	if w := ts.do(req); w.Code != http.StatusOK {
		t.Errorf("a stale ETag must get the file: %d", w.Code)
	}
}
