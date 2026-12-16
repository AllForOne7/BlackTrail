package web

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/audit"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
	"github.com/AllForOne7/BlackTrail/internal/web/views"
)

// Journal is what the pages of the journal need from the rules of reading it.
type Journal interface {
	List(ctx context.Context, a audit.Actor, f audit.Filter) (audit.List, error)
	Get(ctx context.Context, a audit.Actor, id int64) (audit.Event, error)
	Actions(ctx context.Context, a audit.Actor) ([]string, error)
}

func auditActor(r *http.Request) audit.Actor {
	id := identity(r)
	return audit.Actor{ID: id.ID, Handle: id.Handle, Role: id.Role}
}

func (s *server) auditFail(w http.ResponseWriter, r *http.Request, what string, err error) {
	if errors.Is(err, audit.ErrNotFound) {
		s.notFound(w, r)
		return
	}
	s.Log.Error(what, "error", err, "request", requestID(r))
	s.render(w, r, http.StatusInternalServerError, views.Message(s.page(r), "error.server.title", "error.server.text", requestID(r)))
}

const dateLayout = "2006-01-02"

// parseDay reads a day written as 2026-12-31. Anything else is no date.
func parseDay(s string) (time.Time, bool) {
	t, err := time.ParseInLocation(dateLayout, strings.TrimSpace(s), localtime.Zone)
	return t, err == nil
}

// targetURL is where the object of an entry is edited. The object may be gone.
func targetURL(kind string, id int64) string {
	if id <= 0 {
		return ""
	}
	n := strconv.FormatInt(id, 10)
	switch kind {
	case "task":
		return "/admin/tasks/" + n
	case "topic":
		return "/admin/topics/" + n
	case "article":
		return "/admin/articles/" + n
	case "user":
		return "/admin/users/" + n
	}
	return ""
}

func auditRow(p views.Page, e audit.Event) views.AuditRow {
	row := views.AuditRow{ID: e.ID, At: stamp(e.At), Actor: e.ActorHandle, Action: e.Action, Label: e.Action,
		Target: auditTarget(p, e), TargetURL: targetURL(e.TargetType, e.TargetID)}
	if e.ActorID != 0 {
		row.ActorURL = "/admin/users/" + strconv.FormatInt(e.ActorID, 10)
	}
	if key := "ed.audit.a." + e.Action; p.Has(key) {
		row.Label = p.T(key)
	}
	var parts []string
	for _, d := range audit.SafeDetails(e.Details) {
		parts = append(parts, d.Key+": "+d.Value)
	}
	if len(parts) > 3 {
		parts = append(parts[:3], "…")
	}
	row.Summary = strings.Join(parts, " · ")
	return row
}

func auditTarget(p views.Page, e audit.Event) string {
	if e.TargetType == "" {
		return "—"
	}
	name := e.TargetType
	if key := "ed.audit.t." + e.TargetType; p.Has(key) {
		name = p.T(key)
	}
	if e.TargetID > 0 {
		return name + " #" + strconv.FormatInt(e.TargetID, 10)
	}
	return name
}

func (s *server) adminAudit(w http.ResponseWriter, r *http.Request) {
	if s.Journal == nil {
		s.notFound(w, r)
		return
	}
	q := r.URL.Query()
	f := audit.Filter{Actor: q.Get("actor"), Action: q.Get("action"), TargetType: q.Get("target")}
	f.TargetID, _ = strconv.ParseInt(q.Get("tid"), 10, 64)
	f.Page, _ = strconv.Atoi(q.Get("page"))
	if d, ok := parseDay(q.Get("from")); ok {
		f.From = d
	}
	if d, ok := parseDay(q.Get("to")); ok {
		f.To = d.AddDate(0, 0, 1) // the whole last day
	}
	a := auditActor(r)
	list, err := s.Journal.List(r.Context(), a, f)
	if err != nil {
		s.auditFail(w, r, "reading the journal", err)
		return
	}
	actions, err := s.Journal.Actions(r.Context(), a)
	if err != nil {
		s.auditFail(w, r, "listing actions", err)
		return
	}
	path := "/admin/audit"
	if r.URL.RawQuery != "" {
		path += "?" + r.URL.RawQuery
	}
	p := s.adminPage(r, path)
	f = list.Filter
	v := views.AdminAudit{Total: list.Total, Page: list.Page, Pages: list.PageCount, Actor: f.Actor, Action: f.Action,
		Target: f.TargetType, Filtered: f.Actor != "" || f.Action != "" || f.TargetType != "" || !f.From.IsZero() || !f.To.IsZero()}
	if f.TargetID > 0 {
		v.TargetID = strconv.FormatInt(f.TargetID, 10)
	}
	// What the person typed, as long as it is a day, goes back into the fields.
	if d, ok := parseDay(q.Get("from")); ok {
		v.From = d.Format(dateLayout)
	}
	if d, ok := parseDay(q.Get("to")); ok {
		v.To = d.Format(dateLayout)
	}
	for _, e := range list.Rows {
		v.Rows = append(v.Rows, auditRow(p, e))
	}
	for _, act := range actions {
		label := act
		if key := "ed.audit.a." + act; p.Has(key) {
			label = p.T(key)
		}
		v.Actions = append(v.Actions, views.AuditChoice{Value: act, Label: label})
	}
	link := func(page int) string {
		u := url.Values{}
		for _, k := range []string{"actor", "action", "target", "tid", "from", "to"} {
			if val := q.Get(k); val != "" {
				u.Set(k, val)
			}
		}
		u.Set("page", strconv.Itoa(page))
		return "/admin/audit?" + u.Encode()
	}
	if list.Page > 1 {
		v.PrevURL = link(list.Page - 1)
	}
	if list.Page < list.PageCount {
		v.NextURL = link(list.Page + 1)
	}
	s.render(w, r, http.StatusOK, views.AdminAuditPage(p, v))
}

func (s *server) adminAuditEvent(w http.ResponseWriter, r *http.Request) {
	id, ok := idParam(r)
	if s.Journal == nil || !ok {
		s.notFound(w, r)
		return
	}
	e, err := s.Journal.Get(r.Context(), auditActor(r), id)
	if err != nil {
		s.auditFail(w, r, "reading an entry", err)
		return
	}
	p := s.adminPage(r, "/admin/audit/"+strconv.FormatInt(id, 10))
	row := auditRow(p, e)
	v := views.AdminAuditEvent{Row: row, Time: e.At.In(localtime.Zone).Format("02.01.2006 15:04:05 UTC-07:00"), ActorGone: e.ActorID == 0}
	for _, d := range audit.SafeDetails(e.Details) {
		v.Details = append(v.Details, views.AuditDetail{Key: d.Key, Value: d.Value})
	}
	s.render(w, r, http.StatusOK, views.AdminAuditEventPage(p, v))
}
