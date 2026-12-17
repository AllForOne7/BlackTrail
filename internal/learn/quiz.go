package learn

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// The test at the end of an article. It is written as plain text:
//
//	? The question
//	+ the right option
//	- a wrong option
//	> an explanation, shown after answering
//
// A line that starts with "?" opens the next question; empty lines are ignored.
// The two languages have the same questions and options in the same order, so
// that an answer means the same thing in both.

// Limits of a test.
const (
	MaxQuizQuestions = 30
	minQuizOptions   = 2
	maxQuizOptions   = 6
	maxQuizLine      = 500
)

// PassPercent is the share of right answers that counts a test as passed.
const PassPercent = 80

// Passed reports whether a score counts as passed.
func Passed(correct, total int) bool { return total > 0 && correct*100 >= total*PassPercent }

// QuizQuestion is one question of a test.
type QuizQuestion struct {
	Prompt  string
	Options []string
	Correct int // index into Options
	Note    string
}

// Reasons why a test cannot be read.
const (
	QuizStrayLine = "stray"   // a line outside a question, or without a mark
	QuizEmptyLine = "empty"   // a mark without text
	QuizLongLine  = "long"    // a line over the limit
	QuizOptions   = "options" // too few or too many options
	QuizCorrect   = "correct" // not exactly one right option
	QuizTooMany   = "many"    // too many questions
)

// QuizError tells where a test is wrong.
type QuizError struct {
	Line   int // from 1
	Reason string
}

func (e *QuizError) Error() string { return "line " + strconv.Itoa(e.Line) + ": " + e.Reason }

// ParseQuiz reads a test. An empty text is a test without questions.
func ParseQuiz(src string) ([]QuizQuestion, error) {
	var out []QuizQuestion
	var q *QuizQuestion
	start, right := 0, 0
	closeQuestion := func() error {
		switch {
		case q == nil:
			return nil
		case len(q.Options) < minQuizOptions || len(q.Options) > maxQuizOptions:
			return &QuizError{start, QuizOptions}
		case right != 1:
			return &QuizError{start, QuizCorrect}
		}
		out = append(out, *q)
		return nil
	}
	for i, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		n := i + 1
		mark, text := line[0], strings.TrimSpace(line[1:])
		if mark != '?' && mark != '+' && mark != '-' && mark != '>' || q == nil && mark != '?' {
			return nil, &QuizError{n, QuizStrayLine}
		}
		if text == "" {
			return nil, &QuizError{n, QuizEmptyLine}
		}
		if utf8.RuneCountInString(text) > maxQuizLine {
			return nil, &QuizError{n, QuizLongLine}
		}
		switch mark {
		case '?':
			if err := closeQuestion(); err != nil {
				return nil, err
			}
			if len(out) == MaxQuizQuestions {
				return nil, &QuizError{n, QuizTooMany}
			}
			q, start, right = &QuizQuestion{Prompt: text}, n, 0
		case '+':
			q.Correct = len(q.Options)
			q.Options = append(q.Options, text)
			right++
		case '-':
			q.Options = append(q.Options, text)
		case '>':
			q.Note = strings.TrimSpace(q.Note + " " + text)
		}
	}
	if err := closeQuestion(); err != nil {
		return nil, err
	}
	return out, nil
}

// SameShape reports whether two tests can stand for each other: the same number
// of questions and options, and the same right answers.
func SameShape(a, b []QuizQuestion) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if len(a[i].Options) != len(b[i].Options) || a[i].Correct != b[i].Correct {
			return false
		}
	}
	return true
}

// QuizVersion names the text of a test, so that answers to a test which was
// changed while the page was open are not marked.
func QuizVersion(t Text) string {
	sum := sha256.Sum256([]byte(t.EN + "\x00" + t.UK))
	return hex.EncodeToString(sum[:8])
}

