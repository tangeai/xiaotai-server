package cache_test

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/cache"
	"thing-connect/internal/devicewatch"
	"thing-connect/internal/testenv"
)

func TestWatchRevokeQueue(t *testing.T) {
	r := testenv.WatchRevokeRedis(t, testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml"))
	q := cache.NewWatchRevokeQueue(r)
	ctx := context.Background()
	const id = "revoke-queue-test"
	t.Cleanup(func() { r.Del(ctx, "watch_revoke:bound:"+id) })
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	enqueue := func(reason string, stamp int64) {
		t.Helper()
		must(q.EnqueueBatch(ctx, []devicewatch.RevokeEvent{{DeviceID: id, Reason: reason, RevokedAt: stamp}}))
	}
	claim := func() devicewatch.PendingRevoke {
		t.Helper()
		items, err := q.Claim(ctx, 1, time.Second)
		must(err)
		if len(items) != 1 {
			t.Fatalf("claims=%d", len(items))
		}
		return items[0]
	}
	now := time.Now().Unix()
	enqueue(devicewatch.ShareRevoked, now)
	first := claim()
	if first.ExpiresAtMS-first.FirstEnqueuedMS != 180000 {
		t.Fatal("wrong expiry")
	}
	if others, err := q.Claim(ctx, 1, time.Second); err != nil || len(others) > 0 {
		t.Fatal("double lease")
	}
	// Force lease expiry. A previous token with the same version is stale.
	must(r.ZAdd(ctx, "watch_revoke:due", redis.Z{Member: id, Score: 0}).Err())
	second := claim()
	if ok, err := q.Finish(ctx, first, true, 0); ok || err != nil {
		t.Fatal("late ACK accepted")
	}
	enqueue(devicewatch.AccountDisabled, now+1)
	enqueue(devicewatch.ShareLeft, now)
	current := claim()
	if current.Reason != devicewatch.AccountDisabled || current.RevokedAt != now+1 || current.FirstEnqueuedMS != first.FirstEnqueuedMS || current.Version != 3 {
		t.Fatal(current)
	}
	if ok, err := q.Finish(ctx, second, false, time.Minute); ok || err != nil {
		t.Fatal("stale timeout accepted")
	}
	must(q.CancelUnbound(ctx, id, now+1))
	if ok, err := q.Current(ctx, current); !ok || err != nil {
		t.Fatal("canceled another reason")
	}
	if ok, err := q.Finish(ctx, current, false, 0); !ok || err != nil {
		t.Fatal(err)
	}
	retry := claim()
	if retry.Attempts != 1 || retry.RevokedAt != current.RevokedAt {
		t.Fatal(retry)
	}
	// Force both time and count pruning on the same successful ACK.
	nowMS := time.Now().UnixMilli()
	entries := []redis.Z{{Score: float64(nowMS - 3600001), Member: "stale"}}
	for i := 0; i < 10000; i++ {
		entries = append(entries, redis.Z{Score: float64(nowMS - 1000), Member: strconv.Itoa(i)})
	}
	must(r.ZAdd(ctx, "watch_revoke:delivered", entries...).Err())
	if ok, err := q.Finish(ctx, retry, true, 0); !ok || err != nil {
		t.Fatal(err)
	}
	if n := r.ZCard(ctx, "watch_revoke:delivered").Val(); n != 10000 {
		t.Fatal("delivery history cap", n)
	}
	if err := r.ZScore(ctx, "watch_revoke:delivered", "stale").Err(); !errors.Is(err, redis.Nil) {
		t.Fatal("stale delivery retained", err)
	}
	if ttl := r.TTL(ctx, "watch_revoke:delivered").Val(); ttl < 59*time.Minute || ttl > time.Hour {
		t.Fatal(ttl)
	}
	enqueue(devicewatch.Unbound, now+2)
	old := claim()
	must(q.CancelUnbound(ctx, id, now+1))
	if ok, err := q.Current(ctx, old); !ok || err != nil {
		t.Fatal("new unbind canceled")
	}
	must(q.CancelUnbound(ctx, id, now+2))
	if ok, err := q.Current(ctx, old); ok || err != nil {
		t.Fatal("canceled lease still current")
	}
	if ok, err := q.Finish(ctx, old, false, 0); ok || err != nil {
		t.Fatal("resurrected canceled lease")
	}
	enqueue(devicewatch.Unbound, now+2)
	if r.HExists(ctx, "watch_revoke:items", id).Val() {
		t.Fatal("late post-commit enqueue after rebind")
	}
	enqueue(devicewatch.ShareRevoked, now+2)
	expired := claim()
	expired.ExpiresAtMS = 1
	body, err := json.Marshal(expired)
	must(err)
	must(r.HSet(ctx, "watch_revoke:items", id, body).Err())
	must(r.ZAdd(ctx, "watch_revoke:due", redis.Z{Member: id}, redis.Z{Member: "orphan"}).Err())
	must(r.ZAdd(ctx, "watch_revoke:age", redis.Z{Member: "orphan"}).Err())
	must(r.HSet(ctx, "watch_revoke:leases", "orphan", "old").Err())
	if items, err := q.Claim(ctx, 32, time.Second); err != nil || len(items) > 0 {
		t.Fatal("claimed expired or orphan")
	}
	b, err := q.Backlog(ctx)
	must(err)
	if b.Expired != 1 || b.Delivered != 1 || b.Pending != 0 || b.OldestAge != 0 || r.Exists(ctx, "watch_revoke:due", "watch_revoke:age", "watch_revoke:leases").Val() != 0 {
		t.Fatal(b)
	}
}
