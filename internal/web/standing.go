package web

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// leaderboard shows the best students. A guest sees it too.
func (s *server) leaderboard(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	b, err := s.Learn.Leaderboard(r.Context(), userIDOf(r))
	if err != nil {
		s.Log.Error("loading the leaderboard", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	v := views.BoardView{Max: learn.BoardSize}
	for _, row := range b.Rows {
		v.Rows = append(v.Rows, boardLine(row, b.MyID))
	}
	if b.Me != nil {
		l := boardLine(*b.Me, b.MyID)
		v.Mine = &l
	}
	s.render(w, r, http.StatusOK, views.Leaderboard(p, v))
}

func boardLine(r learn.BoardRow, me int64) views.BoardLine {
	return views.BoardLine{Rank: r.Rank, Handle: r.Handle, Points: r.Points, Solves: r.Solves, Mine: me != 0 && r.ID == me}
}

// profile is the public page of a person. It never says who is an author or an admin.
func (s *server) profile(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	pr, err := s.Learn.ProfileOf(r.Context(), chi.URLParam(r, "handle"))
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading a profile", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	p.Path = "/u/" + pr.Handle
	s.render(w, r, http.StatusOK, views.Profile(p, profileView(p, pr, false)))
}

// me is the cabinet of the signed-in person.
func (s *server) me(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	p := s.page(r)
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	pr, err := s.Learn.Me(r.Context(), userIDOf(r))
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading the cabinet", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	s.render(w, r, http.StatusOK, views.Me(p, profileView(p, pr, true)))
}

// profileView prepares the texts in the language of the page. fb is set when a
// title had to come from the other language.
func profileView(p views.Page, pr learn.Profile, own bool) views.ProfileView {
	fb := false
	pick := func(x learn.Text) string {
		text, f := x.Pick(p.Lang)
		fb = fb || f
		return text
	}
	v := views.ProfileView{Handle: pr.Handle, About: pr.About, Joined: pr.Joined.In(localtime.Zone).Format("2006-01-02"),
		Points: pr.Points, Solves: pr.Solves, Rank: pr.Rank, Own: own}
	for _, t := range pr.Tracks {
		v.Tracks = append(v.Tracks, views.TrackBar{Track: t.Track, Done: t.Done, Total: t.Total,
			NowSlug: t.Now, NowTitle: pick(t.NowTitle)})
	}
	for _, t := range pr.Finished {
		v.Finished = append(v.Finished, views.FinishedLine{Slug: t.Slug, Track: t.Track, Title: pick(t.Title)})
	}
	for _, r := range pr.Recent {
		v.Recent = append(v.Recent, views.RecentLine{Slug: r.Slug, Track: r.Track, Title: pick(r.Title),
			Points: r.Points, Date: r.At.In(localtime.Zone).Format("2006-01-02")})
	}
	v.Fallback = fb
	return v
}
