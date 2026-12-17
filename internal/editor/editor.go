// Package editor holds the rules of writing content: who may change what, what
// makes a topic or a task fit to publish, and what is written to the audit log.
// It knows nothing about HTTP or SQL.
package editor

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

var (
	// ErrNotFound is returned for something that does not exist or that the
	// person may not see: a foreign draft looks the same as a missing one.
	ErrNotFound = errors.New("not found")
	// ErrConflict means the record was changed after the form had been opened.
	ErrConflict = errors.New("changed meanwhile")
	// ErrSlugTaken means another record has the address.
	ErrSlugTaken = errors.New("address taken")
	// ErrBusy means the task has solves and cannot be deleted, only archived.
	ErrBusy = errors.New("has solves")
)

// Limits of the content.
const (
	MaxQuestions = 20
	MaxHints     = 10
	pageSize     = 20
)

// Statuses.
const (
	Draft     = "draft"
	Published = "published"
	Archived  = "archived"
)

// Actions on a task.
const (
	ActSave      = "save"
	ActPublish   = "publish"
	ActUnpublish = "unpublish"
	ActArchive   = "archive"
	ActRestore   = "restore"
	ActDelete    = "delete"
)

// Actor is the signed-in person who writes.
type Actor struct {
	ID           int64
	Handle, Role string
}

// Admin tells whether the actor may touch other people's content.
func (a Actor) Admin() bool { return a.Role == "admin" }

// May tells whether the actor may change content written by authorID.
func (a Actor) May(authorID int64) bool {
	return a.Admin() || (authorID != 0 && authorID == a.ID)
}

// Problems maps a field to the key of a text that says what is wrong.
type Problems map[string]string

// ValidationError carries the problems of a form.
type ValidationError struct{ Fields Problems }

func (e *ValidationError) Error() string { return "the form has problems" }

// Topic is a topic as the editor sees it.
type Topic struct {
	ID           int64
	Track, Slug  string
	Position     int
	Status       string
	AuthorID     int64
	AuthorHandle string
	Title        learn.Text
	Description  learn.Text
	UpdatedAt    time.Time
	// Counts are filled in lists only.
	Tasks, Articles int
}

// Question is a question of a task. HasAnswer says that an answer is stored and
// NewAnswer is what the author typed now. Answer is the stored one in readable
// form: the service fills it for administrators only.
type Question struct {
	ID        int64
	Prompt    learn.Text
	Points    int
	Format    string
	HasAnswer bool
	Solves    int
	NewAnswer string
	Remove    bool
	Answer    string
	// Sealed is the encrypted answer as stored; it does not leave the service.
	Sealed []byte
}

// Secret makes the two values stored for an answer: the one it is checked
// against and the encrypted copy an administrator can read.
type Secret func(questionID int64, answer string) (mac, sealed []byte, err error)

// Hint is a hint of a task.
type Hint struct {
	ID     int64
	Text   learn.Text
	Remove bool
}

// Task is a task as the editor sees it.
type Task struct {
	ID           int64
	TopicID      int64
	Slug         string
	Difficulty   int
	Status       string
	AuthorID     int64
	AuthorHandle string
	Title        learn.Text
	Summary      learn.Text
	Body         learn.Text
	Steps        learn.Text
	Connection   string
	Questions    []Question
	Hints        []Hint
	Files        []File
	UpdatedAt    time.Time
	CreatedAt    time.Time
	// Solvers is the number of people who solved at least one question.
	Solvers int
}

// TaskRow is a line of the list of tasks.
type TaskRow struct {
	ID           int64
	Slug         string
	Title        learn.Text
	TopicTitle   learn.Text
	Track        string
	Difficulty   int
	Points       int
	Status       string
	AuthorID     int64
	AuthorHandle string
	UpdatedAt    time.Time
	Solvers      int
}

// TaskFilter selects tasks for the list.
type TaskFilter struct {
	Query  string
	Status string
	Track  string
	Diff   int
	Author string // handle; administrators only
	Page   int
}

// TaskList is one page of the list.
type TaskList struct {
	Rows            []TaskRow
	Total           int
	Page, PageCount int
	Filter          TaskFilter
}

