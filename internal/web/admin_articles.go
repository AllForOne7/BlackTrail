package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// actionPreview renders the text without saving it. It is not an action of the
// rules: nothing is written.
const actionPreview = "preview"

func articleRows(p views.Page, rows []editor.ArticleRow) []views.AdminArticle {
	out := make([]views.AdminArticle, len(rows))
	for i, a := range rows {
		title, fb := pickText(p, a.Title)
		topic, _ := pickText(p, a.TopicTitle)
		if title == "" {
			title = "#" + strconv.FormatInt(a.ID, 10)
		}
		out[i] = views.AdminArticle{ID: a.ID, Title: title, Topic: topic, Track: a.Track, Status: a.Status,
			Author: a.AuthorHandle, Updated: stamp(a.UpdatedAt), Tasks: a.Tasks, Fallback: fb}
	}
	return out
}

func (s *server) adminArticles(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	q := r.URL.Query()
	f := editor.ArticleFilter{Query: q.Get("q"), Status: q.Get("status"), Track: q.Get("track"), Author: strings.TrimSpace(q.Get("author"))}
	f.Page, _ = strconv.Atoi(q.Get("page"))
	list, err := s.Editor.Articles(r.Context(), a, f)
	if err != nil {
		s.adminFail(w, r, "listing articles", err)
		return
	}
	path := "/admin/articles"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = list.Filter
	v := views.AdminArticles{Rows: articleRows(p, list.Rows), Total: list.Total, Page: list.Page, Pages: list.PageCount,
		Query: f.Query, Status: f.Status, Track: f.Track, Author: f.Author, Admin: a.Admin(), Flash: flashKey(r)}
	v.Filtered = f.Query != "" || f.Status != "" || f.Track != "" || f.Author != ""
	link := func(page int) string {
		u := url.Values{}
		for _, k := range []string{"q", "status", "track", "author"} {
			if val := q.Get(k); val != "" {
				u.Set(k, val)
			}
		}
		u.Set("page", strconv.Itoa(page))
		return "/admin/articles?" + u.Encode()
	}
	if list.Page > 1 {
		v.PrevURL = link(list.Page - 1)
	}
	if list.Page < list.PageCount {
		v.NextURL = link(list.Page + 1)
	}
	s.render(w, r, http.StatusOK, views.AdminArticlesPage(p, v))
}

func taskName(p views.Page, t editor.TaskRef) string {
	title, _ := pickText(p, t.Title)
	if title == "" {
		return "#" + strconv.FormatInt(t.ID, 10)
	}
	return title
}

// articleForm prepares the form of an article from art, which is either the
// stored article or what was posted. A preview is made from the posted text.
func (s *server) articleForm(ctx context.Context, p views.Page, a editor.Actor, art editor.Article, preview bool) (views.ArticleForm, error) {
	topics, err := s.Editor.TopicOptions(ctx, a)
	if err != nil {
		return views.ArticleForm{}, err
	}
	options, err := s.Editor.TaskOptions(ctx, a)
	if err != nil {
		return views.ArticleForm{}, err
	}
	status := art.Status
	if status == "" {
		status = editor.Draft
	}
	f := views.ArticleForm{ID: art.ID, Version: version(art.UpdatedAt), Status: status, Slug: art.Slug, TopicID: art.TopicID,
		TitleUK: art.Title.UK, TitleEN: art.Title.EN, BodyUK: art.Body.UK, BodyEN: art.Body.EN, QuizUK: art.Quiz.UK, QuizEN: art.Quiz.EN,
		Author: art.AuthorHandle, Admin: a.Admin(), SlugLocked: art.ID != 0 && status != editor.Draft,
		CanDelete: art.ID != 0 && status == editor.Draft && len(art.Images) == 0, Preview: preview}
	if !art.CreatedAt.IsZero() {
		f.Created, f.Updated = stamp(art.CreatedAt), stamp(art.UpdatedAt)
	}
	f.Images = imageRows(p, art.ID, art)
	f.ImagesEditable = art.ID != 0 && s.Files != nil
	if art.ID != 0 && status == editor.Published {
		f.PublicURL = "/articles/" + art.Slug
	}
	f.TitleForHeading, _ = pickText(p, art.Title)
	for _, tp := range topics {
		title, _ := pickText(p, tp.Title)
		if title == "" {
			title = tp.Slug
		}
		if tp.Status != editor.Published {
			title += " (" + p.T("ed.status.draft") + ")"
		}
		mark := "⚔ "
		if tp.Track == "defence" {
			mark = "⛨ "
		}
		f.Topics = append(f.Topics, views.TopicChoice{ID: tp.ID, Title: mark + title, Track: tp.Track})
	}
	linked := map[int64]bool{}
	for _, t := range art.Tasks {
		linked[t.ID] = true
		f.Links = append(f.Links, views.LinkRow{ID: t.ID, Title: taskName(p, t), Status: t.Status})
	}
	for _, t := range options {
		if !linked[t.ID] {
			f.Choices = append(f.Choices, views.LinkRow{ID: t.ID, Title: taskName(p, t), Status: t.Status})
		}
	}
	for _, c := range editor.ArticleChecklist(art) {
		f.Checks = append(f.Checks, views.CheckLine{Text: p.T(c.Key), OK: c.OK, Warn: c.Warn})
	}
	if art.TopicID != 0 {
		hidden := topicHidden(topics, art.TopicID)
		f.Checks = append(f.Checks, views.CheckLine{Text: p.T("ed.check.topicpub"), OK: !hidden, Warn: true})
		f.TopicDraft = hidden && status == editor.Published
	}
	f.QuizProblem = quizProblem(p, art.Quiz)
	if preview {
		base := ""
		if art.ID != 0 {
			base = "/admin/articles/" + strconv.FormatInt(art.ID, 10) + "/images/"
		}
		f.PreviewUK, f.MinutesUK = renderPreview(art.Body.UK, base)
		f.PreviewEN, f.MinutesEN = renderPreview(art.Body.EN, base)
	}
	return f, nil
}

