package cache_test

import (
	"context"
	"fmt"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/cache"
	"thing-connect/internal/call"
)

// Each service has its own recorder. No synchronization between instances
// can prevent a duplicate claim or notification in the store under test.
type measuredRooms struct {
	*cache.CallRooms
	processed int
	reclaimed []string
}

func (m *measuredRooms) ReapDue(ctx context.Context, limit int, p call.RoomPolicy) (call.ReapBatchResult, error) {
	result, err := m.CallRooms.ReapDue(ctx, limit, p)
	m.processed += result.Processed
	m.reclaimed = append(m.reclaimed, result.Reclaimed...)
	return result, err
}

func TestReapDueLimits(t *testing.T) {
	f := newRoomFixture(t)
	for _, limit := range []int{-1, 0, 65, 1000} {
		if _, err := f.store.ReapDue(context.Background(), limit, call.DefaultRoomPolicy()); err == nil {
			t.Fatalf("accepted limit %d", limit)
		}
	}
}

func TestReapDueThousandRooms(t *testing.T) {
	for _, workers := range []int{1, 3} {
		t.Run(fmt.Sprintf("workers_%d", workers), func(t *testing.T) {
			f := newRoomFixture(t)
			ctx := context.Background()
			const count = 1000
			const index = "call:rooms:active"
			ids := make([]string, count)
			var online []string
			t.Cleanup(func() {
				if len(online) > 0 {
					if err := f.rdb.Del(ctx, online...).Err(); err != nil {
						t.Error(err)
					}
				}
			})
			pipe := f.rdb.Pipeline()
			for i := range ids {
				id := f.prefix + strconv.Itoa(i)
				ids[i] = id
				caller, callee := id+"-a", id+"-b"
				pipe.HSet(ctx, "room:"+id, "status", "answered", "caller", caller, "answered_by", callee, "targets", `["`+callee+`"]`)
				pipe.Set(ctx, "room:"+id+":answered", callee, time.Minute)
				for _, device := range []string{caller, callee} {
					pipe.Set(ctx, "room:lock:"+device, id, time.Minute)
					online = append(online, "online:sn_"+device)
					pipe.Set(ctx, "online:sn_"+device, "1", time.Minute)
				}
				pipe.ZAdd(ctx, index, redis.Z{Member: id, Score: -1})
			}
			if _, err := pipe.Exec(ctx); err != nil {
				t.Fatal(err)
			}
			for _, expired := range []bool{false, true} {
				if expired {
					for _, id := range ids {
						pipe.Del(ctx, "online:sn_"+id+"-b")
						pipe.HSet(ctx, "room:"+id, "callee_offline_since", 1)
						pipe.ZAdd(ctx, index, redis.Z{Member: id, Score: -1})
					}
					if _, err := pipe.Exec(ctx); err != nil {
						t.Fatal(err)
					}
				}
				stores := make([]*measuredRooms, workers)
				sinks := make([]callCapture, workers)
				start := make(chan struct{})
				var wg sync.WaitGroup
				for i := range stores {
					stores[i] = &measuredRooms{CallRooms: cache.NewCallRooms(f.rdb)}
					service := call.NewService(callPresenceOK, stores[i], &sinks[i])
					wg.Add(1)
					go func() {
						defer wg.Done()
						<-start
						service.ReapOnce(ctx)
						if service.Metrics()["call_reap_skipped_total"] != 0 {
							t.Error("skipped due batch")
						}
					}()
				}
				before := time.Now()
				close(start)
				wg.Wait()
				elapsed := time.Since(before)
				if elapsed >= time.Second {
					t.Errorf("round took %s", elapsed)
				}
				processed := 0
				claimed, sent := map[string]int{}, map[string]int{}
				for i, store := range stores {
					processed += store.processed
					for _, id := range store.reclaimed {
						claimed[id]++
					}
					for _, event := range sinks[i].events {
						if event.Kind != "room_cancel" || event.Payload["reason"] != "peer_offline" || event.Target != event.RoomID+"-a" {
							t.Fatalf("bad event %+v", event)
						}
						sent[event.RoomID]++
					}
				}
				t.Logf("expired=%t processed=%d reclaimed=%d notified=%d elapsed=%s", expired, processed, len(claimed), len(sent), elapsed)
				if processed != count {
					t.Fatalf("overlap or missed work: %d", processed)
				}
				if !expired {
					if len(claimed)+len(sent) != 0 {
						t.Fatal("reclaimed live room")
					}
					now, err := f.rdb.Time(ctx).Result()
					if err != nil {
						t.Fatal(err)
					}
					scores := make([]*redis.FloatCmd, count)
					for i, id := range ids {
						scores[i] = pipe.ZScore(ctx, index, id)
					}
					if _, err = pipe.Exec(ctx); err != nil {
						t.Fatal(err)
					}
					for i, score := range scores {
						if score.Val() <= float64(now.UnixMilli()) {
							t.Fatalf("room %s still due", ids[i])
						}
					}
					continue
				}
				var keys []string
				for _, id := range ids {
					if claimed[id] != 1 || sent[id] != 1 {
						t.Fatalf("room %s claimed=%d sent=%d", id, claimed[id], sent[id])
					}
					keys = append(keys, "room:"+id, "room:"+id+":answered", "room:lock:"+id+"-a", "room:lock:"+id+"-b", "call:outbox:room:"+id)
				}
				if n, err := f.rdb.Exists(ctx, keys...).Result(); err != nil || n != 0 {
					t.Fatalf("room/lock/outbox keys remaining: %d %v", n, err)
				}
				if n, err := f.rdb.ZCount(ctx, index, "-inf", "0").Result(); err != nil || n != 0 {
					t.Fatalf("due entries remaining: %d %v", n, err)
				}
			}
		})
	}
}