// Overview is what the first page of the admin shows.
type Overview struct {
	TopicsDraft, TopicsPublished int
	TasksDraft, TasksPublished   int
	TasksArchived                int
	ArticlesDraft                int
	ArticlesPublished            int
	Recent                       []TaskRow
	Attention                    []Note
}

// Note is a remark on the first page: a key of a text and how many records it is about.
type Note struct {
	Key string
	N   int
}

// Audit describes the entry that goes to the log together with a change.
type Audit struct {
	Action, TargetType string
	Details            map[string]any
}

// Store is what the rules need from the database. Every method that changes
// something also writes the audit entry in the same transaction.
type Store interface {
	// owner is 0 for everything, or the author whose records are wanted.
	Overview(ctx context.Context, owner int64) (Overview, error)
	Topics(ctx context.Context, owner int64) ([]Topic, error)
	// TopicOptions are the topics a task may be put into: published ones and the owner's.
	TopicOptions(ctx context.Context, owner int64) ([]Topic, error)
	Topic(ctx context.Context, id int64) (Topic, error)
	// SaveTopic creates the topic when ID is 0 and returns it. Otherwise it
	// replaces the fields if the record still has the version expected.
	SaveTopic(ctx context.Context, t Topic, expected time.Time, a Actor, au Audit) (Topic, error)
	// MoveTopic moves a topic by one place among the topics of its track that
	// owner may see (0: all of them) and gives its place to the one it passes.
	MoveTopic(ctx context.Context, id int64, delta int, owner int64, a Actor, au Audit) error
	Tasks(ctx context.Context, f TaskFilter, owner int64, limit, offset int) ([]TaskRow, int, error)
	Task(ctx context.Context, id int64) (Task, error)
	// SaveTask creates or replaces a task with its questions and hints. mac gives
	// the values stored for an answer.
	SaveTask(ctx context.Context, t Task, expected time.Time, secret Secret, a Actor, au Audit) (Task, error)
	SetTaskStatus(ctx context.Context, id int64, status string, expected time.Time, a Actor, au Audit) (Task, error)
	// DeleteTask removes a draft that nobody has solved; ErrBusy otherwise.
	DeleteTask(ctx context.Context, id int64, expected time.Time, a Actor, au Audit) error
	Articles(ctx context.Context, f ArticleFilter, owner int64, limit, offset int) ([]ArticleRow, int, error)
	Article(ctx context.Context, id int64) (Article, error)
	// TaskOptions are the tasks an article may be linked to: all of them for
	// owner 0, otherwise the owner's.
	TaskOptions(ctx context.Context, owner int64) ([]TaskRef, error)
	// SaveArticle creates or replaces an article with its links to tasks.
	SaveArticle(ctx context.Context, art Article, expected time.Time, a Actor, au Audit) (Article, error)
	SetArticleStatus(ctx context.Context, id int64, status string, expected time.Time, a Actor, au Audit) (Article, error)
	// DeleteArticle removes a draft without images; ErrBusy otherwise.
	DeleteArticle(ctx context.Context, id int64, expected time.Time, a Actor, au Audit) error
	// AddTaskFile and AddArticleImage record a stored blob; ErrLimit when there are too many.
	AddTaskFile(ctx context.Context, taskID int64, f File, a Actor, au Audit) (File, error)
	// DeleteTaskFile removes the record and returns where the bytes are.
	DeleteTaskFile(ctx context.Context, taskID, fileID int64, a Actor, au Audit) (key string, err error)
	AddArticleImage(ctx context.Context, articleID int64, im Image, a Actor, au Audit) (Image, error)
	DeleteArticleImage(ctx context.Context, articleID, imageID int64, a Actor, au Audit) (key string, err error)
	// ArticleImage and TaskFile find one record, with the key of its bytes.
	ArticleImage(ctx context.Context, articleID, imageID int64) (Image, error)
	// FreeSlug returns slug, or slug with a number, that no record of the table uses.
	FreeSlug(ctx context.Context, table, slug string) (string, error)
}

// Options are the dependencies of Service.
type Options struct {
	Store Store
	// Key keys the HMAC of the answers, which they are checked with, and the
	// encrypted copy administrators read.
	Key []byte
	Now func() time.Time
}

