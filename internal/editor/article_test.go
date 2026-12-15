package editor

import (
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func okArticle() Article {
	return Article{Slug: "a-b", Status: Published, Title: learn.Text{UK: "T"}, Body: learn.Text{UK: "B"}}
}

func TestValidateArticle(t *testing.T) {
	topics := []Topic{{ID: 1}}
	tasks := []TaskRef{{ID: 10}, {ID: 11}}
	if p := validateArticle(okArticle(), topics, tasks, Article{}); len(p) != 0 {
		t.Fatalf("a good article: %v", p)
	}
	cases := map[string]func(*Article){
		"title": func(a *Article) { a.Title = learn.Text{} },
		"body":  func(a *Article) { a.Body = learn.Text{} },
		"topic": func(a *Article) { a.TopicID = 2 },
		"slug":  func(a *Article) { a.Slug = "Bad Slug" },
		"links": func(a *Article) { a.Tasks = []TaskRef{{ID: 99}} },
	}
	for field, mutate := range cases {
		a := okArticle()
		mutate(&a)
		if p := validateArticle(a, topics, tasks, Article{}); p[field] == "" {
			t.Errorf("%s: no problem reported: %v", field, p)
		}
	}
	long := okArticle()
	long.Body = learn.Text{UK: strings.Repeat("я", maxBodyRunes+1)}
	if p := validateArticle(long, topics, tasks, Article{}); p["body"] != "ed.err.long" {
		t.Errorf("a huge body: %v", p)
	}
	many := okArticle()
	for i := 0; i <= MaxLinks; i++ {
		many.Tasks = append(many.Tasks, TaskRef{ID: int64(10 + i%2)})
	}
	if p := validateArticle(many, topics, tasks, Article{}); p["links"] != "ed.err.manylinks" {
		t.Errorf("too many links: %v", p)
	}
	dup := okArticle()
	dup.Tasks = []TaskRef{{ID: 10}, {ID: 10}}
	if p := validateArticle(dup, topics, tasks, Article{}); p["links"] == "" {
		t.Error("the same task twice must be refused")
	}

	// An article may have no topic, even published; a draft may lack title and text.
	free := okArticle()
	if p := validateArticle(free, nil, nil, Article{}); len(p) != 0 {
		t.Errorf("no topic: %v", p)
	}
	draft := Article{Slug: "x", Status: Draft}
	if p := validateArticle(draft, nil, nil, Article{}); len(p) != 0 {
		t.Errorf("an empty draft: %v", p)
	}
	// A topic or link made before stays valid when the editor could not choose it now.
	old := Article{TopicID: 9, Tasks: []TaskRef{{ID: 50}}}
	kept := okArticle()
	kept.TopicID, kept.Tasks = 9, []TaskRef{{ID: 50}}
	if p := validateArticle(kept, topics, tasks, old); len(p) != 0 {
		t.Errorf("old topic and link: %v", p)
	}
}

func TestArticleChecklist(t *testing.T) {
	for _, line := range ArticleChecklist(okArticle()) {
		if !line.OK && !line.Warn {
			t.Errorf("%s should pass for a good article", line.Key)
		}
	}
	got := map[string]bool{}
	for _, line := range ArticleChecklist(Article{}) {
		got[line.Key] = line.OK
	}
	if got["ed.check.title"] || got["ed.acheck.body"] {
		t.Errorf("checklist of an empty article: %v", got)
	}
}