// quizProblem tells where the test of an article cannot be read.
func quizProblem(p views.Page, t learn.Text) string {
	for _, side := range []struct{ lang, src string }{{"UK", t.UK}, {"EN", t.EN}} {
		var qe *learn.QuizError
		if _, err := learn.ParseQuiz(side.src); errors.As(err, &qe) {
			return p.Tf("ed.quiz.line", side.lang, qe.Line, p.T("ed.quiz.err."+qe.Reason))
		}
	}
	return ""
}

// renderPreview renders a text the way a reader gets it, with the reading time.
func renderPreview(src, imageBase string) (string, int) {
	src = strings.TrimSpace(src)
	if src == "" {
		return "", 0
	}
	html, _ := renderWithImages(src, false, imageBase)
	return html, learn.ReadingMinutes(src)
}

func (s *server) showArticleForm(w http.ResponseWriter, r *http.Request, status int, art editor.Article, preview bool, mod func(*views.ArticleForm), path string) {
	p := s.adminPage(r, path)
	f, err := s.articleForm(r.Context(), p, actorOf(r), art, preview)
	if err != nil {
		s.adminFail(w, r, "preparing the article form", err)
		return
	}
	if mod != nil {
		mod(&f)
	}
	s.render(w, r, status, views.AdminArticleFormPage(p, f))
}

func (s *server) adminArticleNew(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	s.showArticleForm(w, r, http.StatusOK, editor.Article{Status: editor.Draft}, false, nil, "/admin/articles/new")
}

func (s *server) adminArticleEdit(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	art, err := s.Editor.Article(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading an article", err)
		return
	}
	flash := flashKey(r)
	s.showArticleForm(w, r, http.StatusOK, art, false, func(f *views.ArticleForm) { f.Flash = flash }, r.URL.Path)
}

func (s *server) adminArticleCreate(w http.ResponseWriter, r *http.Request) { s.saveArticle(w, r, 0) }

func (s *server) adminArticleSave(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	s.saveArticle(w, r, id)
}

// parseArticle reads the form of an article. The boxes named link are the tasks
// that stay linked, link_add is one more; each task counts once, in order.
func parseArticle(r *http.Request, id int64) (art editor.Article, ok bool) {
	f := r.PostForm
	get := func(k string) string { return f.Get(k) }
	art = editor.Article{ID: id, Slug: get("slug"),
		Title: learn.Text{UK: get("title_uk"), EN: get("title_en")}, Body: learn.Text{UK: get("body_uk"), EN: get("body_en")},
		Quiz: learn.Text{UK: get("quiz_uk"), EN: get("quiz_en")}}
	art.TopicID, _ = strconv.ParseInt(get("topic"), 10, 64)
	ids := f["link"]
	if len(ids) > 100 {
		return art, false
	}
	if add := get("link_add"); add != "" {
		ids = append(append([]string(nil), ids...), add)
	}
	seen := map[int64]bool{}
	for _, v := range ids {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			continue // "0" is the empty choice of the list
		}
		if !seen[n] {
			seen[n] = true
			art.Tasks = append(art.Tasks, editor.TaskRef{ID: n})
		}
	}
	return art, true
}