// Service implements the rules.
type Service struct {
	store Store
	key   []byte
	now   func() time.Time
}

// NewService returns a Service. It panics without a usable key, like the
// service that checks answers: answers must never be stored with a weak one.
func NewService(o Options) *Service {
	if len(o.Key) < 16 {
		panic("editor: the answer key is missing or too short")
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Service{store: o.Store, key: o.Key, now: now}
}

// owner is the author whose records an actor may see: 0 means everybody's.
func owner(a Actor) int64 {
	if a.Admin() {
		return 0
	}
	return a.ID
}

var slugRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Overview is the data of the first page.
func (s *Service) Overview(ctx context.Context, a Actor) (Overview, error) {
	return s.store.Overview(ctx, owner(a))
}

// Topics lists the topics the actor may change.
func (s *Service) Topics(ctx context.Context, a Actor) ([]Topic, error) {
	return s.store.Topics(ctx, owner(a))
}

// TopicOptions lists the topics a task may be put into.
func (s *Service) TopicOptions(ctx context.Context, a Actor) ([]Topic, error) {
	return s.store.TopicOptions(ctx, owner(a))
}

// Topic loads a topic the actor may change.
func (s *Service) Topic(ctx context.Context, a Actor, id int64) (Topic, error) {
	t, err := s.store.Topic(ctx, id)
	if err != nil {
		return Topic{}, err
	}
	if !a.May(t.AuthorID) {
		return Topic{}, ErrNotFound
	}
	return t, nil
}

func clean(t learn.Text) learn.Text {
	return learn.Text{EN: strings.TrimSpace(t.EN), UK: strings.TrimSpace(t.UK)}
}

func empty(t learn.Text) bool { return t.EN == "" && t.UK == "" }

// first is the text to name a record by in the log.
func first(t learn.Text) string {
	if t.UK != "" {
		return t.UK
	}
	return t.EN
}

func tooLong(t learn.Text, n int) bool {
	return utf8.RuneCountInString(t.EN) > n || utf8.RuneCountInString(t.UK) > n
}

// SaveTopic creates a topic (ID 0) or changes one. expected is the version the
// form was opened on. The address and the track are fixed once the topic is published.
func (s *Service) SaveTopic(ctx context.Context, a Actor, t Topic, expected time.Time) (Topic, error) {
	t.Title, t.Description = clean(t.Title), clean(t.Description)
	t.Slug = strings.TrimSpace(t.Slug)
	au := Audit{TargetType: "topic"}
	if t.ID == 0 {
		t.AuthorID = a.ID
		au.Action = "topic.create"
	} else {
		old, err := s.Topic(ctx, a, t.ID)
		if err != nil {
			return Topic{}, err
		}
		if expected.IsZero() || !old.UpdatedAt.Equal(expected) {
			return Topic{}, ErrConflict
		}
		t.AuthorID = old.AuthorID
		if old.Status == Published {
			t.Slug, t.Track = old.Slug, old.Track
		}
		au.Action = "topic.update"
	}
	if t.Status != Published {
		t.Status = Draft
	}
	if t.Slug == "" && t.ID == 0 {
		base := Slugify(first(t.Title))
		free, err := s.store.FreeSlug(ctx, "topics", base)
		if err != nil {
			return Topic{}, err
		}
		t.Slug = free
	}
	if p := validateTopic(t); len(p) > 0 {
		return Topic{}, &ValidationError{p}
	}
	au.Details = map[string]any{"slug": t.Slug, "title": first(t.Title), "status": t.Status, "track": t.Track}
	out, err := s.store.SaveTopic(ctx, t, expected, a, au)
	if errors.Is(err, ErrSlugTaken) {
		return Topic{}, &ValidationError{Problems{"slug": "ed.err.slugtaken"}}
	}
	return out, err
}

func validateTopic(t Topic) Problems {
	p := Problems{}
	if t.Track != "attack" && t.Track != "defence" {
		p["track"] = "ed.err.track"
	}
	if tooLong(t.Title, 200) {
		p["title"] = "ed.err.long"
	} else if t.Status == Published && empty(t.Title) {
		p["title"] = "ed.err.title"
	}
	if !slugRE.MatchString(t.Slug) || len(t.Slug) > 80 {
		p["slug"] = "ed.err.slug"
	}
	return p
}

// MoveTopic moves a topic one place up (-1) or down (1) in its track.
func (s *Service) MoveTopic(ctx context.Context, a Actor, id int64, delta int) error {
	if delta != -1 && delta != 1 {
		return ErrNotFound
	}
	t, err := s.Topic(ctx, a, id)
	if err != nil {
		return err
	}
	return s.store.MoveTopic(ctx, id, delta, owner(a), a, Audit{Action: "topic.move", TargetType: "topic",
		Details: map[string]any{"slug": t.Slug, "title": first(t.Title), "delta": delta}})
}

// Tasks lists the tasks the actor may change. Authors see their own only.
func (s *Service) Tasks(ctx context.Context, a Actor, f TaskFilter) (TaskList, error) {
	if !a.Admin() {
		f.Author = ""
	}
	f.Page = min(max(f.Page, 1), 100000) // a huge number would overflow the offset
	rows, total, err := s.store.Tasks(ctx, f, owner(a), pageSize, (f.Page-1)*pageSize)
	if err != nil {
		return TaskList{}, err
	}
	pages := max(1, (total+pageSize-1)/pageSize)
	return TaskList{Rows: rows, Total: total, Page: f.Page, PageCount: pages, Filter: f}, nil
}

// Task loads a task the actor may change.
func (s *Service) Task(ctx context.Context, a Actor, id int64) (Task, error) {
	t, err := s.store.Task(ctx, id)
	if err != nil {
		return Task{}, err
	}
	if !a.May(t.AuthorID) {
		return Task{}, ErrNotFound
	}
	s.reveal(a, &t)
	return t, nil
}

// reveal makes the stored answers readable for an administrator and drops the
// encrypted values for everybody. An answer that does not open (another key)
// stays unreadable; checking it fails in the same way.
func (s *Service) reveal(a Actor, t *Task) {
	for i := range t.Questions {
		q := &t.Questions[i]
		q.Answer = ""
		if a.Admin() && q.Sealed != nil {
			if answer, err := learn.OpenAnswer(s.key, q.ID, q.Sealed); err == nil {
				q.Answer = answer
			}
		}
		q.Sealed = nil
	}
}

// Check is one line of the list of what a task still needs before publishing.
type Check struct {
	Key  string
	OK   bool
	Warn bool // does not stop publishing
}

// Checklist says what a task has and lacks. The editor shows it beside the
// publish button; Publish enforces the same rules.
func Checklist(t Task) []Check {
	var live, withAnswer int
	for _, q := range t.Questions {
		if q.Remove {
			continue
		}
		live++
		if q.HasAnswer || strings.TrimSpace(q.NewAnswer) != "" {
			withAnswer++
		}
	}
	return []Check{
		{Key: "ed.check.topic", OK: t.TopicID != 0},
		{Key: "ed.check.title", OK: !empty(clean(t.Title))},
		{Key: "ed.check.body", OK: !empty(clean(t.Body))},
		{Key: "ed.check.questions", OK: live > 0, Warn: true},
		{Key: "ed.check.answers", OK: withAnswer == live},
		{Key: "ed.check.en", OK: clean(t.Title).EN != "" && clean(t.Body).EN != "", Warn: true},
		{Key: "ed.check.uk", OK: clean(t.Title).UK != "" && clean(t.Body).UK != "", Warn: true},
	}
}

// SaveTask creates a task (ID 0) or applies an action to one: save, publish,
// unpublish, archive, restore or delete. expected is the version the form was
// opened on. The returned task is what is stored now.
func (s *Service) SaveTask(ctx context.Context, a Actor, t Task, expected time.Time, action string) (Task, error) {
	var old Task
	if t.ID != 0 {
		var err error
		if old, err = s.Task(ctx, a, t.ID); err != nil {
			return Task{}, err
		}
		if expected.IsZero() || !old.UpdatedAt.Equal(expected) {
			return Task{}, ErrConflict
		}
	}
	au := Audit{TargetType: "task"}
	switch action {
	case ActUnpublish, ActArchive, ActRestore, ActDelete:
		if t.ID == 0 {
			return Task{}, ErrNotFound
		}
		return s.changeStatus(ctx, a, old, expected, action)
	case ActSave, ActPublish:
	default:
		return Task{}, ErrNotFound
	}
	if old.Status == Archived {
		return Task{}, &ValidationError{Problems{"status": "ed.err.archived"}}
	}

	// The form says only which question a row is. Whether it has an answer, and
	// how many have solved it, are what is stored, never what the form claims.
	stored := map[int64]Question{}
	for _, q := range old.Questions {
		stored[q.ID] = q
	}
	for i, q := range t.Questions {
		t.Questions[i].HasAnswer, t.Questions[i].Solves = false, 0
		if q.ID == 0 {
			continue
		}
		have, ok := stored[q.ID]
		if !ok {
			return Task{}, ErrNotFound
		}
		t.Questions[i].HasAnswer, t.Questions[i].Solves = have.HasAnswer, have.Solves
	}

	t.Title, t.Summary, t.Body, t.Steps = clean(t.Title), clean(t.Summary), clean(t.Body), clean(t.Steps)
	t.Slug, t.Connection = strings.TrimSpace(t.Slug), strings.TrimSpace(t.Connection)
	if t.ID == 0 {
		t.AuthorID, t.Status = a.ID, Draft
		au.Action = "task.create"
	} else {
		t.AuthorID, t.Status = old.AuthorID, old.Status
		if old.Status != Draft {
			t.Slug = old.Slug // a published address is a link somebody may have
		}
		au.Action = "task.update"
	}
	if action == ActPublish {
		t.Status = Published
		au.Action = "task.publish"
	}
	if t.Slug == "" && t.ID == 0 {
		free, err := s.store.FreeSlug(ctx, "tasks", Slugify(first(t.Title)))
		if err != nil {
			return Task{}, err
		}
		t.Slug = free
	}
	opts, err := s.store.TopicOptions(ctx, owner(a))
	if err != nil {
		return Task{}, err
	}
	p := validateTask(t, opts, old)
	if len(p) > 0 {
		return Task{}, &ValidationError{p}
	}
	changed := false
	for _, q := range t.Questions {
		changed = changed || strings.TrimSpace(q.NewAnswer) != ""
	}
	au.Details = map[string]any{"slug": t.Slug, "title": first(t.Title), "status": t.Status, "answers_changed": changed}
	secret := func(qid int64, answer string) ([]byte, []byte, error) {
		sealed, err := learn.SealAnswer(s.key, qid, answer)
		return learn.AnswerMAC(s.key, qid, answer), sealed, err
	}
	out, err := s.store.SaveTask(ctx, t, expected, secret, a, au)
	if errors.Is(err, ErrSlugTaken) {
		return Task{}, &ValidationError{Problems{"slug": "ed.err.slugtaken"}}
	}
	s.reveal(a, &out)
	return out, err
}

func (s *Service) changeStatus(ctx context.Context, a Actor, old Task, expected time.Time, action string) (Task, error) {
	au := Audit{TargetType: "task", Details: map[string]any{"slug": old.Slug, "title": first(old.Title)}}
	var to string
	switch action {
	case ActUnpublish:
		if old.Status != Published {
			return old, nil
		}
		to, au.Action = Draft, "task.unpublish"
	case ActArchive:
		if old.Status == Archived {
			return old, nil
		}
		to, au.Action = Archived, "task.archive"
	case ActRestore:
		if old.Status != Archived {
			return old, nil
		}
		to, au.Action = Draft, "task.restore"
	case ActDelete:
		if old.Status != Draft {
			return Task{}, ErrBusy
		}
		au.Action = "task.delete"
		return Task{}, s.store.DeleteTask(ctx, old.ID, expected, a, au)
	}
	return s.store.SetTaskStatus(ctx, old.ID, to, expected, a, au)
}

func validateTask(t Task, topics []Topic, old Task) Problems {
	p := Problems{}
	publish := t.Status == Published
	allowed := t.TopicID == 0 && !publish
	for _, tp := range topics {
		if tp.ID == t.TopicID {
			allowed = true
		}
	}
	// A topic that was chosen before, and may be somebody else's, stays valid.
	if t.TopicID != 0 && t.TopicID == old.TopicID {
		allowed = true
	}
	switch {
	case !allowed:
		p["topic"] = "ed.err.topic"
	case t.TopicID == 0 && publish:
		p["topic"] = "ed.err.topic"
	}
	if t.Difficulty < 1 || t.Difficulty > 3 {
		p["difficulty"] = "ed.err.difficulty"
	}
	if !slugRE.MatchString(t.Slug) || len(t.Slug) > 80 {
		p["slug"] = "ed.err.slug"
	}
	switch {
	case tooLong(t.Title, 200):
		p["title"] = "ed.err.long"
	case publish && empty(t.Title):
		p["title"] = "ed.err.title"
	}
	switch {
	case tooLong(t.Summary, 200):
		p["summary"] = "ed.err.long"
	case strings.ContainsAny(t.Summary.EN+t.Summary.UK, "\r\n"):
		p["summary"] = "ed.err.oneline"
	}
	if publish && empty(t.Body) {
		p["body"] = "ed.err.body"
	}
	if len(t.Questions) > MaxQuestions {
		p["questions"] = "ed.err.manyq"
	}
	if len(t.Hints) > MaxHints {
		p["hints"] = "ed.err.manyh"
	}
	live := 0
	for i, q := range t.Questions {
		if q.Remove {
			continue
		}
		live++
		k := "q." + strconv.Itoa(i) + "."
		if q.Points < 1 || q.Points > 1000 {
			p[k+"points"] = "ed.err.points"
		}
		if tooLong(q.Prompt, 1000) || utf8.RuneCountInString(q.Format) > 100 {
			p[k+"prompt"] = "ed.err.long"
		} else if empty(clean(q.Prompt)) {
			p[k+"prompt"] = "ed.err.required"
		}
		ans := q.NewAnswer
		switch {
		case strings.TrimSpace(ans) != "" && (len(ans) > learn.MaxAnswerLen || !utf8.ValidString(ans) || strings.ContainsRune(ans, 0)):
			p[k+"answer"] = "ed.err.answerlong"
		case strings.TrimSpace(ans) == "" && !q.HasAnswer && publish:
			p[k+"answer"] = "ed.err.noanswer"
		}
	}
	for i, h := range t.Hints {
		switch {
		case h.Remove:
		case tooLong(h.Text, 2000):
			p["h."+strconv.Itoa(i)+".text"] = "ed.err.long"
		case empty(clean(h.Text)):
			p["h."+strconv.Itoa(i)+".text"] = "ed.err.required"
		}
	}
	return p
}

var translit = map[rune]string{
	'а': "a", 'б': "b", 'в': "v", 'г': "h", 'ґ': "g", 'д': "d", 'е': "e", 'є': "ie", 'ж': "zh", 'з': "z",
	'и': "y", 'і': "i", 'ї': "i", 'й': "i", 'к': "k", 'л': "l", 'м': "m", 'н': "n", 'о': "o", 'п': "p",
	'р': "r", 'с': "s", 'т': "t", 'у': "u", 'ф': "f", 'х': "kh", 'ц': "ts", 'ч': "ch", 'ш': "sh",
	'щ': "shch", 'ю': "iu", 'я': "ia", 'ы': "y", 'э': "e", 'ё': "e",
}

// Slugify makes an address from a title: Latin letters and digits, joined by
// hyphens. Ukrainian letters are transliterated. It never returns an empty
// string and never more than 80 characters.
func Slugify(title string) string {
	var b strings.Builder
	dash := true
	for _, r := range strings.ToLower(title) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b.WriteRune(r)
			dash = false
			continue
		case r == '\'' || r == '’' || r == 'ь' || r == 'ъ':
			continue
		}
		if tr, ok := translit[r]; ok {
			b.WriteString(tr)
			dash = false
			continue
		}
		if !dash {
			b.WriteByte('-')
			dash = true
		}
	}
	out := strings.Trim(b.String(), "-")
	if len(out) > 70 {
		out = strings.Trim(out[:70], "-")
	}
	if out == "" {
		return "item"
	}
	return out
}
