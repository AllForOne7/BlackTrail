package upkeep

import (
	"context"
	"errors"
	"log/slog"
	"sync/atomic"
	"testing"
	"time"
)

func TestJobsRepeatAndOneFailureDoesNotStopTheOthers(t *testing.T) {
	var good, bad, boom atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		Run(ctx, slog.New(slog.DiscardHandler), time.Millisecond,
			Job{Name: "good", Every: 5 * time.Millisecond, Run: func(context.Context) (string, error) { good.Add(1); return "ok", nil }},
			Job{Name: "bad", Every: 5 * time.Millisecond, Run: func(context.Context) (string, error) { bad.Add(1); return "", errors.New("no") }},
			Job{Name: "panic", Every: 5 * time.Millisecond, Run: func(context.Context) (string, error) { boom.Add(1); panic("x") }},
		)
		close(done)
	}()
	deadline := time.After(2 * time.Second)
	for good.Load() < 3 || bad.Load() < 3 || boom.Load() < 3 {
		select {
		case <-deadline:
			t.Fatalf("jobs did not repeat: %d %d %d", good.Load(), bad.Load(), boom.Load())
		case <-time.After(5 * time.Millisecond):
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not stop with the context")
	}
}
