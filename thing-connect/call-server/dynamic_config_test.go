package main

import (
	"testing"
	"thing-connect/internal/call"
	"thing-connect/internal/config"
	"thing-connect/internal/dynamicconfig"
	"time"
)

func TestCallRoomPolicyHotReload(t *testing.T) {
	var service call.Service
	ref := callRoomRef(config.ServiceCfg{RoomTTLHours: 2, RingTTLSeconds: 45, OfflineGraceSeconds: 0}, service.UpdateRoomPolicy)
	for i, tc := range []struct {
		raw                string
		hours, ring, grace time.Duration
	}{
		{"", 2, 45, 0},
		{`{"room_ttl_hours":8}`, 8, 90, 60},
		{`{"room_ttl_hours":3,"ring_ttl_seconds":15,"offline_grace_seconds":0}`, 3, 15, 0},
	} {
		if err := ref.Apply(dynamicconfig.Snapshot{Revision: int64(i), Value: []byte(tc.raw)}); err != nil {
			t.Fatal(err)
		}
		got := service.RoomPolicy()
		if got.AnsweredTTL != tc.hours*time.Hour || got.RingTTL != tc.ring*time.Second || got.OfflineGrace != tc.grace*time.Second || got.ReapInterval != 5*time.Second {
			t.Fatal(got)
		}
	}
	before := service.RoomPolicy()
	if err := ref.Apply(dynamicconfig.Snapshot{Revision: 3, Value: []byte(`{"room_ttl_hours":1,"ring_ttl_seconds":0}`)}); err == nil || service.RoomPolicy() != before {
		t.Fatal("invalid policy replaced live policy")
	}
}
