package testenv

import (
	"context"
	"testing"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/config"
	"thing-connect/internal/devicewatch"
)

// DiscardWatchRevokes isolates unrelated tests from the shared delivery queue.
type DiscardWatchRevokes struct{}

func (DiscardWatchRevokes) EnqueueBatch(context.Context, []devicewatch.RevokeEvent) error { return nil }
func (DiscardWatchRevokes) CancelUnbound(context.Context, string, int64) error            { return nil }

// WatchRevokeRedis requires an empty test queue. Never drain existing work.
func WatchRevokeRedis(t *testing.T, cfg *config.Config) *redis.Client {
	t.Helper()
	r := OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = r.Close() })
	ctx := context.Background()
	keys := []string{"watch_revoke:items", "watch_revoke:due", "watch_revoke:age", "watch_revoke:leases", "watch_revoke:delivered", "watch_revoke:expired", "watch_revoke:stats"}
	if n, err := r.Exists(ctx, keys...).Result(); err != nil || n != 0 {
		t.Fatalf("need isolated empty watch queue: %d %v", n, err)
	}
	t.Cleanup(func() {
		if err := r.Del(ctx, keys...).Err(); err != nil {
			t.Error(err)
		}
	})
	return r
}
