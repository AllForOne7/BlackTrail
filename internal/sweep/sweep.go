// Package sweep finds the files that lie in the storage with no record in the
// database, and removes them when it is safe. It also checks the other way:
// records whose bytes are gone. A file that is being uploaded right now, a
// file that is too young to judge, and anything that is not a stored file are
// never touched.
package sweep

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/files"
)

// Disk is the storage of the bytes.
type Disk interface {
	List() ([]files.Entry, error)
	Stat(key string) (files.Entry, bool, error)
	Remove(key string) error
	// RemoveTemp deletes a leftover of an upload that never finished.
	RemoveTemp(name string) error
}

// Ref is a record that points at stored bytes.
type Ref struct {
	Kind string // "file" or "image"
	ID   int64
	Key  string
}

// Store is what the sweep needs from the database.
type Store interface {
	// Referenced says which of the keys have a record.
	Referenced(ctx context.Context, keys []string) (map[string]bool, error)
	// Refs lists the records after the given one in a fixed order (kind, then
	// id), at most limit; the zero Ref starts from the beginning.
	Refs(ctx context.Context, after Ref, limit int) ([]Ref, error)
	// TryLock takes the lock of the sweep that is shared by every server over
	// this database. ok is false when another sweep is running.
	TryLock(ctx context.Context) (unlock func(), ok bool, err error)
	// Audit records a run that a person asked for.
	Audit(ctx context.Context, a Actor, action string, details map[string]any) error
}

// ErrNotFound is returned to anybody who may not run a sweep: the pages do not exist for them.
var ErrNotFound = errors.New("not found")

// Actor is who asks for a run: an administrator, or the command line.
type Actor struct {
	ID           int64
	Handle, Role string
	CLI          bool
}

func (a Actor) allowed() bool { return a.CLI || a.Role == "admin" }

// DefaultMinAge is how old a file must be before it can be judged an orphan.
const DefaultMinAge = 24 * time.Hour

const (
	batch = 500
	// MaxListed bounds the list of orphans in a report.
	MaxListed = 200
	// A run that would remove more than half of the files, and more than
	// refusalMin of them, is refused unless it is forced: that looks like the
	// wrong database or a failed restore, not like garbage.
	refusalMin = 20
)

// Options are the parts of a Service.
type Options struct {
	Disk   Disk
	Store  Store
	Log    *slog.Logger
	MinAge time.Duration
	Now    func() time.Time
}

// Service runs sweeps.
type Service struct {
	disk   Disk
	store  Store
	log    *slog.Logger
	minAge time.Duration
	now    func() time.Time
	mu     sync.Mutex // one sweep at a time in this process
}

