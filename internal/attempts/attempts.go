// Package attempts holds the rules of looking at wrong answers: who may see
// which numbers and how a period is read. It works with the fact of a wrong
// answer only (who, which question, when): the text of an answer is never
// stored, and nothing here asks for it.
package attempts

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/localtime"
)

// Retention is how long a wrong answer is kept. Older rows are deleted by the
// upkeep job, so no period reaches further back.
const Retention = 90 * 24 * time.Hour

// ErrNotFound is returned to anybody who may not see the page.
var ErrNotFound = errors.New("not found")

const (
	// PageSize is the number of questions on a page.
	PageSize = 20
	// TopUsers is the length of the list of people with most wrong answers.
	TopUsers = 10
	maxDays  = 92
)

// Sorts of the table of questions.
const (
	SortAttempts = "attempts"
	SortUsers    = "users"
	SortLast     = "last"
	SortSolves   = "solves"
)

// Actor is the person who asks.
type Actor struct {
	ID           int64
	Handle, Role string
}

// Filter selects wrong answers.
type Filter struct {
	From, To time.Time // From is the start of a day, To the start of the day after the last one
	TaskID   int64
	User     string // handle; administrators only
	Sort     string
	Page     int
}

// Summary is the numbers of the whole selection. Attempts and users are
// different things: one person may be wrong many times.
type Summary struct {
	Attempts int
	Users    int
	Tasks    int
}

// QuestionRow is a line of the table: one question and what happened to it.
type QuestionRow struct {
	QuestionID int64
	Number     int // the place of the question in its task, from 1
	Prompt     learn.Text
	TaskID     int64
	TaskSlug   string
	TaskTitle  learn.Text
	Attempts   int
	Users      int
	Solves     int // solved in the same period
	Last       time.Time
}

// Day is a point of the curve.
type Day struct {
	Date     time.Time
	Attempts int
	Users    int
}

// UserRow is a line of the list of people with the most wrong answers.
type UserRow struct {
	ID        int64
	Handle    string
	Attempts  int
	Questions int
}

// TaskChoice is a task offered in the filter.
type TaskChoice struct {
	ID    int64
	Title learn.Text
	Slug  string
}

// Report is everything the page shows.
type Report struct {
	Filter    Filter
	Summary   Summary
	Rows      []QuestionRow
	Total     int // questions with wrong answers
	Page      int
	PageCount int
	Days      []Day
	TopUsers  []UserRow // administrators only
	UserFound bool      // the handle in the filter is an account
	Tasks     []TaskChoice
	// Admin tells that people are named; an author sees numbers only.
	Admin bool
}

// Store is what the rules need from the database. owner is 0 for every task
// or the author whose tasks are meant. Nothing in it returns an answer.
type Store interface {
	Summary(ctx context.Context, f Filter, owner, userID int64) (Summary, error)
	Questions(ctx context.Context, f Filter, owner, userID int64, limit, offset int) ([]QuestionRow, int, error)
	Days(ctx context.Context, f Filter, owner, userID int64) ([]Day, error)
	TopUsers(ctx context.Context, f Filter, owner int64, n int) ([]UserRow, error)
	UserID(ctx context.Context, handle string) (int64, error)
	TaskChoices(ctx context.Context, owner int64) ([]TaskChoice, error)
}

// Service is the rules of looking at wrong answers.
type Service struct {
	store Store
	now   func() time.Time
}

// NewService returns the rules on top of the store.
func NewService(s Store) *Service { return &Service{store: s, now: time.Now} }

// Authors and administrators may look; an author sees only their own tasks and
// no names, an administrator sees everything.
func scope(a Actor) (owner int64, admin bool, err error) {
	switch a.Role {
	case "admin":
		return 0, true, nil
	case "author":
		return a.ID, false, nil
	}
	return 0, false, ErrNotFound
}

