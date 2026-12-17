package study

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fake struct {
	solves    []Solve
	students  []Student
	articles  []Article
	readings  []Reading
	tasks     int
	lastGroup int64
}

func (f *fake) Solves(context.Context, int64, int64) ([]Solve, error) { return f.solves, nil }
func (f *fake) Students(_ context.Context, group int64) ([]Student, error) {
	f.lastGroup = group
	return f.students, nil
}
func (f *fake) PublishedTasks(context.Context) (int, error)        { return f.tasks, nil }
func (f *fake) Articles(context.Context) ([]Article, error)        { return f.articles, nil }
func (f *fake) Readings(context.Context, int64) ([]Reading, error) { return f.readings, nil }

func TestOnlyAnAdministratorAsks(t *testing.T) {
	s := NewService(&fake{})
	ctx := context.Background()
	for _, a := range []Actor{{}, {ID: 1, Role: "student"}, {ID: 1, Role: "author"}, {Role: "admin"}} {
		if _, err := s.Overview(ctx, a, 0); !errors.Is(err, ErrNotFound) {
			t.Errorf("overview for %+v: %v", a, err)
		}
		if _, err := s.Person(ctx, a, 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("person for %+v: %v", a, err)
		}
		if _, err := s.TaskSolves(ctx, a, 2); !errors.Is(err, ErrNotFound) {
			t.Errorf("task for %+v: %v", a, err)
		}
	}
}

func TestOverviewAndPerson(t *testing.T) {
	now := time.Now()
	f := &fake{
		tasks:    3,
		students: []Student{{ID: 7, Handle: "olena"}},
		articles: []Article{{ID: 1, Published: true}, {ID: 2, Published: true}, {ID: 3}, {ID: 4}},
		readings: []Reading{
			{UserID: 7, ArticleID: 1, FirstAt: now, Attempts: 2, Best: Score{5, 6}},
			{UserID: 7, ArticleID: 2, FirstAt: now, Attempts: 1, Best: Score{3, 6}},
			{UserID: 7, ArticleID: 3, FirstAt: now},
		},
	}
	s := NewService(f)
	admin := Actor{ID: 1, Role: "admin"}
	o, err := s.Overview(context.Background(), admin, 5)
	if err != nil || len(o.Articles) != 2 || o.Learned(7) != 1 || o.Reading(7, 1).Best.Correct != 5 || !o.Reading(8, 1).FirstAt.IsZero() {
		t.Fatalf("%+v %v", o, err)
	}
	if f.lastGroup != 5 || o.Tasks != 3 {
		t.Errorf("the group was not passed to the store: %d, tasks %d", f.lastGroup, o.Tasks)
	}
	if _, err := s.Overview(context.Background(), admin, -4); err != nil || f.lastGroup != 0 {
		t.Errorf("a negative group must mean everybody: %d %v", f.lastGroup, err)
	}
	// A draft is listed for a person only when there is something to show.
	p, err := s.Person(context.Background(), admin, 7)
	if err != nil || len(p.Articles) != 3 || p.Articles[2].Article.ID != 3 {
		t.Fatalf("%+v %v", p, err)
	}
}
