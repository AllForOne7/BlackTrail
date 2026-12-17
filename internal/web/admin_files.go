package web

import (
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// maxUploadBytes bounds a whole upload request: the biggest file and the
// little that surrounds it in a multipart body.
const maxUploadBytes = editor.MaxFileBytes + 1<<20

// uploadWindow is how long an upload may take. The server's usual read and
// write limits are short and would cut a large file on a slow line.
const uploadWindow = 10 * time.Minute

var (
	errNoFile = errors.New("no file in the request")
	errBadReq = errors.New("not a multipart request")
)

// isUploadPath tells whether the path is one that takes a file.
func isUploadPath(p string) bool {
	var rest string
	var ok bool
	switch {
	case strings.HasPrefix(p, "/admin/tasks/"):
		rest, ok = strings.CutSuffix(strings.TrimPrefix(p, "/admin/tasks/"), "/files")
	case strings.HasPrefix(p, "/admin/articles/"):
		rest, ok = strings.CutSuffix(strings.TrimPrefix(p, "/admin/articles/"), "/images")
	}
	return ok && isDigits(rest)
}

// filePart finds the part of the form that holds the file. The body is read as
// a stream: a large file goes to the disk and never sits in memory, and no
// temporary copy is made on a file system that may be small.
func filePart(r *http.Request) (*multipart.Part, error) {
	mr, err := r.MultipartReader()
	if err != nil {
		return nil, errBadReq
	}
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			return nil, errNoFile
		}
		if err != nil {
			return nil, err
		}
		if part.FormName() == "file" && part.FileName() != "" {
			return part, nil
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(part, 1<<20))
	}
}

// uploadFailure says what to show for a failed upload.
func uploadFailure(err error, kind string) (status int, banner string) {
	var tooBig *http.MaxBytesError
	switch {
	case errors.Is(err, errNoFile), errors.Is(err, errBadReq):
		return http.StatusUnprocessableEntity, "ed.banner.up.nofile"
	case errors.Is(err, files.ErrTooLarge), errors.As(err, &tooBig):
		return http.StatusRequestEntityTooLarge, "ed.banner.up.large"
	case errors.Is(err, files.ErrNotImage):
		return http.StatusUnprocessableEntity, "ed.banner.up.badimage"
	case errors.Is(err, editor.ErrLimit):
		return http.StatusUnprocessableEntity, "ed.banner.up.limit." + kind
	case errors.Is(err, editor.ErrArchived):
		return http.StatusConflict, "ed.banner.up.archived"
	}
	return 0, ""
}

func (s *server) uploadDeadlines(w http.ResponseWriter) {
	rc := http.NewResponseController(w)
	_ = rc.SetReadDeadline(time.Now().Add(uploadWindow))
	_ = rc.SetWriteDeadline(time.Now().Add(uploadWindow))
}

// ---------- files of a task ----------

func (s *server) taskFilesPage(w http.ResponseWriter, r *http.Request, id int64, status int, banner string) {
	t, err := s.Editor.Task(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading a task", err)
		return
	}
	path := "/admin/tasks/" + strconv.FormatInt(id, 10)
	s.showTaskForm(w, r, status, t, func(f *views.TaskForm) { f.Banner, f.Kind = banner, "err" }, path)
}

func (s *server) adminFileAdd(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Editor == nil || s.Files == nil || !ok {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	// Who may add, and to what, is settled before a single byte is taken in.
	t, err := s.Editor.Task(r.Context(), a, id)
	if err != nil {
		s.adminFail(w, r, "loading a task", err)
		return
	}
	if t.Status == editor.Archived {
		s.taskFilesPage(w, r, id, http.StatusConflict, "ed.banner.up.archived")
		return
	}
	s.uploadDeadlines(w)
	key, name, size, err := s.receive(r)
	if err == nil {
		_, err = s.Editor.AddTaskFile(r.Context(), a, id, name, size, key)
		if err != nil {
			s.discard(key)
		}
	}
	if err != nil {
		if status, banner := uploadFailure(err, "file"); banner != "" {
			s.taskFilesPage(w, r, id, status, banner)
			return
		}
		s.adminFail(w, r, "adding a file", err)
		return
	}
	http.Redirect(w, r, "/admin/tasks/"+strconv.FormatInt(id, 10)+"?done=uploaded", http.StatusSeeOther)
}

func (s *server) adminFileDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	fileID, ok2 := paramID(r, "fileID")
	if s.Editor == nil || s.Files == nil || !ok || !ok2 {
		s.notFound(w, r)
		return
	}
	key, err := s.Editor.DeleteTaskFile(r.Context(), actorOf(r), id, fileID)
	if errors.Is(err, editor.ErrArchived) {
		s.taskFilesPage(w, r, id, http.StatusConflict, "ed.banner.up.archived")
		return
	}
	if err != nil {
		s.adminFail(w, r, "deleting a file", err)
		return
	}
	s.discard(key)
	http.Redirect(w, r, "/admin/tasks/"+strconv.FormatInt(id, 10)+"?done=removed", http.StatusSeeOther)
}

// ---------- pictures of an article ----------

