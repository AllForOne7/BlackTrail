package web

import (
	"context"
	"encoding/csv"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/AllForOne7/BlackTrail/internal/groups"
	"github.com/AllForOne7/BlackTrail/internal/study"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Grouping is what the pages of groups need from the rules. groups.Service is
// the real one.
type Grouping interface {
	Choices(ctx context.Context, a groups.Actor) ([]groups.Group, error)
	List(ctx context.Context, a groups.Actor) ([]groups.Group, error)
	Group(ctx context.Context, a groups.Actor, id int64) (groups.Group, []groups.Member, error)
	Create(ctx context.Context, a groups.Actor, name string) (int64, error)
	Rename(ctx context.Context, a groups.Actor, id int64, name string) error
	Delete(ctx context.Context, a groups.Actor, id int64) error
	AddMembers(ctx context.Context, a groups.Actor, id int64, text string) (int, []string, error)
	Move(ctx context.Context, a groups.Actor, userID, groupID int64) error
	Choose(ctx context.Context, a groups.Actor, groupID int64) error
	Of(ctx context.Context, a groups.Actor) (int64, error)
}

func groupActor(r *http.Request) groups.Actor {
	id := identity(r)
	if id == nil {
		return groups.Actor{}
	}
	return groups.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

func groupURL(id int64) string { return "/admin/groups/" + strconv.FormatInt(id, 10) }

// groupFlash turns ?done=renamed into the key of a text, for known words only.
func groupFlash(r *http.Request) string {
	switch v := r.URL.Query().Get("done"); v {
	case "created", "renamed", "removed", "deleted":
		return "group.flash." + v
	}
	return ""
}

// groupError is the key of the text for a refusal, or "" for a failure.
func groupError(err error) (key string, status int) {
	switch {
	case errors.Is(err, groups.ErrName):
		return "group.err.name", http.StatusUnprocessableEntity
	case errors.Is(err, groups.ErrNameTaken):
		return "group.err.taken", http.StatusConflict
	case errors.Is(err, groups.ErrTooMany):
		return "group.err.many", http.StatusConflict
	}
	return "", 0
}

func (s *server) groupFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, groups.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error(what, "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}

// groupsPage lists the groups; mod adjusts the view for a refusal.
func (s *server) groupsPage(w http.ResponseWriter, r *http.Request, status int, mod func(*views.AdminGroups)) {
	list, err := s.Groups.List(r.Context(), groupActor(r))
	if err != nil {
		s.groupFail(w, r, "listing groups", err)
		return
	}
	v := views.AdminGroups{Flash: groupFlash(r), Full: len(list) >= groups.MaxGroups}
	for _, g := range list {
		v.Items = append(v.Items, views.GroupItem{ID: g.ID, Name: g.Name, Members: g.Members, URL: groupURL(g.ID)})
	}
	if mod != nil {
		mod(&v)
	}
	s.render(w, r, status, views.AdminGroupsPage(s.adminPage(r, "/admin/groups"), v))
}

func (s *server) adminGroups(w http.ResponseWriter, r *http.Request) {
	if s.Groups == nil {
		s.notFound(w, r)
		return
	}
	s.groupsPage(w, r, http.StatusOK, nil)
}

func (s *server) adminGroupCreate(w http.ResponseWriter, r *http.Request) {
	if s.Groups == nil {
		s.notFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	name := r.PostFormValue("name")
	id, err := s.Groups.Create(r.Context(), groupActor(r), name)
	if err == nil {
		http.Redirect(w, r, groupURL(id)+"?done=created", http.StatusSeeOther)
		return
	}
	if key, status := groupError(err); key != "" {
		s.groupsPage(w, r, status, func(v *views.AdminGroups) { v.Name, v.Error = name, key })
		return
	}
	s.groupFail(w, r, "creating a group", err)
}

// groupDetail shows one group with its people; mod adjusts the view.
func (s *server) groupDetail(w http.ResponseWriter, r *http.Request, id int64, status int, mod func(*views.AdminGroup)) {
	g, members, err := s.Groups.Group(r.Context(), groupActor(r), id)
	if err != nil {
		s.groupFail(w, r, "reading a group", err)
		return
	}
	v := views.AdminGroup{ID: g.ID, Name: g.Name, Flash: groupFlash(r), RenameTo: g.Name}
	if s.Study != nil {
		v.ReportURL = "/admin/study?group=" + strconv.FormatInt(g.ID, 10)
	}
	for _, m := range members {
		v.Members = append(v.Members, views.GroupMember{ID: m.ID, Handle: m.Handle, Role: m.Role, URL: "/admin/users/" + strconv.FormatInt(m.ID, 10)})
	}
	if mod != nil {
		mod(&v)
	}
	s.render(w, r, status, views.AdminGroupPage(s.adminPage(r, groupURL(id)), v))
}

func (s *server) adminGroup(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Groups == nil || !ok {
		s.notFound(w, r)
		return
	}
	s.groupDetail(w, r, id, http.StatusOK, nil)
}

// groupAction is the start of every button of a group: the id, the form, and
// the same answer for a missing group.
func (s *server) groupAction(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, ok := idParam(r)
	if s.Groups == nil || !ok {
		s.notFound(w, r)
		return 0, false
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return 0, false
	}
	return id, true
}

func (s *server) adminGroupRename(w http.ResponseWriter, r *http.Request) {
	id, ok := s.groupAction(w, r)
	if !ok {
		return
	}
	name := r.PostFormValue("name")
	err := s.Groups.Rename(r.Context(), groupActor(r), id, name)
	if err == nil {
		http.Redirect(w, r, groupURL(id)+"?done=renamed", http.StatusSeeOther)
		return
	}
	if key, status := groupError(err); key != "" {
		s.groupDetail(w, r, id, status, func(v *views.AdminGroup) { v.RenameTo, v.Error = name, key })
		return
	}
	s.groupFail(w, r, "renaming a group", err)
}

func (s *server) adminGroupDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := s.groupAction(w, r)
	if !ok {
		return
	}
	if err := s.Groups.Delete(r.Context(), groupActor(r), id); err != nil {
		s.groupFail(w, r, "deleting a group", err)
		return
	}
	http.Redirect(w, r, "/admin/groups?done=deleted", http.StatusSeeOther)
}

func (s *server) adminGroupAdd(w http.ResponseWriter, r *http.Request) {
	id, ok := s.groupAction(w, r)
	if !ok {
		return
	}
	text := r.PostFormValue("handles")
	added, missing, err := s.Groups.AddMembers(r.Context(), groupActor(r), id, text)
	if err != nil {
		s.groupFail(w, r, "adding people to a group", err)
		return
	}
	// The answer is shown here and not after a redirect: the nicknames that were not found stay in the box to be fixed.
	s.groupDetail(w, r, id, http.StatusOK, func(v *views.AdminGroup) {
		v.Done, v.Added = true, added
		if len(missing) > 0 {
			v.Missing = strings.Join(missing[:min(len(missing), 30)], ", ")
			v.Handles = strings.Join(missing, "\n")
		}
	})
}

func (s *server) adminGroupRemove(w http.ResponseWriter, r *http.Request) {
	id, ok := s.groupAction(w, r)
	if !ok {
		return
	}
	user, err := strconv.ParseInt(r.PostFormValue("user"), 10, 64)
	if err != nil || user <= 0 {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	// Only somebody who is in this group is taken out of it: a stale page must not
	// move a person who has joined another group since.
	_, members, err := s.Groups.Group(r.Context(), groupActor(r), id)
	if err != nil {
		s.groupFail(w, r, "reading a group", err)
		return
	}
	for _, m := range members {
		if m.ID == user {
			if err := s.Groups.Move(r.Context(), groupActor(r), user, 0); err != nil {
				s.groupFail(w, r, "taking a person out of a group", err)
				return
			}
			break
		}
	}
	http.Redirect(w, r, groupURL(id)+"?done=removed", http.StatusSeeOther)
}

// meGroup lets a student choose their own group.
func (s *server) meGroup(w http.ResponseWriter, r *http.Request) {
	if s.Groups == nil {
		s.notFound(w, r)
		return
	}
	if r.ParseForm() != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	n, _ := strconv.ParseInt(r.PostFormValue("group"), 10, 64)
	if err := s.Groups.Choose(r.Context(), groupActor(r), n); err != nil {
		if errors.Is(err, groups.ErrNotFound) {
			// The group was deleted while the page was open: the page is shown again.
			http.Redirect(w, r, "/me/settings", http.StatusSeeOther)
			return
		}
		s.groupFail(w, r, "choosing a group", err)
		return
	}
	http.Redirect(w, r, "/me/settings?saved=1", http.StatusSeeOther)
}

// groupChoices is the menu of the settings page: the groups, and the one the
// person is in.
func (s *server) groupChoices(r *http.Request) (list []views.GroupChoice, current int64) {
	if s.Groups == nil {
		return nil, 0
	}
	a := groupActor(r)
	all, err := s.Groups.Choices(r.Context(), a)
	if err != nil || len(all) == 0 {
		return nil, 0
	}
	current, _ = s.Groups.Of(r.Context(), a)
	for _, g := range all {
		list = append(list, views.GroupChoice{ID: g.ID, Name: g.Name})
	}
	return list, current
}

// csvCell protects a spreadsheet from a text that it would take for a formula.
func csvCell(s string) string {
	if s != "" && strings.ContainsRune("=+-@\t\r", rune(s[0])) {
		return "'" + s
	}
	return s
}

// studyCSV is the table of the class as a file for a spreadsheet: a byte order
// mark so that Excel reads the letters, and semicolons because that is the list
// separator of the Ukrainian settings of Excel.
func studyCSV(w http.ResponseWriter, p views.Page, o study.Overview, file string) {
	w.Header().Set("Content-Type", "text/csv; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+file+`"`)
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte{0xEF, 0xBB, 0xBF})
	cw := csv.NewWriter(w)
	cw.Comma = ';'
	head := []string{p.T("study.col.student"), p.T("study.col.group"), p.T("study.col.tasks"), p.T("study.col.points"), p.T("study.col.learned"), p.T("study.col.active")}
	for _, a := range o.Articles {
		head = append(head, articleName(p, a))
	}
	row := func(cells []string) {
		for i := range cells {
			cells[i] = csvCell(cells[i])
		}
		_ = cw.Write(cells)
	}
	row(head)
	for _, st := range o.Students {
		last := ""
		if !st.LastSeen.IsZero() {
			last = stamp(st.LastSeen)
		}
		cells := []string{st.Handle, st.Group, strconv.Itoa(st.TasksDone) + "/" + strconv.Itoa(o.Tasks), strconv.Itoa(st.Points),
			strconv.Itoa(o.Learned(st.ID)) + "/" + strconv.Itoa(len(o.Articles)), last}
		for _, a := range o.Articles {
			r, cell := o.Reading(st.ID, a.ID), ""
			switch {
			case r.Learned():
				cell = scoreText(r.Best) + " ✓"
			case r.Attempts > 0:
				cell = scoreText(r.Best) + " ✕"
			case !r.FirstAt.IsZero():
				cell = p.T("study.opened")
			}
			cells = append(cells, cell)
		}
		row(cells)
	}
	cw.Flush()
}
