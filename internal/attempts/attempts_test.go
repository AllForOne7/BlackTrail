package attempts

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	owner, userID int64
	f             Filter
	userKnown     bool
	top           bool
	choices       []TaskChoice
	days          []Day
}

func (s *fakeStore) Summary(_ context.Context, f Filter, owner, userID int64) (Summary, error) {
	s.f, s.owner, s.userID = f, owner, userID
	return Summary{Attempts: 5, Users: 2, Tasks: 1}, nil
}
func (s *fakeStore) Questions(context.Context, Filter, int64, int64, int, int) ([]QuestionRow, int, error) {
	return nil, 45, nil
}
func (s *fakeStore) Days(context.Context, Filter, int64, int64) ([]Day, error) { return s.days, nil }
func (s *fakeStore) TopUsers(context.Context, Filter, int64, int) ([]UserRow, error) {
	s.top = true
	return []UserRow{{ID: 1, Handle: "x"}}, nil
}
func (s *fakeStore) UserID(context.Context, string) (int64, error) {
	if s.userKnown {
		return 42, nil
	}
	return 0, ErrNotFound
}
func (s *fakeStore) TaskChoices(context.Context, int64) ([]TaskChoice, error) { return s.choices, nil }

var (
	ctx   = context.Background()
	now   = time.Date(2026, 12, 15, 13, 0, 0, 0, time.UTC)
	admin = Actor{ID: 1, Handle: "boss", Role: "admin"}
	auth  = Actor{ID: 2, Handle: "iryna", Role: "author"}
)

func newService(s *fakeStore) *Service {
	svc := NewService(s)
	svc.now = func() time.Time { return now }
	return svc
}

func TestStudentsAndGuestsDoNotSeeStatistics(t *testing.T) {
	svc := newService(&fakeStore{})
	for _, role := range []string{"student", "", "other"} {
		if _, err := svc.Report(ctx, Actor{ID: 3, Role: role}, Filter{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: %v", role, err)
		}
	}
}

func TestAnAuthorSeesOnlyOwnTasksAndNoPeople(t *testing.T) {
	fs := &fakeStore{userKnown: true, choices: []TaskChoice{{ID: 10}}}
	rep, err := newService(fs).Report(ctx, auth, Filter{User: "olena", TaskID: 10})
	if err != nil {
		t.Fatal(err)
	}
	if fs.owner != auth.ID || fs.userID != 0 || fs.f.User != "" || rep.Admin || fs.top || len(rep.TopUsers) != 0 {
		t.Errorf("author view: owner=%d user=%d top=%v %+v", fs.owner, fs.userID, fs.top, rep)
	}
	// A task of somebody else is dropped, so it cannot be probed one number at a time.
	fs = &fakeStore{choices: []TaskChoice{{ID: 10}}}
	rep, _ = newService(fs).Report(ctx, auth, Filter{TaskID: 11})
	if fs.f.TaskID != 0 || rep.Filter.TaskID != 0 {
		t.Errorf("foreign task kept: %d", fs.f.TaskID)
	}
}

func TestAnAdministratorSeesEveryoneAndMayPickAPerson(t *testing.T) {
	fs := &fakeStore{userKnown: true}
	rep, err := newService(fs).Report(ctx, admin, Filter{})
	if err != nil || !rep.Admin || fs.owner != 0 || !fs.top || len(rep.TopUsers) != 1 {
		t.Fatalf("%+v %v", rep, err)
	}
	fs = &fakeStore{userKnown: true}
	rep, _ = newService(fs).Report(ctx, admin, Filter{User: " Olena "})
	if fs.userID != 42 || !rep.UserFound || fs.top {
		t.Errorf("a person: %d %v %v", fs.userID, rep.UserFound, fs.top)
	}
	// A handle nobody has selects nobody, not everybody.
	fs = &fakeStore{}
	rep, _ = newService(fs).Report(ctx, admin, Filter{User: "ghost"})
	if fs.userID != -1 || rep.UserFound {
		t.Errorf("unknown person: %d %v", fs.userID, rep.UserFound)
	}
}

func TestReportNormalisesTheRequest(t *testing.T) {
	fs := &fakeStore{days: []Day{{Date: now.AddDate(0, 0, -1), Attempts: 3, Users: 2}}}
	rep, err := newService(fs).Report(ctx, admin, Filter{Sort: "'; drop", Page: -9, TaskID: -4})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Filter.Sort != SortAttempts || rep.Page != 1 || rep.Filter.TaskID != 0 {
		t.Errorf("%+v", rep.Filter)
	}
	if rep.PageCount != 3 { // 45 questions, 20 on a page
		t.Errorf("pages: %d", rep.PageCount)
	}
	if len(rep.Days) != 30 || rep.Days[28].Attempts != 3 || rep.Days[0].Attempts != 0 {
		t.Errorf("days: %d %+v", len(rep.Days), rep.Days[28])
	}
	if rep2, _ := newService(&fakeStore{}).Report(ctx, admin, Filter{Page: 1 << 30}); rep2.Page != 500 {
		t.Errorf("page cap: %d", rep2.Page)
	}
	if rep3, _ := newService(&fakeStore{}).Report(ctx, admin, Filter{User: strings.Repeat("я", 99)}); len([]rune(rep3.Filter.User)) != 32 {
		t.Error("long handle")
	}
}

func TestPeriod(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	for _, c := range []struct {
		name         string
		from, to     time.Time
		wantF, wantT string
	}{
		{"default is the last 30 days", time.Time{}, time.Time{}, "2026-11-16", "2026-12-16"},
		{"future end is clamped to today", d("2026-12-01"), d("2027-06-01"), "2026-12-01", "2026-12-16"},
		{"never beyond retention", d("2020-01-01"), d("2026-12-16"), "2026-09-16", "2026-12-16"},
		{"a start in the future is today", d("2027-01-25"), time.Time{}, "2026-12-15", "2026-12-16"},
		{"reversed", d("2026-12-10"), d("2026-12-01"), "2026-12-01", "2026-12-10"},
		{"empty becomes one day", d("2026-12-05"), d("2026-12-05"), "2026-12-05", "2026-12-06"},
		{"only the old end", time.Time{}, d("2026-10-01"), "2026-09-16", "2026-10-01"},
	} {
		f, to := Period(now, c.from, c.to)
		if f.Format("2006-01-02") != c.wantF || to.Format("2006-01-02") != c.wantT {
			t.Errorf("%s: %s..%s, want %s..%s", c.name, f.Format("2006-01-02"), to.Format("2006-01-02"), c.wantF, c.wantT)
		}
		if to.Sub(f) > maxDays*24*time.Hour || !to.After(f) {
			t.Errorf("%s: bad length", c.name)
		}
	}
}
