package mqttc

import (
	"context"
	"errors"
	"time"

	"thing-connect/internal/devicewatch"
)

func (b *Broker) PublishWatchRevoke(ctx context.Context, e devicewatch.RevokeEvent, timeout time.Duration) (bool, error) {
	clientID := "sn_" + e.DeviceID
	command := map[string]any{"type": "watch_revoke", "payload": map[string]any{"reason": e.Reason, "revoked_at": e.RevokedAt}}
	err := b.PublishAndWaitACKContext(ctx, DeviceCmdTopic(clientID), DeviceACKTopic(clientID), command, timeout)
	if errors.Is(err, ErrACKTimeout) {
		return false, nil
	}
	return err == nil, err
}
