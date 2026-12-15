package learn

import (
	"context"
	"testing"
	"time"
)

type topicStore struct {
	fakeStore
	topics  []Topic
	catalog []CatalogTask
	arts    []TopicArticle
}

func (s *topicStore) Topics(context.Context) ([]Topic, error) {
	return append([]Topic(nil), s.topics...), nil // the service fills them in, so hand out copies
}
func (s *topicStore) Catalog(_ context.Context, userID int64) ([]CatalogTask, error) {
	out := append([]CatalogTask(nil), s.catalog...)
	if userID == 0 {
		for i := range out {
			out[i].Solved, out[i].Earned = 0, 0
		}
	}
	return out, nil
}
func (s *topicStore) TopicArticles(context.Context) ([]TopicArticle, error) { return s.arts, nil }

func trackSvc(t *testing.T) *Service {
	t.Helper()
	now := time.Now()
	s := newSvc(&fakeStore{}, &now)
	s.store = &topicStore{
		topics: []Topic{
			{Slug: "web", Track: "attack"}, {Slug: "paths", Track: "attack"}, {Slug: "empty", Track: "attack"}, {Slug: "logs", Track: "defence"},
		},
		catalog: []CatalogTask{
			{Slug: "a", TopicSlug: "web", Questions: 1, Solved: 1},
			{Slug: "b", TopicSlug: "web", Questions: 1, Solved: 1},
			{Slug: "c", TopicSlug: "paths", Questions: 1, Solved: 1},
			{Slug: "d", TopicSlug: "paths", Questions: 2, Solved: 1},
			{Slug: "e", TopicSlug: "logs", Questions: 1},
			{Slug: "x", TopicSlug: "unlisted", Questions: 1},
		},
		arts: []TopicArticle{{TopicSlug: "paths", ArticleRef: ArticleRef{Slug: "robots"}}, {TopicSlug: "unlisted", ArticleRef: ArticleRef{Slug: "lost"}}},
	}
	return s
}

func TestTrackKeepsOrderCountsProgressAndMarksWhereToGoOn(t *testing.T) {
	s := trackSvc(t)
	pg, err := s.Track(context.Background(), "attack", 7)
	if err != nil {
		t.Fatal(err)
	}
	if len(pg.Topics) != 3 || pg.Topics[0].Slug != "web" || pg.Topics[1].Slug != "paths" || pg.Topics[2].Slug != "empty" {
		t.Fatalf("topics: %+v", pg.Topics)
	}
	if pg.Total != 4 || pg.Done != 3 {
		t.Errorf("progress %d of %d, want 3 of 4", pg.Done, pg.Total)
	}
	if pg.Now != "paths" {
		t.Errorf("where to go on: %q (a finished topic and an empty one are skipped)", pg.Now)
	}
	if len(pg.Topics[1].Articles) != 1 || pg.Topics[1].Articles[0].Slug != "robots" {
		t.Errorf("articles: %+v", pg.Topics[1].Articles)
	}
	if pg.Topics[0].Done() != 2 || pg.Topics[2].Done() != 0 {
		t.Error("topic progress")
	}
}

func TestTrackForAGuestHasNoProgress(t *testing.T) {
	pg, err := trackSvc(t).Track(context.Background(), "attack", 0)
	if err != nil || !pg.Guest || pg.Done != 0 || pg.Now != "" || pg.Total != 4 {
		t.Fatalf("%+v %v", pg, err)
	}
}

func TestTrackUnknownAndEmpty(t *testing.T) {
	s := trackSvc(t)
	for _, tr := range []string{"", "Attack", "attack ", "../x", "web"} {
		if _, err := s.Track(context.Background(), tr, 1); err != ErrNotFound {
			t.Errorf("%q: %v", tr, err)
		}
	}
	s.store = &topicStore{}
	pg, err := s.Track(context.Background(), "defence", 1)
	if err != nil || len(pg.Topics) != 0 || pg.Track != "defence" {
		t.Errorf("a known track without topics is an empty page: %+v %v", pg, err)
	}
}

func TestTopicPage(t *testing.T) {
	s := trackSvc(t)
	pg, err := s.Topic(context.Background(), "paths", 7)
	if err != nil || len(pg.Topic.Tasks) != 2 || len(pg.Topic.Articles) != 1 || pg.Guest {
		t.Fatalf("%+v %v", pg, err)
	}
	if _, err := s.Topic(context.Background(), "unlisted", 7); err != ErrNotFound {
		t.Errorf("a topic that is not published: %v", err)
	}
	if _, err := s.Topic(context.Background(), "nope", 0); err != ErrNotFound {
		t.Errorf("unknown: %v", err)
	}
}
