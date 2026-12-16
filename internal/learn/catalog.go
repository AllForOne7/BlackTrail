package learn

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// MaxQueryLen is the longest search text, in characters. The rest is cut.
const MaxQueryLen = 100

// CatalogTask is one row of the catalog.
type CatalogTask struct {
	Slug       string
	Position   int
	Difficulty int
	Title      Text
	Summary    Text
	TopicSlug  string
	Track      string
	TopicTitle Text
	Questions  int
	Points     int // of the active questions
	Solved     int // active questions solved by the visitor
	Earned     int
}

// Status of a task for one person: "new", "started" or "done". A guest and a task
// without questions have none.
func (t CatalogTask) Status() string {
	switch {
	case t.Questions == 0 && t.Earned == 0:
		return "" // reading only: there is nothing to start or to finish
	case t.Questions > 0 && t.Solved >= t.Questions:
		return "done"
	case t.Solved > 0 || t.Earned > 0:
		return "started"
	}
	return "new"
}

// Filter is what a visitor chose. Unknown values are dropped by Clean.
type Filter struct {
	Query    string
	Tracks   []string // "attack", "defence"
	Topic    string   // slug of a topic, or ""
	Diffs    []int    // 1 to 3
	Statuses []string // "new", "started", "done"
	Sort     string   // "path" (default), "easy" or "points"
}

// Clean returns the filter with only valid values. Duplicates are removed, so
// the number of active filters is honest.
func (f Filter) Clean() Filter {
	q := strings.Join(strings.Fields(f.Query), " ")
	if utf8.RuneCountInString(q) > MaxQueryLen {
		q = string([]rune(q)[:MaxQueryLen])
	}
	out := Filter{Query: q, Topic: f.Topic, Sort: "path"}
	if len(f.Topic) > 80 {
		out.Topic = ""
	}
	if f.Sort == "easy" || f.Sort == "points" {
		out.Sort = f.Sort
	}
	for _, v := range f.Tracks {
		if (v == "attack" || v == "defence") && !slices.Contains(out.Tracks, v) {
			out.Tracks = append(out.Tracks, v)
		}
	}
	for _, v := range f.Diffs {
		if v >= 1 && v <= 3 && !slices.Contains(out.Diffs, v) {
			out.Diffs = append(out.Diffs, v)
		}
	}
	for _, v := range f.Statuses {
		if (v == "new" || v == "started" || v == "done") && !slices.Contains(out.Statuses, v) {
			out.Statuses = append(out.Statuses, v)
		}
	}
	return out
}

// Active is how many filters are set, not counting the sort order.
func (f Filter) Active() int {
	n := len(f.Tracks) + len(f.Diffs) + len(f.Statuses)
	if f.Topic != "" {
		n++
	}
	if f.Query != "" {
		n++
	}
	return n
}

// TopicOption is a topic that has tasks, for the filter.
type TopicOption struct {
	Slug  string
	Title Text
	Track string
}

// Catalog is the answer to one request of the catalog.
type Catalog struct {
	Items  []CatalogTask // after the filter, in the chosen order
	Total  int           // all published tasks, before the filter
	Topics []TopicOption // in the order of the path
	Filter Filter
	Guest  bool
}

// Catalog lists the published tasks that fit the filter. The status of a task
// is a fact about one person, so for a guest the status filter is ignored and
// no status is given.
func (s *Service) Catalog(ctx context.Context, userID int64, f Filter) (Catalog, error) {
	all, err := s.store.Catalog(ctx, userID)
	if err != nil {
		return Catalog{}, err
	}
	f = f.Clean()
	if userID == 0 {
		f.Statuses = nil
	}
	c := Catalog{Total: len(all), Filter: f, Guest: userID == 0}
	seen := map[string]bool{}
	for _, t := range all {
		if !seen[t.TopicSlug] {
			seen[t.TopicSlug] = true
			c.Topics = append(c.Topics, TopicOption{Slug: t.TopicSlug, Title: t.TopicTitle, Track: t.Track})
		}
	}
	// A topic that does not exist is no filter at all, rather than an empty page.
	if f.Topic != "" && !seen[f.Topic] {
		c.Filter.Topic = ""
		f.Topic = ""
	}
	needle := strings.ToLower(f.Query)
	for _, t := range all {
		switch {
		case len(f.Tracks) > 0 && !slices.Contains(f.Tracks, t.Track):
		case f.Topic != "" && t.TopicSlug != f.Topic:
		case len(f.Diffs) > 0 && !slices.Contains(f.Diffs, t.Difficulty):
		case len(f.Statuses) > 0 && !slices.Contains(f.Statuses, t.Status()):
		case needle != "" && !matches(t, needle):
		default:
			c.Items = append(c.Items, t)
		}
	}
	switch f.Sort {
	case "easy":
		slices.SortStableFunc(c.Items, func(a, b CatalogTask) int { return a.Difficulty - b.Difficulty })
	case "points":
		slices.SortStableFunc(c.Items, func(a, b CatalogTask) int { return b.Points - a.Points })
	}
	return c, nil
}

// matches looks for the text in the titles of the task and of its topic, in
// both languages: a person may search in English on a Ukrainian page.
func matches(t CatalogTask, needle string) bool {
	for _, s := range []string{t.Title.EN, t.Title.UK, t.TopicTitle.EN, t.TopicTitle.UK} {
		if strings.Contains(strings.ToLower(s), needle) {
			return true
		}
	}
	return false
}
