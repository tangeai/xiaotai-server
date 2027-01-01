package mysql_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/analytics"
	"thing-connect/internal/cache"
	"thing-connect/internal/store/mysql"
	"thing-connect/internal/store/mysql/migrate"
	"thing-connect/internal/testenv"
)

// Simulate losing the commit acknowledgement by applying each ID twice,
// concurrently with independent writers targeting the same ordered keys.
func TestAnalyticsConcurrentReplay(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	store := mysql.NewAnalytics(db)
	ctx := context.Background()
	const date = "2099-01-17"
	defer db.Exec("DELETE FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='voip_call'", date)
	defer db.Exec("DELETE FROM admin_stats_flush_batch WHERE service_name='analytics-test'")
	// A failed upsert must roll back its ledger insert.
	bad := analytics.FlushBatch{BatchID: fmt.Sprintf("%032x", 179000), Service: "analytics-test", Rows: []analytics.Row{{Key: analytics.Key{Date: "not-a-date", Feature: analytics.VoIPCall}, Count: 1}}}
	if err := store.ApplyBatch(ctx, bad); err == nil {
		t.Fatal("invalid date accepted")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		b := analytics.FlushBatch{BatchID: fmt.Sprintf("%032x", 179000+i), Service: "analytics-test", Rows: []analytics.Row{
			{Key: analytics.Key{Date: date, Feature: analytics.VoIPCall}, Count: 3},
			{Key: analytics.Key{Date: date, Feature: analytics.VoIPCall, DimKey: "direction", DimVal: "inbound"}, Count: 1},
			{Key: analytics.Key{Date: date, Feature: analytics.VoIPCall, DimKey: "direction", DimVal: "outbound"}, Count: 2},
		}}
		for j := 0; j < 2; j++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := store.ApplyBatch(ctx, b); err != nil {
					t.Error(err)
				}
			}()
		}
	}
	wg.Wait()
	var counts []int
	if err := db.Select(&counts, "SELECT usage_count FROM admin_stats_daily_feature_usage WHERE stat_date=? AND feature_key='voip_call' ORDER BY dim_key,dim_val", date); err != nil || fmt.Sprint(counts) != "[24 8 16]" {
		t.Fatal(counts, err)
	}
	var n int
	if err := db.Get(&n, "SELECT COUNT(*) FROM admin_stats_flush_batch WHERE service_name='analytics-test'"); err != nil || n != 8 {
		t.Fatal(n, err)
	}
	t.Logf("committed batches=%d total/inbound/outbound=%v", n, counts)
}

func TestAnalyticsHLLRedis(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	store := cache.NewAnalyticsHLL(client)
	ctx := context.Background()
	for _, kind := range []string{"dau:device", "dau:user", "login:user", "feat:device_watch"} {
		suffix := kind + ":2099-01-17"
		key := "thingconnect:admin:stats:hll:" + suffix
		defer client.Del(ctx, key)
		for i := 0; i < 2; i++ {
			if err := store.AddMembers(ctx, map[string][]string{suffix: {"a", "a", "b"}}); err != nil {
				t.Fatal(err)
			}
		}
		ttl, err := client.TTL(ctx, key).Result()
		if err != nil || ttl > 3024000*time.Second || ttl < 3023998*time.Second || client.PFCount(ctx, key).Val() != 2 {
			t.Fatal(key, ttl, err)
		}
		t.Logf("%s TTL=%v UV=2", key, ttl)
	}
}
