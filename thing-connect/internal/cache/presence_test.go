package cache_test

import (
	"context"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/cache"
	"thing-connect/internal/presence"
	"thing-connect/internal/testenv"
)

func TestPresenceBatchRedisCompatibility(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	id := "sn_presence_batch_test"
	key := "online:" + id
	t.Cleanup(func() { rdb.Del(ctx, key) })
	store := cache.PresenceStore{Client: rdb}
	// The expiry assertion uses the Redis clock. Anchor the observation to
	// that same clock so host/VM skew cannot lengthen the expected TTL.
	serverTime, err := rdb.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	now := serverTime.UTC()
	online := presence.Observation{ClientID: id, At: now, ExpiresAt: now.Add(presence.TTL)}
	if err := store.Project(ctx, []presence.Observation{online}); err != nil {
		t.Fatal(err)
	}
	if got := rdb.Get(ctx, key).Val(); got != now.Format(time.RFC3339Nano) {
		t.Fatalf("timestamp=%q", got)
	}
	if ttl := rdb.PTTL(ctx, key).Val(); ttl < 149*time.Second || ttl > presence.TTL {
		t.Fatalf("ttl=%s", ttl)
	}
	offline := presence.Observation{ClientID: id, At: now, ExpiresAt: now.Add(presence.TTL), Offline: true}
	if err := store.Project(ctx, []presence.Observation{offline, online}); err != nil {
		t.Fatal(err)
	}
	if rdb.Exists(ctx, key).Val() != 1 {
		t.Fatal("reconnect lost")
	}
	if err := store.Project(ctx, []presence.Observation{online, offline}); err != nil {
		t.Fatal(err)
	}
	if rdb.Exists(ctx, key).Val() != 1 {
		t.Fatal("unversioned disconnect deleted current connection")
	}
	older := online
	before := store.Metrics()
	older.At = now.Add(-time.Minute)
	older.ExpiresAt = older.At.Add(presence.TTL)
	if err := store.Project(ctx, []presence.Observation{older}); err != nil {
		t.Fatal(err)
	}
	if ttl := rdb.PTTL(ctx, key).Val(); ttl < 148*time.Second {
		t.Fatalf("reordered observation shortened ttl to %s", ttl)
	}
	after := store.Metrics()
	if after["presence_online_updates_total"] != before["presence_online_updates_total"] || after["presence_online_ignored_total"] != before["presence_online_ignored_total"]+1 {
		t.Fatalf("old observation counted as update: before=%v after=%v", before, after)
	}
	expired := online
	expired.At = now.Add(-2 * presence.TTL)
	expired.ExpiresAt = expired.At.Add(presence.TTL)
	if err := store.Project(ctx, []presence.Observation{expired}); err != nil {
		t.Fatal(err)
	}
	if rdb.Exists(ctx, key).Val() != 1 {
		t.Fatal("expired retry deleted a newer observation")
	}
	rdb.Del(ctx, key)
	if err := store.Project(ctx, []presence.Observation{expired}); err != nil {
		t.Fatal(err)
	}
	if rdb.Exists(ctx, key).Val() != 0 {
		t.Fatal("retry revived expired observation")
	}
	if err := rdb.ScriptFlush(ctx).Err(); err != nil {
		t.Fatal(err)
	}
	if err := store.Project(ctx, []presence.Observation{online}); err != nil {
		t.Fatalf("script cache loss: %v", err)
	}
	if rdb.Exists(ctx, key).Val() != 1 {
		t.Fatal("script reload skipped the batch")
	}
}

