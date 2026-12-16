package auth

import (
	"errors"
	"net/netip"
	"strings"
	"testing"
)

func TestCleanProfile(t *testing.T) {
	long := strings.Repeat("я", MaxAboutLen)
	cases := []struct {
		name string
		in   Profile
		want error
		out  string
	}{
		{"empty is fine", Profile{}, nil, ""},
		{"trimmed", Profile{About: "  hello  \n"}, nil, "hello"},
		{"line breaks kept, CRLF unified", Profile{About: "one\r\ntwo"}, nil, "one\ntwo"},
		{"exactly the limit", Profile{About: long}, nil, long},
		{"over the limit", Profile{About: long + "я"}, ErrAboutTooLong, ""},
		{"decomposed becomes composed", Profile{About: "cafe\u0301"}, nil, "caf\u00e9"},
		{"control character", Profile{About: "a\x07b"}, ErrAboutInvalid, ""},
		{"NUL", Profile{About: "a\x00b"}, ErrAboutInvalid, ""},
		{"broken UTF-8", Profile{About: "a\xffb"}, ErrAboutInvalid, ""},
		{"right-to-left override", Profile{About: "abc\u202edef"}, ErrAboutInvalid, ""},
		{"bad language", Profile{Lang: "de"}, ErrLangInvalid, ""},
		{"bad theme", Profile{Theme: "neon"}, ErrThemeInvalid, ""},
		{"good choices", Profile{Lang: "uk", Theme: "dark"}, nil, ""},
	}
	for _, c := range cases {
		got, err := CleanProfile(c.in)
		if !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
			continue
		}
		if err == nil && got.About != c.out {
			t.Errorf("%s: about %q, want %q", c.name, got.About, c.out)
		}
	}
}

func TestSaveAndReadProfile(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	id := e.store.user("Olena").ID
	if err := e.svc.SaveProfile(ctx, id, Profile{Lang: "en", Theme: "dark", About: " I like CTF "}); err != nil {
		t.Fatal(err)
	}
	got, err := e.svc.Profile(ctx, id)
	if err != nil || got != (Profile{Lang: "en", Theme: "dark", About: "I like CTF"}) {
		t.Fatalf("got %+v, %v", got, err)
	}
	if err := e.svc.SaveProfile(ctx, id, Profile{Lang: "xx"}); !errors.Is(err, ErrLangInvalid) {
		t.Fatalf("got %v", err)
	}
	if got, _ := e.svc.Profile(ctx, id); got.Lang != "en" {
		t.Fatal("a refused profile must not change what is stored")
	}
}

func TestTemporaryPasswordShape(t *testing.T) {
	seen := map[string]bool{}
	for range 200 {
		p, err := TemporaryPassword()
		if err != nil {
			t.Fatal(err)
		}
		if len(p) != 24 || strings.Count(p, "-") != 4 || seen[p] {
			t.Fatalf("unexpected password shape %q", p)
		}
		seen[p] = true
		for _, r := range strings.ReplaceAll(p, "-", "") {
			if !strings.ContainsRune(tempAlphabet, r) {
				t.Fatalf("%q has %q", p, r)
			}
		}
	}
}

func TestCreateStaffAndFirstSignIn(t *testing.T) {
	e := setup(t)
	pw, err := e.svc.CreateStaff(ctx, "Boss", "admin", "cli")
	if err != nil {
		t.Fatal(err)
	}
	acc := e.store.user("boss")
	if acc.Role != "admin" || !acc.MustChange || !strings.HasPrefix(acc.PasswordHash, "$argon2id$") || strings.Contains(acc.PasswordHash, pw) {
		t.Fatalf("account %+v", acc)
	}
	if len(e.store.audit) != 1 || !strings.HasPrefix(e.store.audit[0], "cli user.create") {
		t.Fatalf("audit %v", e.store.audit)
	}
	sess, u, err := e.svc.Login(ctx, addr1, "boss", pw, "", "", true)
	if err != nil || !u.MustChange {
		t.Fatalf("login with the temporary password: %v %+v", err, u)
	}
	id, err := e.svc.Authenticate(ctx, sess.Token)
	if err != nil || !id.MustChange {
		t.Fatalf("identity %+v %v: the session must carry the demand to change the password", id, err)
	}
	// Changing it clears the demand, and the same password cannot be set again.
	if err := e.svc.ChangePassword(ctx, id.ID, sess.Token, pw, pw); !errors.Is(err, ErrPasswordSame) {
		t.Fatalf("got %v", err)
	}
	if err := e.svc.ChangePassword(ctx, id.ID, sess.Token, pw, "a long passphrase of mine"); err != nil {
		t.Fatal(err)
	}
	if e.store.user("boss").MustChange {
		t.Fatal("a new password must clear must_change_password")
	}
}

func TestCreateStaffRefusals(t *testing.T) {
	e := setup(t)
	e.register(t, "Olena")
	if _, err := e.svc.CreateStaff(ctx, "OLENA", "admin", "cli"); !errors.Is(err, ErrHandleTaken) {
		t.Errorf("duplicate: %v", err)
	}
	if _, err := e.svc.CreateStaff(ctx, "bad name", "admin", "cli"); !errors.Is(err, ErrHandleInvalid) {
		t.Errorf("bad handle: %v", err)
	}
	if _, err := e.svc.CreateStaff(ctx, "boss", "root", "cli"); !errors.Is(err, ErrRoleInvalid) {
		t.Errorf("bad role: %v", err)
	}
}

func TestResetPasswordEndsSessionsAndDemandsChange(t *testing.T) {
	e := setup(t)
	s := e.register(t, "Olena")
	oldHash := e.store.user("Olena").PasswordHash
	pw, err := e.svc.ResetPassword(ctx, "olena", "cli")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Authenticate(ctx, s.Token); !errors.Is(err, ErrNoSession) {
		t.Fatal("a reset must end every session")
	}
	acc := e.store.user("Olena")
	if acc.PasswordHash == oldHash || !acc.MustChange {
		t.Fatal("the password must be replaced and a change demanded")
	}
	if _, _, err := e.svc.Login(ctx, netip.MustParseAddr("203.0.113.20"), "olena", goodPW, "", "", true); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("the old password must stop working: %v", err)
	}
	if _, _, err := e.svc.Login(ctx, netip.MustParseAddr("203.0.113.21"), "olena", pw, "", "", true); err != nil {
		t.Fatalf("the temporary password must work: %v", err)
	}
	if _, err := e.svc.ResetPassword(ctx, "nobody", "cli"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}
