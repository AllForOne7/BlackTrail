package web

import (
	"net/http"
	"strconv"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// The pages of "as a student" show a task or an article with the very templates
// of the site, made from what the editor holds. They only read: there is no
// form on them that reaches the server, nothing is counted, nobody signs in as
// anybody else, and the page says so at the top.

func (s *server) previewHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-store")
	w.Header().Set("X-Robots-Tag", "noindex")
}

// topicOf finds the topic of a task or an article among those the person may use.
func (s *server) topicOf(r *http.Request, id int64) (editor.Topic, bool) {
	if id == 0 {
		return editor.Topic{}, false
	}
	list, err := s.Editor.TopicOptions(r.Context(), actorOf(r))
	if err != nil {
		return editor.Topic{}, false
	}
	for _, t := range list {
		if t.ID == id {
			return t, true
		}
	}
	return editor.Topic{}, false
}

// previewPage is the page of a task as a student with no history gets it, but
// with every hint open, since the author wants to read them all.
func previewPage(t editor.Task, topic editor.Topic) learn.Page {
	pg := learn.Page{Task: learn.Task{ID: t.ID, Slug: t.Slug, Difficulty: max(t.Difficulty, 1), Title: t.Title, Body: t.Body, Steps: t.Steps,
		Connection: t.Connection, TopicID: topic.ID, TopicSlug: topic.Slug, Track: topic.Track, TopicTitle: topic.Title}}
	if pg.Task.Track == "" {
		pg.Task.Track = "attack"
	}
	for _, q := range t.Questions {
		if q.Remove {
			continue
		}
		pg.Questions = append(pg.Questions, learn.QuestionView{Question: learn.Question{ID: q.ID, Prompt: q.Prompt, Points: q.Points, FormatHint: q.Format}})
		pg.Total += q.Points
	}
	for i, h := range t.Hints {
		if h.Remove {
			continue
		}
		pg.Opened = append(pg.Opened, learn.HintView{Number: i + 1, Text: h.Text})
	}
	pg.HintCount = len(pg.Opened)
	for _, f := range t.Files {
		pg.Files = append(pg.Files, learn.File{ID: f.ID, Name: f.Name, Size: f.Size})
	}
	return pg
}

func (s *server) adminTaskPreview(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Editor == nil || !ok {
		s.notFound(w, r)
		return
	}
	t, err := s.Editor.Task(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading a task to preview", err)
		return
	}
	topic, _ := s.topicOf(r, t.TopicID)
	n := strconv.FormatInt(id, 10)
	p := s.page(r)
	p.Path = "/admin/tasks/" + n + "/preview"
	v := taskView(p, previewPage(t, topic), nil)
	if v.Title == "" {
		v.Title = "#" + n
	}
	v.Preview = &views.PreviewInfo{EditURL: "/admin/tasks/" + n, Status: t.Status}
	v.FileBase = "/admin/tasks/" + n + "/files/"
	s.previewHeaders(w)
	s.render(w, r, http.StatusOK, views.Task(p, v))
}

// adminTaskFile gives a file of a task to the person who edits it: a draft is
// not on the public address yet, and the preview still has to link the file.
func (s *server) adminTaskFile(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	fileID, ok2 := paramID(r, "fileID")
	if s.Editor == nil || s.Files == nil || !ok || !ok2 {
		s.notFound(w, r)
		return
	}
	t, err := s.Editor.Task(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading a task for a file", err)
		return
	}
	for _, f := range t.Files {
		if f.ID == fileID {
			s.sendTaskFile(w, r, f.ID, f.Key, f.Name)
			return
		}
	}
	s.notFound(w, r)
}

func (s *server) adminArticlePreview(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Editor == nil || !ok {
		s.notFound(w, r)
		return
	}
	art, err := s.Editor.Article(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading an article to preview", err)
		return
	}
	n := strconv.FormatInt(id, 10)
	p := s.page(r)
	p.Path = "/admin/articles/" + n + "/preview"
	fallback := false
	pick := func(t learn.Text) string {
		text, fb := t.Pick(p.Lang)
		fallback = fallback || fb
		return text
	}
	v := views.ArticleView{Slug: art.Slug, Title: pick(art.Title), Track: "attack"}
	if v.Title == "" {
		v.Title = "#" + n
	}
	if topic, ok := s.topicOf(r, art.TopicID); ok {
		v.Topic, v.Track = pick(topic.Title), topic.Track
	}
	body := pick(art.Body)
	v.Minutes = learn.ReadingMinutes(body)
	var toc []heading
	v.Body, toc = renderWithImages(body, true, "/admin/articles/"+n+"/images/")
	for _, h := range toc {
		v.Contents = append(v.Contents, views.ContentsItem{ID: h.ID, Text: h.Text, Level: h.Level})
	}
	for _, t := range art.Tasks {
		title := taskName(p, t)
		v.Tasks = append(v.Tasks, views.CatalogItem{URL: "/admin/tasks/" + strconv.FormatInt(t.ID, 10), Title: title, Difficulty: 1})
	}
	v.Fallback = fallback
	quizText, quizFallback := art.Quiz.Pick(p.Lang)
	if questions, err := learn.ParseQuiz(quizText); err == nil {
		v.Quiz = quizView(learn.ArticlePage{Quiz: questions, QuizFallback: quizFallback})
	}
	v.Preview = &views.PreviewInfo{EditURL: "/admin/articles/" + n, Status: art.Status}
	s.previewHeaders(w)
	s.render(w, r, http.StatusOK, views.Article(p, v))
}
