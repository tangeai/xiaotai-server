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
	defer db.Exec("DELETE FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='voip_call'", date)
	devices := []analytics.DeviceRow{{DeviceKey: analytics.DeviceKey{Date: date, Feature: analytics.VoIPCall, DeviceID: "B"}, Count: 3}}
	// A failed summary upsert must roll back the ledger and device writes.
	bad := analytics.FlushBatch{BatchID: fmt.Sprintf("%032x", 179000), Service: "analytics-test", DeviceRows: devices, Rows: []analytics.Row{{Key: analytics.Key{Date: "not-a-date", Feature: analytics.VoIPCall}, Count: 1}}}
	if err := store.ApplyBatch(ctx, bad); err == nil {
		t.Fatal("invalid date accepted")
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		b := analytics.FlushBatch{BatchID: fmt.Sprintf("%032x", 179000+i), Service: "analytics-test", DeviceRows: devices, Rows: []analytics.Row{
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
	var deviceCount int
	if err := db.Get(&deviceCount, "SELECT usage_count FROM admin_stats_daily_device_feature WHERE stat_date=? AND feature_key='voip_call' AND device_id='B'", date); err != nil || deviceCount != 24 {
		t.Fatal(deviceCount, err)
	}
	t.Logf("committed batches=%d total/inbound/outbound=%v", n, counts)
}

func TestAnalyticsHLLRedis(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	store := cache.NewAnalyticsHLL(client)
	ctx := context.Background()
	for _, kind := range []string{"dau:device", "dau:user", "login:user"} {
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

func TestAnalyticsChunkRollbackAndDistinctDevices(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	db := testenv.OpenDBOrSkip(t, cfg)
	defer db.Close()
	if err := migrate.Migrate(db); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	store := mysql.NewAnalytics(db)
	defer db.Exec("DELETE FROM admin_stats_flush_batch WHERE service_name='analytics-chunks'")
	for _, table := range []string{"admin_stats_daily_device_feature", "admin_stats_daily_feature_usage"} {
		defer db.Exec("DELETE FROM " + table + " WHERE feature_key='chunk_test'")
	}
	b := analytics.FlushBatch{BatchID: fmt.Sprintf("%032x", 179101), Service: "analytics-chunks"}
	for i := 0; i < 1051; i++ {
		id := fmt.Sprintf("d%04d", i)
		b.DeviceRows = append(b.DeviceRows, analytics.DeviceRow{DeviceKey: analytics.DeviceKey{Date: "2099-02-01", Feature: "chunk_test", DeviceID: id}, Count: 1})
		b.Rows = append(b.Rows, analytics.Row{Key: analytics.Key{Date: "2099-02-01", Feature: "chunk_test", DimKey: "kind", DimVal: id}, Count: 1})
	}
	b.Rows[1050].Date = "invalid"
	if err := store.ApplyBatch(ctx, b); err == nil {
		t.Fatal("expected final chunk error")
	}
	b.Rows[1050].Date = "2099-02-01"
	for i := 0; i < 2; i++ {
		if err := store.ApplyBatch(ctx, b); err != nil {
			t.Fatal(err)
		}
	}
	for _, table := range []string{"admin_stats_daily_device_feature", "admin_stats_daily_feature_usage"} {
		var total int
		if err := db.Get(&total, "SELECT SUM(usage_count) FROM "+table+" WHERE feature_key='chunk_test'"); err != nil || total != 1051 {
			t.Fatal(table, total, err)
		}
	}
	b.BatchID = fmt.Sprintf("%032x", 179102)
	b.Rows = nil
	b.DeviceRows = nil
	for _, id := range []string{"D0000", "d0000"} {
		b.DeviceRows = append(b.DeviceRows, analytics.DeviceRow{DeviceKey: analytics.DeviceKey{Date: "2099-02-02", Feature: "chunk_test", DeviceID: id}, Count: 1})
	}
	if err := store.ApplyBatch(ctx, b); err != nil {
		t.Fatal(err)
	}
	var distinct int
	if err := db.Get(&distinct, "SELECT COUNT(DISTINCT device_id) FROM admin_stats_daily_device_feature WHERE feature_key='chunk_test' AND stat_date BETWEEN '2099-02-01' AND '2099-02-02'"); err != nil || distinct != 1052 {
		t.Fatal(distinct, err)
	}
	t.Log("1051 rows per table, 1053 device-days, 1052 distinct devices")
}
