package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Editing is what the pages of the editor need from the rules of writing.
type Editing interface {
	Overview(ctx context.Context, a editor.Actor) (editor.Overview, error)
	Topics(ctx context.Context, a editor.Actor) ([]editor.Topic, error)
	TopicOptions(ctx context.Context, a editor.Actor) ([]editor.Topic, error)
	Topic(ctx context.Context, a editor.Actor, id int64) (editor.Topic, error)
	SaveTopic(ctx context.Context, a editor.Actor, t editor.Topic, expected time.Time) (editor.Topic, error)
	MoveTopic(ctx context.Context, a editor.Actor, id int64, delta int) error
	Tasks(ctx context.Context, a editor.Actor, f editor.TaskFilter) (editor.TaskList, error)
	Task(ctx context.Context, a editor.Actor, id int64) (editor.Task, error)
	SaveTask(ctx context.Context, a editor.Actor, t editor.Task, expected time.Time, action string) (editor.Task, error)
	Articles(ctx context.Context, a editor.Actor, f editor.ArticleFilter) (editor.ArticleList, error)
	Article(ctx context.Context, a editor.Actor, id int64) (editor.Article, error)
	TaskOptions(ctx context.Context, a editor.Actor) ([]editor.TaskRef, error)
	SaveArticle(ctx context.Context, a editor.Actor, art editor.Article, expected time.Time, action string) (editor.Article, error)
	AddTaskFile(ctx context.Context, a editor.Actor, taskID int64, name string, size int64, key string) (editor.File, error)
	DeleteTaskFile(ctx context.Context, a editor.Actor, taskID, fileID int64) (string, error)
	AddArticleImage(ctx context.Context, a editor.Actor, articleID int64, name, contentType string, size int64, key string) (editor.Image, error)
	DeleteArticleImage(ctx context.Context, a editor.Actor, articleID, imageID int64) (string, error)
	ArticleImage(ctx context.Context, a editor.Actor, articleID, imageID int64) (editor.Image, error)
}

// The editor takes bigger forms than the rest of the site: a task has two
// languages of text, questions and hints.
const maxEditorFormBytes = 1 << 20

