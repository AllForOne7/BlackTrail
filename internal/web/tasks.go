package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Learning is what the task pages need from the rules of tasks.
type Learning interface {
	Page(ctx context.Context, slug string, userID int64) (learn.Page, error)
	Answer(ctx context.Context, userID int64, slug string, questionID int64, answer string) (learn.Verdict, error)
	OpenHint(ctx context.Context, userID int64, slug string, hintID int64) error
	Catalog(ctx context.Context, userID int64, f learn.Filter) (learn.Catalog, error)
	Article(ctx context.Context, slug string, userID int64, lang string) (learn.ArticlePage, error)
	Articles(ctx context.Context, userID int64) ([]learn.ListedArticle, error)
	SubmitQuiz(ctx context.Context, userID int64, slug, lang, version string, answers []int) (learn.QuizOutcome, error)
	File(ctx context.Context, slug string, fileID int64) (learn.File, error)
	ArticleImage(ctx context.Context, slug string, imageID int64) (learn.Image, error)
	Track(ctx context.Context, track string, userID int64) (learn.TrackPage, error)
	Topic(ctx context.Context, slug string, userID int64) (learn.TopicPage, error)
	Leaderboard(ctx context.Context, viewer int64) (learn.Board, error)
	ProfileOf(ctx context.Context, handle string) (learn.Profile, error)
	Me(ctx context.Context, userID int64) (learn.Profile, error)
}

// task shows the task. A guest reads the condition; the rest needs an account.
func (s *server) task(w http.ResponseWriter, r *http.Request) {
	// The result of an answer that was just sent is waiting here after the redirect.
	if identity(r) != nil {
		if f := s.takeFlash(w, r, "/tasks/"+chi.URLParam(r, "slug")); f != nil && f.Verdict != nil {
			w.Header().Set("Cache-Control", "no-store")
			s.showTask(w, r, http.StatusOK, f.Verdict, f.Typed)
			return
		}
	}
	s.showTask(w, r, http.StatusOK, nil, "")
}

// showTask renders the page. verdict is the result of an answer that was just sent,
// typed what was typed when it was wrong.
func (s *server) showTask(w http.ResponseWriter, r *http.Request, status int, verdict *learn.Verdict, typed string) {
	slug := chi.URLParam(r, "slug")
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	var userID int64
	if id := identity(r); id != nil {
		userID = id.ID
	}
	pg, err := s.Learn.Page(r.Context(), slug, userID)
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("loading a task", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	p := s.page(r)
	p.Path = "/tasks/" + slug // a POST address is not a page: switches and sign-in come back to the task
	view := taskView(p, pg, verdict)
	if verdict != nil && verdict.Kind != learn.Correct && verdict.Kind != learn.Already {
		for i := range view.Questions {
			if view.Questions[i].Verdict != nil {
				view.Questions[i].Verdict.Typed = typed
			}
		}
	}
	s.render(w, r, status, views.Task(p, view))
}

// taskView prepares the texts of the page in its language.
func taskView(p views.Page, pg learn.Page, v *learn.Verdict) views.TaskView {
	fallback := false
	pick := func(t learn.Text) string {
		text, fb := t.Pick(p.Lang)
		fallback = fallback || fb
		return text
	}
	t := pg.Task
	out := views.TaskView{
		Slug: t.Slug, Title: pick(t.Title), Body: renderMarkdown(pick(t.Body)), Steps: renderMarkdown(pick(t.Steps)),
		Track: t.Track, TopicTitle: pick(t.TopicTitle), TopicSlug: t.TopicSlug, Difficulty: t.Difficulty, Connection: t.Connection,
		Guest: pg.Guest, QuestionCount: len(pg.Questions), SolvedCount: pg.SolvedN,
		Earned: pg.Earned, Total: pg.Total, Passed: pg.Passed, HintCount: pg.HintCount, NextHint: pg.NextHint,
	}
	for i, q := range pg.Questions {
		qv := views.QuestionView{ID: q.ID, Number: i + 1, Prompt: pick(q.Prompt), Points: q.Points,
			Format: q.FormatHint, Solved: q.Solved, Earned: q.Earned}
		if v != nil && v.QuestionID == q.ID {
			qv.Verdict = verdictView(p, v)
		}
		out.Questions = append(out.Questions, qv)
	}
	for _, a := range pg.Articles {
		title, _ := a.Title.Pick(p.Lang)
		out.Articles = append(out.Articles, views.ArticleLink{Slug: a.Slug, Title: title, Minutes: a.Minutes(p.Lang)})
	}
	for _, f := range pg.Files {
		out.Files = append(out.Files, views.FileLink{ID: f.ID, Name: f.Name, Size: p.Size(f.Size)})
	}
	for _, h := range pg.Opened {
		out.Hints = append(out.Hints, views.HintView{Number: h.Number, Text: pick(h.Text)})
	}
	link := func(l *learn.Link) *views.LinkView {
		if l == nil {
			return nil
		}
		return &views.LinkView{Slug: l.Slug, Title: pick(l.Title)}
	}
	out.Prev, out.Next = link(pg.Prev), link(pg.Next)
	out.Fallback = fallback
	return out
}

func verdictView(p views.Page, v *learn.Verdict) *views.VerdictView {
	out := &views.VerdictView{Points: v.Points}
	switch v.Kind {
	case learn.Correct:
		out.Kind = "correct"
	case learn.Wrong:
		out.Kind = "wrong"
	case learn.Already:
		out.Kind = "already"
		out.Date = v.SolvedAt.In(localtime.Zone).Format("02.01.2006")
	case learn.Empty:
		out.Kind = "empty"
	case learn.TooLong:
		out.Kind = "long"
	case learn.Limited:
		out.Kind = "limited"
		out.Seconds = max(1, int((v.RetryAfter+time.Second-1)/time.Second))
	}
	return out
}

// answer checks an answer and shows the same page with the result in place.
// The page is the response of the POST, and nothing is kept in the address.
func (s *server) answer(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if s.Learn == nil || r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	qid, err := strconv.ParseInt(r.PostFormValue("question"), 10, 64)
	if err != nil || qid <= 0 {
		s.notFound(w, r)
		return
	}
	id := identity(r)
	v, err := s.Learn.Answer(r.Context(), id.ID, slug, qid, r.PostFormValue("answer"))
	switch {
	case errors.Is(err, learn.ErrNotFound):
		s.notFound(w, r)
		return
	case err != nil:
		s.Log.Error("checking an answer", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	status := http.StatusOK
	switch v.Kind {
	case learn.Empty, learn.TooLong:
		status = http.StatusUnprocessableEntity
	case learn.Limited:
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int((v.RetryAfter+time.Second-1)/time.Second))))
	}
	// An answer that was judged is shown after a redirect: a refresh must not send it again.
	typed := r.PostFormValue("answer")
	if v.Kind == learn.Correct || v.Kind == learn.Already {
		typed = "" // an accepted flag is not left lying in a cookie
	}
	if status == http.StatusOK && s.putFlash(w, flash{Path: "/tasks/" + slug, Verdict: &v, Typed: typed}) {
		http.Redirect(w, r, "/tasks/"+slug+"#answer", http.StatusSeeOther)
		return
	}
	s.showTask(w, r, status, &v, typed)
}

