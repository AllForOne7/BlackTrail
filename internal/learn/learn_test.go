package learn

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

var testKey = bytes.Repeat([]byte{7}, 32)

type fakeStore struct {
	task       Task
	questions  []Question
	macs       map[int64][]byte
	hints      []Hint
	solves     map[int64]Solved // by question, one user is enough here
	revealed   map[int64]bool
	attempts   int
	solveCalls int
}

func newFake() *fakeStore {
	f := &fakeStore{
		task:      Task{ID: 1, Slug: "t", TopicID: 1, Connection: "http://lab:8080", Track: "attack"},
		questions: []Question{{ID: 10, Points: 40}, {ID: 11, Points: 60}},
		macs:      map[int64][]byte{10: AnswerMAC(testKey, 10, "/old/"), 11: AnswerMAC(testKey, 11, "BT{x}")},
		hints:     []Hint{{ID: 100}, {ID: 101}, {ID: 102}},
		solves:    map[int64]Solved{},
		revealed:  map[int64]bool{},
	}
	return f
}

func (f *fakeStore) PublishedTask(_ context.Context, slug string) (Task, error) {
	if slug != f.task.Slug {
		return Task{}, ErrNotFound
	}
	return f.task, nil
}
func (f *fakeStore) ActiveQuestions(context.Context, int64) ([]Question, error) {
	return f.questions, nil
}
func (f *fakeStore) Hints(context.Context, int64) ([]Hint, error) { return f.hints, nil }
func (f *fakeStore) Solves(context.Context, int64, int64) ([]Solved, error) {
	var out []Solved
	for _, s := range f.solves {
		out = append(out, s)
	}
	return out, nil
}
func (f *fakeStore) Neighbours(context.Context, Task) (*Link, *Link, error)           { return nil, nil, nil }
func (f *fakeStore) MarkArticleOpened(context.Context, int64, int64, time.Time) error { return nil }
func (f *fakeStore) QuizRecord(context.Context, int64, int64) (QuizRecord, error) {
	return QuizRecord{}, nil
}
func (f *fakeStore) AddQuizScore(context.Context, QuizScore) error { return nil }
func (f *fakeStore) ArticleList(context.Context, int64) ([]ListedArticle, error) {
	return nil, nil
}
func (f *fakeStore) RevealedHints(context.Context, int64, int64) ([]int64, error) {
	var out []int64
	for id := range f.revealed {
		out = append(out, id)
	}
	return out, nil
}
func (f *fakeStore) QuestionForCheck(_ context.Context, id int64) (Check, error) {
	mac, ok := f.macs[id]
	if !ok {
		return Check{}, ErrNotFound
	}
	return Check{QuestionID: id, TaskID: 1, TaskSlug: "t", Mac: mac}, nil
}
func (f *fakeStore) RecordSolve(_ context.Context, _, id int64, at time.Time) (int, bool, error) {
	f.solveCalls++
	if _, ok := f.solves[id]; ok {
		return 0, false, nil
	}
	pts := 0
	for _, q := range f.questions {
		if q.ID == id {
			pts = q.Points
		}
	}
	f.solves[id] = Solved{QuestionID: id, Points: pts, At: at}
	return pts, true, nil
}
func (f *fakeStore) RecordAttempt(context.Context, int64, int64, time.Time) error {
	f.attempts++
	return nil
}
func (f *fakeStore) RevealHint(_ context.Context, _, id int64, _ time.Time) error {
	f.revealed[id] = true
	return nil
}

func newSvc(f *fakeStore, clock *time.Time) *Service {
	return NewService(Options{Store: f, Key: testKey, Now: func() time.Time { return *clock }})
}

