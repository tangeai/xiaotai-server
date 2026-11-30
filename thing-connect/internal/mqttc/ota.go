package mqttc

import (
	"context"
	"errors"
	"time"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/ota"
)

func (b *Broker) WakeOTA(ctx context.Context, id string) error {
	clientID := "sn_" + id
	val, err := b.rdb.Get(ctx, "online:"+clientID).Result()
	if errors.Is(err, redis.Nil) || (err == nil && val == "") {
		return ota.ErrOffline
	}
	if err != nil {
		return err
	}
	err = b.PublishAndWaitACKContext(ctx, DeviceCmdTopic(clientID), DeviceACKTopic(clientID), map[string]string{"type": "ota_check"}, 5*time.Second)
	if errors.Is(err, ErrACKTimeout) || errors.Is(err, context.DeadlineExceeded) {
		return ota.ErrTimeout
	}
	return err
}
