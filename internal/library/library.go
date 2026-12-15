// Package library holds the rules of the shared library of files and pictures:
// the one place where an administrator sees everything that was uploaded, what
// it is linked to, and removes what nothing needs. A file is stored once, under
// one record, and belongs to one task or one article; the library only looks
// at those records.
package library

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

// Kinds of item.
const (
	File  = "file"  // an attachment of a task
	Image = "image" // a picture of an article
)

// Errors of the library.
var (
	// ErrNotFound is returned for a missing item and for anybody who is not an administrator.
	ErrNotFound = errors.New("not found")
	// ErrInUse is returned when the item is still needed; Reason says why.
	ErrInUse = errors.New("the item is in use")
)

// Reasons for which an item is not removed.
const (
	ReasonPublished  = "published"  // a file of a published task
	ReasonArchived   = "archived"   // a file of an archived task
	ReasonReferenced = "referenced" // a picture that the text of its article shows
)

// InUseError says which rule stopped the removal.
type InUseError struct{ Reason string }

func (e *InUseError) Error() string   { return "the item is in use: " + e.Reason }
func (e *InUseError) Is(t error) bool { return t == ErrInUse }

const (
	// PageSize is the number of items on a page.
	PageSize = 30
	maxPage  = 2000
)

// Sorts.
const (
	SortNew  = "new"
	SortSize = "size"
	SortName = "name"
)

// Actor is the person who asks.
type Actor struct {
	ID           int64
	Handle, Role string
}

// Item is a file or a picture with its links.
type Item struct {
	Kind        string
	ID          int64
	Name        string // empty for a picture uploaded before names were kept
	ContentType string // pictures only
	Size        int64
	At          time.Time
	UploaderID  int64 // 0: unknown, or the person is gone
	Uploader    string
	// The task or the article the item belongs to.
	ParentID     int64
	ParentSlug   string
	ParentTitle  learn.Text
	ParentStatus string
	// Referenced is true for a picture that the text of its article shows.
	Referenced bool
	// Key is where the bytes are. It is for opening the file and never reaches a page.
	Key string
}

// Filter selects items.
type Filter struct {
	Query string
	Type  string // "", "file", "image", or the format of a picture: png, jpeg, gif, webp
	Sort  string
	Page  int
}

// Totals are the counts of the whole library, whatever the filter.
type Totals struct {
	Files, Images         int
	FileBytes, ImageBytes int64
}

// List is a page of items.
type List struct {
	Items     []Item
	Total     int // matching the filter
	Totals    Totals
	Page      int
	PageCount int
	Filter    Filter
}

// Removed is what a removal gives back: the key of the bytes, which the caller deletes.
type Removed struct {
	Key  string
	Item Item
}

// Store is what the rules need from the database.
type Store interface {
	List(ctx context.Context, f Filter, limit, offset int) ([]Item, int, Totals, error)
	// Find returns one item with its key.
	Find(ctx context.Context, kind string, id int64) (Item, error)
	// Remove deletes the record in one transaction after the checks, so that a
	// task cannot be published between the check and the deletion. It returns
	// *InUseError when the item is needed.
	Remove(ctx context.Context, kind string, id int64, actor Actor) (Removed, error)
}

// Service is the rules of the library.
type Service struct{ store Store }

// NewService returns the rules on top of the store.
func NewService(s Store) *Service { return &Service{store: s} }

func gate(a Actor) error {
	if a.Role != "admin" {
		return ErrNotFound
	}
	return nil
}

var formats = map[string]bool{"png": true, "jpeg": true, "gif": true, "webp": true}

// List returns a page of items.
func (s *Service) List(ctx context.Context, a Actor, f Filter) (List, error) {
	if err := gate(a); err != nil {
		return List{}, err
	}
	f.Query = strings.TrimSpace(f.Query)
	if utf8.RuneCountInString(f.Query) > 100 {
		f.Query = string([]rune(f.Query)[:100])
	}
	if f.Type != File && f.Type != Image && !formats[f.Type] {
		f.Type = ""
	}
	switch f.Sort {
	case SortNew, SortSize, SortName:
	default:
		f.Sort = SortNew
	}
	f.Page = min(max(f.Page, 1), maxPage)
	items, total, totals, err := s.store.List(ctx, f, PageSize, (f.Page-1)*PageSize)
	if err != nil {
		return List{}, err
	}
	return List{Items: items, Total: total, Totals: totals, Page: f.Page, PageCount: max((total+PageSize-1)/PageSize, 1), Filter: f}, nil
}

// Find returns an item to show or download.
func (s *Service) Find(ctx context.Context, a Actor, kind string, id int64) (Item, error) {
	if err := gate(a); err != nil {
		return Item{}, err
	}
	if (kind != File && kind != Image) || id <= 0 {
		return Item{}, ErrNotFound
	}
	return s.store.Find(ctx, kind, id)
}

// Remove deletes an unused item. The bytes are not touched here: the caller
// removes them after the record is gone, and a failure there leaves an orphan
// that the sweep finds, never a record without bytes.
func (s *Service) Remove(ctx context.Context, a Actor, kind string, id int64) (Removed, error) {
	if err := gate(a); err != nil {
		return Removed{}, err
	}
	if (kind != File && kind != Image) || id <= 0 {
		return Removed{}, ErrNotFound
	}
	return s.store.Remove(ctx, kind, id, a)
}
