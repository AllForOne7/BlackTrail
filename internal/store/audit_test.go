package store_test

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/AllForOne7/BlackTrail/internal/audit"
	"github.com/AllForOne7/BlackTrail/internal/editor"
	"github.com/AllForOne7/BlackTrail/internal/learn"
	"github.com/AllForOne7/BlackTrail/internal/people"
	"github.com/AllForOne7/BlackTrail/internal/store"
)

func TestJournalCannotBeChangedByTheApplication(t *testing.T) {
	f := newPeopleFixture(t)
	if _, _, err := f.people.Create(ctx, f.admin, "olena", "student"); err != nil {
		t.Fatal(err)
	}
	before := f.count(t, "SELECT count(*) FROM audit_log")
	if before == 0 {
		t.Fatal("the test needs an entry")
	}
	for _, q := range []string{
		"UPDATE audit_log SET action = 'x'",
		"UPDATE audit_log SET actor_handle = 'someone else'",
		"DELETE FROM audit_log",
		"TRUNCATE audit_log",
	} {
		if _, err := f.pool.Exec(ctx, q); err == nil {
			t.Errorf("the application role could run %q", q)
		}
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log"); n != before {
		t.Errorf("entries: %d, were %d", n, before)
	}
}

func TestJournalListFiltersAndEntries(t *testing.T) {
	f := newPeopleFixture(t)
	ed := newEditorOn(t, f.fixture)
	topic, _ := ed.SaveTopic(ctx, ed.adminActor(f), editor.Topic{Track: "attack", Title: learn.Text{UK: "Тема"}}, zero)
	if _, _, err := f.people.Create(ctx, f.admin, "olena", "student"); err != nil {
		t.Fatal(err)
	}
	reader := audit.NewService(store.NewAuditStore(f.store))
	a := audit.Actor{ID: f.admin.ID, Handle: "boss", Role: "admin"}

	all, err := reader.List(ctx, a, audit.Filter{})
	if err != nil || all.Total < 2 {
		t.Fatalf("all: %+v %v", all, err)
	}
	if all.Rows[0].Action != "user.create" {
		t.Errorf("newest first: %s", all.Rows[0].Action)
	}
	for _, c := range []struct {
		name string
		f    audit.Filter
		want int
	}{
		{"by actor", audit.Filter{Actor: "BOS"}, all.Total - 1}, // the first account was made by the command line, as "test"
		{"nobody", audit.Filter{Actor: "zzz"}, 0},
		{"by action", audit.Filter{Action: "topic.create"}, 1},
		{"by target type", audit.Filter{TargetType: "topic"}, 1},
		{"by target", audit.Filter{TargetType: "topic", TargetID: topic.ID}, 1},
		{"another target", audit.Filter{TargetType: "topic", TargetID: topic.ID + 100}, 0},
		{"future", audit.Filter{From: time.Now().Add(24 * time.Hour)}, 0},
		{"past", audit.Filter{To: time.Now().Add(-24 * time.Hour)}, 0},
		{"today", audit.Filter{From: time.Now().Add(-time.Hour), To: time.Now().Add(time.Hour)}, all.Total},
		{"percent is a character", audit.Filter{Actor: "%"}, 0},
	} {
		got, err := reader.List(ctx, a, c.f)
		if err != nil || got.Total != c.want {
			t.Errorf("%s: %d (want %d) %v", c.name, got.Total, c.want, err)
		}
	}
	// Paging: 120 entries make three pages of 50, and the pages do not overlap.
	for i := 0; i < 120; i++ {
		if _, err := f.pool.Exec(ctx, `INSERT INTO audit_log (actor_handle, action, target_type) VALUES ('bulk', 'task.update', 'task')`); err != nil {
			t.Fatal(err)
		}
	}
	p1, _ := reader.List(ctx, a, audit.Filter{Actor: "bulk", Page: 1})
	p3, _ := reader.List(ctx, a, audit.Filter{Actor: "bulk", Page: 3})
	if p1.Total != 120 || p1.PageCount != 3 || len(p1.Rows) != 50 || len(p3.Rows) != 20 || p1.Rows[49].ID <= p3.Rows[0].ID {
		t.Errorf("paging: %d %d %d %d", p1.Total, p1.PageCount, len(p1.Rows), len(p3.Rows))
	}
	// One entry, and the kinds of action for the filter.
	e, err := reader.Get(ctx, a, all.Rows[0].ID)
	if err != nil || e.Details["role"] != "student" || e.ActorID != f.admin.ID {
		t.Errorf("entry: %+v %v", e, err)
	}
	if _, err := reader.Get(ctx, a, 1<<40); !errors.Is(err, audit.ErrNotFound) {
		t.Errorf("missing: %v", err)
	}
	acts, _ := reader.Actions(ctx, a)
	if !strings.Contains(strings.Join(acts, ","), "topic.create") || !strings.Contains(strings.Join(acts, ","), "user.create") {
		t.Errorf("actions: %v", acts)
	}
	var _ = people.Admin
}
