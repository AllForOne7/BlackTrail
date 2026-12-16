package learn

import (
	"context"
	"errors"
	"testing"
	"time"
)

// Stubs on the shared fake: the older tests do not use the leaderboard.
func (f *fakeStore) Leaderboard(context.Context, int) ([]BoardRow, error) { return nil, nil }
func (f *fakeStore) Totals(context.Context, int64) (int, int, error)      { return 0, 0, nil }
func (f *fakeStore) Rank(context.Context, int64) (int, error)             { return 0, nil }
func (f *fakeStore) PublicByHandle(context.Context, string) (Account, error) {
	return Account{}, ErrNotFound
}
func (f *fakeStore) PublicByID(context.Context, int64) (Account, error) {
	return Account{}, ErrNotFound
}
func (f *fakeStore) RecentSolves(context.Context, int64, int) ([]RecentSolve, error) {
	return nil, nil
}

// standingStore is a small world: a few accounts, their points and the topics.
type standingStore struct {
	fakeStore
	board    []BoardRow
	accounts map[int64]Account
	points   map[int64]int
	ranks    map[int64]int
	topics   []Topic
	tasks    []CatalogTask
	lookups  int
}

func (s *standingStore) Leaderboard(context.Context, int) ([]BoardRow, error) {
	return append([]BoardRow(nil), s.board...), nil
}
func (s *standingStore) Totals(_ context.Context, id int64) (int, int, error) {
	return s.points[id], s.points[id] / 10, nil
}
func (s *standingStore) Rank(_ context.Context, id int64) (int, error) { return s.ranks[id], nil }
func (s *standingStore) PublicByHandle(_ context.Context, h string) (Account, error) {
	s.lookups++
	for _, a := range s.accounts {
		if a.Handle == h {
			return a, nil
		}
	}
	return Account{}, ErrNotFound
}
func (s *standingStore) PublicByID(_ context.Context, id int64) (Account, error) {
	if a, ok := s.accounts[id]; ok {
		return a, nil
	}
	return Account{}, ErrNotFound
}
func (s *standingStore) Topics(context.Context) ([]Topic, error) {
	return append([]Topic(nil), s.topics...), nil
}
func (s *standingStore) Catalog(context.Context, int64) ([]CatalogTask, error) { return s.tasks, nil }

func newStanding() *standingStore {
	return &standingStore{
		accounts: map[int64]Account{
			1: {ID: 1, Handle: "ada", Joined: time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)},
			2: {ID: 2, Handle: "bob"},
			3: {ID: 3, Handle: "cy", About: "hello"},
		},
		points: map[int64]int{1: 300, 2: 200, 3: 40},
		ranks:  map[int64]int{1: 1, 2: 2, 3: 150},
		board:  []BoardRow{{ID: 1, Handle: "ada", Points: 300}, {ID: 2, Handle: "bob", Points: 200}},
		topics: []Topic{
			{Slug: "web", Track: "attack", Title: Text{EN: "Web"}},
			{Slug: "sql", Track: "attack", Title: Text{EN: "SQL"}},
			{Slug: "logs", Track: "defence", Title: Text{EN: "Logs"}},
		},
		tasks: []CatalogTask{
			{Slug: "a", TopicSlug: "web", Track: "attack", Questions: 1, Solved: 1},
			// Reading only: it must not count, or "web" could never be finished.
			{Slug: "read", TopicSlug: "web", Track: "attack"},
			{Slug: "b", TopicSlug: "sql", Track: "attack", Questions: 2, Solved: 1},
			{Slug: "c", TopicSlug: "sql", Track: "attack", Questions: 1},
		},
	}
}

func newStandingSvc(st Store) *Service {
	now := time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC)
	return NewService(Options{Store: st, Key: testKey, Now: func() time.Time { return now }})
}

func TestLeaderboardRanksFollowTheOrder(t *testing.T) {
	b, err := newStandingSvc(newStanding()).Leaderboard(context.Background(), 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(b.Rows) != 2 || b.Rows[0].Rank != 1 || b.Rows[1].Rank != 2 || b.Rows[1].Handle != "bob" {
		t.Fatalf("rows = %+v", b.Rows)
	}
	if b.Me != nil {
		t.Fatalf("a guest has no own row, got %+v", b.Me)
	}
}

func TestLeaderboardShowsOwnPlaceBelowTheList(t *testing.T) {
	ctx, st := context.Background(), newStanding()
	svc := newStandingSvc(st)

	b, _ := svc.Leaderboard(ctx, 3) // cy is rank 150, not in the rows
	if b.Me == nil || b.Me.Rank != 150 || b.Me.Handle != "cy" || b.Me.Points != 40 {
		t.Fatalf("own row = %+v", b.Me)
	}
	b, _ = svc.Leaderboard(ctx, 2) // bob is in the rows: no second line
	if b.Me != nil {
		t.Fatalf("a listed person must not get a second line, got %+v", b.Me)
	}
	st.ranks[3] = 0 // not ranked (an author, or nothing solved)
	b, _ = svc.Leaderboard(ctx, 3)
	if b.Me != nil {
		t.Fatalf("an unranked person must not get a line, got %+v", b.Me)
	}
}

func TestProfileRefusesWhatIsNotANick(t *testing.T) {
	st := newStanding()
	svc := newStandingSvc(st)
	for _, h := range []string{"", "ab", "a b c", "x\x00yz", "ada%00", "../etc", "ada/", string(make([]byte, 40))} {
		if _, err := svc.ProfileOf(context.Background(), h); !errors.Is(err, ErrNotFound) {
			t.Errorf("%q: err = %v, want ErrNotFound", h, err)
		}
	}
	if st.lookups != 0 {
		t.Fatalf("the database was asked %d times about something that is no nick", st.lookups)
	}
	if _, err := svc.ProfileOf(context.Background(), "nobody"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown nick: %v", err)
	}
}

func TestProfileProgressAndRank(t *testing.T) {
	ctx, st := context.Background(), newStanding()
	svc := newStandingSvc(st)

	p, err := svc.ProfileOf(ctx, "ada")
	if err != nil {
		t.Fatal(err)
	}
	if p.Points != 300 || p.Rank != 1 || p.Handle != "ada" {
		t.Fatalf("profile = %+v", p)
	}
	// web is finished (its only task is done); sql is not (a second question is open).
	if len(p.Finished) != 1 || p.Finished[0].Slug != "web" {
		t.Fatalf("finished = %+v", p.Finished)
	}
	var attack TrackProgress
	for _, tp := range p.Tracks {
		if tp.Track == "attack" {
			attack = tp
		}
	}
	if attack.Total != 3 || attack.Done != 1 || attack.Now != "sql" {
		t.Fatalf("attack = %+v", attack)
	}

	// Nothing solved: no place is asked for, the rank stays 0.
	st.points[3] = 0
	p, _ = svc.ProfileOf(ctx, "cy")
	if p.Rank != 0 || p.Points != 0 {
		t.Fatalf("a person without points is not ranked: %+v", p)
	}

	// Me works by id, and a removed or blocked person is not found.
	if me, err := svc.Me(ctx, 2); err != nil || me.Handle != "bob" {
		t.Fatalf("me = %+v, %v", me, err)
	}
	if _, err := svc.Me(ctx, 99); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing account: %v", err)
	}
}
