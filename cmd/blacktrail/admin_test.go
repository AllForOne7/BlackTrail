package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/AllForOne7/BlackTrail/internal/auth"
	"github.com/AllForOne7/BlackTrail/internal/config"
)

type stubStaff struct {
	err  error
	last []string
}

func (s *stubStaff) CreateStaff(_ context.Context, handle, role, actor string) (string, error) {
	s.last = []string{"create", handle, role, actor}
	return "abcd-efgh-jkmn-pqrs-tuvw", s.err
}

func (s *stubStaff) ResetPassword(_ context.Context, handle, actor string) (string, error) {
	s.last = []string{"reset", handle, actor}
	return "abcd-efgh-jkmn-pqrs-tuvw", s.err
}

func TestAdminCreateAndReset(t *testing.T) {
	for _, c := range []struct {
		args []string
		want []string
	}{
		{[]string{"create", "boss"}, []string{"create", "boss", "admin", "cli"}},
		{[]string{"reset", "olena"}, []string{"reset", "olena", "cli"}},
	} {
		svc := &stubStaff{}
		var out bytes.Buffer
		if err := runAdmin(context.Background(), svc, &out, c.args); err != nil {
			t.Fatal(err)
		}
		if strings.Join(svc.last, " ") != strings.Join(c.want, " ") {
			t.Errorf("called %v, want %v", svc.last, c.want)
		}
		if !strings.Contains(out.String(), "abcd-efgh-jkmn-pqrs-tuvw") || !strings.Contains(out.String(), "changed at the first sign-in") {
			t.Errorf("output %q", out.String())
		}
	}
}

func TestAdminRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		args []string
		err  error
		want string
	}{
		"no arguments":  {nil, nil, "usage"},
		"no handle":     {[]string{"create"}, nil, "usage"},
		"extra":         {[]string{"create", "a", "b"}, nil, "usage"},
		"unknown":       {[]string{"delete", "boss"}, nil, "usage"},
		"taken":         {[]string{"create", "boss"}, auth.ErrHandleTaken, "is taken"},
		"bad handle":    {[]string{"create", "b o"}, auth.ErrHandleInvalid, "3-32"},
		"unknown user":  {[]string{"reset", "nobody"}, auth.ErrNotFound, "no account"},
		"database down": {[]string{"create", "boss"}, errors.New("connection refused"), "connection refused"},
	} {
		var out bytes.Buffer
		err := runAdmin(context.Background(), &stubStaff{err: c.err}, &out, c.args)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: got %v, want %q", name, err, c.want)
		}
		if strings.Contains(out.String(), "password:") {
			t.Errorf("%s: a password was printed for a failed command", name)
		}
	}
}

type stubSeed struct {
	created bool
	key     []byte
}

func (s *stubSeed) SeedDemo(_ context.Context, key []byte, _, _ string) (bool, error) {
	s.key = key
	return s.created, nil
}

func TestDemoNeedsTheKeyAndIsRepeatable(t *testing.T) {
	var out bytes.Buffer
	if err := runDemo(context.Background(), config.Config{}, &stubSeed{}, &out); err == nil {
		t.Fatal("the demo content cannot be stored without the answer key")
	}
	cfg := config.Config{AnswerKey: bytes.Repeat([]byte{1}, 32)}
	seed := &stubSeed{created: true}
	if err := runDemo(context.Background(), cfg, seed, &out); err != nil || !strings.Contains(out.String(), "Demo content added") || len(seed.key) != 32 {
		t.Fatalf("first run: %q %v", out.String(), err)
	}
	out.Reset()
	if err := runDemo(context.Background(), cfg, &stubSeed{}, &out); err != nil || !strings.Contains(out.String(), "already") {
		t.Fatalf("second run: %q %v", out.String(), err)
	}
}