func TestAnswerCorrectWrongAndAlready(t *testing.T) {
	f, now := newFake(), time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	s := newSvc(f, &now)
	ctx := context.Background()

	v, err := s.Answer(ctx, 1, "t", 10, "wrong")
	if err != nil || v.Kind != Wrong || f.attempts != 1 || len(f.solves) != 0 {
		t.Fatalf("wrong answer: %+v err=%v attempts=%d", v, err, f.attempts)
	}
	// Spaces at the edges do not matter.
	v, err = s.Answer(ctx, 1, "t", 10, "  /old/ \n")
	if err != nil || v.Kind != Correct || v.Points != 40 {
		t.Fatalf("correct answer: %+v err=%v", v, err)
	}
	// Sending it again gives nothing and costs no attempt.
	v, _ = s.Answer(ctx, 1, "t", 10, "/old/")
	if v.Kind != Already || !v.SolvedAt.Equal(now) || f.solveCalls != 1 {
		t.Fatalf("repeat: %+v solveCalls=%d", v, f.solveCalls)
	}
	pg, err := s.Page(ctx, "t", 1)
	if err != nil || pg.Earned != 40 || pg.SolvedN != 1 || pg.Passed || pg.Total != 100 {
		t.Fatalf("page after one solve: %+v err=%v", pg, err)
	}
	if v, _ = s.Answer(ctx, 1, "t", 11, "BT{x}"); v.Kind != Correct {
		t.Fatalf("second answer: %+v", v)
	}
	if pg, _ = s.Page(ctx, "t", 1); !pg.Passed || pg.Earned != 100 {
		t.Fatalf("the task must be passed: %+v", pg)
	}
}

func TestAnswerCaseMattersAndUnicodeIsComposed(t *testing.T) {
	f, now := newFake(), time.Now()
	f.macs[10] = AnswerMAC(testKey, 10, "Café") // composed form
	s := newSvc(f, &now)
	ctx := context.Background()
	if v, _ := s.Answer(ctx, 1, "t", 10, "café"); v.Kind != Wrong {
		t.Errorf("the case must matter: %+v", v)
	}
	if v, _ := s.Answer(ctx, 1, "t", 10, "Cafe\u0301"); v.Kind != Correct { // decomposed typing
		t.Errorf("the same word typed with a combining accent must match: %+v", v)
	}
}

func TestAnswerEdgeCases(t *testing.T) {
	f, now := newFake(), time.Now()
	s := newSvc(f, &now)
	ctx := context.Background()
	for _, c := range []struct {
		name, in string
		want     Kind
	}{
		{"empty", "", Empty}, {"blank", " \t\n", Empty},
		{"long", strings.Repeat("a", MaxAnswerLen+1), TooLong}, {"nul", "a\x00b", TooLong}, {"bad utf-8", "a\xffb", TooLong},
	} {
		if v, err := s.Answer(ctx, 1, "t", 10, c.in); err != nil || v.Kind != c.want {
			t.Errorf("%s: %+v err=%v, want kind %d", c.name, v, err, c.want)
		}
	}
	if f.attempts != 0 {
		t.Errorf("an unusable answer must not count as an attempt: %d", f.attempts)
	}
	// A question of another task, or one that does not exist, is not found.
	if _, err := s.Answer(ctx, 1, "other", 10, "x"); err != ErrNotFound {
		t.Errorf("a question of another task: %v", err)
	}
	if _, err := s.Answer(ctx, 1, "t", 999, "x"); err != ErrNotFound {
		t.Errorf("a missing question: %v", err)
	}
}

func TestQuestionWithoutAnswerNeverMatches(t *testing.T) {
	f, now := newFake(), time.Now()
	f.macs[10] = nil
	s := newSvc(f, &now)
	for _, in := range []string{"x", "", "0"} {
		if v, _ := s.Answer(context.Background(), 1, "t", 10, in); v.Kind == Correct {
			t.Fatalf("%q must not match a question with no answer", in)
		}
	}
}

