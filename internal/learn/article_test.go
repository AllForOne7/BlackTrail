package learn

import (
	"context"
	"strings"
	"testing"
	"time"
)

type articleStore struct {
	fakeStore
	article Article
	slugs   []string
	catalog []CatalogTask
	arts    []Article
}

func (a *articleStore) PublishedArticle(_ context.Context, slug string) (Article, error) {
	if slug != a.article.Slug {
		return Article{}, ErrNotFound
	}
	return a.article, nil
}
func (a *articleStore) ArticleTaskSlugs(context.Context, int64) ([]string, error) {
	return a.slugs, nil
}
func (a *articleStore) Catalog(context.Context, int64) ([]CatalogTask, error)  { return a.catalog, nil }
func (a *articleStore) TaskArticles(context.Context, int64) ([]Article, error) { return a.arts, nil }

func TestReadingMinutes(t *testing.T) {
	for _, c := range []struct {
		words, want int
	}{{0, 1}, {1, 1}, {200, 1}, {201, 2}, {1000, 5}} {
		if got := ReadingMinutes(strings.Repeat("слово ", c.words)); got != c.want {
			t.Errorf("%d words: %d min, want %d", c.words, got, c.want)
		}
	}
}

func TestArticleListsOnlyPublishedLinkedTasks(t *testing.T) {
	now := time.Now()
	st := &articleStore{
		article: Article{ID: 1, Slug: "robots", Body: Text{UK: strings.Repeat("слово ", 450), EN: "short"}},
		slugs:   []string{"backup", "hidden"},
		catalog: []CatalogTask{{Slug: "backup", Questions: 1, Solved: 1}, {Slug: "other"}},
	}
	s := newSvc(&fakeStore{}, &now)
	s.store = st
	pg, err := s.Article(context.Background(), "robots", 7, "uk")
	if err != nil || pg.Minutes != 3 || len(pg.Tasks) != 1 || pg.Tasks[0].Slug != "backup" || pg.Tasks[0].Status() != "done" || pg.Guest {
		t.Fatalf("%+v %v", pg, err)
	}
	// "hidden" is not in the catalog: it is not published, so it is not listed.
	if pg, _ = s.Article(context.Background(), "robots", 0, "en"); pg.Minutes != 1 || !pg.Guest {
		t.Fatalf("english, guest: %+v", pg)
	}
	if _, err := s.Article(context.Background(), "missing", 0, "uk"); err != ErrNotFound {
		t.Fatalf("missing: %v", err)
	}
}

func TestTaskPageHasArticlesForEverybodyAndFilesForTheSignedIn(t *testing.T) {
	now := time.Now()
	st := &articleStore{arts: []Article{{Slug: "robots", Title: Text{UK: "Robots"}, Body: Text{UK: strings.Repeat("a ", 401)}}}}
	st.fakeStore = *newFake()
	s := newSvc(&fakeStore{}, &now)
	s.store = st
	guest, err := s.Page(context.Background(), "t", 0)
	if err != nil || len(guest.Articles) != 1 || guest.Articles[0].Minutes("uk") != 3 || len(guest.Files) != 0 {
		t.Fatalf("guest: %+v %v", guest, err)
	}
	user, _ := s.Page(context.Background(), "t", 5)
	if len(user.Files) != 1 || user.Files[0].Name != "a.txt" {
		t.Fatalf("signed in: %+v", user.Files)
	}
	if user.Files[0].Key != "" {
		t.Error("where the bytes are must not leave the service")
	}
}

func TestArticleRefMinutesFallsBackToTheShownLanguage(t *testing.T) {
	r := ArticleRef{WordsEN: 0, WordsUK: 450}
	if r.Minutes("en") != 3 || r.Minutes("uk") != 3 {
		t.Errorf("%d %d", r.Minutes("en"), r.Minutes("uk"))
	}
	if (ArticleRef{}).Minutes("uk") != 1 {
		t.Error("never below one minute")
	}
}
