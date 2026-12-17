package editor

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// Limits of an article.
const (
	MaxLinks     = 20
	maxBodyRunes = 100_000
)

// TaskRef is a task as an article names it: enough to show and to link.
type TaskRef struct {
	ID       int64
	Title    learn.Text
	Status   string
	AuthorID int64
}

// Article is an article as the editor sees it.
type Article struct {
	ID           int64
	TopicID      int64 // 0: the article belongs to no topic
	Slug         string
	Status       string
	AuthorID     int64
	AuthorHandle string
	Title        learn.Text
	Body         learn.Text
	Quiz         learn.Text // the test, see learn.ParseQuiz
	Tasks        []TaskRef  // the tasks that ask to read it first
	Images       []Image    // pictures of the article; they block deleting it
	UpdatedAt    time.Time
	CreatedAt    time.Time
}

// ArticleRow is a line of the list of articles.
type ArticleRow struct {
	ID           int64
	Slug         string
	Title        learn.Text
	TopicTitle   learn.Text
	Track        string
	Status       string
	AuthorID     int64
	AuthorHandle string
	UpdatedAt    time.Time
	Tasks        int
}

// ArticleFilter selects articles for the list.
type ArticleFilter struct {
	Query  string
	Status string
	Track  string
	Author string // handle; administrators only
	Page   int
}

// ArticleList is one page of the list.
type ArticleList struct {
	Rows            []ArticleRow
	Total           int
	Page, PageCount int
	Filter          ArticleFilter
}

// Articles lists the articles the actor may change. Authors see their own only.
func (s *Service) Articles(ctx context.Context, a Actor, f ArticleFilter) (ArticleList, error) {
	if !a.Admin() {
		f.Author = ""
	}
	f.Page = min(max(f.Page, 1), 100000) // a huge number would overflow the offset
	rows, total, err := s.store.Articles(ctx, f, owner(a), pageSize, (f.Page-1)*pageSize)
	if err != nil {
		return ArticleList{}, err
	}
	pages := max(1, (total+pageSize-1)/pageSize)
	return ArticleList{Rows: rows, Total: total, Page: f.Page, PageCount: pages, Filter: f}, nil
}

// Article loads an article the actor may change.
func (s *Service) Article(ctx context.Context, a Actor, id int64) (Article, error) {
	art, err := s.store.Article(ctx, id)
	if err != nil {
		return Article{}, err
	}
	if !a.May(art.AuthorID) {
		return Article{}, ErrNotFound
	}
	return art, nil
}

// TaskOptions lists the tasks the actor may link an article to: an author's
// own, any for an administrator. Linking puts the article on the page of the
// task, which is why an author may not do it to a task of somebody else.
func (s *Service) TaskOptions(ctx context.Context, a Actor) ([]TaskRef, error) {
	return s.store.TaskOptions(ctx, owner(a))
}

// ArticleChecklist says what an article has and lacks.
func ArticleChecklist(t Article) []Check {
	return []Check{
		{Key: "ed.check.title", OK: !empty(clean(t.Title))},
		{Key: "ed.acheck.body", OK: !empty(clean(t.Body))},
		{Key: "ed.check.en", OK: clean(t.Title).EN != "" && clean(t.Body).EN != "", Warn: true},
		{Key: "ed.check.uk", OK: clean(t.Title).UK != "" && clean(t.Body).UK != "", Warn: true},
	}
}

