package main

import (
	"context"
	"errors"
	"testing"
	"time"

	"thing-connect/internal/mqttc"
)

func TestDeviceStatusIncludesBrokerACKMetrics(t *testing.T) {
	broker := &mqttc.Broker{}
	sample := deviceStatusMetrics(broker, func() map[string]int64 {
		return map[string]int64{"presence_queued": 1}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := broker.PublishAndWaitACKContext(ctx, "device/sn_test/cmd", "device/sn_test/ack", nil, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled ACK wait = %v", err)
	}
	snapshot := sample()
	names := []string{
		"mqtt_ack_active", "mqtt_ack_completed_total", "mqtt_ack_failed_total",
		"mqtt_ack_timeout_total", "mqtt_ack_canceled_total", "mqtt_ack_duration_ms_total",
	}
	if len(snapshot) != len(names)+1 || snapshot["presence_queued"] != 1 {
		t.Fatalf("unexpected Device snapshot: %v", snapshot)
	}
	for _, name := range names {
		if _, ok := snapshot[name]; !ok {
			t.Errorf("snapshot missing %q", name)
		}
	}
	if snapshot["mqtt_ack_active"] != 0 || snapshot["mqtt_ack_failed_total"] != 1 || snapshot["mqtt_ack_canceled_total"] != 1 {
		t.Errorf("expected one canceled ACK wait in the snapshot: %v", snapshot)
	}
}
