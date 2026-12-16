package auth

import (
	"errors"
	"fmt"
	"testing"
	"time"
)

func withRegistration(t *testing.T, closed bool, code string) *Service {
	t.Helper()
	h, err := NewHasher(testParams, 4, 64, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	return NewService(Options{Store: newFakeStore(), Hasher: h, Policy: DefaultSessionPolicy, Limits: DefaultLimits,
		RegistrationClosed: closed, RegistrationCode: code})
}

func TestRegistrationClosed(t *testing.T) {
	svc := withRegistration(t, true, "")
	if closed, _ := svc.Registration(); !closed {
		t.Error("the page must know that sign-up is closed")
	}
	if _, _, err := svc.Register(ctx, addr1, "olena", goodPW, "", false); !errors.Is(err, ErrRegistrationClosed) {
		t.Fatalf("got %v", err)
	}
}

func TestRegistrationCode(t *testing.T) {
	svc := withRegistration(t, false, "Group-2026")
	if _, need := svc.Registration(); !need {
		t.Error("the page must ask for the code")
	}
	for _, code := range []string{"", "group-2025", "Group-2026x"} {
		if _, _, err := svc.Register(ctx, addr1, "olena", goodPW, code, false); !errors.Is(err, ErrRegistrationCode) {
			t.Errorf("code %q: got %v", code, err)
		}
	}
	if _, _, err := svc.Register(ctx, addr1, "olena", goodPW, "  group-2026 ", false); err != nil {
		t.Fatalf("case and outer spaces do not matter: %v", err)
	}
	// The code cannot be guessed: wrong ones use up the attempts of the address.
	var rl *RateLimitError
	for i := range DefaultLimits.RegisterBurst {
		_, _, err := svc.Register(ctx, addr2, fmt.Sprintf("u%d", i), goodPW, "wrong-code", false)
		if errors.As(err, &rl) {
			t.Fatalf("refused too early, at %d", i)
		}
	}
	if _, _, err := svc.Register(ctx, addr2, "last", goodPW, "Group-2026", false); !errors.As(err, &rl) {
		t.Fatalf("after %d wrong codes the address waits, got %v", DefaultLimits.RegisterBurst, err)
	}
}
