package auth

import (
	"context"
	"net/netip"
	"testing"
	"time"
)

func TestRememberMeIsForStudentsOnly(t *testing.T) {
	ctx, e := context.Background(), setup(t)
	addr := netip.MustParseAddr("198.51.100.77")

	_, _, err := e.svc.Register(ctx, addr, "student1", goodPW, "", false)
	if err != nil {
		t.Fatal(err)
	}
	day, long := 24*time.Hour, DefaultSessionPolicy.Student.Absolute
	for _, c := range []struct {
		remember   bool
		persistent bool
		life       time.Duration
	}{{false, false, day}, {true, true, long}} {
		sess, _, err := e.svc.Login(ctx, addr, "student1", goodPW, "", "", c.remember)
		if err != nil {
			t.Fatal(err)
		}
		if got := sess.ExpiresAt.Sub(e.svc.now()); sess.Persistent != c.persistent || got > c.life || got < c.life-time.Minute {
			t.Errorf("remember=%v: persistent=%v life=%v, want %v %v", c.remember, sess.Persistent, got, c.persistent, c.life)
		}
	}

	pw, err := e.svc.CreateStaff(ctx, "boss", "admin", "cli")
	if err != nil {
		t.Fatal(err)
	}
	sess, _, err := e.svc.Login(ctx, addr, "boss", pw, "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if got := sess.ExpiresAt.Sub(e.svc.now()); sess.Persistent || got > DefaultSessionPolicy.Staff.Absolute {
		t.Errorf("an admin is never remembered: persistent=%v life=%v", sess.Persistent, got)
	}
}
