package learn

import (
	"context"
	"strings"
)

// wordsPerMinute is the reading speed used for the "N min" label.
const wordsPerMinute = 200

// File is a file of a task. Key is where its bytes are; it never reaches a page.
type File struct {
	ID   int64
	Name string
	Size int64
	Key  string
}

// Image is a picture of an article. Key is where its bytes are; it never
// reaches a page.
type Image struct {
	ID          int64
	ContentType string
	Size        int64
	Key         string
}

// ArticleRef is an article that a task asks to read first.
type ArticleRef struct {
	Slug             string
	Title            Text
	WordsEN, WordsUK int
}

// Minutes is the reading time in the language of the reader; a missing
// translation counts with the words of the other one, which is what is shown.
func (r ArticleRef) Minutes(lang string) int {
	n, other := r.WordsUK, r.WordsEN
	if lang == "en" {
		n, other = other, n
	}
	if n == 0 {
		n = other
	}
	return max(1, (n+wordsPerMinute-1)/wordsPerMinute)
}

// Article is a published article.
type Article struct {
	ID         int64
	Slug       string
	Title      Text
	Body       Text
	Quiz       Text   // the test as it was written, see ParseQuiz
	TopicSlug  string // empty when the article has no published topic
	Track      string
	TopicTitle Text
}

// ArticlePage is the article with the tasks that practise it.
type ArticlePage struct {
	Article Article
	Minutes int
	Tasks   []CatalogTask // with the status of the visitor
	Guest   bool
	// The test in the language of the page; no questions, no test.
	Quiz         []QuizQuestion
	QuizFallback bool
	QuizVersion  string
	Record       QuizRecord // of the visitor
}

// ListedArticle is an article in the list of all articles.
type ListedArticle struct {
	Slug       string
	Title      Text
	WordsEN    int
	WordsUK    int
	HasQuiz    bool
	TopicSlug  string // empty when the article has no published topic
	Track      string
	TopicTitle Text
	Opened     bool // by the visitor
	Best       int  // share of right answers of the visitor's best test, -1: none
}

// Learned reports whether the visitor has passed the test of the article.
func (a ListedArticle) Learned() bool { return a.Best >= PassPercent }

// Minutes is the reading time in the language of the page.
func (a ListedArticle) Minutes(lang string) int {
	n, other := a.WordsUK, a.WordsEN
	if lang == "en" {
		n, other = other, n
	}
	if n == 0 {
		n = other
	}
	return max(1, (n+wordsPerMinute-1)/wordsPerMinute)
}

// Articles lists the published articles.
func (s *Service) Articles(ctx context.Context, userID int64) ([]ListedArticle, error) {
	return s.store.ArticleList(ctx, userID)
}

// ReadingMinutes estimates the reading time of a text: at least one minute.
func ReadingMinutes(text string) int {
	return max(1, (len(strings.Fields(text))+wordsPerMinute-1)/wordsPerMinute)
}

// Article loads a published article and the published tasks linked to it. The
// words of the language that is shown count for the reading time.
func (s *Service) Article(ctx context.Context, slug string, userID int64, lang string) (ArticlePage, error) {
	a, err := s.store.PublishedArticle(ctx, slug)
	if err != nil {
		return ArticlePage{}, err
	}
	body, _ := a.Body.Pick(lang)
	pg := ArticlePage{Article: a, Minutes: ReadingMinutes(body), Guest: userID == 0, QuizVersion: QuizVersion(a.Quiz)}
	pg.Quiz, pg.QuizFallback = quiz(a.Quiz, lang)
	if userID != 0 {
		if err := s.store.MarkArticleOpened(ctx, userID, a.ID, s.now()); err != nil {
			return ArticlePage{}, err
		}
		if len(pg.Quiz) > 0 {
			if pg.Record, err = s.store.QuizRecord(ctx, userID, a.ID); err != nil {
				return ArticlePage{}, err
			}
		}
	}
	slugs, err := s.store.ArticleTaskSlugs(ctx, a.ID)
	if err != nil || len(slugs) == 0 {
		return pg, err
	}
	all, err := s.store.Catalog(ctx, userID)
	if err != nil {
		return ArticlePage{}, err
	}
	bySlug := make(map[string]CatalogTask, len(all))
	for _, t := range all {
		bySlug[t.Slug] = t
	}
	for _, sl := range slugs {
		if t, ok := bySlug[sl]; ok {
			pg.Tasks = append(pg.Tasks, t)
		}
	}
	return pg, nil
}

// File finds a file of a published task for download.
func (s *Service) File(ctx context.Context, slug string, fileID int64) (File, error) {
	return s.store.FileForDownload(ctx, slug, fileID)
}

// ArticleImage finds a picture of a published article for showing.
func (s *Service) ArticleImage(ctx context.Context, slug string, imageID int64) (Image, error) {
	return s.store.ArticleImageForView(ctx, slug, imageID)
}
