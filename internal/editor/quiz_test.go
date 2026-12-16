package editor

import (
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func TestPublishingChecksTheTest(t *testing.T) {
	article := func(status, uk, en string) Article {
		return Article{Slug: "a", Status: status, Title: learn.Text{UK: "Т"}, Body: learn.Text{UK: "т"}, Quiz: learn.Text{UK: uk, EN: en}}
	}
	good, other := "? q\n+ a\n- b", "? q\n- a\n+ b"
	for name, c := range map[string]struct {
		art  Article
		want string
	}{
		"no test":            {article(Published, "", ""), ""},
		"one language":       {article(Published, good, ""), ""},
		"both":               {article(Published, good, good), ""},
		"unfinished draft":   {article(Draft, "? q", ""), ""},
		"unfinished":         {article(Published, "? q", ""), "ed.err.quiz"},
		"different answers":  {article(Published, good, other), "ed.err.quizshape"},
		"too long for draft": {article(Draft, string(make([]byte, maxQuizRunes+1)), ""), "ed.err.long"},
	} {
		if got := validateArticle(c.art, nil, nil, Article{})["quiz"]; got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}
