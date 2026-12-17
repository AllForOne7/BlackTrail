// Package learn holds the rules of tasks: what a visitor may see, how an answer
// is checked, and when points are given. It knows nothing about HTTP or SQL.
package learn

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"errors"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"

	"github.com/AllForOne7/BlackTrail/internal/ratelimit"
)

// ErrNotFound is returned for a task or question that does not exist or is not
// published. Both look the same to the visitor.
var ErrNotFound = errors.New("not found")

// MaxAnswerLen is the longest answer that is checked, in bytes. A flag is short;
// the limit keeps hashing cheap.
const MaxAnswerLen = 512

// Text is a value in both languages. Either side may be empty.
type Text struct{ EN, UK string }

// Pick returns the text for lang. When it is empty, the other language is
// returned and fallback is true, so the page can mark it.
func (t Text) Pick(lang string) (text string, fallback bool) {
	first, second := t.UK, t.EN
	if lang == "en" {
		first, second = t.EN, t.UK
	}
	if strings.TrimSpace(first) != "" {
		return first, false
	}
	return second, strings.TrimSpace(second) != ""
}

// Task is a published task with the fields of its topic.
type Task struct {
	ID         int64
	Slug       string
	Position   int
	Difficulty int
	Title      Text
	Body       Text
	Steps      Text
	Connection string
	TopicID    int64
	TopicSlug  string
	Track      string
	TopicTitle Text
}

// Question is a question that accepts answers. The answer itself is not here.
type Question struct {
	ID         int64
	Prompt     Text
	Points     int
	FormatHint string
}

// Hint is one hint of a task, in order.
type Hint struct {
	ID   int64
	Text Text
}

// Solved is a question a person has answered.
type Solved struct {
	QuestionID int64
	Points     int
	At         time.Time
}

// Link points to a neighbouring task.
type Link struct {
	Slug  string
	Title Text
}

// Check is what the store knows about a question that is being answered.
type Check struct {
	QuestionID int64
	TaskID     int64
	TaskSlug   string
	Mac        []byte // nil when the question has no answer yet
}

// Store is what the rules need from the database.
type Store interface {
	// PublishedTask returns a published task of a published topic.
	PublishedTask(ctx context.Context, slug string) (Task, error)
	ActiveQuestions(ctx context.Context, taskID int64) ([]Question, error)
	Hints(ctx context.Context, taskID int64) ([]Hint, error)
	Solves(ctx context.Context, userID, taskID int64) ([]Solved, error)
	RevealedHints(ctx context.Context, userID, taskID int64) ([]int64, error)
	Neighbours(ctx context.Context, t Task) (prev, next *Link, err error)
	// QuestionForCheck returns an active question of a published task.
	QuestionForCheck(ctx context.Context, questionID int64) (Check, error)
	// RecordSolve stores the solve with the value the question has now. inserted is
	// false when the person had solved it already.
	RecordSolve(ctx context.Context, userID, questionID int64, at time.Time) (points int, inserted bool, err error)
	RecordAttempt(ctx context.Context, userID, questionID int64, at time.Time) error
	// RevealHint stores that the person has seen the hint. Doing it twice is fine.
	RevealHint(ctx context.Context, userID, hintID int64, at time.Time) error
	// Catalog lists every published task of a published topic in the order of the
	// path, with the counts of the person (zeros for userID 0).
	Catalog(ctx context.Context, userID int64) ([]CatalogTask, error)
	TaskFiles(ctx context.Context, taskID int64) ([]File, error)
	// FileForDownload returns a file of a published task, or ErrNotFound.
	FileForDownload(ctx context.Context, slug string, fileID int64) (File, error)
	// ArticleImageForView returns a picture of a published article, or ErrNotFound.
	ArticleImageForView(ctx context.Context, slug string, imageID int64) (Image, error)
	// TaskArticles returns the published articles a task asks to read first, with
	// their texts (for the reading time).
	TaskArticles(ctx context.Context, taskID int64) ([]Article, error)
	PublishedArticle(ctx context.Context, slug string) (Article, error)
	ArticleTaskSlugs(ctx context.Context, articleID int64) ([]string, error)
	// MarkArticleOpened remembers that the person has opened the article.
	MarkArticleOpened(ctx context.Context, userID, articleID int64, at time.Time) error
	// QuizRecord returns what the person has done with the test of an article;
	// Attempts is 0 when they have not handed it in.
	QuizRecord(ctx context.Context, userID, articleID int64) (QuizRecord, error)
	AddQuizScore(ctx context.Context, score QuizScore) error
	// ArticleList returns every published article, in the order of its topic,
	// with what the person has done with it (nothing for userID 0).
	ArticleList(ctx context.Context, userID int64) ([]ListedArticle, error)
	// Topics returns every published topic, in the order of its track, without tasks.
	Topics(ctx context.Context) ([]Topic, error)
	// TopicArticles returns the published articles of published topics, in order.
	TopicArticles(ctx context.Context) ([]TopicArticle, error)
	// Leaderboard returns the best active students by points, at most limit; Rank is
	// left for the service to fill in.
	Leaderboard(ctx context.Context, limit int) ([]BoardRow, error)
	// Totals returns the points and the number of solved questions of a person.
	Totals(ctx context.Context, userID int64) (points, solves int, err error)
	// Rank returns the place among the active students, or 0 when the person is not
	// ranked (not a student, or nothing solved).
	Rank(ctx context.Context, userID int64) (int, error)
	// PublicByHandle and PublicByID return an active account, or ErrNotFound.
	PublicByHandle(ctx context.Context, handle string) (Account, error)
	PublicByID(ctx context.Context, id int64) (Account, error)
	// RecentSolves lists the latest published tasks the person has answered in.
	RecentSolves(ctx context.Context, userID int64, limit int) ([]RecentSolve, error)
}