func TestPendingConnectionsSurviveRestartAndCompareAck(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	id := "sn_presence_pending_test"
	t.Cleanup(func() {
		rdb.Del(ctx, "online:"+id)
		rdb.HDel(ctx, "presence:connections:pending", id)
		rdb.ZRem(ctx, "presence:connections:pending_since", id)
		rdb.ZRem(ctx, "presence:connections:inflight", id)
	})
	first := &cache.PresenceStore{Client: rdb}
	now := time.Now().UTC().Truncate(time.Millisecond)
	old := presence.Observation{ClientID: id, IP: "192.0.2.1", At: now, ExpiresAt: now.Add(presence.TTL), ConnectedAt: now}
	if err := first.Project(ctx, []presence.Observation{old}); err != nil {
		t.Fatal(err)
	}
	// Older deployments have pending snapshots without an age index.
	if err := rdb.ZRem(ctx, "presence:connections:pending_since", id).Err(); err != nil {
		t.Fatal(err)
	}
	restarted := &cache.PresenceStore{Client: rdb}
	batch, err := restarted.ClaimPending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var saved presence.Observation
	for _, o := range batch.Batch {
		if o.ClientID == id {
			saved = o
		}
	}
	if _, err := rdb.ZScore(ctx, "presence:connections:pending_since", id).Result(); err != nil {
		t.Fatal("legacy snapshot age not recovered:", err)
	}
	if saved.IP != old.IP {
		t.Fatal("restart lost pending connection")
	}
	newer := old
	newer.IP = "2001:db8::1"
	newer.ConnectedAt = now.Add(time.Second)
	if err := restarted.Project(ctx, []presence.Observation{newer}); err != nil {
		t.Fatal(err)
	}
	if err := restarted.Ack(ctx, batch); err != nil {
		t.Fatal(err)
	}
	// An old broker event cannot replace a newer pending snapshot.
	if err := restarted.Project(ctx, []presence.Observation{old}); err != nil {
		t.Fatal(err)
	}
	batch, err = restarted.ClaimPending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range batch.Batch {
		if o.ClientID == id {
			found = true
			if o.IP != newer.IP {
				t.Fatal("old event overwrote new IP")
			}
			if err := restarted.Ack(ctx, batch); err != nil {
				t.Fatal(err)
			}
		}
	}
	if !found {
		t.Fatal("old acknowledgement deleted newer snapshot")
	}
	if rdb.HExists(ctx, "presence:connections:pending", id).Val() {
		t.Fatal("successful snapshot not acknowledged")
	}
}

type stalledConnectionWriter struct{ calls atomic.Int64 }

func (s *stalledConnectionWriter) LatestConnectedAt(context.Context, []string) (map[string]time.Time, error) {
	return map[string]time.Time{}, nil
}

func (s *stalledConnectionWriter) SaveConnections(ctx context.Context, batch []presence.Observation) error {
	s.calls.Add(1)
	<-ctx.Done()
	return ctx.Err()
}
func TestRedisProjectionProgressesWhileSQLIsBlocked(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	const id = "sn_projection_isolation_test"
	const second = "sn_projection_second_test"
	t.Cleanup(func() {
		rdb.Del(context.Background(), "online:"+id, "online:"+second)
		rdb.HDel(context.Background(), "presence:connections:pending", id)
		rdb.ZRem(context.Background(), "presence:connections:pending_since", id)
		rdb.ZRem(context.Background(), "presence:connections:inflight", id)
	})
	adapter := &cache.PresenceStore{Client: rdb}
	writer := &stalledConnectionWriter{}
	projector := presence.New(adapter, writer, nil)
	done := make(chan struct{})
	go func() { projector.Run(ctx); close(done) }()
	now := time.Now().UTC()
	projector.Observe(presence.Observation{ClientID: id, IP: "192.0.2.3", At: now, ConnectedAt: now})
	deadline := time.Now().Add(3 * time.Second)
	for writer.calls.Load() == 0 {
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("SQL worker never received pending IP")
		}
		time.Sleep(10 * time.Millisecond)
	}
	projector.Observe(presence.Observation{ClientID: second, At: time.Now()})
	deadline = time.Now().Add(time.Second)
	for rdb.Exists(context.Background(), "online:"+second).Val() == 0 {
		if time.Now().After(deadline) {
			cancel()
			<-done
			t.Fatal("SQL failure stalled heartbeats")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("workers did not stop")
	}
	if !rdb.HExists(context.Background(), "presence:connections:pending", id).Val() {
		t.Fatal("shutdown discarded pending IP")
	}
}

