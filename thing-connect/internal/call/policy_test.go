package call

import "testing"

func TestParseRoomPolicy(t *testing.T) {
	if p, err := ParseRoomPolicy([]byte(`{"room_ttl_hours":12}`)); err != nil || p != DefaultRoomPolicy() {
		t.Fatal(p, err)
	}
	for _, raw := range []string{`{}`, `{"room_ttl_hours":0}`, `{"room_ttl_hours":999999999}`, `{"room_ttl_hours":1.5}`, `{"room_ttl_hours":1,"unknown":0}`, `{"room_ttl_hours":1,"ring_ttl_seconds":14}`, `{"room_ttl_hours":1,"ring_ttl_seconds":601}`, `{"room_ttl_hours":1,"offline_grace_seconds":null}`, `{"room_ttl_hours":1,"offline_grace_seconds":14}`, `{"room_ttl_hours":1,"offline_grace_seconds":3601}`} {
		if _, err := ParseRoomPolicy([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
