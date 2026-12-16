package learn

import (
	"context"
	"slices"
)

// Tracks are the two learning tracks, in the order they are shown.
var Tracks = []string{"attack", "defence"}

// Topic is a published topic with its tasks and articles, in the order the
// author gave them.
type Topic struct {
	Slug        string
	Track       string
	Title       Text
	Description Text
	Tasks       []CatalogTask
	Articles    []TopicArticle
}

// TopicArticle is an article of a topic.
type TopicArticle struct {
	ArticleRef
	TopicSlug string
}

// Gradable is the number of tasks that count towards progress: those with
// questions. A task without them is reading material.
func (t Topic) Gradable() int {
	n := 0
	for _, task := range t.Tasks {
		if task.Questions > 0 {
			n++
		}
	}
	return n
}

// Done is the number of tasks the visitor has finished in the topic.
func (t Topic) Done() int {
	n := 0
	for _, task := range t.Tasks {
		if task.Status() == "done" {
			n++
		}
	}
	return n
}

// TrackPage is a track: its topics in order and the progress of the visitor.
type TrackPage struct {
	Track  string
	Topics []Topic
	Done   int
	Total  int
	Guest  bool
	// Now is the slug of the first topic that is not finished and has tasks, for
	// a signed-in person. Empty for a guest or when all is done.
	Now string
}

// TopicPage is one topic with its place in the track.
type TopicPage struct {
	Topic Topic
	Guest bool
}

// Store methods used here are in the Store interface (learn.go).

func (s *Service) topics(ctx context.Context, userID int64) ([]Topic, error) {
	base, err := s.store.Topics(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := s.store.Catalog(ctx, userID)
	if err != nil {
		return nil, err
	}
	arts, err := s.store.TopicArticles(ctx)
	if err != nil {
		return nil, err
	}
	idx := make(map[string]int, len(base))
	for i := range base {
		idx[base[i].Slug] = i
	}
	for _, t := range tasks {
		if i, ok := idx[t.TopicSlug]; ok {
			base[i].Tasks = append(base[i].Tasks, t)
		}
	}
	for _, a := range arts {
		if i, ok := idx[a.TopicSlug]; ok {
			base[i].Articles = append(base[i].Articles, a)
		}
	}
	return base, nil
}

// Track returns the topics of a track in order. An unknown track is ErrNotFound;
// a known one without topics is an empty page, not an error.
func (s *Service) Track(ctx context.Context, track string, userID int64) (TrackPage, error) {
	if !slices.Contains(Tracks, track) {
		return TrackPage{}, ErrNotFound
	}
	all, err := s.topics(ctx, userID)
	if err != nil {
		return TrackPage{}, err
	}
	pg := TrackPage{Track: track, Guest: userID == 0}
	for _, t := range all {
		if t.Track != track {
			continue
		}
		pg.Topics = append(pg.Topics, t)
		pg.Total += t.Gradable()
		pg.Done += t.Done()
		if pg.Now == "" && !pg.Guest && t.Done() < t.Gradable() {
			pg.Now = t.Slug
		}
	}
	return pg, nil
}

// Topic returns one published topic.
func (s *Service) Topic(ctx context.Context, slug string, userID int64) (TopicPage, error) {
	all, err := s.topics(ctx, userID)
	if err != nil {
		return TopicPage{}, err
	}
	for _, t := range all {
		if t.Slug == slug {
			return TopicPage{Topic: t, Guest: userID == 0}, nil
		}
	}
	return TopicPage{}, ErrNotFound
}
