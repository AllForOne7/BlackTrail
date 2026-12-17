package web

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/study"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Studying is what the pages of the administrator need to know about who did
// what. study.Service is the real one.
type Studying interface {
	TaskSolves(ctx context.Context, a study.Actor, taskID int64) ([]study.Solve, error)
	Person(ctx context.Context, a study.Actor, userID int64) (study.Person, error)
	Overview(ctx context.Context, a study.Actor, groupID int64) (study.Overview, error)
}

func studyActor(r *http.Request) study.Actor {
	id := identity(r)
	return study.Actor{ID: id.ID, Role: id.Role}
}

// articles lists the published articles. A guest reads it too.
func (s *server) articles(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil {
		s.notFound(w, r)
		return
	}
	p := s.page(r)
	var userID int64
	if id := identity(r); id != nil {
		userID = id.ID
	}
	list, err := s.Learn.Articles(r.Context(), userID)
	if err != nil {
		s.Log.Error("listing articles", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	v := views.ArticlesView{Guest: userID == 0}
	for _, a := range list {
		title, fallback := a.Title.Pick(p.Lang)
		// The list comes in the order of the topics, so a new topic opens a group.
		if n := len(v.Groups); n == 0 || v.Groups[n-1].Key != a.TopicSlug {
			topic, _ := a.TopicTitle.Pick(p.Lang)
			v.Groups = append(v.Groups, views.ArticleGroup{Key: a.TopicSlug, Title: topic, Track: a.Track})
		}
		card := views.ArticleCard{Slug: a.Slug, Title: title, Fallback: fallback, Minutes: a.Minutes(p.Lang), HasQuiz: a.HasQuiz}
		if userID != 0 {
			card.Opened, card.Learned, card.Best = a.Opened, a.Learned(), a.Best
		} else {
			card.Best = -1
		}
		g := &v.Groups[len(v.Groups)-1]
		g.Items = append(g.Items, card)
	}
	s.render(w, r, http.StatusOK, views.Articles(p, v))
}

// quizView is the test of an article page as it is before being handed in.
func quizView(pg learn.ArticlePage) views.QuizView {
	v := views.QuizView{Version: pg.QuizVersion, Fallback: pg.QuizFallback, PassPercent: learn.PassPercent,
		Attempts: pg.Record.Attempts, BestCorrect: pg.Record.Correct, BestTotal: pg.Record.Total,
		Learned: pg.Record.Attempts > 0 && learn.Passed(pg.Record.Correct, pg.Record.Total)}
	for i, q := range pg.Quiz {
		item := views.QuizItem{Number: i + 1, Prompt: q.Prompt, Note: q.Note}
		for _, o := range q.Options {
			item.Options = append(item.Options, views.QuizOption{Text: o})
		}
		v.Items = append(v.Items, item)
	}
	return v
}

// markQuiz puts the answers of a handed-in test and their marks on the view.
func markQuiz(v *views.QuizView, out learn.QuizOutcome) {
	for i := range v.Items {
		if i >= len(out.Chosen) {
			break
		}
		if c := out.Chosen[i]; c >= 0 && c < len(v.Items[i].Options) {
			v.Items[i].Options[c].Checked = true
		}
		// The marks and the explanations come only with a passed test.
		if out.Kind == learn.QuizMarked && out.Passed && i < len(out.Right) {
			v.Items[i].State = "wrong"
			if out.Right[i] {
				v.Items[i].State = "right"
			}
		}
	}
	switch out.Kind {
	case learn.QuizMarked:
		v.Marked, v.Correct, v.Total, v.Passed = true, out.Correct, out.Total, out.Passed
	case learn.QuizStale:
		v.Problem = "quiz.stale"
	case learn.QuizIncomplete:
		v.Problem = "quiz.incomplete"
	case learn.QuizLimited:
		v.Problem = "quiz.limited"
	}
}

func (s *server) submitQuiz(w http.ResponseWriter, r *http.Request) {
	if s.Learn == nil || r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	slug := chi.URLParam(r, "slug")
	p := s.page(r)
	p.Path = "/articles/" + slug // where the language and theme switches come back to
	id := identity(r)
	answers := make([]int, learn.MaxQuizQuestions)
	for i := range answers {
		n, err := strconv.Atoi(r.PostFormValue("q" + strconv.Itoa(i)))
		if err != nil {
			n = -1
		}
		answers[i] = n
	}
	out, err := s.Learn.SubmitQuiz(r.Context(), id.ID, slug, p.Lang, r.PostFormValue("version"), answers)
	var pg learn.ArticlePage
	if err == nil {
		pg, err = s.Learn.Article(r.Context(), slug, id.ID, p.Lang)
	}
	if errors.Is(err, learn.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.Log.Error("marking a test", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(p, "error.server.title", "error.server.text", requestID(r)))
		return
	}
	v := articleView(p, pg)
	markQuiz(&v.Quiz, out)
	status := http.StatusOK
	switch out.Kind {
	case learn.QuizStale:
		status = http.StatusConflict
	case learn.QuizIncomplete:
		status = http.StatusUnprocessableEntity
	case learn.QuizLimited:
		status = http.StatusTooManyRequests
		w.Header().Set("Retry-After", strconv.Itoa(max(1, int((out.RetryAfter+time.Second-1)/time.Second))))
	}
	// A test that was marked is shown after a redirect: a refresh must not hand it in again.
	if out.Kind == learn.QuizMarked && s.putFlash(w, flash{Path: "/articles/" + slug, Quiz: &flashQuiz{
		Chosen: out.Chosen, Right: out.Right, Correct: out.Correct, Total: out.Total, Passed: out.Passed}}) {
		http.Redirect(w, r, "/articles/"+slug+"#quiz", http.StatusSeeOther)
		return
	}
	s.render(w, r, status, views.Article(p, v))
}

// solveRows turns records into table lines; titles and links are of the task
// or of the person, depending on the page.
func solveRows(p views.Page, list []study.Solve, byTask bool) []views.SolveRow {
	out := make([]views.SolveRow, 0, len(list))
	for _, v := range list {
		row := views.SolveRow{
			Done: strconv.Itoa(v.Solved) + "/" + strconv.Itoa(v.Questions), Complete: v.Done(),
			Points: v.Points, At: stamp(v.At),
		}
		if byTask {
			row.Name, row.URL = v.Handle, "/admin/users/"+strconv.FormatInt(v.UserID, 10)
			if v.Role != "student" {
				row.Role = v.Role
			}
		} else {
			title, _ := v.TaskTitle.Pick(p.Lang)
			if title == "" {
				title = v.TaskSlug
			}
			row.Name, row.URL = title, "/admin/tasks/"+strconv.FormatInt(v.TaskID, 10)
		}
		out = append(out, row)
	}
	return out
}

func articleName(p views.Page, a study.Article) string {
	if title, _ := a.Title.Pick(p.Lang); title != "" {
		return title
	}
	return a.Slug
}

func scoreText(s study.Score) string {
	return strconv.Itoa(s.Correct) + "/" + strconv.Itoa(s.Total)
}

// readingState is the short word of one cell: nothing, opened, or the best
// result, with the class that colours it.
func readingState(p views.Page, r study.Reading) (text, class string) {
	switch {
	case r.Learned():
		return "✓ " + scoreText(r.Best), "chip chip-ok"
	case r.Attempts > 0:
		return "✕ " + scoreText(r.Best), "chip chip-warn"
	case !r.FirstAt.IsZero():
		return p.T("study.opened"), "chip"
	}
	return "—", "muted"
}

func readingRows(p views.Page, lines []study.Line) []views.ReadingRow {
	out := make([]views.ReadingRow, 0, len(lines))
	for _, l := range lines {
		r := l.Reading
		row := views.ReadingRow{Title: articleName(p, l.Article), Opened: "—", Last: "—", First: "—", Best: "—"}
		if l.Article.Published {
			row.URL = "/articles/" + l.Article.Slug
		}
		row.State, row.Class = readingState(p, r)
		if !r.FirstAt.IsZero() {
			row.Opened, row.Last = stamp(r.FirstAt), stamp(r.LastAt)
		}
		if r.Attempts > 0 {
			row.Attempts, row.First, row.Best = r.Attempts, scoreText(r.First), scoreText(r.Best)
			numbers := make([]string, len(r.LastWrong))
			for i, n := range r.LastWrong {
				numbers[i] = strconv.Itoa(n)
			}
			row.Wrong = strings.Join(numbers, ", ")
		}
		out = append(out, row)
	}
	return out
}

// studyGroup reads the group the table is narrowed to: 0 is everybody, and so is
// anything that is not the number of a group.
func studyGroup(r *http.Request) int64 {
	n, err := strconv.ParseInt(r.URL.Query().Get("group"), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// adminStudy is the table of the class: who has read what.
func (s *server) adminStudy(w http.ResponseWriter, r *http.Request) {
	if s.Study == nil {
		s.notFound(w, r)
		return
	}
	group := studyGroup(r)
	o, err := s.Study.Overview(r.Context(), studyActor(r), group)
	if errors.Is(err, study.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.adminFail(w, r, "reading the progress of the class", err)
		return
	}
	path := "/admin/study"
	if group != 0 {
		path += "?group=" + strconv.FormatInt(group, 10)
	}
	p := s.adminPage(r, path)
	v := views.AdminStudy{PassPercent: learn.PassPercent, GroupID: group, CSVURL: "/admin/study.csv"}
	if group != 0 {
		v.CSVURL += "?group=" + strconv.FormatInt(group, 10)
	}
	if s.Groups != nil {
		list, err := s.Groups.List(r.Context(), groupActor(r))
		if err != nil {
			s.groupFail(w, r, "listing groups", err)
			return
		}
		for _, g := range list {
			v.Groups = append(v.Groups, views.GroupChoice{ID: g.ID, Name: g.Name})
		}
	}
	for _, a := range o.Articles {
		v.Articles = append(v.Articles, views.StudyColumn{Title: articleName(p, a), URL: "/articles/" + a.Slug})
	}
	for _, st := range o.Students {
		row := views.StudyRow{Handle: st.Handle, URL: "/admin/users/" + strconv.FormatInt(st.ID, 10),
			Group: st.Group, Tasks: strconv.Itoa(st.TasksDone) + "/" + strconv.Itoa(o.Tasks), Points: st.Points, Last: "—",
			Learned: o.Learned(st.ID), Total: len(o.Articles)}
		if !st.LastSeen.IsZero() {
			row.Last = stamp(st.LastSeen)
		}
		for _, a := range o.Articles {
			reading := o.Reading(st.ID, a.ID)
			cell := views.StudyCell{Label: articleName(p, a)}
			cell.Text, cell.Class = readingState(p, reading)
			if reading.Attempts > 0 {
				cell.Note = p.Tf("study.attempts.n", reading.Attempts)
			}
			row.Cells = append(row.Cells, cell)
		}
		v.Rows = append(v.Rows, row)
	}
	s.render(w, r, http.StatusOK, views.AdminStudyPage(p, v))
}

// adminStudyCSV is the same table as a file for a spreadsheet.
func (s *server) adminStudyCSV(w http.ResponseWriter, r *http.Request) {
	if s.Study == nil {
		s.notFound(w, r)
		return
	}
	group := studyGroup(r)
	o, err := s.Study.Overview(r.Context(), studyActor(r), group)
	if errors.Is(err, study.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.adminFail(w, r, "exporting the progress of the class", err)
		return
	}
	file := "progress.csv"
	if group != 0 {
		file = "progress-group-" + strconv.FormatInt(group, 10) + ".csv"
	}
	studyCSV(w, s.page(r), o, file)
}