var articleActions = map[string]string{
	editor.ActSave: "saved", editor.ActPublish: "published", editor.ActUnpublish: "unpublished", editor.ActDelete: "deleted",
	actionPreview: "",
}

func (s *server) saveArticle(w http.ResponseWriter, r *http.Request, id int64) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	art, ok := parseArticle(r, id)
	action := r.PostFormValue("action")
	if _, known := articleActions[action]; !ok || !known {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a := actorOf(r)
	rawVersion := r.PostFormValue("version")
	path := "/admin/articles/new"
	if id != 0 {
		path = "/admin/articles/" + strconv.FormatInt(id, 10)
	}

	if action == actionPreview {
		art, found := s.withStoredState(r.Context(), a, art, rawVersion)
		if !found {
			s.notFound(w, r)
			return
		}
		s.showArticleForm(w, r, http.StatusOK, art, true, nil, path)
		return
	}

	saved, err := s.Editor.SaveArticle(r.Context(), a, art, parseVersion(rawVersion), action)
	var ve *editor.ValidationError
	switch {
	case err == nil && action == editor.ActDelete:
		http.Redirect(w, r, "/admin/articles?done=deleted", http.StatusSeeOther)
	case err == nil:
		http.Redirect(w, r, "/admin/articles/"+strconv.FormatInt(saved.ID, 10)+"?done="+articleActions[action], http.StatusSeeOther)
	case errors.As(err, &ve):
		art, _ = s.withStoredState(r.Context(), a, art, rawVersion)
		s.showArticleForm(w, r, http.StatusUnprocessableEntity, art, false, func(f *views.ArticleForm) {
			f.Errors, f.Banner, f.Kind = ve.Fields, "ed.banner.fix", "err"
		}, path)
	case errors.Is(err, editor.ErrConflict), errors.Is(err, editor.ErrBusy):
		cur, err2 := s.Editor.Article(r.Context(), a, id)
		if err2 != nil {
			s.adminFail(w, r, "loading an article", err2)
			return
		}
		banner, status := "ed.banner.conflict", http.StatusConflict
		if errors.Is(err, editor.ErrBusy) {
			banner = "ed.banner.abusy"
		}
		s.showArticleForm(w, r, status, cur, false, func(f *views.ArticleForm) { f.Banner, f.Kind = banner, "err" }, path)
	default:
		s.adminFail(w, r, "saving an article", err)
	}
}

// withStoredState completes a posted article for showing it again: the status,
// the author and the address of the stored one, and the names of the linked
// tasks. The text stays what was typed.
func (s *server) withStoredState(ctx context.Context, a editor.Actor, art editor.Article, rawVersion string) (editor.Article, bool) {
	known := map[int64]editor.TaskRef{}
	art.Status, art.AuthorID = editor.Draft, a.ID
	found := true
	if art.ID != 0 {
		art.AuthorID = 0
		old, err := s.Editor.Article(ctx, a, art.ID)
		found = err == nil
		if found {
			art.Status, art.AuthorID, art.AuthorHandle, art.CreatedAt, art.Images = old.Status, old.AuthorID, old.AuthorHandle, old.CreatedAt, old.Images
			art.UpdatedAt = parseVersion(rawVersion)
			if old.Status != editor.Draft {
				art.Slug = old.Slug
			}
			for _, t := range old.Tasks {
				known[t.ID] = t
			}
		}
	}
	if opts, err := s.Editor.TaskOptions(ctx, a); err == nil {
		for _, t := range opts {
			known[t.ID] = t
		}
	}
	tasks := art.Tasks[:0:0]
	for _, t := range art.Tasks {
		if k, ok := known[t.ID]; ok { // an id nobody may link is not shown; the rules reject it
			tasks = append(tasks, k)
		}
	}
	art.Tasks = tasks
	return art, found
}
