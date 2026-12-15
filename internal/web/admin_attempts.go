package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/attempts"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Statistics is what the page of wrong answers needs from its rules.
type Statistics interface {
	Report(ctx context.Context, a attempts.Actor, f attempts.Filter) (attempts.Report, error)
}

// shorten cuts a text to n characters on a character boundary.
func shorten(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func textOf(p views.Page, t learn.Text) string {
	s, _ := pickText(p, t)
	return s
}

func (s *server) adminAttempts(w http.ResponseWriter, r *http.Request) {
	if s.Stats == nil {
		s.notFound(w, r)
		return
	}
	id := identity(r)
	q := r.URL.Query()
	f := attempts.Filter{User: q.Get("user"), Sort: q.Get("sort")}
	f.TaskID, _ = strconv.ParseInt(q.Get("task"), 10, 64)
	f.Page, _ = strconv.Atoi(q.Get("page"))
	if d, ok := parseDay(q.Get("from")); ok {
		f.From = d
	}
	if d, ok := parseDay(q.Get("to")); ok {
		f.To = d.AddDate(0, 0, 1)
	}
	rep, err := s.Stats.Report(r.Context(), attempts.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}, f)
	if err != nil {
		if errors.Is(err, attempts.ErrNotFound) {
			s.notFound(w, r)
			return
		}
		s.Log.Error("reading wrong answers", "error", err, "request", requestID(r))
		s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
		return
	}
	path := "/admin/attempts"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = rep.Filter
	v := views.AdminAttempts{
		Admin: rep.Admin, From: f.From.Format(dateLayout), To: f.To.AddDate(0, 0, -1).Format(dateLayout),
		User: f.User, UserMissing: f.User != "" && !rep.UserFound, Sort: f.Sort, Page: rep.Page, Pages: rep.PageCount, Total: rep.Total,
		Attempts: rep.Summary.Attempts, People: rep.Summary.Users, Tasks: rep.Summary.Tasks,
		Retention: int(attempts.Retention.Hours() / 24),
	}
	if f.TaskID > 0 {
		v.Task = strconv.FormatInt(f.TaskID, 10)
	}
	for _, t := range rep.Tasks {
		title := textOf(p, t.Title)
		if title == "" {
			title = t.Slug
		}
		v.TaskChoices = append(v.TaskChoices, views.AttemptsChoice{Value: strconv.FormatInt(t.ID, 10), Label: shorten(title, 60)})
	}
	for _, row := range rep.Rows {
		title := textOf(p, row.TaskTitle)
		if title == "" {
			title = row.TaskSlug
		}
		per := "—"
		if row.Users > 0 {
			per = strconv.FormatFloat(float64(row.Attempts)/float64(row.Users), 'f', 1, 64)
		}
		v.Rows = append(v.Rows, views.AttemptsRow{
			Number: row.Number, Prompt: shorten(textOf(p, row.Prompt), 80), Task: shorten(title, 60),
			TaskURL:  "/admin/tasks/" + strconv.FormatInt(row.TaskID, 10),
			Attempts: row.Attempts, Users: row.Users, Per: per, Solves: row.Solves, Last: stamp(row.Last.UTC()),
		})
	}
	most := 0
	for _, d := range rep.Days {
		most = max(most, d.Attempts)
	}
	v.MostPerDay = most
	for i, d := range rep.Days {
		h := 0
		if most > 0 {
			h = (d.Attempts*100 + most - 1) / most
		}
		v.Bars = append(v.Bars, views.AttemptsBar{X: i * 10, Height: h, Day: d.Date.Format(dateLayout), Attempts: d.Attempts, People: d.Users})
	}
	v.BarsWidth = len(rep.Days) * 10
	for _, u := range rep.TopUsers {
		v.TopUsers = append(v.TopUsers, views.AttemptsPerson{URL: "/admin/users/" + strconv.FormatInt(u.ID, 10), Handle: u.Handle, Attempts: u.Attempts, Questions: u.Questions})
	}
	v.Filtered = f.TaskID > 0 || f.User != "" || q.Get("from") != "" || q.Get("to") != ""
	link := func(over map[string]string) string {
		u := url.Values{}
		for _, k := range []string{"from", "to", "task", "user", "sort"} {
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
			return "/admin/attempts"
		}
		return "/admin/attempts?" + u.Encode()
	}
	v.SortLinks = map[string]string{}
	for _, k := range []string{attempts.SortAttempts, attempts.SortUsers, attempts.SortSolves, attempts.SortLast} {
		v.SortLinks[k] = link(map[string]string{"sort": k, "page": ""})
	}
	if rep.Page > 1 {
		v.PrevURL = link(map[string]string{"page": strconv.Itoa(rep.Page - 1)})
	}
	if rep.Page < rep.PageCount {
		v.NextURL = link(map[string]string{"page": strconv.Itoa(rep.Page + 1)})
	}
	s.render(w, r, http.StatusOK, views.AdminAttemptsPage(p, v))
}
