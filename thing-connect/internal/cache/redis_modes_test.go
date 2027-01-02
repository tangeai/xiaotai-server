package cache

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/config"
)

// The fixture uses a dedicated password-protected primary and Sentinel (see CI).
// Cross-read through both clients so a fallback to a different DB cannot pass.
func TestRedisClientModes(t *testing.T) {
	primary, sentinel := os.Getenv("THING_CONNECT_TEST_REDIS_PRIMARY"), os.Getenv("THING_CONNECT_TEST_SENTINEL")
	if primary == "" || sentinel == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("Redis/Sentinel fixture missing")
		}
		t.Skip("set THING_CONNECT_TEST_REDIS_PRIMARY and THING_CONNECT_TEST_SENTINEL to isolated test endpoints")
	}
	direct := config.RedisCfg{Addr: primary, Password: "fixture-data", DB: 14, PoolSize: 17, MinIdleConns: 3}
	ha := direct
	ha.Addr = ""
	ha.MasterName = "fixture"
	ha.SentinelAddrs = []string{sentinel}
	ha.SentinelPassword = "fixture-sentinel"
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	reader, err := New(direct)
	if err != nil {
		t.Fatal(err)
	}
	defer reader.Close()
	for name, cfg := range map[string]config.RedisCfg{"direct": direct, "sentinel": ha} {
		t.Run(name, func(t *testing.T) {
			regular, err := New(cfg)
			if err != nil {
				t.Fatal(err)
			}
			defer regular.Close()
			presence := NewPresenceClient(cfg)
			defer presence.Close()
			for _, client := range []*redis.Client{regular, presence} {
				opt := client.Options()
				// go-redis normalizes -1 to zero actual retries.
				if !opt.ContextTimeoutEnabled || opt.MaxRetries != 0 || opt.DB != 14 || opt.Password != direct.Password || opt.MinIdleConns != 3 {
					t.Fatal("unexpected Redis client options")
				}
				if client == presence {
					if opt.PoolSize != 8 || opt.DialTimeout != 2*time.Second || opt.ReadTimeout != 2*time.Second || opt.WriteTimeout != 2*time.Second {
						t.Fatal("unexpected projection pool or timeouts")
					}
				} else if opt.PoolSize != 17 {
					t.Fatal("unexpected request pool size")
				}
				key := fmt.Sprintf("fixture:redis:%d", time.Now().UnixNano())
				if err := client.Set(ctx, key, "ok", time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
				if value, err := reader.GetDel(ctx, key).Result(); err != nil || value != "ok" {
					t.Fatalf("cross-read: %q %v", value, err)
				}
				if err := reader.Set(ctx, key, "ack", time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
				if value, err := client.GetDel(ctx, key).Result(); err != nil || value != "ack" {
					t.Fatalf("read: %q %v", value, err)
				}
			}
		})
	}
}
