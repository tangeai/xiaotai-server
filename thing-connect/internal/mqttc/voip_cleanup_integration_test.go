package mqttc

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	mqtt "github.com/eclipse/paho.mqtt.golang"

	"thing-connect/internal/config"
	"thing-connect/internal/voip"
)

func TestVoipCancellationBrokerChannels(t *testing.T) {
	address := os.Getenv("THING_CONNECT_VOIP_TEST_MQTT")
	if address == "" {
		if os.Getenv("CI") != "" {
			t.Fatalf("THING_CONNECT_VOIP_TEST_MQTT is required in CI")
		}
		t.Skip("set THING_CONNECT_VOIP_TEST_MQTT to an isolated MQTT broker")
	}
	id := fmt.Sprintf("test-voip-%d", time.Now().UnixNano())
	deviceID := id + "-device"
	opts := mqtt.NewClientOptions().AddBroker(address).SetClientID("sn_" + deviceID)
	device := mqtt.NewClient(opts)
	if token := device.Connect(); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("connect test subscriber: %v", token.Error())
	}
	defer device.Disconnect(100)
	messages := make(chan mqtt.Message, 3)
	subscription := fmt.Sprintf("device/sn_%s/+", deviceID)
	if token := device.Subscribe(subscription, 1, func(_ mqtt.Client, msg mqtt.Message) {
		if msg.Topic() == DeviceACKTopic("sn_"+deviceID) {
			return
		}
		messages <- msg
	}); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("subscribe test device: %v", token.Error())
	}
	broker, err := New(config.MQTTCfg{Broker: address, ClientID: id}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer broker.Close()
	sender := NewVoipAuthNotifier(broker)
	ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
	defer cancel()
	check := func(room string, topic string) {
		t.Helper()
		select {
		case msg := <-messages:
			var body struct {
				Type    string `json:"type"`
				Payload struct {
					App  string `json:"wx_app_id"`
					Room string `json:"wx_room_id"`
				} `json:"payload"`
			}
			if err := json.Unmarshal(msg.Payload(), &body); err != nil {
				t.Fatal(err)
			}
			if body.Type != "call_cancel" || body.Payload.App != "wx_test" || body.Payload.Room != room ||
				msg.Topic() != topic || msg.Retained() || msg.Qos() != 1 {
				t.Fatalf("unexpected message topic=%s body=%+v", msg.Topic(), body)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	first := voip.SharedRoom{AppID: "wx_test", RoomID: "first", DeviceID: deviceID, ShareID: 16}
	second := first
	second.RoomID = "second"
	if ack, err := sender.PublishCancellation(ctx, first, false); err != nil || ack {
		t.Fatalf("default notification: ack=%t err=%v", ack, err)
	}
	check("first", fmt.Sprintf("device/sn_%s/notify", deviceID))
	type outcome struct {
		ack bool
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		ack, err := sender.PublishCancellation(ctx, second, true)
		done <- outcome{ack, err}
	}()
	cmd := DeviceCmdTopic("sn_" + deviceID)
	check("second", cmd)
	// This ACK deliberately has no application or room ID.
	if token := device.Publish(DeviceACKTopic("sn_"+deviceID), 1, false, `{"ack":true}`); !token.WaitTimeout(5*time.Second) || token.Error() != nil {
		t.Fatalf("publish device ACK: %v", token.Error())
	}
	if result := <-done; result.err != nil || !result.ack {
		t.Fatalf("allowlisted channel ACK: %+v", result)
	}
	if ack, err := sender.PublishCancellation(ctx, second, true); err != nil || ack {
		t.Fatalf("PUBACK without device ACK: ack=%t err=%v", ack, err)
	}
	check("second", cmd)
}
