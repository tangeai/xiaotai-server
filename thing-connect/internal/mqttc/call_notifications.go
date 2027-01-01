package mqttc

import (
	"context"
	"log/slog"
	"time"

	"github.com/google/uuid"

	"thing-connect/internal/call"
	"thing-connect/internal/deviceprofile"
)

type CallProfileLookup interface {
	GetCallProfiles(context.Context, []string) (map[string]*deviceprofile.CallProfiles, error)
}

type CallNotifier struct {
	broker   RemarkPublisher
	profiles CallProfileLookup
}

func (n *CallNotifier) SetCallProfiles(lookup CallProfileLookup) { n.profiles = lookup }

func NewCallNotifier(broker RemarkPublisher) *CallNotifier { return &CallNotifier{broker: broker} }
func (n *CallNotifier) PublishCallNotification(ctx context.Context, event call.Notification) error {
	topic := DeviceNotifyTopic("sn_" + event.Target)
	// Keep the durable event flat. Resolve a fresh snapshot on each attempt.
	payload := make(map[string]any, len(event.Payload)+1)
	for k, v := range event.Payload {
		payload[k] = v
	}
	var peer string
	switch event.Kind {
	case "call_incoming":
		peer = event.From
		if peer == "" {
			peer = event.Payload["caller_id"]
		}
		topic = DeviceCmdTopic("sn_" + event.Target)
	case "callee_answered":
		peer = event.Payload["callee_id"]
	}
	if n.profiles != nil && peer != "" {
		lookupCtx, cancel := context.WithTimeout(ctx, time.Second)
		profiles, err := n.profiles.GetCallProfiles(lookupCtx, []string{peer})
		cancel()
		if err != nil {
			slog.WarnContext(ctx, "call notification profile lookup failed", "kind", event.Kind, "error", err)
		} else if profile := profiles[peer]; profile != nil {
			payload["profiles"] = profile
		}
	}
	// All lifecycle notifications use QoS 1. The immutable msg_id survives retries.
	return n.broker.PublishContext(ctx, topic, 1, map[string]any{
		"msg_id": uuid.NewSHA1(uuid.NameSpaceOID, []byte("call:"+event.ID)).String(), "from": event.From, "type": event.Kind, "channel": "device",
		"payload": payload, "ts": time.UnixMilli(event.CreatedAt).UTC().Format("2006-01-02T15:04:05.000Z"),
	})
}
