package audit

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

type fakeStore struct {
	f      Filter
	limit  int
	offset int
	events map[int64]Event
	total  int
}

func (s *fakeStore) List(_ context.Context, f Filter, limit, offset int) ([]Event, int, error) {
	s.f, s.limit, s.offset = f, limit, offset
	return nil, s.total, nil
}
func (s *fakeStore) Get(_ context.Context, id int64) (Event, error) {
	if e, ok := s.events[id]; ok {
		return e, nil
	}
	return Event{}, ErrNotFound
}
func (s *fakeStore) Actions(context.Context) ([]string, error) { return []string{"task.create"}, nil }

var (
	ctx   = context.Background()
	admin = Actor{ID: 1, Handle: "boss", Role: "admin"}
)

func TestOnlyAdministratorsReadTheJournal(t *testing.T) {
	s := NewService(&fakeStore{events: map[int64]Event{5: {ID: 5}}})
	for _, role := range []string{"author", "student", ""} {
		a := Actor{ID: 2, Role: role}
		if _, err := s.List(ctx, a, Filter{}); !errors.Is(err, ErrNotFound) {
			t.Errorf("list %q: %v", role, err)
		}
		if _, err := s.Get(ctx, a, 5); !errors.Is(err, ErrNotFound) {
			t.Errorf("get %q: %v", role, err)
		}
		if _, err := s.Actions(ctx, a); !errors.Is(err, ErrNotFound) {
			t.Errorf("actions %q: %v", role, err)
		}
	}
	if _, err := s.Get(ctx, admin, 5); err != nil {
		t.Errorf("admin: %v", err)
	}
	for _, id := range []int64{0, -1, 99} {
		if _, err := s.Get(ctx, admin, id); !errors.Is(err, ErrNotFound) {
			t.Errorf("id %d: %v", id, err)
		}
	}
}

func TestFilterIsNormalised(t *testing.T) {
	fs := &fakeStore{total: 120}
	s := NewService(fs)
	d := time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
	l, err := s.List(ctx, admin, Filter{Actor: "  " + strings.Repeat("я", 50), Action: "task; DROP TABLE x", TargetType: "weird", TargetID: 5,
		From: d.AddDate(0, 0, 5), To: d, Page: -3})
	if err != nil {
		t.Fatal(err)
	}
	if len([]rune(fs.f.Actor)) != 32 || fs.f.Action != "" || fs.f.TargetType != "" || fs.f.TargetID != 0 || fs.f.Page != 1 {
		t.Errorf("filter: %+v", fs.f)
	}
	if !fs.f.From.Equal(d) || !fs.f.To.Equal(d.AddDate(0, 0, 5)) {
		t.Errorf("a reversed period is put right: %v %v", fs.f.From, fs.f.To)
	}
	if fs.limit != PageSize || fs.offset != 0 || l.PageCount != 3 {
		t.Errorf("paging: %d %d %d", fs.limit, fs.offset, l.PageCount)
	}
	if _, err := s.List(ctx, admin, Filter{TargetType: "task", TargetID: 7, Action: "task.create", Page: 3}); err != nil {
		t.Fatal(err)
	}
	if fs.f.TargetID != 7 || fs.f.Action != "task.create" || fs.offset != 2*PageSize {
		t.Errorf("kept: %+v %d", fs.f, fs.offset)
	}
	if _, err := s.List(ctx, admin, Filter{Page: 1 << 30}); err != nil || fs.f.Page != MaxPage {
		t.Errorf("a huge page number: %d %v", fs.f.Page, err)
	}
}

func TestSafeDetailsShowOnlyPlainSafeValues(t *testing.T) {
	got := SafeDetails(map[string]any{
		"slug": "cookies", "size": float64(2048), "ok": true, "ratio": 1.5, "nothing": nil,
		"password": "p", "new_password_hash": "h", "answer": "flag{x}", "token": "t", "api_key": "k", "body_text": "long text",
		"nested": map[string]any{"a": "b"}, "list": []any{"x"},
		"long": strings.Repeat("ж", 500),
	})
	var names []string
	for _, d := range got {
		names = append(names, d.Key)
		if d.Key == "long" && len([]rune(d.Value)) != maxValue+1 {
			t.Errorf("a long value is cut: %d", len([]rune(d.Value)))
		}
	}
	if strings.Join(names, ",") != "long,ok,ratio,size,slug" {
		t.Errorf("names: %v", names)
	}
	for _, d := range got {
		if d.Key == "size" && d.Value != "2048" || d.Key == "ratio" && d.Value != "1.5" || d.Key == "ok" && d.Value != "true" {
			t.Errorf("%+v", d)
		}
	}
	if SafeDetails(nil) != nil {
		t.Error("nothing in, nothing out")
	}
}
