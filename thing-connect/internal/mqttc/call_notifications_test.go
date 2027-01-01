package mqttc

import (
	"context"
	"encoding/json"
	"maps"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"thing-connect/internal/call"
	"thing-connect/internal/deviceprofile"
)

func TestCallNotificationStableEnvelope(t *testing.T) {
	for _, kind := range []string{"call_incoming", "callee_answered", "call_reject", "room_cancel"} {
		t.Run(kind, func(t *testing.T) {
			b := &remarkCapture{}
			n := NewCallNotifier(b)
			e := call.Notification{ID: "room:event-1", RoomID: "room", Target: "device", Kind: kind, From: "caller", Payload: map[string]string{"room_id": "room"}, CreatedAt: time.Now().UnixMilli()}
			if err := n.PublishCallNotification(context.Background(), e); err != nil {
				t.Fatal(err)
			}
			topic := "device/sn_device/notify"
			if kind == "call_incoming" {
				topic = "device/sn_device/cmd"
			}
			if b.topic != topic || b.qos != 1 {
				t.Fatalf("topic/qos=%s/%d", b.topic, b.qos)
			}
			raw, err := json.Marshal(b.value)
			if err != nil {
				t.Fatal(err)
			}
			var envelope map[string]any
			if err = json.Unmarshal(raw, &envelope); err != nil {
				t.Fatal(err)
			}
			if len(envelope) != 6 || envelope["channel"] != "device" || envelope["type"] != kind || envelope["from"] != "caller" {
				t.Fatal(envelope)
			}
			if _, err := uuid.Parse(envelope["msg_id"].(string)); err != nil {
				t.Fatal(err)
			}
			if err := n.PublishCallNotification(context.Background(), e); err != nil {
				t.Fatal(err)
			}
			repeated, err := json.Marshal(b.value)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(raw, repeated) {
				t.Fatal("retry changed wire envelope")
			}
		})
	}
}

type profileLookup struct {
	t   *testing.T
	ids []string
	err error
}

func (l *profileLookup) GetCallProfiles(ctx context.Context, ids []string) (map[string]*deviceprofile.CallProfiles, error) {
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > time.Second {
		l.t.Fatal("missing short lookup deadline")
	}
	l.ids = append(l.ids, ids...)
	p, _ := deviceprofile.ProjectCallProfiles(json.RawMessage(`{"audio_channels":1}`))
	return map[string]*deviceprofile.CallProfiles{ids[0]: p}, l.err
}

func TestCallNotificationProfiles(t *testing.T) {
	for _, tc := range []struct {
		kind, from, peer string
		err              error
	}{
		{"call_incoming", "caller", "caller", nil},
		{"call_incoming", "", "fallback", nil},
		{"callee_answered", "", "winner", nil},
		{"call_reject", "caller", "", nil},
		{"room_cancel", "caller", "", nil},
		{"call_incoming", "caller", "caller", context.DeadlineExceeded},
		{"callee_answered", "", "winner", context.DeadlineExceeded},
	} {
		b := &remarkCapture{}
		n := NewCallNotifier(b)
		lookup := &profileLookup{t: t, err: tc.err}
		n.SetCallProfiles(lookup)
		payload := map[string]string{"callee_id": "winner", "caller_id": "fallback", "call_type": "video"}
		original := maps.Clone(payload)
		if err := n.PublishCallNotification(context.Background(), call.Notification{Kind: tc.kind, From: tc.from, Payload: payload}); err != nil {
			t.Fatal(err)
		}
		got := b.value.(map[string]any)["payload"].(map[string]any)
		_, exists := got["profiles"]
		if exists != (tc.peer != "" && tc.err == nil) || got["call_type"] != "video" || !maps.Equal(original, payload) {
			t.Fatalf("%+v: %v", tc, got)
		}
		if tc.peer == "" && len(lookup.ids) != 0 || tc.peer != "" && !reflect.DeepEqual(lookup.ids, []string{tc.peer}) {
			t.Fatalf("%+v: %v", tc, lookup.ids)
		}
	}
}
