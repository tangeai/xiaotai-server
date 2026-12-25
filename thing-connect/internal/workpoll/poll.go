// Package workpoll schedules independent pools of database queue consumers.
package workpoll

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"thing-connect/internal/backoff"
)

// Run keeps one fast poller. Call wake immediately after a successful claim,
// before any remote I/O. Each pool has its own broadcast generation so a hit
// racing another worker's empty SELECT cannot be missed. An optional buffered
// ready hint wakes one worker after a local commit. It must never be closed.
func Run(ctx context.Context, workers int, interval time.Duration, ready <-chan struct{}, poll func(wake func()) (worked bool, err error)) {
	var mu sync.Mutex
	signal := make(chan struct{})
	wake := func() {
		mu.Lock()
		close(signal)
		signal = make(chan struct{})
		mu.Unlock()
	}
	var wg sync.WaitGroup
	worker := func(fast bool) {
		defer wg.Done()
		ceiling := interval
		for ctx.Err() == nil {
			mu.Lock()
			current := signal
			mu.Unlock()
			worked, err := poll(wake)
			if worked || err != nil {
				ceiling = interval
			}
			if err == nil && worked {
				continue
			}
			delay := interval
			hint := ready
			if err != nil {
				// Other workers' successful claims must not accelerate database retries.
				current = nil
				hint = nil
			} else if !fast {
				if ceiling > interval {
					delay = backoff.Jitter(ceiling)
				}
				ceiling = min(2*ceiling, time.Second)
			}
			timer := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				timer.Stop()
				return
			case <-hint:
				timer.Stop()
				ceiling = interval
			case <-current:
				timer.Stop()
				ceiling = interval
			case <-timer.C:
			}
		}
	}
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go worker(i == 0)
	}
	wg.Wait()
}

// History staggers independent tables and replicas. Each call commits a
// separate batch. Even a permanently full table yields after eight batches.
func History(ctx context.Context, clean func(context.Context) (int64, error)) {
	history(ctx, clean, backoff.Jitter(time.Minute), time.Minute)
}

func history(ctx context.Context, clean func(context.Context) (int64, error), delay, interval time.Duration) {
	for ctx.Err() == nil {
		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		for i := 0; i < 8 && ctx.Err() == nil; i++ {
			n, err := clean(ctx)
			if err != nil {
				if ctx.Err() == nil {
					slog.Warn("历史队列清理暂时不可用")
				}
				break
			}
			if n < 1000 {
				break
			}
		}
		delay = interval
	}
}
