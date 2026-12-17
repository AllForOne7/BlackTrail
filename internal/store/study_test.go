package store_test

import (
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/store"
	"github.com/AllForOne7/BlackTrail/internal/study"
)

func TestReadingAndTestsThroughTheDatabase(t *testing.T) {
	f, svc, alice, bob, qs := learnFixture(t)
	slug := "demo-robots-txt"
	quiz := "? One\n+ yes\n- no\n\n? Two\n- a\n+ b\n"
	if _, err := f.owner.Exec(ctx, "UPDATE articles SET quiz_uk = $1 WHERE slug = $2", quiz, slug); err != nil {
		t.Fatal(err)
	}
	reports := study.NewService(store.NewStudyStore(f.store))
	admin := study.Actor{ID: 1, Role: "admin"}

	for range 2 {
		pg, err := svc.Article(ctx, slug, alice, "uk")
		if err != nil || len(pg.Quiz) != 2 || pg.Record.Attempts != 0 {
			t.Fatalf("%+v %v", pg, err)
		}
	}
	if n := f.count(t, "SELECT count(*) FROM article_reads"); n != 1 {
		t.Fatalf("one person, one row: %d", n)
	}
	version := learn.QuizVersion(learn.Text{UK: quiz})
	for _, answers := range [][]int{{1, 0}, {0, 1}, {0, 0}} {
		if out, err := svc.SubmitQuiz(ctx, alice, slug, "uk", version, answers); err != nil || out.Kind != learn.QuizMarked {
			t.Fatalf("%+v %v", out, err)
		}
	}
	pg, err := svc.Article(ctx, slug, alice, "uk")
	if err != nil || pg.Record != (learn.QuizRecord{Correct: 2, Total: 2, Attempts: 3}) {
		t.Fatalf("%+v %v", pg.Record, err)
	}
	list, err := svc.Articles(ctx, alice)
	if err != nil || len(list) != 1 || !list[0].Opened || !list[0].Learned() || !list[0].HasQuiz {
		t.Fatalf("%+v %v", list, err)
	}
	if list, _ = svc.Articles(ctx, 0); list[0].Opened || list[0].Best != -1 {
		t.Fatalf("a guest: %+v", list)
	}

	o, err := reports.Overview(ctx, admin, 0)
	if err != nil || len(o.Students) != 2 || len(o.Articles) != 1 || o.Learned(alice) != 1 || o.Learned(bob) != 0 {
		t.Fatalf("%+v %v", o, err)
	}
	r := o.Reading(alice, o.Articles[0].ID)
	if r.Attempts != 3 || r.First != (study.Score{Correct: 0, Total: 2}) || r.Best != (study.Score{Correct: 2, Total: 2}) ||
		len(r.LastWrong) != 1 || r.LastWrong[0] != 2 || r.FirstAt.IsZero() {
		t.Fatalf("%+v", r)
	}

	if _, err := svc.Answer(ctx, alice, "demo-forgotten-backup", qs[0].ID, "/old-shop/"); err != nil {
		t.Fatal(err)
	}
	p, err := reports.Person(ctx, admin, alice)
	if err != nil || len(p.Solves) != 1 || p.Solves[0].Solved != 1 || p.Solves[0].Questions != 2 || p.Solves[0].Points != 40 || len(p.Articles) != 1 {
		t.Fatalf("%+v %v", p, err)
	}
	o, err = reports.Overview(ctx, admin, 0)
	if err != nil || o.Tasks < 1 {
		t.Fatalf("%+v %v", o, err)
	}
	for _, st := range o.Students {
		switch st.ID {
		case alice:
			// One question of two: the points count, the task is not done, and there is a sign of life.
			if st.Points != 40 || st.TasksDone != 0 || st.LastSeen.IsZero() {
				t.Errorf("alice: %+v", st)
			}
		case bob:
			if st.Points != 0 || st.TasksDone != 0 {
				t.Errorf("bob: %+v", st)
			}
		}
	}
	solves, err := reports.TaskSolves(ctx, admin, p.Solves[0].TaskID)
	if err != nil || len(solves) != 1 || solves[0].Handle != "alice" || solves[0].Done() || solves[0].At.IsZero() {
		t.Fatalf("%+v %v", solves, err)
	}

	// An article with results stays.
	if _, err := f.owner.Exec(ctx, "DELETE FROM articles WHERE slug = $1", slug); err == nil {
		t.Fatal("an article with results was deleted")
	}
}
