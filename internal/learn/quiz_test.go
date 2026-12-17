package learn

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

const twoQuestions = "? One\r\n+ yes\r\n- no\r\n> because\r\n\r\n? Two\n- a\n- b\n+ c\n"

func TestParseQuiz(t *testing.T) {
	q, err := ParseQuiz(twoQuestions)
	if err != nil || len(q) != 2 || q[0].Prompt != "One" || q[0].Correct != 0 || q[0].Note != "because" ||
		q[1].Correct != 2 || len(q[1].Options) != 3 || q[1].Options[2] != "c" {
		t.Fatalf("%+v %v", q, err)
	}
	if q, err := ParseQuiz(" \n\n"); err != nil || len(q) != 0 {
		t.Fatalf("empty: %+v %v", q, err)
	}
	for _, c := range []struct {
		src, reason string
		line        int
	}{
		{"+ early\n", QuizStrayLine, 1},
		{"? q\n+ a\n- b\nplain", QuizStrayLine, 4},
		{"? q\n+\n- b", QuizEmptyLine, 2},
		{"? q\n+ a", QuizOptions, 1},
		{"? q\n- a\n- b", QuizCorrect, 1},
		{"? q\n+ a\n+ b", QuizCorrect, 1},
		{"? q\n+ a\n- b\n? r\n- a\n- b", QuizCorrect, 4},
		{"? " + strings.Repeat("я", 501), QuizLongLine, 1},
		{strings.Repeat("? q\n+ a\n- b\n", MaxQuizQuestions+1), QuizTooMany, 3*MaxQuizQuestions + 1},
	} {
		var qe *QuizError
		if _, err := ParseQuiz(c.src); !errors.As(err, &qe) || qe.Reason != c.reason || qe.Line != c.line {
			t.Errorf("%.20q: %v, want %s at line %d", c.src, err, c.reason, c.line)
		}
	}
}

func TestPassedNeedsEightyPercent(t *testing.T) {
	for _, c := range []struct {
		correct, total int
		want           bool
	}{{4, 5, true}, {5, 6, true}, {4, 6, false}, {0, 0, false}, {6, 6, true}} {
		if got := Passed(c.correct, c.total); got != c.want {
			t.Errorf("%d of %d: %v", c.correct, c.total, got)
		}
	}
}

type quizStore struct {
	articleStore
	scores []QuizScore
	opened []int64
}

func (q *quizStore) MarkArticleOpened(_ context.Context, _, article int64, _ time.Time) error {
	q.opened = append(q.opened, article)
	return nil
}

func (q *quizStore) AddQuizScore(_ context.Context, s QuizScore) error {
	q.scores = append(q.scores, s)
	return nil
}

