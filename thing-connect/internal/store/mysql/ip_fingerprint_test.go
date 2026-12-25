package mysql_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/store"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/testenv"
)

func fingerprintClient(t *testing.T) *redis.Client {
	t.Helper()
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestIPFingerprintWindow(t *testing.T) {
	ctx := context.Background()
	rdb := fingerprintClient(t)
	cache := mysqlstore.NewCacheStore(rdb)
	ip := uniqueDevID()
	key := "rate_ip_fps:" + ip
	t.Cleanup(func() { _ = rdb.Del(ctx, key).Err() })
	check := func(fp string, limit int, window time.Duration, want bool) {
		t.Helper()
		got, err := cache.AdmitIPFingerprint(ctx, ip, fp, limit, window)
		if err != nil || got != want {
			t.Fatalf("admit %q with limit %d = %t, %v, want %t", fp, limit, got, err, want)
		}
	}
	deadline := func() time.Duration {
		t.Helper()
		d, err := rdb.PExpireTime(ctx, key).Result()
		if err != nil || d <= 0 {
			t.Fatalf("deadline = %v, %v", d, err)
		}
		return d
	}

	check("a", 2, time.Minute, true)
	first := deadline()
	check("b", 2, time.Hour, true)
	check("a", 2, time.Hour, true)
	check("c", 2, time.Hour, false)
	check("c", 2, time.Hour, false)
	check("a", 1, time.Hour, false)
	if n, err := rdb.SCard(ctx, key).Result(); err != nil || n != 2 {
		t.Fatalf("after denial and limit reduction: size = %d, %v", n, err)
	}
	check("c", 3, time.Hour, true)
	if got := deadline(); got != first {
		t.Fatalf("window moved from %v to %v", first, got)
	}

	// A legacy writer inserts even rejected members and refreshes the TTL.
	if err := rdb.SAdd(ctx, key, "legacy-denied").Err(); err != nil {
		t.Fatal(err)
	}
	if err := rdb.PExpire(ctx, key, 12345*time.Millisecond).Err(); err != nil {
		t.Fatal(err)
	}
	legacy := deadline()
	for _, fp := range []string{"a", "legacy-denied", "new"} {
		check(fp, 3, time.Minute, false)
	}
	if got := deadline(); got != legacy {
		t.Fatalf("legacy deadline moved from %v to %v", legacy, got)
	}

	// An interrupted legacy SADD may leave a persistent set. Repair it
	// even when denying access, without resetting its membership.
	if err := rdb.Persist(ctx, key).Err(); err != nil {
		t.Fatal(err)
	}
	check("legacy-denied", 3, time.Minute, false)
	repaired := deadline()
	check("new", 3, time.Hour, false)
	if got := deadline(); got != repaired {
		t.Fatalf("repaired deadline moved from %v to %v", repaired, got)
	}
	if n, err := rdb.SCard(ctx, key).Result(); err != nil || n != 4 {
		t.Fatalf("after repair: size = %d, %v", n, err)
	}
}

func TestIPFingerprintExpiry(t *testing.T) {
	ctx := context.Background()
	rdb := fingerprintClient(t)
	cache := mysqlstore.NewCacheStore(rdb)
	ip := uniqueDevID()
	key := "rate_ip_fps:" + ip
	t.Cleanup(func() { _ = rdb.Del(ctx, key).Err() })
	for i, window := range []time.Duration{time.Millisecond, 2500 * time.Millisecond} {
		before, err := rdb.Time(ctx).Result()
		if err != nil {
			t.Fatal(err)
		}
		ok, err := cache.AdmitIPFingerprint(ctx, ip, fmt.Sprint(i), 1, window)
		if err != nil || !ok {
			t.Fatalf("new window %v: %t, %v", window, ok, err)
		}
		deadline, err := rdb.PExpireTime(ctx, key).Result()
		if err != nil {
			t.Fatal(err)
		}
		after, err := rdb.Time(ctx).Result()
		if err != nil {
			t.Fatal(err)
		}
		// Expire keeps the legacy whole-second precision and one-second minimum.
		start := deadline.Milliseconds() - int64(i+1)*1000
		if start < before.UnixMilli() || start > after.UnixMilli() {
			t.Fatalf("unexpected deadline %v for %v", deadline, window)
		}
		if i == 0 {
			time.Sleep(1100 * time.Millisecond)
		}
	}
}

func TestIPFingerprintConcurrentAdmission(t *testing.T) {
	ctx := context.Background()
	a, b := fingerprintClient(t), fingerprintClient(t)
	stores := []store.CacheStore{mysqlstore.NewCacheStore(a), mysqlstore.NewCacheStore(b)}
	ip := uniqueDevID()
	key := "rate_ip_fps:" + ip
	t.Cleanup(func() { _ = a.Del(ctx, key).Err() })
	const limit = 50
	var admitted atomic.Int32
	var wg sync.WaitGroup
	start := make(chan struct{})
	for i := 0; i < 64; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			ok, err := stores[i%2].AdmitIPFingerprint(ctx, ip, fmt.Sprint(i), limit, time.Minute)
			if err != nil {
				t.Error(err)
			} else if ok {
				admitted.Add(1)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	if n, err := a.SCard(ctx, key).Result(); err != nil || n != limit || admitted.Load() != limit {
		t.Fatalf("size = %d, admitted = %d, err = %v", n, admitted.Load(), err)
	}
}
