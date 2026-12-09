package wechat

import (
	"encoding/base64"
	"encoding/json"
	"testing"
)

func TestOutgoingCallPayloadCarriesServerCallIdentity(t *testing.T) {
	for _, tt := range []struct {
		custom, roomType, extraField, extraValue string
	}{
		{`{"id":"old","from":"other","room_type":"voice","note":"keep"}`, "video", "note", "keep"},
		{"legacy opaque payload", "voice", "custom_payload", "legacy opaque payload"},
		{"null", "video", "custom_payload", "null"},
		{"", "voice", "", ""},
	} {
		payload, err := OutgoingCallPayload(tt.custom, "call", "device", "user", tt.roomType, false)
		if err != nil {
			t.Fatal(err)
		}
		msg := &voipMessage{Payload: base64.StdEncoding.EncodeToString([]byte(payload))}
		if err := parsePayload(msg); err != nil || msg.PayloadData == nil {
			t.Fatalf("callback could not decode %q: %v", payload, err)
		}
		want := voipCallPayload{ID: "call", From: "device", To: "user", RoomType: tt.roomType}
		if *msg.PayloadData != want {
			t.Fatalf("got %+v, want %+v", msg.PayloadData, want)
		}
		var fields map[string]string
		if err := json.Unmarshal([]byte(payload), &fields); err != nil || fields[tt.extraField] != tt.extraValue {
			t.Fatalf("custom data lost: %s, err=%v", payload, err)
		}
	}
}