// NewService returns a Service. The minimum age is never below one hour.
func NewService(o Options) *Service {
	s := &Service{disk: o.Disk, store: o.Store, log: o.Log, minAge: o.MinAge, now: o.Now}
	if s.minAge < time.Hour {
		s.minAge = DefaultMinAge
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.log == nil {
		s.log = slog.Default()
	}
	return s
}

// MinAge is the waiting period of a file.
func (s *Service) MinAge() time.Duration { return s.minAge }

// Orphan is a file with no record.
type Orphan struct {
	Name    string
	Size    int64
	ModTime time.Time
	Temp    bool // a leftover of an upload that never finished
}

// Report is the result of a sweep.
type Report struct {
	Delete bool // false: nothing was removed, only looked at
	// Counts of what was found in the directory.
	Scanned    int // everything in it
	Foreign    int // not a stored file: other names, directories, links; never touched
	Young      int // too new to judge, includes uploads in progress
	Referenced int // has a record
	Orphans    int
	OrphanSize int64
	StaleTemp  int // part of Orphans: leftovers of uploads
	Listed     []Orphan
	// What was done.
	Removed     int
	RemovedSize int64
	Failed      int
	// Refused is not empty when a delete run stopped before removing anything.
	Refused string
	// Busy is true when another sweep was running and this one did nothing.
	Busy bool
	At   time.Time
}

// Refusals.
const (
	RefusedSuspicious = "suspicious"
)

// Mode is how a run behaves.
type Mode struct {
	// Delete removes what is found. Without it the run only reports.
	Delete bool
	// Force lets a delete run remove more than half of the files.
	Force bool
}

func isTemp(name string) bool { return files.IsTemp(name) }

// Run looks at the storage and, in delete mode, removes the confirmed orphans.
// Order matters: the directory is listed first and the database is asked after,
// so a file that appears in between is either seen with its record or too young.
func (s *Service) Run(ctx context.Context, m Mode) (Report, error) {
	rep := Report{Delete: m.Delete, At: s.now()}
	if !s.mu.TryLock() {
		rep.Busy = true
		return rep, nil
	}
	defer s.mu.Unlock()
	unlock, ok, err := s.store.TryLock(ctx)
	if err != nil {
		return rep, fmt.Errorf("taking the lock of the sweep: %w", err)
	}
	if !ok {
		rep.Busy = true
		return rep, nil
	}
	defer unlock()

	list, err := s.disk.List()
	if err != nil {
		return rep, err
	}
	cutoff := rep.At.Add(-s.minAge)
	var candidates []files.Entry
	var stale []files.Entry
	storedFiles := 0
	for _, e := range list {
		rep.Scanned++
		switch {
		case !e.Regular:
			rep.Foreign++
		case isTemp(e.Name):
			if e.ModTime.After(cutoff) {
				rep.Young++
			} else {
				stale = append(stale, e)
			}
		case !files.ValidKey(e.Name):
			rep.Foreign++
		default:
			storedFiles++
			if e.ModTime.After(cutoff) {
				rep.Young++
			} else {
				candidates = append(candidates, e)
			}
		}
	}
	var orphans []files.Entry
	for i := 0; i < len(candidates); i += batch {
		chunk := candidates[i:min(i+batch, len(candidates))]
		keys := make([]string, len(chunk))
		for j, e := range chunk {
			keys[j] = e.Name
		}
		known, err := s.store.Referenced(ctx, keys)
		if err != nil {
			return rep, fmt.Errorf("asking which files have a record: %w", err)
		}
		for _, e := range chunk {
			if known[e.Name] {
				rep.Referenced++
			} else {
				orphans = append(orphans, e)
			}
		}
	}
	for _, e := range stale {
		rep.StaleTemp++
		orphans = append(orphans, e)
	}
	sort.Slice(orphans, func(i, j int) bool { return orphans[i].Name < orphans[j].Name })
	for _, e := range orphans {
		rep.Orphans++
		rep.OrphanSize += e.Size
		if len(rep.Listed) < MaxListed {
			rep.Listed = append(rep.Listed, Orphan{Name: e.Name, Size: e.Size, ModTime: e.ModTime, Temp: isTemp(e.Name)})
		}
	}
	if !m.Delete || len(orphans) == 0 {
		s.logReport(rep)
		return rep, nil
	}
	// A database that knows almost none of the files is more likely the wrong
	// database or a failed restore than a storage full of garbage.
	if !m.Force && len(orphans)-len(stale) > refusalMin && (len(orphans)-len(stale))*2 > storedFiles {
		rep.Refused = RefusedSuspicious
		s.logReport(rep)
		return rep, nil
	}
	for _, e := range orphans {
		if err := ctx.Err(); err != nil {
			return rep, err
		}
		if s.remove(ctx, e, cutoff) {
			rep.Removed++
			rep.RemovedSize += e.Size
		} else {
			rep.Failed++
		}
	}
	s.logReport(rep)
	return rep, nil
}

// remove deletes one orphan after looking again: it must still be the same
// plain file, still old, and still without a record.
func (s *Service) remove(ctx context.Context, e files.Entry, cutoff time.Time) bool {
	if isTemp(e.Name) {
		if e.ModTime.After(cutoff) {
			return false
		}
		if err := s.disk.RemoveTemp(e.Name); err != nil {
			s.log.Error("removing a leftover upload failed", "error", err)
			return false
		}
		return true
	}
	now, exists, err := s.disk.Stat(e.Name)
	if err != nil || !exists {
		return false // gone already, or cannot tell: leave it
	}
	if now.ModTime.After(cutoff) || !now.ModTime.Equal(e.ModTime) || now.Size != e.Size {
		return false // it changed since the listing
	}
	known, err := s.store.Referenced(ctx, []string{e.Name})
	if err != nil || known[e.Name] {
		return false
	}
	if err := s.disk.Remove(e.Name); err != nil {
		s.log.Error("removing an orphan failed", "error", err)
		return false
	}
	return true
}

func (s *Service) logReport(r Report) {
	s.log.Info("storage sweep", "delete", r.Delete, "scanned", r.Scanned, "referenced", r.Referenced, "young", r.Young, "foreign", r.Foreign,
		"orphans", r.Orphans, "orphan_bytes", r.OrphanSize, "stale_temp", r.StaleTemp, "removed", r.Removed, "failed", r.Failed, "refused", r.Refused)
}

// Problem is a record whose bytes are not in the storage.
type Problem struct {
	Ref
	Reason string // "missing" or "not a plain file"
}

// VerifyReport is the result of Verify.
type VerifyReport struct {
	Checked int
	Missing []Problem
	// Truncated is true when the list of problems was cut at MaxListed.
	Truncated bool
	Count     int // all problems, also those not listed
}

// Verify checks that every record has its bytes. It only reads.
func (s *Service) Verify(ctx context.Context) (VerifyReport, error) {
	var rep VerifyReport
	var after Ref
	for {
		refs, err := s.store.Refs(ctx, after, batch)
		if err != nil {
			return rep, fmt.Errorf("listing records: %w", err)
		}
		if len(refs) == 0 {
			return rep, nil
		}
		for _, r := range refs {
			rep.Checked++
			e, ok, err := s.disk.Stat(r.Key)
			if err != nil {
				return rep, err
			}
			reason := ""
			switch {
			case !ok && e.Name == "":
				reason = "missing"
			case !ok:
				reason = "not a plain file"
			}
			if reason != "" {
				rep.Count++
				if len(rep.Missing) < MaxListed {
					rep.Missing = append(rep.Missing, Problem{Ref: r, Reason: reason})
				} else {
					rep.Truncated = true
				}
			}
		}
		after = refs[len(refs)-1]
		if err := ctx.Err(); err != nil {
			return rep, err
		}
	}
}

// RunAs is Run for a person: only an administrator or the command line may ask,
// and the run is written to the journal of changes with its counts.
func (s *Service) RunAs(ctx context.Context, a Actor, m Mode) (Report, error) {
	if !a.allowed() {
		return Report{}, ErrNotFound
	}
	rep, err := s.Run(ctx, m)
	if err != nil || rep.Busy {
		return rep, err
	}
	action := "storage.check"
	if m.Delete {
		action = "storage.clean"
	}
	details := map[string]any{"scanned": rep.Scanned, "orphans": rep.Orphans, "removed": rep.Removed, "failed": rep.Failed, "forced": m.Force}
	if rep.Refused != "" {
		details["refused"] = rep.Refused
	}
	if err := s.store.Audit(ctx, a, action, details); err != nil {
		return rep, fmt.Errorf("writing the journal: %w", err)
	}
	return rep, nil
}

// VerifyAs is Verify for a person; it needs the same right but writes nothing.
func (s *Service) VerifyAs(ctx context.Context, a Actor) (VerifyReport, error) {
	if !a.allowed() {
		return VerifyReport{}, ErrNotFound
	}
	return s.Verify(ctx)
}
