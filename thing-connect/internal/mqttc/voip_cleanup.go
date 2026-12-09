package mqttc

import (
	"context"
	"encoding/json"
	"time"

	"thing-connect/internal/voip"
)

type voipAuthNotifier struct{ broker *Broker }

func NewVoipAuthNotifier(broker *Broker) *voipAuthNotifier { return &voipAuthNotifier{broker: broker} }

func (n *voipAuthNotifier) AuthChanged(ctx context.Context, deviceID string) error {
	return n.publish(ctx, deviceID, map[string]any{"type": "callers_update", "channel": "wx", "payload": map[string]any{}})
}

func (n *voipAuthNotifier) CancelSharedRoom(ctx context.Context, room voip.SharedRoom) error {
	return n.publish(ctx, room.DeviceID, map[string]any{
		"type": "call_cancel", "channel": "wx", "payload": map[string]any{"wx_room_id": room.RoomID, "wx_app_id": room.AppID},
	})
}

func (n *voipAuthNotifier) publish(ctx context.Context, deviceID string, envelope map[string]any) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	body, err := json.Marshal(envelope)
	if err != nil {
		return err
	}
	token := n.broker.client.Publish("device/sn_"+deviceID+"/notify", 1, false, body)
	timer := time.NewTimer(5 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ErrPublishTimeout
	case <-token.Done():
		return token.Error()
	}
}
