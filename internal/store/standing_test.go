package store_test

import (
	"errors"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/learn"
)

func TestLeaderboardAndProfilesThroughTheDatabase(t *testing.T) {
	f, svc, alice, bob, qs := learnFixture(t)
	slug := "demo-forgotten-backup"
	reg := func(handle string) int64 {
		_, u, err := f.svc.Register(ctx, addr, handle, pw, "", true)
		if err != nil {
			t.Fatal(err)
		}
		return u.ID
	}
	carol, erin := reg("carol"), reg("erin")
	solve := func(user int64, q learn.QuestionView, answer string) {
		t.Helper()
		if v, err := svc.Answer(ctx, user, slug, q.ID, answer); err != nil || v.Kind != learn.Correct {
			t.Fatalf("answer of %d: %+v %v", user, v, err)
		}
	}

	// alice: 100 points. bob solves first, then erin: both 40, so bob is ahead of erin.
	// carol becomes an author: she solves too but is not ranked.
	solve(alice, qs[0], "/old-shop/")
	solve(alice, qs[1], "BT{demo}")
	solve(bob, qs[0], "/old-shop/")
	solve(erin, qs[0], "/old-shop/")
	if _, err := f.owner.Exec(ctx, "UPDATE users SET role = 'author' WHERE id = $1", carol); err != nil {
		t.Fatal(err)
	}
	solve(carol, qs[0], "/old-shop/")

	b, err := svc.Leaderboard(ctx, 0)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range b.Rows {
		got = append(got, r.Handle)
	}
	if len(got) != 3 || got[0] != "alice" || got[1] != "bob" || got[2] != "erin" {
		t.Fatalf("order = %v, want alice, bob, erin (the author is not ranked)", got)
	}
	if b.Rows[0].Points != 100 || b.Rows[0].Solves != 2 || b.Rows[1].Rank != 2 {
		t.Fatalf("rows = %+v", b.Rows)
	}
	// The place of a person is the same number the table shows.
	for _, r := range b.Rows {
		if rank, err := f.store.Rank(ctx, r.ID); err != nil || rank != r.Rank {
			t.Errorf("%s: Rank = %d (%v), table says %d", r.Handle, rank, err, r.Rank)
		}
	}
	if rank, _ := f.store.Rank(ctx, carol); rank != 0 {
		t.Errorf("an author has no place, got %d", rank)
	}

	// Profile: points are the sum of the solves, and the progress is the person's own.
	p, err := svc.ProfileOf(ctx, "ALICE") // the nick is not case-sensitive
	if err != nil || p.Handle != "alice" || p.Points != 100 || p.Solves != 2 || p.Rank != 1 {
		t.Fatalf("profile = %+v, %v", p, err)
	}
	if len(p.Recent) != 1 || p.Recent[0].Slug != slug || p.Recent[0].Points != 100 {
		t.Fatalf("recent = %+v", p.Recent)
	}
	if me, err := svc.Me(ctx, alice); err != nil || me.Handle != "alice" || me.Points != 100 {
		t.Fatalf("me = %+v, %v", me, err)
	}
	// Staff have no public page: it would be the one tell of who they are. The
	// author still sees the own points on the personal page.
	if _, err := svc.ProfileOf(ctx, "carol"); !errors.Is(err, learn.ErrNotFound) {
		t.Fatalf("a public page of an author: %v", err)
	}
	if me, err := svc.Me(ctx, carol); err != nil || me.Points != 40 || me.Rank != 0 {
		t.Fatalf("an author keeps points but has no place: %+v %v", me, err)
	}

	// A task that is taken down disappears from the profile, the points stay.
	if _, err := f.owner.Exec(ctx, "UPDATE tasks SET status = 'draft' WHERE slug = $1", slug); err != nil {
		t.Fatal(err)
	}
	p, _ = svc.ProfileOf(ctx, "alice")
	if len(p.Recent) != 0 || p.Points != 100 {
		t.Fatalf("an unpublished task must not be named: recent=%+v points=%d", p.Recent, p.Points)
	}

	// A blocked person has no profile, no place and no row.
	if _, err := f.owner.Exec(ctx, "UPDATE users SET active = false WHERE id = $1", bob); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.ProfileOf(ctx, "bob"); !errors.Is(err, learn.ErrNotFound) {
		t.Errorf("a blocked account: %v", err)
	}
	if _, err := svc.Me(ctx, bob); !errors.Is(err, learn.ErrNotFound) {
		t.Errorf("a blocked account in the cabinet: %v", err)
	}
	b, _ = svc.Leaderboard(ctx, 0)
	for _, r := range b.Rows {
		if r.Handle == "bob" {
			t.Errorf("a blocked person is still ranked: %+v", b.Rows)
		}
	}
	if rank, _ := f.store.Rank(ctx, erin); rank != 2 {
		t.Errorf("erin moves up to 2, got %d", rank)
	}

	// Someone who is nobody: no row, a refusal and no database error for odd text.
	for _, h := range []string{"nobody", "", "a\x00b", "../x"} {
		if _, err := svc.ProfileOf(ctx, h); !errors.Is(err, learn.ErrNotFound) {
			t.Errorf("%q: %v", h, err)
		}
	}
}
