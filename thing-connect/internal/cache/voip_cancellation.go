package cache

import (
	"context"
	"errors"

	"github.com/redis/go-redis/v9"

	"thing-connect/internal/voip"
)

type voipCancellationPresence struct{ client *redis.Client }

func NewVoipCancellationPresence(client *redis.Client) voip.CancellationPresence {
	if client == nil {
		panic("VoIP cancellation presence requires Redis")
	}
	return &voipCancellationPresence{client: client}
}

func VoipDeviceCallGuardKey(deviceID string) string { return "voip:device-call:" + deviceID }

func (p *voipCancellationPresence) CancellationPresence(ctx context.Context, devices []string) map[string]voip.CancelPresence {
	online := make([]*redis.StringCmd, len(devices))
	guard := make([]*redis.StringCmd, len(devices))
	// Inspect each GET, rather than treating the pipeline's first redis.Nil or
	// WRONGTYPE as a snapshot result for all devices.
	_, pipelineErr := p.client.Pipelined(ctx, func(pipe redis.Pipeliner) error {
		for i, id := range devices {
			online[i] = pipe.Get(ctx, "online:sn_"+id)
			guard[i] = pipe.Get(ctx, VoipDeviceCallGuardKey(id))
		}
		return nil
	})
	var redisErr redis.Error
	failedSnapshot := ctx.Err() != nil || (pipelineErr != nil && !errors.Is(pipelineErr, redis.Nil) && !errors.As(pipelineErr, &redisErr))
	result := make(map[string]voip.CancelPresence, len(devices))
	for i, id := range devices {
		value, statusErr := online[i].Result()
		guardErr := guard[i].Err()
		result[id] = voip.CancelPresence{
			Online:  statusErr == nil && value != "",
			Guarded: guardErr == nil,
			Unknown: failedSnapshot || (statusErr != nil && !errors.Is(statusErr, redis.Nil)) ||
				(guardErr != nil && !errors.Is(guardErr, redis.Nil)),
		}
	}
	return result
}
