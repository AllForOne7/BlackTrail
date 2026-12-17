package store_test

import (
	"errors"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/groups"
	"github.com/AllForOne7/BlackTrail/internal/store"
	"github.com/AllForOne7/BlackTrail/internal/study"
)

func TestGroupsThroughTheDatabase(t *testing.T) {
	f := newPeopleFixture(t)
	for _, h := range []string{"olena", "mriya", "petro"} {
		if _, _, err := f.people.Create(ctx, f.admin, h, "student"); err != nil {
			t.Fatal(err)
		}
	}
	svc := groups.NewService(store.NewGroupStore(f.store))
	admin := groups.Actor{ID: f.admin.ID, Handle: "boss", Role: "admin"}
	olena, mriya, petro := f.idOf(t, "olena"), f.idOf(t, "mriya"), f.idOf(t, "petro")

	kn, err := svc.Create(ctx, admin, "КН-21")
	if err != nil || kn == 0 {
		t.Fatalf("create: %d %v", kn, err)
	}
	if _, err := svc.Create(ctx, admin, "кн-21"); !errors.Is(err, groups.ErrNameTaken) {
		t.Errorf("a name that differs in letter case: %v", err)
	}
	if _, err := svc.Create(ctx, admin, "  "); !errors.Is(err, groups.ErrName) {
		t.Errorf("an empty name: %v", err)
	}
	other, err := svc.Create(ctx, admin, "ІПЗ-22")
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.Rename(ctx, admin, other, "КН-21"); !errors.Is(err, groups.ErrNameTaken) {
		t.Errorf("rename to a taken name: %v", err)
	}
	if err := svc.Rename(ctx, admin, other, "ІПЗ-23"); err != nil {
		t.Fatal(err)
	}
	if err := svc.Rename(ctx, admin, 999999, "x"); !errors.Is(err, groups.ErrNotFound) {
		t.Errorf("rename of nothing: %v", err)
	}

	// Nicknames in any letter case; an administrator and a stranger are not found, a person already there is not "missing".
	added, missing, err := svc.AddMembers(ctx, admin, kn, "OLENA, mriya boss ghost")
	if err != nil || added != 2 || len(missing) != 2 || missing[0] != "boss" || missing[1] != "ghost" {
		t.Fatalf("add: %d %v %v", added, missing, err)
	}
	if added, missing, err = svc.AddMembers(ctx, admin, kn, "olena"); err != nil || added != 0 || len(missing) != 0 {
		t.Errorf("somebody who is in the group already: %d %v %v", added, missing, err)
	}
	if _, _, err := svc.AddMembers(ctx, admin, 999999, "petro"); !errors.Is(err, groups.ErrNotFound) {
		t.Errorf("a group that does not exist: %v", err)
	}
	if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = 'user.group' AND actor_handle = 'boss'"); n != 2 {
		t.Errorf("one journal entry for each person who moved: %d", n)
	}

	g, members, err := svc.Group(ctx, admin, kn)
	if err != nil || g.Name != "КН-21" || len(members) != 2 || members[0].Handle != "mriya" || members[1].Handle != "olena" {
		t.Fatalf("group: %+v %+v %v", g, members, err)
	}
	list, err := svc.List(ctx, admin)
	if err != nil || len(list) != 2 || list[0].Name != "ІПЗ-22" && list[0].Name != "ІПЗ-23" || list[1].Members != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}

	// A person moves into another group; a person who chooses, chooses for themselves only.
	if err := svc.Move(ctx, admin, olena, other); err != nil {
		t.Fatal(err)
	}
	if err := svc.Choose(ctx, groups.Actor{ID: petro, Handle: "petro", Role: "student"}, kn); err != nil {
		t.Fatal(err)
	}
	if of, err := svc.Of(ctx, groups.Actor{ID: petro}); err != nil || of != kn {
		t.Errorf("of: %d %v", of, err)
	}
	if err := svc.Choose(ctx, groups.Actor{ID: petro}, 999999); !errors.Is(err, groups.ErrNotFound) {
		t.Errorf("a group that is gone: %v", err)
	}
	if err := svc.Move(ctx, admin, 999999, kn); !errors.Is(err, groups.ErrNotFound) {
		t.Errorf("a person that does not exist: %v", err)
	}

	// The report of the teacher reads one group at a time.
	reports := study.NewService(store.NewStudyStore(f.store))
	sa := study.Actor{ID: f.admin.ID, Role: "admin"}
	o, err := reports.Overview(ctx, sa, kn)
	if err != nil || len(o.Students) != 2 || o.Students[0].Handle != "mriya" || o.Students[1].Handle != "petro" || o.Students[0].Group != "КН-21" {
		t.Fatalf("one group: %+v %v", o.Students, err)
	}
	if o, err = reports.Overview(ctx, sa, 0); err != nil || len(o.Students) != 3 {
		t.Fatalf("everybody: %+v %v", o.Students, err)
	}
	if o, err = reports.Overview(ctx, sa, 999999); err != nil || len(o.Students) != 0 {
		t.Fatalf("a group that does not exist is empty: %+v %v", o.Students, err)
	}

	// The account page knows the group.
	if acc, err := f.people.Account(ctx, f.admin, olena); err != nil || acc.GroupID != other || acc.Group != "ІПЗ-23" {
		t.Errorf("account: %+v %v", acc, err)
	}

	// Taking a person out, and deleting a group: the people stay.
	if err := svc.Move(ctx, admin, mriya, 0); err != nil {
		t.Fatal(err)
	}
	if err := svc.Delete(ctx, admin, kn); err != nil {
		t.Fatal(err)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE handle IN ('olena', 'mriya', 'petro')"); n != 3 {
		t.Errorf("people were removed with the group: %d", n)
	}
	if n := f.count(t, "SELECT count(*) FROM users WHERE group_id IS NOT NULL"); n != 1 {
		t.Errorf("deleting a group must take its people out of it: %d", n)
	}
	if err := svc.Delete(ctx, admin, kn); !errors.Is(err, groups.ErrNotFound) {
		t.Errorf("a second deletion: %v", err)
	}
	for _, action := range []string{"group.create", "group.rename", "group.delete", "user.group"} {
		if n := f.count(t, "SELECT count(*) FROM audit_log WHERE action = $1", action); n == 0 {
			t.Errorf("%s is not in the journal", action)
		}
	}
}

func TestTheNumberOfGroupsIsLimited(t *testing.T) {
	f := newPeopleFixture(t)
	if _, err := f.owner.Exec(ctx, "INSERT INTO study_groups (name) SELECT 'g' || n FROM generate_series(1, $1) n", groups.MaxGroups); err != nil {
		t.Fatal(err)
	}
	svc := groups.NewService(store.NewGroupStore(f.store))
	if _, err := svc.Create(ctx, groups.Actor{ID: f.admin.ID, Handle: "boss", Role: "admin"}, "one more"); !errors.Is(err, groups.ErrTooMany) {
		t.Fatalf("%v", err)
	}
}