func actorOf(r *http.Request) editor.Actor {
	id := identity(r)
	return editor.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

// adminPage is the page data of the editor. path is where the language and
// theme switches come back to.
func (s *server) adminPage(r *http.Request, path string) views.Page {
	p := s.page(r)
	p.Path = path
	return p
}

func (s *server) adminFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, editor.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error(what, "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}

// flashKey turns ?done=saved into the key of a text, for known words only.
func flashKey(r *http.Request) string {
	switch v := r.URL.Query().Get("done"); v {
	case "saved", "published", "unpublished", "archived", "restored", "deleted", "moved", "uploaded", "removed":
		return "ed.flash." + v
	}
	return ""
}

func pickText(p views.Page, t learn.Text) (string, bool) { return t.Pick(p.Lang) }

func stamp(t time.Time) string { return t.In(localtime.Zone).Format("02.01.2006 15:04") }

func version(t time.Time) string { return strconv.FormatInt(t.UnixMicro(), 10) }

func parseVersion(s string) time.Time {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return time.Time{}
	}
	return time.UnixMicro(n)
}

func taskRows(p views.Page, rows []editor.TaskRow) []views.AdminTask {
	out := make([]views.AdminTask, len(rows))
	for i, t := range rows {
		title, fb := pickText(p, t.Title)
		topic, _ := pickText(p, t.TopicTitle)
		if title == "" {
			title = "#" + strconv.FormatInt(t.ID, 10)
		}
		out[i] = views.AdminTask{ID: t.ID, Title: title, Topic: topic, Track: t.Track, Status: t.Status,
			Difficulty: t.Difficulty, Points: t.Points, Author: t.AuthorHandle, Updated: stamp(t.UpdatedAt),
			Solvers: t.Solvers, Fallback: fb}
	}
	return out
}

// adminOverview is the first page of the editor.
func (s *server) adminOverview(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	ov, err := s.Editor.Overview(r.Context(), a)
	if err != nil {
		s.adminFail(w, r, "loading the overview", err)
		return
	}
	p := s.adminPage(r, "/admin")
	v := views.AdminOverview{TopicsDraft: ov.TopicsDraft, TopicsPublished: ov.TopicsPublished, TasksDraft: ov.TasksDraft,
		TasksPublished: ov.TasksPublished, TasksFiled: ov.TasksArchived, ArticlesDraft: ov.ArticlesDraft, ArticlesPublished: ov.ArticlesPublished, Recent: taskRows(p, ov.Recent), Admin: a.Admin()}
	for _, n := range ov.Attention {
		v.Notes = append(v.Notes, views.AdminNote{Text: p.Tf(n.Key, n.N), N: n.N})
	}
	s.render(w, r, http.StatusOK, views.AdminOverviewPage(p, v))
}

// ---------- topics ----------

func (s *server) adminTopics(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	list, err := s.Editor.Topics(r.Context(), a)
	if err != nil {
		s.adminFail(w, r, "listing topics", err)
		return
	}
	p := s.adminPage(r, "/admin/topics")
	v := views.AdminTopics{Admin: a.Admin(), Flash: flashKey(r)}
	for _, track := range []string{"attack", "defence"} {
		tr := views.AdminTrack{Track: track}
		for _, t := range list {
			if t.Track != track {
				continue
			}
			title, fb := pickText(p, t.Title)
			if title == "" {
				title = t.Slug
			}
			tr.Topics = append(tr.Topics, views.AdminTopic{ID: t.ID, Title: title, Slug: t.Slug, Status: t.Status,
				Author: t.AuthorHandle, Tasks: t.Tasks, Articles: t.Articles, Fallback: fb})
		}
		for i := range tr.Topics {
			tr.Topics[i].First, tr.Topics[i].Last = i == 0, i == len(tr.Topics)-1
		}
		v.Tracks = append(v.Tracks, tr)
	}
	s.render(w, r, http.StatusOK, views.AdminTopicsPage(p, v))
}

func topicForm(t editor.Topic) views.TopicForm {
	return views.TopicForm{ID: t.ID, Version: version(t.UpdatedAt), Track: t.Track, Slug: t.Slug, Status: t.Status,
		TitleUK: t.Title.UK, TitleEN: t.Title.EN, DescriptionUK: t.Description.UK, DescrEN: t.Description.EN,
		Locked: t.ID != 0 && t.Status == editor.Published}
}

func (s *server) showTopicForm(w http.ResponseWriter, r *http.Request, status int, f views.TopicForm, path string) {
	p := s.adminPage(r, path)
	if f.ID != 0 {
		f.TitleForHeading, _ = pickText(p, learn.Text{UK: f.TitleUK, EN: f.TitleEN})
	}
	s.render(w, r, status, views.AdminTopicFormPage(p, f))
}

func (s *server) adminTopicNew(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	s.showTopicForm(w, r, http.StatusOK, views.TopicForm{Track: "attack", Status: editor.Draft}, "/admin/topics/new")
}

func (s *server) adminTopicEdit(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	t, err := s.Editor.Topic(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading a topic", err)
		return
	}
	f := topicForm(t)
	f.Flash = flashKey(r)
	s.showTopicForm(w, r, http.StatusOK, f, r.URL.Path)
}

func idParam(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	return id, err == nil && id > 0
}

func (s *server) adminTopicCreate(w http.ResponseWriter, r *http.Request) { s.saveTopic(w, r, 0) }

func (s *server) adminTopicSave(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	s.saveTopic(w, r, id)
}

func (s *server) saveTopic(w http.ResponseWriter, r *http.Request, id int64) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a := actorOf(r)
	form := func(k string) string { return r.PostFormValue(k) }
	t := editor.Topic{ID: id, Track: form("track"), Slug: form("slug"), Status: form("status"),
		Title:       learn.Text{UK: form("title_uk"), EN: form("title_en")},
		Description: learn.Text{UK: form("description_uk"), EN: form("description_en")}}
	expected := parseVersion(form("version"))
	saved, err := s.Editor.SaveTopic(r.Context(), a, t, expected)
	path := "/admin/topics/new"
	if id != 0 {
		path = "/admin/topics/" + strconv.FormatInt(id, 10)
	}
	var ve *editor.ValidationError
	switch {
	case err == nil:
		http.Redirect(w, r, "/admin/topics/"+strconv.FormatInt(saved.ID, 10)+"?done=saved", http.StatusSeeOther)
	case errors.As(err, &ve):
		f := topicForm(t)
		f.Version, f.Errors, f.Banner, f.Kind = form("version"), ve.Fields, "ed.banner.fix", "err"
		if id != 0 { // the address and the track of a published topic are not the form's to change
			if old, err := s.Editor.Topic(r.Context(), a, id); err == nil {
				f.Locked = old.Status == editor.Published
				if f.Locked {
					f.Track, f.Slug = old.Track, old.Slug
				}
			}
		}
		s.showTopicForm(w, r, http.StatusUnprocessableEntity, f, path)
	case errors.Is(err, editor.ErrConflict):
		cur, err := s.Editor.Topic(r.Context(), a, id)
		if err != nil {
			s.adminFail(w, r, "loading a topic", err)
			return
		}
		f := topicForm(cur)
		f.Banner, f.Kind = "ed.banner.conflict", "err"
		s.showTopicForm(w, r, http.StatusConflict, f, path)
	default:
		s.adminFail(w, r, "saving a topic", err)
	}
}

