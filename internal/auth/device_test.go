package auth

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// Somebody behind the same address fails on purpose on the owner's name and on
// others: a browser that has signed in before still gets in, any other waits.
func TestKnownDeviceIsNotLockedOutByANeighbour(t *testing.T) {
	l := DefaultLimits
	l.LoginAddrPerMinute, l.LoginAddrFailures = 20, 15
	e := setupWith(t, l)
	e.register(t, "Teacher")
	first, _, err := e.svc.Login(ctx, addr1, "teacher", goodPW, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if first.Device == "" {
		t.Fatal("a successful sign-in gives the browser a token")
	}
	for range 40 {
		_, _, _ = e.svc.Login(ctx, addr1, "teacher", "wrong password!", "", "", false)
	}
	for i := range 40 {
		_, _, _ = e.svc.Login(ctx, addr1, fmt.Sprintf("guess%d", i), "guess-password", "", "", false)
	}
	var rl *RateLimitError
	if _, _, err := e.svc.Login(ctx, addr1, "teacher", goodPW, "", "", false); !errors.As(err, &rl) {
		t.Fatalf("without the token the address is blocked, got %v", err)
	}
	if _, _, err := e.svc.Login(ctx, addr1, "Teacher", goodPW, "", first.Device, false); err != nil {
		t.Fatalf("the known browser must get in: %v", err)
	}
}

// The token is for one account and for a while, and its holder still has a
// limit on wrong passwords.
func TestDeviceTokenIsNarrow(t *testing.T) {
	e := setup(t)
	olena := e.register(t, "Olena")
	for range 10 {
		_, _, _ = e.svc.Login(ctx, addr1, "taras", "wrong password!", "", "", false)
	}
	var rl *RateLimitError
	for name, token := range map[string]string{
		"of another account": olena.Device,
		"made up":            "00.99999999999.AAAA",
		"changed":            strings.Replace(olena.Device, ".", ".9", 1),
		"empty":              "",
	} {
		if _, _, err := e.svc.Login(ctx, addr1, "taras", "wrong password!", "", token, false); !errors.As(err, &rl) {
			t.Errorf("a token %s must not lift the limit, got %v", name, err)
		}
	}
	for i := range 10 {
		if _, _, err := e.svc.Login(ctx, addr2, "olena", "wrong password!", "", olena.Device, false); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: %v", i, err)
		}
	}
	if _, _, err := e.svc.Login(ctx, addr2, "olena", goodPW, "", olena.Device, false); !errors.As(err, &rl) {
		t.Fatalf("ten wrong passwords a minute also for a known browser, got %v", err)
	}
	if _, ok := e.svc.trustedDevice(olena.Device, "olena"); !ok {
		t.Fatal("the token is good at first")
	}
	e.clk.Advance(knownFor + time.Second)
	if _, ok := e.svc.trustedDevice(olena.Device, "olena"); ok {
		t.Error("the token must expire")
	}
}

// The defaults let a group of fifty behind one address register and sign in.
func TestAGroupBehindOneAddressGetsIn(t *testing.T) {
	e := setup(t)
	for i := range 50 {
		name := fmt.Sprintf("pupil%d", i)
		if _, _, err := e.svc.Register(ctx, addr1, name, goodPW, "", false); err != nil {
			t.Fatalf("registering %d: %v", i, err)
		}
	}
	for i := range 100 { // and signs in twice within a minute
		if _, _, err := e.svc.Login(ctx, addr1, fmt.Sprintf("pupil%d", i%50), goodPW, "", "", false); err != nil {
			t.Fatalf("sign-in %d: %v", i, err)
		}
	}
}