func (s *server) articleImagesPage(w http.ResponseWriter, r *http.Request, id int64, status int, banner string) {
	art, err := s.Editor.Article(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading an article", err)
		return
	}
	path := "/admin/articles/" + strconv.FormatInt(id, 10)
	s.showArticleForm(w, r, status, art, false, func(f *views.ArticleForm) { f.Banner, f.Kind = banner, "err" }, path)
}

func (s *server) adminImageAdd(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Editor == nil || s.Files == nil || !ok {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	if _, err := s.Editor.Article(r.Context(), a, id); err != nil {
		s.adminFail(w, r, "loading an article", err)
		return
	}
	s.uploadDeadlines(w)
	key, name, kind, size, err := s.receiveImage(r)
	if err == nil {
		_, err = s.Editor.AddArticleImage(r.Context(), a, id, name, kind, size, key)
		if err != nil {
			s.discard(key)
		}
	}
	if err != nil {
		if status, banner := uploadFailure(err, "image"); banner != "" {
			s.articleImagesPage(w, r, id, status, banner)
			return
		}
		s.adminFail(w, r, "adding an image", err)
		return
	}
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"?done=uploaded", http.StatusSeeOther)
}

func (s *server) adminImageDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	imageID, ok2 := paramID(r, "imageID")
	if s.Editor == nil || s.Files == nil || !ok || !ok2 {
		s.notFound(w, r)
		return
	}
	key, err := s.Editor.DeleteArticleImage(r.Context(), actorOf(r), id, imageID)
	if err != nil {
		s.adminFail(w, r, "deleting an image", err)
		return
	}
	s.discard(key)
	http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(id, 10)+"?done=removed", http.StatusSeeOther)
}

// adminArticleImage shows a picture in the editor, drafts included. Only the
// author of the article and administrators get it.
func (s *server) adminArticleImage(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	imageID, ok2 := paramID(r, "imageID")
	if s.Editor == nil || !ok || !ok2 {
		s.notFound(w, r)
		return
	}
	im, err := s.Editor.ArticleImage(r.Context(), actorOf(r), id, imageID)
	if err != nil {
		s.adminFail(w, r, "finding a picture", err)
		return
	}
	s.sendImage(w, r, im.Key, im.ContentType, "private, no-store")
}

// ---------- shared ----------

func paramID(r *http.Request, name string) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, name), 10, 64)
	return id, err == nil && id > 0
}

// receive stores the file of the request and returns its key, its cleaned name
// and its size. An empty file counts as no file.
func (s *server) receive(r *http.Request) (key, name string, size int64, err error) {
	part, err := filePart(r)
	if err != nil {
		return "", "", 0, err
	}
	name = part.FileName()
	key, size, err = s.Files.Save(part, editor.MaxFileBytes)
	if err != nil {
		return "", "", 0, err
	}
	if size == 0 {
		s.discard(key)
		return "", "", 0, errNoFile
	}
	return key, name, size, nil
}

// receiveImage stores a picture, if the bytes really are one of an allowed type.
func (s *server) receiveImage(r *http.Request) (key, name, kind string, size int64, err error) {
	part, err := filePart(r)
	if err != nil {
		return "", "", "", 0, err
	}
	name = part.FileName()
	key, size, kind, err = s.Files.SaveImage(part, editor.MaxImageBytes)
	if err != nil {
		return "", "", "", 0, err
	}
	return key, name, kind, size, nil
}

// discard removes bytes that no record points to.
func (s *server) discard(key string) {
	if key == "" {
		return
	}
	if err := s.Files.Remove(key); err != nil {
		s.Log.Error("removing a stored file", "error", err)
	}
}

// humanSize writes a size in the language of the reader.
func humanSize(p views.Page, n int64) string {
	switch {
	case n < 1<<10:
		return fmt.Sprintf("%d %s", n, p.T("ed.size.b"))
	case n < 1<<20:
		return fmt.Sprintf("%.1f %s", float64(n)/(1<<10), p.T("ed.size.kb"))
	}
	return fmt.Sprintf("%.1f %s", float64(n)/(1<<20), p.T("ed.size.mb"))
}

func fileRows(p views.Page, list []editor.File) []views.FileRow {
	out := make([]views.FileRow, len(list))
	for i, f := range list {
		out[i] = views.FileRow{ID: f.ID, Name: f.Name, Size: humanSize(p, f.Size), Added: stamp(f.CreatedAt)}
	}
	return out
}

var imageLabels = map[string]string{files.PNG: "PNG", files.JPEG: "JPEG", files.GIF: "GIF", files.WebP: "WebP"}

func imageRows(p views.Page, articleID int64, body editor.Article) []views.ImageRow {
	out := make([]views.ImageRow, len(body.Images))
	for i, im := range body.Images {
		id := strconv.FormatInt(im.ID, 10)
		ref := "(img:" + id + ")"
		out[i] = views.ImageRow{ID: im.ID, URL: "/admin/articles/" + strconv.FormatInt(articleID, 10) + "/images/" + id,
			Type: imageLabels[im.ContentType], Size: humanSize(p, im.Size), Snippet: "![](img:" + id + ")",
			Used: strings.Contains(body.Body.UK, ref) || strings.Contains(body.Body.EN, ref)}
	}
	return out
}
