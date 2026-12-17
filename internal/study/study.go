// Package study answers the questions of a teacher: who solved which task and
// when, who read which article, and how they did in its test. Only an
// administrator may ask.
package study

import (
	"context"
	"errors"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// ErrNotFound is returned to anybody who may not see these pages.
var ErrNotFound = errors.New("not found")

// Actor is the person who asks.
type Actor struct {
	ID   int64
	Role string
}

// Solve is what one person has answered of one task.
type Solve struct {
	UserID            int64
	Handle, Role      string
	TaskID            int64
	TaskTitle         learn.Text
	TaskSlug          string
	Solved, Questions int // of the questions the task has now
	Points            int
	At                time.Time // of the last right answer
}

// Done reports whether every question of the task is answered.
func (s Solve) Done() bool { return s.Solved >= s.Questions }

// Article is an article that has something to report.
type Article struct {
	ID        int64
	Slug      string
	Title     learn.Text
	Published bool
}

// Student is a person who is listed in the report.
type Student struct {
	ID        int64
	Handle    string
	Group     string    // empty: in no group
	Points    int       // for the tasks
	TasksDone int       // published tasks with every question answered
	LastSeen  time.Time // the latest sign of life: a visit, an answer, an article; zero: none
}

// Score is the result of a test that was handed in.
type Score struct{ Correct, Total int }

// Passed reports whether the score counts as passed.
func (s Score) Passed() bool { return learn.Passed(s.Correct, s.Total) }

// Reading is what one person has done with one article.
type Reading struct {
	UserID, ArticleID int64
	FirstAt, LastAt   time.Time // when the page was opened
	Attempts          int       // times the test was handed in
	First, Best       Score
	LastWrong         []int // numbers of the questions wrong the last time
}

// Learned reports whether the article counts as read: opened and its test passed.
func (r Reading) Learned() bool { return r.Attempts > 0 && r.Best.Passed() }

// Store reads the records. A zero id means everybody or every task.
type Store interface {
	Solves(ctx context.Context, taskID, userID int64) ([]Solve, error)
	// Students lists the active students of a group, or of every group when groupID is 0.
	Students(ctx context.Context, groupID int64) ([]Student, error)
	// PublishedTasks counts the tasks that can be solved now.
	PublishedTasks(ctx context.Context) (int, error)
	Articles(ctx context.Context) ([]Article, error)
	Readings(ctx context.Context, userID int64) ([]Reading, error)
}

// Service implements the rules.
type Service struct{ store Store }

// NewService returns a Service.
func NewService(s Store) *Service { return &Service{s} }

func allowed(a Actor) error {
	if a.ID == 0 || a.Role != "admin" {
		return ErrNotFound
	}
	return nil
}

// TaskSolves lists who has answered in a task, the latest first.
func (s *Service) TaskSolves(ctx context.Context, a Actor, taskID int64) ([]Solve, error) {
	if err := allowed(a); err != nil {
		return nil, err
	}
	if taskID <= 0 {
		return nil, ErrNotFound
	}
	return s.store.Solves(ctx, taskID, 0)
}

// Line is an article with what one person has done with it.
type Line struct {
	Article Article
	Reading Reading // zero FirstAt: never opened
}

// Person is the record of one account.
type Person struct {
	Solves   []Solve
	Articles []Line
}

// Person lists the tasks a person has answered in, and every published article
// with what they did with it. An article taken off the site stays while there is
// something to report.
func (s *Service) Person(ctx context.Context, a Actor, userID int64) (Person, error) {
	if err := allowed(a); err != nil {
		return Person{}, err
	}
	if userID <= 0 {
		return Person{}, ErrNotFound
	}
	var p Person
	var err error
	if p.Solves, err = s.store.Solves(ctx, 0, userID); err != nil {
		return Person{}, err
	}
	arts, err := s.store.Articles(ctx)
	if err != nil {
		return Person{}, err
	}
	reads, err := s.store.Readings(ctx, userID)
	if err != nil {
		return Person{}, err
	}
	by := make(map[int64]Reading, len(reads))
	for _, r := range reads {
		by[r.ArticleID] = r
	}
	for _, art := range arts {
		r, seen := by[art.ID]
		if art.Published || seen {
			p.Articles = append(p.Articles, Line{art, r})
		}
	}
	return p, nil
}

// Overview is the table of the class: students down, published articles across.
type Overview struct {
	Students []Student
	Articles []Article
	Tasks    int // published tasks, for "3 of 8"
	readings map[[2]int64]Reading
}

// Reading is what a student did with an article; zero FirstAt: never opened.
func (o Overview) Reading(userID, articleID int64) Reading {
	return o.readings[[2]int64{userID, articleID}]
}

// Learned counts the articles of the table that a student has learned.
func (o Overview) Learned(userID int64) int {
	n := 0
	for _, a := range o.Articles {
		if o.Reading(userID, a.ID).Learned() {
			n++
		}
	}
	return n
}

// Overview builds the table of the class. A positive groupID narrows it to one group.
func (s *Service) Overview(ctx context.Context, a Actor, groupID int64) (Overview, error) {
	if err := allowed(a); err != nil {
		return Overview{}, err
	}
	students, err := s.store.Students(ctx, max(groupID, 0))
	if err != nil {
		return Overview{}, err
	}
	tasks, err := s.store.PublishedTasks(ctx)
	if err != nil {
		return Overview{}, err
	}
	all, err := s.store.Articles(ctx)
	if err != nil {
		return Overview{}, err
	}
	reads, err := s.store.Readings(ctx, 0)
	if err != nil {
		return Overview{}, err
	}
	o := Overview{Students: students, Tasks: tasks, readings: make(map[[2]int64]Reading, len(reads))}
	for _, art := range all {
		if art.Published {
			o.Articles = append(o.Articles, art)
		}
	}
	for _, r := range reads {
		o.readings[[2]int64{r.UserID, r.ArticleID}] = r
	}
	return o, nil
}
