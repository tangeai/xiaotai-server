package mqttc

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/redis/go-redis/v9"
	"thing-connect/internal/ota"
)

type otaPresenceResult struct{ online bool }

func (p otaPresenceResult) Get(ctx context.Context, key string) *redis.StringCmd {
	if key != "online:sn_ack" {
		return redis.NewStringResult("", errors.New("unexpected presence key"))
	}
	if !p.online {
		return redis.NewStringResult("", redis.Nil)
	}
	return redis.NewStringResult("1", nil)
}
func TestWakeOTAReadsPresenceAndWaitsForDeviceACK(t *testing.T) {
	fixture := newACKFixture(t)
	b := fixture.broker()
	b.rdb = otaPresenceResult{}
	if err := b.WakeOTA(context.Background(), "ack"); !errors.Is(err, ota.ErrOffline) {
		t.Fatal(err)
	}
	b.rdb = otaPresenceResult{true}
	result := make(chan error, 1)
	go func() { result <- b.WakeOTA(context.Background(), "ack") }()
	fixture.expect("subscribe")
	fixture.expect("publish")
	fixture.sendACK()
	if err := <-result; err != nil {
		t.Fatal(err)
	}
	fixture.expect("unsubscribe")
	ctx, cancel := context.WithTimeout(context.Background(), 250*time.Millisecond)
	defer cancel()
	if err := b.WakeOTA(ctx, "ack"); !errors.Is(err, ota.ErrTimeout) {
		t.Fatal(err)
	}
}
