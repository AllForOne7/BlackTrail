package store_test

import (
	"bytes"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/files"
	"github.com/AllForOne7/BlackTrail/internal/learn"
)

var answerKey = bytes.Repeat([]byte{0x5a}, 32)

// learnFixture has the demo content and two people.
func learnFixture(t *testing.T) (f *fixture, svc *learn.Service, alice, bob int64, qs []learn.QuestionView) {
	t.Helper()
	f = newFixture(t)
	if created, err := f.store.SeedDemo(ctx, answerKey, f.dataDir, "cli"); err != nil || !created {
		t.Fatalf("seeding: %v %v", created, err)
	}
	svc = learn.NewService(learn.Options{Store: f.store, Key: answerKey})
	_, a, err := f.svc.Register(ctx, addr, "alice", pw, "", true)
	if err != nil {
		t.Fatal(err)
	}
	_, b, err := f.svc.Register(ctx, addr, "bob", pw, "", true)
	if err != nil {
		t.Fatal(err)
	}
	pg, err := svc.Page(ctx, "demo-forgotten-backup", a.ID)
	if err != nil {
		t.Fatal(err)
	}
	return f, svc, a.ID, b.ID, pg.Questions
}

func TestSeedDemoIsRepeatableAndAudited(t *testing.T) {
	f, _, _, _, qs := learnFixture(t)
	if created, err := f.store.SeedDemo(ctx, answerKey, f.dataDir, "cli"); err != nil || created {
		t.Fatalf("the second seeding must do nothing: %v %v", created, err)
	}
	if len(qs) != 2 || f.count(t, "SELECT count(*) FROM tasks") != 2 || f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'demo.seed' AND actor_handle = 'cli'") != 1 {
		t.Errorf("unexpected content: %d questions", len(qs))
	}
	// The answer is stored only as an HMAC, never as text.
	if f.count(t, "SELECT count(*) FROM questions WHERE octet_length(answer_mac) = 32") != 3 {
		t.Error("every demo question must hold a 32-byte answer value")
	}
}

