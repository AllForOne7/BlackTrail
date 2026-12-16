package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

var zero time.Time

type editorFixture struct {
	*fixture
	svc          *editor.Service
	admin, iryna editor.Actor
	olena        editor.Actor
}

func newEditorFixture(t *testing.T) *editorFixture {
	t.Helper()
	f := newFixture(t)
	person := func(handle, role string) editor.Actor {
		if _, err := f.svc.CreateStaff(ctx, handle, role, "test"); err != nil {
			t.Fatal(err)
		}
		return editor.Actor{ID: int64(f.count(t, "SELECT id FROM users WHERE handle = $1", handle)), Handle: handle, Role: role}
	}
	return &editorFixture{
		fixture: f,
		svc:     editor.NewService(editor.Options{Store: store.NewEditorStore(f.store), Key: answerKey}),
		admin:   person("boss", "admin"), iryna: person("iryna", "author"), olena: person("olena", "author"),
	}
}

func mustProblem(t *testing.T, err error, field string) {
	t.Helper()
	var ve *editor.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("want a validation error on %q, got %v", field, err)
	}
	if ve.Fields[field] == "" {
		t.Fatalf("no problem on %q: %v", field, ve.Fields)
	}
}

func TestEditorTopicsThroughTheDatabase(t *testing.T) {
	f := newEditorFixture(t)
	a, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{Track: "attack", Title: learn.Text{UK: "Приховані шляхи"}}, zero)
	if err != nil || a.Slug != "prykhovani-shliakhy" || a.Status != "draft" || a.AuthorID != f.iryna.ID {
		t.Fatalf("create: %+v %v", a, err)
	}
	b, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{Track: "attack", Title: learn.Text{EN: "Cookies"}}, zero)
	if err != nil || b.Position <= a.Position {
		t.Fatalf("second: %+v %v", b, err)
	}
	// Another author neither sees nor changes it, and the answer is the same as for a missing one.
	if _, err := f.svc.Topic(ctx, f.olena, a.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign topic: %v", err)
	}
	if _, err := f.svc.SaveTopic(ctx, f.olena, editor.Topic{ID: a.ID, Track: "attack", Slug: a.Slug, Title: learn.Text{UK: "x"}}, a.UpdatedAt); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign save: %v", err)
	}
	list, _ := f.svc.Topics(ctx, f.olena)
	if len(list) != 0 {
		t.Errorf("olena sees %d topics", len(list))
	}
	if list, _ = f.svc.Topics(ctx, f.admin); len(list) != 2 {
		t.Errorf("admin sees %d topics", len(list))
	}

	// A published topic needs a title, and the old form cannot overwrite a newer save.
	_, err = f.svc.SaveTopic(ctx, f.iryna, editor.Topic{ID: b.ID, Track: "attack", Slug: b.Slug, Status: "published"}, b.UpdatedAt)
	mustProblem(t, err, "title")
	b2, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{ID: b.ID, Track: "attack", Slug: b.Slug, Status: "published", Title: learn.Text{EN: "Cookies and sessions"}}, b.UpdatedAt)
	if err != nil || b2.Status != "published" {
		t.Fatalf("publish: %+v %v", b2, err)
	}
	if _, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{ID: b.ID, Track: "attack", Slug: "other", Title: learn.Text{EN: "Late"}}, b.UpdatedAt); !errors.Is(err, editor.ErrConflict) {
		t.Errorf("stale form: %v", err)
	}
	// The address of a published topic does not change.
	b3, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{ID: b.ID, Track: "defence", Slug: "renamed", Status: "published", Title: learn.Text{EN: "Cookies"}}, b2.UpdatedAt)
	if err != nil || b3.Slug != b.Slug || b3.Track != "attack" {
		t.Fatalf("fixed address: %+v %v", b3, err)
	}

	// Moving swaps places inside the track and logs it; the first one cannot go up.
	if err := f.svc.MoveTopic(ctx, f.iryna, b.ID, -1); err != nil {
		t.Fatal(err)
	}
	list, _ = f.svc.Topics(ctx, f.iryna)
	if len(list) != 2 || list[0].ID != b.ID {
		t.Errorf("order after move: %+v", list)
	}
	if err := f.svc.MoveTopic(ctx, f.iryna, b.ID, -1); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.MoveTopic(ctx, f.olena, b.ID, 1); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign move: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action LIKE 'topic.%' AND actor_handle = 'iryna'"); n < 5 {
		t.Errorf("audit entries: %d", n)
	}
	if _, err := f.svc.SaveTopic(ctx, f.iryna, editor.Topic{Track: "attack", Slug: b.Slug, Title: learn.Text{EN: "Clash"}}, zero); err == nil {
		t.Error("a taken address must be refused")
	} else {
		mustProblem(t, err, "slug")
	}
}

// formOf is what a browser sends back for a loaded task: the row numbers and the
// texts, but nothing about answers or solves.
func formOf(t editor.Task) editor.Task {
	qs := make([]editor.Question, len(t.Questions))
	for i, q := range t.Questions {
		q.HasAnswer, q.Solves = false, 0
		qs[i] = q
	}
	t.Questions = qs
	return t
}