func (s *server) adminTopicMove(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Editor == nil || !ok || r.ParseForm() != nil {
		s.notFound(w, r)
		return
	}
	delta := 0
	switch r.PostFormValue("dir") {
	case "up":
		delta = -1
	case "down":
		delta = 1
	}
	if err := s.Editor.MoveTopic(r.Context(), actorOf(r), id, delta); err != nil {
		s.adminFail(w, r, "moving a topic", err)
		return
	}
	http.Redirect(w, r, "/admin/topics?done=moved", http.StatusSeeOther)
}

// ---------- tasks ----------

func (s *server) adminTasks(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	a := actorOf(r)
	q := r.URL.Query()
	f := editor.TaskFilter{Query: q.Get("q"), Status: q.Get("status"), Track: q.Get("track"), Author: strings.TrimSpace(q.Get("author"))}
	f.Diff, _ = strconv.Atoi(q.Get("diff"))
	f.Page, _ = strconv.Atoi(q.Get("page"))
	list, err := s.Editor.Tasks(r.Context(), a, f)
	if err != nil {
		s.adminFail(w, r, "listing tasks", err)
		return
	}
	path := "/admin/tasks"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = list.Filter
	v := views.AdminTasks{Rows: taskRows(p, list.Rows), Total: list.Total, Page: list.Page, Pages: list.PageCount,
		Query: f.Query, Status: f.Status, Track: f.Track, Author: f.Author, Admin: a.Admin(), Flash: flashKey(r)}
	if f.Diff > 0 {
		v.Diff = strconv.Itoa(f.Diff)
	}
	v.Filtered = f.Query != "" || f.Status != "" || f.Track != "" || f.Diff > 0 || f.Author != ""
	link := func(page int) string {
		u := url.Values{}
		for _, k := range []string{"q", "status", "track", "diff", "author"} {
			if val := q.Get(k); val != "" {
				u.Set(k, val)
			}
		}
		u.Set("page", strconv.Itoa(page))
		return "/admin/tasks?" + u.Encode()
	}
	if list.Page > 1 {
		v.PrevURL = link(list.Page - 1)
	}
	if list.Page < list.PageCount {
		v.NextURL = link(list.Page + 1)
	}
	s.render(w, r, http.StatusOK, views.AdminTasksPage(p, v))
}

// topicHidden tells that the topic is one of the list and is not published:
// what is in it is not shown to anybody, whatever its own status says.
func topicHidden(topics []editor.Topic, id int64) bool {
	for _, t := range topics {
		if t.ID == id {
			return t.Status != editor.Published
		}
	}
	return false
}

