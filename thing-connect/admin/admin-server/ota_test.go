package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"thing-connect/internal/ota"
)

func TestDeviceOTANotifier(t *testing.T) {
	for _, tc := range []struct {
		http, code int
		want       error
	}{{200, 200, nil}, {410, 6006, ota.ErrUnbound}, {409, 6002, ota.ErrOffline}, {504, 5001, ota.ErrTimeout}} {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var request map[string]string
			if err := json.NewDecoder(r.Body).Decode(&request); err != nil || len(request) != 1 || request["device_id"] != "device1" || r.Header.Get("X-Internal-Key") != "test-only" || r.URL.Path != "/v1/internal/ota/notify-check" {
				t.Errorf("invalid internal request")
			}
			w.WriteHeader(tc.http)
			_ = json.NewEncoder(w).Encode(map[string]int{"code": tc.code})
		}))
		n, err := newDeviceOTANotifier(server.URL, "test-only")
		if err != nil {
			t.Fatal(err)
		}
		err = n.Notify(context.Background(), "device1")
		server.Close()
		if !errors.Is(err, tc.want) {
			t.Fatal(tc, err)
		}
	}
}
