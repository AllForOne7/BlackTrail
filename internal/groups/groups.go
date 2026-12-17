// Package groups holds the rules of study groups: a class or a course group
// that the report of the teacher is read for. Administrators make and change
// groups and put people in them; a person may also choose their own group.
// It knows nothing about HTTP or SQL.
package groups

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

var (
	// ErrNotFound is returned for a group or an account that does not exist, and
	// for anybody who may not use the page: it does not exist for them.
	ErrNotFound = errors.New("not found")
	// ErrName means the name is empty, too long or has control characters.
	ErrName = errors.New("group name is not valid")
	// ErrNameTaken means another group has the name, in any letter case.
	ErrNameTaken = errors.New("group name is taken")
	// ErrTooMany means there are MaxGroups groups already.
	ErrTooMany = errors.New("too many groups")
)

// Limits.
const (
	MaxNameRunes = 60
	// MaxGroups keeps a page that lists every group, and a menu, usable.
	MaxGroups = 200
	// MaxAddAtOnce is how many nicknames may be given in one go.
	MaxAddAtOnce = 200
)

// Actor is the person who acts.
type Actor struct {
	ID           int64
	Handle, Role string
}

// Group is a group with the number of people in it.
type Group struct {
	ID      int64
	Name    string
	Members int
}

// Member is a person in a group.
type Member struct {
	ID     int64
	Handle string
	Role   string
}

// Store is the storage. Every method that changes something writes the entry of
// the journal in the same transaction.
type Store interface {
	List(ctx context.Context) ([]Group, error)
	// Group returns a group with its people; ErrNotFound.
	Group(ctx context.Context, id int64) (Group, []Member, error)
	// Create returns ErrNameTaken, and ErrTooMany at MaxGroups groups.
	Create(ctx context.Context, name string, a Actor) (int64, error)
	Rename(ctx context.Context, id int64, name string, a Actor) error
	Delete(ctx context.Context, id int64, a Actor) error
	// AddMembers puts the accounts with these nicknames in the group, whatever
	// group they were in. It returns how many were put and the nicknames that
	// no account has.
	AddMembers(ctx context.Context, id int64, handles []string, a Actor) (added int, missing []string, err error)
	// Move puts one account in a group, or in none when groupID is 0.
	Move(ctx context.Context, userID, groupID int64, a Actor) error
	// Of returns the group of an account, 0 for none.
	Of(ctx context.Context, userID int64) (int64, error)
}

// Service is the rules of groups.
type Service struct{ store Store }

// NewService returns the rules on top of a store.
func NewService(s Store) *Service { return &Service{s} }

func gate(a Actor) error {
	if a.ID == 0 || a.Role != "admin" {
		return ErrNotFound
	}
	return nil
}

// CleanName trims a name and checks it.
func CleanName(s string) (string, error) {
	s = strings.TrimSpace(s)
	if s == "" || utf8.RuneCountInString(s) > MaxNameRunes || !utf8.ValidString(s) {
		return "", ErrName
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return "", ErrName
		}
	}
	return s, nil
}

// Choices lists the groups a signed-in person may choose from.
func (s *Service) Choices(ctx context.Context, a Actor) ([]Group, error) {
	if a.ID == 0 {
		return nil, ErrNotFound
	}
	return s.store.List(ctx)
}

// List lists the groups with their sizes, for the administrator.
func (s *Service) List(ctx context.Context, a Actor) ([]Group, error) {
	if err := gate(a); err != nil {
		return nil, err
	}
	return s.store.List(ctx)
}

// Group returns one group with its people.
func (s *Service) Group(ctx context.Context, a Actor, id int64) (Group, []Member, error) {
	if err := gate(a); err != nil {
		return Group{}, nil, err
	}
	return s.store.Group(ctx, id)
}

// Create makes a group.
func (s *Service) Create(ctx context.Context, a Actor, name string) (int64, error) {
	if err := gate(a); err != nil {
		return 0, err
	}
	name, err := CleanName(name)
	if err != nil {
		return 0, err
	}
	return s.store.Create(ctx, name, a)
}

// Rename changes the name of a group.
func (s *Service) Rename(ctx context.Context, a Actor, id int64, name string) error {
	if err := gate(a); err != nil {
		return err
	}
	name, err := CleanName(name)
	if err != nil {
		return err
	}
	return s.store.Rename(ctx, id, name, a)
}

// Delete removes a group; its people stay and are in no group.
func (s *Service) Delete(ctx context.Context, a Actor, id int64) error {
	if err := gate(a); err != nil {
		return err
	}
	return s.store.Delete(ctx, id, a)
}

// Nicknames reads a list of nicknames separated by lines, spaces, commas or
// semicolons. Repeats are dropped, and so is everything past MaxAddAtOnce.
func Nicknames(text string) []string {
	seen := map[string]bool{}
	var out []string
	for _, f := range strings.FieldsFunc(text, func(r rune) bool {
		return unicode.IsSpace(r) || r == ',' || r == ';'
	}) {
		key := strings.ToLower(f)
		if seen[key] || len(out) == MaxAddAtOnce {
			continue
		}
		seen[key] = true
		out = append(out, f)
	}
	return out
}

// AddMembers puts people in a group by nickname.
func (s *Service) AddMembers(ctx context.Context, a Actor, id int64, text string) (added int, missing []string, err error) {
	if err := gate(a); err != nil {
		return 0, nil, err
	}
	handles := Nicknames(text)
	if len(handles) == 0 {
		return 0, nil, nil
	}
	return s.store.AddMembers(ctx, id, handles, a)
}

// Move puts one account in a group (groupID 0: in none). An administrator may
// move anybody.
func (s *Service) Move(ctx context.Context, a Actor, userID, groupID int64) error {
	if err := gate(a); err != nil {
		return err
	}
	return s.store.Move(ctx, userID, max(groupID, 0), a)
}

// Choose lets a person pick their own group (0: none).
func (s *Service) Choose(ctx context.Context, a Actor, groupID int64) error {
	if a.ID == 0 {
		return ErrNotFound
	}
	return s.store.Move(ctx, a.ID, max(groupID, 0), a)
}

// Of returns the group of the account that asks.
func (s *Service) Of(ctx context.Context, a Actor) (int64, error) {
	if a.ID == 0 {
		return 0, ErrNotFound
	}
	return s.store.Of(ctx, a.ID)
}
