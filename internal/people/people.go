// Package people holds the rules of managing accounts: who may change a role,
// block a person or give a new temporary password, and what is written to the
// audit log. It knows nothing about HTTP or SQL.
package people

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/auth"
)

var (
	// ErrNotFound is returned for an account that does not exist, and for
	// anybody who is not an administrator: the pages do not exist for them.
	ErrNotFound = errors.New("not found")
	// ErrSelf is returned when an administrator tries to change their own
	// account here: a slip would lock them out. Their own password and
	// sessions are on the account page.
	ErrSelf = errors.New("not your own account")
	// ErrLastAdmin means the change would leave the platform without an
	// active administrator.
	ErrLastAdmin = errors.New("the last administrator")
	// ErrConfirm means the handle was not typed to confirm a serious change.
	ErrConfirm = errors.New("confirmation does not match")
	// ErrConflict means the account changed after the page had been opened.
	ErrConflict = errors.New("changed meanwhile")
	// ErrRole means the role is not one of the three.
	ErrRole = errors.New("unknown role")
	// ErrHandle means the handle cannot be used.
	ErrHandle = errors.New("handle is not valid")
	// ErrHandleTaken means another account has the handle, in any letter case.
	ErrHandleTaken = errors.New("handle is taken")
)

// Roles, from the lowest.
const (
	Student = "student"
	Author  = "author"
	Admin   = "admin"
)

// States for the list.
const (
	StateActive  = "active"
	StateBlocked = "blocked"
)

const pageSize = 20

// Actor is the administrator who acts.
type Actor struct {
	ID           int64
	Handle, Role string
}

// ValidRole reports whether s is one of the roles.
func ValidRole(s string) bool { return s == Student || s == Author || s == Admin }

// Row is a line of the list.
type Row struct {
	ID         int64
	Handle     string
	Role       string
	Active     bool
	MustChange bool
	CreatedAt  time.Time
	LastSeen   time.Time // zero when no session is left
	Solves     int
}

// Event is a line of the history of an account.
type Event struct {
	At     time.Time
	Actor  string
	Action string
}

// Account is an account as its page shows it. It never holds a password.
type Account struct {
	Row
	UpdatedAt time.Time
	Sessions  int
	Points    int
	Attempts  int // wrong answers of the last 90 days: older ones are deleted
	Tasks     int // written by the person
	Articles  int
	GroupID   int64 // 0: in no group
	Group     string
	History   []Event
}

// Filter selects accounts for the list.
type Filter struct {
	Query string
	Role  string
	State string
	Page  int
}

// List is one page of the list.
type List struct {
	Rows      []Row
	Total     int
	Page      int
	PageCount int
	Filter    Filter
}

// Store is what the rules need from the database. Every method that changes
// something writes the audit entry in the same transaction.
type Store interface {
	List(ctx context.Context, f Filter, limit, offset int) ([]Row, int, error)
	Account(ctx context.Context, id int64) (Account, error)
	// Create adds an account that must change its password at the first sign-in.
	// It returns ErrHandleTaken.
	Create(ctx context.Context, handle, passwordHash, role string, a Actor) (int64, error)
	// SetRole changes the role if it is still from, else ErrConflict. It returns
	// ErrLastAdmin when the last administrator would go.
	SetRole(ctx context.Context, id int64, from, to string, a Actor) error
	// SetActive switches the account on or off. Switching off ends every session.
	// It returns ErrLastAdmin.
	SetActive(ctx context.Context, id int64, active bool, a Actor) error
	// ResetPassword sets a temporary password, demands a change and ends every session.
	ResetPassword(ctx context.Context, id int64, passwordHash string, a Actor) error
	// EndSessions removes every session and says how many there were.
	EndSessions(ctx context.Context, id int64, a Actor) (int, error)
	// Delete erases the account for good in one transaction: the entry of the
	// journal, the sessions, the progress and the attempts go with it, the name
	// in the older entries of the journal becomes a number, and content and
	// files stay without an author. self tells that the person asked for it
	// themselves. It returns ErrLastAdmin.
	Delete(ctx context.Context, id int64, a Actor, self bool) error
}

// Credentials makes temporary passwords. The plain text goes to the person
// who asked and nowhere else; only the hash is stored.
type Credentials interface {
	NewTemporary(ctx context.Context) (password, hash string, err error)
	// Verify checks the password of an account and counts wrong guesses.
	Verify(ctx context.Context, userID int64, password string) error
}

// Options are the parts of a Service.
type Options struct {
	Store Store
	Creds Credentials
}

// Service is the rules of managing accounts.
type Service struct {
	store Store
	creds Credentials
}

// NewService returns the rules on top of the given parts.
func NewService(o Options) *Service { return &Service{store: o.Store, creds: o.Creds} }

// gate lets only administrators in.
func gate(a Actor) error {
	if a.Role != Admin {
		return ErrNotFound
	}
	return nil
}