func TestSolveFlowThroughTheDatabase(t *testing.T) {
	f, svc, alice, bob, qs := learnFixture(t)
	slug := "demo-forgotten-backup"

	v, err := svc.Answer(ctx, alice, slug, qs[0].ID, "nope")
	if err != nil || v.Kind != learn.Wrong {
		t.Fatalf("wrong: %+v %v", v, err)
	}
	if n := f.count(t, "SELECT count(*) FROM attempts WHERE user_id = $1 AND question_id = $2", alice, qs[0].ID); n != 1 {
		t.Errorf("a wrong answer must leave one attempt, got %d", n)
	}
	v, err = svc.Answer(ctx, alice, slug, qs[0].ID, " /old-shop/ ")
	if err != nil || v.Kind != learn.Correct || v.Points != 40 {
		t.Fatalf("correct: %+v %v", v, err)
	}
	if v, _ = svc.Answer(ctx, alice, slug, qs[0].ID, "/old-shop/"); v.Kind != learn.Already {
		t.Fatalf("repeat: %+v", v)
	}
	pg, _ := svc.Page(ctx, slug, alice)
	if pg.Earned != 40 || pg.SolvedN != 1 || pg.Passed {
		t.Fatalf("progress: %+v", pg)
	}
	// Another person sees nothing of it.
	if pg, _ = svc.Page(ctx, slug, bob); pg.Earned != 0 || pg.SolvedN != 0 {
		t.Fatalf("bob: %+v", pg)
	}
	if v, _ = svc.Answer(ctx, alice, slug, qs[1].ID, "BT{demo}"); v.Kind != learn.Correct {
		t.Fatalf("flag: %+v", v)
	}
	if pg, _ = svc.Page(ctx, slug, alice); !pg.Passed || pg.Earned != 100 || pg.Next == nil || pg.Next.Slug != "demo-open-directory" {
		t.Fatalf("passed: %+v", pg)
	}
	// The wrong text is nowhere in the database.
	var found int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM (SELECT row_to_json(a)::text AS t FROM attempts a UNION ALL SELECT row_to_json(s)::text FROM solves s) x WHERE t LIKE '%nope%'`).Scan(&found); err != nil || found != 0 {
		t.Errorf("a submitted answer was stored: %d %v", found, err)
	}
	// A question of another task cannot be answered through this one.
	if _, err := svc.Answer(ctx, alice, "demo-open-directory", qs[0].ID, "/old-shop/"); err != learn.ErrNotFound {
		t.Errorf("wrong task: %v", err)
	}
}

// Many requests with the right answer give the points exactly once.
func TestSolveConcurrently(t *testing.T) {
	f, svc, alice, _, qs := learnFixture(t)
	const n = 12
	kinds := make([]learn.Kind, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			v, err := svc.Answer(ctx, alice, "demo-forgotten-backup", qs[0].ID, "/old-shop/")
			if err != nil {
				t.Error(err)
			}
			kinds[i] = v.Kind
		}()
	}
	wg.Wait()
	correct := 0
	for _, k := range kinds {
		if k == learn.Correct {
			correct++
		}
	}
	if correct != 1 || f.count(t, "SELECT count(*) FROM solves WHERE user_id = $1", alice) != 1 {
		t.Errorf("the points must be given once: %d correct answers", correct)
	}
}

func TestHintsThroughTheDatabase(t *testing.T) {
	_, svc, alice, bob, _ := learnFixture(t)
	slug := "demo-forgotten-backup"
	pg, _ := svc.Page(ctx, slug, alice)
	if pg.HintCount != 3 || pg.NextHint == 0 || len(pg.Opened) != 0 {
		t.Fatalf("start: %+v", pg)
	}
	first := pg.NextHint
	// A double click and a stale page open one hint, not two.
	for range 3 {
		if err := svc.OpenHint(ctx, alice, slug, first); err != nil {
			t.Fatal(err)
		}
	}
	pg, _ = svc.Page(ctx, slug, alice)
	if len(pg.Opened) != 1 || pg.Opened[0].Number != 1 || pg.NextHint == first {
		t.Fatalf("after the first: %+v", pg)
	}
	// Opened hints stay after "signing in again": it is the same database row.
	if other, _ := svc.Page(ctx, slug, bob); len(other.Opened) != 0 || other.NextHint != first {
		t.Fatalf("hints belong to one person: %+v", other)
	}
	// Skipping ahead is ignored.
	_ = svc.OpenHint(ctx, alice, slug, pg.NextHint+1)
	if pg, _ = svc.Page(ctx, slug, alice); len(pg.Opened) != 1 {
		t.Fatalf("skipped: %+v", pg)
	}
}

func TestPointsAreFrozenAndArchivedQuestionsKeepThem(t *testing.T) {
	f, svc, alice, _, qs := learnFixture(t)
	slug := "demo-forgotten-backup"
	if v, _ := svc.Answer(ctx, alice, slug, qs[0].ID, "/old-shop/"); v.Kind != learn.Correct {
		t.Fatal(v)
	}
	// The value changes later: what was given stays.
	if _, err := f.owner.Exec(ctx, "UPDATE questions SET points = 999 WHERE id = $1", qs[0].ID); err != nil {
		t.Fatal(err)
	}
	if pg, _ := svc.Page(ctx, slug, alice); pg.Earned != 40 {
		t.Fatalf("earned %d, want 40", pg.Earned)
	}
	// Archiving it hides the question and keeps the points.
	if _, err := f.owner.Exec(ctx, "UPDATE questions SET archived_at = now() WHERE id = $1", qs[0].ID); err != nil {
		t.Fatal(err)
	}
	pg, _ := svc.Page(ctx, slug, alice)
	if len(pg.Questions) != 1 || pg.Earned != 40 || pg.Total != 60 {
		t.Fatalf("after archiving: %+v", pg)
	}
	if _, err := svc.Answer(ctx, alice, slug, qs[0].ID, "/old-shop/"); err != learn.ErrNotFound {
		t.Errorf("an archived question accepts no answers: %v", err)
	}
	// A solved question cannot be deleted.
	if _, err := f.owner.Exec(ctx, "DELETE FROM questions WHERE id = $1", qs[0].ID); err == nil {
		t.Error("deleting a solved question must fail")
	}
}

func TestUnpublishedContentIsNotFound(t *testing.T) {
	f, svc, alice, _, qs := learnFixture(t)
	for _, c := range []struct{ name, sql string }{
		{"draft task", "UPDATE tasks SET status = 'draft' WHERE slug = 'demo-forgotten-backup'"},
		{"archived task", "UPDATE tasks SET status = 'archived' WHERE slug = 'demo-forgotten-backup'"},
		{"draft topic", "UPDATE topics SET status = 'draft'"},
	} {
		if _, err := f.owner.Exec(ctx, c.sql); err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if _, err := svc.Page(ctx, "demo-forgotten-backup", 0); err != learn.ErrNotFound {
			t.Errorf("%s: page: %v", c.name, err)
		}
		if _, err := svc.Answer(ctx, alice, "demo-forgotten-backup", qs[0].ID, "/old-shop/"); err != learn.ErrNotFound {
			t.Errorf("%s: answer: %v", c.name, err)
		}
		if _, err := f.owner.Exec(ctx, "UPDATE topics SET status = 'published'; UPDATE tasks SET status = 'published'"); err != nil {
			t.Fatal(err)
		}
	}
	if f.count(t, "SELECT count(*) FROM solves") != 0 {
		t.Error("nothing may be solved on hidden content")
	}
}

func TestAnswersAreNotStoredAsText(t *testing.T) {
	f, _, _, _, _ := learnFixture(t)
	// The answers are values of the HMAC: none of them contains the plain answer.
	var n int
	if err := f.owner.QueryRow(ctx, `SELECT count(*) FROM questions WHERE encode(answer_mac, 'escape') LIKE '%old-shop%'`).Scan(&n); err != nil || n != 0 {
		t.Errorf("a plain answer in the database: %d %v", n, err)
	}
}

func TestCatalogThroughTheDatabase(t *testing.T) {
	f, svc, alice, bob, qs := learnFixture(t)
	slug := "demo-forgotten-backup"
	find := func(c learn.Catalog, s string) learn.CatalogTask {
		for _, it := range c.Items {
			if it.Slug == s {
				return it
			}
		}
		t.Fatalf("%s is not in the catalog: %v", s, c.Items)
		return learn.CatalogTask{}
	}

	c, err := svc.Catalog(ctx, 0, learn.Filter{})
	if err != nil || c.Total != 2 || len(c.Items) != 2 || c.Items[0].Slug != slug || c.Items[1].Slug != "demo-open-directory" {
		t.Fatalf("guest: %+v %v", c, err)
	}
	if first := find(c, slug); first.Points != 100 || first.Questions != 2 || first.Status() != "new" || first.Track != "attack" || first.Difficulty != 2 {
		t.Fatalf("the card: %+v", first)
	}

	if v, _ := svc.Answer(ctx, alice, slug, qs[0].ID, "/old-shop/"); v.Kind != learn.Correct {
		t.Fatal(v)
	}
	c, _ = svc.Catalog(ctx, alice, learn.Filter{})
	if got := find(c, slug); got.Status() != "started" || got.Solved != 1 || got.Earned != 40 {
		t.Fatalf("alice after one answer: %+v", got)
	}
	// The same person sees it in the status filter, another one does not.
	started, _ := svc.Catalog(ctx, alice, learn.Filter{Statuses: []string{"started"}})
	other, _ := svc.Catalog(ctx, bob, learn.Filter{Statuses: []string{"started"}})
	if len(started.Items) != 1 || len(other.Items) != 0 {
		t.Fatalf("started: alice %d, bob %d", len(started.Items), len(other.Items))
	}
	if v, _ := svc.Answer(ctx, alice, slug, qs[1].ID, "BT{demo}"); v.Kind != learn.Correct {
		t.Fatal(v)
	}
	if c, _ = svc.Catalog(ctx, alice, learn.Filter{}); find(c, slug).Status() != "done" {
		t.Fatalf("done: %+v", find(c, slug))
	}

	// Archiving a solved question keeps the points and does not undo "done".
	if _, err := f.owner.Exec(ctx, "UPDATE questions SET archived_at = now() WHERE id = $1", qs[0].ID); err != nil {
		t.Fatal(err)
	}
	c, _ = svc.Catalog(ctx, alice, learn.Filter{})
	if got := find(c, slug); got.Questions != 1 || got.Points != 60 || got.Solved != 1 || got.Earned != 100 || got.Status() != "done" {
		t.Fatalf("after archiving: %+v", got)
	}

	// Hidden content is not listed.
	for _, q := range []string{"UPDATE tasks SET status = 'draft' WHERE slug = 'demo-open-directory'", "UPDATE topics SET status = 'draft'"} {
		if _, err := f.owner.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
		c, _ = svc.Catalog(ctx, 0, learn.Filter{})
		if c.Total == 2 {
			t.Errorf("%s: the catalog must shrink", q)
		}
	}
	if c.Total != 0 {
		t.Errorf("a draft topic hides all of its tasks: %d", c.Total)
	}
}

func TestArticlesAndFilesThroughTheDatabase(t *testing.T) {
	f, svc, alice, _, _ := learnFixture(t)
	slug := "demo-forgotten-backup"

	// The article is linked to the task and lists it back.
	guest, err := svc.Page(ctx, slug, 0)
	if err != nil || len(guest.Articles) != 1 || guest.Articles[0].Slug != "demo-robots-txt" || len(guest.Files) != 0 {
		t.Fatalf("guest page: %+v %v", guest, err)
	}
	user, _ := svc.Page(ctx, slug, alice)
	if len(user.Files) != 1 || user.Files[0].Name != "headers.txt" || user.Files[0].Size == 0 || user.Files[0].Key != "" {
		t.Fatalf("signed-in page: %+v", user.Files)
	}
	art, err := svc.Article(ctx, "demo-robots-txt", alice, "uk")
	if err != nil || art.Article.TopicSlug != "demo-hidden-paths" || art.Article.Track != "attack" || len(art.Tasks) != 1 || art.Tasks[0].Slug != slug || art.Minutes < 1 {
		t.Fatalf("article: %+v %v", art, err)
	}

	// The file is found through its task only, and its bytes are really on disk.
	file, err := svc.File(ctx, slug, user.Files[0].ID)
	if err != nil || !files.ValidKey(file.Key) {
		t.Fatalf("file: %+v %v", file, err)
	}
	if fh, info, err := files.New(f.dataDir).Open(file.Key); err != nil || info.Size() != file.Size {
		t.Fatalf("on disk: %v", err)
	} else {
		fh.Close()
	}
	if _, err := svc.File(ctx, "demo-open-directory", file.ID); err != learn.ErrNotFound {
		t.Errorf("a file asked through another task: %v", err)
	}
	if _, err := svc.File(ctx, slug, file.ID+1000); err != learn.ErrNotFound {
		t.Errorf("a missing file: %v", err)
	}

	// Hidden things disappear.
	for _, c := range []struct{ name, sql string }{
		{"draft task", "UPDATE tasks SET status = 'draft' WHERE slug = 'demo-forgotten-backup'"},
		{"draft topic", "UPDATE topics SET status = 'draft'"},
	} {
		if _, err := f.owner.Exec(ctx, c.sql); err != nil {
			t.Fatal(err)
		}
		if _, err := svc.File(ctx, slug, file.ID); err != learn.ErrNotFound {
			t.Errorf("%s: the file must not be served: %v", c.name, err)
		}
		if _, err := f.owner.Exec(ctx, "UPDATE topics SET status = 'published'; UPDATE tasks SET status = 'published'"); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.owner.Exec(ctx, "UPDATE articles SET status = 'draft'"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Article(ctx, "demo-robots-txt", 0, "uk"); err != learn.ErrNotFound {
		t.Errorf("a draft article: %v", err)
	}
	if pg, _ := svc.Page(ctx, slug, 0); len(pg.Articles) != 0 {
		t.Errorf("a draft article must not be offered: %+v", pg.Articles)
	}
	// A draft topic only hides the topic of an article, not the article.
	if _, err := f.owner.Exec(ctx, "UPDATE articles SET status = 'published'; UPDATE topics SET status = 'draft'"); err != nil {
		t.Fatal(err)
	}
	if art, err = svc.Article(ctx, "demo-robots-txt", 0, "uk"); err != nil || art.Article.TopicSlug != "" || len(art.Tasks) != 0 {
		t.Errorf("article under a draft topic: %+v %v", art, err)
	}
}

func TestSeedDemoRemovesItsFileWhenItFails(t *testing.T) {
	f := newFixture(t)
	// A database that refuses the audit row makes the seeding fail late, after the file was written.
	if _, err := f.owner.Exec(ctx, "ALTER TABLE audit_log ADD CONSTRAINT never CHECK (false)"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.store.SeedDemo(ctx, answerKey, f.dataDir, "cli"); err == nil {
		t.Fatal("the seeding must fail")
	}
	entries, _ := os.ReadDir(filepath.Join(f.dataDir, "files"))
	if len(entries) != 0 {
		t.Errorf("a failed seeding left %d files behind", len(entries))
	}
	if f.count(t, "SELECT count(*) FROM topics") != 0 {
		t.Error("nothing may be stored")
	}
}

func TestTracksAndTopicsThroughTheDatabase(t *testing.T) {
	f, svc, alice, _, _ := learnFixture(t)
	pg, err := svc.Track(ctx, "attack", alice)
	if err != nil || len(pg.Topics) != 1 || pg.Topics[0].Slug != "demo-hidden-paths" || pg.Total != 2 || pg.Done != 0 || pg.Now != "demo-hidden-paths" {
		t.Fatalf("track: %+v %v", pg, err)
	}
	topic := pg.Topics[0]
	if len(topic.Tasks) != 2 || len(topic.Articles) != 1 || topic.Articles[0].Slug != "demo-robots-txt" || topic.Articles[0].Minutes("uk") < 1 {
		t.Fatalf("topic content: %+v", topic)
	}
	if d, err := svc.Track(ctx, "defence", alice); err != nil || len(d.Topics) != 0 {
		t.Errorf("an empty track: %+v %v", d, err)
	}
	if _, err := svc.Track(ctx, "nope", alice); err != learn.ErrNotFound {
		t.Errorf("unknown track: %v", err)
	}
	one, err := svc.Topic(ctx, "demo-hidden-paths", 0)
	if err != nil || !one.Guest || len(one.Topic.Tasks) != 2 {
		t.Fatalf("topic: %+v %v", one, err)
	}

	// Hidden things disappear from the lists.
	if _, err := f.owner.Exec(ctx, "UPDATE articles SET status = 'draft'; UPDATE tasks SET status = 'draft' WHERE slug = 'demo-open-directory'"); err != nil {
		t.Fatal(err)
	}
	if one, _ = svc.Topic(ctx, "demo-hidden-paths", 0); len(one.Topic.Articles) != 0 || len(one.Topic.Tasks) != 1 {
		t.Errorf("drafts must not be listed: %+v", one.Topic)
	}
	if _, err := f.owner.Exec(ctx, "UPDATE topics SET status = 'draft'"); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Topic(ctx, "demo-hidden-paths", 0); err != learn.ErrNotFound {
		t.Errorf("a draft topic: %v", err)
	}
	if pg, _ = svc.Track(ctx, "attack", alice); len(pg.Topics) != 0 {
		t.Errorf("a draft topic is not on the track: %+v", pg.Topics)
	}
}
