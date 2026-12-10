package rolefiles

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestPublicMCPOmitsConnectionDataRegardlessOfFormat(t *testing.T) {
	for _, address := range []string{
		"https://example.test/sse?ak=fixture-ak&sk=fixture-sk#fixture-fragment",
		"https://user:fixture-password@example.test/sse/fixture-path",
		"custom+http://example.test/fixture-alternate-protocol",
		"private_endpoint/fmt%zz;fixture-opaque",
	} {
		record := object{"enabled": true, "config": object{
			"name": "应用工具", "description": "说明", "type": "sse", "url": address,
			"authentication": object{"type": "BearerToken", "bearer_token": "fixture-token"},
			"extension":      object{"parameter": "fixture-extension"},
		}}
		got := publicMCP(record)
		want := object{"enabled": true, "config": object{
			"name": "应用工具", "description": "说明", "type": "sse",
			"authentication": object{"type": "BearerToken"},
		}}
		if !reflect.DeepEqual(got, want) {
			t.Fatal("MCP projection did not retain exactly the public settings")
		}
	}
}

func TestDefaultProviderProjectionPreservesSupportedSettings(t *testing.T) {
	for _, test := range []struct{ service, config, required string }{
		{"custom-compose", `{"llm":{"provider":"ali-llm","provider_params":{"model":"test-model","api_key":"fixture-secret","url":"fixture-endpoint","nested":{"v":"fixture-unknown"}}},"tts":{"provider":"ve-seed-tts-2","provider_params":{"audio":{"voice_type":"test-voice","speech_rate":0,"opaque":"fixture-opaque"}}}}`, `"voice_type":"test-voice"`},
		{"coze", `{"app_id":"demo","bot_id":"demo-bot","private_key":"fixture-secret","public_key_id":"demo-key"}`, `"public_key_id":"demo-key"`},
		{"qwen-agent", `{"app_id":"demo","api_key":"fixture-secret","workspace_id":"demo-workspace"}`, `"workspace_id":"demo-workspace"`},
	} {
		projected := string(PublicDefaultConfig(test.service, json.RawMessage(test.config)))
		if strings.Contains(projected, "fixture-") || !strings.Contains(projected, test.required) {
			t.Fatalf("%s projection lost public settings or exposed an opaque field", test.service)
		}
	}
}