// List returns a page of accounts.
func (s *Service) List(ctx context.Context, a Actor, f Filter) (List, error) {
	if err := gate(a); err != nil {
		return List{}, err
	}
	f.Query = strings.TrimSpace(f.Query)
	if len([]rune(f.Query)) > 64 {
		f.Query = string([]rune(f.Query)[:64])
	}
	if !ValidRole(f.Role) {
		f.Role = ""
	}
	if f.State != StateActive && f.State != StateBlocked {
		f.State = ""
	}
	f.Page = min(max(f.Page, 1), 100000) // a huge number would overflow the offset
	rows, total, err := s.store.List(ctx, f, pageSize, (f.Page-1)*pageSize)
	if err != nil {
		return List{}, err
	}
	pages := max((total+pageSize-1)/pageSize, 1)
	return List{Rows: rows, Total: total, Page: f.Page, PageCount: pages, Filter: f}, nil
}

// Account returns one account with its history.
func (s *Service) Account(ctx context.Context, a Actor, id int64) (Account, error) {
	if err := gate(a); err != nil {
		return Account{}, err
	}
	return s.store.Account(ctx, id)
}

// Create adds an account and returns the temporary password, which is shown
// once and cannot be read again.
func (s *Service) Create(ctx context.Context, a Actor, handle, role string) (id int64, password string, err error) {
	if err = gate(a); err != nil {
		return 0, "", err
	}
	handle = strings.TrimSpace(handle)
	if !auth.ValidHandle(handle) {
		return 0, "", ErrHandle
	}
	if !ValidRole(role) {
		return 0, "", ErrRole
	}
	password, hash, err := s.creds.NewTemporary(ctx)
	if err != nil {
		return 0, "", err
	}
	if id, err = s.store.Create(ctx, handle, hash, role, a); err != nil {
		return 0, "", err
	}
	return id, password, nil
}

// NeedsTyping tells whether a change of role is serious enough that the
// handle must be typed: giving or taking away the administrator's rights.
func NeedsTyping(from, to string) bool { return (from == Admin) != (to == Admin) }

// SetRole changes a role. Giving or taking away administrator rights needs the
// handle typed in confirm; the check is here and not only on the page.
func (s *Service) SetRole(ctx context.Context, a Actor, id int64, role, confirm string) error {
	if err := gate(a); err != nil {
		return err
	}
	if !ValidRole(role) {
		return ErrRole
	}
	if id == a.ID {
		return ErrSelf
	}
	acc, err := s.store.Account(ctx, id)
	if err != nil {
		return err
	}
	if acc.Role == role {
		return nil
	}
	if NeedsTyping(acc.Role, role) && !strings.EqualFold(strings.TrimSpace(confirm), acc.Handle) {
		return ErrConfirm
	}
	return s.store.SetRole(ctx, id, acc.Role, role, a)
}

// SetActive blocks or unblocks an account.
func (s *Service) SetActive(ctx context.Context, a Actor, id int64, active bool) error {
	if err := gate(a); err != nil {
		return err
	}
	if id == a.ID {
		return ErrSelf
	}
	if _, err := s.store.Account(ctx, id); err != nil {
		return err
	}
	return s.store.SetActive(ctx, id, active, a)
}

// ResetPassword gives the account a new temporary password and ends its
// sessions. The password is returned once.
func (s *Service) ResetPassword(ctx context.Context, a Actor, id int64) (string, error) {
	if err := gate(a); err != nil {
		return "", err
	}
	if id == a.ID {
		return "", ErrSelf
	}
	if _, err := s.store.Account(ctx, id); err != nil {
		return "", err
	}
	password, hash, err := s.creds.NewTemporary(ctx)
	if err != nil {
		return "", err
	}
	if err := s.store.ResetPassword(ctx, id, hash, a); err != nil {
		return "", err
	}
	return password, nil
}

// EndSessions signs the person out everywhere.
func (s *Service) EndSessions(ctx context.Context, a Actor, id int64) (int, error) {
	if err := gate(a); err != nil {
		return 0, err
	}
	if id == a.ID {
		return 0, ErrSelf
	}
	return s.store.EndSessions(ctx, id, a)
}

// Delete erases the account of somebody else. The handle must be typed, the
// check is here and not only on the page; the last administrator stays.
func (s *Service) Delete(ctx context.Context, a Actor, id int64, confirm string) error {
	if err := gate(a); err != nil {
		return err
	}
	if id == a.ID {
		return ErrSelf // one's own account goes through DeleteSelf, with the password
	}
	acc, err := s.store.Account(ctx, id)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), acc.Handle) {
		return ErrConfirm
	}
	return s.store.Delete(ctx, id, a, false)
}

// DeleteSelf erases the account of the person who asks, if they prove it with
// the password and type their handle. It works for every role, not only for
// administrators; the last administrator cannot leave.
func (s *Service) DeleteSelf(ctx context.Context, a Actor, password, confirm string) error {
	if a.ID == 0 {
		return ErrNotFound
	}
	acc, err := s.store.Account(ctx, a.ID)
	if err != nil {
		return err
	}
	if !strings.EqualFold(strings.TrimSpace(confirm), acc.Handle) {
		return ErrConfirm
	}
	if err := s.creds.Verify(ctx, a.ID, password); err != nil {
		return err
	}
	return s.store.Delete(ctx, a.ID, Actor{ID: a.ID, Handle: acc.Handle, Role: acc.Role}, true)
}
