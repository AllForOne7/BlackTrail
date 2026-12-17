package groups

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fake struct {
	list      []Group
	calls     []string
	moved     [2]int64
	addedText []string
}

func (f *fake) List(context.Context) ([]Group, error) {
	f.calls = append(f.calls, "list")
	return f.list, nil
}
func (f *fake) Group(context.Context, int64) (Group, []Member, error) {
	f.calls = append(f.calls, "group")
	return Group{}, nil, nil
}
func (f *fake) Create(_ context.Context, name string, _ Actor) (int64, error) {
	f.calls = append(f.calls, "create:"+name)
	return 1, nil
}
func (f *fake) Rename(_ context.Context, _ int64, name string, _ Actor) error {
	f.calls = append(f.calls, "rename:"+name)
	return nil
}
func (f *fake) Delete(context.Context, int64, Actor) error {
	f.calls = append(f.calls, "delete")
	return nil
}
func (f *fake) AddMembers(_ context.Context, _ int64, handles []string, _ Actor) (int, []string, error) {
	f.addedText = handles
	return len(handles), nil, nil
}
func (f *fake) Move(_ context.Context, user, group int64, _ Actor) error {
	f.moved = [2]int64{user, group}
	f.calls = append(f.calls, "move")
	return nil
}
func (f *fake) Of(context.Context, int64) (int64, error) { return 0, nil }

func TestOnlyAnAdministratorManagesGroups(t *testing.T) {
	f := &fake{}
	s := NewService(f)
	ctx := context.Background()
	for _, a := range []Actor{{}, {ID: 1, Role: "student"}, {ID: 1, Role: "author"}, {Role: "admin"}} {
		checks := map[string]error{}
		_, checks["list"] = s.List(ctx, a)
		_, _, checks["group"] = s.Group(ctx, a, 1)
		_, checks["create"] = s.Create(ctx, a, "KN-21")
		checks["rename"] = s.Rename(ctx, a, 1, "KN-22")
		checks["delete"] = s.Delete(ctx, a, 1)
		_, _, checks["add"] = s.AddMembers(ctx, a, 1, "olena")
		checks["move"] = s.Move(ctx, a, 2, 1)
		for what, err := range checks {
			if !errors.Is(err, ErrNotFound) {
				t.Errorf("%s for %+v: %v", what, a, err)
			}
		}
	}
	if len(f.calls) != 0 || f.addedText != nil {
		t.Fatalf("the store was reached: %v", f.calls)
	}
}

func TestEveryoneSignedInChoosesOnlyTheirOwnGroup(t *testing.T) {
	f := &fake{list: []Group{{ID: 4, Name: "KN-21"}}}
	s := NewService(f)
	ctx := context.Background()
	if _, err := s.Choices(ctx, Actor{}); !errors.Is(err, ErrNotFound) {
		t.Errorf("a guest saw the groups: %v", err)
	}
	if list, err := s.Choices(ctx, Actor{ID: 9, Role: "student"}); err != nil || len(list) != 1 {
		t.Errorf("a student: %v %v", list, err)
	}
	if err := s.Choose(ctx, Actor{ID: 9, Role: "student"}, 4); err != nil || f.moved != [2]int64{9, 4} {
		t.Errorf("a student moves only themselves: %v %v", err, f.moved)
	}
	if err := s.Choose(ctx, Actor{ID: 9}, -3); err != nil || f.moved != [2]int64{9, 0} {
		t.Errorf("a negative number is no group: %v %v", err, f.moved)
	}
	if err := s.Choose(ctx, Actor{}, 4); !errors.Is(err, ErrNotFound) {
		t.Errorf("a guest chose: %v", err)
	}
}

func TestNames(t *testing.T) {
	for _, ok := range []string{"КН-21", "  CS 21  ", strings.Repeat("я", 60)} {
		if got, err := CleanName(ok); err != nil || got != strings.TrimSpace(ok) {
			t.Errorf("%q: %q %v", ok, got, err)
		}
	}
	for _, bad := range []string{"", "   ", strings.Repeat("я", 61), "two\nlines", "tab\there", "nul\x00", "\xff\xfe"} {
		if _, err := CleanName(bad); !errors.Is(err, ErrName) {
			t.Errorf("%q was accepted: %v", bad, err)
		}
	}
	f := &fake{}
	s := NewService(f)
	if _, err := s.Create(context.Background(), Actor{ID: 1, Role: "admin"}, "  KN-21 "); err != nil || f.calls[len(f.calls)-1] != "create:KN-21" {
		t.Errorf("the name must be trimmed before it is stored: %v %v", f.calls, err)
	}
}

func TestNicknamesAreReadFromAnyList(t *testing.T) {
	got := Nicknames("olena, Mriya;\nolena  OLENA\r\n\tpetro ,,")
	want := []string{"olena", "Mriya", "petro"}
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Errorf("%q, want %q", got, want)
	}
	if len(Nicknames(strings.Repeat("a ", 5))) != 1 {
		t.Error("repeats must be dropped")
	}
	var many strings.Builder
	for i := range MaxAddAtOnce + 50 {
		many.WriteString("u")
		many.WriteString(strings.Repeat("x", i%7))
		many.WriteString(string(rune('a' + i%26)))
		many.WriteString(string(rune('a' + i/26)))
		many.WriteString(" ")
	}
	if n := len(Nicknames(many.String())); n > MaxAddAtOnce {
		t.Errorf("%d nicknames at once", n)
	}
	f := &fake{}
	if n, _, err := NewService(f).AddMembers(context.Background(), Actor{ID: 1, Role: "admin"}, 1, " ,, "); n != 0 || err != nil || f.addedText != nil {
		t.Errorf("an empty list must not reach the store: %d %v", n, err)
	}
}
