package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Managing is what the pages of accounts need from the rules of managing them.
type Managing interface {
	List(ctx context.Context, a people.Actor, f people.Filter) (people.List, error)
	Account(ctx context.Context, a people.Actor, id int64) (people.Account, error)
	Create(ctx context.Context, a people.Actor, handle, role string) (int64, string, error)
	SetRole(ctx context.Context, a people.Actor, id int64, role, confirm string) error
	SetActive(ctx context.Context, a people.Actor, id int64, active bool) error
	ResetPassword(ctx context.Context, a people.Actor, id int64) (string, error)
	EndSessions(ctx context.Context, a people.Actor, id int64) (int, error)
	Delete(ctx context.Context, a people.Actor, id int64, confirm string) error
	DeleteSelf(ctx context.Context, a people.Actor, password, confirm string) error
}

func peopleActor(r *http.Request) people.Actor {
	id := identity(r)
	return people.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

// userFlash turns ?done=role into the key of a text, for known words only.
func userFlash(r *http.Request) string {
	switch v := r.URL.Query().Get("done"); v {
	case "role", "blocked", "unblocked", "signedout", "deleted":
		return "ed.flash.user." + v
	}
	return ""
}

func (s *server) peopleFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, people.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error(what, "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}

func userRows(p views.Page, rows []people.Row) []views.UserRow {
	out := make([]views.UserRow, len(rows))
	for i, u := range rows {
		seen := "—"
		if !u.LastSeen.IsZero() {
			seen = stamp(u.LastSeen)
		}
		out[i] = views.UserRow{ID: u.ID, Handle: u.Handle, Role: u.Role, Active: u.Active, MustChange: u.MustChange,
			Created: stamp(u.CreatedAt), LastSeen: seen, Solves: u.Solves}
	}
	return out
}

func (s *server) adminUsers(w http.ResponseWriter, r *http.Request) {
	if s.People == nil {
		s.notFound(w, r)
		return
	}
	q := r.URL.Query()
	f := people.Filter{Query: q.Get("q"), Role: q.Get("role"), State: q.Get("state")}
	f.Page, _ = strconv.Atoi(q.Get("page"))
	list, err := s.People.List(r.Context(), peopleActor(r), f)
	if err != nil {
		s.peopleFail(w, r, "listing accounts", err)
		return
	}
	path := "/admin/users"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = list.Filter
	v := views.AdminUsers{Rows: userRows(p, list.Rows), Total: list.Total, Page: list.Page, Pages: list.PageCount,
		Query: f.Query, Role: f.Role, State: f.State, Flash: userFlash(r),
		Filtered: f.Query != "" || f.Role != "" || f.State != ""}
	link := func(page int) string {
		u := url.Values{}
		if f.Query != "" {
			u.Set("q", f.Query)
		}
		if f.Role != "" {
			u.Set("role", f.Role)
		}
		if f.State != "" {
			u.Set("state", f.State)
		}
		u.Set("page", strconv.Itoa(page))
		return "/admin/users?" + u.Encode()
	}
	if list.Page > 1 {
		v.PrevURL = link(list.Page - 1)
	}
	if list.Page < list.PageCount {
		v.NextURL = link(list.Page + 1)
	}
	s.render(w, r, http.StatusOK, views.AdminUsersPage(p, v))
}

func (s *server) adminUserNew(w http.ResponseWriter, r *http.Request) {
	if s.People == nil {
		s.notFound(w, r)
		return
	}
	s.render(w, r, http.StatusOK, views.AdminUserNewPage(s.adminPage(r, "/admin/users/new"), views.UserForm{Role: people.Student}))
}

// secretPage shows a temporary password. Nothing that carries it is kept: the
// page is not stored by the browser or by a proxy, and not logged.
func (s *server) secretPage(w http.ResponseWriter, r *http.Request, u views.UserSecret) {
	w.Header().Set("Cache-Control", "no-store")
	s.render(w, r, http.StatusOK, views.AdminUserSecretPage(s.adminPage(r, "/admin/users/"+strconv.FormatInt(u.ID, 10)), u))
}

func (s *server) adminUserCreate(w http.ResponseWriter, r *http.Request) {
	if s.People == nil {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	handle := strings.TrimSpace(r.PostFormValue("handle"))
	role := r.PostFormValue("role")
	id, password, err := s.People.Create(r.Context(), peopleActor(r), handle, role)
	if err == nil {
		s.secretPage(w, r, views.UserSecret{ID: id, Handle: handle, Role: role, Password: password, Created: true})
		return
	}
	f := views.UserForm{Handle: handle, Role: role, Errors: map[string]string{}}
	if !people.ValidRole(f.Role) {
		f.Role = people.Student
	}
	status := http.StatusUnprocessableEntity
	switch {
	case errors.Is(err, people.ErrHandle):
		f.Errors["handle"] = "err.handle.invalid"
	case errors.Is(err, people.ErrHandleTaken):
		f.Errors["handle"] = "err.handle.taken"
		status = http.StatusConflict
	case errors.Is(err, people.ErrRole):
		f.Banner, f.Kind = "ed.user.err.role", "err"
	default:
		s.peopleFail(w, r, "creating an account", err)
		return
	}
	s.render(w, r, status, views.AdminUserNewPage(s.adminPage(r, "/admin/users/new"), f))
}

// userPage shows one account. banner and status say what went wrong with the
// last action, if anything.
func (s *server) userPage(w http.ResponseWriter, r *http.Request, id int64, status int, banner, kind, role, confirm string) {
	a := peopleActor(r)
	acc, err := s.People.Account(r.Context(), a, id)
	if err != nil {
		s.peopleFail(w, r, "reading an account", err)
		return
	}
	p := s.adminPage(r, "/admin/users/"+strconv.FormatInt(id, 10))
	seen := "—"
	if !acc.LastSeen.IsZero() {
		seen = stamp(acc.LastSeen)
	}
	v := views.AdminUser{ID: acc.ID, Handle: acc.Handle, Role: acc.Role, Active: acc.Active, MustChange: acc.MustChange,
		Self: acc.ID == a.ID, Created: stamp(acc.CreatedAt), Updated: stamp(acc.UpdatedAt), LastSeen: seen,
		Sessions: acc.Sessions, Solves: acc.Solves, Points: acc.Points, Attempts: acc.Attempts, Tasks: acc.Tasks, Articles: acc.Articles, GroupID: acc.GroupID, Group: acc.Group,
		Flash: userFlash(r), Banner: banner, Kind: kind, RoleChoice: role, Confirm: confirm}
	if v.RoleChoice == "" {
		v.RoleChoice = acc.Role
	}
	for _, e := range acc.History {
		text := e.Action
		if key := "ed.event." + e.Action; p.Has(key) {
			text = p.T(key)
		}
		v.History = append(v.History, views.UserEvent{At: stamp(e.At), Actor: e.Actor, Text: text})
	}
	if s.Study != nil {
		done, err := s.Study.Person(r.Context(), studyActor(r), acc.ID)
		if err != nil {
			s.adminFail(w, r, "reading what a person has done", err)
			return
		}
		v.ShowStudy, v.Solved, v.Reading = true, solveRows(p, done.Solves, false), readingRows(p, done.Articles)
	}
	s.render(w, r, status, views.AdminUserPage(p, v))
}

func (s *server) adminUser(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.People == nil || !ok {
		s.notFound(w, r)
		return
	}
	s.userPage(w, r, id, http.StatusOK, "", "", "", "")
}

// userAction runs the change that a button asks for and sends the person back
// to the account, or shows why it was refused.
func (s *server) userAction(w http.ResponseWriter, r *http.Request, what, done string, run func(a people.Actor, id int64) error) {
	id, ok := idParam(r)
	if s.People == nil || !ok {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	err := run(peopleActor(r), id)
	if err == nil {
		http.Redirect(w, r, "/admin/users/"+strconv.FormatInt(id, 10)+"?done="+done, http.StatusSeeOther)
		return
	}
	role, confirm := r.PostFormValue("role"), r.PostFormValue("confirm")
	switch {
	case errors.Is(err, people.ErrSelf):
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.self", "err", role, confirm)
	case errors.Is(err, people.ErrLastAdmin):
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.lastadmin", "err", role, confirm)
	case errors.Is(err, people.ErrConfirm):
		s.userPage(w, r, id, http.StatusUnprocessableEntity, "ed.user.err.confirm", "err", role, "")
	case errors.Is(err, people.ErrConflict):
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.conflict", "err", "", "")
	case errors.Is(err, people.ErrRole):
		s.userPage(w, r, id, http.StatusUnprocessableEntity, "ed.user.err.role", "err", "", "")
	default:
		s.peopleFail(w, r, what, err)
	}
}

// adminUserDelete erases an account for good. The handle must be typed; there
// is no account page to come back to, so success goes to the list.
func (s *server) adminUserDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.People == nil || !ok {
		s.notFound(w, r)
		return
	}
	if err := r.ParseForm(); err != nil {
		http.Error(w, "bad request", http.StatusBadRequest)
		return
	}
	err := s.People.Delete(r.Context(), peopleActor(r), id, r.PostFormValue("delete_confirm"))
	switch {
	case err == nil:
		http.Redirect(w, r, "/admin/users?done=deleted", http.StatusSeeOther)
	case errors.Is(err, people.ErrSelf):
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.self", "err", "", "")
	case errors.Is(err, people.ErrLastAdmin):
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.lastadmin", "err", "", "")
	case errors.Is(err, people.ErrConfirm):
		s.userPage(w, r, id, http.StatusUnprocessableEntity, "ed.user.err.delete", "err", "", "")
	default:
		s.peopleFail(w, r, "deleting an account", err)
	}
}

func (s *server) adminUserRole(w http.ResponseWriter, r *http.Request) {
	s.userAction(w, r, "changing a role", "role", func(a people.Actor, id int64) error {
		return s.People.SetRole(r.Context(), a, id, r.PostFormValue("role"), r.PostFormValue("confirm"))
	})
}

func (s *server) adminUserBlock(w http.ResponseWriter, r *http.Request) {
	s.userAction(w, r, "blocking an account", "blocked", func(a people.Actor, id int64) error {
		return s.People.SetActive(r.Context(), a, id, false)
	})
}

func (s *server) adminUserUnblock(w http.ResponseWriter, r *http.Request) {
	s.userAction(w, r, "unblocking an account", "unblocked", func(a people.Actor, id int64) error {
		return s.People.SetActive(r.Context(), a, id, true)
	})
}

func (s *server) adminUserSignOut(w http.ResponseWriter, r *http.Request) {
	s.userAction(w, r, "ending sessions", "signedout", func(a people.Actor, id int64) error {
		_, err := s.People.EndSessions(r.Context(), a, id)
		return err
	})
}

func (s *server) adminUserPassword(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.People == nil || !ok {
		s.notFound(w, r)
		return
	}
	a := peopleActor(r)
	password, err := s.People.ResetPassword(r.Context(), a, id)
	if errors.Is(err, people.ErrSelf) {
		s.userPage(w, r, id, http.StatusConflict, "ed.user.err.self", "err", "", "")
		return
	}
	if err != nil {
		s.peopleFail(w, r, "resetting a password", err)
		return
	}
	acc, err := s.People.Account(r.Context(), a, id)
	if err != nil {
		s.peopleFail(w, r, "reading an account", err)
		return
	}
	s.secretPage(w, r, views.UserSecret{ID: id, Handle: acc.Handle, Role: acc.Role, Password: password})
}