func TestSubmitQuiz(t *testing.T) {
	now := time.Now()
	text := Text{UK: twoQuestions}
	st := &quizStore{articleStore: articleStore{article: Article{ID: 5, Slug: "a", Quiz: text}}}
	s := newSvc(&fakeStore{}, &now)
	s.store = st
	ctx, v := context.Background(), QuizVersion(text)

	out, err := s.SubmitQuiz(ctx, 7, "a", "uk", v, []int{0, 1})
	if err != nil || out.Kind != QuizMarked || out.Correct != 1 || out.Total != 2 || out.Passed {
		t.Fatalf("%+v %v", out, err)
	}
	if out.Right != nil {
		t.Fatalf("a failed test told which answers were right: %+v", out.Right)
	}
	if len(st.opened) != 1 || st.opened[0] != 5 {
		t.Errorf("a test handed in must leave the article opened: %v", st.opened)
	}
	if len(st.scores) != 1 || st.scores[0].UserID != 7 || st.scores[0].ArticleID != 5 || len(st.scores[0].Wrong) != 1 || st.scores[0].Wrong[0] != 2 {
		t.Fatalf("kept: %+v", st.scores)
	}
	// Neither a missing answer, an impossible one nor an old version is kept.
	for name, c := range map[string]struct {
		version string
		answers []int
		kind    string
	}{
		"missing":    {v, []int{0}, QuizIncomplete},
		"impossible": {v, []int{0, 9}, QuizIncomplete},
		"stale":      {"old", []int{0, 2}, QuizStale},
	} {
		if out, err := s.SubmitQuiz(ctx, 7, "a", "uk", c.version, c.answers); err != nil || out.Kind != c.kind || out.Correct != 0 {
			t.Errorf("%s: %+v %v", name, out, err)
		}
	}
	if len(st.scores) != 1 {
		t.Fatalf("kept after refusals: %d", len(st.scores))
	}
	// A passed test is reviewed: the marks are given.
	if out, _ := s.SubmitQuiz(ctx, 8, "a", "uk", v, []int{0, 2}); !out.Passed || len(out.Right) != 2 || !out.Right[0] || !out.Right[1] {
		t.Fatalf("a passed test must be reviewed: %+v", out)
	}
	// An article without a test, and a guest.
	if _, err := s.SubmitQuiz(ctx, 0, "a", "uk", v, []int{0, 2}); !errors.Is(err, ErrNotFound) {
		t.Errorf("guest: %v", err)
	}
	st.article.Quiz = Text{}
	if _, err := s.SubmitQuiz(ctx, 7, "a", "uk", v, nil); !errors.Is(err, ErrNotFound) {
		t.Errorf("no test: %v", err)
	}
}

// With only the count to go on, trying one answer after another would find the
// right ones. A few failures are free, then a try comes once a minute; somebody
// else, another article, and a passed test are not slowed down.
func TestFailedTriesAreSlowedDown(t *testing.T) {
	now := time.Now()
	st := &quizStore{articleStore: articleStore{article: Article{ID: 5, Slug: "a", Quiz: Text{UK: twoQuestions}}}}
	s := newSvc(&fakeStore{}, &now)
	s.store = st
	ctx, v := context.Background(), QuizVersion(st.article.Quiz)
	wrong, right := []int{1, 0}, []int{0, 2}

	for i := range 3 {
		if out, _ := s.SubmitQuiz(ctx, 7, "a", "uk", v, wrong); out.Kind != QuizMarked {
			t.Fatalf("failure %d: %+v", i+1, out)
		}
	}
	out, _ := s.SubmitQuiz(ctx, 7, "a", "uk", v, right)
	if out.Kind != QuizLimited || out.RetryAfter <= 0 || out.RetryAfter > time.Minute+time.Second {
		t.Fatalf("the fourth try came at once: %+v", out)
	}
	if len(st.scores) != 3 {
		t.Fatalf("a refused try was kept: %d", len(st.scores))
	}
	if out, _ := s.SubmitQuiz(ctx, 8, "a", "uk", v, wrong); out.Kind != QuizMarked {
		t.Errorf("another person was slowed down: %+v", out)
	}
	now = now.Add(61 * time.Second)
	if out, _ := s.SubmitQuiz(ctx, 7, "a", "uk", v, right); out.Kind != QuizMarked || !out.Passed {
		t.Errorf("after a minute: %+v", out)
	}
}

func TestSubmitQuizIsLimited(t *testing.T) {
	now := time.Now()
	st := &quizStore{articleStore: articleStore{article: Article{ID: 5, Slug: "a", Quiz: Text{UK: twoQuestions}}}}
	s := newSvc(&fakeStore{}, &now)
	s.store = st
	var last QuizOutcome
	for range 25 {
		last, _ = s.SubmitQuiz(context.Background(), 7, "a", "uk", QuizVersion(st.article.Quiz), []int{0, 2})
	}
	if last.Kind != QuizLimited || last.RetryAfter <= 0 || len(st.scores) != 20 {
		t.Fatalf("%+v, kept %d", last, len(st.scores))
	}
}