// quiz reads the test in the language of the page. A text that cannot be read
// shows no test; the editor does not let such a text be published.
func quiz(t Text, lang string) (questions []QuizQuestion, fallback bool) {
	src, fallback := t.Pick(lang)
	questions, err := ParseQuiz(src)
	if err != nil {
		return nil, false
	}
	return questions, fallback
}

// QuizRecord is what a person has done with one test.
type QuizRecord struct {
	Correct, Total int // the best time
	Attempts       int
}

// QuizScore is a test that was handed in and marked.
type QuizScore struct {
	UserID, ArticleID int64
	Correct, Total    int
	Wrong             []int // numbers of the questions, from 1
	At                time.Time
}

// What happened to a test that was handed in.
const (
	QuizMarked     = "marked"
	QuizStale      = "stale"      // the test was changed meanwhile
	QuizIncomplete = "incomplete" // a question has no answer
	QuizLimited    = "limited"
)

// QuizOutcome is the answer to a test. Chosen and Right are in the order of the
// questions; a question without an answer has Chosen -1. Right is filled only
// for a test that was passed.
type QuizOutcome struct {
	Kind           string
	Chosen         []int
	Right          []bool
	Correct, Total int
	Passed         bool
	RetryAfter     time.Duration
}

// SubmitQuiz marks the test of a published article and keeps the score.
// answers[i] is the number of the option chosen for question i, or -1.
func (s *Service) SubmitQuiz(ctx context.Context, userID int64, slug, lang, version string, answers []int) (QuizOutcome, error) {
	a, err := s.store.PublishedArticle(ctx, slug)
	if err != nil {
		return QuizOutcome{}, err
	}
	questions, _ := quiz(a.Quiz, lang)
	if userID == 0 || len(questions) == 0 {
		return QuizOutcome{}, ErrNotFound
	}
	if version != QuizVersion(a.Quiz) {
		return QuizOutcome{Kind: QuizStale}, nil
	}
	out := QuizOutcome{Kind: QuizMarked, Total: len(questions), Chosen: make([]int, len(questions)), Right: make([]bool, len(questions))}
	var wrong []int
	for i, q := range questions {
		out.Chosen[i] = -1
		if i < len(answers) && answers[i] >= 0 && answers[i] < len(q.Options) {
			out.Chosen[i] = answers[i]
		} else {
			out.Kind = QuizIncomplete
		}
		if out.Chosen[i] == q.Correct {
			out.Right[i] = true
			out.Correct++
		} else {
			wrong = append(wrong, i+1)
		}
	}
	if out.Kind == QuizIncomplete {
		out.Right, out.Correct = make([]bool, len(questions)), 0
		return out, nil
	}
	who := strconv.FormatInt(userID, 10)
	failKey := who + ":" + strconv.FormatInt(a.ID, 10)
	if blocked, wait := s.quizFails.Blocked(failKey); blocked {
		return QuizOutcome{Kind: QuizLimited, RetryAfter: wait, Chosen: out.Chosen}, nil
	}
	if ok, wait := s.quizzes.Allow(who); !ok {
		return QuizOutcome{Kind: QuizLimited, RetryAfter: wait, Chosen: out.Chosen}, nil
	}
	out.Passed = Passed(out.Correct, out.Total)
	if !out.Passed {
		// Which answers were wrong is told only to somebody who has passed: until
		// then the count is all a try gives away.
		out.Right = nil
		s.quizFails.Spend(failKey)
	}
	// Whoever hands a test in has the article: the report must not show a test
	// without a reading.
	if err := s.store.MarkArticleOpened(ctx, userID, a.ID, s.now()); err != nil {
		return QuizOutcome{}, err
	}
	err = s.store.AddQuizScore(ctx, QuizScore{UserID: userID, ArticleID: a.ID, Correct: out.Correct, Total: out.Total, Wrong: wrong, At: s.now()})
	if err != nil {
		return QuizOutcome{}, err
	}
	return out, nil
}
