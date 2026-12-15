package web

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"net/http"
	"sync"
)

// assetVersions maps the name of every static file to a short hash of its
// content. The pages link files as /static/app.css?v=<hash>, so a changed file
// has a new address and can be kept for a year, while an old address never serves
// new content as "immutable".
var assetVersions = sync.OnceValue(func() map[string]string {
	out := map[string]string{}
	files, err := fs.Sub(staticFiles, "static")
	if err != nil {
		panic(err) // the directory is compiled in
	}
	entries, err := fs.ReadDir(files, ".")
	if err != nil {
		panic(err)
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := fs.ReadFile(files, e.Name())
		if err != nil {
			panic(err)
		}
		sum := sha256.Sum256(b)
		out[e.Name()] = hex.EncodeToString(sum[:])
	}
	return out
})

// assetVersion is what goes after "?v=" in a link: the first 12 characters of the hash.
func assetVersion(name string) string {
	if h := assetVersions()[name]; len(h) >= 12 {
		return h[:12]
	}
	return ""
}

// serveAsset sets the cache headers of a static file and serves it. A request
// with the current version is cached for a year; anything else is revalidated
// through the ETag, so a stale link costs one short 304, never old content.
func serveAsset(w http.ResponseWriter, r *http.Request, name string, next http.Handler) {
	h := w.Header()
	if full, ok := assetVersions()[name]; ok {
		h.Set("ETag", `"`+full[:32]+`"`)
		if v := r.URL.Query().Get("v"); v != "" && v == full[:12] {
			h.Set("Cache-Control", "public, max-age=31536000, immutable")
		} else {
			h.Set("Cache-Control", "no-cache")
		}
	} else {
		h.Set("Cache-Control", "no-cache")
	}
	next.ServeHTTP(w, r)
}
