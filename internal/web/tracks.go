package web

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// track shows the topics of a track in order. A guest reads it too.
func (s *server) track(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	pg, err := s.Learn.Track(r.Context(), chi.URLParam(r, "track"), userIDOf(r))
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading a track", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	fb := false
	v := views.TrackView{Track: pg.Track, Done: pg.Done, Total: pg.Total, Guest: pg.Guest}
	for _, t := range pg.Topics {
		b := topicBlock(p, t, pg.Guest, &fb)
		b.Now = t.Slug == pg.Now
		v.Topics = append(v.Topics, b)
	}
	v.Fallback = fb
	s.render(w, r, http.StatusOK, views.Track(p, v))
}

// topic shows one topic with its tasks and articles.
func (s *server) topic(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	pg, err := s.Learn.Topic(r.Context(), chi.URLParam(r, "slug"), userIDOf(r))
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading a topic", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	fb := false
	v := views.TopicView{Track: pg.Topic.Track, Guest: pg.Guest, Topic: topicBlock(p, pg.Topic, pg.Guest, &fb)}
	v.Fallback = fb
	s.render(w, r, http.StatusOK, views.Topic(p, v))
}

// topicBlock turns a topic into what the pages show. A guest gets no status. fb is set when any text
// had to be taken from the other language.
func topicBlock(p views.Page, t learn.Topic, guest bool, fb *bool) views.TopicBlock {
	pick := func(x learn.Text) string {
		text, f := x.Pick(p.Lang)
		*fb = *fb || f
		return text
	}
	b := views.TopicBlock{Slug: t.Slug, Title: pick(t.Title), Description: pick(t.Description), Total: len(t.Tasks)}
	if !guest {
		b.Done = t.Done()
	}
	for _, task := range t.Tasks {
		item := views.CatalogItem{Slug: task.Slug, Title: pick(task.Title), Difficulty: task.Difficulty, Points: task.Points}
		if !guest {
			item.Status = task.Status()
		}
		b.Tasks = append(b.Tasks, item)
	}
	for _, a := range t.Articles {
		b.Articles = append(b.Articles, views.ArticleLink{Slug: a.Slug, Title: pick(a.Title), Minutes: a.Minutes(p.Lang)})
	}
	return b
}

// userIDOf is the id of the signed-in person, 0 for a guest.
func userIDOf(r *http.Request) int64 {
	if id := identity(r); id != nil {
		return id.ID
	}
	return 0
}
