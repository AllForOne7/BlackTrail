package learn

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

type catalogStore struct {
	fakeStore
	rows []CatalogTask
}

func (c *catalogStore) Catalog(_ context.Context, userID int64) ([]CatalogTask, error) {
	out := make([]CatalogTask, len(c.rows))
	copy(out, c.rows)
	if userID == 0 { // the store gives zeros to a guest
		for i := range out {
			out[i].Solved, out[i].Earned = 0, 0
		}
	}
	return out, nil
}

func sampleCatalog() *catalogStore {
	row := func(slug, track, topic string, diff, points, qs, solved int, title Text) CatalogTask {
		return CatalogTask{Slug: slug, Track: track, TopicSlug: topic, Difficulty: diff, Points: points, Questions: qs,
			Solved: solved, Earned: solved * 10, Title: title, TopicTitle: Text{EN: topic, UK: topic}}
	}
	return &catalogStore{rows: []CatalogTask{
		row("first-request", "attack", "web", 1, 20, 1, 1, Text{EN: "First request", UK: "Перший запит"}),
		row("backup", "attack", "paths", 2, 100, 2, 1, Text{EN: "Forgotten backup", UK: "Забута копія"}),
		row("cookie", "attack", "paths", 3, 150, 1, 0, Text{EN: "Signed cookie", UK: "Підписана cookie"}),
		row("logs", "defence", "logs", 1, 40, 1, 0, Text{EN: "Who knocked", UK: "Хто стукав"}),
	}}
}

func slugs(c Catalog) []string {
	var out []string
	for _, t := range c.Items {
		out = append(out, t.Slug)
	}
	return out
}

func TestCatalogFilters(t *testing.T) {
	now := time.Now()
	s := newSvc(&fakeStore{}, &now)
	s.store = sampleCatalog()
	ctx := context.Background()
	for _, c := range []struct {
		name string
		f    Filter
		want []string
	}{
		{"everything, in the order of the path", Filter{}, []string{"first-request", "backup", "cookie", "logs"}},
		{"track", Filter{Tracks: []string{"defence"}}, []string{"logs"}},
		{"topic", Filter{Topic: "paths"}, []string{"backup", "cookie"}},
		{"difficulty", Filter{Diffs: []int{1}}, []string{"first-request", "logs"}},
		{"two difficulties", Filter{Diffs: []int{2, 3}}, []string{"backup", "cookie"}},
		{"status done", Filter{Statuses: []string{"done"}}, []string{"first-request"}},
		{"status started", Filter{Statuses: []string{"started"}}, []string{"backup"}},
		{"status new", Filter{Statuses: []string{"new"}}, []string{"cookie", "logs"}},
		{"search in the title", Filter{Query: "BACKUP"}, []string{"backup"}},
		{"search by the other language", Filter{Query: "forgotten"}, []string{"backup"}},
		{"search by cyrillic, any case", Filter{Query: "ЗАБУТА"}, []string{"backup"}},
		{"search by the topic", Filter{Query: "logs"}, []string{"logs"}},
		{"filters add up", Filter{Tracks: []string{"attack"}, Diffs: []int{1}}, []string{"first-request"}},
		{"nothing fits", Filter{Query: "zzz"}, nil},
		{"easy first, stable", Filter{Sort: "easy"}, []string{"first-request", "logs", "backup", "cookie"}},
		{"most points", Filter{Sort: "points"}, []string{"cookie", "backup", "logs", "first-request"}},
		{"unknown values are dropped", Filter{Tracks: []string{"x"}, Diffs: []int{0, 9}, Statuses: []string{"?"}, Sort: "random"},
			[]string{"first-request", "backup", "cookie", "logs"}},
		{"an unknown topic is no filter", Filter{Topic: "nope"}, []string{"first-request", "backup", "cookie", "logs"}},
	} {
		got, err := s.Catalog(ctx, 5, c.f)
		if err != nil || !reflect.DeepEqual(slugs(got), c.want) {
			t.Errorf("%s: %v, want %v (err %v)", c.name, slugs(got), c.want, err)
		}
		if got.Total != 4 {
			t.Errorf("%s: total %d", c.name, got.Total)
		}
	}
}

func TestCatalogTopicsAndGuests(t *testing.T) {
	now := time.Now()
	s := newSvc(&fakeStore{}, &now)
	s.store = sampleCatalog()
	c, _ := s.Catalog(context.Background(), 0, Filter{Statuses: []string{"done"}, Query: "  first   request "})
	// A guest has no status: the status filter does nothing, and no status is given.
	if len(c.Items) != 1 || c.Filter.Statuses != nil || !c.Guest || c.Items[0].Slug != "first-request" {
		t.Fatalf("guest: %+v", c)
	}
	if c.Filter.Query != "first request" {
		t.Errorf("white space in the search must be tidied: %q", c.Filter.Query)
	}
	var topics []string
	for _, tp := range c.Topics {
		topics = append(topics, tp.Slug)
	}
	if !reflect.DeepEqual(topics, []string{"web", "paths", "logs"}) {
		t.Errorf("topics in the order of the path: %v", topics)
	}
}

func TestTaskStatus(t *testing.T) {
	for _, c := range []struct {
		t    CatalogTask
		want string
	}{
		{CatalogTask{Questions: 2}, "new"},
		{CatalogTask{Questions: 2, Solved: 1, Earned: 40}, "started"},
		{CatalogTask{Questions: 2, Solved: 2, Earned: 100}, "done"},
		// Everything that is active is solved, even if an archived question gave points too.
		{CatalogTask{Questions: 1, Solved: 1, Earned: 80}, "done"},
		// Only an archived question was solved: the task has been started, not finished.
		{CatalogTask{Questions: 2, Solved: 0, Earned: 25}, "started"},
		// No questions: reading material, neither new nor done.
		{CatalogTask{Questions: 0}, ""},
	} {
		if got := c.t.Status(); got != c.want {
			t.Errorf("%+v: %s, want %s", c.t, got, c.want)
		}
	}
}

func TestFilterCleanLimitsAndDeduplicates(t *testing.T) {
	f := Filter{Query: strings.Repeat("я", 500), Tracks: []string{"attack", "attack"}, Diffs: []int{2, 2, 3}, Topic: strings.Repeat("a", 200)}.Clean()
	if len([]rune(f.Query)) != MaxQueryLen || len(f.Tracks) != 1 || len(f.Diffs) != 2 || f.Topic != "" || f.Sort != "path" {
		t.Errorf("%+v", f)
	}
	if f.Active() != 4 { // query, one track, two difficulties
		t.Errorf("active %d", f.Active())
	}
}
