package signals

import (
	"context"
	"errors"
	"testing"
	"time"

	"thing-connect/internal/room"
)

type observingBroker struct {
	publish func(context.Context, string, byte, any) error
}

func (b observingBroker) PublishContext(ctx context.Context, topic string, qos byte, payload any) error {
	return b.publish(ctx, topic, qos, payload)
}

func (observingBroker) IsOnline(context.Context, string) bool { return true }

func TestNotifyUsesWorkerContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	adapter := &Adapter{Broker: observingBroker{publish: func(got context.Context, topic string, qos byte, _ any) error {
		if got != ctx || topic != "device/sn_100001/cmd" || qos != 1 {
			t.Fatalf("publish used wrong context, topic, or QoS: topic=%q qos=%d", topic, qos)
		}
		cancel()
		return got.Err()
	}}}
	if err := adapter.Notify(ctx, room.Event{DeviceID: "100001"}, time.Minute); !errors.Is(err, context.Canceled) {
		t.Fatalf("Notify = %v, want context.Canceled", err)
	}
}