// taskForm prepares the form of a task. The stored answers are never in it:
// a question says only whether it has one.
func (s *server) taskForm(ctx context.Context, p views.Page, a editor.Actor, t editor.Task) (views.TaskForm, error) {
	topics, err := s.Editor.TopicOptions(ctx, a)
	if err != nil {
		return views.TaskForm{}, err
	}
	f := views.TaskForm{ID: t.ID, Version: version(t.UpdatedAt), Status: t.Status, Slug: t.Slug, TopicID: t.TopicID,
		Difficulty: t.Difficulty, TitleUK: t.Title.UK, TitleEN: t.Title.EN, SummaryUK: t.Summary.UK, SummaryEN: t.Summary.EN,
		BodyUK: t.Body.UK, BodyEN: t.Body.EN, StepsUK: t.Steps.UK, StepsEN: t.Steps.EN, Connection: t.Connection,
		Solvers: t.Solvers, Author: t.AuthorHandle, Admin: a.Admin(), SlugLocked: t.ID != 0 && t.Status != editor.Draft}
	if f.Difficulty == 0 {
		f.Difficulty = 1
	}
	if f.Status == "" {
		f.Status = editor.Draft
	}
	if !t.CreatedAt.IsZero() {
		f.Created, f.Updated = stamp(t.CreatedAt), stamp(t.UpdatedAt)
	}
	f.TitleForHeading, _ = pickText(p, t.Title)
	f.Files = fileRows(p, t.Files)
	f.FilesEditable = t.ID != 0 && t.Status != editor.Archived && s.Files != nil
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
	for i, q := range t.Questions {
		f.Questions = append(f.Questions, views.QuestionRow{N: i, ID: q.ID, PromptUK: q.Prompt.UK, PromptEN: q.Prompt.EN,
			Points: strconv.Itoa(q.Points), Format: q.Format, HasAnswer: q.HasAnswer, Answer: q.Answer, Solves: q.Solves, Remove: q.Remove})
		if !q.Remove {
			f.TotalPoints += q.Points
		}
	}
	f.Questions = append(f.Questions, views.QuestionRow{N: len(t.Questions)}) // the empty row that adds a question
	for i, h := range t.Hints {
		f.Hints = append(f.Hints, views.HintRow{N: i, ID: h.ID, TextUK: h.Text.UK, TextEN: h.Text.EN, Remove: h.Remove})
	}
	f.Hints = append(f.Hints, views.HintRow{N: len(t.Hints)})
	for _, c := range editor.Checklist(t) {
		f.Checks = append(f.Checks, views.CheckLine{Text: p.T(c.Key), OK: c.OK, Warn: c.Warn})
	}
	if t.TopicID != 0 {
		hidden := topicHidden(topics, t.TopicID)
		f.Checks = append(f.Checks, views.CheckLine{Text: p.T("ed.check.topicpub"), OK: !hidden, Warn: true})
		f.TopicDraft = hidden && f.Status == editor.Published
	}
	return f, nil
}

func (s *server) showTaskForm(w http.ResponseWriter, r *http.Request, status int, t editor.Task, mod func(*views.TaskForm), path string) {
	p := s.adminPage(r, path)
	f, err := s.taskForm(r.Context(), p, actorOf(r), t)
	if err != nil {
		s.adminFail(w, r, "preparing the task form", err)
		return
	}
	if a := studyActor(r); s.Study != nil && t.ID != 0 && a.Role == "admin" {
		solves, err := s.Study.TaskSolves(r.Context(), a, t.ID)
		if err != nil {
			s.adminFail(w, r, "listing who solved a task", err)
			return
		}
		f.ShowSolves, f.Solves = true, solveRows(p, solves, true)
	}
	if mod != nil {
		mod(&f)
	}
	s.render(w, r, status, views.AdminTaskFormPage(p, f))
}

func (s *server) adminTaskNew(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	s.showTaskForm(w, r, http.StatusOK, editor.Task{Difficulty: 1, Status: editor.Draft}, nil, "/admin/tasks/new")
}

