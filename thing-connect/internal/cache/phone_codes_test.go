package cache_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"thing-connect/internal/cache"
	"thing-connect/internal/sendlimit"
	"thing-connect/internal/testenv"
)

func TestPhoneCodesRedisConcurrencyAndAttempts(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	redis := testenv.OpenRedisOrSkip(t, cfg)
	defer redis.Close()
	ctx := context.Background()
	store := cache.NewPhoneCodeStore(redis)
	key := fmt.Sprintf("phone-fixture-%d", time.Now().UnixNano())
	challenge := "phone_code:{" + key + "}:challenge"
	pending := "phone_code:{" + key + "}:delivery"
	defer redis.Del(ctx, challenge, pending, "phone_code:limit:"+key)
	reserve := func(owner string) {
		t.Helper()
		if ok, err := store.ReserveDelivery(ctx, key, owner, time.Minute); err != nil || !ok {
			t.Fatalf("reservation failed: ok=%v err=%v", ok, err)
		}
	}
	publish := func(owner string, attempts int) {
		t.Helper()
		if ok, err := store.PublishDelivery(ctx, key, owner, "expected-digest", attempts, time.Minute); err != nil || !ok {
			t.Fatalf("publication failed: ok=%v err=%v", ok, err)
		}
	}
	reserve("old")
	if ok, err := store.ReserveDelivery(ctx, key, "contender", time.Minute); err != nil || ok {
		t.Fatal("concurrent delivery claimed active reservation", err)
	}
	if err := store.ReleaseDelivery(ctx, key, "old"); err != nil {
		t.Fatal(err)
	}
	reserve("current")
	if err := store.ReleaseDelivery(ctx, key, "old"); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.PublishDelivery(ctx, key, "old", "stale-digest", 2, time.Minute); err != nil || ok {
		t.Fatal("stale delivery changed new reservation", err)
	}
	publish("current", 2)
	for _, digest := range []string{"wrong", "wrong", "expected-digest"} {
		if ok, err := store.ConsumeCode(ctx, key, digest); err != nil || ok {
			t.Fatal("code accepted after invalid guesses", err)
		}
	}
	reserve("after-attempts")
	publish("after-attempts", 2)
	var accepted atomic.Int32
	var workers sync.WaitGroup
	for i := 0; i < 12; i++ {
		workers.Add(1)
		go func() {
			defer workers.Done()
			ok, err := store.ConsumeCode(ctx, key, "expected-digest")
			if err != nil {
				t.Error(err)
			}
			if ok {
				accepted.Add(1)
			}
		}()
	}
	workers.Wait()
	if accepted.Load() != 1 {
		t.Fatalf("acceptable consumption count = %d", accepted.Load())
	}
	reserve("expire")
	publish("expire", 2)
	if ttl := redis.PTTL(ctx, challenge).Val(); ttl <= 0 || ttl > time.Minute {
		t.Fatalf("code TTL = %s", ttl)
	}
	if err := redis.PExpireAt(ctx, challenge, time.Unix(1, 0)).Err(); err != nil {
		t.Fatal(err)
	}
	if ok, err := store.ConsumeCode(ctx, key, "expected-digest"); err != nil || ok {
		t.Fatal("expired code was accepted", err)
	}
	for i := 0; i < 3; i++ {
		if ok, err := store.AllowRequest(ctx, key, 2, time.Minute); err != nil || ok != (i < 2) {
			t.Fatalf("request #%d: allowed=%v err=%v", i+1, ok, err)
		}
	}
}

func TestPhoneSendLimitsChargeOnlyAdmittedRequests(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	store := cache.NewPhoneCodeStore(rdb)
	ctx := context.Background()
	globals := []string{"phone_code:limit:send:global:minute", "phone_code:limit:send:global:day"}
	rdb.Del(ctx, globals...)
	defer rdb.Del(ctx, globals...)
	key := fmt.Sprintf("fixture-admission-%d", time.Now().UnixNano())
	allow := func(phone, ip string, want bool) {
		t.Helper()
		p, _ := sendlimit.SMS([]byte(sendlimit.SMSDefault))
		p.IP = 1
		wait, err := store.AllowSend(ctx, phone+key, ip+key, p)
		got := wait == 0
		if err != nil || got != want {
			t.Fatalf("admission for %s/%s = %v, err=%v", phone, ip, got, err)
		}
	}
	allow("a", "first", true)
	allow("a", "second", false)
	allow("b", "first", false)
	allow("b", "second", true)
}