// SaveArticle creates an article (ID 0) or applies an action to one: save,
// publish, unpublish or delete. expected is the version the form was opened on.
func (s *Service) SaveArticle(ctx context.Context, a Actor, art Article, expected time.Time, action string) (Article, error) {
	var old Article
	if art.ID != 0 {
		var err error
		if old, err = s.Article(ctx, a, art.ID); err != nil {
			return Article{}, err
		}
		if expected.IsZero() || !old.UpdatedAt.Equal(expected) {
			return Article{}, ErrConflict
		}
	}
	au := Audit{TargetType: "article"}
	switch action {
	case ActUnpublish, ActDelete:
		if art.ID == 0 {
			return Article{}, ErrNotFound
		}
		return s.changeArticleStatus(ctx, a, old, expected, action)
	case ActSave, ActPublish:
	default:
		return Article{}, ErrNotFound
	}

	art.Title, art.Body, art.Quiz = clean(art.Title), clean(art.Body), clean(art.Quiz)
	art.Slug = strings.TrimSpace(art.Slug)
	if art.ID == 0 {
		art.AuthorID, art.Status = a.ID, Draft
		au.Action = "article.create"
	} else {
		art.AuthorID, art.Status = old.AuthorID, old.Status
		if old.Status != Draft {
			art.Slug = old.Slug // a published address is a link somebody may have
		}
		au.Action = "article.update"
	}
	if action == ActPublish {
		art.Status = Published
		au.Action = "article.publish"
	}
	if art.Slug == "" && art.ID == 0 {
		free, err := s.store.FreeSlug(ctx, "articles", Slugify(first(art.Title)))
		if err != nil {
			return Article{}, err
		}
		art.Slug = free
	}
	topics, err := s.store.TopicOptions(ctx, owner(a))
	if err != nil {
		return Article{}, err
	}
	tasks, err := s.store.TaskOptions(ctx, owner(a))
	if err != nil {
		return Article{}, err
	}
	if p := validateArticle(art, topics, tasks, old); len(p) > 0 {
		return Article{}, &ValidationError{p}
	}
	au.Details = map[string]any{"slug": art.Slug, "title": first(art.Title), "status": art.Status, "links": len(art.Tasks)}
	out, err := s.store.SaveArticle(ctx, art, expected, a, au)
	if errors.Is(err, ErrSlugTaken) {
		return Article{}, &ValidationError{Problems{"slug": "ed.err.slugtaken"}}
	}
	return out, err
}

func (s *Service) changeArticleStatus(ctx context.Context, a Actor, old Article, expected time.Time, action string) (Article, error) {
	au := Audit{TargetType: "article", Details: map[string]any{"slug": old.Slug, "title": first(old.Title)}}
	switch action {
	case ActUnpublish:
		if old.Status != Published {
			return old, nil
		}
		au.Action = "article.unpublish"
		return s.store.SetArticleStatus(ctx, old.ID, Draft, expected, a, au)
	default: // ActDelete
		if old.Status != Draft || len(old.Images) > 0 {
			return Article{}, ErrBusy
		}
		au.Action = "article.delete"
		return Article{}, s.store.DeleteArticle(ctx, old.ID, expected, a, au)
	}
}

// maxQuizRunes is the limit of the column.
const maxQuizRunes = 20000

func validateArticle(t Article, topics []Topic, tasks []TaskRef, old Article) Problems {
	p := Problems{}
	publish := t.Status == Published
	allowed := t.TopicID == 0 || t.TopicID == old.TopicID // a topic chosen before may be somebody else's
	for _, tp := range topics {
		if tp.ID == t.TopicID {
			allowed = true
		}
	}
	if !allowed {
		p["topic"] = "ed.err.topic"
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
	case utf8.RuneCountInString(t.Body.EN) > maxBodyRunes || utf8.RuneCountInString(t.Body.UK) > maxBodyRunes:
		p["body"] = "ed.err.long"
	case publish && empty(t.Body):
		p["body"] = "ed.err.abody"
	}
	uk, errUK := learn.ParseQuiz(t.Quiz.UK)
	en, errEN := learn.ParseQuiz(t.Quiz.EN)
	switch {
	case tooLong(t.Quiz, maxQuizRunes):
		p["quiz"] = "ed.err.long"
	// A draft may hold a test that is not finished.
	case publish && (errUK != nil || errEN != nil):
		p["quiz"] = "ed.err.quiz"
	case publish && len(uk) > 0 && len(en) > 0 && !learn.SameShape(uk, en):
		p["quiz"] = "ed.err.quizshape"
	}
	if len(t.Tasks) > MaxLinks {
		p["links"] = "ed.err.manylinks"
	} else {
		known := map[int64]bool{}
		for _, k := range tasks {
			known[k.ID] = true
		}
		for _, k := range old.Tasks { // a link made before stays, even to a task the author may not choose now
			known[k.ID] = true
		}
		seen := map[int64]bool{}
		for _, k := range t.Tasks {
			if !known[k.ID] || seen[k.ID] {
				p["links"] = "ed.err.links"
			}
			seen[k.ID] = true
		}
	}
	return p
}