func TestConnectionBacklogAgeAndConditionalAcknowledgement(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	const id = "sn_backlog_metrics_test"
	t.Cleanup(func() {
		rdb.Del(ctx, "online:"+id)
		rdb.HDel(ctx, "presence:connections:pending", id)
		rdb.ZRem(ctx, "presence:connections:pending_since", id)
		rdb.ZRem(ctx, "presence:connections:inflight", id)
	})
	s := &cache.PresenceStore{Client: rdb}
	now := time.Now().UTC().Truncate(time.Millisecond)
	old := presence.Observation{ClientID: id, IP: "192.0.2.1", At: now, ExpiresAt: now.Add(presence.TTL), ConnectedAt: now}
	if err := s.Project(ctx, []presence.Observation{old}); err != nil {
		t.Fatal(err)
	}
	first, err := s.ClaimPending(ctx)
	if err != nil || len(first.Batch) == 0 {
		t.Fatal("missing first claim", err)
	}
	score, err := rdb.ZScore(ctx, "presence:connections:pending_since", id).Result()
	if err != nil {
		t.Fatal(err)
	}
	newer := old
	newer.IP = "192.0.2.2"
	newer.ConnectedAt = now.Add(time.Second)
	if err := s.Project(ctx, []presence.Observation{newer}); err != nil {
		t.Fatal(err)
	}
	if err := s.Ack(ctx, first); err != nil {
		t.Fatal(err)
	}
	if got := rdb.ZScore(ctx, "presence:connections:pending_since", id).Val(); got != score {
		t.Fatal("new snapshot reset waiting age or old ACK deleted index")
	}
	metrics, err := s.Backlog(ctx)
	if err != nil || metrics.Pending < 1 || metrics.OldestAt.IsZero() {
		t.Fatalf("backlog=%+v err=%v", metrics, err)
	}
	second, err := s.ClaimPending(ctx)
	if err != nil || len(second.Batch) == 0 {
		t.Fatal("updated snapshot not released", err)
	}
	if err := s.Ack(ctx, first); err != nil {
		t.Fatal(err)
	}
	if _, err := rdb.ZScore(ctx, "presence:connections:inflight", id).Result(); err != nil {
		t.Fatal("duplicate old Ack released a newer claim", err)
	}
	if err := s.Ack(ctx, second); err != nil {
		t.Fatal(err)
	}
	if _, err := rdb.ZScore(ctx, "presence:connections:pending_since", id).Result(); err == nil {
		t.Fatal("successful ACK retained age index")
	}
}

