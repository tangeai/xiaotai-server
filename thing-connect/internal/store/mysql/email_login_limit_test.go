package mysql

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"thing-connect/internal/service"
	"thing-connect/internal/testenv"
)

func TestEmailLoginReservationsAreAtomicAndReleaseIsIdempotent(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx := context.Background()
	cache := NewCacheStore(rdb)
	source := uuid.NewString()
	accountKey := "login:email:failures:account-source:"
	ipKey := "login:email:failures:ip:" + source
	defer rdb.Del(ctx, ipKey, accountKey+source, accountKey+source+"-other")
	var accepted atomic.Int32
	var racers sync.WaitGroup
	for i := 0; i < 30; i++ {
		racers.Add(1)
		go func() {
			defer racers.Done()
			release, err := cache.ReserveEmailLoginAttempt(ctx, source, source, 11, 10, time.Minute)
			if errors.Is(err, service.ErrRateLimit) {
				return
			}
			if err != nil {
				t.Error(err)
			} else if release != nil {
				accepted.Add(1)
			}
		}()
	}
	racers.Wait()
	if accepted.Load() != 10 {
		t.Fatalf("accepted %d concurrent attempts, want 10", accepted.Load())
	}
	other := source + "-other"
	reserveOther := func() func(context.Context) error {
		t.Helper()
		release, err := cache.ReserveEmailLoginAttempt(ctx, source, other, 11, 10, time.Minute)
		if errors.Is(err, service.ErrRateLimit) {
			return nil
		}
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	release := reserveOther()
	if release == nil || reserveOther() != nil {
		t.Fatal("denied account attempts affected the remaining IP budget")
	}
	if err := release(ctx); err != nil {
		t.Fatal(err)
	}
	if reserveOther() == nil {
		t.Fatal("successful attempt did not release the IP reservation")
	}
	if err := release(ctx); err != nil || reserveOther() != nil {
		t.Fatal("a retry or expired attempt removed another attempt", err)
	}
}