func (s *server) adminTaskEdit(w http.ResponseWriter, r *http.Request) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	t, err := s.Editor.Task(r.Context(), actorOf(r), id)
	if err != nil {
		s.adminFail(w, r, "loading a task", err)
		return
	}
	flash := flashKey(r)
	s.showTaskForm(w, r, http.StatusOK, t, func(f *views.TaskForm) { f.Flash = flash }, r.URL.Path)
}

func (s *server) adminTaskCreate(w http.ResponseWriter, r *http.Request) { s.saveTask(w, r, 0) }

func (s *server) adminTaskSave(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if !ok {
		s.notFound(w, r)
		return
	}
	s.saveTask(w, r, id)
}

// indexed collects the numbers n of the fields "<prefix>.<n>.<name>" of a form.
func indexed(form url.Values, prefix string) ([]int, bool) {
	seen := map[int]bool{}
	for k := range form {
		rest, ok := strings.CutPrefix(k, prefix+".")
		if !ok {
			continue
		}
		num, _, ok := strings.Cut(rest, ".")
		n, err := strconv.Atoi(num)
		if !ok || err != nil || n < 0 || n > 200 {
			return nil, false
		}
		seen[n] = true
	}
	out := make([]int, 0, len(seen))
	for n := range seen {
		out = append(out, n)
	}
	sort.Ints(out)
	return out, len(out) <= 2*(editor.MaxQuestions+editor.MaxHints)
}

// parseTask reads the form of a task. The empty rows that the form offers for
// a new question or hint are dropped here.
func parseTask(r *http.Request, id int64) (t editor.Task, ok bool) {
	f := r.PostForm
	get := func(k string) string { return f.Get(k) }
	pair := func(name string) learn.Text { return learn.Text{UK: get(name + "_uk"), EN: get(name + "_en")} }
	t = editor.Task{ID: id, Slug: get("slug"), Title: pair("title"), Summary: pair("summary"), Body: pair("body"),
		Steps: pair("steps"), Connection: get("connection")}
	t.TopicID, _ = strconv.ParseInt(get("topic"), 10, 64)
	t.Difficulty, _ = strconv.Atoi(get("difficulty"))
	qs, ok1 := indexed(f, "q")
	hs, ok2 := indexed(f, "h")
	if !ok1 || !ok2 {
		return t, false
	}
	for _, n := range qs {
		k := func(name string) string { return get("q." + strconv.Itoa(n) + "." + name) }
		q := editor.Question{Prompt: learn.Text{UK: k("prompt_uk"), EN: k("prompt_en")}, Format: strings.TrimSpace(k("format")),
			NewAnswer: k("answer"), Remove: k("remove") == "1"}
		q.ID, _ = strconv.ParseInt(k("id"), 10, 64)
		q.Points, _ = strconv.Atoi(strings.TrimSpace(k("points")))
		blank := strings.TrimSpace(q.Prompt.UK+q.Prompt.EN+q.Format+q.NewAnswer) == "" && strings.TrimSpace(k("points")) == ""
		if q.ID == 0 && blank {
			continue
		}
		t.Questions = append(t.Questions, q)
	}
	for _, n := range hs {
		k := func(name string) string { return get("h." + strconv.Itoa(n) + "." + name) }
		h := editor.Hint{Text: learn.Text{UK: k("text_uk"), EN: k("text_en")}, Remove: k("remove") == "1"}
		h.ID, _ = strconv.ParseInt(k("id"), 10, 64)
		if h.ID == 0 && strings.TrimSpace(h.Text.UK+h.Text.EN) == "" {
			continue
		}
		t.Hints = append(t.Hints, h)
	}
	return t, true
}

var doneAfter = map[string]string{
	editor.ActSave: "saved", editor.ActPublish: "published", editor.ActUnpublish: "unpublished",
	editor.ActArchive: "archived", editor.ActRestore: "restored", editor.ActDelete: "deleted",
}

