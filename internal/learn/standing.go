package learn

import (
	"context"
	"regexp"
	"time"
)

// How many people the leaderboard shows, and how many recent tasks a profile lists.
const (
	BoardSize   = 100
	RecentLimit = 10
)

// handleShape is the same rule the registration applies. A text that does not
// fit it is no person, and is not even sent to the database.
var handleShape = regexp.MustCompile(`^[A-Za-z0-9_.-]{3,32}$`)

// Account is what a public profile knows about a person. The role is left out
// on purpose: the page must not tell who is an author or an admin.
type Account struct {
	ID     int64
	Handle string
	About  string
	Joined time.Time
}

// BoardRow is one line of the leaderboard.
type BoardRow struct {
	Rank   int
	ID     int64
	Handle string
	Points int
	Solves int
	LastAt time.Time
}

// Board is the leaderboard. Me is set when the signed-in student has points but
// is not among the rows shown.
type Board struct {
	Rows []BoardRow
	Me   *BoardRow
	// MyID is the viewer, so the page can mark the row. 0 for a guest.
	MyID int64
}

// RecentSolve is a published task the person has answered in lately.
type RecentSolve struct {
	Slug   string
	Title  Text
	Track  string
	Points int
	At     time.Time
}

// TrackProgress is how far a person has gone in one track.
type TrackProgress struct {
	Track string
	Done  int
	Total int
	// Now is the first topic that is not finished, for "go on".
	Now      string
	NowTitle Text
}

// FinishedTopic is a topic whose tasks are all done.
type FinishedTopic struct {
	Slug  string
	Track string
	Title Text
}

// Profile is a person with the progress. For a stranger and for the owner it is
// the same data: nothing private is in it.
type Profile struct {
	Account
	Points int
	Solves int
	// Rank is the place among the students, 0 when the person is not ranked
	// (not a student, or no points yet).
	Rank     int
	Recent   []RecentSolve
	Tracks   []TrackProgress
	Finished []FinishedTopic
}

// Leaderboard returns the best BoardSize students. viewer is the signed-in
// person, 0 for a guest; a student below the list still sees their own place.
func (s *Service) Leaderboard(ctx context.Context, viewer int64) (Board, error) {
	rows, err := s.store.Leaderboard(ctx, BoardSize)
	if err != nil {
		return Board{}, err
	}
	b := Board{Rows: rows, MyID: viewer}
	for i := range b.Rows {
		b.Rows[i].Rank = i + 1
	}
	if viewer == 0 {
		return b, nil
	}
	for _, r := range rows {
		if r.ID == viewer {
			return b, nil
		}
	}
	rank, err := s.store.Rank(ctx, viewer)
	if err != nil || rank == 0 {
		return b, err
	}
	points, solves, err := s.store.Totals(ctx, viewer)
	if err != nil {
		return b, err
	}
	acc, err := s.store.PublicByID(ctx, viewer)
	if err != nil {
		return b, err
	}
	b.Me = &BoardRow{Rank: rank, ID: viewer, Handle: acc.Handle, Points: points, Solves: solves}
	return b, nil
}

// ProfileOf returns the public profile of a person by nick. Anything that is
// not an active account, or not shaped like a nick, is ErrNotFound.
func (s *Service) ProfileOf(ctx context.Context, handle string) (Profile, error) {
	if !handleShape.MatchString(handle) {
		return Profile{}, ErrNotFound
	}
	acc, err := s.store.PublicByHandle(ctx, handle)
	if err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, acc)
}

// Me returns the profile of the signed-in person. A person who was removed
// meanwhile is ErrNotFound.
func (s *Service) Me(ctx context.Context, userID int64) (Profile, error) {
	acc, err := s.store.PublicByID(ctx, userID)
	if err != nil {
		return Profile{}, err
	}
	return s.profile(ctx, acc)
}

func (s *Service) profile(ctx context.Context, acc Account) (Profile, error) {
	p := Profile{Account: acc}
	var err error
	if p.Points, p.Solves, err = s.store.Totals(ctx, acc.ID); err != nil {
		return Profile{}, err
	}
	if p.Points > 0 {
		if p.Rank, err = s.store.Rank(ctx, acc.ID); err != nil {
			return Profile{}, err
		}
	}
	if p.Recent, err = s.store.RecentSolves(ctx, acc.ID, RecentLimit); err != nil {
		return Profile{}, err
	}
	topics, err := s.topics(ctx, acc.ID)
	if err != nil {
		return Profile{}, err
	}
	for _, track := range Tracks {
		tp := TrackProgress{Track: track}
		for _, t := range topics {
			if t.Track != track {
				continue
			}
			tp.Total += len(t.Tasks)
			tp.Done += t.Done()
			switch {
			case len(t.Tasks) > 0 && t.Done() == len(t.Tasks):
				p.Finished = append(p.Finished, FinishedTopic{Slug: t.Slug, Track: track, Title: t.Title})
			case tp.Now == "" && len(t.Tasks) > 0:
				tp.Now, tp.NowTitle = t.Slug, t.Title
			}
		}
		p.Tracks = append(p.Tracks, tp)
	}
	return p, nil
}