func TestAnswerRateLimit(t *testing.T) {
	f, now := newFake(), time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	s := newSvc(f, &now)
	ctx := context.Background()
	for i := 0; i < 10; i++ {
		if v, _ := s.Answer(ctx, 1, "t", 10, "guess"); v.Kind != Wrong {
			t.Fatalf("try %d: %+v", i, v)
		}
	}
	v, _ := s.Answer(ctx, 1, "t", 10, "guess")
	if v.Kind != Limited || v.RetryAfter <= 0 || v.RetryAfter > time.Minute {
		t.Fatalf("the eleventh try must be limited: %+v", v)
	}
	// The right answer is limited too: otherwise the limit could be skipped by guessing in bulk.
	if v, _ = s.Answer(ctx, 1, "t", 10, "/old/"); v.Kind != Limited {
		t.Fatalf("limited: %+v", v)
	}
	// Another person is not affected, and the tokens come back with time.
	if v, _ = s.Answer(ctx, 2, "t", 10, "guess"); v.Kind != Wrong {
		t.Fatalf("another person: %+v", v)
	}
	now = now.Add(7 * time.Second)
	if v, _ = s.Answer(ctx, 1, "t", 10, "/old/"); v.Kind != Correct {
		t.Fatalf("after a pause: %+v", v)
	}
}

func TestGuessingAcrossQuestionsIsLimitedPerPerson(t *testing.T) {
	f, now := newFake(), time.Now()
	for id := int64(20); id < 60; id++ {
		f.macs[id] = AnswerMAC(testKey, id, "secret")
	}
	s := newSvc(f, &now)
	limited := 0
	for id := int64(20); id < 60; id++ {
		if v, _ := s.Answer(context.Background(), 1, "t", id, "guess"); v.Kind == Limited {
			limited++
		}
	}
	if limited == 0 {
		t.Fatal("one question at a time must not let a person try without end")
	}
}

func TestHintsOpenOneByOne(t *testing.T) {
	f, now := newFake(), time.Now()
	s := newSvc(f, &now)
	ctx := context.Background()
	pg, _ := s.Page(ctx, "t", 1)
	if pg.NextHint != 100 || len(pg.Opened) != 0 || pg.HintCount != 3 {
		t.Fatalf("start: %+v", pg)
	}
	// Skipping ahead, a zero and a repeat do nothing.
	for _, id := range []int64{102, 101, 0, 999} {
		_ = s.OpenHint(ctx, 1, "t", id)
	}
	if len(f.revealed) != 0 {
		t.Fatalf("only the next hint may be opened: %v", f.revealed)
	}
	_ = s.OpenHint(ctx, 1, "t", 100)
	_ = s.OpenHint(ctx, 1, "t", 100)
	pg, _ = s.Page(ctx, "t", 1)
	if len(pg.Opened) != 1 || pg.Opened[0].Number != 1 || pg.NextHint != 101 {
		t.Fatalf("after the first: %+v", pg)
	}
	_ = s.OpenHint(ctx, 1, "t", 101)
	_ = s.OpenHint(ctx, 1, "t", 102)
	pg, _ = s.Page(ctx, "t", 1)
	if len(pg.Opened) != 3 || pg.NextHint != 0 {
		t.Fatalf("all open: %+v", pg)
	}
}

func TestGuestGetsOnlyTheCondition(t *testing.T) {
	f, now := newFake(), time.Now()
	f.hints[0].Text = Text{EN: "secret hint"}
	f.revealed[100] = true
	s := newSvc(f, &now)
	pg, err := s.Page(context.Background(), "t", 0)
	if err != nil {
		t.Fatal(err)
	}
	if !pg.Guest || pg.Task.Connection != "" || len(pg.Opened) != 0 || pg.NextHint != 0 || pg.HintCount != 0 {
		t.Fatalf("a guest must not get the connection or the hints: %+v", pg)
	}
	if _, err := s.Page(context.Background(), "missing", 0); err != ErrNotFound {
		t.Fatalf("missing task: %v", err)
	}
}

func TestArchivedQuestionKeepsItsPoints(t *testing.T) {
	f, now := newFake(), time.Now()
	f.solves[55] = Solved{QuestionID: 55, Points: 25, At: now} // its question is archived now
	s := newSvc(f, &now)
	pg, _ := s.Page(context.Background(), "t", 1)
	if pg.Earned != 25 || pg.SolvedN != 0 || pg.Total != 100 {
		t.Fatalf("points of an archived question stay: %+v", pg)
	}
}