func TestEditorTaskLifecycleThroughTheDatabase(t *testing.T) {
	f := newEditorFixture(t)
	topic, _ := f.svc.SaveTopic(ctx, f.admin, editor.Topic{Track: "attack", Status: "published", Title: learn.Text{UK: "Тема"}}, zero)

	draft := editor.Task{
		TopicID: topic.ID, Difficulty: 2, Title: learn.Text{UK: "Перше завдання"}, Body: learn.Text{UK: "Умова"},
		Questions: []editor.Question{{Prompt: learn.Text{UK: "Скільки?"}, Points: 10, NewAnswer: "42"}, {Prompt: learn.Text{UK: "Без відповіді"}, Points: 5}},
		Hints:     []editor.Hint{{Text: learn.Text{UK: "Подумайте"}}},
	}
	tk, err := f.svc.SaveTask(ctx, f.iryna, draft, zero, editor.ActSave)
	if err != nil || tk.Status != "draft" || tk.Slug != "pershe-zavdannia" || len(tk.Questions) != 2 || len(tk.Hints) != 1 {
		t.Fatalf("create: %+v %v", tk, err)
	}
	if !tk.Questions[0].HasAnswer || tk.Questions[1].HasAnswer || tk.Questions[0].NewAnswer != "" {
		t.Errorf("answers must be reported as present or absent, never as text: %+v", tk.Questions)
	}
	if _, err := f.svc.Task(ctx, f.olena, tk.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("foreign task: %v", err)
	}
	// An administrator reads a stored answer; its author does not, and neither gets the stored bytes.
	if seen, err := f.svc.Task(ctx, f.admin, tk.ID); err != nil || seen.Questions[0].Answer != "42" || seen.Questions[1].Answer != "" || seen.Questions[0].Sealed != nil {
		t.Errorf("administrator: %+v %v", seen.Questions, err)
	}
	if own, err := f.svc.Task(ctx, f.iryna, tk.ID); err != nil || own.Questions[0].Answer != "" || own.Questions[0].Sealed != nil {
		t.Errorf("author: %+v %v", own.Questions, err)
	}
	if tk.Questions[0].Answer != "" || tk.Questions[0].Sealed != nil {
		t.Errorf("saving gave the author the answer back: %+v", tk.Questions[0])
	}
	if f.count(t, "SELECT count(*) FROM questions WHERE answer_sealed IS NOT NULL AND position(convert_to('42', 'UTF8') IN answer_sealed) = 0") != 1 {
		t.Error("the answer must be stored encrypted")
	}

	// Publishing needs an answer for every question.
	if _, err := f.svc.SaveTask(ctx, f.iryna, formOf(tk), tk.UpdatedAt, editor.ActPublish); err == nil {
		t.Fatal("a question without an answer must stop publishing")
	} else {
		mustProblem(t, err, "q.1.answer")
	}
	tk.Questions[1].NewAnswer = "BT{flag}"
	pub, err := f.svc.SaveTask(ctx, f.iryna, formOf(tk), tk.UpdatedAt, editor.ActPublish)
	if err != nil || pub.Status != "published" {
		t.Fatalf("publish: %+v %v", pub, err)
	}
	// The stored value is an HMAC that the answer service accepts, and no text of the answer is anywhere.
	_, stu, err := f.fixture.svc.Register(ctx, addr, "stud", pw, "", true)
	if err != nil {
		t.Fatal(err)
	}
	student := stu.ID
	lsvc := learn.NewService(learn.Options{Store: f.store, Key: answerKey})
	if v, err := lsvc.Answer(ctx, student, pub.Slug, pub.Questions[0].ID, " 42 "); err != nil || v.Kind != learn.Correct || v.Points != 10 {
		t.Fatalf("the author's answer must work: %+v %v", v, err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE details::text LIKE '%42%' OR details::text LIKE '%BT{flag}%'"); n != 0 {
		t.Error("the audit log must not hold answers")
	}

	// Changing a published task applies at once but must keep it publishable.
	broken := pub
	broken.Body = learn.Text{}
	if _, err := f.svc.SaveTask(ctx, f.iryna, broken, pub.UpdatedAt, editor.ActSave); err == nil {
		t.Error("a published task cannot lose its condition")
	} else {
		mustProblem(t, err, "body")
	}
	// Removing a solved question hides it and keeps the points; an unsolved one is deleted.
	next := pub
	next.Questions = []editor.Question{pub.Questions[0], pub.Questions[1]}
	next.Questions[0].Remove, next.Questions[1].Remove = true, true
	next.Questions = append(next.Questions, editor.Question{Prompt: learn.Text{UK: "Нове"}, Points: 7, NewAnswer: "x"})
	got, err := f.svc.SaveTask(ctx, f.iryna, next, pub.UpdatedAt, editor.ActSave)
	if err != nil || len(got.Questions) != 1 || got.Questions[0].Points != 7 {
		t.Fatalf("remove: %+v %v", got, err)
	}
	if f.count(t, "SELECT count(*) FROM questions WHERE task_id = $1 AND archived_at IS NOT NULL", pub.ID) != 1 ||
		f.count(t, "SELECT count(*) FROM questions WHERE task_id = $1", pub.ID) != 2 {
		t.Error("the solved question must be archived, the unsolved one deleted")
	}
	if f.count(t, "SELECT count(*) FROM solves WHERE user_id = $1", student) != 1 {
		t.Error("the solve must stay")
	}
	// A question id of another task is refused.
	other, _ := f.svc.SaveTask(ctx, f.admin, editor.Task{TopicID: topic.ID, Difficulty: 1, Title: learn.Text{UK: "Інше"}, Questions: []editor.Question{{Prompt: learn.Text{UK: "q"}, Points: 1}}}, zero, editor.ActSave)
	hijack := got
	hijack.Questions = []editor.Question{{ID: other.Questions[0].ID, Prompt: learn.Text{UK: "q"}, Points: 1, NewAnswer: "z"}}
	if _, err := f.svc.SaveTask(ctx, f.iryna, hijack, got.UpdatedAt, editor.ActSave); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("a question of another task: %v", err)
	}

	// Unpublish, archive, restore; the form of a moment ago is stale after each.
	un, err := f.svc.SaveTask(ctx, f.iryna, got, got.UpdatedAt, editor.ActUnpublish)
	if err != nil || un.Status != "draft" {
		t.Fatalf("unpublish: %+v %v", un, err)
	}
	if _, err := f.svc.SaveTask(ctx, f.iryna, got, got.UpdatedAt, editor.ActArchive); !errors.Is(err, editor.ErrConflict) {
		t.Errorf("stale form: %v", err)
	}
	ar, err := f.svc.SaveTask(ctx, f.iryna, un, un.UpdatedAt, editor.ActArchive)
	if err != nil || ar.Status != "archived" {
		t.Fatalf("archive: %+v %v", ar, err)
	}
	if _, err := f.svc.SaveTask(ctx, f.iryna, ar, ar.UpdatedAt, editor.ActSave); err == nil {
		t.Error("an archived task is read-only")
	}
	if re, err := f.svc.SaveTask(ctx, f.iryna, ar, ar.UpdatedAt, editor.ActRestore); err != nil || re.Status != "draft" {
		t.Fatalf("restore: %+v %v", re, err)
	}
	// A task with solves cannot be deleted; a clean draft can.
	cur, _ := f.svc.Task(ctx, f.iryna, pub.ID)
	if _, err := f.svc.SaveTask(ctx, f.iryna, cur, cur.UpdatedAt, editor.ActDelete); !errors.Is(err, editor.ErrBusy) {
		t.Errorf("delete with solves: %v", err)
	}
	clean, _ := f.svc.SaveTask(ctx, f.iryna, editor.Task{TopicID: topic.ID, Difficulty: 1, Title: learn.Text{UK: "Чернетка"}}, zero, editor.ActSave)
	if _, err := f.svc.SaveTask(ctx, f.iryna, clean, clean.UpdatedAt, editor.ActDelete); err != nil {
		t.Errorf("delete: %v", err)
	}
	if _, err := f.svc.Task(ctx, f.iryna, clean.ID); !errors.Is(err, editor.ErrNotFound) {
		t.Errorf("deleted task: %v", err)
	}

	// Lists: authors see their own, admins everything, filters work.
	l, err := f.svc.Tasks(ctx, f.iryna, editor.TaskFilter{})
	if err != nil || l.Total != 1 {
		t.Fatalf("author list: %+v %v", l, err)
	}
	if l, _ = f.svc.Tasks(ctx, f.admin, editor.TaskFilter{}); l.Total != 2 {
		t.Errorf("admin list: %d", l.Total)
	}
	if l, _ = f.svc.Tasks(ctx, f.admin, editor.TaskFilter{Query: "Інше", Status: "draft", Author: "boss"}); l.Total != 1 {
		t.Errorf("filtered list: %d", l.Total)
	}
	if l, _ = f.svc.Tasks(ctx, f.admin, editor.TaskFilter{Query: "100%"}); l.Total != 0 {
		t.Errorf("a percent sign must be literal: %d", l.Total)
	}
	if l, _ = f.svc.Tasks(ctx, f.iryna, editor.TaskFilter{Author: "boss"}); l.Total != 1 {
		t.Errorf("an author cannot widen the list with a filter: %d", l.Total)
	}
	if !strings.Contains(l.Rows[0].Slug, "pershe") {
		t.Errorf("row: %+v", l.Rows[0])
	}

	// The first page counts.
	ov, err := f.svc.Overview(ctx, f.admin)
	if err != nil || ov.TopicsPublished != 1 || ov.TasksDraft != 2 {
		t.Errorf("overview: %+v %v", ov, err)
	}
}
