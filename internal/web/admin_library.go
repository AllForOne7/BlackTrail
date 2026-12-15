package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/library"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Library is what the pages of the library need from its rules.
type Library interface {
	List(ctx context.Context, a library.Actor, f library.Filter) (library.List, error)
	Find(ctx context.Context, a library.Actor, kind string, id int64) (library.Item, error)
	Remove(ctx context.Context, a library.Actor, kind string, id int64) (library.Removed, error)
}

func libraryActor(r *http.Request) library.Actor {
	id := identity(r)
	return library.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

// kindParam is the kind in the address: a file or a picture, nothing else.
func kindParam(r *http.Request) (string, bool) {
	k := chi.URLParam(r, "kind")
	return k, k == library.File || k == library.Image
}

func (s *server) libraryFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, library.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error(what, "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}

var formatNames = map[string]string{"image/png": "PNG", "image/jpeg": "JPEG", "image/gif": "GIF", "image/webp": "WebP"}

func libraryRow(p views.Page, it library.Item) views.LibraryRow {
	id := strconv.FormatInt(it.ID, 10)
	parent := strconv.FormatInt(it.ParentID, 10)
	row := views.LibraryRow{Kind: it.Kind, ID: it.ID, Name: it.Name, Size: humanSize(p, it.Size), Date: stamp(it.At), Uploader: it.Uploader,
		Parent: "#" + parent, Status: it.ParentStatus, ViewURL: "/admin/files/" + it.Kind + "/" + id}
	if title, _ := pickText(p, it.ParentTitle); title != "" {
		row.Parent = shorten(title, 60)
	}
	if it.UploaderID != 0 {
		row.UploaderURL = "/admin/users/" + strconv.FormatInt(it.UploaderID, 10)
	}
	if it.Kind == library.Image {
		row.Format = formatNames[it.ContentType]
		row.ParentURL = "/admin/articles/" + parent
		row.Thumb = true
		if row.Name == "" {
			row.Name = p.Tf("ed.lib.image.n", it.ID)
		}
		if it.Referenced {
			row.Lock = library.ReasonReferenced
		}
	} else {
		row.ParentURL = "/admin/tasks/" + parent
		switch it.ParentStatus {
		case "published":
			row.Lock = library.ReasonPublished
		case "archived":
			row.Lock = library.ReasonArchived
		}
	}
	return row
}

func (s *server) showLibrary(w http.ResponseWriter, r *http.Request, status int, banner string) {
	q := r.URL.Query()
	f := library.Filter{Query: q.Get("q"), Type: q.Get("type"), Sort: q.Get("sort")}
	f.Page, _ = strconv.Atoi(q.Get("page"))
	list, err := s.Library.List(r.Context(), libraryActor(r), f)
	if err != nil {
		s.libraryFail(w, r, "reading the library", err)
		return
	}
	path := "/admin/files"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = list.Filter
	v := views.AdminLibrary{Query: f.Query, Type: f.Type, Sort: f.Sort, Total: list.Total, Page: list.Page, Pages: list.PageCount,
		Files: list.Totals.Files, Images: list.Totals.Images, FileSize: humanSize(p, list.Totals.FileBytes), ImageSize: humanSize(p, list.Totals.ImageBytes),
		Filtered: f.Query != "" || f.Type != "", Banner: banner, Flash: flashKey(r)}
	for _, it := range list.Items {
		v.Rows = append(v.Rows, libraryRow(p, it))
	}
	link := func(over map[string]string) string {
		u := url.Values{}
		for _, k := range []string{"q", "type", "sort"} {
			if val := q.Get(k); val != "" {
				u.Set(k, val)
			}
		}
		for k, val := range over {
			if val == "" {
				u.Del(k)
			} else {
				u.Set(k, val)
			}
		}
		if len(u) == 0 {
			return "/admin/files"
		}
		return "/admin/files?" + u.Encode()
	}
	v.SortLinks = map[string]string{}
	for _, k := range []string{library.SortNew, library.SortSize, library.SortName} {
		v.SortLinks[k] = link(map[string]string{"sort": k, "page": ""})
	}
	if list.Page > 1 {
		v.PrevURL = link(map[string]string{"page": strconv.Itoa(list.Page - 1)})
	}
	if list.Page < list.PageCount {
		v.NextURL = link(map[string]string{"page": strconv.Itoa(list.Page + 1)})
	}
	s.render(w, r, status, views.AdminLibraryPage(p, v))
}

func (s *server) adminLibrary(w http.ResponseWriter, r *http.Request) {
	if s.Library == nil {
		s.notFound(w, r)
		return
	}
	s.showLibrary(w, r, http.StatusOK, "")
}

// adminLibraryItem shows a picture or hands over a file to an administrator.
func (s *server) adminLibraryItem(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	kind, okKind := kindParam(r)
	if s.Library == nil || s.Files == nil || !ok || !okKind {
		s.notFound(w, r)
		return
	}
	it, err := s.Library.Find(r.Context(), libraryActor(r), kind, id)
	if err != nil {
		s.libraryFail(w, r, "finding an item", err)
		return
	}
	if it.Kind == library.Image {
		s.sendImage(w, r, it.Key, it.ContentType, "private, no-store")
		return
	}
	s.sendTaskFile(w, r, it.ID, it.Key, it.Name)
}

func (s *server) adminLibraryRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	kind, okKind := kindParam(r)
	if s.Library == nil || s.Files == nil || !ok || !okKind {
		s.notFound(w, r)
		return
	}
	got, err := s.Library.Remove(r.Context(), libraryActor(r), kind, id)
	var inUse *library.InUseError
	switch {
	case errors.As(err, &inUse):
		s.showLibrary(w, r, http.StatusConflict, "ed.lib.busy."+inUse.Reason)
		return
	case err != nil:
		s.libraryFail(w, r, "removing from the library", err)
		return
	}
	s.discard(got.Key)
	http.Redirect(w, r, "/admin/files?done=removed", http.StatusSeeOther)
}
