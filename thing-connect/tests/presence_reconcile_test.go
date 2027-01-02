package tests

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"thing-connect/internal/brokerapi"
	"thing-connect/internal/cache"
	"thing-connect/internal/presence"
	mysqlstore "thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

type countedConnections struct {
	presence.ConnectionStore
	reads atomic.Int32
}

func (s *countedConnections) LatestConnectedAt(ctx context.Context, ids []string) (map[string]time.Time, error) {
	s.reads.Add(1)
	return s.ConnectionStore.LatestConnectedAt(ctx, ids)
}

func TestReconcileLeaderFiltersPersistedPages(t *testing.T) {
	cfg := loadConfig(t)
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	rdb := testenv.OpenRedisOrSkip(t, cfg)
	defer rdb.Close()
	ctx := context.Background()
	const boundary = "presence:connections:gap_cleared"
	const gap = "presence:connections:gap"
	for _, key := range []string{boundary, gap} {
		value, err := rdb.Get(ctx, key).Result()
		if err == nil {
			defer rdb.Set(ctx, key, value, 0)
		} else {
			defer rdb.Del(ctx, key)
		}
		rdb.Del(ctx, key)
	}
	const prefix = "reconcile186-"
	connections := &countedConnections{ConnectionStore: mysqlstore.NewDeviceConnectionStore(db)}
	at := time.Now().Add(-time.Hour).UTC().Truncate(time.Millisecond)
	const n = 1001
	items := make([]presence.Observation, n)
	keys := make([]string, n)
	ids := make([]string, n)
	for i := range items {
		ids[i] = fmt.Sprintf("sn_%s%04d", prefix, i)
		items[i] = presence.Observation{ClientID: ids[i], ConnectedAt: at, IP: "192.0.2.1"}
		keys[i] = "online:" + ids[i]
	}
	cleanup := func() {
		_, _ = db.Exec("DELETE FROM device_connection WHERE device_id LIKE ?", prefix+"%")
		rdb.Del(ctx, keys...)
		rdb.HDel(ctx, "presence:connections:pending", ids...)
		rdb.ZRem(ctx, "presence:connections:pending_since", ids)
		rdb.ZRem(ctx, "presence:connections:inflight", ids)
	}
	cleanup()
	defer cleanup()
	if err := connections.SaveConnections(ctx, items); err != nil {
		t.Fatal(err)
	}
	if err := rdb.Set(ctx, keys[0], "old", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	var requests atomic.Int32
	var incremental atomic.Bool
	entered, release := make(chan struct{}), make(chan struct{})
	var unblock sync.Once
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v5/clients_v2" || r.URL.Query().Get("limit") != "1000" {
			t.Error("unexpected broker request", r.URL)
		}
		if requests.Add(1) == 1 {
			close(entered)
			<-release
		}
		start, end, cursor := 0, 1000, "tail"
		if r.URL.Query().Get("cursor") == "tail" {
			start, end, cursor = 1000, n, ""
		}
		var data []map[string]any
		for i := start; i < end; i++ {
			ts := at.Add(500 * time.Microsecond)
			if i == 2 {
				ts = at.Add(-time.Minute)
			}
			if incremental.Load() && i == 0 {
				ts = at.Add(time.Millisecond)
			}
			data = append(data, map[string]any{"clientid": ids[i], "connected_at": ts, "ip_address": "192.0.2.2"})
		}
		if err := json.NewEncoder(w).Encode(map[string]any{"meta": map[string]string{"cursor": cursor}, "data": data}); err != nil {
			t.Error(err)
		}
	}))
	defer server.Close()
	defer unblock.Do(func() { close(release) })
	broker, err := brokerapi.New(brokerapi.Config{URL: server.URL, APIKey: "fixture"})
	if err != nil {
		t.Fatal(err)
	}
	store := &cache.PresenceStore{Client: rdb}
	leader := presence.New(store, connections, nil)
	follower := presence.New(&cache.PresenceStore{Client: rdb}, connections, nil)
	if err := store.MarkGap(ctx, time.Now().Add(-time.Second)); err != nil {
		t.Fatal(err)
	}
	subscribedAt := time.Now().Add(-time.Second)
	done := make(chan error, 1)
	go func() { done <- leader.Reconcile(ctx, broker, subscribedAt) }()
	select {
	case <-entered:
	case err := <-done:
		t.Fatal("listing did not start", err)
	case <-time.After(5 * time.Second):
		t.Fatal("leader timeout")
	}
	if err := follower.Reconcile(ctx, broker, subscribedAt); err == nil || requests.Load() != 1 {
		t.Fatal("follower listed while leader held lease", err)
	}
	unblock.Do(func() { close(release) })
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// A peer checking the just-completed listing may already hold the
	// lease. Other followers must be able to adopt it in the same round.
	if ok, err := store.TryAcquireReconcileLock(ctx, "peer", 30*time.Second); !ok || err != nil {
		t.Fatal("peer lease", err)
	}
	err = follower.Reconcile(ctx, broker, subscribedAt)
	if releaseErr := store.ReleaseReconcileLock(ctx, "peer"); releaseErr != nil {
		t.Fatal(releaseErr)
	}
	if err != nil {
		t.Fatal(err)
	}
	if follower.Metrics()["presence_reconcile_last_ms"] == 0 || follower.NeedsReconcile() || requests.Load() != 2 || connections.reads.Load() != 2 {
		t.Fatalf("startup not shared: pages=%d reads=%d", requests.Load(), connections.reads.Load())
	}
	if n := rdb.Exists(ctx, keys...).Val(); n != int64(len(keys)) {
		t.Fatal("missing online keys", n)
	}
	if ttl := rdb.PTTL(ctx, keys[0]).Val(); ttl < 140*time.Second || ttl > presence.TTL {
		t.Fatal("online TTL not refreshed", ttl)
	}
	if got := store.Metrics()["presence_connection_updates_total"]; got != 0 {
		t.Fatalf("requeued %d persisted snapshots", got)
	}
	if _, err := db.Exec("DELETE FROM device_connection WHERE device_id=?", prefix+"1000"); err != nil {
		t.Fatal(err)
	}
	incremental.Store(true)
	follower.SubscriptionGap()
	time.Sleep(2 * time.Millisecond)
	if err := follower.Reconcile(ctx, broker, time.Time{}); err != nil {
		t.Fatal(err)
	}
	if follower.NeedsReconcile() || requests.Load() != 4 || connections.reads.Load() != 4 {
		t.Fatal("real gap suppressed by an earlier listing")
	}
	claim, err := store.ClaimPending(ctx)
	if err != nil || len(claim.Batch) != 2 || claim.Batch[0].ClientID != ids[0] || claim.Batch[1].ClientID != ids[1000] {
		t.Fatalf("expected newer and missing connections only, got %v %v", claim.Batch, err)
	}
	if err := store.Ack(ctx, claim); err != nil {
		t.Fatal(err)
	}
}