// openHint opens the next hint and goes back to the task.
func (s *server) openHint(w http.ResponseWriter, r *http.Request) {
	slug := chi.URLParam(r, "slug")
	if s.Learn == nil || r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	hint, _ := strconv.ParseInt(r.PostFormValue("hint"), 10, 64)
	err := s.Learn.OpenHint(r.Context(), identity(r).ID, slug, hint)
	switch {
	case errors.Is(err, learn.ErrNotFound):
		s.notFound(w, r)
		return
	case err != nil:
		s.Log.Error("opening a hint", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	http.Redirect(w, r, "/tasks/"+slug+"#hints", http.StatusSeeOther)
}

// catalog lists the tasks. The filter is in the address, so a page can be
// shared and the Back button works; nothing about the visitor is in it.
func (s *server) catalog(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	q := r.URL.Query()
	f := learn.Filter{Query: q.Get("q"), Topic: q.Get("topic"), Sort: q.Get("sort"), Tracks: q["track"], Statuses: q["status"]}
	for _, d := range q["diff"] {
		if n, err := strconv.Atoi(d); err == nil {
			f.Diffs = append(f.Diffs, n)
		}
	}
	var userID int64
	if id := identity(r); id != nil {
		userID = id.ID
	}
	c, err := s.Learn.Catalog(r.Context(), userID, f)
	if err != nil {
		s.Log.Error("loading the catalog", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	p := s.page(r)
	p.Path = "/tasks" // the language switch returns to the catalog without a stale filter in a POST
	if r.URL.RawQuery != "" {
		p.Path = "/tasks?" + r.URL.RawQuery
	}
	s.render(w, r, http.StatusOK, views.Catalog(p, catalogView(p, c)))
}

func catalogView(p views.Page, c learn.Catalog) views.CatalogView {
	out := views.CatalogView{
		Total: c.Total, Shown: len(c.Items), Guest: c.Guest, Query: c.Filter.Query, Topic: c.Filter.Topic,
		Sort: c.Filter.Sort, Tracks: c.Filter.Tracks, Statuses: c.Filter.Statuses, Active: c.Filter.Active(),
	}
	for _, d := range c.Filter.Diffs {
		out.Diffs = append(out.Diffs, strconv.Itoa(d))
	}
	for _, t := range c.Topics {
		title, _ := t.Title.Pick(p.Lang)
		out.Topics = append(out.Topics, views.TopicOption{Slug: t.Slug, Title: title})
	}
	for _, t := range c.Items {
		title, fb1 := t.Title.Pick(p.Lang)
		summary, fb2 := t.Summary.Pick(p.Lang)
		topic, fb3 := t.TopicTitle.Pick(p.Lang)
		item := views.CatalogItem{
			Slug: t.Slug, Title: title, Summary: summary, Topic: topic, Track: t.Track, Difficulty: t.Difficulty,
			Points: t.Points, Fallback: fb1 || fb2 || fb3,
		}
		if !c.Guest {
			item.Status = t.Status()
		}
		out.Items = append(out.Items, item)
	}
	return out
}
