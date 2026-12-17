package web

import (
	"errors"
	"io"
	"mime"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// downloadWindow is how long a download may take. The server has a short write
// timeout for pages, which would cut a large file on a slow line.
const downloadWindow = 10 * time.Minute

// article shows a published article. A guest reads it too.
func (s *server) article(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	var userID int64
	if id := identity(r); id != nil {
		userID = id.ID
	}
	pg, err := s.Learn.Article(r.Context(), chi.URLParam(r, "slug"), userID, p.Lang)
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading an article", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	v := articleView(p, pg)
	// The result of a test that was just handed in is waiting here after the redirect.
	slug := chi.URLParam(r, "slug")
	if f := s.takeFlash(w, r, "/articles/"+slug); userID != 0 && f != nil && f.Quiz != nil {
		markQuiz(&v.Quiz, learn.QuizOutcome{Kind: learn.QuizMarked, Chosen: f.Quiz.Chosen, Right: f.Quiz.Right,
			Correct: f.Quiz.Correct, Total: f.Quiz.Total, Passed: f.Quiz.Passed})
		w.Header().Set("Cache-Control", "no-store")
	}
	s.render(w, r, http.StatusOK, views.Article(p, v))
}

func articleView(p views.Page, pg learn.ArticlePage) views.ArticleView {
	a := pg.Article
	fallback := false
	pick := func(t learn.Text) string {
		text, fb := t.Pick(p.Lang)
		fallback = fallback || fb
		return text
	}
	out := views.ArticleView{Slug: a.Slug, Title: pick(a.Title), Minutes: pg.Minutes, Guest: pg.Guest, Track: a.Track}
	if a.TopicSlug != "" {
		out.Topic, out.TopicSlug = pick(a.TopicTitle), a.TopicSlug
	}
	var toc []heading
	out.Body, toc = renderWithImages(pick(a.Body), true, "/articles/"+a.Slug+"/images/")
	for _, h := range toc {
		out.Contents = append(out.Contents, views.ContentsItem{ID: h.ID, Text: h.Text, Level: h.Level})
	}
	for _, t := range pg.Tasks {
		item := views.CatalogItem{Slug: t.Slug, Title: pick(t.Title), Difficulty: t.Difficulty, Points: t.Points}
		if !pg.Guest {
			item.Status = t.Status()
		}
		out.Tasks = append(out.Tasks, item)
	}
	out.Fallback = fallback
	out.Quiz = quizView(pg)
	return out
}

// download sends a file of a task. It goes out only as an attachment of an
// unknown type, with a policy that lets nothing run, so that a file can never
// become a page of this site.
func (s *server) download(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil || s.Files == nil {
		s.notFound(w, r)
		return
	}
	fileID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || fileID <= 0 {
		s.notFound(w, r)
		return
	}
	meta, err := s.Learn.File(r.Context(), chi.URLParam(r, "slug"), fileID)
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("finding a file", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	s.sendTaskFile(w, r, meta.ID, meta.Key, meta.Name)
}

// sendTaskFile sends one stored file as an attachment; id is only for the log.
func (s *server) sendTaskFile(w http.ResponseWriter, r *http.Request, id int64, key, name string) {
	f, info, err := s.Files.Open(key)
	if errors.Is(err, files.ErrNotFound) {
		// The database knows the file, the disk does not: that is our fault, not the visitor's.
		s.Log.Error("a file is missing on disk", "file", id, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	if err != nil {
		s.Log.Error("opening a file", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	defer f.Close()
	// ResponseController lifts the short write timeout for this one response.
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(downloadWindow))
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": name}))
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", "private, no-store")
	http.ServeContent(w, r, "", info.ModTime(), io.ReadSeeker(f))
}

// imageWindow is how long a picture may take to send, like downloadWindow.
const imageWindow = time.Minute

// sendImage sends a stored picture. The type comes from the database, where
// only the four allowed ones can be, and the policy lets nothing in it run.
func (s *server) sendImage(w http.ResponseWriter, r *http.Request, key, contentType, cache string) {
	if s.Files == nil {
		s.notFound(w, r)
		return
	}
	f, info, err := s.Files.Open(key)
	if errors.Is(err, files.ErrNotFound) {
		s.Log.Error("a picture is missing on disk", "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	if err != nil {
		s.Log.Error("opening a picture", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	defer f.Close()
	_ = http.NewResponseController(w).SetWriteDeadline(time.Now().Add(imageWindow))
	h := w.Header()
	h.Set("Content-Type", contentType)
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	h.Set("Cache-Control", cache)
	http.ServeContent(w, r, "", info.ModTime(), io.ReadSeeker(f))
}

// articleImage serves a picture of a published article to anybody.
func (s *server) articleImage(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if s.Learn == nil || err != nil || id <= 0 {
		s.notFound(w, r)
		return
	}
	im, err := s.Learn.ArticleImage(r.Context(), chi.URLParam(r, "slug"), id)
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("finding a picture", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	s.sendImage(w, r, im.Key, im.ContentType, "public, max-age=300")
}
