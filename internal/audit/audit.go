// Package audit holds the rules of reading the journal of changes: who may
// read it and what of an entry may be shown. The journal is written by the
// code that makes the changes, in the same transaction; nothing here writes.
package audit

import (
	"context"
	"errors"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// ErrNotFound is returned for an entry that does not exist, and for anybody
// who is not an administrator: the pages do not exist for them.
var ErrNotFound = errors.New("not found")

const (
	// PageSize is the number of entries on a page.
	PageSize = 50
	// MaxPage bounds the offset, so that a crafted number does not make the
	// database count a million rows.
	MaxPage = 2000
)

// Actor is the person who asks.
type Actor struct {
	ID           int64
	Handle, Role string
}

// Event is an entry of the journal.
type Event struct {
	ID          int64
	At          time.Time
	ActorID     int64 // 0: the person was deleted, or it was the command line
	ActorHandle string
	Action      string
	TargetType  string
	TargetID    int64 // 0: none
	Details     map[string]any
}

// Filter selects entries.
type Filter struct {
	Actor      string // handle or a part of it
	Action     string
	TargetType string
	TargetID   int64
	From, To   time.Time // From is the start of a day, To the end of a day; zero: open
	Page       int
}

// List is one page of entries.
type List struct {
	Rows      []Event
	Total     int
	Page      int
	PageCount int
	Filter    Filter
}

// Detail is one safe piece of metadata.
type Detail struct{ Key, Value string }

// Store is what the rules need from the database.
type Store interface {
	List(ctx context.Context, f Filter, limit, offset int) ([]Event, int, error)
	Get(ctx context.Context, id int64) (Event, error)
	// Actions lists the kinds of action that are in the journal.
	Actions(ctx context.Context) ([]string, error)
}

// Service is the rules of reading the journal.
type Service struct{ store Store }

// NewService returns the rules on top of the store.
func NewService(s Store) *Service { return &Service{store: s} }

func gate(a Actor) error {
	if a.Role != "admin" {
		return ErrNotFound
	}
	return nil
}

var targetTypes = map[string]bool{"task": true, "topic": true, "article": true, "user": true, "storage": true}

// KnownTarget tells whether t is a kind of object that the journal names.
func KnownTarget(t string) bool { return targetTypes[t] }

// List returns a page of entries, newest first.
func (s *Service) List(ctx context.Context, a Actor, f Filter) (List, error) {
	if err := gate(a); err != nil {
		return List{}, err
	}
	f.Actor = strings.TrimSpace(f.Actor)
	if utf8.RuneCountInString(f.Actor) > 32 {
		f.Actor = string([]rune(f.Actor)[:32])
	}
	f.Action = strings.TrimSpace(f.Action)
	if len(f.Action) > 64 || !actionPattern.MatchString(f.Action) && f.Action != "" {
		f.Action = ""
	}
	if !targetTypes[f.TargetType] {
		f.TargetType = ""
	}
	if f.TargetID < 0 {
		f.TargetID = 0
	}
	if f.TargetType == "" {
		f.TargetID = 0 // a number alone says nothing
	}
	if !f.From.IsZero() && !f.To.IsZero() && f.To.Before(f.From) {
		f.From, f.To = f.To, f.From
	}
	f.Page = min(max(f.Page, 1), MaxPage)
	rows, total, err := s.store.List(ctx, f, PageSize, (f.Page-1)*PageSize)
	if err != nil {
		return List{}, err
	}
	pages := max((total+PageSize-1)/PageSize, 1)
	return List{Rows: rows, Total: total, Page: f.Page, PageCount: pages, Filter: f}, nil
}

var actionPattern = regexp.MustCompile(`^[a-z][a-z0-9_.]*$`)

// Get returns one entry.
func (s *Service) Get(ctx context.Context, a Actor, id int64) (Event, error) {
	if err := gate(a); err != nil {
		return Event{}, err
	}
	if id <= 0 {
		return Event{}, ErrNotFound
	}
	return s.store.Get(ctx, id)
}

// Actions returns the kinds of action for the filter.
func (s *Service) Actions(ctx context.Context, a Actor) ([]string, error) {
	if err := gate(a); err != nil {
		return nil, err
	}
	return s.store.Actions(ctx)
}

// A name that looks like a secret is never shown, whatever its value. The
// writers of the journal do not put such things in, and this keeps it so if one
// of them ever does.
var secretName = regexp.MustCompile(`(?i)pass|secret|token|hash|answer|key|cookie|session|text|body|content`)

const maxValue = 200

// SafeDetails turns the metadata of an entry into lines that may be shown:
// scalars only, sorted by name, long values cut, names that look like secrets
// left out. Nested values are not shown.
func SafeDetails(d map[string]any) []Detail {
	var out []Detail
	for k, v := range d {
		if secretName.MatchString(k) {
			continue
		}
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case float64:
			s = formatFloat(x)
		case bool:
			if x {
				s = "true"
			} else {
				s = "false"
			}
		case nil:
			continue
		default:
			continue
		}
		if utf8.RuneCountInString(s) > maxValue {
			s = string([]rune(s)[:maxValue]) + "…"
		}
		out = append(out, Detail{Key: k, Value: s})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Key < out[j].Key })
	return out
}

func formatFloat(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }
