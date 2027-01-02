package mqttc

import (
	"context"
	"testing"
	"time"

	"thing-connect/internal/devicewatch"
)

func TestWatchRevokeRequiresDeviceACK(t *testing.T) {
	f := newACKFixture(t)
	b := f.broker()
	e := devicewatch.RevokeEvent{DeviceID: "ack", Reason: devicewatch.ShareRevoked, RevokedAt: 1735800000}
	ack, err := b.PublishWatchRevoke(context.Background(), e, 50*time.Millisecond)
	if err != nil || ack {
		t.Fatal("PUBACK alone must leave item pending", err)
	}
	f.expect("subscribe")
	f.expect("publish")
	f.expect("unsubscribe")
	p := <-f.published
	if p.TopicName != "device/sn_ack/cmd" || p.Qos != 1 || p.Retain || string(p.Payload) != `{"payload":{"reason":"share_revoked","revoked_at":1735800000},"type":"watch_revoke"}` {
		t.Fatalf("wire mismatch %v", p)
	}
}
