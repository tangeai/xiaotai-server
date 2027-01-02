package recognition

import (
	"context"
	"testing"
	"time"
)

type countingPoolStore struct {
	UnifiedStore
	started chan string
}

func (s countingPoolStore) ClaimStagePool(ctx context.Context, pool string) (*Work, error) {
	s.started <- pool
	<-ctx.Done() // Keep each worker in its first claim until the count is visible.
	return nil, ctx.Err()
}

func TestRecognitionWorkerPools(t *testing.T) {
	store := countingPoolStore{started: make(chan string, 64)}
	cfg := DefaultConfig()
	cfg.APIKey = "fixture"
	svc := New(store, stubVisionOnlyProvider{}, cfg)
	for _, tc := range []struct {
		pool  string
		run   func(context.Context, int)
		count int
	}{
		{PoolFast, svc.RunFast, 1},
		{PoolAsync, svc.RunAsync, 3},
		{PoolVision, svc.RunVision, 7},
	} {
		t.Run(tc.pool, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			defer cancel()
			done := make(chan struct{})
			go func() { defer close(done); tc.run(ctx, tc.count) }()
			for i := 0; i < tc.count; i++ {
				select {
				case pool := <-store.started:
					if pool != tc.pool {
						t.Fatalf("got pool %s", pool)
					}
				case <-ctx.Done():
					t.Fatalf("started %d workers, want %d", i, tc.count)
				}
			}
			select {
			case <-store.started:
				t.Fatal("started too many workers")
			case <-time.After(30 * time.Millisecond):
			}
			cancel()
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("pool did not stop")
			}
		})
	}
}
