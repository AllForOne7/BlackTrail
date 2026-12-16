package editor

import (
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func TestSlugify(t *testing.T) {
	for in, want := range map[string]string{
		"Приховані шляхи":             "prykhovani-shliakhy",
		"The forgotten backup":        "the-forgotten-backup",
		"  SQL-ін’єкції!  ":           "sql-iniektsii",
		"Cookie та сесії (частина 2)": "cookie-ta-sesii-chastyna-2",
		"!!!":  "item",
		"Щука": "shchuka",
	} {
		if got := Slugify(in); got != want {
			t.Errorf("Slugify(%q) = %q, want %q", in, got, want)
		}
	}
	long := Slugify(strings.Repeat("слово ", 40))
	if len(long) > 80 || strings.HasSuffix(long, "-") || !slugRE.MatchString(long) {
		t.Errorf("a long title gives %q", long)
	}
}

func TestActorMay(t *testing.T) {
	author, admin := Actor{ID: 5, Role: "author"}, Actor{ID: 1, Role: "admin"}
	if !author.May(5) || author.May(6) || author.May(0) {
		t.Error("an author changes only their own, and nobody's content is not theirs")
	}
	if !admin.May(6) || !admin.May(0) {
		t.Error("an admin changes anything")
	}
}

func okTask() Task {
	return Task{TopicID: 1, Slug: "a-b", Difficulty: 2, Status: Published, Title: learn.Text{UK: "T"}, Body: learn.Text{UK: "B"},
		Questions: []Question{{Prompt: learn.Text{UK: "Q"}, Points: 5, HasAnswer: true}}}
}

func TestValidateTask(t *testing.T) {
	topics := []Topic{{ID: 1}}
	if p := validateTask(okTask(), topics, Task{}); len(p) != 0 {
		t.Fatalf("a good task: %v", p)
	}
	cases := map[string]func(*Task){
		"title":       func(t *Task) { t.Title = learn.Text{} },
		"body":        func(t *Task) { t.Body = learn.Text{} },
		"topic":       func(t *Task) { t.TopicID = 2 },
		"q.0.answer":  func(t *Task) { t.Questions[0].HasAnswer = false },
		"q.0.points":  func(t *Task) { t.Questions[0].Points = 0 },
		"q.0.prompt":  func(t *Task) { t.Questions[0].Prompt = learn.Text{} },
		"summary":     func(t *Task) { t.Summary = learn.Text{UK: "a\nb"} },
		"slug":        func(t *Task) { t.Slug = "Bad Slug" },
		"difficulty":  func(t *Task) { t.Difficulty = 4 },
		"q.0.answer ": func(t *Task) { t.Questions[0].HasAnswer, t.Questions[0].NewAnswer = false, strings.Repeat("x", 600) },
	}
	for field, mutate := range cases {
		task := okTask()
		mutate(&task)
		if p := validateTask(task, topics, Task{}); p[strings.TrimSpace(field)] == "" {
			t.Errorf("%s: no problem reported: %v", field, p)
		}
	}
	// Questions are optional: a task without them can be published.
	reading := okTask()
	reading.Questions = nil
	if p := validateTask(reading, topics, Task{}); len(p) != 0 {
		t.Errorf("a task without questions: %v", p)
	}
	// A draft may be saved unfinished, but not with a wrong number.
	draft := Task{Slug: "a", Difficulty: 1, Status: Draft, Questions: []Question{{Prompt: learn.Text{UK: "Q"}, Points: 3}}}
	if p := validateTask(draft, topics, Task{}); len(p) != 0 {
		t.Errorf("an unfinished draft: %v", p)
	}
	// A topic that was already the task's stays valid even if the editor may not choose it now.
	task := okTask()
	task.TopicID = 9
	if p := validateTask(task, topics, Task{TopicID: 9}); p["topic"] != "" {
		t.Errorf("the old topic: %v", p)
	}
	// A removed question needs no answer.
	task = okTask()
	task.Questions = append(task.Questions, Question{ID: 3, Remove: true})
	if p := validateTask(task, topics, Task{}); len(p) != 0 {
		t.Errorf("removed question: %v", p)
	}
}

func TestChecklist(t *testing.T) {
	c := Checklist(okTask())
	for _, line := range c {
		if !line.OK && !line.Warn {
			t.Errorf("%s should pass for a good task", line.Key)
		}
	}
	bad := Task{Questions: []Question{{Points: 1}, {Points: 1, HasAnswer: true}}}
	got := map[string]bool{}
	for _, line := range Checklist(bad) {
		got[line.Key] = line.OK
	}
	if got["ed.check.topic"] || got["ed.check.title"] || got["ed.check.answers"] || !got["ed.check.questions"] {
		t.Errorf("checklist of a bare task: %v", got)
	}
	// A new answer typed now counts, like a stored one.
	bad.Questions[0].NewAnswer = "x"
	for _, line := range Checklist(bad) {
		if line.Key == "ed.check.answers" && !line.OK {
			t.Error("a typed answer must count")
		}
	}
}