// Options are the dependencies of Service.
type Options struct {
	Store Store
	// Key keys the HMAC of the answers, at least 16 bytes.
	Key []byte
	Now func() time.Time
}

// Service implements the rules.
type Service struct {
	store Store
	key   []byte
	now   func() time.Time
	// Answers are limited per person and question, and per person overall, so that
	// guessing cannot move on to another question.
	perQuestion *ratelimit.Limiter
	perUser     *ratelimit.Limiter
	quizzes     *ratelimit.Limiter // tests handed in, per person
	// A test that was not passed shows only the count, so trying one answer after
	// another would find the right ones. A few failures per person and article are
	// free; after that a new try comes once a minute, long enough to read again.
	quizFails *ratelimit.Limiter
}

// NewService returns a Service. It panics without a usable key: a server that
// cannot check answers must not start.
func NewService(o Options) *Service {
	if len(o.Key) < 16 {
		panic("learn: the answer key is missing or too short")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		store: o.Store, key: o.Key, now: now,
		perQuestion: ratelimit.New(10, 10, time.Minute, 100_000, now),
		perUser:     ratelimit.New(30, 30, time.Minute, 100_000, now),
		quizzes:     ratelimit.New(20, 20, time.Minute, 100_000, now),
		quizFails:   ratelimit.New(3, 1, time.Minute, 100_000, now),
	}
}

// AnswerMAC is the value stored for an answer. The question is part of it, so
// two questions with the same answer have different values, and the key stays
// outside the database.
func AnswerMAC(key []byte, questionID int64, answer string) []byte {
	m := hmac.New(sha256.New, key)
	m.Write([]byte("bt-answer-v1\x00"))
	m.Write([]byte(strconv.FormatInt(questionID, 10)))
	m.Write([]byte{0})
	m.Write([]byte(NormalizeAnswer(answer)))
	return m.Sum(nil)
}

// NormalizeAnswer drops spaces at both ends and composes the characters, so the
// same word typed on another keyboard matches. The case is kept.
func NormalizeAnswer(s string) string {
	return norm.NFC.String(strings.TrimSpace(s))
}

// QuestionView is a question with the state of the visitor.
type QuestionView struct {
	Question
	Solved   bool
	Earned   int
	SolvedAt time.Time
}

// HintView is a hint that the visitor has opened.
type HintView struct {
	Number int // 1-based position among all hints
	Text   Text
}

// Page is everything the task page shows.
type Page struct {
	Task      Task
	Questions []QuestionView
	Opened    []HintView
	HintCount int
	// NextHint is the hint the visitor may open now, or 0.
	NextHint int64
	// Passed is true when every question is solved.
	Passed     bool
	SolvedN    int
	Earned     int // points given for this task
	Total      int // points of all its questions
	Prev, Next *Link
	// Guest is true when nobody is signed in. A guest gets the condition only.
	Guest bool
	// Files are shown to a signed-in person only.
	Files []File
	// Articles to read first, for everybody.
	Articles []ArticleRef
}