func day(t time.Time) time.Time {
	t = t.In(localtime.Zone)
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, localtime.Zone)
}

// Period fixes a period that the person asked for: by default the last 30
// days, never beyond the retention, never in the future and never longer than
// maxDays. to is the day after the last one.
func Period(now, from, to time.Time) (time.Time, time.Time) {
	today := day(now)
	if to.IsZero() || to.After(today.AddDate(0, 0, 1)) {
		to = today.AddDate(0, 0, 1)
	}
	if from.IsZero() {
		from = to.AddDate(0, 0, -30)
	}
	if from.After(today) {
		from = today // a start in the future is the start of today, not a reason to swap
	}
	if to.Before(from) {
		from, to = to, from
	}
	oldest := today.AddDate(0, 0, -int(Retention.Hours()/24))
	if from.Before(oldest) {
		from = oldest
	}
	if !to.After(from) {
		to = from.AddDate(0, 0, 1)
	}
	if to.Sub(from) > maxDays*24*time.Hour {
		from = to.AddDate(0, 0, -maxDays)
	}
	return day(from), day(to)
}

// Report builds the page.
func (s *Service) Report(ctx context.Context, a Actor, f Filter) (Report, error) {
	owner, admin, err := scope(a)
	if err != nil {
		return Report{}, err
	}
	f.From, f.To = Period(s.now(), f.From, f.To)
	switch f.Sort {
	case SortAttempts, SortUsers, SortLast, SortSolves:
	default:
		f.Sort = SortAttempts
	}
	f.Page = min(max(f.Page, 1), 500)
	if f.TaskID < 0 {
		f.TaskID = 0
	}
	f.User = strings.TrimSpace(f.User)
	if utf8.RuneCountInString(f.User) > 32 {
		f.User = string([]rune(f.User)[:32])
	}
	rep := Report{Admin: admin}
	var userID int64
	if !admin {
		f.User = "" // an author does not see people
	} else if f.User != "" {
		id, err := s.store.UserID(ctx, f.User)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return Report{}, err
		}
		userID, rep.UserFound = id, err == nil
		if !rep.UserFound {
			userID = -1 // a handle nobody has: an empty selection, not everybody
		}
	}
	rep.Filter = f
	if rep.Tasks, err = s.store.TaskChoices(ctx, owner); err != nil {
		return Report{}, err
	}
	// A task of somebody else is the same as no task at all.
	if f.TaskID != 0 {
		known := false
		for _, t := range rep.Tasks {
			known = known || t.ID == f.TaskID
		}
		if !known {
			f.TaskID, rep.Filter.TaskID = 0, 0
		}
	}
	if rep.Summary, err = s.store.Summary(ctx, f, owner, userID); err != nil {
		return Report{}, err
	}
	if rep.Rows, rep.Total, err = s.store.Questions(ctx, f, owner, userID, PageSize, (f.Page-1)*PageSize); err != nil {
		return Report{}, err
	}
	rep.PageCount = max((rep.Total+PageSize-1)/PageSize, 1)
	rep.Page = f.Page
	days, err := s.store.Days(ctx, f, owner, userID)
	if err != nil {
		return Report{}, err
	}
	rep.Days = fillDays(f.From, f.To, days)
	if admin && userID == 0 {
		if rep.TopUsers, err = s.store.TopUsers(ctx, f, owner, TopUsers); err != nil {
			return Report{}, err
		}
	}
	return rep, nil
}

// fillDays gives every day of the period a point, with zeros where nothing happened.
func fillDays(from, to time.Time, got []Day) []Day {
	byDay := map[string]Day{}
	for _, d := range got {
		byDay[d.Date.Format(time.DateOnly)] = d // a date of the database has no zone
	}
	var out []Day
	for d := from; d.Before(to); d = d.AddDate(0, 0, 1) {
		p := byDay[d.Format(time.DateOnly)]
		p.Date = d
		out = append(out, p)
	}
	return out
}
