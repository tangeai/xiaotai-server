package admincache

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/presence"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/servicestatus"
	"thing-connect/internal/testenv"
)

type onlineBatches struct {
	sizes      []int
	failSecond bool
}

func (*onlineBatches) DialHook(next redis.DialHook) redis.DialHook          { return next }
func (*onlineBatches) ProcessHook(next redis.ProcessHook) redis.ProcessHook { return next }
func (h *onlineBatches) ProcessPipelineHook(next redis.ProcessPipelineHook) redis.ProcessPipelineHook {
	return func(ctx context.Context, cmds []redis.Cmder) error {
		h.sizes = append(h.sizes, len(cmds))
		for _, cmd := range cmds {
			if cmd.Name() != "mget" || len(cmd.Args()) > 1001 {
				return errors.New("unexpected online pipeline command")
			}
		}
		if h.failSecond && len(h.sizes) == 2 {
			return errors.New("second pipeline failed")
		}
		return next(ctx, cmds)
	}
}

func TestAdminOnlineBatches(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	ctx := context.Background()
	const index = "thingconnect:services:instances"
	const heartbeat = "thingconnect:service:instance:device-server:admin-batches"
	now := time.Now().UTC()
	payload, err := json.Marshal(servicestatus.Instance{
		Service: "device-server", StartedAt: now.Add(-presence.TTL), LastHeartbeat: now,
		Dependencies: map[string]string{"mqtt": "healthy", "presence": "healthy", "redis": "healthy"},
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := make([]string, 12500)
	keys := []string{heartbeat}
	pipe := client.Pipeline()
	pipe.Set(ctx, heartbeat, payload, time.Minute)
	pipe.SAdd(ctx, index, heartbeat)
	for i := range ids {
		ids[i] = fmt.Sprintf("admin-batches-%d", i)
		if i%2 == 0 {
			key := "online:sn_" + ids[i]
			keys = append(keys, key)
			pipe.Set(ctx, key, "seen", time.Minute)
		}
	}
	defer client.Del(ctx, keys...)
	defer client.SRem(ctx, index, heartbeat)
	if _, err := pipe.Exec(ctx); err != nil {
		t.Fatal(err)
	}
	hook := new(onlineBatches)
	client.AddHook(hook)
	reader := NewAdminPresenceReader(client)
	for _, tc := range []struct {
		size    int
		batches []int
	}{{0, nil}, {1, []int{1}}, {2500, []int{3}}, {12500, []int{10, 3}}} {
		t.Run(fmt.Sprint(tc.size), func(t *testing.T) {
			hook.sizes = nil
			n, ok := reader.OnlineCount(ctx, ids[:tc.size])
			t.Logf("online=%d known=%v MGET batches=%v", n, ok, hook.sizes)
			if !ok || n != (tc.size+1)/2 || !slices.Equal(hook.sizes, tc.batches) {
				t.Fatal("wrong online count or pipeline limits")
			}
		})
	}
	hook.sizes, hook.failSecond = nil, true
	if n, ok := reader.OnlineCount(ctx, ids); ok || n != 0 || len(hook.sizes) != 2 {
		t.Fatalf("partial batch result: %d, %v, %v", n, ok, hook.sizes)
	}
}

func TestAdminPresenceCoverage(t *testing.T) {
	cfg := testenv.LoadConfigOrSkip(t, "../../../tests/testdata/config.yaml")
	client := testenv.OpenRedisOrSkip(t, cfg)
	defer client.Close()
	ctx := context.Background()
	const index = "thingconnect:services:instances"
	const heartbeat = "thingconnect:service:instance:device-server:admin-presence-test"
	const online = "admin-presence-online"
	const empty = "admin-presence-empty"
	const missing = "admin-presence-missing"
	const onlineKey = "online:sn_" + online
	const emptyKey = "online:sn_" + empty
	defer func() {
		client.Del(ctx, heartbeat, onlineKey, emptyKey)
		client.SRem(ctx, index, heartbeat)
	}()
	seen := time.Now().UTC()
	if err := client.Set(ctx, onlineKey, seen.Format(time.RFC3339Nano), time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.Set(ctx, emptyKey, "", time.Minute).Err(); err != nil {
		t.Fatal(err)
	}
	if err := client.SAdd(ctx, index, heartbeat).Err(); err != nil {
		t.Fatal(err)
	}

	reader := NewAdminPresenceReader(client)
	user := redisview.DeviceList{Client: client}
	for _, tc := range []struct {
		name    string
		startup time.Duration
		mqtt    string
		covered bool
	}{
		{name: "consumer stopped"},
		{name: "disconnected", startup: presence.TTL, mqtt: "unhealthy"},
		{name: "cold restart", startup: time.Second, mqtt: "healthy"},
		{name: "covered", startup: presence.TTL, mqtt: "healthy", covered: true},
	} {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			if tc.mqtt != "" {
				now := time.Now().UTC()
				payload, err := json.Marshal(servicestatus.Instance{
					Service: "device-server", StartedAt: now.Add(-tc.startup), LastHeartbeat: now,
					Dependencies: map[string]string{"mqtt": tc.mqtt, "presence": "healthy", "redis": "healthy"},
				})
				if err != nil {
					t.Fatal(err)
				}
				if err := client.Set(ctx, heartbeat, payload, time.Minute).Err(); err != nil {
					t.Fatal(err)
				}
			}
			ids := append(make([]string, 1000), online, empty)
			if n, ok := reader.OnlineCount(ctx, ids); ok != tc.covered || ok && n != 1 {
				t.Fatalf("overview online=%d known=%v", n, ok)
			}
			rows, err := reader.Read(ctx, []string{missing, online, empty})
			if err != nil {
				t.Fatal(err)
			}
			if row := rows[online]; !row.Online || row.LastSeenAt == nil || !row.LastSeenAt.Equal(seen) {
				t.Fatalf("online row = %+v", row)
			}
			for _, id := range []string{empty, missing} {
				if row, known := rows[id]; known != tc.covered || row.Online || row.LastSeenAt != nil {
					t.Fatalf("Admin row %q = %+v, known=%t, want known=%t", id, row, known, tc.covered)
				}
			}
			if got, err := user.DeviceOnline(ctx, []string{online}); err != nil || !got[online] {
				t.Fatalf("User online-only query = %v, %v", got, err)
			}
			// Query the empty value by itself so an absent key cannot mask a User regression.
			got, err := user.DeviceOnline(ctx, []string{empty})
			if tc.covered {
				if err != nil || got[empty] || len(got) != 1 {
					t.Fatalf("User covered empty record = %v, %v", got, err)
				}
			} else if got != nil || err == nil {
				t.Fatalf("User uncovered empty record = %v, %v", got, err)
			}
		})
	}

	closedClient := testenv.OpenRedisOrSkip(t, cfg)
	if err := closedClient.Close(); err != nil {
		t.Fatal(err)
	}
	if result, err := NewAdminPresenceReader(closedClient).Read(ctx, []string{online, missing}); err == nil || result != nil {
		t.Fatalf("Redis failure = %v, %v", result, err)
	}
}
