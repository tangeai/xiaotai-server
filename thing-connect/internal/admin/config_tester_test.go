package admin

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"thing-connect/internal/objstore"
)

type recordingMQTTProbe struct {
	connection MQTTConnection
	err        error
}

func (p *recordingMQTTProbe) Probe(_ context.Context, connection MQTTConnection) error {
	p.connection = connection
	return p.err
}

func TestConfigTesterChecksCandidateMQTTWithoutWriting(t *testing.T) {
	probe := &recordingMQTTProbe{}
	tester := NewConfigTester(NewConfigService(nil, DefaultConfigRegistry(), nil), probe)
	result, supported, err := tester.Test(context.Background(), ConfigTestInput{
		Namespace: "voip-server", ConfigKey: "mqtt.connection",
		Value:           json.RawMessage(`{"broker":"mqtts://broker.example.com:8883","auth_mode":"username","username":"voipsrv","client_id":""}`),
		Secrets:         json.RawMessage(`{"password":"secret"}`),
		SecretsProvided: true,
	})
	if err != nil || !supported {
		t.Fatalf("Test() = result %#v, supported %v, err %v", result, supported, err)
	}
	if result.Message != "MQTT 网络、TLS 和账号认证测试通过" {
		t.Fatalf("message = %q", result.Message)
	}
	if probe.connection.Broker != "mqtts://broker.example.com:8883" || probe.connection.Username != "voipsrv" || probe.connection.Password != "secret" {
		t.Fatalf("connection = %#v", probe.connection)
	}
}

func TestConfigTesterSanitizesMQTTProbeFailure(t *testing.T) {
	probe := &recordingMQTTProbe{err: errors.New("dial tcp 10.0.0.8:1883: connection refused")}
	tester := NewConfigTester(NewConfigService(nil, DefaultConfigRegistry(), nil), probe)
	_, supported, err := tester.Test(context.Background(), ConfigTestInput{
		Namespace: "call-server", ConfigKey: "mqtt.connection",
		Value:           json.RawMessage(`{"broker":"mqtt://broker.internal:1883","auth_mode":"clientid","username":"","client_id":"callsrv"}`),
		Secrets:         json.RawMessage(`{"password":"secret"}`),
		SecretsProvided: true,
	})
	if !supported || !errors.Is(err, ErrConfigConnectionTestFailed) {
		t.Fatalf("supported = %v, err = %v", supported, err)
	}
	if err == nil || strings.Contains(err.Error(), "10.0.0.8") || strings.Contains(err.Error(), "broker.internal") {
		t.Fatalf("probe error leaked infrastructure details: %v", err)
	}
}

func TestConfigTesterSkipsNonTestableConfiguration(t *testing.T) {
	tester := NewConfigTester(NewConfigService(nil, DefaultConfigRegistry(), nil), &recordingMQTTProbe{})
	_, supported, err := tester.Test(context.Background(), ConfigTestInput{
		Namespace: "common", ConfigKey: "tirtc", Value: json.RawMessage(`{}`),
	})
	if err != nil || supported {
		t.Fatalf("supported = %v, err = %v", supported, err)
	}
}

func TestConfigTesterRecognitionStorage(t *testing.T) {
	var mu sync.Mutex
	objects := map[string][]byte{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		key := strings.TrimPrefix(r.URL.Path, "/rec-private/")
		mu.Lock()
		defer mu.Unlock()
		switch r.Method {
		case http.MethodPut:
			body, _ := io.ReadAll(r.Body)
			if r.Header.Get("X-Amz-Content-Sha256") == "STREAMING-AWS4-HMAC-SHA256-PAYLOAD" {
				// Decode single chunk payload for local HTTP test.
				if idx := bytes.Index(body, []byte("\r\n")); idx >= 0 {
					rest := body[idx+2:]
					if end := bytes.Index(rest, []byte("\r\n0;")); end >= 0 {
						body = rest[:end]
					}
				}
			}
			objects[key] = body
			w.Header().Set("ETag", `"ok"`)
			w.WriteHeader(http.StatusOK)
		case http.MethodGet:
			data, ok := objects[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Header().Set("Last-Modified", time.Now().UTC().Format(http.TimeFormat))
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write(data)
		case http.MethodDelete:
			delete(objects, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	defer srv.Close()

	cfg := objstore.DefaultConfig()
	cfg.Enabled = true
	cfg.Endpoint = srv.URL
	cfg.Region = "cn-beijing"
	cfg.Bucket = "rec-private"
	cfg.ForcePathStyle = true
	val, _ := json.Marshal(cfg)
	sec := json.RawMessage(`{"access_key_id":"ak","access_key_secret":"sk"}`)

	tester := NewConfigTester(NewConfigService(nil, DefaultConfigRegistry(), nil), nil)
	// Without trusted origin, loopback SSRF is blocked.
	if _, supported, err := tester.Test(context.Background(), ConfigTestInput{
		Namespace: "recognition-server", ConfigKey: "recognition.storage",
		Value: val, Secrets: sec, SecretsProvided: true,
	}); !supported || !errors.Is(err, ErrConfigConnectionTestFailed) {
		t.Fatalf("expected SSRF failure, got supported=%v err=%v", supported, err)
	}

	// With trusted origin, Put -> PresignGet -> GET 200 -> Delete passes.
	tester.SetRecognitionStorageProbe(cfg)
	res, supported, err := tester.Test(context.Background(), ConfigTestInput{
		Namespace: "recognition-server", ConfigKey: "recognition.storage",
		Value: val, Secrets: sec, SecretsProvided: true,
	})
	if err != nil || !supported || res.Kind != "recognition_storage" {
		t.Fatalf("Test() = %+v, supported=%v, err=%v", res, supported, err)
	}
	// Disabled storage succeeds immediately without network probe.
	res, supported, err = tester.Test(context.Background(), ConfigTestInput{
		Namespace: "recognition-server", ConfigKey: "recognition.storage",
		Value: json.RawMessage(objstore.DefaultJSON()), SecretsProvided: false,
	})
	if err != nil || !supported || res.Kind != "recognition_storage" {
		t.Fatalf("disabled Test() = %+v, supported=%v, err=%v", res, supported, err)
	}
}