// Page loads the task for slug. userID is 0 for a guest, who does not get the
// connection details, the hints or the solves.
func (s *Service) Page(ctx context.Context, slug string, userID int64) (Page, error) {
	task, err := s.store.PublishedTask(ctx, slug)
	if err != nil {
		return Page{}, err
	}
	qs, err := s.store.ActiveQuestions(ctx, task.ID)
	if err != nil {
		return Page{}, err
	}
	pg := Page{Task: task, Guest: userID == 0}
	solved := map[int64]Solved{}
	var revealed map[int64]bool
	if userID != 0 {
		list, err := s.store.Solves(ctx, userID, task.ID)
		if err != nil {
			return Page{}, err
		}
		for _, v := range list {
			solved[v.QuestionID] = v
		}
		ids, err := s.store.RevealedHints(ctx, userID, task.ID)
		if err != nil {
			return Page{}, err
		}
		revealed = make(map[int64]bool, len(ids))
		for _, id := range ids {
			revealed[id] = true
		}
	} else {
		pg.Task.Connection = "" // never sent to a guest
	}
	for _, q := range qs {
		v := QuestionView{Question: q}
		if got, ok := solved[q.ID]; ok {
			v.Solved, v.Earned, v.SolvedAt = true, got.Points, got.At
			pg.SolvedN++
			pg.Earned += got.Points
		}
		pg.Total += q.Points
		pg.Questions = append(pg.Questions, v)
	}
	// Points of questions that were archived after being solved still belong to the person.
	for id, got := range solved {
		if !contains(qs, id) {
			pg.Earned += got.Points
		}
	}
	pg.Passed = len(qs) > 0 && pg.SolvedN == len(qs)

	if userID != 0 {
		hints, err := s.store.Hints(ctx, task.ID)
		if err != nil {
			return Page{}, err
		}
		pg.HintCount = len(hints)
		for i, h := range hints {
			switch {
			case revealed[h.ID]:
				pg.Opened = append(pg.Opened, HintView{Number: i + 1, Text: h.Text})
			case pg.NextHint == 0:
				pg.NextHint = h.ID // the first one not opened yet; the rest stay shut
			}
		}
	}
	if pg.Prev, pg.Next, err = s.store.Neighbours(ctx, task); err != nil {
		return Page{}, err
	}
	if userID != 0 {
		if pg.Files, err = s.store.TaskFiles(ctx, task.ID); err != nil {
			return Page{}, err
		}
		for i := range pg.Files {
			pg.Files[i].Key = "" // where the bytes are is nobody's business
		}
	}
	arts, err := s.store.TaskArticles(ctx, task.ID)
	if err != nil {
		return Page{}, err
	}
	for _, a := range arts {
		pg.Articles = append(pg.Articles, ArticleRef{Slug: a.Slug, Title: a.Title,
			WordsEN: len(strings.Fields(a.Body.EN)), WordsUK: len(strings.Fields(a.Body.UK))})
	}
	return pg, nil
}

func contains(qs []Question, id int64) bool {
	for _, q := range qs {
		if q.ID == id {
			return true
		}
	}
	return false
}

// Kind is the outcome of an answer.
type Kind int

const (
	Correct Kind = iota + 1
	Wrong
	Already // solved before: nothing is given again
	Empty
	TooLong
	Limited
)

// Verdict is the result of one answer.
type Verdict struct {
	Kind       Kind
	QuestionID int64
	Points     int           // given now, for Correct
	SolvedAt   time.Time     // for Already
	RetryAfter time.Duration // for Limited
}

// Answer checks an answer of a signed-in person. The text is never stored: only
// the fact of a wrong answer is, to see where people go wrong.
func (s *Service) Answer(ctx context.Context, userID int64, slug string, questionID int64, raw string) (Verdict, error) {
	v := Verdict{QuestionID: questionID}
	answer := NormalizeAnswer(raw)
	switch {
	case answer == "":
		v.Kind = Empty
		return v, nil
	case len(raw) > MaxAnswerLen || !utf8.ValidString(raw) || strings.ContainsRune(raw, 0):
		v.Kind = TooLong
		return v, nil
	}
	chk, err := s.store.QuestionForCheck(ctx, questionID)
	if err != nil {
		return v, err
	}
	if chk.TaskSlug != slug {
		return v, ErrNotFound // the question belongs to another task
	}
	// A question solved already costs no attempt and gives nothing.
	if list, err := s.store.Solves(ctx, userID, chk.TaskID); err != nil {
		return v, err
	} else {
		for _, got := range list {
			if got.QuestionID == questionID {
				v.Kind, v.SolvedAt = Already, got.At
				return v, nil
			}
		}
	}
	key := strconv.FormatInt(userID, 10)
	if ok, wait := s.perUser.Allow(key); !ok {
		v.Kind, v.RetryAfter = Limited, wait
		return v, nil
	}
	if ok, wait := s.perQuestion.Allow(key + ":" + strconv.FormatInt(questionID, 10)); !ok {
		v.Kind, v.RetryAfter = Limited, wait
		return v, nil
	}
	// The value is always computed, so that a question without an answer takes as long.
	got := AnswerMAC(s.key, questionID, answer)
	if chk.Mac != nil && hmac.Equal(got, chk.Mac) {
		points, inserted, err := s.store.RecordSolve(ctx, userID, questionID, s.now())
		if err != nil {
			return v, err
		}
		if !inserted {
			// Nothing was written: another request of this person solved it a moment
			// ago (say what and when), or the question was archived meanwhile.
			list, err := s.store.Solves(ctx, userID, chk.TaskID)
			if err != nil {
				return v, err
			}
			for _, got := range list {
				if got.QuestionID == questionID {
					v.Kind, v.SolvedAt = Already, got.At
					return v, nil
				}
			}
			return v, ErrNotFound
		}
		v.Kind, v.Points = Correct, points
		return v, nil
	}
	if err := s.store.RecordAttempt(ctx, userID, questionID, s.now()); err != nil {
		return v, err
	}
	v.Kind = Wrong
	return v, nil
}

// OpenHint opens a hint, but only the next one in order. Anything else is
// ignored, so a double click or a stale page cannot skip a hint.
func (s *Service) OpenHint(ctx context.Context, userID int64, slug string, hintID int64) error {
	pg, err := s.Page(ctx, slug, userID)
	if err != nil {
		return err
	}
	if hintID == 0 || hintID != pg.NextHint {
		return nil
	}
	return s.store.RevealHint(ctx, userID, hintID, s.now())
}
