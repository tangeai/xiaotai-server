package admincache

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"thing-connect/internal/presence"
	"thing-connect/internal/presence/redisview"
	"thing-connect/internal/servicestatus"
	"thing-connect/internal/testenv"
)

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
