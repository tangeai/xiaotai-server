package featureusage

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type writeFunc func(context.Context, string, map[int64]uint64) error

func (f writeFunc) AddDailyUsage(ctx context.Context, k string, b map[int64]uint64) error {
	return f(ctx, k, b)
}

func TestConcurrentUsageRetryShutdown(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	started := make(chan struct{})
	release := make(chan struct{})
	done := make(chan struct{})
	var attempts int
	c := New(AITalk, writeFunc(func(ctx context.Context, key string, b map[int64]uint64) error {
		attempts++
		if attempts == 1 {
			close(started)
			<-release
			return errors.New("temporary")
		}
		var total uint64
		for _, n := range b {
			total += n
		}
		deadline, ok := ctx.Deadline()
		if total != 109 || ctx.Err() != nil || !ok || time.Until(deadline) > 3*time.Second || key != AITalk {
			t.Errorf("unexpected final batch %v %v", b, ctx.Err())
		}
		return nil
	}))
	go func() { defer close(done); c.Run(ctx) }()
	var wg sync.WaitGroup
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				c.Record()
			}
		}()
	}
	wg.Wait()
	select {
	case <-started:
	case <-time.After(time.Second):
		t.Fatal("threshold missed")
	}
	for i := 0; i < 9; i++ {
		c.Record()
	}
	cancel()
	close(release)
	<-done
	if attempts != 2 || c.Metrics()["usage_pending"] != 0 {
		t.Fatal(attempts)
	}
}

func BenchmarkRecord(b *testing.B) {
	c := New(DeviceCall, writeFunc(func(context.Context, string, map[int64]uint64) error { return nil }))
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		c.Record()
	}
}

func TestUsageRetryPreservesAgeAndNewerEvents(t *testing.T) {
	ctx := context.Background()
	var c *Counter
	attempt := 0
	c = New(VoIPCall, writeFunc(func(_ context.Context, _ string, b map[int64]uint64) error {
		attempt++
		if c.Health(ctx) == nil || c.Metrics()["usage_pending"] != int64(attempt) {
			t.Fatal("in-flight backlog hidden")
		}
		c.Record()
		if attempt == 1 {
			return errors.New("retry")
		}
		return nil
	}))
	c.Record()
	c.oldest = time.Now().Add(-2 * time.Minute)
	if c.flush(ctx) || c.Health(ctx) == nil {
		t.Fatal("failed write marked healthy")
	}
	if !c.flush(ctx) || c.Health(ctx) != nil || c.Metrics()["usage_pending"] != 1 {
		t.Fatal("newer event lost")
	}
}
