package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/attempts"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

type statsFixture struct {
	*peopleFixture
	svc3                    *attempts.Service
	boss, ira, olena, petro int64
	taskA, taskB            int64
	qA1, qA2, qB1           int64
	day                     time.Time
}

func (f *statsFixture) exec(t *testing.T, q string, args ...any) {
	t.Helper()
	if _, err := f.owner.Exec(context.Background(), q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
}

func (f *statsFixture) id(t *testing.T, q string, args ...any) int64 {
	t.Helper()
	var id int64
	if err := f.owner.QueryRow(context.Background(), q, args...).Scan(&id); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	return id
}

func (f *statsFixture) attempt(t *testing.T, user, question int64, ago time.Duration) {
	t.Helper()
	f.exec(t, `INSERT INTO attempts (user_id, question_id, created_at) VALUES ($1, $2, $3)`, user, question, time.Now().Add(-ago))
}

func newStatsFixture(t *testing.T) *statsFixture {
	t.Helper()
	pf := newPeopleFixture(t)
	f := &statsFixture{peopleFixture: pf}
	for _, h := range []struct{ handle, role string }{{"ira", "author"}, {"olena", "student"}, {"petro", "student"}} {
		if _, _, err := pf.people.Create(ctx, pf.admin, h.handle, h.role); err != nil {
			t.Fatal(err)
		}
	}
	f.boss, f.ira, f.olena, f.petro = pf.admin.ID, pf.idOf(t, "ira"), pf.idOf(t, "olena"), pf.idOf(t, "petro")
	f.taskA = f.id(t, `INSERT INTO tasks (slug, author_id, title_uk) VALUES ('task-a', $1, 'Завдання А') RETURNING id`, f.ira)
	f.taskB = f.id(t, `INSERT INTO tasks (slug, author_id, title_uk) VALUES ('task-b', $1, 'Завдання Б') RETURNING id`, f.boss)
	q := func(task int64, pos int) int64 {
		return f.id(t, `INSERT INTO questions (task_id, position, prompt_uk, points) VALUES ($1, $2, 'питання', 1) RETURNING id`, task, pos)
	}
	f.qA1, f.qA2, f.qB1 = q(f.taskA, 1), q(f.taskA, 2), q(f.taskB, 1)
	// olena: 3 mistakes on qA1 (one 40 days ago) and 1 on qB1; petro: 1 on qA1, 1 on qA2.
	f.attempt(t, f.olena, f.qA1, time.Hour)
	f.attempt(t, f.olena, f.qA1, 2*time.Hour)
	f.attempt(t, f.olena, f.qA1, 40*24*time.Hour)
	f.attempt(t, f.olena, f.qB1, 3*time.Hour)
	f.attempt(t, f.petro, f.qA1, 5*time.Hour)
	f.attempt(t, f.petro, f.qA2, 26*time.Hour)
	f.exec(t, `INSERT INTO solves (user_id, question_id, points) VALUES ($1, $2, 1)`, f.petro, f.qA1)
	f.svc3 = attempts.NewService(store.NewAttemptsStore(pf.store))
	return f
}

func TestAttemptsStatisticsThroughTheDatabase(t *testing.T) {
	f := newStatsFixture(t)
	boss := attempts.Actor{ID: f.boss, Handle: "boss", Role: "admin"}
	ira := attempts.Actor{ID: f.ira, Handle: "ira", Role: "author"}

	rep, err := f.svc3.Report(ctx, boss, attempts.Filter{})
	if err != nil {
		t.Fatal(err)
	}
	// The default period is 30 days: the mistake of 40 days ago is outside it.
	if s := rep.Summary; s.Attempts != 5 || s.Users != 2 || s.Tasks != 2 {
		t.Errorf("summary: %+v", s)
	}
	if len(rep.Rows) != 3 || rep.Rows[0].QuestionID != f.qA1 || rep.Rows[0].Attempts != 3 || rep.Rows[0].Users != 2 || rep.Rows[0].Solves != 1 || rep.Rows[0].Number != 1 {
		t.Errorf("rows: %+v", rep.Rows)
	}
	if rep.Rows[1].Attempts != 1 || rep.Rows[2].Attempts != 1 {
		t.Errorf("the rest: %+v", rep.Rows[1:])
	}
	if len(rep.TopUsers) != 2 || rep.TopUsers[0].Handle != "olena" || rep.TopUsers[0].Attempts != 3 {
		t.Errorf("top: %+v", rep.TopUsers)
	}
	total := 0
	for _, d := range rep.Days {
		total += d.Attempts
	}
	if total != 5 || len(rep.Days) != 30 {
		t.Errorf("days: %d %d", total, len(rep.Days))
	}

	// A wider period catches the old one.
	wide, _ := f.svc3.Report(ctx, boss, attempts.Filter{From: time.Now().AddDate(0, 0, -60)})
	if wide.Summary.Attempts != 6 {
		t.Errorf("wide: %+v", wide.Summary)
	}

	// An author sees only their own task, and no names at all.
	own, err := f.svc3.Report(ctx, ira, attempts.Filter{User: "olena"})
	if err != nil {
		t.Fatal(err)
	}
	if own.Summary.Attempts != 4 || own.Summary.Users != 2 || own.Summary.Tasks != 1 || len(own.TopUsers) != 0 || own.Admin {
		t.Errorf("author: %+v", own.Summary)
	}
	for _, r := range own.Rows {
		if r.TaskID != f.taskA {
			t.Errorf("a foreign task leaked: %+v", r)
		}
	}
	if len(own.Tasks) != 1 || own.Tasks[0].ID != f.taskA {
		t.Errorf("author's choices: %+v", own.Tasks)
	}
	// Asking for the task of somebody else gives the author's own numbers, not that task's.
	other, _ := f.svc3.Report(ctx, ira, attempts.Filter{TaskID: f.taskB})
	if other.Summary.Attempts != 4 {
		t.Errorf("probing a foreign task: %+v", other.Summary)
	}

	// Filters: a task, a person, an unknown person, sorting.
	byTask, _ := f.svc3.Report(ctx, boss, attempts.Filter{TaskID: f.taskB})
	if byTask.Summary.Attempts != 1 || byTask.Summary.Tasks != 1 {
		t.Errorf("task: %+v", byTask.Summary)
	}
	byUser, _ := f.svc3.Report(ctx, boss, attempts.Filter{User: "PETRO"})
	if !byUser.UserFound || byUser.Summary.Attempts != 2 || byUser.Summary.Users != 1 || len(byUser.TopUsers) != 0 {
		t.Errorf("user: %+v", byUser.Summary)
	}
	ghost, _ := f.svc3.Report(ctx, boss, attempts.Filter{User: "ghost"})
	if ghost.UserFound || ghost.Summary.Attempts != 0 || len(ghost.Rows) != 0 {
		t.Errorf("ghost: %+v", ghost.Summary)
	}
	for _, sort := range []string{attempts.SortAttempts, attempts.SortUsers, attempts.SortSolves, attempts.SortLast} {
		r, err := f.svc3.Report(ctx, boss, attempts.Filter{Sort: sort})
		if err != nil || len(r.Rows) != 3 || r.Rows[0].QuestionID != f.qA1 && sort != attempts.SortLast {
			t.Errorf("sort %s: %v %+v", sort, err, r.Rows)
		}
	}
	// Nothing in the empty period.
	empty, _ := f.svc3.Report(ctx, boss, attempts.Filter{From: time.Now().AddDate(0, 0, -300), To: time.Now().AddDate(0, 0, -200)})
	if empty.Summary.Attempts != 0 || len(empty.Rows) != 0 || empty.PageCount != 1 {
		t.Errorf("empty: %+v", empty)
	}
}

func TestAttemptsNeverHoldTheTextOfAnAnswer(t *testing.T) {
	f := newStatsFixture(t)
	var cols []string
	rows, err := f.owner.Query(ctx, `SELECT column_name FROM information_schema.columns WHERE table_name = 'attempts' ORDER BY ordinal_position`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var c string
		rows.Scan(&c)
		cols = append(cols, c)
	}
	rows.Close()
	if len(cols) != 4 || cols[0] != "id" || cols[1] != "user_id" || cols[2] != "question_id" || cols[3] != "created_at" {
		t.Errorf("columns of attempts: %v", cols)
	}
}

func TestOldAttemptsArePurged(t *testing.T) {
	f := newStatsFixture(t)
	f.attempt(t, f.olena, f.qA1, 100*24*time.Hour)
	f.attempt(t, f.olena, f.qA1, 91*24*time.Hour)
	f.attempt(t, f.olena, f.qA1, 89*24*time.Hour)
	n, err := f.store.PurgeAttempts(ctx, time.Now().Add(-attempts.Retention))
	if err != nil || n != 2 {
		t.Fatalf("removed %d: %v", n, err)
	}
	if left := f.count(t, `SELECT count(*) FROM attempts`); left != 7 {
		t.Errorf("left %d", left)
	}
	if n, _ := f.store.PurgeAttempts(ctx, time.Now().Add(-attempts.Retention)); n != 0 {
		t.Errorf("second run: %d", n)
	}
}