func (s *server) saveTask(w http.ResponseWriter, r *http.Request, id int64) {
	if s.Editor == nil {
		s.notFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	t, ok := parseTask(r, id)
	action := r.PostFormValue("action")
	if _, known := doneAfter[action]; !ok || !known && action != actionPreview {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	a := actorOf(r)
	rawVersion := r.PostFormValue("version")
	if action == actionPreview {
		// Nothing is written: the text is rendered the way a student gets it and the form comes back as it was typed.
		t, found := s.withStoredTask(r.Context(), a, t, id, rawVersion)
		if !found {
			s.notFound(w, r)
			return
		}
		path := "/admin/tasks/new"
		if id != 0 {
			path = "/admin/tasks/" + strconv.FormatInt(id, 10)
		}
		s.showTaskForm(w, r, http.StatusOK, t, func(f *views.TaskForm) { s.previewTask(f, t) }, path)
		return
	}
	saved, err := s.Editor.SaveTask(r.Context(), a, t, parseVersion(rawVersion), action)
	path := "/admin/tasks/new"
	if id != 0 {
		path = "/admin/tasks/" + strconv.FormatInt(id, 10)
	}
	var ve *editor.ValidationError
	switch {
	case err == nil && action == editor.ActDelete:
		http.Redirect(w, r, "/admin/tasks?done=deleted", http.StatusSeeOther)
	case err == nil:
		http.Redirect(w, r, "/admin/tasks/"+strconv.FormatInt(saved.ID, 10)+"?done="+doneAfter[action], http.StatusSeeOther)
	case errors.As(err, &ve):
		t, _ = s.withStoredTask(r.Context(), a, t, id, rawVersion)
		s.showTaskForm(w, r, http.StatusUnprocessableEntity, t, func(f *views.TaskForm) {
			f.Errors, f.Banner, f.Kind = ve.Fields, "ed.banner.fix", "err"
		}, path)
	case errors.Is(err, editor.ErrConflict), errors.Is(err, editor.ErrBusy):
		cur, err2 := s.Editor.Task(r.Context(), a, id)
		if err2 != nil {
			s.adminFail(w, r, "loading a task", err2)
			return
		}
		banner, status := "ed.banner.conflict", http.StatusConflict
		if errors.Is(err, editor.ErrBusy) {
			banner = "ed.banner.busy"
		}
		s.showTaskForm(w, r, status, cur, func(f *views.TaskForm) { f.Banner, f.Kind = banner, "err" }, path)
	default:
		s.adminFail(w, r, "saving a task", err)
	}
}

// withStoredTask completes the posted task with what the person did not type:
// the state, the author, the files and the stored answers' marks. What the
// person typed is shown again, except the new answers: they are not sent back.
// found is false when the task is not the person's or does not exist.
func (s *server) withStoredTask(ctx context.Context, a editor.Actor, t editor.Task, id int64, rawVersion string) (editor.Task, bool) {
	has, answers := map[int64]bool{}, map[int64]string{}
	t.Status, t.AuthorID = editor.Draft, a.ID
	if id != 0 {
		old, err := s.Editor.Task(ctx, a, id)
		if err != nil {
			return t, false
		}
		for _, q := range old.Questions {
			has[q.ID], answers[q.ID] = q.HasAnswer, q.Answer
		}
		t.Status, t.AuthorID, t.Solvers, t.CreatedAt, t.UpdatedAt, t.AuthorHandle, t.Files = old.Status, old.AuthorID, old.Solvers, old.CreatedAt, parseVersion(rawVersion), old.AuthorHandle, old.Files
		if old.Status != editor.Draft {
			t.Slug = old.Slug
		}
	}
	for i := range t.Questions {
		t.Questions[i].NewAnswer = ""
		t.Questions[i].HasAnswer = t.Questions[i].ID != 0 && has[t.Questions[i].ID]
		t.Questions[i].Answer = answers[t.Questions[i].ID]
	}
	return t, true
}

// previewTask renders the condition and the steps of a task in both languages.
func (s *server) previewTask(f *views.TaskForm, t editor.Task) {
	f.Preview = true
	f.PreviewBodyUK, f.PreviewBodyEN = renderMarkdown(t.Body.UK), renderMarkdown(t.Body.EN)
	f.PreviewStepsUK, f.PreviewStepsEN = renderMarkdown(t.Steps.UK), renderMarkdown(t.Steps.EN)
}