func TestAnswerMACDependsOnQuestionAndKey(t *testing.T) {
	a, b := AnswerMAC(testKey, 1, "x"), AnswerMAC(testKey, 2, "x")
	if bytes.Equal(a, b) {
		t.Error("the same answer to two questions must differ")
	}
	if bytes.Equal(a, AnswerMAC(bytes.Repeat([]byte{8}, 32), 1, "x")) {
		t.Error("another key must give another value")
	}
	if len(a) != 32 {
		t.Errorf("length %d", len(a))
	}
}

func TestPick(t *testing.T) {
	for _, c := range []struct {
		t        Text
		lang     string
		want     string
		fallback bool
	}{
		{Text{EN: "a", UK: "б"}, "uk", "б", false}, {Text{EN: "a", UK: "б"}, "en", "a", false},
		{Text{EN: "a"}, "uk", "a", true}, {Text{UK: "б"}, "en", "б", true}, {Text{}, "uk", "", false},
		{Text{EN: "a", UK: "  "}, "uk", "a", true},
	} {
		if got, fb := c.t.Pick(c.lang); got != c.want || fb != c.fallback {
			t.Errorf("%+v %s: %q %v", c.t, c.lang, got, fb)
		}
	}
}

func TestNewServiceNeedsAKey(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("a service without a key must not be created")
		}
	}()
	NewService(Options{Store: newFake(), Key: []byte("short")})
}

func (f *fakeStore) Catalog(context.Context, int64) ([]CatalogTask, error) { return nil, nil }

func (f *fakeStore) TaskFiles(context.Context, int64) ([]File, error) {
	return []File{{ID: 1, Name: "a.txt", Size: 3, Key: "secretkeysecretkey"}}, nil
}
func (f *fakeStore) FileForDownload(context.Context, string, int64) (File, error) {
	return File{}, ErrNotFound
}
func (f *fakeStore) ArticleImageForView(context.Context, string, int64) (Image, error) {
	return Image{}, ErrNotFound
}
func (f *fakeStore) TaskArticles(context.Context, int64) ([]Article, error) { return nil, nil }
func (f *fakeStore) PublishedArticle(context.Context, string) (Article, error) {
	return Article{}, ErrNotFound
}
func (f *fakeStore) ArticleTaskSlugs(context.Context, int64) ([]string, error) { return nil, nil }
func (f *fakeStore) Topics(context.Context) ([]Topic, error)                   { return nil, nil }
func (f *fakeStore) TopicArticles(context.Context) ([]TopicArticle, error)     { return nil, nil }

// racedStore plays a request that wins the race: it has recorded the solve (or
// the question was archived) between the check and the insert, so the insert
// writes nothing.
type racedStore struct {
	*fakeStore
	landed bool
	reads  int
}

func (r *racedStore) Solves(ctx context.Context, u, task int64) ([]Solved, error) {
	r.reads++
	if r.reads == 1 {
		return nil, nil // the first look is before the other request wins
	}
	return r.fakeStore.Solves(ctx, u, task)
}

func (r *racedStore) RecordSolve(_ context.Context, _, id int64, at time.Time) (int, bool, error) {
	if r.landed {
		r.fakeStore.solves[id] = Solved{QuestionID: id, Points: 40, At: at}
	}
	return 0, false, nil
}

func TestAnswerLostRaceSaysAlreadyWithTheDate(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	s := newSvc(newFake(), &now)
	s.store = &racedStore{fakeStore: newFake(), landed: true}
	v, err := s.Answer(context.Background(), 1, "t", 10, "/old/")
	if err != nil || v.Kind != Already || !v.SolvedAt.Equal(now) {
		t.Fatalf("%+v %v", v, err)
	}
}

func TestAnswerToAQuestionArchivedMeanwhileIsNotAnAlreadySolved(t *testing.T) {
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	s := newSvc(newFake(), &now)
	s.store = &racedStore{fakeStore: newFake()}
	v, err := s.Answer(context.Background(), 1, "t", 10, "/old/")
	if !errors.Is(err, ErrNotFound) || v.Kind == Already {
		t.Fatalf("%+v %v", v, err)
	}
}
