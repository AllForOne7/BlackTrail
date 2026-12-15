// Package upkeep runs the periodic cleanup jobs of the server: they start soon
// after the server does, then repeat on their own interval, and one job that
// fails or panics never stops the others.
package upkeep

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// Job is a piece of periodic work.
type Job struct {
	Name  string
	Every time.Duration
	// Run does the work and returns a short note for the log, such as "removed 3 rows".
	Run func(ctx context.Context) (string, error)
}

// Run starts every job and returns when ctx is done and all of them have stopped.
// delay is the wait before the first run of each job.
func Run(ctx context.Context, log *slog.Logger, delay time.Duration, jobs ...Job) {
	var wg sync.WaitGroup
	for _, j := range jobs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			loop(ctx, log, delay, j)
		}()
	}
	wg.Wait()
}

func loop(ctx context.Context, log *slog.Logger, delay time.Duration, j Job) {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
		}
		once(ctx, log, j)
		timer.Reset(j.Every)
	}
}

func once(ctx context.Context, log *slog.Logger, j Job) {
	defer func() {
		if r := recover(); r != nil {
			log.Error("upkeep job panicked", "job", j.Name, "panic", fmt.Sprint(r))
		}
	}()
	start := time.Now()
	note, err := j.Run(ctx)
	if err != nil {
		log.Error("upkeep job failed", "job", j.Name, "error", err)
		return
	}
	log.Info("upkeep job done", "job", j.Name, "result", note, "took", time.Since(start).Round(time.Millisecond))
}