func TestGapMarkerClearsOnlyLossesBeforeListing(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	t.Cleanup(func() { _ = rdb.Close() })
	ctx := context.Background()
	const key = "presence:connections:gap"
	const clearedKey = "presence:connections:gap_cleared"
	for _, k := range []string{key, clearedKey} {
		previous, hadPrevious := rdb.Get(ctx, k).Val(), rdb.Exists(ctx, k).Val() == 1
		t.Cleanup(func() {
			if hadPrevious {
				rdb.Set(context.Background(), k, previous, 0)
			} else {
				rdb.Del(context.Background(), k)
			}
		})
	}
	rdb.Del(ctx, clearedKey)
	s := &cache.PresenceStore{Client: rdb}
	const owner = "gap-test"
	if ok, err := s.TryAcquireReconcileLock(ctx, owner, 30*time.Second); !ok || err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.ReleaseReconcileLock(ctx, owner) }()
	listedFrom := time.Now()

	rdb.Set(ctx, key, "1", 0)
	if err := s.ClearGap(ctx, owner, listedFrom); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); gap {
		t.Fatal("legacy marker survived a completed listing")
	}

	if err := s.MarkGap(ctx, listedFrom.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkGap(ctx, listedFrom.Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := s.ClearGap(ctx, owner, listedFrom); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); !gap {
		t.Fatal("loss during listing was cleared")
	}
	if err := s.ClearGap(ctx, owner, listedFrom.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); gap {
		t.Fatal("later listing did not clear the marker")
	}

	// A writer that persists an already resolved loss after the clear (any
	// instance) must not resurrect the shared marker.
	if err := s.MarkGap(ctx, listedFrom.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); gap {
		t.Fatal("late write of a resolved loss resurrected the marker")
	}
	if err := s.ClearGap(ctx, owner, listedFrom); err != nil {
		t.Fatal(err)
	}
	if err := s.MarkGap(ctx, listedFrom.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); gap {
		t.Fatal("an older listing moved the cleared boundary backwards")
	}
	if err := s.MarkGap(ctx, listedFrom.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	if gap, _ := s.HasGap(ctx); !gap {
		t.Fatal("loss after the latest listing was ignored")
	}
}

func TestConnectionClaimsFIFOConcurrentWorkersAndTakeover(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx := context.Background()
	const pending = "presence:connections:pending"
	const since = "presence:connections:pending_since"
	const inflight = "presence:connections:inflight"
	const total = 3 * presence.BatchSize
	items := make([]presence.Observation, total)
	members := make([]string, total)
	ages := make([]redis.Z, total)
	now := time.Now().UTC().Truncate(time.Millisecond)
	for i := range items {
		id := fmt.Sprintf("sn_fifo_%04d", total-i)
		items[i] = presence.Observation{ClientID: id, IP: "192.0.2.1", ConnectedAt: now}
		members[i] = id
		ages[i] = redis.Z{Member: id, Score: float64(now.UnixMilli() - total + int64(i))}
	}
	defer func() {
		rdb.HDel(ctx, pending, members...)
		rdb.ZRem(ctx, since, members)
		rdb.ZRem(ctx, inflight, members)
	}()
	s := &cache.PresenceStore{Client: rdb}
	if err := s.Project(ctx, items); err != nil {
		t.Fatal(err)
	}
	if err := rdb.ZAdd(ctx, since, ages...).Err(); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	var claims [3]presence.ConnectionClaim
	start := make(chan struct{})
	for i := range claims {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-start
			var err error
			claims[i], err = (&cache.PresenceStore{Client: rdb}).ClaimPending(ctx)
			if err != nil {
				t.Error(err)
			}
		}(i)
	}
	close(start)
	wg.Wait()
	seen := map[string]bool{}
	var abandoned, slow presence.ConnectionClaim
	for _, claim := range claims {
		if len(claim.Batch) != presence.BatchSize {
			t.Fatalf("batch size %d", len(claim.Batch))
		}
		offset := -1
		for start := 0; start < total; start += presence.BatchSize {
			if claim.Batch[0].ClientID == items[start].ClientID {
				offset = start
			}
		}
		for i, o := range claim.Batch {
			if offset < 0 || seen[o.ClientID] || o.ClientID != items[offset+i].ClientID {
				t.Fatalf("overlap or non-FIFO claim at %s", o.ClientID)
			}
			seen[o.ClientID] = true
		}
		if offset == 0 {
			abandoned = claim
		} else if offset == presence.BatchSize {
			slow = claim
		} else if err := s.Ack(ctx, claim); err != nil {
			t.Fatal(err)
		}
	}
	if other, err := s.ClaimPending(ctx); err != nil || len(other.Batch) != 0 {
		t.Fatalf("leased items reclaimed: %d %v", len(other.Batch), err)
	}
	until := int64(rdb.ZScore(ctx, inflight, items[0].ClientID).Val())
	serverNow, err := rdb.Time(ctx).Result()
	if err != nil {
		t.Fatal(err)
	}
	wait := time.UnixMilli(until).Sub(serverNow)
	if wait < 13*time.Second || wait > 15*time.Second {
		t.Fatalf("invalid lease remaining %v", wait)
	}
	// Keep one batch unacknowledged across the entire slow SQL write
	// and Redis ACK budgets. A second worker must still see no work.
	const slowWriteAndAck = 5*time.Second + 2*time.Second
	time.Sleep(slowWriteAndAck)
	if other, err := s.ClaimPending(ctx); err != nil || len(other.Batch) != 0 {
		t.Fatalf("slow write reclaimed before Ack: %d %v", len(other.Batch), err)
	}
	if err := s.Ack(ctx, slow); err != nil {
		t.Fatal(err)
	}
	time.Sleep(wait - slowWriteAndAck + 20*time.Millisecond)
	successor, err := s.ClaimPending(ctx)
	if err != nil || len(successor.Batch) != presence.BatchSize || successor.Lease == abandoned.Lease {
		t.Fatalf("takeover failed: %v", err)
	}
	if err := s.Ack(ctx, abandoned); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{since, inflight} {
		if n := rdb.ZCard(ctx, key).Val(); n != presence.BatchSize {
			t.Fatalf("late Ack left %d in %s", n, key)
		}
	}
	if n := rdb.HLen(ctx, pending).Val(); n != presence.BatchSize {
		t.Fatalf("late Ack left %d snapshots", n)
	}
	if err := s.Ack(ctx, successor); err != nil {
		t.Fatal(err)
	}
	if n := rdb.Exists(ctx, pending, since, inflight).Val(); n != 0 {
		t.Fatalf("successful Ack retained %d keys", n)
	}
}

func TestReconcileLockOwnerFencesRenewReleaseAndCompletion(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../tests/testdata/config.yaml")
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx := context.Background()
	s := &cache.PresenceStore{Client: rdb}
	if ok, err := s.TryAcquireReconcileLock(ctx, "new", 30*time.Second); !ok || err != nil {
		t.Fatal(err)
	}
	defer func() { _ = s.ReleaseReconcileLock(ctx, "new") }()
	if err := s.RenewReconcileLock(ctx, "old", time.Minute); err == nil {
		t.Fatal("old owner renewed")
	}
	if err := s.ClearGap(ctx, "old", time.Now()); err == nil {
		t.Fatal("old owner published completion")
	}
	if err := s.ReleaseReconcileLock(ctx, "old"); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.TryAcquireReconcileLock(ctx, "old", time.Minute); ok || err != nil {
		t.Fatal("old owner released successor", err)
	}
	if err := s.RenewReconcileLock(ctx, "new", 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if ttl := rdb.PTTL(ctx, "presence:reconcile:lock").Val(); ttl < 29*time.Second || ttl > 30*time.Second {
		t.Fatal(ttl)
	}
}
